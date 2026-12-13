// useLiveTopics on top of the real useHubStream (only the network stream is
// replaced): reconnects resync, events merge into the active hub's cache, and
// malformed payloads change nothing.
import { QueryClientProvider, useQueryClient, type QueryClient } from '@tanstack/react-query';
import { act, renderHook } from '@testing-library/react-native';
import type { ReactNode } from 'react';
import { AppState } from 'react-native';

import { hubQueryKey } from '@/api/query';
import { openHubStream, type HubStreamOptions } from '@/api/stream';
import type { Overview } from '@/api/types';
import { useHubs } from '@/stores/hubs';
import { resetTestState, seedHub, testQueryClient } from '@/test/fakeHub';

import { keys } from '../keys';
import { applyDeviceStatus, parseDeviceStatus } from '../live';
import { invalidateLive, mergeLive } from '../liveCache';
import { cacheOwner } from '../owner';
import { useActiveHubId } from '../useHubQuery';
import { useLiveTopics } from '../useLiveTopics';

jest.mock('expo-router', () => ({ useIsFocused: jest.fn(() => true) }));
jest.mock('@/api/stream', () => ({ openHubStream: jest.fn() }));

const openMock = openHubStream as jest.Mock;

const OVERVIEW: Overview = {
  summary: { total: 1, online: 1, offline: 0, never_connected: 0, firing_alerts: 0, failing_probes: 0 },
  groups: [],
  devices: [
    {
      id: 1,
      name: 'nas',
      group: '',
      note: '',
      hostname: 'nas',
      os: 'linux',
      arch: 'amd64',
      platform: 'debian',
      agent_version: '0.6.0',
      last_ip: '10.0.0.2',
      last_seen: 1,
      online: true,
      status: 'online',
      cpu: 1,
      mem: 2,
      disk_max: 3,
      rx_bps: 4,
      tx_bps: 5,
      uptime: 6,
      probes_total: 0,
      probes_failing: 0,
      alerts_firing: 0,
    },
  ],
};

/** What an overview screen does with useLiveTopics (Task 7 wires the same calls). */
function useOverviewLiveForTest(onResync: () => void) {
  const client = useQueryClient();
  const hubId = useActiveHubId();
  return useLiveTopics(
    ['overview'],
    (event) => {
      if (event.event !== 'device.status') return;
      const status = parseDeviceStatus(event.data);
      if (status) mergeLive<Overview>(client, hubId, keys.overview(), (old) => applyDeviceStatus(old, status));
    },
    () => {
      onResync();
      invalidateLive(client, hubId, keys.overview());
    },
  );
}

function wrapper(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  };
}

function streamOptions(): HubStreamOptions {
  return openMock.mock.lastCall?.[0] as HubStreamOptions;
}

async function setState(next: Parameters<NonNullable<HubStreamOptions['onState']>>[0]) {
  await act(async () => streamOptions().onState?.(next));
}

beforeEach(async () => {
  await resetTestState();
  openMock.mockReset();
  openMock.mockReturnValue({ close: jest.fn() });
  Object.defineProperty(AppState, 'currentState', { value: 'active', configurable: true, writable: true });
});

async function setup() {
  const { hub } = await seedHub();
  const client = testQueryClient();
  const key = hubQueryKey(hub.id, ...keys.overview());
  client.getQueryCache().build(client, { queryKey: key, meta: { owner: cacheOwner(hub) } });
  client.setQueryData(key, OVERVIEW);
  const onResync = jest.fn();
  const view = await renderHook(() => useOverviewLiveForTest(onResync), { wrapper: wrapper(client) });
  return { hub, client, key, onResync, view };
}

describe('live topics on the hub stream', () => {
  it('refetches once the stream opens after a 429 backoff on the first connect (preflight A9)', async () => {
    const { client, key, onResync, view } = await setup();
    expect(openMock).toHaveBeenCalledTimes(1);
    await setState('connecting');
    // 429 too_many_streams: the stream backs off and reports reconnecting.
    await setState('reconnecting');
    expect(onResync).not.toHaveBeenCalled();
    await setState('open');
    expect(view.result.current).toBe('open');
    expect(onResync).toHaveBeenCalledTimes(1);
    expect(client.getQueryState(key)?.isInvalidated).toBe(true);
  });

  it('does not refetch when the first connect opens at once, and does after a drop', async () => {
    const { onResync } = await setup();
    await setState('connecting');
    await setState('open');
    expect(onResync).not.toHaveBeenCalled();
    await setState('reconnecting');
    await setState('open');
    expect(onResync).toHaveBeenCalledTimes(1);
  });

  it('merges well-formed events and ignores malformed ones', async () => {
    const { client, key } = await setup();
    await setState('open');
    const deliver = streamOptions().onEvent;

    for (const data of [
      'not json',
      null,
      { id: '1', online: false, last_seen: 9 },
      { id: 1, online: 'no', last_seen: 9 },
      { id: 1, online: false },
    ]) {
      deliver({ event: 'device.status', data });
    }
    deliver({ event: 'unknown.topic', data: { id: 1, online: false, last_seen: 9 } });
    expect(client.getQueryData(key)).toBe(OVERVIEW);

    deliver({ event: 'device.status', data: { id: 1, online: false, last_seen: 9 } });
    expect(client.getQueryData<Overview>(key)?.devices[0]).toMatchObject({ status: 'offline', cpu: null });
    expect(client.getQueryData<Overview>(key)?.summary).toMatchObject({ online: 0, offline: 1 });
  });

  it("does not merge into the cache of another user's data", async () => {
    const { hub, client, key } = await setup();
    await setState('open');
    const deliver = streamOptions().onEvent;
    // The same hub id, now signed in as someone else: the cached data is not theirs.
    useHubs.getState().updateHub(hub.id, { user: { id: 2, username: 'ops', role: 'viewer' } });
    deliver({ event: 'device.status', data: { id: 1, online: false, last_seen: 9 } });
    expect(client.getQueryData(key)).toBe(OVERVIEW);
  });
});
