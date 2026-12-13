import { QueryClientProvider, type QueryClient } from '@tanstack/react-query';
import { renderHook, waitFor } from '@testing-library/react-native';
import type { ReactNode } from 'react';

import type { Probe, ProbeHistoryPoint, ProbeList } from '@/api/types';
import { queryParams, resetTestState, seedHub, testQueryClient } from '@/test/fakeHub';

import {
  hasLatencyChart,
  latencySeries,
  listedProbes,
  probeKindKey,
  probeState,
  probeTitle,
  probeValue,
  sortProbes,
  uptimePercent,
  useProbe,
  useProbeHistory,
} from '../probes';

jest.mock('expo-router', () => ({ useIsFocused: () => true }));

function probe(id: number, patch: Partial<Probe> = {}): Probe {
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
    last_checked_at: 1,
    last_value: null,
    agent_supported: true,
    created_at: 1,
    ...patch,
  };
}

function wrapper(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  };
}

beforeEach(async () => {
  await resetTestState();
});

describe('probe state', () => {
  it('follows the last result, and a paused probe is paused whatever it last said', () => {
    expect(probeState(probe(1, { last_ok: true }))).toBe('ok');
    expect(probeState(probe(1, { last_ok: false }))).toBe('failing');
    expect(probeState(probe(1, { last_ok: null }))).toBe('unknown');
    expect(probeState(probe(1, { enabled: false, last_ok: false }))).toBe('disabled');
  });

  it('lists failures first, then no result, ok and paused, each by name', () => {
    const list = [
      probe(1, { name: 'b', last_ok: true }),
      probe(2, { name: 'z', enabled: false }),
      probe(3, { name: 'c', last_ok: false }),
      probe(4, { name: 'a', last_ok: null }),
      probe(5, { name: 'a', last_ok: true }),
      probe(6, { name: 'a', last_ok: true }),
    ];
    expect(sortProbes(list).map((p) => p.id)).toEqual([3, 4, 5, 6, 1, 2]);
  });

  it('names every probe kind through the language pack, and passes an unknown kind through', () => {
    const kinds = ['http', 'tcp', 'process', 'icmp', 'dns', 'tls', 'container', 'multistep', 'domain', 'push'];
    expect(kinds.map(probeKindKey)).toEqual([
      'probe.kindHttp',
      'probe.kindTcp',
      'probe.kindProcess',
      'probe.kindIcmp',
      'probe.kindDns',
      'probe.kindTls',
      'probe.kindContainer',
      'probe.kindMultistep',
      'probe.kindDomain',
      'probe.kindPush',
    ]);
    expect(probeKindKey('snmp')).toBeNull();
    expect(probeKindKey('constructor')).toBeNull();
  });

  it('skips list entries of an unexpected shape', () => {
    const items = [probe(1), null, 3, { id: 'x' }, probe(2, { device_id: null }), { ...probe(4), name: 5 }];
    expect(listedProbes({ items, next_cursor: null } as unknown as ProbeList).map((p) => p.id)).toEqual([1, 2]);
    expect(listedProbes({ items: 'none' } as unknown as ProbeList)).toEqual([]);
    expect(listedProbes(undefined)).toEqual([]);
  });

  it('shows names without hidden characters', () => {
    expect(probeTitle(probe(1, { name: '\u202Eshop\u200B TLS ' }))).toBe('shop TLS');
  });
});

describe('the last value', () => {
  it('reads days left for certificates and domains, rounded down as the panel does', () => {
    expect(probeValue(probe(1, { kind: 'tls', last_value: 12.9 }))).toEqual({ key: 'probe.daysLeft', params: { count: 12 } });
    expect(probeValue(probe(1, { kind: 'domain', last_value: 1 }))).toEqual({ key: 'probe.daysLeft', params: { count: 1 } });
    expect(probeValue(probe(1, { kind: 'tls', last_value: 0.4 }))).toEqual({ key: 'attention.lessThanDay', params: {} });
    expect(probeValue(probe(1, { kind: 'domain', last_value: -3 }))).toEqual({ key: 'attention.expired', params: {} });
  });

  it('reads packet loss for ping, in whole percent', () => {
    expect(probeValue(probe(1, { kind: 'icmp', last_value: 12.6 }))).toEqual({
      key: 'probe.packetLoss',
      params: { pct: '13%' },
    });
  });

  it('has nothing to say without a value, for other kinds, or for a value that is not a number', () => {
    expect(probeValue(probe(1, { kind: 'tls', last_value: null }))).toBeNull();
    expect(probeValue(probe(1, { kind: 'http', last_value: 200 }))).toBeNull();
    expect(probeValue(probe(1, { kind: 'tls', last_value: Number.NaN }))).toBeNull();
    expect(probeValue(probe(1, { kind: 'icmp', last_value: '3' as unknown as number }))).toBeNull();
  });
});

describe('probe history', () => {
  const points: ProbeHistoryPoint[] = [
    { ts: 1, ok_count: 59, total: 60, latency_ms: 20, detail: '' },
    { ts: 2, ok_count: 0, total: 0, latency_ms: 0, detail: '' },
    { ts: 3, ok_count: 60, total: 60, latency_ms: 30, detail: '' },
  ];

  it('computes availability over all checks', () => {
    expect(uptimePercent(points)).toBeCloseTo((119 / 120) * 100);
    expect(uptimePercent([])).toBeNull();
    expect(uptimePercent([{ ts: 1, ok_count: 0, total: 0, latency_ms: 0, detail: '' }])).toBeNull();
  });

  it('draws latency only where checks ran', () => {
    expect(latencySeries(points, 'Latency')).toEqual({
      id: 'latency',
      name: 'Latency',
      points: [
        { ts: 1, value: 20 },
        { ts: 3, value: 30 },
      ],
    });
  });

  it('has no latency chart for heartbeats and domain expiry (preflight A12)', () => {
    expect(hasLatencyChart('push')).toBe(false);
    expect(hasLatencyChart('domain')).toBe(false);
    expect(hasLatencyChart('http')).toBe(true);
    expect(hasLatencyChart('tls')).toBe(true);
    expect(hasLatencyChart('icmp')).toBe(true);
  });
});

describe('useProbe', () => {
  it("reads a probe from its device's list when the device is known", async () => {
    const fake = await seedHub({
      'GET /api/v1/devices/4/probes': { body: { items: [probe(2), probe(3, { name: 'web' })], next_cursor: null } },
    });
    const client = testQueryClient();
    const { result } = await renderHook(() => useProbe(3, 4), { wrapper: wrapper(client) });
    await waitFor(() => expect(result.current.probe?.name).toBe('web'));
    expect(fake.requests.map((r) => r.path)).toEqual(['/api/v1/devices/4/probes']);
  });

  it('reads a probe from the list of every probe otherwise, hub probes included', async () => {
    const fake = await seedHub({
      'GET /api/v1/probes': { body: { items: [probe(8, { device_id: null, runner: 'hub', name: 'shop' })], next_cursor: null } },
    });
    const client = testQueryClient();
    const { result } = await renderHook(() => useProbe(8, null), { wrapper: wrapper(client) });
    await waitFor(() => expect(result.current.probe?.name).toBe('shop'));
    expect(fake.requests).toHaveLength(1);
    expect(fake.requests[0].path).toBe('/api/v1/probes');
    expect(queryParams(fake.requests[0].query, 'runner')).toEqual(['all']);
  });

  it('asks nothing without an id', async () => {
    const fake = await seedHub();
    const client = testQueryClient();
    const { result } = await renderHook(() => useProbe(null, null), { wrapper: wrapper(client) });
    expect(result.current.probe).toBeNull();
    expect(fake.requests).toHaveLength(0);
  });
});

describe('useProbeHistory', () => {
  it('asks for the last 24 hours', async () => {
    const fake = await seedHub({
      'GET /api/v1/probes/3/history': { body: { probe_id: 3, from: 0, to: 1, resolution: '1h', points: [] } },
    });
    const before = Date.now();
    const client = testQueryClient();
    const { result } = await renderHook(() => useProbeHistory(3), { wrapper: wrapper(client) });
    await waitFor(() => expect(result.current.isSuccess).toBe(true));
    const from = Number(queryParams(fake.requests[0].query, 'from')[0]);
    const to = Number(queryParams(fake.requests[0].query, 'to')[0]);
    expect(to).toBeGreaterThanOrEqual(before);
    expect(to - from).toBe(24 * 3_600_000);
  });
});
