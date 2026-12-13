import { startActivityAsync } from 'expo-intent-launcher';
import { AppState } from 'react-native';

import { isAppObscured, whenUnobscured } from '@/security/lockState';

import type { ApkOffer } from './check';
import { downloadToStorage, fileStorage, safely } from './download';
import { MAX_ASSET_BYTES } from './release';
import { assertSha256, isValidAssetName } from './verify';

/**
 * How long the system installer may stay open (or a start that never
 * delivers a result may hang) before the flow gives up and deletes the file.
 * The platform installer copies the APK before it asks for confirmation.
 */
export const INSTALLER_TIMEOUT_MS = 10 * 60_000;
/** How long a verified download waits for the user to come back to the unlocked app. */
export const FOREGROUND_WAIT_MS = 10 * 60_000;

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
  /**
   * Resolves once the app is in the foreground (AppState 'active') and the
   * app lock no longer covers it (P4-h/P4-o/P4-p): the installer is a system
   * screen, and Android may refuse to start it from the background.
   */
  whenForeground(): Promise<void>;
  /** Removes downloads left by an earlier run (for example when the update replaced the process). */
  clearDownloads(): void;
}

/** What waitForForeground reads; injectable for tests. */
export interface ForegroundGate {
  currentState(): string | null;
  /** Subscribes to AppState changes; returns the unsubscribe function. */
  onChange(listener: (state: string) => void): () => void;
  whenUnobscured(): Promise<void>;
  isObscured(): boolean;
}

const appGate: ForegroundGate = {
  currentState: () => AppState.currentState ?? null,
  onChange: (listener) => {
    const subscription = AppState.addEventListener('change', listener);
    return () => subscription.remove();
  },
  whenUnobscured,
  isObscured: isAppObscured,
};

function whenActive(gate: ForegroundGate): Promise<void> {
  if (gate.currentState() === 'active') return Promise.resolve();
  return new Promise((resolve) => {
    const off = gate.onChange((state) => {
      if (state !== 'active') return;
      off();
      resolve();
    });
  });
}

/** Resolves once the app is active and nothing covers it, both at the same time. */
export async function waitForForeground(gate: ForegroundGate = appGate): Promise<void> {
  for (;;) {
    await whenActive(gate);
    await gate.whenUnobscured();
    if (gate.currentState() === 'active' && !gate.isObscured()) return;
  }
}

/** p, or a rejection with onTimeout() after ms; the timer never outlives the race. */
function within<T>(p: Promise<T>, ms: number, onTimeout: () => Error): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const expired = new Promise<never>((_, reject) => {
    timer = setTimeout(() => reject(onTimeout()), ms);
  });
  return Promise.race([p, expired]).finally(() => clearTimeout(timer));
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
  whenForeground: () => waitForForeground(),
  clearDownloads: () => fileStorage.clear(),
};

let busy = false;
/** A clear requested while an install ran; it runs when the install is over. */
let deferredClear: (() => void) | null = null;

/**
 * Removes downloads an earlier run left behind: when the update installs,
 * Android replaces the app's process before it can delete its file. Called at
 * launch (autoCheckForUpdate). While an install is running it is deferred to
 * the end of that install, which every step bounds, so it is never skipped
 * for good.
 */
export function clearStaleDownloads(deps: Pick<InstallDeps, 'clearDownloads'> = defaultInstallDeps): void {
  if (busy) {
    deferredClear = () => deps.clearDownloads();
    return;
  }
  safely(() => deps.clearDownloads());
}

/**
 * Downloads the offered APK into app-private storage and hands it to the
 * system installer only if its SHA-256 equals the digest from the verified
 * SHA256SUMS. The file is deleted on every failure and once the installer
 * returns. There is no "install anyway". Every step is bounded (the download
 * by its timeouts, the foreground wait and the installer by theirs), so a
 * stall ends in an InstallError and a later install can run.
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
      try {
        assertSha256(actual, offer.sha256);
      } catch {
        throw new InstallError('checksum', 'the downloaded file does not match SHA256SUMS');
      }

      // The installer is a system screen above the lock overlay, and Android
      // may not start it from the background: wait until the user is back in
      // the unlocked app.
      await within(
        deps.whenForeground(),
        FOREGROUND_WAIT_MS,
        () => new InstallError('installer', 'the app did not come back to the foreground'),
      );
      onStage('installing');
      try {
        await within(
          deps.openInstaller(file.contentUri),
          INSTALLER_TIMEOUT_MS,
          () => new InstallError('installer', 'the system installer did not return'),
        );
      } catch {
        throw new InstallError('installer', 'the system installer could not be opened');
      }
    } finally {
      safely(() => file.delete());
    }
  } finally {
    busy = false;
    const clear = deferredClear;
    deferredClear = null;
    if (clear !== null) safely(clear);
  }
}
