import { QueryClientProvider, type QueryClient } from '@tanstack/react-query';
import { act, renderHook, waitFor } from '@testing-library/react-native';
import type { ReactNode } from 'react';

import { hubQueryKey } from '@/api/query';
import type { Alert, Device, DeviceDetail, Inventory, ProbeList } from '@/api/types';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { queryParams, resetTestState, seedHub, testQueryClient } from '@/test/fakeHub';

import {
  applyDetailStatus,
  applyDeviceMetrics,
  deviceTopics,
  useDeviceLive,
  useDeviceMetrics,
  useInventory,
} from '../device';
import { DEVICE_CHARTS } from '../deviceModel';
import { keys } from '../keys';
import { cacheOwner } from '../owner';
import { shouldPersistKey, shouldPersistQuery } from '../persist';

jest.mock('expo-router', () => ({ useIsFocused: () => true }));
jest.mock('@/api/useHubStream', () => ({ useHubStream: jest.fn(() => 'open') }));

const { useHubStream } = jest.requireMock('@/api/useHubStream') as { useHubStream: jest.Mock };

function wrapper(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  };
}

function device(patch: Partial<Device> = {}): Device {
  return {
    id: 4,
    name: 'nas',
    group: '',
    note: '',
    hostname: 'nas',
    os: 'linux',
    arch: 'amd64',
    platform: 'debian',
    kernel: '6.8.0',
    agent_version: '0.6.0',
    install_type: 'systemd',
    unsupported: [],
    last_seen: 1,
    last_ip: '10.0.0.2',
    created_at: 1,
    online: true,
    status: 'online',
    capabilities: ['snapshot.smart'],
    ...patch,
  };
}

function alert(patch: Partial<Alert> = {}): Alert {
  return {
    id: 9,
    rule_id: 1,
    device_id: 4,
    device_name: 'nas',
    key: 'cpu',
    kind: 'metric',
    severity: 'warning',
    title: 'CPU high',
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

const PROBES: ProbeList = {
  items: [{ id: 3, last_ok: null, last_checked_at: 0 }],
  next_cursor: null,
} as unknown as ProbeList;

/** Puts `data` into the cache the way useHubQuery does: under the hub's key, tagged with its owner. */
function seed<T>(client: QueryClient, hub: HubRecord, parts: readonly unknown[], data: T) {
  const queryKey = hubQueryKey(hub.id, ...parts);
  client.getQueryCache().build(client, { queryKey, meta: { owner: cacheOwner(hub) } });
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

describe('useDeviceMetrics', () => {
  it('asks for every disk label over the chosen range', async () => {
    const fake = await seedHub({ 'GET /api/v1/devices/4/metrics': { body: { from: 0, to: 1, series: [] } } });
    const disk = DEVICE_CHARTS.find((c) => c.id === 'disk')!;
    const before = Date.now();
    const view = await renderHook(() => useDeviceMetrics(4, disk, '7d'), { wrapper: wrapper(testQueryClient()) });
    await waitFor(() => expect(view.result.current.isSuccess).toBe(true));
    const { query } = fake.requests[0];
    expect(queryParams(query, 'metric')).toEqual(['disk.usage']);
    expect(queryParams(query, 'label')).toEqual([]);
    const from = Number(queryParams(query, 'from')[0]);
    const to = Number(queryParams(query, 'to')[0]);
    expect(to - from).toBe(7 * 86_400_000);
    expect(to).toBeGreaterThanOrEqual(before);
  });

  it('asks for the unlabeled totals of both directions in one request', async () => {
    const fake = await seedHub({ 'GET /api/v1/devices/4/metrics': { body: { from: 0, to: 1, series: [] } } });
    const net = DEVICE_CHARTS.find((c) => c.id === 'net')!;
    const view = await renderHook(() => useDeviceMetrics(4, net, '1h'), { wrapper: wrapper(testQueryClient()) });
    await waitFor(() => expect(view.result.current.isSuccess).toBe(true));
    expect(fake.requests).toHaveLength(1);
    expect(queryParams(fake.requests[0].query, 'metric')).toEqual(['net.rx_bps', 'net.tx_bps']);
    expect(queryParams(fake.requests[0].query, 'label')).toEqual(['']);
  });

  it('asks nothing without a device', async () => {
    const fake = await seedHub();
    const cpu = DEVICE_CHARTS[0];
    const view = await renderHook(() => useDeviceMetrics(null, cpu, '1h'), { wrapper: wrapper(testQueryClient()) });
    expect(view.result.current.fetchStatus).toBe('idle');
    expect(fake.requests).toHaveLength(0);
  });
});

describe('useInventory', () => {
  it('keeps the hardware inventory out of the disk cache (preflight C3)', async () => {
    const body: Inventory = {
      hardware: { nics: [{ name: 'eth0', mac: 'aa:bb:cc:dd:ee:ff' }] },
      hardware_updated_at: 1,
      netinfo: { private_ips: ['10.0.0.2'], public_ip: '203.0.113.5' },
      netinfo_updated_at: 1,
    };
    const fake = await seedHub({ 'GET /api/v1/devices/4/inventory': { body } });
    const client = testQueryClient();
    const view = await renderHook(() => useInventory(4), { wrapper: wrapper(client) });
    await waitFor(() => expect(view.result.current.isSuccess).toBe(true));
    const key = hubQueryKey(fake.hub.id, ...keys.inventory(4));
    expect(shouldPersistKey(key)).toBe(false);
    const query = client.getQueryCache().find({ queryKey: key, exact: true })!;
    expect(query.state.status).toBe('success');
    expect(shouldPersistQuery(query)).toBe(false);
  });
});

describe('applyDetailStatus', () => {
  it('follows the hub rule for the status: online, offline, or never connected', () => {
    const online: DeviceDetail = { device: device({ last_seen: 5 }), latest: [] };
    expect(applyDetailStatus(online, { id: 4, online: false, last_seen: 6 }).device).toMatchObject({
      online: false,
      status: 'offline',
      last_seen: 6,
    });
    const never: DeviceDetail = { device: device({ online: false, status: 'never', last_seen: 0 }), latest: [] };
    expect(applyDetailStatus(never, { id: 4, online: false, last_seen: 0 })).toBe(never);
    expect(applyDetailStatus(never, { id: 4, online: true, last_seen: 3 }).device).toMatchObject({
      online: true,
      status: 'online',
      last_seen: 3,
    });
  });

  it('changes nothing for another device or a repeated event', () => {
    const detail: DeviceDetail = { device: device({ last_seen: 5 }), latest: [] };
    expect(applyDetailStatus(detail, { id: 5, online: false, last_seen: 6 })).toBe(detail);
    expect(applyDetailStatus(detail, { id: 4, online: true, last_seen: 5 })).toBe(detail);
  });

  it('never moves last_seen back', () => {
    const detail: DeviceDetail = { device: device({ last_seen: 9 }), latest: [] };
    expect(applyDetailStatus(detail, { id: 4, online: false, last_seen: 6 }).device).toMatchObject({
      status: 'offline',
      last_seen: 9,
    });
  });
});

describe('applyDeviceMetrics', () => {
  it('upserts the latest values and marks a reporting device online', () => {
    const before: DeviceDetail = { device: device({ online: false, status: 'offline', last_seen: 1 }), latest: [] };
    const after = applyDeviceMetrics(before, { ts: 5, samples: [{ metric: 'cpu.usage', label: '', value: 42 }] });
    expect(after.latest).toEqual([{ metric: 'cpu.usage', label: '', ts: 5, value: 42 }]);
    expect(after.device).toMatchObject({ online: true, status: 'online', last_seen: 5 });
  });

  it('returns the same object when nothing changes', () => {
    const before: DeviceDetail = { device: device({ last_seen: 9 }), latest: [] };
    expect(applyDeviceMetrics(before, { ts: 5, samples: [] })).toBe(before);
  });

  it('never moves last_seen back', () => {
    const before: DeviceDetail = { device: device({ online: false, status: 'never', last_seen: 9 }), latest: [] };
    expect(applyDeviceMetrics(before, { ts: 5, samples: [] }).device).toMatchObject({ online: true, last_seen: 9 });
  });
});

describe('useDeviceLive', () => {
  it('subscribes to the device and merges its events into the cache', async () => {
    const fake = await seedHub();
    const client = testQueryClient();
    const detailKey = seed<DeviceDetail>(client, fake.hub, keys.device(4), { device: device(), latest: [] });
    const probesKey = seed(client, fake.hub, keys.deviceProbes(4), PROBES);
    const snapshotKey = seed(client, fake.hub, keys.snapshot(4, 'smart'), { kind: 'smart', updated_at: 1, data: {} });

    await renderHook(() => useDeviceLive(4), { wrapper: wrapper(client) });
    expect(useHubStream).toHaveBeenLastCalledWith(deviceTopics(4), expect.any(Function));
    // overview carries device.status (as on the web device page, web/src/stores/device.ts).
    expect(deviceTopics(4)).toEqual(['device:4', 'overview', 'alerts']);

    await act(async () => {
      lastOnEvent()({ event: 'metrics', data: { ts: 5, samples: [{ metric: 'cpu.usage', label: '', value: 42 }] } });
      lastOnEvent()({ event: 'probe', data: { id: 3, ok: false, latency_ms: 0, checked_at: 9 } });
      lastOnEvent()({ event: 'snapshot', data: { kind: 'smart', updated_at: 9 } });
    });

    expect(client.getQueryData<DeviceDetail>(detailKey)?.latest).toEqual([
      { metric: 'cpu.usage', label: '', ts: 5, value: 42 },
    ]);
    // A merge keeps the time of the last full fetch (FreshnessBanner shows it).
    expect(client.getQueryState(detailKey)?.dataUpdatedAt).toBe(1000);
    expect(client.getQueryData<ProbeList>(probesKey)?.items[0]).toMatchObject({ last_ok: false, last_checked_at: 9 });
    expect(client.getQueryState(snapshotKey)?.isInvalidated).toBe(true);
  });

  it('reloads the recent alerts only for alerts of this device', async () => {
    const fake = await seedHub();
    const client = testQueryClient();
    const alertsKey = seed(client, fake.hub, keys.deviceAlerts(4), { items: [], next_cursor: null });
    await renderHook(() => useDeviceLive(4), { wrapper: wrapper(client) });

    await act(async () => lastOnEvent()({ event: 'alert.fired', data: alert({ device_id: 5 }) }));
    expect(client.getQueryState(alertsKey)?.isInvalidated).toBe(false);

    await act(async () => lastOnEvent()({ event: 'alert.resolved', data: alert({ resolved_at: 2 }) }));
    expect(client.getQueryState(alertsKey)?.isInvalidated).toBe(true);
  });

  it('reloads the device when its offline alert fires or resolves', async () => {
    const fake = await seedHub();
    const client = testQueryClient();
    const detailKey = seed<DeviceDetail>(client, fake.hub, keys.device(4), { device: device(), latest: [] });
    await renderHook(() => useDeviceLive(4), { wrapper: wrapper(client) });

    await act(async () => lastOnEvent()({ event: 'alert.fired', data: alert() }));
    expect(client.getQueryState(detailKey)?.isInvalidated).toBe(false);

    await act(async () => lastOnEvent()({ event: 'alert.fired', data: alert({ kind: 'offline', key: 'offline' }) }));
    expect(client.getQueryState(detailKey)?.isInvalidated).toBe(true);
  });

  it('reloads the device when its offline alert resolves', async () => {
    const fake = await seedHub();
    const client = testQueryClient();
    const offline = device({ online: false, status: 'offline' });
    const detailKey = seed<DeviceDetail>(client, fake.hub, keys.device(4), { device: offline, latest: [] });
    await renderHook(() => useDeviceLive(4), { wrapper: wrapper(client) });

    const resolved = alert({ kind: 'offline', key: 'offline', resolved_at: 2 });
    await act(async () => lastOnEvent()({ event: 'alert.resolved', data: resolved }));
    expect(client.getQueryState(detailKey)?.isInvalidated).toBe(true);
  });

  it('shows at once when the device disconnects and when it comes back', async () => {
    const fake = await seedHub();
    const client = testQueryClient();
    const latest = [{ metric: 'cpu.usage', label: '', ts: 5, value: 42 }];
    const online: DeviceDetail = { device: device({ last_seen: 5 }), latest };
    const detailKey = seed(client, fake.hub, keys.device(4), online);
    await renderHook(() => useDeviceLive(4), { wrapper: wrapper(client) });

    await act(async () => lastOnEvent()({ event: 'device.status', data: { id: 4, online: false, last_seen: 7 } }));
    let detail = client.getQueryData<DeviceDetail>(detailKey);
    expect(detail?.device).toMatchObject({ online: false, status: 'offline', last_seen: 7 });
    // The latest values stay, as the hub keeps them for an offline device.
    expect(detail?.latest).toBe(latest);
    // A merge keeps the time of the last full fetch.
    expect(client.getQueryState(detailKey)?.dataUpdatedAt).toBe(1000);

    await act(async () => lastOnEvent()({ event: 'device.status', data: { id: 4, online: true, last_seen: 9 } }));
    detail = client.getQueryData<DeviceDetail>(detailKey);
    expect(detail?.device).toMatchObject({ online: true, status: 'online', last_seen: 9 });
  });

  it('ignores status events and summaries of other devices', async () => {
    const fake = await seedHub();
    const client = testQueryClient();
    const detail: DeviceDetail = { device: device(), latest: [] };
    const detailKey = seed(client, fake.hub, keys.device(4), detail);
    await renderHook(() => useDeviceLive(4), { wrapper: wrapper(client) });

    await act(async () => {
      lastOnEvent()({ event: 'device.status', data: { id: 5, online: false, last_seen: 7 } });
      lastOnEvent()({ event: 'device.status', data: { id: 4, online: 'no', last_seen: 7 } });
      lastOnEvent()({ event: 'device.summary', data: { id: 4, cpu: 1, mem: 2, disk_max: 3, rx_bps: 4, tx_bps: 5 } });
    });
    expect(client.getQueryData(detailKey)).toBe(detail);
  });

  it('ignores malformed events and events for other devices', async () => {
    const fake = await seedHub();
    const client = testQueryClient();
    const detail: DeviceDetail = { device: device(), latest: [] };
    const detailKey = seed(client, fake.hub, keys.device(4), detail);
    const probesKey = seed(client, fake.hub, keys.deviceProbes(4), PROBES);
    await renderHook(() => useDeviceLive(4), { wrapper: wrapper(client) });

    await act(async () => {
      lastOnEvent()({ event: 'metrics', data: { ts: 'soon', samples: [] } });
      lastOnEvent()({ event: 'probe', data: { id: 99, ok: false, latency_ms: 0, checked_at: 9 } });
      lastOnEvent()({ event: 'snapshot', data: { kind: 'bogus', updated_at: 9 } });
      lastOnEvent()({ event: 'device.summary', data: { id: 4 } });
    });
    expect(client.getQueryData(detailKey)).toBe(detail);
    expect(client.getQueryData(probesKey)).toBe(PROBES);
  });

  it('leaves data fetched for another user alone', async () => {
    const fake = await seedHub();
    const client = testQueryClient();
    const detail: DeviceDetail = { device: device(), latest: [] };
    const detailKey = hubQueryKey(fake.hub.id, ...keys.device(4));
    client.getQueryCache().build(client, { queryKey: detailKey, meta: { owner: 'someone-else' } });
    client.setQueryData(detailKey, detail);
    await renderHook(() => useDeviceLive(4), { wrapper: wrapper(client) });

    await act(async () =>
      lastOnEvent()({ event: 'metrics', data: { ts: 5, samples: [{ metric: 'cpu.usage', label: '', value: 1 }] } }),
    );
    expect(client.getQueryData(detailKey)).toBe(detail);
  });

  it('reloads the device data when the stream comes back', async () => {
    const fake = await seedHub();
    const client = testQueryClient();
    const parts = [keys.device(4), keys.deviceProbes(4), keys.deviceAlerts(4), keys.snapshot(4, 'smart')];
    const stored = parts.map((p) => seed(client, fake.hub, p, { stored: true }));
    const otherKey = seed(client, fake.hub, keys.device(5), { stored: true });
    // Mounted focused with the stream open: the data was just fetched.
    const view = await renderHook(() => useDeviceLive(4), { wrapper: wrapper(client) });
    useHubStream.mockImplementation(() => 'reconnecting');
    await view.rerender({});
    for (const key of stored) expect(client.getQueryState(key)?.isInvalidated).toBe(false);

    useHubStream.mockImplementation(() => 'open');
    await view.rerender({});
    for (const key of stored) expect(client.getQueryState(key)?.isInvalidated).toBe(true);
    expect(client.getQueryState(otherKey)?.isInvalidated).toBe(false);
  });

  it('does not subscribe without a device', async () => {
    await seedHub();
    await renderHook(() => useDeviceLive(null), { wrapper: wrapper(testQueryClient()) });
    expect(useHubStream).toHaveBeenLastCalledWith([], expect.any(Function));
  });

  it('changes nothing once the hub is signed out', async () => {
    const fake = await seedHub();
    const client = testQueryClient();
    const detail: DeviceDetail = { device: device(), latest: [] };
    const detailKey = seed(client, fake.hub, keys.device(4), detail);
    await renderHook(() => useDeviceLive(4), { wrapper: wrapper(client) });
    const onEvent = lastOnEvent();
    await act(async () => {
      await useHubs.getState().signOutHub(fake.hub.id);
    });

    await act(async () =>
      onEvent({ event: 'metrics', data: { ts: 5, samples: [{ metric: 'cpu.usage', label: '', value: 1 }] } }),
    );
    expect(client.getQueryData(detailKey)).toBe(detail);
  });
});
