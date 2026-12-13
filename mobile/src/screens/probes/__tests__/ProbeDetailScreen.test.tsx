import { focusManager } from '@tanstack/react-query';
import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';
import { useEffect, useState } from 'react';

import type { Probe, ProbeHistory } from '@/api/types';
import { renderWithProviders } from '@/test/render';
import { resetTestState, seedHub, testQueryClient } from '@/test/fakeHub';

import ProbeDetailScreen from '../ProbeDetailScreen';

jest.mock('expo-router', () => ({
  Stack: { Screen: jest.fn(() => null) },
  router: { push: jest.fn() },
  useLocalSearchParams: jest.fn(() => ({ id: '3', device: '4' })),
  useIsFocused: jest.fn(() => true),
}));
jest.mock('@/api/useHubStream', () => ({ useHubStream: jest.fn(() => 'open') }));

const { Stack, router, useLocalSearchParams, useIsFocused } = jest.requireMock('expo-router') as {
  Stack: { Screen: jest.Mock };
  router: Record<'push', jest.Mock>;
  useLocalSearchParams: jest.Mock;
  useIsFocused: jest.Mock;
};
const { useHubStream } = jest.requireMock('@/api/useHubStream') as { useHubStream: jest.Mock };

function lastOnEvent(): (event: unknown) => void {
  return useHubStream.mock.calls[useHubStream.mock.calls.length - 1][1] as (event: unknown) => void;
}

const CHECKED = Date.now() - 60_000;

function probe(patch: Partial<Probe> = {}): Probe {
  return {
    id: 3,
    device_id: 4,
    runner: 'agent',
    name: 'web',
    kind: 'tls',
    target: 'nas.lan:443',
    interval_sec: 60,
    timeout_sec: 10,
    expect: '',
    expect_status: 0,
    severity: 'warning',
    enabled: true,
    params: {},
    last_ok: false,
    last_checked_at: CHECKED,
    last_value: 12.5,
    agent_supported: true,
    created_at: 1,
    ...patch,
  };
}

const HISTORY: ProbeHistory = {
  probe_id: 3,
  from: 0,
  to: 1,
  resolution: '1h',
  points: [
    { ts: 1, ok_count: 59, total: 60, latency_ms: 20, detail: '' },
    { ts: 2, ok_count: 60, total: 60, latency_ms: 30, detail: '' },
  ],
};

const list = (...items: Probe[]) => ({ body: { items, next_cursor: null } });

/** Advances fake timers and settles promises. */
async function tick(ms: number): Promise<void> {
  await act(async () => {
    await jest.advanceTimersByTimeAsync(ms);
  });
}

// Re-renders the screen so a changed focus mock takes effect.
let bump: () => void = () => {};
function Host() {
  const [, setCount] = useState(0);
  useEffect(() => {
    bump = () => setCount((n) => n + 1);
  }, []);
  return <ProbeDetailScreen />;
}

beforeEach(async () => {
  await resetTestState();
  jest.clearAllMocks();
  useHubStream.mockImplementation(() => 'open');
  useIsFocused.mockReturnValue(true);
  useLocalSearchParams.mockReturnValue({ id: '3', device: '4' });
});

describe('ProbeDetailScreen', () => {
  it("shows the state, the last value, the availability and the latency chart of a device's probe", async () => {
    const fake = await seedHub({
      'GET /api/v1/devices/4/probes': list(probe()),
      'GET /api/v1/probes/3/history': { body: HISTORY },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('✕ Failing')).toBeOnTheScreen();
    expect(screen.getByText('12 days left')).toBeOnTheScreen();
    expect(screen.getByText('Last checked 1 min ago')).toBeOnTheScreen();
    expect(await screen.findByLabelText('Availability (24 h), 99.17%')).toBeOnTheScreen();
    expect(screen.getByRole('header', { name: 'Latency (24 h)' })).toBeOnTheScreen();
    expect(screen.getByLabelText('Type, TLS certificate')).toBeOnTheScreen();
    expect(screen.getByLabelText('Target, nas.lan:443')).toBeOnTheScreen();
    expect(screen.getByLabelText('Interval, Every 60 s')).toBeOnTheScreen();
    const header = Stack.Screen.mock.calls[Stack.Screen.mock.calls.length - 1][0] as { options: object };
    expect(header.options).toMatchObject({ headerShown: true, title: 'web' });

    // Live results of the device's probes come on the device topic, and only that topic.
    expect(useHubStream).toHaveBeenLastCalledWith(['device:4'], expect.any(Function));
    expect(fake.requests.some((r) => r.path === '/api/v1/probes')).toBe(false);

    await fireEvent.press(screen.getByLabelText('Runs on, Device'));
    expect(router.push).toHaveBeenLastCalledWith('/device/4');
  });

  it('shows a live result at once', async () => {
    await seedHub({
      'GET /api/v1/devices/4/probes': list(probe()),
      'GET /api/v1/probes/3/history': { body: HISTORY },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('✕ Failing')).toBeOnTheScreen();
    await act(async () =>
      lastOnEvent()({ event: 'probe', data: { id: 3, ok: true, latency_ms: 5, checked_at: Date.now() } }),
    );
    expect(await screen.findByText('✓ OK')).toBeOnTheScreen();
    expect(screen.getByText('Last checked just now')).toBeOnTheScreen();
    // Another probe's result changes nothing.
    await act(async () =>
      lastOnEvent()({ event: 'probe', data: { id: 5, ok: false, latency_ms: 5, checked_at: Date.now() + 1 } }),
    );
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 10));
    });
    expect(screen.getByText('✓ OK')).toBeOnTheScreen();
  });

  it('finds a hub probe in the list of every probe, and refreshes it every minute (A9)', async () => {
    jest.useFakeTimers();
    try {
      useLocalSearchParams.mockReturnValue({ id: '3' });
      const fake = await seedHub({
        'GET /api/v1/probes': list(probe({ device_id: null, runner: 'hub', kind: 'http', target: 'https://shop', last_value: null })),
        'GET /api/v1/probes/3/history': { body: HISTORY },
      });
      await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
      expect(await screen.findByText('✕ Failing')).toBeOnTheScreen();
      expect(screen.getByLabelText('Runs on, Server')).toBeOnTheScreen();
      await fireEvent.press(screen.getByLabelText('Runs on, Server'));
      expect(router.push).not.toHaveBeenCalled();
      // Hub probes send no live events: no stream, a poll instead.
      expect(useHubStream).toHaveBeenLastCalledWith([], expect.any(Function));
      const count = () => fake.requests.filter((r) => r.path === '/api/v1/probes').length;
      expect(count()).toBe(1);
      await act(async () => {
        jest.advanceTimersByTime(60_000);
      });
      expect(count()).toBe(2);
    } finally {
      jest.useRealTimers();
    }
  });

  it('draws no latency for a heartbeat', async () => {
    await seedHub({
      'GET /api/v1/devices/4/probes': list(probe({ kind: 'push', target: '', last_ok: null, last_checked_at: 0, last_value: null })),
      'GET /api/v1/probes/3/history': { body: { ...HISTORY, points: [] } },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('– No result yet')).toBeOnTheScreen();
    expect(screen.getByText('Last checked never')).toBeOnTheScreen();
    expect(await screen.findByLabelText('Availability (24 h), —')).toBeOnTheScreen();
    expect(screen.queryByText('Latency (24 h)')).toBeNull();
    expect(screen.queryByLabelText(/^Target/)).toBeNull();
    expect(screen.getByLabelText('Type, Heartbeat (push)')).toBeOnTheScreen();
    expect(screen.queryByText('Agent needs an update')).toBeNull();
  });

  it('says a ping probe is not available on the device, not that the agent needs an update (review I2)', async () => {
    const fake = await seedHub({
      'GET /api/v1/devices/4/probes': list(probe({ kind: 'icmp', target: 'nas.lan', agent_supported: false, last_ok: null })),
      'GET /api/v1/probes/3/history': { body: HISTORY },
      // The device's capabilities say a phase 2 agent without the ping permission.
      'GET /api/v1/devices/4': { body: { device: { id: 4, capabilities: ['probe.dns', 'probe.tls'] }, latest: [] } },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('⚠︎ Not available on the device')).toBeOnTheScreen();
    expect(screen.getByText('Not available on the device')).toBeOnTheScreen();
    expect(screen.queryByText('Agent needs an update')).toBeNull();
    expect(fake.requests.some((r) => r.path === '/api/v1/devices/4')).toBe(true);
  });

  it("asks an old agent for an upgrade, from the device's capabilities", async () => {
    await seedHub({
      'GET /api/v1/devices/4/probes': list(probe({ kind: 'icmp', target: 'nas.lan', agent_supported: false, last_ok: null })),
      'GET /api/v1/probes/3/history': { body: HISTORY },
      'GET /api/v1/devices/4': { body: { device: { id: 4, capabilities: [] }, latest: [] } },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('⚠︎ Agent upgrade needed')).toBeOnTheScreen();
    expect(screen.getByText('Agent needs an update')).toBeOnTheScreen();
  });

  it('reads no device details for a probe its agent runs', async () => {
    const fake = await seedHub({
      'GET /api/v1/devices/4/probes': list(probe()),
      'GET /api/v1/probes/3/history': { body: HISTORY },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('✕ Failing')).toBeOnTheScreen();
    expect(fake.requests.some((r) => r.path === '/api/v1/devices/4')).toBe(false);
  });

  it('stops polling the hub probe and its history while covered', async () => {
    jest.useFakeTimers({ doNotFake: ['nextTick', 'setImmediate'] });
    try {
      useLocalSearchParams.mockReturnValue({ id: '3' });
      const fake = await seedHub({
        'GET /api/v1/probes': list(probe({ device_id: null, runner: 'hub', kind: 'http', target: 'https://shop', last_value: null })),
        'GET /api/v1/probes/3/history': { body: HISTORY },
      });
      await renderWithProviders(<Host />, { queryClient: testQueryClient() });
      await tick(10);
      expect(screen.getByText('✕ Failing')).toBeOnTheScreen();
      const count = (path: string) => fake.requests.filter((r) => r.path === path).length;
      await tick(300_000);
      expect(count('/api/v1/probes')).toBe(6);
      expect(count('/api/v1/probes/3/history')).toBe(2);

      useIsFocused.mockReturnValue(false);
      await act(async () => bump());
      await tick(600_000);
      expect(count('/api/v1/probes')).toBe(6);
      expect(count('/api/v1/probes/3/history')).toBe(2);
    } finally {
      jest.useRealTimers();
    }
  });

  it("leaves a device probe's catch-up after the background to the stream", async () => {
    const fake = await seedHub({
      'GET /api/v1/devices/4/probes': list(probe()),
      'GET /api/v1/probes/3/history': { body: HISTORY },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('✕ Failing')).toBeOnTheScreen();
    try {
      await act(async () => {
        focusManager.setFocused(false);
        focusManager.setFocused(true);
        await new Promise((resolve) => setTimeout(resolve, 20));
      });
      // The reopened stream's resync refetches; the return itself does not (as on the overview).
      expect(fake.requests.filter((r) => r.path === '/api/v1/devices/4/probes')).toHaveLength(1);
    } finally {
      focusManager.setFocused(undefined);
    }
  });

  it("names the device a probe runs on from the cached overview, without asking for it (Task 16)", async () => {
    const fake = await seedHub({
      'GET /api/v1/devices/4/probes': list(probe()),
      'GET /api/v1/probes/3/history': { body: HISTORY },
    });
    const client = testQueryClient();
    client.setQueryData(['hub', fake.hub.id, 'overview'], {
      summary: { total: 1, online: 1, offline: 0, never_connected: 0, firing_alerts: 0, failing_probes: 1 },
      groups: [],
      devices: [{ id: 4, name: 'nas\u200b' }],
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: client });
    expect(await screen.findByLabelText('Runs on, nas')).toBeOnTheScreen();
    await fireEvent.press(screen.getByLabelText('Runs on, nas'));
    expect(router.push).toHaveBeenLastCalledWith('/device/4');
    expect(fake.requests.some((r) => r.path === '/api/v1/overview')).toBe(false);
    expect(fake.requests.some((r) => r.path === '/api/v1/devices/4')).toBe(false);
  });

  it("names the device from its details when they are read for a probe its agent does not run", async () => {
    await seedHub({
      'GET /api/v1/devices/4/probes': list(probe({ kind: 'icmp', target: 'nas.lan', agent_supported: false, last_ok: null })),
      'GET /api/v1/probes/3/history': { body: HISTORY },
      'GET /api/v1/devices/4': { body: { device: { id: 4, name: 'router', capabilities: [] }, latest: [] } },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByLabelText('Runs on, router')).toBeOnTheScreen();
  });

  it("reads the device's capabilities again on a pull, so an upgraded agent's reason is current (Task 16)", async () => {
    const fake = await seedHub({
      'GET /api/v1/devices/4/probes': list(probe({ kind: 'icmp', target: 'nas.lan', agent_supported: false, last_ok: null })),
      'GET /api/v1/probes/3/history': { body: HISTORY },
      'GET /api/v1/devices/4': { body: { device: { id: 4, capabilities: [] }, latest: [] } },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('⚠︎ Agent upgrade needed')).toBeOnTheScreen();
    // The agent was upgraded, but its new version has no ping permission.
    fake.setRoute('GET /api/v1/devices/4', { body: { device: { id: 4, capabilities: ['probe.dns'] }, latest: [] } });
    await act(async () => {
      screen.getByTestId('probe-detail-screen').props.refreshControl.props.onRefresh();
    });
    expect(await screen.findByText('⚠︎ Not available on the device')).toBeOnTheScreen();
    expect(fake.requests.filter((r) => r.path === '/api/v1/devices/4')).toHaveLength(2);
  });

  it("reads the device's capabilities again when the stream resyncs, only for a probe its agent does not run (Task 16)", async () => {
    const fake = await seedHub({
      'GET /api/v1/devices/4/probes': list(probe({ kind: 'icmp', target: 'nas.lan', agent_supported: false, last_ok: null })),
      'GET /api/v1/probes/3/history': { body: HISTORY },
      'GET /api/v1/devices/4': { body: { device: { id: 4, capabilities: [] }, latest: [] } },
    });
    await renderWithProviders(<Host />, { queryClient: testQueryClient() });
    expect(await screen.findByText('⚠︎ Agent upgrade needed')).toBeOnTheScreen();
    fake.setRoute('GET /api/v1/devices/4', { body: { device: { id: 4, capabilities: ['probe.dns'] }, latest: [] } });
    // The stream drops and opens again, which resyncs.
    useHubStream.mockImplementation(() => 'reconnecting');
    await act(async () => bump());
    useHubStream.mockImplementation(() => 'open');
    await act(async () => bump());
    expect(await screen.findByText('⚠︎ Not available on the device')).toBeOnTheScreen();
    const count = (path: string) => fake.requests.filter((r) => r.path === path).length;
    expect(count('/api/v1/devices/4')).toBe(2);
    expect(count('/api/v1/devices/4/probes')).toBe(2);
  });

  it('reads no device details when the stream resyncs for a probe its agent runs', async () => {
    const fake = await seedHub({
      'GET /api/v1/devices/4/probes': list(probe()),
      'GET /api/v1/probes/3/history': { body: HISTORY },
    });
    await renderWithProviders(<Host />, { queryClient: testQueryClient() });
    expect(await screen.findByText('✕ Failing')).toBeOnTheScreen();
    useHubStream.mockImplementation(() => 'reconnecting');
    await act(async () => bump());
    useHubStream.mockImplementation(() => 'open');
    await act(async () => bump());
    const count = (path: string) => fake.requests.filter((r) => r.path === path).length;
    await waitFor(() => expect(count('/api/v1/devices/4/probes')).toBe(2));
    expect(count('/api/v1/devices/4')).toBe(0);
  });

  it("reads an agent probe's device again on a return to the foreground when it came from the list of every probe", async () => {
    useLocalSearchParams.mockReturnValue({ id: '3' });
    const fake = await seedHub({
      'GET /api/v1/probes': list(probe({ kind: 'icmp', target: 'nas.lan', agent_supported: false, last_ok: null })),
      'GET /api/v1/probes/3/history': { body: HISTORY },
      'GET /api/v1/devices/4': { body: { device: { id: 4, capabilities: [] }, latest: [] } },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('⚠︎ Agent upgrade needed')).toBeOnTheScreen();
    fake.setRoute('GET /api/v1/devices/4', { body: { device: { id: 4, capabilities: ['probe.dns'] }, latest: [] } });
    try {
      // No stream for a probe opened from the list: the return itself refetches.
      await act(async () => {
        focusManager.setFocused(false);
        focusManager.setFocused(true);
      });
      expect(await screen.findByText('⚠︎ Not available on the device')).toBeOnTheScreen();
      expect(fake.requests.filter((r) => r.path === '/api/v1/devices/4')).toHaveLength(2);
    } finally {
      focusManager.setFocused(undefined);
    }
  });

  it('says when the probe is gone', async () => {
    await seedHub({
      'GET /api/v1/devices/4/probes': list(),
      'GET /api/v1/probes/3/history': { body: HISTORY },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('This probe no longer exists.')).toBeOnTheScreen();
  });

  it('says the probe is gone for a malformed id, without asking the hub', async () => {
    useLocalSearchParams.mockReturnValue({ id: 'abc' });
    const fake = await seedHub();
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(screen.getByText('This probe no longer exists.')).toBeOnTheScreen();
    expect(fake.requests).toHaveLength(0);
  });

  it('offers a retry when the probe cannot be read', async () => {
    const fake = await seedHub({
      'GET /api/v1/devices/4/probes': { status: 503, body: { error: { code: 'internal', message: 'x' } } },
      'GET /api/v1/probes/3/history': { body: HISTORY },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('Try again')).toBeOnTheScreen();
    fake.setRoute('GET /api/v1/devices/4/probes', list(probe()));
    await fireEvent.press(screen.getByText('Try again'));
    expect(await screen.findByText('✕ Failing')).toBeOnTheScreen();
  });

  it('shows Chinese text', async () => {
    await seedHub({
      'GET /api/v1/devices/4/probes': list(probe({ kind: 'icmp', target: 'nas.lan', last_value: 25 })),
      'GET /api/v1/probes/3/history': { body: HISTORY },
    });
    await renderWithProviders(<ProbeDetailScreen />, { queryClient: testQueryClient(), language: 'zh-CN' });
    expect(await screen.findByText('✕ 失败')).toBeOnTheScreen();
    expect(screen.getByText('丢包 25%')).toBeOnTheScreen();
    expect(screen.getByLabelText('类型, Ping（ICMP）')).toBeOnTheScreen();
  });
});
