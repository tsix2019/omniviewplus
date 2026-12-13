import AsyncStorage from '@react-native-async-storage/async-storage';
import { dehydrate, QueryClient } from '@tanstack/react-query';
import { persistQueryClientRestore, persistQueryClientSave } from '@tanstack/react-query-persist-client';
import { waitFor } from '@testing-library/react-native';

import { CACHE_MAX_AGE_MS, hubQueryKey, queryClient } from '@/api/query';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { mobileToken, newHub, widgetToken } from '@/test/fixtures';
import { resetTestState, seedHub } from '@/test/fakeHub';

import { cacheOwner } from '../owner';
import {
  CACHE_STORAGE_KEY,
  cacheBuster,
  createCachePersister,
  filterPersistedClient,
  MAX_CACHE_CHARS,
  persistOptions,
  shouldPersistKey,
  shouldPersistQuery,
} from '../persist';

const OVERVIEW = {
  summary: { total: 1, online: 1, offline: 0, never_connected: 0, firing_alerts: 0, failing_probes: 0 },
  groups: [],
  devices: [{ id: 1, name: 'nas-7f3a' }],
};
const INVENTORY = { hardware: { nics: [{ mac: 'de:ad:be:ef:00:01' }] }, netinfo: { public_ip: '203.0.113.9' } };

function newClient(): QueryClient {
  return new QueryClient({ defaultOptions: { queries: { retry: false, gcTime: Infinity } } });
}

/** Puts data in the cache the way useHubQuery does: hub-prefixed key, owner in meta. */
function seedQuery(client: QueryClient, hub: HubRecord, parts: readonly unknown[], data: unknown, updatedAt?: number) {
  const queryKey = hubQueryKey(hub.id, ...parts);
  client.getQueryCache().build(client, { queryKey, meta: { owner: cacheOwner(hub) } });
  client.setQueryData(queryKey, data, { updatedAt });
}

function currentHub(id: string): HubRecord {
  const hub = useHubs.getState().hubs.find((h) => h.id === id);
  if (!hub) throw new Error('hub missing');
  return hub;
}

const testPersister = () => createCachePersister({ throttleTime: 0 });

async function save(client: QueryClient, persister = testPersister()) {
  await persistQueryClientSave({
    queryClient: client,
    persister,
    buster: persistOptions.buster,
    dehydrateOptions: persistOptions.dehydrateOptions,
  });
}

async function restore(client: QueryClient, persister = testPersister()) {
  await persistQueryClientRestore({
    queryClient: client,
    persister,
    buster: persistOptions.buster,
    maxAge: persistOptions.maxAge,
  });
}

async function stored(): Promise<string | null> {
  return AsyncStorage.getItem(CACHE_STORAGE_KEY);
}

beforeEach(async () => {
  await resetTestState();
});

describe('shouldPersistKey', () => {
  it('keeps the light per-hub queries', () => {
    for (const part of ['overview', 'device', 'deviceProbes', 'deviceAlerts', 'snapshot', 'alerts', 'alert', 'attention', 'probes', 'me']) {
      expect([part, shouldPersistKey(['hub', 'h1', part, 1])]).toEqual([part, true]);
    }
  });

  // p4-03 preflight C3: the hardware inventory holds MAC and public IP addresses.
  it('never writes the hardware inventory to disk', () => {
    expect(shouldPersistKey(['hub', 'h1', 'inventory', 1])).toBe(false);
  });

  it('skips metric history, probe history, status pages and keys without a hub', () => {
    expect(shouldPersistKey(['hub', 'h1', 'metrics', 1, 'cpu', '24h'])).toBe(false);
    expect(shouldPersistKey(['hub', 'h1', 'probeHistory', 3])).toBe(false);
    expect(shouldPersistKey(['hub', 'h1', 'statusPages'])).toBe(false);
    expect(shouldPersistKey(['overview'])).toBe(false);
  });
});

describe('shouldPersistQuery', () => {
  it('only stores successful queries of the hub user that fetched them', async () => {
    const { hub } = await seedHub();
    const queryKey = ['hub', hub.id, 'overview'];
    const meta = { owner: cacheOwner(hub) };
    const query = (status: string, m: unknown) => ({ queryKey, meta: m, state: { status } }) as never;
    expect(shouldPersistQuery(query('success', meta))).toBe(true);
    expect(shouldPersistQuery(query('error', meta))).toBe(false);
    expect(shouldPersistQuery(query('pending', meta))).toBe(false);
    // Not written through useHubQuery, so nobody vouches for whose data it is.
    expect(shouldPersistQuery(query('success', undefined))).toBe(false);
    expect(shouldPersistQuery(query('success', { owner: cacheOwner({ ...hub, user: { ...hub.user, id: 2 } }) }))).toBe(false);
    expect(shouldPersistQuery({ queryKey: ['hub', 'gone', 'overview'], meta, state: { status: 'success' } } as never)).toBe(false);
  });

  it('stores nothing for a signed-out hub', async () => {
    const { hub } = await seedHub();
    await useHubs.getState().signOutHub(hub.id);
    const query = { queryKey: ['hub', hub.id, 'overview'], meta: { owner: cacheOwner(hub) }, state: { status: 'success' } };
    expect(shouldPersistQuery(query as never)).toBe(false);
  });
});

describe('persist options', () => {
  it('ties the cache to the app version and the cache schema, and keeps it for a week', () => {
    expect(cacheBuster('1.2.3')).toBe('1.2.3+1');
    expect(cacheBuster(undefined)).toBe('0.0.0+1');
    expect(persistOptions.buster).toBe('0.0.0-test+1');
    expect(persistOptions.maxAge).toBe(CACHE_MAX_AGE_MS);
    expect(CACHE_STORAGE_KEY).toBe('ovp.queryCache.v1');
  });

  it('does not garbage-collect cached data before it expires on disk', () => {
    expect(queryClient.getDefaultOptions().queries?.gcTime).toBeGreaterThanOrEqual(CACHE_MAX_AGE_MS);
  });
});

describe('the persisted cache', () => {
  it('restores what the same user saw, without tokens and without the inventory', async () => {
    const { hub } = await seedHub();
    const before = newClient();
    seedQuery(before, hub, ['overview'], OVERVIEW);
    seedQuery(before, hub, ['inventory', 1], INVENTORY);
    seedQuery(before, hub, ['metrics', 1, 'cpu', '1h'], { series: [] });
    await save(before);

    const raw = (await stored()) ?? '';
    expect(raw).toContain('nas-7f3a');
    for (const secret of [mobileToken(), widgetToken(), 'ovp_mob_', 'ovp_wgt_', 'de:ad:be:ef', '203.0.113.9']) {
      expect(raw).not.toContain(secret);
    }

    const after = newClient();
    await restore(after);
    expect(after.getQueryData(hubQueryKey(hub.id, 'overview'))).toEqual(OVERVIEW);
    expect(after.getQueryData(hubQueryKey(hub.id, 'inventory', 1))).toBeUndefined();
    expect(after.getQueryData(hubQueryKey(hub.id, 'metrics', 1, 'cpu', '1h'))).toBeUndefined();
  });

  it('never writes the agent connection addresses (last_ip) to disk, and keeps them in memory (P4-m)', async () => {
    const { hub } = await seedHub();
    const before = newClient();
    const overview = {
      ...OVERVIEW,
      devices: [
        { id: 1, name: 'nas-7f3a', last_ip: '198.51.100.23' },
        { id: 2, name: 'router-2b', last_ip: '2001:db8::17' },
      ],
    };
    const detail = { device: { id: 1, name: 'nas-7f3a', last_ip: '198.51.100.23' }, latest: [] };
    seedQuery(before, hub, ['overview'], overview);
    seedQuery(before, hub, ['device', 1], detail);
    await save(before);

    const raw = (await stored()) ?? '';
    expect(raw).toContain('router-2b');
    expect(raw).not.toContain('198.51.100.23');
    expect(raw).not.toContain('2001:db8::17');
    // Memory keeps the full value until the next fetch replaces it anyway.
    expect(before.getQueryData(hubQueryKey(hub.id, 'overview'))).toEqual(overview);
    expect(before.getQueryData(hubQueryKey(hub.id, 'device', 1))).toEqual(detail);

    const after = newClient();
    await restore(after);
    expect(after.getQueryData(hubQueryKey(hub.id, 'overview'))).toEqual({
      ...OVERVIEW,
      devices: [
        { id: 1, name: 'nas-7f3a', last_ip: '' },
        { id: 2, name: 'router-2b', last_ip: '' },
      ],
    });
    expect(after.getQueryData(hubQueryKey(hub.id, 'device', 1))).toEqual({
      device: { id: 1, name: 'nas-7f3a', last_ip: '' },
      latest: [],
    });
  });

  it('never writes probe settings to disk: multistep headers and bodies reach operators unmasked', async () => {
    const { hub } = await seedHub();
    const before = newClient();
    const secret = {
      steps: [{ method: 'POST', url: 'https://shop/login', headers: { Authorization: 'Bearer s3cr3t-hdr' }, body: 'pw=s3cr3t-body' }],
    };
    const probes = { items: [{ id: 3, name: 'login flow', kind: 'multistep', params: secret }, { id: 4, name: 'web' }], next_cursor: null };
    seedQuery(before, hub, ['probes', 'all'], probes);
    seedQuery(before, hub, ['deviceProbes', 4], { items: [{ id: 5, name: 'api', params: secret }], next_cursor: null });
    await save(before);

    const raw = (await stored()) ?? '';
    expect(raw).toContain('login flow');
    expect(raw).not.toContain('s3cr3t');
    // Memory keeps them; the app never shows them (preflight B9, D10).
    expect(before.getQueryData(hubQueryKey(hub.id, 'probes', 'all'))).toEqual(probes);

    const after = newClient();
    await restore(after);
    expect(after.getQueryData(hubQueryKey(hub.id, 'probes', 'all'))).toEqual({
      items: [{ id: 3, name: 'login flow', kind: 'multistep', params: {} }, { id: 4, name: 'web' }],
      next_cursor: null,
    });
    expect(after.getQueryData(hubQueryKey(hub.id, 'deviceProbes', 4))).toEqual({
      items: [{ id: 5, name: 'api', params: {} }],
      next_cursor: null,
    });
  });

  it('leaves malformed probe lists to the other checks instead of failing the write', async () => {
    const { hub } = await seedHub();
    const client = newClient();
    seedQuery(client, hub, ['probes', 'all'], { items: [null, 3, { id: 1, params: 'x' }] });
    seedQuery(client, hub, ['deviceProbes', 4], { items: 'none' });
    await save(client);
    const after = newClient();
    await restore(after);
    expect(after.getQueryData(hubQueryKey(hub.id, 'probes', 'all'))).toEqual({ items: [null, 3, { id: 1, params: {} }] });
    expect(after.getQueryData(hubQueryKey(hub.id, 'deviceProbes', 4))).toEqual({ items: 'none' });
  });

  it('blanks last_ip in a cache written before P4-m when it is read or rewritten', async () => {
    const { hub } = await seedHub();
    const client = newClient();
    seedQuery(client, hub, ['device', 1], { device: { id: 1, last_ip: '198.51.100.23' }, latest: [] });
    const old = dehydrate(client, { shouldDehydrateQuery: () => true });
    const raw = { timestamp: Date.now(), buster: persistOptions.buster, clientState: old };
    expect(JSON.stringify(filterPersistedClient(raw, useHubs.getState().hubs))).not.toContain('198.51.100.23');
  });

  it('leaves malformed device and overview data to the other checks instead of failing the write', async () => {
    const { hub } = await seedHub();
    const client = newClient();
    seedQuery(client, hub, ['overview'], { devices: [null, 3, { id: 1, last_ip: 7 }] });
    seedQuery(client, hub, ['device', 1], { device: null });
    seedQuery(client, hub, ['device', 2], 'text');
    await save(client);
    const after = newClient();
    await restore(after);
    expect(after.getQueryData(hubQueryKey(hub.id, 'overview'))).toEqual({ devices: [null, 3, { id: 1, last_ip: 7 }] });
    expect(after.getQueryData(hubQueryKey(hub.id, 'device', 2))).toBe('text');
  });

  it('never shows one user the data another user cached on the same hub', async () => {
    const { hub } = await seedHub();
    const before = newClient();
    seedQuery(before, hub, ['overview'], OVERVIEW);
    await save(before);

    // The app was killed before the throttled write after the switch ran:
    // the disk still holds the first user's data.
    useHubs.setState((state) => ({
      hubs: state.hubs.map((h) => (h.id === hub.id ? { ...h, user: { id: 2, username: 'viewer', role: 'viewer' } } : h)),
    }));
    const after = newClient();
    await restore(after);
    expect(after.getQueryData(hubQueryKey(hub.id, 'overview'))).toBeUndefined();
  });

  it('drops data of a hub that was set up again at the same address', async () => {
    const { hub } = await seedHub();
    const before = newClient();
    seedQuery(before, hub, ['overview'], OVERVIEW);
    await save(before);
    useHubs.getState().updateHub(hub.id, { instanceId: 'e'.repeat(32) });
    const after = newClient();
    await restore(after);
    expect(after.getQueryData(hubQueryKey(hub.id, 'overview'))).toBeUndefined();
  });

  it('checks the owner again when the write runs, not when it was scheduled', async () => {
    const { hub } = await seedHub();
    const client = newClient();
    seedQuery(client, hub, ['overview'], OVERVIEW);
    const persister = testPersister();
    // What a throttled save holds: dehydrated while the first user was signed in.
    const scheduled = {
      timestamp: Date.now(),
      buster: cacheBuster('0.0.0-test'),
      clientState: dehydrate(client, persistOptions.dehydrateOptions),
    };
    expect(JSON.stringify(scheduled)).toContain('nas-7f3a');
    await useHubs.getState().addHub({ ...newHub(hub.baseUrl, 'b'), user: { id: 2, username: 'other', role: 'viewer' } });
    await persister.persistClient(scheduled);
    expect((await stored()) ?? '').not.toContain('nas-7f3a');
  });

  it('removes a hub from disk as soon as it is signed out', async () => {
    const { hub } = await seedHub();
    const client = newClient();
    seedQuery(client, hub, ['overview'], OVERVIEW);
    await save(client);
    expect(await stored()).toContain('nas-7f3a');
    await useHubs.getState().signOutHub(hub.id);
    await waitFor(async () => expect((await stored()) ?? '').not.toContain('nas-7f3a'));
  });

  it('removes a hub from disk as soon as it is removed, and keeps the other hubs', async () => {
    const first = await seedHub({}, { baseUrl: 'https://a.example.com' });
    const second = await seedHub({}, { baseUrl: 'https://b.example.com' });
    const client = newClient();
    seedQuery(client, currentHub(first.hub.id), ['overview'], { ...OVERVIEW, groups: ['first-hub'] });
    seedQuery(client, currentHub(second.hub.id), ['overview'], { ...OVERVIEW, groups: ['second-hub'] });
    await save(client);
    await useHubs.getState().removeHub(first.hub.id);
    await waitFor(async () => expect((await stored()) ?? '').not.toContain('first-hub'));
    expect(await stored()).toContain('second-hub');
  });

  it('removes a hub from disk when another user signs in to it', async () => {
    const { hub } = await seedHub();
    const client = newClient();
    seedQuery(client, hub, ['overview'], OVERVIEW);
    await save(client);
    await useHubs.getState().addHub({ ...newHub(hub.baseUrl, 'b'), user: { id: 2, username: 'other', role: 'viewer' } });
    await waitFor(async () => expect((await stored()) ?? '').not.toContain('nas-7f3a'));
  });

  it('keeps the newest queries when the cache would grow too large for one storage value', async () => {
    const { hub } = await seedHub();
    const client = newClient();
    const now = Date.now();
    const big = (tag: string) => ({ tag, pad: 'x'.repeat(Math.floor(MAX_CACHE_CHARS / 3)) });
    seedQuery(client, hub, ['device', 1], big('oldest'), now - 4000);
    seedQuery(client, hub, ['device', 2], big('middle'), now - 3000);
    seedQuery(client, hub, ['device', 3], big('newest'), now - 2000);
    seedQuery(client, hub, ['device', 4], big('latest'), now - 1000);
    await save(client);
    const raw = (await stored()) ?? '';
    expect(raw.length).toBeLessThanOrEqual(MAX_CACHE_CHARS);
    expect(raw).toContain('latest');
    expect(raw).toContain('newest');
    expect(raw).not.toContain('oldest');
  });
});

describe('restoring a damaged or outdated cache', () => {
  let errors: jest.SpyInstance;
  let warnings: jest.SpyInstance;

  beforeEach(() => {
    errors = jest.spyOn(console, 'error').mockImplementation(() => {});
    warnings = jest.spyOn(console, 'warn').mockImplementation(() => {});
  });

  afterEach(() => {
    errors.mockRestore();
    warnings.mockRestore();
  });

  it.each([
    ['not JSON', '{"timestamp": 1, nas-7f3a'],
    ['not an object', '"nas-7f3a"'],
    ['no timestamp', JSON.stringify({ buster: '0.0.0-test+1', clientState: { queries: [], mutations: [] } })],
    ['no query list', JSON.stringify({ timestamp: 1, buster: '0.0.0-test+1', clientState: {} })],
  ])('discards a value that is %s, without logging it', async (_name, value) => {
    await seedHub();
    await AsyncStorage.setItem(CACHE_STORAGE_KEY, value);
    const client = newClient();
    await restore(client);
    expect(client.getQueryCache().getAll()).toHaveLength(0);
    expect(await stored()).toBeNull();
    expect(errors).not.toHaveBeenCalled();
    expect(warnings).not.toHaveBeenCalled();
  });

  it('discards a cache written by another app version or cache schema', async () => {
    const { hub } = await seedHub();
    const before = newClient();
    seedQuery(before, hub, ['overview'], OVERVIEW);
    const persister = testPersister();
    await persistQueryClientSave({
      queryClient: before,
      persister,
      buster: cacheBuster('0.5.0'),
      dehydrateOptions: persistOptions.dehydrateOptions,
    });
    expect(await stored()).toContain('nas-7f3a');
    const after = newClient();
    await restore(after, persister);
    expect(after.getQueryData(hubQueryKey(hub.id, 'overview'))).toBeUndefined();
    expect(await stored()).toBeNull();
  });

  it('drops single entries that are malformed or not vouched for, and keeps the rest', async () => {
    const { hub } = await seedHub();
    const owner = cacheOwner(hub);
    const good = {
      queryKey: ['hub', hub.id, 'overview'],
      queryHash: JSON.stringify(['hub', hub.id, 'overview']),
      meta: { owner },
      state: { status: 'success', data: OVERVIEW, dataUpdatedAt: Date.now() },
    };
    const raw = {
      timestamp: Date.now(),
      buster: persistOptions.buster,
      clientState: {
        mutations: [{ mutationKey: ['x'] }],
        queries: [
          good,
          { ...good, meta: undefined, queryKey: ['hub', hub.id, 'me'], queryHash: 'a' },
          { ...good, queryKey: ['hub', hub.id, 'inventory', 1], queryHash: 'b' },
          { ...good, state: { status: 'error' }, queryKey: ['hub', hub.id, 'attention'], queryHash: 'c' },
          { ...good, queryKey: 'hub', queryHash: 'd' },
          { ...good, queryHash: 7 },
          null,
        ],
      },
    };
    const restored = filterPersistedClient(raw, useHubs.getState().hubs);
    expect(restored?.clientState.queries.map((q) => q.queryKey)).toEqual([good.queryKey]);
    expect(restored?.clientState.mutations).toEqual([]);
  });
});

describe('entries a restore must not bring back', () => {
  function entry(hub: HubRecord, parts: readonly unknown[], state: Record<string, unknown>) {
    const queryKey = hubQueryKey(hub.id, ...parts);
    return { queryKey, queryHash: JSON.stringify(queryKey), meta: { owner: cacheOwner(hub) }, state };
  }

  function client(queries: unknown[]) {
    return { timestamp: Date.now(), buster: persistOptions.buster, clientState: { queries, mutations: [] } };
  }

  // Review M6: a success entry without data would reach screens as undefined.
  it('drops a successful entry that has no data', async () => {
    const { hub } = await seedHub();
    const restored = filterPersistedClient(
      client([entry(hub, ['me'], { status: 'success', dataUpdatedAt: Date.now() })]),
      useHubs.getState().hubs,
    );
    expect(restored?.clientState.queries).toEqual([]);
  });

  // Review M2: every save renews the client timestamp, so each entry needs its own age limit.
  it('drops an entry older than the cache lifetime, however recent the last save', async () => {
    const { hub } = await seedHub();
    const old = entry(hub, ['device', 1], { status: 'success', data: { tag: 'stale' }, dataUpdatedAt: Date.now() - CACHE_MAX_AGE_MS - 1 });
    const fresh = entry(hub, ['device', 2], { status: 'success', data: { tag: 'fresh' }, dataUpdatedAt: Date.now() - 1000 });
    const restored = filterPersistedClient(client([old, fresh]), useHubs.getState().hubs);
    expect(restored?.clientState.queries.map((q) => q.queryKey)).toEqual([fresh.queryKey]);
  });
});
