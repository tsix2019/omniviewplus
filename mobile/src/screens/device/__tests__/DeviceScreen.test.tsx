import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';
import { Linking } from 'react-native';

import type { DeviceDetail, MetricSeries } from '@/api/types';
import { renderWithProviders } from '@/test/render';
import { queryParams, resetTestState, seedHub, testQueryClient, type FakeRequest, type FakeRoutes } from '@/test/fakeHub';

import DeviceScreen from '../DeviceScreen';

jest.mock('expo-router', () => ({
  Stack: { Screen: jest.fn(() => null) },
  router: { push: jest.fn(), navigate: jest.fn(), replace: jest.fn(), back: jest.fn() },
  useLocalSearchParams: jest.fn(() => ({ id: '4' })),
  useIsFocused: () => true,
}));
jest.mock('@/api/useHubStream', () => ({ useHubStream: jest.fn(() => 'open') }));

// The first test of a cold run also pays for compiling the screen.
jest.setTimeout(20_000);

const { Stack, useLocalSearchParams } = jest.requireMock('expo-router') as {
  Stack: { Screen: jest.Mock };
  useLocalSearchParams: jest.Mock;
};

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
});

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

  it('leaves out an address that was not kept in the offline cache', async () => {
    const fake = await seedHub(routes(detail({ last_ip: '' })));
    await renderWithProviders(<DeviceScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('nas.lan')).toBeOnTheScreen();
    expect(fake.requests.length).toBeGreaterThan(0);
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
