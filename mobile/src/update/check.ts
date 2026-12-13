import Constants from 'expo-constants';
import { Platform } from 'react-native';

import { features } from '@/config/features';
import { releasesUrlFor } from '@/config/links';
import { meta } from '@/config/meta';
import { whenStoreLoaded } from '@/stores/persistSafety';
import { usePrefs } from '@/stores/prefs';

import { decodeBase64 } from './base64';
import { guardedFetcher, timedFetcher } from './download';
import { isGitHubDownloadUrl, parseHttpUrl } from './hosts';
import { clearStaleDownloads } from './install';
import {
  fetchBytes,
  fetchLatestRelease,
  MAX_ASSET_BYTES,
  MAX_SIG_BYTES,
  MAX_SUMS_BYTES,
  mirrored,
  ReleaseError,
  type ReleaseInfo,
} from './release';
import { compare, isPrerelease } from './semver';
import { autoCheckDue, isValidMirror, useUpdateStatus } from './store';
import {
  decodeReleaseText,
  expectedSha256,
  parseSums,
  UpdateVerifyError,
  verifySumsSignature,
  type VerifyFailure,
} from './verify';

export type CheckFailure = 'network' | 'bad_response' | VerifyFailure;

export interface PageOffer {
  kind: 'page';
  version: string;
  pageUrl: string;
  notes: string;
}

export interface ApkOffer {
  kind: 'apk';
  version: string;
  pageUrl: string;
  notes: string;
  apkName: string;
  /** Already prefixed with the download mirror. */
  apkUrl: string;
  /** Size reported by the GitHub API (at most MAX_ASSET_BYTES); 0 when it reported none. */
  apkSize: number;
  /** Lowercase hex SHA-256 taken from the verified SHA256SUMS. */
  sha256: string;
}

export type UpdateOffer = ApkOffer | PageOffer;

export type CheckResult =
  | { status: 'latest'; latestVersion: string }
  | { status: 'available'; offer: UpdateOffer }
  | { status: 'error'; reason: CheckFailure };

export interface CheckDeps {
  /** Android direct builds only: the app may download and install an APK. */
  canInstallApk: boolean;
  /** Download mirror prefix, already checked with isValidMirror ('' for none). */
  mirror: string;
  /** Base64 Ed25519 release key (meta.releasePublicKey). */
  publicKey: string;
  /** Fallback link for a release page the API reports outside this repository. */
  releasesUrl: string;
  fetchRelease(): Promise<ReleaseInfo>;
  /** Downloads a small release file, refusing more than maxBytes. */
  fetchBytes(url: string, maxBytes: number): Promise<Uint8Array>;
}

export function apkAssetName(version: string): string {
  return `OmniViewPlus_${version}_android.apk`;
}

/**
 * A 32-byte key that is not the all-zero placeholder embedded until the
 * maintainer generates the release key (the same rule verifySumsSignature
 * applies, checked before anything is downloaded).
 */
function releaseKeyUsable(base64: string): boolean {
  try {
    const key = decodeBase64(base64);
    return key.length === 32 && key.some((b) => b !== 0);
  } catch {
    return false;
  }
}

/** The API's release page, or the releases list when it points anywhere else. */
function safePageUrl(pageUrl: string, fallback: string): string {
  return pageUrl.startsWith(`${meta.repoUrl}/releases/`) && parseHttpUrl(pageUrl) !== null ? pageUrl : fallback;
}

function failure(e: unknown): CheckResult {
  if (e instanceof UpdateVerifyError) return { status: 'error', reason: e.reason };
  return { status: 'error', reason: e instanceof ReleaseError ? e.reason : 'network' };
}

/**
 * Asks the API (never the mirror) for the newest release. A newer stable
 * version is offered as an APK only when this build may install one, embeds
 * a real release key, and the signed SHA256SUMS lists the APK named after the
 * API's version; otherwise only the release page is offered. Without a key
 * the check fails closed with no_key and downloads nothing (amendment Task 5).
 */
export async function checkForUpdate(current: string, deps: CheckDeps): Promise<CheckResult> {
  let release: ReleaseInfo;
  try {
    release = await deps.fetchRelease();
  } catch (e) {
    return failure(e);
  }
  if (isPrerelease(release.version) || compare(release.version, current) <= 0) {
    return { status: 'latest', latestVersion: isPrerelease(release.version) ? current : release.version };
  }
  const page: PageOffer = {
    kind: 'page',
    version: release.version,
    pageUrl: safePageUrl(release.pageUrl, deps.releasesUrl),
    notes: release.notes,
  };
  if (!deps.canInstallApk) return { status: 'available', offer: page };
  if (!releaseKeyUsable(deps.publicKey)) return { status: 'error', reason: 'no_key' };

  const find = (name: string) => release.assets.find((a) => a.name === name);
  const apkName = apkAssetName(release.version);
  const apk = find(apkName);
  const sums = find('SHA256SUMS');
  const sig = find('SHA256SUMS.sig');
  // The release exists a few minutes before its files are uploaded.
  if (!apk || !sums || !sig) return { status: 'available', offer: page };
  // Preflight A11 / amendment: refuse an oversized APK before any download,
  // and only take files from GitHub (the mirror prefix is added below).
  if (apk.size > MAX_ASSET_BYTES || ![apk, sums, sig].every((a) => isGitHubDownloadUrl(a.url))) {
    return { status: 'error', reason: 'bad_response' };
  }

  try {
    const sumsBytes = await deps.fetchBytes(mirrored(sums.url, deps.mirror), MAX_SUMS_BYTES);
    const sigBytes = await deps.fetchBytes(mirrored(sig.url, deps.mirror), MAX_SIG_BYTES);
    // Decoded byte for byte, like Go reads them (a byte order mark is kept, review M3).
    verifySumsSignature(sumsBytes, decodeReleaseText(sigBytes), deps.publicKey);
    const sha256 = expectedSha256(parseSums(decodeReleaseText(sumsBytes)), apkName);
    return {
      status: 'available',
      offer: { ...page, kind: 'apk', apkName, apkUrl: mirrored(apk.url, deps.mirror), apkSize: apk.size, sha256 },
    };
  } catch (e) {
    return failure(e);
  }
}

export function currentAppVersion(): string {
  return Constants.expoConfig?.version ?? '0.0.0';
}

export function defaultCheckDeps(): CheckDeps {
  const mirror = usePrefs.getState().updateMirror;
  const fetcher = guardedFetcher();
  return {
    canInstallApk: Platform.OS === 'android' && features.inAppUpdate,
    // A mirror that fails the check (for example one with credentials) is ignored.
    mirror: isValidMirror(mirror) ? mirror.trim() : '',
    publicKey: meta.releasePublicKey,
    releasesUrl: releasesUrlFor(features),
    // No cookies, bounded by timeouts (review I1, I2).
    fetchRelease: () => fetchLatestRelease(timedFetcher()),
    fetchBytes: (url, maxBytes) => fetchBytes(url, maxBytes, fetcher),
  };
}

/**
 * Records a check for the once-a-day rule. A network failure is not recorded,
 * so the next launch tries again; a failure a retry cannot fix (no key, a bad
 * signature or answer, an unlisted APK) counts as a check, so it is not
 * repeated on every launch (review M1). Failures keep the last known version.
 */
export function recordCheckResult(result: CheckResult, at: number): void {
  const status = useUpdateStatus.getState();
  if (result.status === 'error') {
    if (result.reason !== 'network') status.recordCheck(at, status.latestVersion);
    return;
  }
  status.recordCheck(at, result.status === 'latest' ? result.latestVersion : result.offer.version);
}

/**
 * Launch-time check: at most once a day, never in the store channel, and not
 * at all when the user turned it off. Waits for the stored preferences and
 * status first. Returns null when it did not run. Also removes an APK an
 * earlier run left behind, whether or not the check runs.
 */
export async function autoCheckForUpdate(now: number = Date.now(), deps?: CheckDeps): Promise<CheckResult | null> {
  if (!features.inAppUpdate) return null;
  clearStaleDownloads();
  await Promise.all([whenStoreLoaded(usePrefs), whenStoreLoaded(useUpdateStatus)]);
  if (!autoCheckDue(usePrefs.getState().updateAutoCheck, useUpdateStatus.getState().lastCheckAt, now)) return null;
  const result = await checkForUpdate(currentAppVersion(), deps ?? defaultCheckDeps());
  recordCheckResult(result, now);
  return result;
}
