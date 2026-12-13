import { QueryClientProvider } from '@tanstack/react-query';
import { renderHook, waitFor } from '@testing-library/react-native';
import type { ReactNode } from 'react';

import { useHubs } from '@/stores/hubs';
import { resetTestState, seedHub, testQueryClient } from '@/test/fakeHub';
import { mobileToken } from '@/test/fixtures';

import { fetchOverview } from '../fetchers';
import { keys } from '../keys';
import { cacheOwner } from '../owner';
import { useActiveHubId, useHubQuery } from '../useHubQuery';

const OVERVIEW = {
  summary: { total: 0, online: 0, offline: 0, never_connected: 0, firing_alerts: 0, failing_probes: 0 },
  groups: [],
  devices: [],
};

function wrapperFor(client = testQueryClient()) {
  return {
    client,
    wrapper: ({ children }: { children: ReactNode }) => <QueryClientProvider client={client}>{children}</QueryClientProvider>,
  };
}

beforeEach(async () => {
  await resetTestState();
});

describe('useHubQuery', () => {
  it('fetches from the active hub under a hub-prefixed key', async () => {
    const fake = await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW } });
    const { client, wrapper } = wrapperFor();
    const view = await renderHook(() => useHubQuery(keys.overview(), fetchOverview), { wrapper });
    await waitFor(() => expect(view.result.current.isSuccess).toBe(true));
    expect(view.result.current.data).toEqual(OVERVIEW);
    expect(client.getQueryData(['hub', fake.hub.id, 'overview'])).toEqual(OVERVIEW);
  });

  it('tags the cached query with the user it was fetched for, and keeps tokens out of the key', async () => {
    const fake = await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW } });
    const { client, wrapper } = wrapperFor();
    const view = await renderHook(() => useHubQuery(keys.overview(), fetchOverview), { wrapper });
    await waitFor(() => expect(view.result.current.isSuccess).toBe(true));
    const query = client.getQueryCache().find({ queryKey: ['hub', fake.hub.id, 'overview'] });
    expect(query?.meta).toEqual({ owner: cacheOwner(fake.hub) });
    expect(JSON.stringify(query?.queryKey)).not.toContain(mobileToken());
    expect(JSON.stringify(query?.meta)).not.toContain('ovp_');
  });

  it('does not fetch without a usable hub', async () => {
    const fake = await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW } });
    await useHubs.getState().signOutHub(fake.hub.id);
    const { wrapper } = wrapperFor();
    const view = await renderHook(() => useHubQuery(keys.overview(), fetchOverview), { wrapper });
    expect(view.result.current.fetchStatus).toBe('idle');
    expect(fake.fetch).not.toHaveBeenCalled();
  });

  // The client's default (10 s in src/api/query.ts) applies unless a query
  // sets its own; an explicit undefined used to make every query stale at once.
  it("keeps the client's default staleTime unless the query sets one", async () => {
    await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW } });
    const client = testQueryClient();
    client.setDefaultOptions({ queries: { ...client.getDefaultOptions().queries, staleTime: 10_000 } });
    const { wrapper } = wrapperFor(client);
    const byDefault = await renderHook(() => useHubQuery(keys.overview(), fetchOverview), { wrapper });
    await waitFor(() => expect(byDefault.result.current.isSuccess).toBe(true));
    expect(byDefault.result.current.isStale).toBe(false);

    const own = await renderHook(() => useHubQuery(['own'], fetchOverview, { staleTime: 0 }), { wrapper });
    await waitFor(() => expect(own.result.current.isSuccess).toBe(true));
    expect(own.result.current.isStale).toBe(true);
  });

  it('respects enabled: false', async () => {
    const fake = await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW } });
    const { wrapper } = wrapperFor();
    await renderHook(() => useHubQuery(keys.overview(), fetchOverview, { enabled: false }), { wrapper });
    expect(fake.fetch).not.toHaveBeenCalled();
  });
});

describe('useActiveHubId', () => {
  it('is null once the hub is signed out', async () => {
    const fake = await seedHub();
    const signedIn = await renderHook(() => useActiveHubId());
    expect(signedIn.result.current).toBe(fake.hub.id);
    await signedIn.unmount();
    await useHubs.getState().signOutHub(fake.hub.id);
    const signedOut = await renderHook(() => useActiveHubId());
    expect(signedOut.result.current).toBeNull();
  });
});
