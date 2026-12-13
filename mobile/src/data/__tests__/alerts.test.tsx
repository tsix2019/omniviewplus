import { QueryClientProvider, type InfiniteData, type QueryClient } from '@tanstack/react-query';
import { act, renderHook, waitFor } from '@testing-library/react-native';
import type { ReactNode } from 'react';

import { hubQueryKey } from '@/api/query';
import type { Alert, AlertList } from '@/api/types';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { fakeResponse } from '@/test/fixtures';
import { queryParams, resetTestState, seedHub, testQueryClient, type FakeRoute } from '@/test/fakeHub';

import {
  ALERT_TOPICS,
  patchAlertCaches,
  useAckAlert,
  useAlert,
  useAlertHistory,
  useAlertsLive,
  useFiringAlerts,
} from '../alerts';
import { keys } from '../keys';
import { cacheOwner } from '../owner';
import { shouldPersistQuery } from '../persist';

jest.mock('expo-router', () => ({ useIsFocused: () => true }));
jest.mock('@/api/useHubStream', () => ({ useHubStream: jest.fn(() => 'open') }));

const { useHubStream } = jest.requireMock('@/api/useHubStream') as { useHubStream: jest.Mock };

function wrapper(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  };
}

function alert(id: number, patch: Partial<Alert> = {}): Alert {
  return {
    id,
    rule_id: 1,
    device_id: 4,
    device_name: 'nas',
    key: `k${id}`,
    kind: 'metric',
    severity: 'warning',
    title: `Alert ${id}`,
    detail: '',
    value: 95,
    fired_at: 1,
    resolved_at: null,
    last_notified_at: 1,
    acked_by: '',
    acked_at: null,
    facts: null,
    ...patch,
  };
}

const ME_VIEWER = { user: { id: 1, username: 'admin', role: 'viewer' }, via_token: true, read_only: false };
const FAILED = { error: { code: 'internal', message: 'x' } };

function list(...items: Alert[]): AlertList {
  return { items, next_cursor: null };
}

/** Puts `data` into the cache the way useHubQuery does: under the hub's key, tagged with `owner`. */
function seed<T>(client: QueryClient, hub: HubRecord, parts: readonly unknown[], data: T, owner = cacheOwner(hub)) {
  const queryKey = hubQueryKey(hub.id, ...parts);
  client.getQueryCache().build(client, { queryKey, meta: { owner } });
  client.setQueryData(queryKey, data, { updatedAt: 1000 });
  return queryKey;
}

function lastOnEvent(): (event: unknown) => void {
  return useHubStream.mock.calls[useHubStream.mock.calls.length - 1][1] as (event: unknown) => void;
}

beforeEach(async () => {
  await resetTestState();
  useHubStream.mockClear();
  useHubStream.mockImplementation(() => 'open');
});

describe('alert queries', () => {
  it('asks for up to 200 firing alerts and stamps the owner, so the list is cached on disk', async () => {
    const fake = await seedHub({ 'GET /api/v1/alerts': { body: list(alert(1)) } });
    const client = testQueryClient();
    const view = await renderHook(() => useFiringAlerts(), { wrapper: wrapper(client) });
    await waitFor(() => expect(view.result.current.isSuccess).toBe(true));
    expect(queryParams(fake.requests[0].query, 'state')).toEqual(['firing']);
    expect(queryParams(fake.requests[0].query, 'limit')).toEqual(['200']);
    const query = client.getQueryCache().find({ queryKey: hubQueryKey(fake.hub.id, ...keys.alertsFiring()) })!;
    expect(shouldPersistQuery(query)).toBe(true);
  });

  it('pages through resolved alerts 50 at a time with the cursor', async () => {
    const fake = await seedHub({
      'GET /api/v1/alerts': (request) =>
        queryParams(request.query, 'cursor')[0] === '7'
          ? { body: list(alert(6, { resolved_at: 2 })) }
          : { body: { items: [alert(8, { resolved_at: 3 })], next_cursor: '7' } },
    });
    const client = testQueryClient();
    const view = await renderHook(() => useAlertHistory(true), { wrapper: wrapper(client) });
    await waitFor(() => expect(view.result.current.isSuccess).toBe(true));
    expect(view.result.current.hasNextPage).toBe(true);
    await act(async () => {
      await view.result.current.fetchNextPage();
    });
    const ids = () => view.result.current.data?.pages.flatMap((p) => p.items.map((a) => a.id));
    await waitFor(() => expect(ids()).toEqual([8, 6]));
    expect(view.result.current.hasNextPage).toBe(false);
    expect(fake.requests.map((r) => [queryParams(r.query, 'state')[0], queryParams(r.query, 'limit')[0]])).toEqual([
      ['resolved', '50'],
      ['resolved', '50'],
    ]);
    const query = client.getQueryCache().find({ queryKey: hubQueryKey(fake.hub.id, ...keys.alertsHistory()) })!;
    expect(shouldPersistQuery(query)).toBe(true);
  });

  it('does not ask for the history until it is shown', async () => {
    const fake = await seedHub({ 'GET /api/v1/alerts': { body: list() } });
    await renderHook(() => useAlertHistory(false), { wrapper: wrapper(testQueryClient()) });
    expect(fake.requests).toHaveLength(0);
  });

  it('reads one alert from GET /api/v1/alerts/{id} (P4-f), showing a cached copy meanwhile', async () => {
    const fake = await seedHub({ 'GET /api/v1/alerts/9': { body: alert(9, { title: 'fresh' }) } });
    const client = testQueryClient();
    seed(client, fake.hub, keys.alertsFiring(), list(alert(9, { title: 'cached' })));
    const view = await renderHook(() => useAlert(9), { wrapper: wrapper(client) });
    expect(view.result.current.data?.title).toBe('cached');
    await waitFor(() => expect(view.result.current.data?.title).toBe('fresh'));
    expect(fake.requests.map((r) => r.path)).toEqual(['/api/v1/alerts/9']);
  });

  it('reports 404 for an alert the hub does not have', async () => {
    await seedHub({});
    const view = await renderHook(() => useAlert(77), { wrapper: wrapper(testQueryClient()) });
    await waitFor(() => expect(view.result.current.isError).toBe(true));
    expect(view.result.current.error).toMatchObject({ status: 404 });
  });
});

describe('useAckAlert', () => {
  async function setup(ackRoute: FakeRoute) {
    const fake = await seedHub(
      {
        'GET /api/v1/alerts': { body: list(alert(9)) },
        'GET /api/v1/alerts/9': { body: alert(9) },
        'POST /api/v1/alerts/9/ack': ackRoute,
        'GET /api/v1/me': { body: ME_VIEWER },
      },
      { role: 'operator' },
    );
    const client = testQueryClient();
    seed(client, fake.hub, keys.alertsFiring(), list(alert(9), alert(10)));
    seed(client, fake.hub, keys.alert(9), alert(9));
    seed<InfiniteData<AlertList>>(client, fake.hub, keys.alertsHistory(), {
      pages: [list(alert(9, { resolved_at: null }))],
      pageParams: [null],
    });
    const view = await renderHook(() => useAckAlert(), { wrapper: wrapper(client) });
    return { fake, client, view };
  }

  function firing(client: QueryClient, hub: HubRecord) {
    return client.getQueryData<AlertList>(hubQueryKey(hub.id, ...keys.alertsFiring()))!;
  }

  function detail(client: QueryClient, hub: HubRecord) {
    return client.getQueryData<Alert>(hubQueryKey(hub.id, ...keys.alert(9)))!;
  }

  it('acknowledges at once in every cached place, then keeps the hub answer', async () => {
    const answer = alert(9, { acked_by: 'admin', acked_at: 123 });
    const { fake, client, view } = await setup({ body: answer });
    let release: () => void = () => {};
    fake.fetch.mockImplementationOnce(
      () => new Promise((resolve) => (release = () => resolve(fakeResponse(200, answer)))),
    );
    await act(async () => {
      view.result.current.mutate(9);
    });
    // Optimistic: shown as acknowledged by the signed-in user before the hub answers.
    expect(firing(client, fake.hub).items[0]).toMatchObject({ acked_by: 'admin' });
    expect(detail(client, fake.hub)).toMatchObject({ acked_by: 'admin' });
    const history = client.getQueryData<InfiniteData<AlertList>>(hubQueryKey(fake.hub.id, ...keys.alertsHistory()))!;
    expect(history.pages[0].items[0]).toMatchObject({ acked_by: 'admin' });
    expect(firing(client, fake.hub).items[1].acked_by).toBe('');
    await act(async () => release());
    await waitFor(() => expect(view.result.current.isSuccess).toBe(true));
    expect(firing(client, fake.hub).items[0]).toEqual(answer);
    expect(detail(client, fake.hub)).toEqual(answer);
    const posts = fake.fetch.mock.calls.filter(([, init]) => (init as { method: string }).method === 'POST');
    expect(posts.map(([url]) => url)).toEqual(['https://mon.example.com/api/v1/alerts/9/ack']);
  });

  it('rolls back when the hub refuses', async () => {
    const { fake, client, view } = await setup({ status: 500, body: FAILED });
    await act(async () => {
      view.result.current.mutate(9);
    });
    await waitFor(() => expect(view.result.current.isError).toBe(true));
    expect(firing(client, fake.hub).items[0]).toMatchObject({ acked_by: '', acked_at: null });
    expect(detail(client, fake.hub)).toMatchObject({ acked_by: '', acked_at: null });
  });

  it('rolls back and refreshes the stored role on 403 forbidden', async () => {
    const { fake, client, view } = await setup({ status: 403, body: { error: { code: 'forbidden', message: 'x' } } });
    await act(async () => {
      view.result.current.mutate(9);
    });
    await waitFor(() => expect(view.result.current.isError).toBe(true));
    expect(firing(client, fake.hub).items[0].acked_by).toBe('');
    await waitFor(() => expect(useHubs.getState().hubs[0].user.role).toBe('viewer'));
    expect(fake.requests.some((r) => r.path === '/api/v1/me')).toBe(true);
  });

  it('reads 404 as an alert that no longer exists: rolls back and refetches the alert lists', async () => {
    const { fake, client, view } = await setup({ status: 404, body: { error: { code: 'not_found', message: 'x' } } });
    // Something to refetch: an observed firing list.
    await renderHook(() => useFiringAlerts(), { wrapper: wrapper(client) });
    const before = fake.requests.filter((r) => r.path === '/api/v1/alerts').length;
    await act(async () => {
      view.result.current.mutate(9);
    });
    await waitFor(() => expect(view.result.current.isError).toBe(true));
    expect(view.result.current.error).toMatchObject({ status: 404 });
    await waitFor(() =>
      expect(fake.requests.filter((r) => r.path === '/api/v1/alerts').length).toBeGreaterThan(before),
    );
  });

  it('never puts an alert back to firing when the answer arrives after a live resolve', async () => {
    const answer = alert(9, { acked_by: 'admin', acked_at: 123 });
    const { fake, client, view } = await setup({ body: answer });
    let release: () => void = () => {};
    fake.fetch.mockImplementationOnce(
      () => new Promise((resolve) => (release = () => resolve(fakeResponse(200, answer)))),
    );
    const live = await renderHook(() => useAlertsLive(9), { wrapper: wrapper(client) });
    await act(async () => {
      view.result.current.mutate(9);
    });
    // The hub resolves the alert; the stream tells the app before the POST answer arrives.
    await act(async () => lastOnEvent()({ event: 'alert.resolved', data: alert(9, { resolved_at: 500 }) }));
    expect(detail(client, fake.hub).resolved_at).toBe(500);
    await act(async () => release());
    await waitFor(() => expect(view.result.current.isSuccess).toBe(true));
    expect(detail(client, fake.hub)).toMatchObject({ resolved_at: 500, acked_by: 'admin', acked_at: 123 });
    // The firing list dropped it on the resolve and does not get it back.
    expect(firing(client, fake.hub).items.map((a) => a.id)).toEqual([10]);
    await live.unmount();
  });

  it('keeps the acknowledgement when a resolve built before it arrives after the answer', async () => {
    const answer = alert(9, { acked_by: 'admin', acked_at: 123 });
    const { fake, client, view } = await setup({ body: answer });
    const live = await renderHook(() => useAlertsLive(9), { wrapper: wrapper(client) });
    await act(async () => {
      view.result.current.mutate(9);
    });
    await waitFor(() => expect(view.result.current.isSuccess).toBe(true));
    // The hub's in-memory copy had no acknowledgement yet when it resolved.
    await act(async () => lastOnEvent()({ event: 'alert.resolved', data: alert(9, { resolved_at: 500 }) }));
    expect(detail(client, fake.hub)).toMatchObject({ resolved_at: 500, acked_by: 'admin', acked_at: 123 });
    await live.unmount();
  });

  it('keeps a resolve that arrived while the acknowledgement was failing', async () => {
    const { fake, client, view } = await setup({ status: 500, body: FAILED });
    let release: () => void = () => {};
    fake.fetch.mockImplementationOnce(
      () =>
        new Promise((resolve) => (release = () => resolve(fakeResponse(500, FAILED)))),
    );
    await act(async () => {
      view.result.current.mutate(9);
    });
    const at = detail(client, fake.hub).acked_at;
    client.setQueryData(hubQueryKey(fake.hub.id, ...keys.alert(9)), {
      ...detail(client, fake.hub),
      resolved_at: 77,
    });
    await act(async () => release());
    await waitFor(() => expect(view.result.current.isError).toBe(true));
    expect(at).not.toBeNull();
    expect(detail(client, fake.hub)).toMatchObject({ resolved_at: 77, acked_by: '', acked_at: null });
  });
});

describe('patchAlertCaches', () => {
  it('replaces the alert where it is listed and drops it from the firing list once resolved', async () => {
    const fake = await seedHub({});
    const client = testQueryClient();
    seed(client, fake.hub, keys.alertsFiring(), list(alert(9), alert(10)));
    seed(client, fake.hub, keys.deviceAlerts(4), list(alert(9)));
    const resolved = alert(9, { resolved_at: 5, acked_by: 'ops', acked_at: 4 });
    patchAlertCaches(client, fake.hub.id, resolved);
    const cached = (parts: readonly unknown[]) => client.getQueryData<AlertList>(hubQueryKey(fake.hub.id, ...parts))!;
    expect(cached(keys.alertsFiring()).items.map((a) => a.id)).toEqual([10]);
    expect(cached(keys.deviceAlerts(4)).items[0]).toEqual(resolved);
  });

  it('never touches data cached for another user', async () => {
    const fake = await seedHub({});
    const client = testQueryClient();
    const key = seed(client, fake.hub, keys.alertsFiring(), list(alert(9)), 'someone else');
    patchAlertCaches(client, fake.hub.id, alert(9, { acked_by: 'ops', acked_at: 4 }));
    expect(client.getQueryData<AlertList>(key)!.items[0].acked_by).toBe('');
  });
});

describe('useAlertsLive', () => {
  it('subscribes to the alerts topic', async () => {
    await seedHub({});
    await renderHook(() => useAlertsLive(), { wrapper: wrapper(testQueryClient()) });
    expect(useHubStream).toHaveBeenCalledWith(ALERT_TOPICS, expect.any(Function));
    expect(ALERT_TOPICS).toEqual(['alerts']);
  });

  it('adds fired alerts to the firing list and removes resolved ones', async () => {
    const fake = await seedHub({});
    const client = testQueryClient();
    const key = seed(client, fake.hub, keys.alertsFiring(), list(alert(9, { escalated_at: 50 })));
    await renderHook(() => useAlertsLive(), { wrapper: wrapper(client) });
    await act(async () => lastOnEvent()({ event: 'alert.fired', data: alert(11, { title: '中文规则 🚀' }) }));
    expect(client.getQueryData<AlertList>(key)!.items.map((a) => [a.id, a.title])).toEqual([
      [11, '中文规则 🚀'],
      [9, 'Alert 9'],
    ]);
    // A repeat of a listed alert replaces it and keeps its escalation time.
    await act(async () => lastOnEvent()({ event: 'alert.fired', data: alert(9, { title: 'renamed' }) }));
    expect(client.getQueryData<AlertList>(key)!.items[1]).toMatchObject({ title: 'renamed', escalated_at: 50 });
    await act(async () => lastOnEvent()({ event: 'alert.resolved', data: alert(9, { resolved_at: 5 }) }));
    expect(client.getQueryData<AlertList>(key)!.items.map((a) => a.id)).toEqual([11]);
    // The merge keeps the time of the last full fetch.
    expect(client.getQueryState(key)!.dataUpdatedAt).toBe(1000);
  });

  it('updates an open alert and merges a resolve into the loaded history without a request', async () => {
    const page: AlertList = { items: [alert(12, { resolved_at: 3 }), alert(8, { resolved_at: 3 })], next_cursor: '8' };
    const fake = await seedHub({ 'GET /api/v1/alerts': { body: page } });
    const client = testQueryClient();
    const detailKey = seed(client, fake.hub, keys.alert(9), alert(9));
    seed(client, fake.hub, keys.alertsFiring(), list(alert(9, { escalated_at: 40 })));
    const historyKey = seed<InfiniteData<AlertList>>(client, fake.hub, keys.alertsHistory(), {
      pages: [page],
      pageParams: [null],
    });
    // The history is on screen: an invalidation would refetch every loaded page.
    const history = await renderHook(() => useAlertHistory(true), { wrapper: wrapper(client) });
    await waitFor(() => expect(history.result.current.isFetching).toBe(false));
    await renderHook(() => useAlertsLive(9), { wrapper: wrapper(client) });
    const before = fake.requests.length;
    await act(async () => lastOnEvent()({ event: 'alert.resolved', data: alert(9, { resolved_at: 5 }) }));
    expect(client.getQueryData<Alert>(detailKey)!.resolved_at).toBe(5);
    const pages = client.getQueryData<InfiniteData<AlertList>>(historyKey)!.pages;
    expect(pages[0].items.map((a) => a.id)).toEqual([12, 9, 8]);
    // The stream copy lacks escalated_at; the firing list's is kept.
    expect(pages[0].items[1]).toMatchObject({ resolved_at: 5, escalated_at: 40 });
    expect(client.getQueryState(historyKey)!.isInvalidated).toBe(false);
    expect(fake.requests.length).toBe(before);
    await history.unmount();
  });

  it('ignores malformed events, other events and data of another user', async () => {
    const fake = await seedHub({});
    const client = testQueryClient();
    const mine = seed(client, fake.hub, keys.alertsFiring(), list(alert(9)));
    await renderHook(() => useAlertsLive(), { wrapper: wrapper(client) });
    const before = client.getQueryData(mine);
    await act(async () => lastOnEvent()({ event: 'alert.fired', data: { id: 'x' } }));
    await act(async () => lastOnEvent()({ event: 'device.status', data: alert(12) }));
    expect(client.getQueryData(mine)).toBe(before);
    const other = testQueryClient();
    const theirs = seed(other, fake.hub, keys.alertsFiring(), list(alert(9)), 'someone else');
    await renderHook(() => useAlertsLive(), { wrapper: wrapper(other) });
    await act(async () => lastOnEvent()({ event: 'alert.fired', data: alert(12) }));
    expect(other.getQueryData<AlertList>(theirs)!.items.map((a) => a.id)).toEqual([9]);
    expect(fake.requests).toHaveLength(0);
  });
});
