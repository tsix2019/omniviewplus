import { act, fireEvent, screen, within } from '@testing-library/react-native';

import type { DeviceSummary, Overview } from '@/api/types';
import { useHubs } from '@/stores/hubs';
import { renderWithProviders } from '@/test/render';
import { resetTestState, seedHub, testQueryClient, type FakeHub } from '@/test/fakeHub';

import OverviewScreen from '../OverviewScreen';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), navigate: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
  useIsFocused: jest.fn(() => true),
}));
jest.mock('@/api/useHubStream', () => ({ useHubStream: jest.fn(() => 'open') }));

const { router, useIsFocused } = jest.requireMock('expo-router') as {
  router: Record<'push' | 'navigate', jest.Mock>;
  useIsFocused: jest.Mock;
};
const { useHubStream } = jest.requireMock('@/api/useHubStream') as { useHubStream: jest.Mock };

function device(id: number, patch: Partial<DeviceSummary>): DeviceSummary {
  return {
    id,
    name: `dev${id}`,
    group: '',
    note: '',
    hostname: `host${id}`,
    os: 'linux',
    arch: 'amd64',
    platform: 'debian',
    agent_version: '0.6.0',
    last_ip: `10.0.0.${id}`,
    last_seen: Date.now(),
    online: true,
    status: 'online',
    cpu: 10,
    mem: 20,
    disk_max: 30,
    rx_bps: 1500,
    tx_bps: 250,
    uptime: 100,
    probes_total: 0,
    probes_failing: 0,
    alerts_firing: 0,
    ...patch,
  };
}

const OVERVIEW: Overview = {
  summary: { total: 3, online: 2, offline: 1, never_connected: 0, firing_alerts: 2, failing_probes: 1 },
  groups: ['edge', 'home'],
  devices: [
    device(1, { name: 'nas', group: 'home', cpu: 12.5, mem: 48, disk_max: 71 }),
    device(2, { name: 'router', group: 'edge', cpu: 3, alerts_firing: 2 }),
    device(3, { name: 'pi', group: 'home', status: 'offline', online: false, cpu: null, mem: null, disk_max: null }),
  ],
};

function cardOrder(): string[] {
  return screen.getAllByTestId(/^device-card-/).map((el) => String(el.props.testID));
}

function overviewRequests(fake: FakeHub): number {
  return fake.requests.filter((r) => r.method === 'GET' && r.path === '/api/v1/overview').length;
}

/** The onEvent the screen last handed to the stream. */
function streamHandler(): (e: unknown) => void {
  return useHubStream.mock.calls[useHubStream.mock.calls.length - 1][1] as (e: unknown) => void;
}

async function open(body: Overview = OVERVIEW): Promise<FakeHub> {
  const fake = await seedHub({ 'GET /api/v1/overview': { body } });
  await renderWithProviders(<OverviewScreen />, { queryClient: testQueryClient() });
  await screen.findByText(body.devices[0]?.name ?? 'No devices yet');
  return fake;
}

beforeEach(async () => {
  await resetTestState();
  useHubStream.mockImplementation(() => 'open');
  useIsFocused.mockImplementation(() => true);
});

afterEach(() => {
  jest.useRealTimers();
});

describe('OverviewScreen', () => {
  it('shows the hub, the summary and the devices with problems first', async () => {
    const fake = await open();
    expect(screen.getByText('Home')).toBeOnTheScreen();
    expect(screen.getByLabelText('Live updates: Connected')).toBeOnTheScreen();
    expect(screen.getByLabelText('Online, 2, of 3 devices')).toBeOnTheScreen();
    expect(screen.getByLabelText('Offline, 1')).toBeOnTheScreen();
    expect(screen.getByLabelText('Firing alerts, 2')).toBeOnTheScreen();
    expect(cardOrder()).toEqual(['device-card-2', 'device-card-3', 'device-card-1']);
    expect(screen.getByLabelText('nas, Online, CPU 12.5%, memory 48%, disk 71%')).toBeOnTheScreen();
    expect(within(screen.getByTestId('device-card-2')).getByText('2 alerts firing')).toBeOnTheScreen();
    expect(useHubStream).toHaveBeenCalledWith(['overview', 'alerts'], expect.any(Function));
    // One request on open: a stream that opens at once does not refetch (review M6).
    expect(overviewRequests(fake)).toBe(1);
  });

  it('reads the hub, the user and the live state out as one control', async () => {
    await open();
    expect(
      screen.getByRole('button', { name: 'Server Home, Signed in as admin, Live updates: Connected' }),
    ).toBeOnTheScreen();
  });

  it('counts never-connected devices apart from online and offline ones', async () => {
    await open({
      summary: { total: 3, online: 1, offline: 1, never_connected: 1, firing_alerts: 0, failing_probes: 0 },
      groups: [],
      devices: [
        device(1, { name: 'nas' }),
        device(2, { name: 'pi', status: 'offline', online: false, cpu: null, mem: null, disk_max: null }),
        device(3, { name: 'new', status: 'never', online: false, last_seen: 0, cpu: null, mem: null, disk_max: null }),
      ],
    });
    expect(screen.getByLabelText('Online, 1, of 3 devices')).toBeOnTheScreen();
    expect(screen.getByLabelText('Offline, 1, 1 never connected')).toBeOnTheScreen();
    expect(screen.getByLabelText('new, Never connected, CPU —, memory —, disk —')).toBeOnTheScreen();
    expect(within(screen.getByTestId('device-card-3')).getByText('Never connected')).toBeOnTheScreen();
    expect(within(screen.getByTestId('device-card-2')).getByText(/^Offline · last seen /)).toBeOnTheScreen();
    // Never-connected devices sort last.
    expect(cardOrder()).toEqual(['device-card-2', 'device-card-1', 'device-card-3']);
  });

  it('searches, filters by group and sorts', async () => {
    await open();
    await fireEvent.changeText(screen.getByLabelText('Search devices'), 'pi');
    expect(cardOrder()).toEqual(['device-card-3']);

    await fireEvent.changeText(screen.getByLabelText('Search devices'), 'nothing like it');
    expect(screen.getByRole('header', { name: 'No device matches' })).toBeOnTheScreen();

    await fireEvent.changeText(screen.getByLabelText('Search devices'), '');
    await fireEvent.press(screen.getByRole('radio', { name: 'edge' }));
    expect(cardOrder()).toEqual(['device-card-2']);

    await fireEvent.press(screen.getByRole('radio', { name: 'All groups' }));
    await fireEvent.press(screen.getByRole('radio', { name: 'Name' }));
    expect(cardOrder()).toEqual(['device-card-1', 'device-card-3', 'device-card-2']);
  });

  it('opens a device, the alerts tab and the probe list', async () => {
    await open();
    await fireEvent.press(screen.getByTestId('device-card-1'));
    expect(router.push).toHaveBeenLastCalledWith('/device/1');
    await fireEvent.press(screen.getByLabelText('Firing alerts, 2'));
    expect(router.navigate).toHaveBeenLastCalledWith('/alerts');
    await fireEvent.press(screen.getByLabelText('Failing probes, 1'));
    expect(router.push).toHaveBeenLastCalledWith('/overview/probes');
    await fireEvent.press(screen.getByRole('button', { name: /^Server Home/ }));
    expect(router.push).toHaveBeenLastCalledWith('/settings/hubs');
  });

  it('applies live numbers and states from the stream', async () => {
    const fake = await open();
    await act(async () => {
      streamHandler()({ event: 'device.summary', data: { id: 1, cpu: 99, mem: 48, disk_max: 71, rx_bps: 1, tx_bps: 1 } });
    });
    // The query cache tells its observers on the next tick.
    expect(await screen.findByLabelText('nas, Online, CPU 99%, memory 48%, disk 71%')).toBeOnTheScreen();

    await act(async () => {
      streamHandler()({ event: 'device.status', data: { id: 3, online: true, last_seen: Date.now() } });
    });
    expect(await screen.findByLabelText('Online, 3, of 3 devices')).toBeOnTheScreen();
    expect(screen.getByLabelText('Offline, 0')).toBeOnTheScreen();

    // Malformed events change nothing and cost no request.
    await act(async () => {
      streamHandler()({ event: 'device.summary', data: { id: 1, cpu: 'lots' } });
      streamHandler()({ event: 'device.status', data: 'not json' });
    });
    expect(screen.getByLabelText('nas, Online, CPU 99%, memory 48%, disk 71%')).toBeOnTheScreen();
    expect(overviewRequests(fake)).toBe(1);
  });

  it('reloads once, shortly after a burst of alert events', async () => {
    const fake = await open();
    fake.setRoute('GET /api/v1/overview', {
      body: { ...OVERVIEW, summary: { ...OVERVIEW.summary, firing_alerts: 5 } },
    });
    await act(async () => {
      streamHandler()({ event: 'alert.fired', data: { id: 1 } });
      streamHandler()({ event: 'alert.fired', data: { id: 2 } });
      streamHandler()({ event: 'alert.resolved', data: { id: 1 } });
    });
    expect(overviewRequests(fake)).toBe(1);
    expect(await screen.findByLabelText('Firing alerts, 5', {}, { timeout: 3000 })).toBeOnTheScreen();
    expect(overviewRequests(fake)).toBe(2);
  });

  it('reloads when the stream names a device it does not list yet', async () => {
    const fake = await open();
    fake.setRoute('GET /api/v1/overview', {
      body: { ...OVERVIEW, devices: [...OVERVIEW.devices, device(4, { name: 'laptop' })] },
    });
    await act(async () => {
      streamHandler()({ event: 'device.status', data: { id: 4, online: true, last_seen: Date.now() } });
    });
    expect(overviewRequests(fake)).toBe(1);
    expect(await screen.findByText('laptop', {}, { timeout: 3000 })).toBeOnTheScreen();
    expect(overviewRequests(fake)).toBe(2);
  });

  it('refreshes every minute while focused, for counts the stream does not carry', async () => {
    jest.useFakeTimers({ doNotFake: ['nextTick', 'setImmediate'] });
    const fake = await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW } });
    await renderWithProviders(<OverviewScreen />, { queryClient: testQueryClient() });
    await act(async () => {
      await jest.advanceTimersByTimeAsync(10);
    });
    expect(overviewRequests(fake)).toBe(1);
    await act(async () => {
      await jest.advanceTimersByTimeAsync(60_000);
    });
    expect(overviewRequests(fake)).toBe(2);
  });

  it('neither refreshes nor streams while another tab is shown', async () => {
    useIsFocused.mockImplementation(() => false);
    jest.useFakeTimers({ doNotFake: ['nextTick', 'setImmediate'] });
    const fake = await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW } });
    await renderWithProviders(<OverviewScreen />, { queryClient: testQueryClient() });
    await act(async () => {
      await jest.advanceTimersByTimeAsync(120_000);
    });
    expect(overviewRequests(fake)).toBe(1);
    expect(useHubStream).toHaveBeenLastCalledWith([], expect.any(Function));
  });

  it('cancels a pending reload when the screen resyncs', async () => {
    const fake = await open();
    await act(async () => {
      streamHandler()({ event: 'alert.fired', data: { id: 1 } });
    });
    // The stream drops and opens again, which resyncs; typing re-renders the screen.
    useHubStream.mockImplementation(() => 'reconnecting');
    await fireEvent.changeText(screen.getByLabelText('Search devices'), 'n');
    expect(screen.getByLabelText('Live updates: Reconnecting…')).toBeOnTheScreen();
    useHubStream.mockImplementation(() => 'open');
    await fireEvent.changeText(screen.getByLabelText('Search devices'), '');
    expect(screen.getByLabelText('Live updates: Connected')).toBeOnTheScreen();
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 1500));
    });
    expect(overviewRequests(fake)).toBe(2);
  });

  it('forgets a group filter whose group is gone', async () => {
    const fake = await open();
    await fireEvent.press(screen.getByRole('radio', { name: 'edge' }));
    expect(cardOrder()).toEqual(['device-card-2']);
    fake.setRoute('GET /api/v1/overview', {
      body: { ...OVERVIEW, groups: ['home'], devices: OVERVIEW.devices.map((d) => ({ ...d, group: 'home' })) },
    });
    // Pull to refresh.
    const list = screen.getByTestId('overview-screen');
    await act(async () => {
      list.props.refreshControl.props.onRefresh();
    });
    expect(await screen.findByRole('radio', { name: 'All groups', checked: true })).toBeOnTheScreen();
    expect(cardOrder()).toEqual(['device-card-2', 'device-card-3', 'device-card-1']);
  });

  it('says when the hub has no devices yet', async () => {
    await open({
      summary: { total: 0, online: 0, offline: 0, never_connected: 0, firing_alerts: 0, failing_probes: 0 },
      groups: [],
      devices: [],
    });
    expect(screen.getByRole('header', { name: 'No devices yet' })).toBeOnTheScreen();
  });

  it('offers a retry when nothing could be loaded', async () => {
    await seedHub({ 'GET /api/v1/overview': { status: 500, body: { error: { code: 'internal', message: 'x' } } } });
    await renderWithProviders(<OverviewScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByRole('button', { name: 'Try again' })).toBeOnTheScreen();
  });

  it('renders nothing without an active hub (the tab layout redirects)', async () => {
    await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW } });
    useHubs.setState({ hubs: [], activeHubId: null });
    await renderWithProviders(<OverviewScreen />, { queryClient: testQueryClient() });
    expect(screen.queryByLabelText('Search devices')).toBeNull();
  });

  it('is translated', async () => {
    await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW } });
    await renderWithProviders(<OverviewScreen />, { queryClient: testQueryClient(), language: 'zh-CN' });
    expect(await screen.findByLabelText('搜索设备')).toBeOnTheScreen();
  });
});
