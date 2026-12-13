import { startActivityAsync } from 'expo-intent-launcher';

import { whenUnobscured } from '@/security/lockState';

import type { ApkOffer } from './check';
import { downloadToStorage, fileStorage } from './download';
import { MAX_ASSET_BYTES } from './release';
import { isValidAssetName } from './verify';

export type InstallStage = 'downloading' | 'verifying' | 'installing';

/**
 * download: the APK could not be fetched or stored (or the offer itself is
 * unusable); checksum: it does not match the signed SHA256SUMS or could not be
 * hashed; installer: the system installer could not be opened. The message
 * never contains a URL or the underlying error (preflight B8): show the reason.
 */
export class InstallError extends Error {
  readonly reason: 'download' | 'checksum' | 'installer';

  constructor(reason: 'download' | 'checksum' | 'installer', message: string) {
    super(message);
    this.name = 'InstallError';
    this.reason = reason;
  }
}

export interface DownloadedFile {
  /** content:// URI the package installer may read. */
  readonly contentUri: string;
  /** Lowercase hex SHA-256 of the stored file. */
  sha256(): Promise<string>;
  /** Removes the file; safe to call more than once. */
  delete(): void;
}

export interface InstallDeps {
  /** Streams url into app-private storage, refusing more than maxBytes; removes a partial file itself. */
  download(url: string, fileName: string, maxBytes: number): Promise<DownloadedFile>;
  openInstaller(contentUri: string): Promise<void>;
  /** Resolves once the app lock no longer covers the app (P4-h/P4-o/P4-p). */
  whenUnobscured(): Promise<void>;
  /** Removes downloads left by an earlier run (for example when the update replaced the process). */
  clearDownloads(): void;
}

const APK_MIME = 'application/vnd.android.package-archive';
const FLAG_GRANT_READ_URI_PERMISSION = 1;
const LOWER_HEX_SHA256 = /^[0-9a-f]{64}$/;

export const defaultInstallDeps: InstallDeps = {
  download: (url, fileName, maxBytes) => downloadToStorage(url, fileName, maxBytes),
  async openInstaller(contentUri) {
    // Resolves when the installer activity returns. Without the "install
    // unknown apps" permission the system installer shows its own prompt that
    // leads to the setting.
    await startActivityAsync('android.intent.action.VIEW', {
      data: contentUri,
      type: APK_MIME,
      flags: FLAG_GRANT_READ_URI_PERMISSION,
    });
  },
  whenUnobscured,
  clearDownloads: () => fileStorage.clear(),
};

function safely(action: () => void): void {
  try {
    action();
  } catch {
    // Best effort: the file sits in the app's cache directory and the next install clears it.
  }
}

let busy = false;

/**
 * Removes downloads an earlier run left behind: when the update installs,
 * Android replaces the app's process before it can delete its file. Called at
 * launch (autoCheckForUpdate); does nothing while an install is running.
 */
export function clearStaleDownloads(deps: Pick<InstallDeps, 'clearDownloads'> = defaultInstallDeps): void {
  if (busy) return;
  safely(() => deps.clearDownloads());
}

/**
 * Downloads the offered APK into app-private storage and hands it to the
 * system installer only if its SHA-256 equals the digest from the verified
 * SHA256SUMS. The file is deleted on every failure and once the installer
 * returns. There is no "install anyway".
 */
export async function downloadAndInstall(
  offer: ApkOffer,
  onStage: (stage: InstallStage) => void,
  deps: InstallDeps = defaultInstallDeps,
): Promise<void> {
  if (busy) throw new InstallError('download', 'another update download is running');
  // The offer comes from checkForUpdate; refuse anything it would not produce.
  if (
    !isValidAssetName(offer.apkName) ||
    !LOWER_HEX_SHA256.test(offer.sha256) ||
    !Number.isSafeInteger(offer.apkSize) ||
    offer.apkSize < 0 ||
    offer.apkSize > MAX_ASSET_BYTES
  ) {
    throw new InstallError('download', 'the update offer is not usable');
  }
  busy = true;
  try {
    safely(() => deps.clearDownloads());
    onStage('downloading');
    let file: DownloadedFile;
    try {
      file = await deps.download(offer.apkUrl, offer.apkName, offer.apkSize > 0 ? offer.apkSize : MAX_ASSET_BYTES);
    } catch {
      throw new InstallError('download', 'the update could not be downloaded');
    }

    try {
      onStage('verifying');
      let actual: string;
      try {
        actual = await file.sha256();
      } catch {
        throw new InstallError('checksum', 'the downloaded file could not be checked');
      }
      if (actual.toLowerCase() !== offer.sha256) {
        throw new InstallError('checksum', 'the downloaded file does not match SHA256SUMS');
      }

      // The installer is a system screen above the lock overlay: wait until
      // the user is back in the unlocked app.
      await deps.whenUnobscured();
      onStage('installing');
      try {
        await deps.openInstaller(file.contentUri);
      } catch {
        throw new InstallError('installer', 'the system installer could not be opened');
      }
    } finally {
      safely(() => file.delete());
    }
  } finally {
    busy = false;
  }
}
