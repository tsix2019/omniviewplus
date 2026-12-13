import type { HubRecord } from '@/stores/hubs';

/**
 * Whose data a cached query holds. useHubQuery puts it in the query's meta
 * ({ owner }) when it fetches; the persisted cache (./persist.ts) writes and
 * restores a query only while the hub in its key is signed in with the same
 * owner. So a different user, or a hub set up again at the same address,
 * never sees data cached for the previous one. Never put a token in here.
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
