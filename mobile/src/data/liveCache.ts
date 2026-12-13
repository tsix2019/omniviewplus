import type { QueryClient } from '@tanstack/react-query';

import { hubQueryKey } from '@/api/query';
import { useHubs } from '@/stores/hubs';

import { currentOwner, ownerOf } from './owner';
import { errorName } from './live';

// Where live events land: cached queries of the active hub (p4-03 amendment:
// merges only touch the current hub's and user's queries). Events come from
// the active hub's stream, so a query of another hub, of a signed-out hub, or
// fetched for another user or another install at the same address (its meta
// owner, see ./owner.ts) is never changed. When a hub's owner changes, its
// cached data is dropped and its owner tags are forgotten (a3013b5), and
// useHubStream reopens the stream for the new owner; the owner check here is
// the last line, for a query whose data arrived for an earlier owner.

/** The owner tag of `hubId` when it is the active, signed-in hub; otherwise null. */
function activeOwner(hubId: string | null): string | null {
  if (hubId === null) return null;
  const { activeHubId, hubs } = useHubs.getState();
  return activeHubId === hubId ? currentOwner(hubs, hubId) : null;
}

/**
 * Applies `update` to the cached query hubQueryKey(hubId, ...parts) when hubId
 * is the active hub and the query was fetched for the user signed in to it.
 * Never creates a query, and leaves it untouched (no re-render) when `update`
 * returns the same data. A merge keeps the query's dataUpdatedAt: that is the
 * time of the last full fetch, the age FreshnessBanner shows, and staleness
 * stays tied to it so the fields events never carry still get refetched. An `update` that throws,
 * for example on malformed cached data, changes nothing. Returns whether the
 * cache changed.
 */
export function mergeLive<T>(
  client: QueryClient,
  hubId: string | null,
  parts: readonly unknown[],
  update: (old: T) => T,
): boolean {
  const owner = activeOwner(hubId);
  if (owner === null || hubId === null) return false;
  const queryKey = hubQueryKey(hubId, ...parts);
  const query = client.getQueryCache().find<T>({ queryKey, exact: true });
  if (!query || ownerOf(query.meta) !== owner) return false;
  const old = query.state.data;
  if (old === undefined) return false;
  let next: T;
  try {
    next = update(old);
  } catch (err) {
    // Never log the message: it may quote the payload or the cached data.
    if (__DEV__) console.warn('live: merge failed', errorName(err));
    return false;
  }
  if (next === undefined || next === old) return false;
  client.setQueryData<T>(queryKey, next, { updatedAt: query.state.dataUpdatedAt });
  return true;
}

/**
 * Marks the active hub's queries under hubQueryKey(hubId, ...parts) stale and
 * refetches the ones on screen, for example after the stream reconnects.
 * Nothing happens for another hub or a signed-out one.
 */
export function invalidateLive(client: QueryClient, hubId: string | null, parts: readonly unknown[]): void {
  if (hubId === null || activeOwner(hubId) === null) return;
  void client.invalidateQueries({ queryKey: hubQueryKey(hubId, ...parts) });
}
