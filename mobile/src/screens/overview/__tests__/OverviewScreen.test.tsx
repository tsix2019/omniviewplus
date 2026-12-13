import { focusManager } from '@tanstack/react-query';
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
// useAgo passes through; device cards call it once per render with their device's
// last_seen, so its calls count card renders.
jest.mock('@/format/useNow', () => {
  const actual = jest.requireActual('@/format/useNow');
  return { ...actual, useAgo: jest.fn(actual.useAgo) };
});

// The first test of a cold run also pays for compiling the screen (review M10).
jest.setTimeout(20_000);

const { router, useIsFocused } = jest.requireMock('expo-router') as {
  router: Record<'push' | 'navigate', jest.Mock>;
  useIsFocused: jest.Mock;
};
const { useHubStream } = jest.requireMock('@/api/useHubStream') as { useHubStream: jest.Mock };
const { useAgo } = jest.requireMock('@/format/useNow') as { useAgo: jest.Mock };

const MINUTE = 60_000;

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
    // Distinct per device, so useAgo calls tell the cards apart.
    last_seen: Date.now() - id * 1000,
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

/** Built per test, so "last seen 5 min ago" holds however long the run takes. */
function makeOverview(): Overview {
  return {
    summary: { total: 3, online: 2, offline: 1, never_connected: 0, firing_alerts: 2, failing_probes: 1 },
    groups: ['edge', 'home'],
    devices: [
      device(1, { name: 'nas', group: 'home', cpu: 12.5, mem: 48, disk_max: 71 }),
      device(2, { name: 'router', group: 'edge', cpu: 3, alerts_firing: 2 }),
      device(3, {
        name: 'pi',
        group: 'home',
        status: 'offline',
        online: false,
        last_seen: Date.now() - 5 * MINUTE - 10_000,
        cpu: null,
        mem: null,
        disk_max: null,
      }),
    ],
  };
}

let OVERVIEW: Overview;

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

/** Advances fake timers (debounce, poll, the query cache's notify tick) and settles promises. */
async function tick(ms = 0): Promise<void> {
  await act(async () => {
    await jest.advanceTimersByTimeAsync(ms);
  });
}

/** Re-renders the screen (typing in the search field), so a changed stream mock takes effect. */
async function rerender(): Promise<void> {
  const search = screen.getByLabelText('Search devices');
  await fireEvent.changeText(search, ' ');
  await fireEvent.changeText(search, '');
}

async function open(body: Overview = OVERVIEW, options: { fakeTimers?: boolean } = {}): Promise<FakeHub> {
  if (options.fakeTimers) jest.useFakeTimers({ doNotFake: ['nextTick', 'setImmediate'] });
  const fake = await seedHub({ 'GET /api/v1/overview': { body } });
  await renderWithProviders(<OverviewScreen />, { queryClient: testQueryClient() });
  if (options.fakeTimers) await tick(10);
  else await screen.findByTestId(body.devices[0] ? `device-card-${body.devices[0].id}` : 'overview-screen');
  return fake;
}

beforeEach(async () => {
  await resetTestState();
  OVERVIEW = makeOverview();
  useHubStream.mockImplementation(() => 'open');
  useIsFocused.mockImplementation(() => true);
});

afterEach(() => {
  jest.useRealTimers();
  focusManager.setFocused(undefined);
});

describe('OverviewScreen', () => {
  it('shows the hub, the summary and the devices with problems first', async () => {
    const fake = await open();
    expect(screen.getByText('Home', { includeHiddenElements: true })).toBeOnTheScreen();
    expect(screen.getByLabelText('Online, 2, of 3 devices')).toBeOnTheScreen();
    expect(screen.getByLabelText('Offline, 1')).toBeOnTheScreen();
    expect(screen.getByLabelText('Firing alerts, 2')).toBeOnTheScreen();
    expect(cardOrder()).toEqual(['device-card-2', 'device-card-3', 'device-card-1']);
    expect(
      within(screen.getByTestId('device-card-2')).getByText('2 alerts firing', { includeHiddenElements: true }),
    ).toBeOnTheScreen();
    expect(useHubStream).toHaveBeenCalledWith(['overview', 'alerts'], expect.any(Function));
    // One request on open: a stream that opens at once does not refetch (review M6).
    expect(overviewRequests(fake)).toBe(1);
  });

  it('reads the hub, the user and the live state out as one control', async () => {
    await open();
    expect(
      screen.getByRole('button', { name: 'Server Home, Signed in as admin, Live updates: Connected' }),
    ).toBeOnTheScreen();
    // The card's own text and live indicator are not extra screen-reader stops (review M5).
    expect(screen.queryByLabelText('Live updates: Connected')).toBeNull();
  });

  it('reads out every line a device card shows (review I1)', async () => {
    await open({
      ...OVERVIEW,
      devices: [...OVERVIEW.devices, device(4, { name: 'db', probes_failing: 1 })],
    });
    expect(screen.getByRole('button', { name: 'nas, Online, CPU 12.5%, memory 48%, disk 71%' })).toBeOnTheScreen();
    expect(
      screen.getByRole('button', { name: 'router, Online, CPU 3%, memory 20%, disk 30%, 2 alerts firing' }),
    ).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: 'db, Online, CPU 10%, memory 20%, disk 30%, 1 probe failing' })).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: 'pi, Offline · last seen 5 min ago' })).toBeOnTheScreen();
    // The usage bars are not extra stops inside the card.
    expect(screen.queryByLabelText('CPU, 12.5%')).toBeNull();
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
    expect(screen.getByRole('button', { name: 'new, Never connected' })).toBeOnTheScreen();
    expect(
      within(screen.getByTestId('device-card-3')).getByText('Never connected', { includeHiddenElements: true }),
    ).toBeOnTheScreen();
    expect(
      within(screen.getByTestId('device-card-2')).getByText(/^Offline · last seen /, { includeHiddenElements: true }),
    ).toBeOnTheScreen();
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
    await fireEvent.press(screen.getByTestId('device-card-3'));
    expect(router.push).toHaveBeenLastCalledWith('/device/3');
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
    expect(await screen.findByRole('button', { name: 'nas, Online, CPU 99%, memory 48%, disk 71%' })).toBeOnTheScreen();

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
    expect(screen.getByRole('button', { name: 'nas, Online, CPU 99%, memory 48%, disk 71%' })).toBeOnTheScreen();
    expect(overviewRequests(fake)).toBe(1);
  });

  it('re-renders only the card whose device changed (review I3)', async () => {
    await open();
    const [nas, router2, pi] = OVERVIEW.devices;
    const renders = (d: DeviceSummary) => useAgo.mock.calls.filter(([ts]) => ts === d.last_seen).length;
    const before = [renders(nas), renders(router2), renders(pi)];
    expect(before.every((n) => n > 0)).toBe(true);

    await act(async () => {
      streamHandler()({ event: 'device.summary', data: { id: 1, cpu: 99, mem: 48, disk_max: 71, rx_bps: 1, tx_bps: 1 } });
    });
    await screen.findByRole('button', { name: 'nas, Online, CPU 99%, memory 48%, disk 71%' });
    expect(renders(nas)).toBeGreaterThan(before[0]);
    expect(renders(router2)).toBe(before[1]);
    expect(renders(pi)).toBe(before[2]);
  });

  it('reloads once, shortly after a burst of alert events', async () => {
    const fake = await open(OVERVIEW, { fakeTimers: true });
    fake.setRoute('GET /api/v1/overview', {
      body: { ...OVERVIEW, summary: { ...OVERVIEW.summary, firing_alerts: 5 } },
    });
    await act(async () => {
      streamHandler()({ event: 'alert.fired', data: { id: 1 } });
      streamHandler()({ event: 'alert.fired', data: { id: 2 } });
      streamHandler()({ event: 'alert.resolved', data: { id: 1 } });
    });
    await tick(999);
    expect(overviewRequests(fake)).toBe(1);
    await tick(1);
    await tick(10);
    expect(overviewRequests(fake)).toBe(2);
    expect(screen.getByLabelText('Firing alerts, 5')).toBeOnTheScreen();
  });

  it('reloads when the stream names a device it does not list yet, once per device', async () => {
    const fake = await open(OVERVIEW, { fakeTimers: true });
    const event = { event: 'device.status', data: { id: 4, online: true, last_seen: Date.now() } };
    // The reload does not list device 4 yet (it was deleted, or the list raced its enrolment).
    await act(async () => streamHandler()(event));
    await tick(1000);
    await tick(10);
    expect(overviewRequests(fake)).toBe(2);
    await act(async () => streamHandler()(event));
    await tick(2000);
    expect(overviewRequests(fake)).toBe(2);

    fake.setRoute('GET /api/v1/overview', {
      body: { ...OVERVIEW, devices: [...OVERVIEW.devices, device(5, { name: 'laptop' })] },
    });
    await act(async () => streamHandler()({ ...event, data: { ...event.data, id: 5 } }));
    await tick(1000);
    await tick(10);
    expect(overviewRequests(fake)).toBe(3);
    expect(screen.getByText('laptop', { includeHiddenElements: true })).toBeOnTheScreen();
  });

  it('refreshes every minute while focused, for counts the stream does not carry', async () => {
    const fake = await open(OVERVIEW, { fakeTimers: true });
    expect(overviewRequests(fake)).toBe(1);
    await tick(60_000);
    expect(overviewRequests(fake)).toBe(2);
  });

  it('neither refreshes nor streams while another tab is shown', async () => {
    useIsFocused.mockImplementation(() => false);
    const fake = await open(OVERVIEW, { fakeTimers: true });
    await tick(120_000);
    expect(overviewRequests(fake)).toBe(1);
    expect(useHubStream).toHaveBeenLastCalledWith([], expect.any(Function));
  });

  it('costs one request when the app resumes on the overview (review I2)', async () => {
    const fake = await open(OVERVIEW, { fakeTimers: true });
    // To the background: the stream closes.
    await act(async () => focusManager.setFocused(false));
    useHubStream.mockImplementation(() => 'closed');
    await rerender();
    // Back: the app is focused again and the stream reopens, which resyncs.
    await act(async () => focusManager.setFocused(true));
    useHubStream.mockImplementation(() => 'open');
    await rerender();
    await tick(2000);
    expect(overviewRequests(fake)).toBe(2);
  });

  it('costs no request when the app resumes on another tab (review I2)', async () => {
    useIsFocused.mockImplementation(() => false);
    const fake = await open(OVERVIEW, { fakeTimers: true });
    await act(async () => focusManager.setFocused(false));
    await act(async () => focusManager.setFocused(true));
    await tick(2000);
    expect(overviewRequests(fake)).toBe(1);
  });

  it('cancels a pending reload when the screen resyncs', async () => {
    const fake = await open(OVERVIEW, { fakeTimers: true });
    await act(async () => streamHandler()({ event: 'alert.fired', data: { id: 1 } }));
    // The stream drops and opens again, which resyncs.
    useHubStream.mockImplementation(() => 'reconnecting');
    await rerender();
    useHubStream.mockImplementation(() => 'open');
    await rerender();
    await tick(2000);
    expect(overviewRequests(fake)).toBe(2);
  });

  it('drops a pending reload when the tab loses focus (review M3)', async () => {
    const fake = await open(OVERVIEW, { fakeTimers: true });
    await act(async () => streamHandler()({ event: 'alert.fired', data: { id: 1 } }));
    useIsFocused.mockImplementation(() => false);
    await rerender();
    await tick(2000);
    expect(overviewRequests(fake)).toBe(1);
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
    expect(await screen.findByRole('header', { name: 'No devices yet' })).toBeOnTheScreen();
  });

  it('offers a retry when nothing could be loaded, without the pull spinner', async () => {
    const fake = await seedHub({
      'GET /api/v1/overview': { status: 500, body: { error: { code: 'internal', message: 'x' } } },
    });
    await renderWithProviders(<OverviewScreen />, { queryClient: testQueryClient() });
    const retry = await screen.findByRole('button', { name: 'Try again' });
    // The retried request hangs, so a spinner it started would still show.
    fake.fetch.mockImplementationOnce(() => new Promise(() => {}));
    await fireEvent.press(retry);
    expect(fake.fetch).toHaveBeenCalledTimes(2);
    expect(screen.getByTestId('overview-screen').props.refreshControl.props.refreshing).toBe(false);
  });

  it('renders nothing without an active hub (the tab layout redirects)', async () => {
    await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW } });
    useHubs.setState({ hubs: [], activeHubId: null });
    await renderWithProviders(<OverviewScreen />, { queryClient: testQueryClient() });
    expect(screen.queryByLabelText('Search devices')).toBeNull();
  });

  it('is translated, with Chinese separators in the spoken labels', async () => {
    await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW } });
    await renderWithProviders(<OverviewScreen />, { queryClient: testQueryClient(), language: 'zh-CN' });
    expect(await screen.findByLabelText('搜索设备')).toBeOnTheScreen();
    expect(
      await screen.findByRole('button', { name: 'router，在线，CPU 3%，内存 20%，磁盘 30%，2 条告警进行中' }),
    ).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: '服务端 Home，当前用户：admin，实时更新：已连接' })).toBeOnTheScreen();
  });
});
