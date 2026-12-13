import type { UseQueryResult } from '@tanstack/react-query';

import type { Probe, ProbeHistoryPoint, ProbeList } from '@/api/types';
import { RANGE_REFRESH_MS, rangeWindow } from '@/charts/ranges';
import type { ChartSeries } from '@/charts/series';
import { stripHidden } from '@/format/text';
import { formatPercent } from '@/format/units';

import { useDeviceProbes } from './device';
import { fetchAllProbes, fetchProbeHistory } from './fetchers';
import { keys } from './keys';
import { useHubQuery } from './useHubQuery';

// The probe list (every probe of the hub, hub-run ones included) and one
// probe's detail. The hub has no GET /api/v1/probes/{id}: a probe is read from
// its device's list when the device is known, otherwise from
// GET /api/v1/probes?runner=all. Every v0.6.0 hub has both routes (user
// decision 1, preflight A1), so there is no fallback for older hubs.
//
// The pure helpers below follow the p4-03 Task 10 brief's probeModel (same
// names and rules) so the device detail and these screens agree.

/**
 * How often a focused probe list or hub probe refetches. Hub-run probes send
 * no live events (preflight A9(3)); the panel's probe page polls too.
 */
export const PROBES_REFRESH_MS = 60_000;

export type ProbeState = 'ok' | 'failing' | 'unknown' | 'disabled';

export const PROBE_STATE_KEYS = {
  ok: 'probe.stateOk',
  failing: 'probe.stateFailing',
  unknown: 'probe.stateUnknown',
  disabled: 'probe.stateDisabled',
} as const satisfies Record<ProbeState, string>;

export function probeState(probe: Pick<Probe, 'enabled' | 'last_ok'>): ProbeState {
  if (!probe.enabled) return 'disabled';
  if (probe.last_ok === null || probe.last_ok === undefined) return 'unknown';
  return probe.last_ok ? 'ok' : 'failing';
}

const ORDER: Record<ProbeState, number> = { failing: 0, unknown: 1, ok: 2, disabled: 3 };

/** Failures first, then no result yet, ok and paused; each by name, then id. */
export function sortProbes(list: readonly Probe[]): Probe[] {
  return [...list].sort(
    (a, b) => ORDER[probeState(a)] - ORDER[probeState(b)] || a.name.localeCompare(b.name) || a.id - b.id,
  );
}

const KIND_KEYS: Readonly<Record<string, string>> = {
  http: 'probe.kindHttp',
  tcp: 'probe.kindTcp',
  process: 'probe.kindProcess',
  icmp: 'probe.kindIcmp',
  dns: 'probe.kindDns',
  tls: 'probe.kindTls',
  container: 'probe.kindContainer',
  multistep: 'probe.kindMultistep',
  domain: 'probe.kindDomain',
  push: 'probe.kindPush',
};

/** The language-pack key naming a probe kind (preflight A12); null for a kind this app does not know. */
export function probeKindKey(kind: string): string | null {
  return Object.prototype.hasOwnProperty.call(KIND_KEYS, kind) ? KIND_KEYS[kind] : null;
}

/** A probe's name as shown: without control and format characters (it comes from the panel). */
export function probeTitle(probe: Pick<Probe, 'name'>): string {
  return stripHidden(probe.name);
}

/** Heartbeats and domain lookups have no meaningful latency (preflight A12). */
export function hasLatencyChart(kind: string): boolean {
  return kind !== 'push' && kind !== 'domain';
}

export interface ProbeValueText {
  key: string;
  params: Record<string, string | number>;
}

/**
 * What last_value means for the probe's kind, as a language-pack key: days
 * left for certificates and domains (rounded down, as the panel does: 9.9
 * days are not 10), packet loss for ping. Null otherwise.
 */
export function probeValue(probe: Pick<Probe, 'kind' | 'last_value'>): ProbeValueText | null {
  const value = probe.last_value;
  if (typeof value !== 'number' || !Number.isFinite(value)) return null;
  if (probe.kind === 'tls' || probe.kind === 'domain') {
    if (value < 0) return { key: 'attention.expired', params: {} };
    if (value < 1) return { key: 'attention.lessThanDay', params: {} };
    return { key: 'probe.daysLeft', params: { count: Math.floor(value) } };
  }
  if (probe.kind === 'icmp') return { key: 'probe.packetLoss', params: { pct: formatPercent(value, 0) } };
  return null;
}

/** Successful checks over all checks, in percent; null without checks. */
export function uptimePercent(points: readonly ProbeHistoryPoint[]): number | null {
  let ok = 0;
  let total = 0;
  for (const point of points) {
    ok += point.ok_count;
    total += point.total;
  }
  return total === 0 ? null : (ok / total) * 100;
}

/** Latency where checks ran; hours without a check are gaps. */
export function latencySeries(points: readonly ProbeHistoryPoint[], name: string): ChartSeries {
  return {
    id: 'latency',
    name,
    points: points.filter((p) => p.total > 0).map((p) => ({ ts: p.ts, value: p.latency_ms })),
  };
}

function isListedProbe(value: unknown): value is Probe {
  if (typeof value !== 'object' || value === null) return false;
  const p = value as Record<string, unknown>;
  return (
    Number.isSafeInteger(p.id) &&
    typeof p.name === 'string' &&
    typeof p.kind === 'string' &&
    typeof p.target === 'string' &&
    typeof p.enabled === 'boolean' &&
    (p.device_id === null || Number.isSafeInteger(p.device_id))
  );
}

/** The probes of a list the screens can show; entries of an unexpected shape are skipped. */
export function listedProbes(list: ProbeList | undefined): Probe[] {
  return Array.isArray(list?.items) ? list.items.filter(isListedProbe) : [];
}

export interface AllProbesOptions {
  enabled?: boolean;
  /** Refetch every PROBES_REFRESH_MS; pass whether the screen is focused. */
  poll?: boolean;
}

/** Every probe of the active hub: agent-run ones and the ones the hub runs itself. */
export function useAllProbes(options: AllProbesOptions = {}) {
  return useHubQuery(keys.probes(), fetchAllProbes, {
    enabled: options.enabled ?? true,
    refetchInterval: options.poll ? PROBES_REFRESH_MS : false,
  });
}

/** The last 24 hours of results (hourly points, as the hub aggregates ranges over 6 hours). */
export function useProbeHistory(id: number | null) {
  return useHubQuery(
    keys.probeHistory(id ?? 0),
    (api) => {
      const { from, to } = rangeWindow('24h', Date.now());
      return fetchProbeHistory(api, id ?? 0, from, to);
    },
    { enabled: id !== null, refetchInterval: RANGE_REFRESH_MS['24h'] },
  );
}

export interface ProbeResult {
  probe: Probe | null;
  query: UseQueryResult<ProbeList, Error>;
}

/**
 * One probe: from its device's list when the device is known (that list
 * follows the device's live results), otherwise from the list of every probe,
 * polled while `poll` is set.
 */
export function useProbe(id: number | null, deviceId: number | null, options: { poll?: boolean } = {}): ProbeResult {
  const byDevice = useDeviceProbes(id === null ? null : deviceId);
  const all = useAllProbes({ enabled: deviceId === null && id !== null, poll: options.poll });
  const query = deviceId === null ? all : byDevice;
  const probe = (id === null ? null : listedProbes(query.data).find((p) => p.id === id)) ?? null;
  return { probe, query };
}
