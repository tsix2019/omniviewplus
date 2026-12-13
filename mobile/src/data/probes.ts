import { useQueryClient, type UseQueryResult } from '@tanstack/react-query';
import { useCallback, useMemo } from 'react';

import type { StreamEvent, StreamState } from '@/api/stream';
import type { Probe, ProbeHistory, ProbeHistoryPoint, ProbeList } from '@/api/types';
import { RANGE_REFRESH_MS, rangeWindow } from '@/charts/ranges';
import { stripHidden } from '@/format/text';
import { formatPercent } from '@/format/units';

import { fetchAllProbes, fetchDeviceProbes, fetchProbeHistory } from './fetchers';
import { keys } from './keys';
import { applyProbeResult, parseProbe } from './live';
import { invalidateLive, mergeLive } from './liveCache';
import { useActiveHubId, useHubQuery } from './useHubQuery';
import { useLiveTopics } from './useLiveTopics';

// The probe list (every probe of the hub, hub-run ones included) and one
// probe's detail. The hub has no GET /api/v1/probes/{id}: a probe is read from
// its device's list when the device is known, otherwise from
// GET /api/v1/probes?runner=all. Every v0.6.0 hub has both routes (user
// decision 1, preflight A1), so there is no fallback for older hubs.
//
// State, order, availability and the latency series come from ./probeModel.ts,
// shared with the device detail.

/**
 * How often a focused probe list or hub probe refetches. Hub-run probes send
 * no live events (preflight A9(3)); the panel's probe page polls too.
 */
export const PROBES_REFRESH_MS = 60_000;

// The probe screens import it from here; it lives with the kind keys.
export { probeKindKey } from './probeModel';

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
    if (value < 0) return { key: 'probe.expired', params: {} };
    if (value < 1) return { key: 'probe.lessThanDay', params: {} };
    return { key: 'probe.daysLeft', params: { count: Math.floor(value) } };
  }
  if (probe.kind === 'icmp') return { key: 'probe.packetLoss', params: { pct: formatPercent(value, 0) } };
  return null;
}

/** The check interval in seconds; null when it is missing or not a positive number. */
export function intervalSeconds(probe: Pick<Probe, 'interval_sec'>): number | null {
  const value = probe.interval_sec;
  return typeof value === 'number' && Number.isFinite(value) && value > 0 ? value : null;
}

/** The history's points; none when the answer has an unexpected shape. */
export function historyPoints(history: ProbeHistory | undefined): ProbeHistoryPoint[] {
  return Array.isArray(history?.points) ? history.points : [];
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
  /**
   * false: this observer does not refetch when the app returns to the
   * foreground (a covered screen that catches up when it is focused again).
   * TanStack refetches on focus when any observer wants it, so other screens
   * keep the default.
   */
  refetchOnWindowFocus?: boolean;
}

/** Every probe of the active hub: agent-run ones and the ones the hub runs itself. */
export function useAllProbes(options: AllProbesOptions = {}) {
  return useHubQuery(keys.probes(), fetchAllProbes, {
    enabled: options.enabled ?? true,
    refetchInterval: options.poll ? PROBES_REFRESH_MS : false,
    refetchOnWindowFocus: options.refetchOnWindowFocus,
  });
}

/**
 * The last 24 hours of results (hourly points, as the hub aggregates ranges
 * over 6 hours), refetched every RANGE_REFRESH_MS['24h'] while `poll` is set.
 */
export function useProbeHistory(id: number | null, options: { poll?: boolean } = {}) {
  return useHubQuery(
    keys.probeHistory(id ?? 0),
    (api) => {
      const { from, to } = rangeWindow('24h', Date.now());
      return fetchProbeHistory(api, id ?? 0, from, to);
    },
    { enabled: id !== null, refetchInterval: options.poll ? RANGE_REFRESH_MS['24h'] : false },
  );
}

export interface ProbeResult {
  probe: Probe | null;
  query: UseQueryResult<ProbeList, Error>;
}

/**
 * One probe: from its device's list when the device is known, otherwise from
 * the list of every probe, polled while `poll` is set. The device's list
 * follows the device's live results (useProbeLive), whose reopened stream
 * catches up after the background, so it does not also refetch on the return
 * (as the overview, review I2 of Task 7).
 */
export function useProbe(id: number | null, deviceId: number | null, options: { poll?: boolean } = {}): ProbeResult {
  const byDevice = useHubQuery(keys.deviceProbes(deviceId ?? 0), (api) => fetchDeviceProbes(api, deviceId ?? 0), {
    enabled: id !== null && deviceId !== null,
    refetchOnWindowFocus: false,
  });
  const all = useAllProbes({ enabled: deviceId === null && id !== null, poll: options.poll });
  const query = deviceId === null ? all : byDevice;
  const probe = (id === null ? null : listedProbes(query.data).find((p) => p.id === id)) ?? null;
  return { probe, query };
}

export interface ProbeLiveOptions {
  /**
   * Also refetch the device's details on a resync: its capabilities explain a
   * probe the agent does not run, and an agent upgraded meanwhile changes
   * them (Task 10 re-review R1).
   */
  device?: boolean;
}

/**
 * Live results of a device's probes while the probe detail is focused: only
 * the device topic (probe events), merged into the device's probe list
 * through ./liveCache.ts. A resync refetches only that list (and the device
 * when `options.device` is set), not the device detail screen's other data
 * (review minor 3).
 */
export function useProbeLive(deviceId: number | null, options: ProbeLiveOptions = {}): StreamState {
  const client = useQueryClient();
  const hubId = useActiveHubId();
  const topics = useMemo(() => (deviceId === null ? [] : [`device:${deviceId}`]), [deviceId]);

  const onEvent = useCallback(
    (event: StreamEvent) => {
      if (deviceId === null || event.event !== 'probe') return;
      const result = parseProbe(event.data);
      if (result) mergeLive<ProbeList>(client, hubId, keys.deviceProbes(deviceId), (old) => applyProbeResult(old, result));
    },
    [client, hubId, deviceId],
  );

  const withDevice = options.device ?? false;
  const onResync = useCallback(() => {
    if (deviceId === null) return;
    invalidateLive(client, hubId, keys.deviceProbes(deviceId));
    if (withDevice) invalidateLive(client, hubId, keys.device(deviceId));
  }, [client, hubId, deviceId, withDevice]);

  return useLiveTopics(topics, onEvent, onResync);
}
