import AsyncStorage from '@react-native-async-storage/async-storage';
import { createJSONStorage, type PersistStorage, type StateStorage } from 'zustand/middleware';

// A persisted store whose stored value cannot be read, parsed or migrated
// must still start, with its defaults: the root layout draws nothing until
// the stores are loaded, so a store that never finishes would leave the app
// blank for good. Nothing here logs the stored value.

/**
 * JSON storage over AsyncStorage whose reads never fail: an unreadable or
 * unparsable value reads as "nothing stored". The value is left in place; the
 * next change to the store overwrites it.
 */
export function safeJSONStorage<S>(storage: StateStorage = AsyncStorage): PersistStorage<S> {
  const inner = createJSONStorage<S>(() => storage);
  if (!inner) throw new Error('storage unavailable');
  return {
    async getItem(name) {
      try {
        return await inner.getItem(name);
      } catch {
        return null;
      }
    },
    setItem: (name, value) => inner.setItem(name, value),
    removeItem: (name) => inner.removeItem(name),
  };
}

const failed = new Set<string>();
const failureListeners = new Set<() => void>();

/**
 * The persist option onRehydrateStorage for a store named `name`. zustand
 * reports a failed load (for example a migrate that throws) only here and
 * never marks the store hydrated; this records the failure so the store
 * still counts as loaded, with the state it had (its defaults at start-up).
 */
export function loadFailureGuard<S>(name: string): (state: S) => (state?: S, error?: unknown) => void {
  return () => {
    failed.delete(name);
    return (_state, error) => {
      if (error === undefined) return;
      failed.add(name);
      for (const listener of [...failureListeners]) listener();
    };
  };
}

/** The part of a persisted zustand store this module needs. */
export interface PersistedStore {
  persist: {
    getOptions(): { name?: string };
    hasHydrated(): boolean;
    onFinishHydration(listener: () => void): () => void;
  };
}

/** True once the store has read its stored value, or has given up and kept its defaults. */
export function isStoreLoaded(store: PersistedStore): boolean {
  if (store.persist.hasHydrated()) return true;
  const name = store.persist.getOptions().name;
  return name !== undefined && failed.has(name);
}

/** Calls `listener` whenever the store finishes loading or fails to. Returns an unsubscribe function. */
export function onStoreLoaded(store: PersistedStore, listener: () => void): () => void {
  const offFinish = store.persist.onFinishHydration(listener);
  const onFailure = () => listener();
  failureListeners.add(onFailure);
  return () => {
    offFinish();
    failureListeners.delete(onFailure);
  };
}

/** Resolves once isStoreLoaded(store) is true. */
export function whenStoreLoaded(store: PersistedStore): Promise<void> {
  if (isStoreLoaded(store)) return Promise.resolve();
  return new Promise((resolve) => {
    const off = onStoreLoaded(store, () => {
      if (!isStoreLoaded(store)) return;
      off();
      resolve();
    });
  });
}
