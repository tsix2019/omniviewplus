import { whenStoreLoaded, type PersistedStore } from './persistSafety';

export type { PersistedStore };

/**
 * Resolves once a zustand persist store has read its saved state, or has
 * given up on a damaged value and kept its defaults (persistSafety), so code
 * outside React (background tasks, push handlers) never waits forever.
 */
export function whenHydrated(store: PersistedStore): Promise<void> {
  return whenStoreLoaded(store);
}
