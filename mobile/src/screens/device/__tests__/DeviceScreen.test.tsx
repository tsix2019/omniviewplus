import { focusManager } from '@tanstack/react-query';
import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';
import { Linking } from 'react-native';

import type { Alert, DeviceDetail, MetricSeries, Probe } from '@/api/types';
import { renderWithProviders } from '@/test/render';
import { queryParams, resetTestState, seedHub, testQueryClient, type FakeRequest, type FakeRoutes } from '@/test/fakeHub';

import { drawOrder } from '../DeviceCharts';
import DeviceScreen from '../DeviceScreen';

jest.mock('expo-router', () => ({
  Stack: { Screen: jest.fn(() => null) },
  router: { push: jest.fn(), navigate: jest.fn(), replace: jest.fn(), back: jest.fn() },
  useLocalSearchParams: jest.fn(() => ({ id: '4' })),
  useIsFocused: () => true,
}));
jest.mock('@/api/useHubStream', () => ({ useHubStream: jest.fn(() => 'open') }));
// Pass-through doubles, so the render-count test sees which charts and rows render again.
jest.mock('@/charts/MetricChart', () => {
  const actual = jest.requireActual('@/charts/MetricChart');
  return { ...actual, MetricChart: jest.fn(actual.MetricChart) };
});
jest.mock('@/ui', () => {
  const actual = jest.requireActual('@/ui');
  return { ...actual, ListRow: jest.fn(actual.ListRow) };
});

const { Stack, useLocalSearchParams } = jest.requireMock('expo-router') as {
  Stack: { Screen: jest.Mock };
  useLocalSearchParams: jest.Mock;
};
const { useHubStream } = jest.requireMock('@/api/useHubStream') as { useHubStream: jest.Mock };
const { MetricChart } = jest.requireMock('@/charts/MetricChart') as { MetricChart: jest.Mock };
const { ListRow } = jest.requireMock('@/ui') as { ListRow: jest.Mock };

const MINUTE = 60_000;
const NOW = Date.now();

function detail(patch: Partial<DeviceDetail['device']> = {}, latest?: DeviceDetail['latest']): DeviceDetail {
  return {
    device: {
      id: 4,
      name: 'nas',
      group: 'home',
      note: '',
      hostname: 'nas.lan',
      os: 'linux',
      arch: 'amd64',
      platform: 'debian',
      kernel: '6.8.0',
      agent_version: '0.6.0',
      install_type: 'binary',
      unsupported: ['load.1', 'load.5', 'load.15'],
      last_seen: NOW,
      last_ip: '192.168.1.10',
      created_at: 1,
      online: true,
      status: 'online',
      capabilities: ['snapshot.containers'],
      ...patch,
    },
    latest: latest ?? [
      { metric: 'cpu.usage', label: '', ts: NOW, value: 12.5 },
      { metric: 'mem.usage', label: '', ts: NOW, value: 48 },
      { metric: 'mem.used', label: '', ts: NOW, value: 8 * 1024 ** 3 },
      { metric: 'mem.total', label: '', ts: NOW, value: 16 * 1024 ** 3 },
      { metric: 'disk.usage', label: '/', ts: NOW, value: 40 },
      { metric: 'net.rx_bps', label: '', ts: NOW, value: 2048 },
      { metric: 'net.tx_bps', label: '', ts: NOW, value: 1024 },
      { metric: 'net.rx_bps', label: 'eth0', ts: NOW, value: 2048 },
      { metric: 'net.tx_bps', label: 'eth0', ts: NOW, value: 1024 },
      { metric: 'uptime', label: '', ts: NOW, value: 90_000 },
    ],
  };
}

function metricSeries(metric: string, label: string, values: number[]): MetricSeries {
  return {
    device_id: 4,
    metric,
    label,
    points: values.map((value, i) => ({ ts: NOW - (values.length - i) * MINUTE, avg: value, max: value })),
  };
}

/** Answers each chart request with the series it asks for. */
function metricsRoute(series: MetricSeries[]) {
  return (request: FakeRequest) => {
    const wanted = queryParams(request.query, 'metric');
    const label = queryParams(request.query, 'label');
    return {
      body: {
        from: 0,
        to: 1,
        series: series.filter((s) => wanted.includes(s.metric) && (label.length === 0 || label[0] === s.label)),
      },
    };
  };
}

function routes(body: DeviceDetail = detail()): FakeRoutes {
  return {
    'GET /api/v1/devices/4': { body },
    'GET /api/v1/devices/4/probes': { body: { items: [], next_cursor: null } },
    'GET /api/v1/alerts': { body: { items: [], next_cursor: null } },
    'GET /api/v1/devices/4/inventory': {
      body: { hardware: null, hardware_updated_at: 0, netinfo: null, netinfo_updated_at: 0 },
    },
    'GET /api/v1/devices/4/metrics': metricsRoute([
      metricSeries('cpu.usage', '', [10, 12.5]),
      metricSeries('mem.usage', '', [47, 48]),
      metricSeries('disk.usage', '/', [40, 40]),
      metricSeries('net.rx_bps', '', [1024, 2048]),
      metricSeries('net.tx_bps', '', [512, 1024]),
    ]),
    'GET /api/v1/devices/4/snapshots/containers': {
      status: 404,
      body: { error: { code: 'snapshot_not_found', message: 'no snapshot' } },
    },
  };
}

async function open(table: FakeRoutes = routes()) {
  const fake = await seedHub(table);
  await renderWithProviders(<DeviceScreen />, { queryClient: testQueryClient() });
  await screen.findByText('nas.lan · 192.168.1.10');
  return fake;
}

function metricRequests(fake: { requests: FakeRequest[] }, metric: string): FakeRequest[] {
  return fake.requests.filter(
    (r) => r.path === '/api/v1/devices/4/metrics' && queryParams(r.query, 'metric').includes(metric),
  );
}

beforeEach(async () => {
  await resetTestState();
  useLocalSearchParams.mockReturnValue({ id: '4' });
  useHubStream.mockImplementation(() => 'open');
});

afterEach(() => {
  jest.useRealTimers();
  focusManager.setFocused(undefined);
});

/** The onEvent the screen last handed to the stream. */
function streamHandler(): (e: unknown) => void {
  return useHubStream.mock.calls[useHubStream.mock.calls.length - 1][1] as (e: unknown) => void;
}

/** Advances fake timers and settles promises. */
async function tick(ms = 0): Promise<void> {
  await act(async () => {
    await jest.advanceTimersByTimeAsync(ms);
  });
}

function countRequests(fake: { requests: FakeRequest[] }, path: string): number {
  return fake.requests.filter((r) => r.path === path).length;
}

describe('DeviceScreen header and live numbers', () => {
  it('shows live numbers and marks unsupported metrics', async () => {
    await open();
    expect(screen.getByLabelText('CPU, 12.5%')).toBeOnTheScreen();
    expect(screen.getByLabelText('Memory, 48%, 8.0 GiB of 16.0 GiB')).toBeOnTheScreen();
    expect(screen.getByLabelText('Load, Not supported')).toBeOnTheScreen();
    expect(screen.getByLabelText('Network, ↓ 2.0 KiB/s, ↑ 1.0 KiB/s')).toBeOnTheScreen();
    expect(screen.getByText('Up 1 d 1 h')).toBeOnTheScreen();
  });

  it('describes the device and names it in the header', async () => {
    await open();
    expect(screen.getByText('Online')).toBeOnTheScreen();
    expect(screen.getByText('debian · 6.8.0 · amd64')).toBeOnTheScreen();
    expect(screen.getByText('Group: home')).toBeOnTheScreen();
    expect(screen.getByText('Agent 0.6.0')).toBeOnTheScreen();
    expect(screen.getByLabelText('Live updates: Connected')).toBeOnTheScreen();
    const options = Stack.Screen.mock.calls.map(([props]: [{ options: { title: string; headerShown: boolean } }]) => props.options);
    expect(options[options.length - 1]).toEqual(expect.objectContaining({ title: 'nas', headerShown: true }));
  });

  it('says when an offline device was last seen and leaves out its uptime', async () => {
    await open(routes(detail({ online: false, status: 'offline', last_seen: NOW - 5 * MINUTE - 10_000 })));
    expect(screen.getByText('Offline · last seen 5 min ago')).toBeOnTheScreen();
    expect(screen.queryByText(/^Up /)).toBeNull();
  });

  it('says that a device never connected, not when it was last seen', async () => {
    await open(routes(detail({ online: false, status: 'never', last_seen: 0, agent_version: '' }, [])));
    expect(screen.getByText('Never connected')).toBeOnTheScreen();
    expect(screen.queryByText(/last seen/)).toBeNull();
    expect(screen.getByText('Agent —')).toBeOnTheScreen();
    expect(screen.getByLabelText('CPU, —')).toBeOnTheScreen();
  });

  // A restored cache entry has last_ip '' (P4-m); the header then names the host only.
  it('shows only the host name when the address is empty', async () => {
    await seedHub(routes(detail({ last_ip: '' })));
    await renderWithProviders(<DeviceScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('nas.lan')).toBeOnTheScreen();
    expect(screen.queryByText(/nas\.lan · /)).toBeNull();
  });

  it('opens the device in the web panel', async () => {
    const openURL = jest.spyOn(Linking, 'openURL').mockResolvedValue(undefined);
    await open();
    await fireEvent.press(screen.getByRole('button', { name: 'Open in the web panel' }));
    expect(openURL).toHaveBeenCalledWith('https://mon.example.com/devices/4');
    openURL.mockRestore();
  });
});

describe('DeviceScreen charts', () => {
  it('draws four charts and refetches them for a new range', async () => {
    const fake = await open();
    for (const title of ['CPU usage', 'Memory usage', 'Disk usage', 'Network traffic']) {
      expect(screen.getByRole('header', { name: title })).toBeOnTheScreen();
    }
    expect(await screen.findByText('Download 2.0 KiB/s')).toBeOnTheScreen();
    expect(screen.getByText('Upload 1.0 KiB/s')).toBeOnTheScreen();
    expect(screen.getByText('/ 40%')).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('radio', { name: '7 d' }));
    await waitFor(() => {
      const ranges = fake.requests
        .filter((r) => r.path === '/api/v1/devices/4/metrics')
        .map((r) => Number(queryParams(r.query, 'to')[0]) - Number(queryParams(r.query, 'from')[0]));
      expect(ranges.filter((ms) => ms === 7 * 86_400_000)).toHaveLength(4);
    });
  });

  it('asks for the unlabeled CPU, memory and network series and every disk', async () => {
    const fake = await open();
    await waitFor(() => expect(metricRequests(fake, 'disk.usage')).toHaveLength(1));
    expect(queryParams(metricRequests(fake, 'cpu.usage')[0].query, 'label')).toEqual(['']);
    expect(queryParams(metricRequests(fake, 'net.rx_bps')[0].query, 'metric')).toEqual(['net.rx_bps', 'net.tx_bps']);
    expect(queryParams(metricRequests(fake, 'disk.usage')[0].query, 'label')).toEqual([]);
  });

  it('says a chart is not supported and does not ask for it', async () => {
    const body = detail({ unsupported: ['cpu.usage'] });
    const fake = await open(routes(body));
    expect(screen.getByRole('header', { name: 'CPU usage' })).toBeOnTheScreen();
    expect(screen.getByLabelText('CPU, Not supported')).toBeOnTheScreen();
    // The tile and the chart card both say so.
    expect(screen.getAllByText('Not supported')).toHaveLength(2);
    await waitFor(() => expect(metricRequests(fake, 'mem.usage')).toHaveLength(1));
    expect(metricRequests(fake, 'cpu.usage')).toHaveLength(0);
  });

  it('draws the fullest eight of many disks and says the rest are in the data', async () => {
    const disks = Array.from({ length: 10 }, (_, i) => metricSeries('disk.usage', `/mnt/d${i}`, [i * 10, i * 10]));
    const table = routes();
    table['GET /api/v1/devices/4/metrics'] = metricsRoute([metricSeries('cpu.usage', '', [1, 2]), ...disks]);
    await open(table);
    expect(await screen.findByText('Drawing the highest 8 of 10 lines. Show data lists all of them.')).toBeOnTheScreen();
    // The legend names the drawn series: the two emptiest disks are left out.
    expect(screen.getByText('/mnt/d9 90%')).toBeOnTheScreen();
    expect(screen.getByText('/mnt/d2 20%')).toBeOnTheScreen();
    expect(screen.queryByText('/mnt/d1 10%')).toBeNull();
    expect(screen.queryByText('/mnt/d0 0%')).toBeNull();
  });

  it('refetches the device and its charts on a pull', async () => {
    const fake = await open();
    await waitFor(() => expect(metricRequests(fake, 'cpu.usage')).toHaveLength(1));
    const before = fake.requests.filter((r) => r.path === '/api/v1/devices/4').length;
    const scroll = screen.getByTestId('device-screen');
    await act(async () => {
      scroll.props.refreshControl.props.onRefresh();
    });
    await waitFor(() => expect(metricRequests(fake, 'cpu.usage')).toHaveLength(2));
    expect(fake.requests.filter((r) => r.path === '/api/v1/devices/4').length).toBe(before + 1);
  });
});

describe('DeviceScreen without a device', () => {
  it('explains an unknown device', async () => {
    useLocalSearchParams.mockReturnValue({ id: 'abc' });
    const fake = await seedHub(routes());
    await renderWithProviders(<DeviceScreen />, { queryClient: testQueryClient() });
    expect(screen.getByText('This device does not exist on the server.')).toBeOnTheScreen();
    expect(fake.requests).toEqual([]);
  });

  it('explains a device the server does not have', async () => {
    useLocalSearchParams.mockReturnValue({ id: '5' });
    await seedHub(routes());
    await renderWithProviders(<DeviceScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('This device does not exist on the server.')).toBeOnTheScreen();
  });

  it('offers to try again when the device cannot be loaded', async () => {
    const table = routes();
    table['GET /api/v1/devices/4'] = { status: 500, body: { error: { code: 'internal', message: 'boom' } } };
    const fake = await seedHub(table);
    await renderWithProviders(<DeviceScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByRole('button', { name: 'Try again' })).toBeOnTheScreen();
    fake.setRoute('GET /api/v1/devices/4', { body: detail() });
    await fireEvent.press(screen.getByRole('button', { name: 'Try again' }));
    expect(await screen.findByText('nas.lan · 192.168.1.10')).toBeOnTheScreen();
  });
});

const { router } = jest.requireMock('expo-router') as { router: Record<'push', jest.Mock> };

const PROBE: Probe = {
  id: 3,
  device_id: 4,
  runner: 'agent',
  name: 'web check',
  kind: 'http',
  target: 'https://nas.lan',
  interval_sec: 60,
  timeout_sec: 10,
  expect: '',
  expect_status: 0,
  severity: 'warning',
  enabled: true,
  params: {},
  last_ok: false,
  last_checked_at: NOW,
  last_value: null,
  agent_supported: true,
  created_at: 1,
};

const ALERT: Alert = {
  id: 9,
  rule_id: 1,
  device_id: 4,
  device_name: 'nas',
  key: 'k',
  kind: 'metric',
  severity: 'critical',
  title: 'Disk almost full',
  detail: '',
  value: 97,
  fired_at: NOW - 2 * MINUTE - 10_000,
  resolved_at: null,
  last_notified_at: 0,
  acked_by: '',
  acked_at: null,
  facts: null,
};

/** The brief's device: a failing probe, a firing alert, hardware and a containers snapshot. */
function fullRoutes(body: DeviceDetail = detail()): FakeRoutes {
  return {
    ...routes(body),
    'GET /api/v1/devices/4/probes': {
      body: {
        items: [
          { ...PROBE, id: 7, name: 'ping', kind: 'icmp', target: '1.1.1.1', last_ok: true },
          PROBE,
          { ...PROBE, id: 8, name: 'beat', kind: 'push', target: '', enabled: false },
        ],
        next_cursor: null,
      },
    },
    'GET /api/v1/alerts': {
      body: { items: [ALERT, { ...ALERT, id: 10, severity: 'warning', title: 'Offline', resolved_at: NOW - 3 * 3_600_000 }], next_cursor: null },
    },
    'GET /api/v1/devices/4/inventory': {
      body: {
        hardware: {
          cpu: { model: 'Intel N100', cores: 4, threads: 4 },
          memory: { total: 17_179_869_184, swap_total: 0 },
          disks: [{ name: 'nvme0n1', model: 'WD SN770', size: 1_000_204_886_016, rotational: false }],
        },
        hardware_updated_at: 1,
        netinfo: { private_ips: ['192.168.1.10'], public_ip: '203.0.113.7' },
        netinfo_updated_at: 1,
      },
    },
    'GET /api/v1/devices/4/snapshots/containers': {
      body: {
        kind: 'containers',
        updated_at: NOW,
        data: {
          total: 1,
          truncated: false,
          containers: [
            { id: 'abc', name: 'nginx', image: 'nginx:1.27', state: 'running', health: '', created_at: 1, ports: [], restarts: 0 },
          ],
        },
      },
    },
  };
}

async function openFull(table: FakeRoutes = fullRoutes()) {
  const fake = await open(table);
  await screen.findByText('Intel N100');
  return fake;
}

describe('DeviceScreen resources and activity', () => {
  it('shows disks, interfaces, probes, alerts and hardware', async () => {
    await openFull();
    expect(screen.getByRole('header', { name: 'Disks' })).toBeOnTheScreen();
    expect(screen.getByLabelText('/, 40%')).toBeOnTheScreen();
    expect(screen.getByText('eth0')).toBeOnTheScreen();
    expect(screen.getByText('web check')).toBeOnTheScreen();
    expect(screen.getByText('✕ Failing')).toBeOnTheScreen();
    expect(screen.getByText('Disk almost full')).toBeOnTheScreen();
    expect(screen.getByText('16.0 GiB')).toBeOnTheScreen();

    await fireEvent.press(screen.getByText('web check'));
    expect(router.push).toHaveBeenLastCalledWith('/probe/3?device=4');
    await fireEvent.press(screen.getByText('Disk almost full'));
    expect(router.push).toHaveBeenLastCalledWith('/alert/9');
  });

  it('lists failing probes first and names their kind in the reader language', async () => {
    await openFull();
    const names = screen.getAllByRole('button').map((b) => b.props.accessibilityLabel as string);
    const probes = names.filter((n) => /^(web check|ping|beat),/.test(n));
    expect(probes).toEqual([
      'web check, HTTP · https://nas.lan, ✕ Failing',
      'ping, Ping (ICMP) · 1.1.1.1, ✓ OK',
      'beat, Heartbeat (push), Paused',
    ]);
  });

  it('reads out the severity and state of each recent alert', async () => {
    await openFull();
    expect(screen.getByRole('button', { name: 'Critical: Disk almost full, Firing · 2 min ago' })).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: 'Warning: Offline, Resolved · 3 h ago' })).toBeOnTheScreen();
  });

  it('shows the hardware rows the agent reported, addresses only in memory', async () => {
    await openFull();
    expect(screen.getByText('4 cores, 4 threads')).toBeOnTheScreen();
    expect(screen.getByText('Disk nvme0n1')).toBeOnTheScreen();
    expect(screen.getByText('WD SN770 · Solid-state')).toBeOnTheScreen();
    expect(screen.getByText('203.0.113.7')).toBeOnTheScreen();
    // No swap: no swap line.
    expect(screen.queryByText(/^Swap/)).toBeNull();
  });

  it('says when nothing is there yet', async () => {
    await open();
    expect(await screen.findByText('The agent has not reported its hardware yet.')).toBeOnTheScreen();
    expect(screen.getByText('No probes on this device.')).toBeOnTheScreen();
    expect(screen.getByText('No alerts for this device.')).toBeOnTheScreen();
    expect(await screen.findByText('The agent has not reported this yet.')).toBeOnTheScreen();
  });

  it('shows sensors and GPUs only when they are reported', async () => {
    await open();
    expect(screen.queryByRole('header', { name: 'Sensors' })).toBeNull();
    expect(screen.queryByRole('header', { name: 'GPUs' })).toBeNull();
    await resetTestState();
    const latest = [
      ...detail().latest,
      { metric: 'temp.celsius', label: 'cpu', ts: NOW, value: 51.4 },
      { metric: 'fan.rpm', label: 'fan1', ts: NOW, value: 1200 },
      { metric: 'gpu.usage', label: 'GPU 0', ts: NOW, value: 30 },
      { metric: 'gpu.mem_used', label: 'GPU 0', ts: NOW, value: 1024 ** 3 },
      { metric: 'gpu.mem_total', label: 'GPU 0', ts: NOW, value: 4 * 1024 ** 3 },
      { metric: 'diskio.read_bps', label: 'sda', ts: NOW, value: 4096 },
      { metric: 'diskio.write_bps', label: 'sda', ts: NOW, value: 0 },
    ];
    screen.unmount();
    await open(routes(detail({}, latest)));
    expect(screen.getByRole('header', { name: 'Sensors' })).toBeOnTheScreen();
    expect(screen.getByText('51 °C')).toBeOnTheScreen();
    expect(screen.getByText('1200 rpm')).toBeOnTheScreen();
    // The bar names its GPU, so two GPUs can be told apart (review M9).
    expect(screen.getByLabelText('GPU 0 usage, 30%')).toBeOnTheScreen();
    expect(screen.getByText('Video memory 1.0 GiB of 4.0 GiB')).toBeOnTheScreen();
    expect(screen.getByText('Read 4.0 KiB/s · Write 0 B/s')).toBeOnTheScreen();
  });

  it('refetches probes, alerts, hardware and snapshots on a pull', async () => {
    const fake = await openFull();
    await screen.findByText('nginx');
    const count = (path: string) => fake.requests.filter((r) => r.path === path).length;
    const paths = ['/api/v1/devices/4/probes', '/api/v1/alerts', '/api/v1/devices/4/inventory', '/api/v1/devices/4/snapshots/containers'];
    const before = paths.map(count);
    await act(async () => {
      screen.getByTestId('device-screen').props.refreshControl.props.onRefresh();
    });
    await waitFor(() => expect(paths.map(count)).toEqual(before.map((n) => n + 1)));
  });
});

describe('DeviceScreen snapshots', () => {
  it('shows snapshot sections for announced capabilities only', async () => {
    await openFull();
    expect(await screen.findByRole('header', { name: 'Containers' })).toBeOnTheScreen();
    expect(await screen.findByText('nginx')).toBeOnTheScreen();
    expect(screen.getByText('1 container')).toBeOnTheScreen();
    expect(screen.getByText('Running')).toBeOnTheScreen();
    expect(screen.queryByRole('header', { name: 'Disk health' })).toBeNull();
  });

  it('survives snapshot documents with missing or null lists', async () => {
    const table = fullRoutes(detail({ capabilities: ['snapshot.containers', 'snapshot.smart', 'snapshot.pools', 'snapshot.services'] }));
    table['GET /api/v1/devices/4/snapshots/containers'] = {
      body: { kind: 'containers', updated_at: NOW, data: { total: 0, truncated: false, containers: null } },
    };
    table['GET /api/v1/devices/4/snapshots/smart'] = { body: { kind: 'smart', updated_at: NOW, data: { disks: null } } };
    table['GET /api/v1/devices/4/snapshots/pools'] = {
      body: {
        kind: 'pools',
        updated_at: NOW,
        data: { pools: [{ type: 'zfs', name: 'tank', health: 'resilvering', state: '', used: 0, total: 0, members: [] }] },
      },
    };
    table['GET /api/v1/devices/4/snapshots/services'] = {
      body: { kind: 'services', updated_at: NOW, data: { failed_units: null, pkg_manager: 'apt', pkg_updates: -1 } },
    };
    await openFull(table);
    expect(await screen.findByText('0 containers')).toBeOnTheScreen();
    expect(await screen.findByText('tank')).toBeOnTheScreen();
    expect(screen.getByText('resilvering')).toBeOnTheScreen();
    expect(await screen.findByText('No failed services')).toBeOnTheScreen();
    expect(screen.getByText('Package updates (apt)')).toBeOnTheScreen();
    expect(screen.getByText('Unknown')).toBeOnTheScreen();
    expect(screen.getByRole('header', { name: 'Disk health' })).toBeOnTheScreen();
  });
});

describe('DeviceScreen router section (P4-g)', () => {
  const ROUTER: DeviceDetail['latest'] = [
    { metric: 'cpu.usage', label: '', ts: NOW, value: 5 },
    { metric: 'wan.up', label: 'wan', ts: NOW, value: 1 },
    { metric: 'wan.latency_ms', label: 'wan:1.1.1.1', ts: NOW, value: 12.4 },
    { metric: 'wan.loss_pct', label: 'wan:1.1.1.1', ts: NOW, value: 0 },
    // A second WAN that was disabled ten minutes ago: its last value stays on the hub.
    { metric: 'wan.up', label: 'wanb', ts: NOW - 10 * MINUTE, value: 1 },
    { metric: 'conntrack.count', label: '', ts: NOW, value: 1500 },
    { metric: 'conntrack.max', label: '', ts: NOW, value: 16384 },
    { metric: 'wifi.clients', label: 'radio0:home', ts: NOW, value: 3 },
    { metric: 'wifi.clients', label: 'radio1:home-5g', ts: NOW, value: 2 },
  ];

  it('is hidden on a device without router metrics', async () => {
    await open();
    expect(screen.queryByRole('header', { name: 'Router' })).toBeNull();
  });

  it('shows WAN state, latency, loss, connections and Wi-Fi clients', async () => {
    await open(routes(detail({}, ROUTER)));
    expect(screen.getByRole('header', { name: 'Router' })).toBeOnTheScreen();
    expect(screen.getByLabelText('WAN wan, ✓ Up')).toBeOnTheScreen();
    expect(screen.getByLabelText('WAN latency, wan · 1.1.1.1, 12 ms')).toBeOnTheScreen();
    expect(screen.getByLabelText('WAN packet loss, wan · 1.1.1.1, 0%')).toBeOnTheScreen();
    expect(screen.getByLabelText('Connections, 1500 of 16384')).toBeOnTheScreen();
    expect(screen.getByLabelText('Wi-Fi clients, 5')).toBeOnTheScreen();
    expect(screen.getByLabelText('home-5g, radio1, 2')).toBeOnTheScreen();
  });

  it('says when a router value stopped coming', async () => {
    await open(routes(detail({}, ROUTER)));
    expect(screen.getByLabelText('WAN wanb, Last reported 10 min ago, ✓ Up')).toBeOnTheScreen();
    expect(screen.queryByText(/Last reported/, { exact: false })).toBeOnTheScreen();
    expect(screen.getAllByText(/Last reported/)).toHaveLength(1);
  });

  it('marks nothing on an offline router whose values are all equally old', async () => {
    const old = ROUTER.filter((v) => v.label !== 'wanb').map((v) => ({ ...v, ts: NOW - 60 * MINUTE }));
    await open(routes(detail({ online: false, status: 'offline', last_seen: NOW - 60 * MINUTE }, old)));
    expect(screen.getByLabelText('WAN wan, ✓ Up')).toBeOnTheScreen();
    expect(screen.queryByText(/Last reported/)).toBeNull();
  });

  it('says so when the router reports no WAN', async () => {
    await open(routes(detail({}, [{ metric: 'dhcp.leases', label: '', ts: NOW, value: 4 }])));
    expect(screen.getByText('No WAN interface reported.')).toBeOnTheScreen();
  });
});

describe('DeviceScreen fix round 1', () => {
  // Review I1: the agent reports every second while the page is open.
  it('renders only what a live report changes', async () => {
    await openFull();
    await screen.findByText('nginx');
    await waitFor(() => expect(screen.getByText('Download 2.0 KiB/s')).toBeOnTheScreen());
    const chartRenders = () => MetricChart.mock.calls.length;
    const rowRenders = (title: string) => ListRow.mock.calls.filter(([props]) => props.title === title).length;
    const charts = chartRenders();
    const rows = ['nginx', 'web check', 'Disk almost full', 'Processor'].map(rowRenders);

    await act(async () => {
      streamHandler()({
        event: 'metrics',
        data: { ts: NOW + 1000, samples: [{ metric: 'cpu.usage', label: '', value: 77 }] },
      });
    });
    expect(await screen.findByLabelText('CPU, 77%')).toBeOnTheScreen();
    expect(chartRenders()).toBe(charts);
    expect(['nginx', 'web check', 'Disk almost full', 'Processor'].map(rowRenders)).toEqual(rows);
  });

  // Review: one request per query when the app resumes on the page, from the stream's resync.
  it('costs one request per query when the app resumes on the page', async () => {
    jest.useFakeTimers({ doNotFake: ['nextTick', 'setImmediate'] });
    const fake = await seedHub(fullRoutes());
    await renderWithProviders(<DeviceScreen />, { queryClient: testQueryClient() });
    await tick(10);
    // Older than the client's stale time, so a focus refetch would happen.
    await tick(15_000);
    const paths = ['/api/v1/devices/4', '/api/v1/devices/4/probes', '/api/v1/alerts', '/api/v1/devices/4/snapshots/containers'];
    const before = paths.map((p) => countRequests(fake, p));
    expect(before).toEqual([1, 1, 1, 1]);
    // To the background: the stream closes.
    await act(async () => focusManager.setFocused(false));
    useHubStream.mockImplementation(() => 'closed');
    await fireEvent.press(screen.getByRole('radio', { name: '24 h' }));
    // Back: the app is focused again and the stream reopens, which resyncs.
    await act(async () => focusManager.setFocused(true));
    useHubStream.mockImplementation(() => 'open');
    await fireEvent.press(screen.getByRole('radio', { name: '1 h' }));
    await tick(2000);
    expect(paths.map((p) => countRequests(fake, p))).toEqual([2, 2, 2, 2]);
  });

  it('keeps the drawn disks in their own order, so their colours stay', () => {
    const disk = (id: string, last: number) => ({ id, name: id, points: [{ ts: 1, value: last }] });
    const values = [50, 90, 10, 80, 70, 60, 5, 40, 30, 20];
    const list = values.map((v, i) => disk(`d${i}`, v));
    // d6 and d2 are the emptiest and are not drawn; the other eight keep the hub's order.
    expect(drawOrder(list).map((s) => s.id)).toEqual(['d0', 'd1', 'd3', 'd4', 'd5', 'd7', 'd8', 'd9', 'd2', 'd6']);
  });

  // Task 13 re-review: the rows read the device's capabilities, as the probe detail and the web do.
  it('explains a probe the agent does not run from the device capabilities', async () => {
    const table = fullRoutes(detail({ capabilities: ['snapshot.containers', 'probe.dns'] }));
    table['GET /api/v1/devices/4/probes'] = {
      body: { items: [{ ...PROBE, kind: 'tls', target: 'nas.lan:443', agent_supported: false }], next_cursor: null },
    };
    await openFull(table);
    // Guessed from the kind alone a TLS probe would read "needs an upgrade"; this agent announces
    // probe.dns, so it is current and only lacks the permission.
    expect(screen.getByRole('button', { name: 'web check, TLS certificate · nas.lan:443, ⚠︎ Not available on the device' })).toBeOnTheScreen();
  });

  it('strips hidden characters from probe names', async () => {
    const table = fullRoutes();
    table['GET /api/v1/devices/4/probes'] = { body: { items: [{ ...PROBE, name: 'web\u200b check\u202e' }], next_cursor: null } };
    await openFull(table);
    expect(screen.getByText('web check')).toBeOnTheScreen();
  });

  it('shows a SMART disk without a model and an odd pool health plainly', async () => {
    const table = fullRoutes(detail({ capabilities: ['snapshot.smart', 'snapshot.pools'] }));
    table['GET /api/v1/devices/4/snapshots/smart'] = {
      body: { kind: 'smart', updated_at: NOW, data: { disks: [{ name: 'sda', capacity: 1024 ** 4, supported: true, passed: true }] } },
    };
    table['GET /api/v1/devices/4/snapshots/pools'] = {
      body: {
        kind: 'pools',
        updated_at: NOW,
        data: { pools: [{ type: 'md', name: 'md0', health: 'constructor', state: '', used: 0, total: 0, members: [] }] },
      },
    };
    await openFull(table);
    expect(await screen.findByText('1.0 TiB')).toBeOnTheScreen();
    expect(await screen.findByText('constructor')).toBeOnTheScreen();
  });

  const ROUTER: DeviceDetail['latest'] = [
    { metric: 'wan.up', label: 'wan', ts: NOW, value: 1 },
    { metric: 'wan.mwan3_online', label: 'wan', ts: NOW, value: 0 },
    { metric: 'dhcp.leases', label: '', ts: NOW, value: 12 },
  ];

  it('notes a WAN that mwan3 took offline and shows the DHCP leases', async () => {
    await open(routes(detail({}, ROUTER)));
    expect(screen.getByLabelText('WAN wan, mwan3: offline, ✓ Up')).toBeOnTheScreen();
    expect(screen.getByLabelText('DHCP leases, 12')).toBeOnTheScreen();
  });

  // Review M1: the hub writes traffic values every minute even while the router is away.
  it('marks nothing on an offline router whose hub-written traffic values are fresh', async () => {
    const away = NOW - 60 * MINUTE;
    const latest = [
      ...ROUTER.map((v) => ({ ...v, ts: away })),
      { metric: 'traffic.used', label: '', ts: NOW, value: 1024 },
    ];
    await open(routes(detail({ online: false, status: 'offline', last_seen: away }, latest)));
    expect(screen.getByRole('header', { name: 'Router' })).toBeOnTheScreen();
    expect(screen.queryByText(/Last reported/)).toBeNull();
  });
});
