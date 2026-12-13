import { useHubs, type HubRecord } from '@/stores/hubs';

/**
 * Whose data a cached query holds. The persisted cache (./persist.ts) writes
 * and restores a query only while the hub in its key is signed in with the
 * same owner, and live patches only touch queries with the current owner. So
 * a different user, or a hub set up again at the same address, never sees
 * data cached for the previous one. Never put a token in here.
 */
export function cacheOwner(hub: Pick<HubRecord, 'baseUrl' | 'instanceId' | 'user'>): string {
  return JSON.stringify([hub.baseUrl, hub.instanceId, hub.user.id]);
}

/** The owner tag of hub `hubId` while it is signed in; null when it is gone or signed out. */
export function currentOwner(hubs: readonly HubRecord[], hubId: unknown): string | null {
  const hub = hubs.find((h) => h.id === hubId);
  return hub && !hub.signedOut ? cacheOwner(hub) : null;
}

/** The owner a query's meta names, if any. */
export function ownerOf(meta: unknown): string | null {
  if (typeof meta !== 'object' || meta === null) return null;
  const owner = (meta as { owner?: unknown }).owner;
  return typeof owner === 'string' ? owner : null;
}

// ---------------------------------------------------------------------------
// The owner is stamped when data arrives, never from render options (review I1)

/** A query's meta object. useHubQuery passes the same object on every render. */
export interface CacheMeta {
  owner?: string;
  [key: string]: unknown;
}

const metas = new Map<string, { hubId: string; meta: CacheMeta }>();

/**
 * The one meta object of a query (by query hash). TanStack copies an
 * observer's options onto the query on every render; handing it this shared
 * object means a render can never change whose data the query is said to hold.
 * Only stampOwner does that.
 */
export function cacheMetaFor(queryHash: string, hubId: string): CacheMeta {
  const entry = metas.get(queryHash);
  if (entry && entry.hubId === hubId) return entry.meta;
  const meta: CacheMeta = {};
  metas.set(queryHash, { hubId, meta });
  return meta;
}

/**
 * Records whose data a query now holds: call when the data arrives, with the
 * owner the request was made for. A null owner (the user changed while the
 * request ran) leaves the query without an owner, so it is neither written to
 * disk nor patched live until it is fetched again.
 */
export function stampOwner(queryHash: string, hubId: string, owner: string | null): void {
  const meta = cacheMetaFor(queryHash, hubId);
  if (owner === null) delete meta.owner;
  else meta.owner = owner;
}

/** Forgets the owners of every query of a hub. Queries still holding the old meta lose their owner too. */
export function forgetHubOwners(hubId: string): void {
  for (const [hash, entry] of metas) {
    if (entry.hubId !== hubId) continue;
    delete entry.meta.owner;
    metas.delete(hash);
  }
}

// A hub signed out, removed, signed in as another user or set up again at the
// same address: none of its cached data belongs to the new owner.
useHubs.subscribe((state, previous) => {
  for (const old of previous.hubs) {
    const before = currentOwner(previous.hubs, old.id);
    if (before !== null && before !== currentOwner(state.hubs, old.id)) forgetHubOwners(old.id);
  }
});

/** Forgets every meta object, as a fresh start of the app would. */
export function __resetCacheMetasForTests(): void {
  metas.clear();
}
