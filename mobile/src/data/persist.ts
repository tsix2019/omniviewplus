import AsyncStorage from '@react-native-async-storage/async-storage';
import { createAsyncStoragePersister } from '@tanstack/query-async-storage-persister';
import { hashKey, type DehydratedState, type Query } from '@tanstack/react-query';
import type {
  PersistedClient,
  Persister,
  PersistQueryClientProviderProps,
} from '@tanstack/react-query-persist-client';
import Constants from 'expo-constants';

import { CACHE_MAX_AGE_MS } from '@/api/query';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { isStoreLoaded, whenStoreLoaded } from '@/stores/persistSafety';

import { cacheMetaFor, currentOwner, ownerOf, stampOwner } from './owner';

// The query cache on disk (spec clarification 8: plain AsyncStorage, not
// encrypted, never leaves the phone: Android backup and device transfer
// exclude it, see plugins/withAndroidDataRules.js).
//
// What keeps it safe (p4-03 preflight C3, controller amendments):
// - Only successful queries of the kinds in PERSISTED_PARTS are written. The
//   hardware inventory (MAC and public IP addresses) never is, and the
//   agents' connection addresses (last_ip) are blanked before a write (P4-m),
//   as are probe settings (multistep credentials reach operators unmasked).
// - Every query names the hub user its data was fetched for (./owner.ts),
//   stamped when the data arrives. A query is written and restored only while
//   its hub is signed in with that same owner, and the check runs again at
//   write time, at restore time and whenever a hub is signed out, removed,
//   signed in as someone else or set up again at the same address (the stored
//   value is pruned at once, not only at the next throttled write).
// - Each entry lives at most CACHE_MAX_AGE_MS, whatever the last save.
// - Query keys hold the local hub id, never a token; the stored value is never
//   logged, and a damaged value is discarded without logging it.
// - A different app version or cache schema discards the whole cache (buster).

export const CACHE_STORAGE_KEY = 'ovp.queryCache.v1';

/** Bump when the shape of cached data changes in a way old caches cannot satisfy. */
const CACHE_SCHEMA = '1';

/**
 * Upper bound on the stored value, in UTF-16 code units. Android's
 * AsyncStorage cannot read back a value above about 2 MB (CursorWindow); this
 * stays below that even if every character took 3 bytes. The newest queries
 * are kept when the cache is larger.
 */
export const MAX_CACHE_CHARS = 512 * 1024;

/**
 * Query kinds (the part after the hub id) that are written to disk. Metric
 * and probe history are large and always refetched, status pages are admin
 * data, and the hardware inventory holds MAC and public IP addresses, so they
 * stay in memory.
 */
export const PERSISTED_PARTS: ReadonlySet<string> = new Set([
  'overview',
  'device',
  'deviceProbes',
  'deviceAlerts',
  'snapshot',
  'alerts',
  'alert',
  'attention',
  'probes',
  'me',
]);

export function shouldPersistKey(key: readonly unknown[]): boolean {
  return key[0] === 'hub' && typeof key[1] === 'string' && typeof key[2] === 'string' && PERSISTED_PARTS.has(key[2]);
}

function ownedNow(key: readonly unknown[], meta: unknown, hubs: readonly HubRecord[]): boolean {
  const owner = currentOwner(hubs, key[1]);
  return owner !== null && ownerOf(meta) === owner;
}

/**
 * Replaces TanStack's default rule (successful queries only), so the status
 * check is repeated here. Also requires the query to belong to the user now
 * signed in to its hub.
 */
export function shouldPersistQuery(query: Pick<Query, 'queryKey' | 'state' | 'meta'>): boolean {
  return (
    query.state.status === 'success' &&
    shouldPersistKey(query.queryKey) &&
    ownedNow(query.queryKey, query.meta, useHubs.getState().hubs)
  );
}

/** A new app version or cache schema starts with an empty cache. */
export function cacheBuster(appVersion: string | undefined): string {
  return `${appVersion ?? '0.0.0'}+${CACHE_SCHEMA}`;
}

type DehydratedQuery = DehydratedState['queries'][number];

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isKeptQuery(value: unknown, hubs: readonly HubRecord[], now: number): value is DehydratedQuery {
  if (!isObject(value) || !Array.isArray(value.queryKey) || !isObject(value.state)) return false;
  // A hash that does not match the key would put the data under another query.
  if (typeof value.queryHash !== 'string' || value.queryHash !== hashKey(value.queryKey)) return false;
  const { state } = value;
  // A success without data would reach screens as undefined (review M6).
  if (state.status !== 'success' || state.data === undefined) return false;
  // Each save renews the client's timestamp, so every entry has its own
  // lifetime (review M2). A missing time counts as too old.
  if (typeof state.dataUpdatedAt !== 'number' || now - state.dataUpdatedAt > CACHE_MAX_AGE_MS) return false;
  return shouldPersistKey(value.queryKey) && ownedNow(value.queryKey, value.meta, hubs);
}

/** A copy of `item` with last_ip blanked; `item` itself when there is no address to remove. */
function blankLastIp(item: unknown): unknown {
  return isObject(item) && typeof item.last_ip === 'string' && item.last_ip !== '' ? { ...item, last_ip: '' } : item;
}

/**
 * A copy of `item` with empty probe settings; `item` itself when they are
 * already empty. Operators and admins get multistep header values and bodies
 * unmasked (hub decision D10), and the app never shows them (preflight B9).
 */
function blankParams(item: unknown): unknown {
  if (!isObject(item) || !('params' in item)) return item;
  const { params } = item;
  return isObject(params) && Object.keys(params).length === 0 ? item : { ...item, params: {} };
}

/**
 * The query's data as it may be written to disk (controller decision P4-m):
 * the agents' connection addresses (`last_ip`, which may be a public address)
 * in the overview and device detail are blanked, and so are the settings of
 * listed probes (they may hold credentials). The in-memory query keeps them;
 * a restored entry shows '' or {} until it is fetched again. Data of an
 * unexpected shape is left as it is.
 */
function withoutAddresses(query: DehydratedQuery): DehydratedQuery {
  const data: unknown = query.state.data;
  if (!isObject(data)) return query;
  let next: Record<string, unknown> = data;
  const kind = query.queryKey[2];
  if (kind === 'overview' && Array.isArray(data.devices)) {
    const devices = data.devices.map(blankLastIp);
    if (devices.some((d, i) => d !== (data.devices as unknown[])[i])) next = { ...data, devices };
  } else if (kind === 'device') {
    const device = blankLastIp(data.device);
    if (device !== data.device) next = { ...data, device };
  } else if ((kind === 'probes' || kind === 'deviceProbes') && Array.isArray(data.items)) {
    const items = data.items.map(blankParams);
    if (items.some((p, i) => p !== (data.items as unknown[])[i])) next = { ...data, items };
  }
  return next === data ? query : { ...query, state: { ...query.state, data: next } };
}

/**
 * The part of a persisted client that may be shown to the hubs' current
 * users: well-formed, successful, persistable queries whose owner is the user
 * now signed in to their hub, without the agents' addresses. Null when the
 * value is not a persisted client at all. Mutations are never kept.
 */
export function filterPersistedClient(raw: unknown, hubs: readonly HubRecord[]): PersistedClient | null {
  if (!isObject(raw) || typeof raw.timestamp !== 'number' || typeof raw.buster !== 'string') return null;
  const state = raw.clientState;
  if (!isObject(state) || !Array.isArray(state.queries)) return null;
  const now = Date.now();
  const queries = state.queries
    .filter((q: unknown): q is DehydratedQuery => isKeptQuery(q, hubs, now))
    .map(withoutAddresses);
  return { timestamp: raw.timestamp, buster: raw.buster, clientState: { queries, mutations: [] } };
}

function updatedAt(query: DehydratedQuery): number {
  const value = query.state.dataUpdatedAt;
  return typeof value === 'number' ? value : 0;
}

/** JSON of `client`, dropping the oldest queries until it fits in MAX_CACHE_CHARS. */
function serializeWithinLimit(client: PersistedClient): string {
  const full = JSON.stringify(client);
  if (full.length <= MAX_CACHE_CHARS) return full;
  const empty = { ...client, clientState: { queries: [] as DehydratedQuery[], mutations: [] } };
  let total = JSON.stringify(empty).length;
  const newestFirst = [...client.clientState.queries].sort((a, b) => updatedAt(b) - updatedAt(a));
  for (const query of newestFirst) {
    // +1 for the separating comma.
    const size = JSON.stringify(query).length + 1;
    if (total + size > MAX_CACHE_CHARS) continue;
    empty.clientState.queries.push(query);
    total += size;
  }
  return JSON.stringify(empty);
}

/** Parses and filters a stored value; null when it is not a usable cache. Never logs the value. */
function parseStored(raw: string, hubs: readonly HubRecord[]): PersistedClient | null {
  let value: unknown;
  try {
    value = JSON.parse(raw);
  } catch {
    return null;
  }
  return filterPersistedClient(value, hubs);
}

/**
 * Gives each restored query the shared meta object useHubQuery renders with,
 * stamped with the owner checked above, so the restored data stays owned
 * (and is saved again) until it is refetched.
 */
function adoptOwners(client: PersistedClient): PersistedClient {
  const queries = client.clientState.queries.map((query) => {
    const hubId = query.queryKey[1] as string;
    stampOwner(query.queryHash, hubId, ownerOf(query.meta));
    return { ...query, meta: cacheMetaFor(query.queryHash, hubId) };
  });
  return { ...client, clientState: { ...client.clientState, queries } };
}

/** The part of AsyncStorage the cache needs (tests pass their own). */
export interface CacheStorage {
  getItem(key: string): Promise<string | null>;
  setItem(key: string, value: string): Promise<void>;
  removeItem(key: string): Promise<void>;
}

async function discard(storage: CacheStorage): Promise<void> {
  try {
    await storage.removeItem(CACHE_STORAGE_KEY);
  } catch {
    // Nothing more to do; the next write replaces it.
  }
}

export interface CachePersisterOptions {
  storage?: CacheStorage;
  /** Minimum time between two writes, in ms. Default 2000. */
  throttleTime?: number;
}

/**
 * The persister behind PersistQueryClientProvider: TanStack's AsyncStorage
 * persister, with the owner check at write time and a validating restore.
 */
export function createCachePersister(options: CachePersisterOptions = {}): Persister {
  const storage = options.storage ?? AsyncStorage;
  const inner = createAsyncStoragePersister({
    storage,
    key: CACHE_STORAGE_KEY,
    throttleTime: options.throttleTime ?? 2000,
    // Runs when the throttled write happens, so a user who changed since the
    // write was scheduled is seen here.
    serialize: (client) => {
      // Before the hub list is read every query would look unowned; writing
      // then would wipe the cache. A throw skips this write without logging.
      if (!isStoreLoaded(useHubs)) throw new Error('hub list not loaded');
      const kept = filterPersistedClient(client, useHubs.getState().hubs);
      if (!kept) throw new Error('not a persisted client');
      return serializeWithinLimit(kept);
    },
  });
  return {
    persistClient: (client) => inner.persistClient(client),
    async restoreClient() {
      // Owners are checked against the stored hub list.
      await whenStoreLoaded(useHubs);
      let raw: string | null;
      try {
        raw = await storage.getItem(CACHE_STORAGE_KEY);
      } catch {
        // For example a value too large to read back: start empty.
        await discard(storage);
        return undefined;
      }
      if (raw === null) return undefined;
      const client = parseStored(raw, useHubs.getState().hubs);
      if (!client) {
        await discard(storage);
        return undefined;
      }
      return adoptOwners(client);
    },
    removeClient: () => discard(storage),
  };
}

export const persister = createCachePersister();

export const persistOptions: PersistQueryClientProviderProps['persistOptions'] = {
  persister,
  maxAge: CACHE_MAX_AGE_MS,
  buster: cacheBuster(Constants.expoConfig?.version),
  dehydrateOptions: { shouldDehydrateQuery: shouldPersistQuery, shouldDehydrateMutation: () => false },
};

let pruning: Promise<void> = Promise.resolve();

// A read-modify-write: a throttled save that lands between the read and the
// write is overwritten with this older, filtered value. That only costs
// freshness (both paths drop the same owners); the next cache event saves
// again (review M1, accepted).
async function pruneOnce(storage: CacheStorage): Promise<void> {
  const raw = await storage.getItem(CACHE_STORAGE_KEY);
  if (raw === null) return;
  const client = parseStored(raw, useHubs.getState().hubs);
  if (!client) {
    await discard(storage);
    return;
  }
  await storage.setItem(CACHE_STORAGE_KEY, serializeWithinLimit(client));
}

/**
 * Rewrites the stored cache without the queries the hubs' current users may
 * not see. Runs one at a time; never rejects.
 */
export function prunePersistedCache(storage: CacheStorage = AsyncStorage): Promise<void> {
  pruning = pruning.then(
    () => pruneOnce(storage).catch(() => discard(storage)),
    () => undefined,
  );
  return pruning;
}

// A hub signed out, removed, or signed in as another user (or set up again at
// the same address): drop its data from disk now. The in-memory cache is
// cleared by @/api/session.
useHubs.subscribe((state, previous) => {
  const changed = previous.hubs.some((old) => {
    const before = currentOwner(previous.hubs, old.id);
    return before !== null && before !== currentOwner(state.hubs, old.id);
  });
  if (changed) void prunePersistedCache();
});
