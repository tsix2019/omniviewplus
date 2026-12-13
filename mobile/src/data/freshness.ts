/** Data older than this is labelled while a refresh is still running (spec 7.3). */
export const STALE_AFTER_MS = 60_000;

export type Freshness = { kind: 'fresh' } | { kind: 'offline' | 'failed' | 'refreshing'; updatedAt: number };

export interface FreshnessInput {
  /** dataUpdatedAt of the query; 0 when there is no data. */
  updatedAt: number;
  isFetching: boolean;
  isError: boolean;
  online: boolean;
  now: number;
}

/**
 * Whether a screen shows cached data that needs a note: offline first, then a
 * failed refresh, then old data (cold start) that is being refreshed. Without
 * data there is nothing to label: the screen shows its loading or error state.
 */
export function freshness(input: FreshnessInput): Freshness {
  const { updatedAt } = input;
  if (!Number.isFinite(updatedAt) || updatedAt <= 0) return { kind: 'fresh' };
  if (!input.online) return { kind: 'offline', updatedAt };
  if (input.isError) return { kind: 'failed', updatedAt };
  if (input.isFetching && input.now - updatedAt > STALE_AFTER_MS) return { kind: 'refreshing', updatedAt };
  return { kind: 'fresh' };
}
