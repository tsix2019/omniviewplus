import type { QueryClient } from '@tanstack/react-query';

import { hubQueryKey } from '@/api/query';
import { useHubs } from '@/stores/hubs';

import { currentOwner, ownerOf } from './owner';

// Where live events land: cached queries of the active hub (p4-03 amendment:
// merges only touch the current hub's and user's queries). Events come from
// the active hub's stream, so a query of another hub, of a signed-out hub, or
// fetched for another user or another install at the same address (its meta
// owner, see ./owner.ts) is never changed. The in-memory cache keeps such data
// in a few cases (p4-03 Task 3 concern 4); the owner check keeps events out of it.

/** The owner tag of `hubId` when it is the active, signed-in hub; otherwise null. */
function activeOwner(hubId: string | null): string | null {
  if (hubId === null) return null;
  const { activeHubId, hubs } = useHubs.getState();
  return activeHubId === hubId ? currentOwner(hubs, hubId) : null;
}

/**
 * Applies `update` to the cached query hubQueryKey(hubId, ...parts) when hubId
 * is the active hub and the query was fetched for the user signed in to it.
 * Never creates a query, and leaves it untouched (no re-render, same
 * dataUpdatedAt) when `update` returns the same data. An `update` that throws,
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
  } catch {
    // Never log: the error may quote the payload or the cached data.
    return false;
  }
  if (next === undefined || next === old) return false;
  client.setQueryData<T>(queryKey, next);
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
