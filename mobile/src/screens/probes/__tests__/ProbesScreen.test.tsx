import { focusManager } from '@tanstack/react-query';
import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';
import { useEffect, useState } from 'react';

import type { DeviceSummary, Overview, Probe } from '@/api/types';
import { renderWithProviders } from '@/test/render';
import { resetTestState, seedHub, testQueryClient } from '@/test/fakeHub';

import ProbesScreen from '../ProbesScreen';

jest.mock('expo-router', () => ({
  router: { push: jest.fn() },
  useIsFocused: jest.fn(() => true),
}));
jest.mock('@/api/useHubStream', () => ({ useHubStream: jest.fn(() => 'open') }));

jest.setTimeout(20_000);

const { router, useIsFocused } = jest.requireMock('expo-router') as {
  router: Record<'push', jest.Mock>;
  useIsFocused: jest.Mock;
};

function probe(id: number, patch: Partial<Probe>): Probe {
  return {
    id,
    device_id: 4,
    runner: 'agent',
    name: `p${id}`,
    kind: 'http',
    target: 'https://nas.lan',
    interval_sec: 60,
    timeout_sec: 10,
    expect: '',
    expect_status: 0,
    severity: 'warning',
    enabled: true,
    params: {},
    last_ok: true,
    last_checked_at: Date.now(),
    last_value: null,
    agent_supported: true,
    created_at: 1,
    ...patch,
  };
}

const NAS: DeviceSummary = {
  id: 4,
  name: 'nas',
  group: '',
  note: '',
  hostname: 'nas',
  os: 'linux',
  arch: 'amd64',
  platform: 'debian',
  agent_version: '0.6.0',
  last_ip: '',
  last_seen: 1,
  online: true,
  status: 'online',
  cpu: 1,
  mem: 1,
  disk_max: 1,
  rx_bps: 1,
  tx_bps: 1,
  uptime: 1,
  probes_total: 2,
  probes_failing: 1,
  alerts_firing: 0,
};

const OVERVIEW: Overview = {
  summary: { total: 1, online: 1, offline: 0, never_connected: 0, firing_alerts: 0, failing_probes: 1 },
  groups: [],
  devices: [NAS],
};

const LIST = {
  items: [
    probe(3, { name: 'web', last_ok: true }),
    probe(8, { name: 'shop TLS', device_id: null, runner: 'hub', kind: 'tls', target: 'shop.example.com:443', last_ok: false }),
    probe(9, { name: 'beat', device_id: null, runner: 'hub', kind: 'push', target: '', last_ok: null }),
    probe(11, { name: 'lost', device_id: 77, kind: 'tcp', target: 'db:5432', enabled: false }),
  ],
  next_cursor: null,
};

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
  return <ProbesScreen />;
}

beforeEach(async () => {
  await resetTestState();
  jest.clearAllMocks();
  useIsFocused.mockReturnValue(true);
});

describe('ProbesScreen', () => {
  it('lists every probe, failures first, with its runner and kind, and opens one', async () => {
    const fake = await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW }, 'GET /api/v1/probes': { body: LIST } });
    await renderWithProviders(<ProbesScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('shop TLS')).toBeOnTheScreen();
    expect(screen.getByLabelText('shop TLS, Server · TLS certificate · shop.example.com:443, ✕ Failing')).toBeOnTheScreen();
    expect(await screen.findByLabelText('web, nas · HTTP · https://nas.lan, ✓ OK')).toBeOnTheScreen();
    expect(screen.getByLabelText('beat, Server · Heartbeat (push), – No result yet')).toBeOnTheScreen();
    // A device the overview does not know (yet) is named by its id.
    expect(screen.getByLabelText('lost, #77 · TCP port · db:5432, Paused')).toBeOnTheScreen();

    const order = screen.getAllByTestId('probe-row').map((row) => String(row.props.accessibilityLabel).split(',')[0]);
    expect(order).toEqual(['shop TLS', 'beat', 'web', 'lost']);

    await fireEvent.press(screen.getByText('shop TLS'));
    expect(router.push).toHaveBeenLastCalledWith('/probe/8');
    await fireEvent.press(screen.getByText('web'));
    expect(router.push).toHaveBeenLastCalledWith('/probe/3?device=4');
    expect(fake.requests.filter((r) => r.path === '/api/v1/probes')).toHaveLength(1);
  });

  it('shows the Chinese labels', async () => {
    await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW }, 'GET /api/v1/probes': { body: LIST } });
    await renderWithProviders(<ProbesScreen />, { queryClient: testQueryClient(), language: 'zh-CN' });
    expect(await screen.findByLabelText('shop TLS, 服务端 · TLS 证书 · shop.example.com:443, ✕ 失败')).toBeOnTheScreen();
  });

  it('says when there are no probes', async () => {
    await seedHub({
      'GET /api/v1/overview': { body: OVERVIEW },
      'GET /api/v1/probes': { body: { items: [], next_cursor: null } },
    });
    await renderWithProviders(<ProbesScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('No probes')).toBeOnTheScreen();
    expect(screen.getByText('Create probes in the web panel.')).toBeOnTheScreen();
  });

  it('offers a retry when the list cannot be read, and has no fallback for older hubs (A1)', async () => {
    const fake = await seedHub({
      'GET /api/v1/overview': { body: OVERVIEW },
      'GET /api/v1/probes': { status: 404, body: { error: { code: 'not_found', message: 'x' } } },
    });
    await renderWithProviders(<ProbesScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('Try again')).toBeOnTheScreen();
    expect(screen.queryByText('nas')).toBeNull();

    fake.setRoute('GET /api/v1/probes', { body: LIST });
    await fireEvent.press(screen.getByText('Try again'));
    expect(await screen.findByText('shop TLS')).toBeOnTheScreen();
  });

  it('keeps the probes it has when a refresh fails, and says they may be old', async () => {
    const fake = await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW }, 'GET /api/v1/probes': { body: LIST } });
    await renderWithProviders(<ProbesScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('shop TLS')).toBeOnTheScreen();
    fake.setRoute('GET /api/v1/probes', { status: 503, body: { error: { code: 'internal', message: 'x' } } });
    await act(async () => {
      screen.getByTestId('probes-screen').props.refreshControl.props.onRefresh();
    });
    expect(await screen.findByTestId('freshness-banner')).toBeOnTheScreen();
    expect(screen.getByText('shop TLS')).toBeOnTheScreen();
  });

  it('says why an agent does not run a probe, as the panel does', async () => {
    await seedHub({
      'GET /api/v1/overview': { body: OVERVIEW },
      'GET /api/v1/probes': {
        body: {
          items: [
            probe(1, { name: 'k', last_ok: true }),
            probe(2, { name: 'ping', kind: 'icmp', target: 'nas.lan', agent_supported: false, last_ok: null }),
            probe(3, { name: 'old', agent_supported: false, last_ok: true }),
            probe(4, { name: 'f', last_ok: false }),
          ],
          next_cursor: null,
        },
      },
    });
    await renderWithProviders(<ProbesScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByLabelText('old, nas · HTTP · https://nas.lan, ⚠︎ Agent upgrade needed')).toBeOnTheScreen();
    expect(screen.getByLabelText('ping, nas · Ping (ICMP) · nas.lan, ⚠︎ Not available on the device')).toBeOnTheScreen();
    const order = screen.getAllByTestId('probe-row').map((row) => String(row.props.accessibilityLabel).split(',')[0]);
    expect(order).toEqual(['f', 'old', 'ping', 'k']);
  });

  it('does not refetch on returning to the foreground while a probe covers it (review I1)', async () => {
    const fake = await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW }, 'GET /api/v1/probes': { body: LIST } });
    await renderWithProviders(<Host />, { queryClient: testQueryClient() });
    expect(await screen.findByText('shop TLS')).toBeOnTheScreen();
    const count = () => fake.requests.filter((r) => r.path === '/api/v1/probes').length;
    const resume = async () => {
      await act(async () => {
        focusManager.setFocused(false);
        focusManager.setFocused(true);
        await new Promise((resolve) => setTimeout(resolve, 20));
      });
    };
    try {
      expect(count()).toBe(1);
      // Covered by a probe's detail, the app goes to the background and back.
      useIsFocused.mockReturnValue(false);
      await act(async () => bump());
      await resume();
      expect(count()).toBe(1);

      // Uncovered: catches up once.
      useIsFocused.mockReturnValue(true);
      await act(async () => bump());
      await waitFor(() => expect(count()).toBe(2));

      // On screen, a return to the foreground refreshes it.
      await resume();
      await waitFor(() => expect(count()).toBe(3));
    } finally {
      focusManager.setFocused(undefined);
    }
  });

  it('refreshes every minute while focused, because hub probes send no live events (A9)', async () => {
    jest.useFakeTimers({ doNotFake: ['nextTick', 'setImmediate'] });
    try {
      const fake = await seedHub({ 'GET /api/v1/overview': { body: OVERVIEW }, 'GET /api/v1/probes': { body: LIST } });
      await renderWithProviders(<Host />, { queryClient: testQueryClient() });
      await tick(10);
      expect(screen.getByText('shop TLS')).toBeOnTheScreen();
      const count = () => fake.requests.filter((r) => r.path === '/api/v1/probes').length;
      expect(count()).toBe(1);
      await tick(60_000);
      expect(count()).toBe(2);

      // Behind the probe detail: no polling.
      useIsFocused.mockReturnValue(false);
      await act(async () => bump());
      await tick(180_000);
      expect(count()).toBe(2);

      // Back on screen: catches up at once.
      useIsFocused.mockReturnValue(true);
      await act(async () => bump());
      await tick(10);
      expect(count()).toBe(3);
    } finally {
      jest.useRealTimers();
    }
  });
});
