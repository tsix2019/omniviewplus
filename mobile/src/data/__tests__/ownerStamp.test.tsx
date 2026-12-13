import AsyncStorage from '@react-native-async-storage/async-storage';
import { QueryClientProvider, type QueryClient } from '@tanstack/react-query';
import { persistQueryClientRestore, persistQueryClientSave } from '@tanstack/react-query-persist-client';
import { act, renderHook, waitFor } from '@testing-library/react-native';
import type { ReactNode } from 'react';

import { hubQueryKey, queryClient } from '@/api/query';
import { useHubs } from '@/stores/hubs';
import { fakeResponse, newHub } from '@/test/fixtures';
import { resetTestState, seedHub, testQueryClient, type FakeHub } from '@/test/fakeHub';
import { hangingResponse } from '@/test/hang';

import { fetchOverview } from '../fetchers';
import { keys } from '../keys';
import { __resetCacheMetasForTests, cacheOwner } from '../owner';
import { CACHE_STORAGE_KEY, createCachePersister, persistOptions, shouldPersistQuery } from '../persist';
import { useHubQuery } from '../useHubQuery';

// Review I1: whose data a query holds is decided when the data arrives, never
// by whoever renders the query later.

const NEW_INSTANCE = 'e'.repeat(32);

function overview(tag: string) {
  return {
    summary: { total: 0, online: 0, offline: 0, never_connected: 0, firing_alerts: 0, failing_probes: 0 },
    groups: [tag],
    devices: [],
  };
}

function wrapperFor(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  };
}

const persister = () => createCachePersister({ throttleTime: 0 });

async function save(client: QueryClient) {
  await persistQueryClientSave({
    queryClient: client,
    persister: persister(),
    buster: persistOptions.buster,
    dehydrateOptions: persistOptions.dehydrateOptions,
  });
}

async function stored(): Promise<string> {
  return (await AsyncStorage.getItem(CACHE_STORAGE_KEY)) ?? '';
}

function allData(client: QueryClient): string {
  return JSON.stringify(client.getQueryCache().getAll().map((q) => q.state.data));
}

/** Overview answers 'old-instance' first, then 'new-instance'. */
async function seedTwoAnswers(): Promise<FakeHub> {
  let calls = 0;
  return seedHub({
    'GET /api/v1/overview': () => ({ body: overview(calls++ === 0 ? 'old-instance' : 'new-instance') }),
  });
}

/** Makes the next request hang until the returned function answers it. */
function holdNextRequest(fake: FakeHub, body: unknown): () => void {
  let answer: () => void = () => {};
  fake.fetch.mockImplementationOnce(
    () => new Promise((resolve) => (answer = () => resolve(fakeResponse(200, body)))),
  );
  return () => answer();
}

beforeEach(async () => {
  await resetTestState();
  queryClient.clear();
});

afterEach(() => {
  queryClient.clear();
});

describe('the owner of cached data', () => {
  it('drops a reinstalled hub’s old data from memory and disk, even with the same user id', async () => {
    const fake = await seedTwoAnswers();
    const view = await renderHook(() => useHubQuery(keys.overview(), fetchOverview), {
      wrapper: wrapperFor(queryClient),
    });
    await waitFor(() => expect(view.result.current.isSuccess).toBe(true));
    await save(queryClient);
    expect(await stored()).toContain('old-instance');

    // Re-paired after the hub was set up again at the same address: same hub
    // id (same address), same user id, new instance id.
    await act(async () => {
      await useHubs.getState().addHub({ ...newHub(fake.hub.baseUrl, 'b'), instanceId: NEW_INSTANCE });
    });
    await view.rerender({});
    await waitFor(() => expect(allData(queryClient)).toContain('new-instance'));
    await save(queryClient);

    expect(allData(queryClient)).not.toContain('old-instance');
    expect(await stored()).not.toContain('old-instance');
    await view.unmount();
  });

  it('is not moved to a new owner by a render', async () => {
    const fake = await seedTwoAnswers();
    const client = testQueryClient(); // not cleared by @/api/session
    const view = await renderHook(() => useHubQuery(keys.overview(), fetchOverview), { wrapper: wrapperFor(client) });
    await waitFor(() => expect(view.result.current.isSuccess).toBe(true));
    const query = client.getQueryCache().find({ queryKey: hubQueryKey(fake.hub.id, 'overview') });
    expect(query?.meta).toEqual({ owner: cacheOwner(fake.hub) });

    fake.fetch.mockImplementation(() => hangingResponse());
    await act(async () => {
      useHubs.getState().updateHub(fake.hub.id, { instanceId: NEW_INSTANCE });
    });
    await view.rerender({});

    expect(query?.state.data).toEqual(overview('old-instance'));
    expect(query?.meta?.owner).toBeUndefined();
    expect(shouldPersistQuery(query as never)).toBe(false);
    await save(client);
    expect(await stored()).not.toContain('old-instance');
    await view.unmount();
  });

  it('leaves data unowned when the owner changed while the request ran', async () => {
    const fake = await seedHub();
    const answer = holdNextRequest(fake, overview('during-change'));
    const client = testQueryClient();
    const view = await renderHook(() => useHubQuery(keys.overview(), fetchOverview), { wrapper: wrapperFor(client) });
    await waitFor(() => expect(fake.fetch).toHaveBeenCalledTimes(1));
    useHubs.getState().updateHub(fake.hub.id, { instanceId: NEW_INSTANCE });
    await act(async () => answer());
    const query = client.getQueryCache().find({ queryKey: hubQueryKey(fake.hub.id, 'overview') });
    await waitFor(() => expect(query?.state.status).toBe('success'));
    expect(query?.meta?.owner).toBeUndefined();
    await save(client);
    expect(await stored()).not.toContain('during-change');
    await view.unmount();
  });

  it('keeps restored data owned through later renders and saves, before any refetch', async () => {
    const fake = await seedTwoAnswers();
    const first = testQueryClient();
    const before = await renderHook(() => useHubQuery(keys.overview(), fetchOverview), { wrapper: wrapperFor(first) });
    await waitFor(() => expect(before.result.current.isSuccess).toBe(true));
    await save(first);
    await before.unmount();

    // Cold start offline: a new process (no meta objects yet), restore, render, nothing answers.
    __resetCacheMetasForTests();
    fake.fetch.mockImplementation(() => hangingResponse());
    const second = testQueryClient();
    await persistQueryClientRestore({ queryClient: second, persister: persister(), buster: persistOptions.buster });
    const after = await renderHook(() => useHubQuery(keys.overview(), fetchOverview), { wrapper: wrapperFor(second) });
    expect(after.result.current.data).toEqual(overview('old-instance'));
    await save(second);
    expect(await stored()).toContain('old-instance');
    await after.unmount();
  });

  // Preflight review M5: a sign-out during a request drops its answer.
  it('drops the answer of a request that was running when the hub signed out', async () => {
    const fake = await seedHub();
    const answer = holdNextRequest(fake, overview('late-answer'));
    const view = await renderHook(() => useHubQuery(keys.overview(), fetchOverview), {
      wrapper: wrapperFor(queryClient),
    });
    await waitFor(() => expect(fake.fetch).toHaveBeenCalledTimes(1));
    await act(async () => {
      await useHubs.getState().signOutHub(fake.hub.id);
    });
    await act(async () => answer());
    expect(allData(queryClient)).not.toContain('late-answer');
    await view.unmount();
  });
});
