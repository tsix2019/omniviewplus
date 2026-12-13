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

/** Reads the mirror. Never rejects: a failed read counts as loaded and off. */
export function loadLockMirror(): Promise<void> {
  const run = (async () => {
    try {
      const value = await SecureStore.getItemAsync(LOCK_MIRROR_KEY, OPTIONS);
      useLockMirror.setState({ loaded: true, enabled: value === '1', readFailed: false });
    } catch {
      useLockMirror.setState({ loaded: true, enabled: false, readFailed: true });
    }
  })();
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
