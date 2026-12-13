import * as SecureStore from 'expo-secure-store';
import { create } from 'zustand';

/**
 * A second record of "the app lock is on", kept in secure storage (P4-q).
 * The preference in AsyncStorage can be damaged or unreadable, which reads as
 * its default (off); the lock counts as on if either record says so, so a
 * damaged preference never turns it off (fail closed, P4-o).
 */
export const LOCK_MIRROR_KEY = 'ovp.appLock.v1';

// Same accessibility as the tokens: readable after the first unlock, so a
// start in the background (no UI) still reads it.
const OPTIONS: SecureStore.SecureStoreOptions = { keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK };

export interface LockMirrorState {
  /** Read from secure storage (or the read failed). The root layout waits for this. */
  loaded: boolean;
  /** Secure storage says the lock is on. */
  enabled: boolean;
  /** The last read failed; the preference alone decides. */
  readFailed: boolean;
}

export const useLockMirror = create<LockMirrorState>()(() => ({ loaded: false, enabled: false, readFailed: false }));

let loading: Promise<void> | null = null;

/**
 * How long the root layout waits for secure storage before the preference
 * alone decides (Task 14 re-review I-B). Keystore and keychain reads can stall;
 * the app must not stay blank.
 */
export const MIRROR_READ_TIMEOUT_MS = 2_500;

/**
 * Reads the mirror. Never rejects. After MIRROR_READ_TIMEOUT_MS, or on a
 * failed read, it counts as loaded with readFailed set, and the preference
 * decides. A read can only turn the lock on, never off: a late "on" still
 * locks the app (fail closed); only the settings switch clears the mirror.
 */
export function loadLockMirror(): Promise<void> {
  const run = new Promise<void>((resolve) => {
    let settled = false;
    const timer = setTimeout(() => {
      if (!settled) useLockMirror.setState({ loaded: true, readFailed: true });
      resolve();
    }, MIRROR_READ_TIMEOUT_MS);
    SecureStore.getItemAsync(LOCK_MIRROR_KEY, OPTIONS).then(
      (value) => {
        settled = true;
        clearTimeout(timer);
        useLockMirror.setState((state) => ({
          loaded: true,
          enabled: state.enabled || value === '1',
          readFailed: false,
        }));
        resolve();
      },
      () => {
        settled = true;
        clearTimeout(timer);
        useLockMirror.setState({ loaded: true, readFailed: true });
        resolve();
      },
    );
  });
  loading = run;
  return run;
}

/** Starts the read once per process; the root layout's hydration gate waits for it. */
export function ensureLockMirrorLoading(): void {
  if (loading === null) void loadLockMirror();
}

/**
 * Writes the mirror. Resolves false, leaving the state unchanged, when secure
 * storage cannot be written; the caller must then not change the preference.
 */
export async function setLockMirror(enabled: boolean): Promise<boolean> {
  try {
    if (enabled) await SecureStore.setItemAsync(LOCK_MIRROR_KEY, '1', OPTIONS);
    else await SecureStore.deleteItemAsync(LOCK_MIRROR_KEY, OPTIONS);
  } catch {
    return false;
  }
  useLockMirror.setState({ enabled });
  return true;
}

export function __resetLockMirrorForTests(): void {
  loading = Promise.resolve();
  useLockMirror.setState({ loaded: true, enabled: false, readFailed: false });
}
