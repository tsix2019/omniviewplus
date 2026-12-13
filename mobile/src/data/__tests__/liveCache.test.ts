import type { QueryClient } from '@tanstack/react-query';

import { hubQueryKey } from '@/api/query';
import type { Overview } from '@/api/types';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { resetTestState, seedHub, testQueryClient } from '@/test/fakeHub';
import { newHub } from '@/test/fixtures';

import { keys } from '../keys';
import { invalidateLive, mergeLive } from '../liveCache';
import { cacheOwner } from '../owner';

const OVERVIEW: Overview = {
  summary: { total: 0, online: 0, offline: 0, never_connected: 0, firing_alerts: 0, failing_probes: 0 },
  groups: [],
  devices: [],
};

const CHANGED: Overview = { ...OVERVIEW, groups: ['lab'] };

/** Puts `data` into the cache the way useHubQuery does: under the hub's key, tagged with its owner. */
function seed(client: QueryClient, hub: HubRecord, data: Overview, owner: string | null = cacheOwner(hub)) {
  const queryKey = hubQueryKey(hub.id, ...keys.overview());
  client.getQueryCache().build(client, { queryKey, meta: owner === null ? undefined : { owner } });
  client.setQueryData(queryKey, data, { updatedAt: 1000 });
  return queryKey;
}

beforeEach(async () => {
  await resetTestState();
});

describe('mergeLive', () => {
  it('updates a query of the active hub that belongs to the signed-in user', async () => {
    const { hub } = await seedHub();
    const client = testQueryClient();
    const key = seed(client, hub, OVERVIEW);
    expect(mergeLive<Overview>(client, hub.id, keys.overview(), () => CHANGED)).toBe(true);
    expect(client.getQueryData(key)).toEqual(CHANGED);
  });

  // Review M1: the age the freshness banner shows is the last full fetch.
  it('keeps the time of the last fetch', async () => {
    const { hub } = await seedHub();
    const client = testQueryClient();
    const key = seed(client, hub, OVERVIEW);
    mergeLive<Overview>(client, hub.id, keys.overview(), () => CHANGED);
    expect(client.getQueryState(key)?.dataUpdatedAt).toBe(1000);
  });

  it('leaves a query alone when the update returns the same data', async () => {
    const { hub } = await seedHub();
    const client = testQueryClient();
    const key = seed(client, hub, OVERVIEW);
    expect(mergeLive<Overview>(client, hub.id, keys.overview(), (old) => old)).toBe(false);
    expect(client.getQueryState(key)?.dataUpdatedAt).toBe(1000);
  });

  it('never creates a query', async () => {
    const { hub } = await seedHub();
    const client = testQueryClient();
    expect(mergeLive<Overview>(client, hub.id, keys.overview(), () => CHANGED)).toBe(false);
    expect(client.getQueryCache().getAll()).toHaveLength(0);
  });

  it('does not touch another hub than the active one', async () => {
    const { hub: first } = await seedHub();
    const client = testQueryClient();
    const key = seed(client, first, OVERVIEW);
    await useHubs.getState().addHub(newHub('https://other.example.com', 'b'));
    expect(useHubs.getState().activeHubId).not.toBe(first.id);
    expect(mergeLive<Overview>(client, first.id, keys.overview(), () => CHANGED)).toBe(false);
    expect(client.getQueryData(key)).toBe(OVERVIEW);
  });

  it('does not touch a signed-out hub', async () => {
    const { hub } = await seedHub();
    const client = testQueryClient();
    const key = seed(client, hub, OVERVIEW);
    await useHubs.getState().signOutHub(hub.id);
    expect(mergeLive<Overview>(client, hub.id, keys.overview(), () => CHANGED)).toBe(false);
    expect(client.getQueryData(key)).toBe(OVERVIEW);
  });

  it("does not touch data fetched for another user or another hub install at the same address", async () => {
    const { hub } = await seedHub({}, { userId: 7 });
    const client = testQueryClient();
    const other = cacheOwner({ ...hub, user: { ...hub.user, id: 8 } });
    const key = seed(client, hub, OVERVIEW, other);
    expect(mergeLive<Overview>(client, hub.id, keys.overview(), () => CHANGED)).toBe(false);

    seed(client, hub, OVERVIEW);
    useHubs.getState().updateHub(hub.id, { instanceId: 'e'.repeat(32) });
    expect(mergeLive<Overview>(client, hub.id, keys.overview(), () => CHANGED)).toBe(false);
    expect(client.getQueryData(key)).toBe(OVERVIEW);
  });

  it('does not touch a query without an owner', async () => {
    const { hub } = await seedHub();
    const client = testQueryClient();
    const key = seed(client, hub, OVERVIEW, null);
    expect(mergeLive<Overview>(client, hub.id, keys.overview(), () => CHANGED)).toBe(false);
    expect(client.getQueryData(key)).toBe(OVERVIEW);
  });

  it('keeps the cached data when the update throws', async () => {
    const { hub } = await seedHub();
    const client = testQueryClient();
    const key = seed(client, hub, OVERVIEW);
    const warn = jest.spyOn(console, 'warn').mockImplementation(() => undefined);
    expect(
      mergeLive<Overview>(client, hub.id, keys.overview(), () => {
        throw new TypeError('malformed cache payload-text');
      }),
    ).toBe(false);
    expect(client.getQueryData(key)).toBe(OVERVIEW);
    // Development builds name the error type, never its message.
    expect(warn).toHaveBeenCalledWith('live: merge failed', 'TypeError');
    expect(JSON.stringify(warn.mock.calls)).not.toContain('payload-text');
    warn.mockRestore();
  });

  it('does nothing without a hub', () => {
    const client = testQueryClient();
    expect(mergeLive<Overview>(client, null, keys.overview(), () => CHANGED)).toBe(false);
  });
});

describe('invalidateLive', () => {
  it('invalidates the queries of the active hub under the given parts', async () => {
    const { hub } = await seedHub();
    const client = testQueryClient();
    const key = seed(client, hub, OVERVIEW);
    invalidateLive(client, hub.id, keys.overview());
    expect(client.getQueryState(key)?.isInvalidated).toBe(true);
  });

  it('leaves other hubs and signed-out hubs alone', async () => {
    const { hub: first } = await seedHub();
    const client = testQueryClient();
    const key = seed(client, first, OVERVIEW);
    await useHubs.getState().addHub(newHub('https://other.example.com', 'b'));
    invalidateLive(client, first.id, keys.overview());
    expect(client.getQueryState(key)?.isInvalidated).toBe(false);

    useHubs.getState().setActiveHub(first.id);
    await useHubs.getState().signOutHub(first.id);
    invalidateLive(client, first.id, keys.overview());
    invalidateLive(client, null, keys.overview());
    expect(client.getQueryState(key)?.isInvalidated).toBe(false);
  });
});
