import type { Probe, ProbeHistoryPoint, ProbeKind } from '@/api/types';
import type { ChartSeries } from '@/charts/series';

export type ProbeState = 'ok' | 'failing' | 'unknown' | 'disabled';

export const PROBE_STATE_KEYS = {
  ok: 'probe.stateOk',
  failing: 'probe.stateFailing',
  unknown: 'probe.stateUnknown',
  disabled: 'probe.stateDisabled',
} as const satisfies Record<ProbeState, string>;

/** Language-pack keys of the probe kinds in proto/openapi.yaml (ProbeKind); preflight A12. */
export const PROBE_KIND_KEYS = {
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
} as const satisfies Record<ProbeKind, string>;

/** The part of i18next's t these helpers use. */
export type Translate = (key: string) => string;

/** The kind in the reader's language; a kind this app does not know (a newer hub) as the hub names it. */
export function probeKindName(kind: string, t: Translate): string {
  return Object.prototype.hasOwnProperty.call(PROBE_KIND_KEYS, kind) ? t(PROBE_KIND_KEYS[kind as ProbeKind]) : kind;
}

export function probeState(probe: Pick<Probe, 'enabled' | 'last_ok'>): ProbeState {
  if (!probe.enabled) return 'disabled';
  if (probe.last_ok === null) return 'unknown';
  return probe.last_ok ? 'ok' : 'failing';
}

const ORDER: Record<ProbeState, number> = { failing: 0, unknown: 1, ok: 2, disabled: 3 };

/** Failing, no result yet, OK, paused; then by name. */
export function sortProbes(list: readonly Probe[]): Probe[] {
  return [...list].sort(
    (a, b) => ORDER[probeState(a)] - ORDER[probeState(b)] || a.name.localeCompare(b.name) || a.id - b.id,
  );
}

/** "HTTP · https://…"; just the kind when the probe has no target (a heartbeat). */
export function probeSubtitle(probe: Pick<Probe, 'kind' | 'target'>, t: Translate): string {
  const kind = probeKindName(probe.kind, t);
  return probe.target === '' ? kind : `${kind} · ${probe.target}`;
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

export function latencySeries(points: readonly ProbeHistoryPoint[], name: string): ChartSeries {
  return {
    id: 'latency',
    name,
    points: points.filter((p) => p.total > 0).map((p) => ({ ts: p.ts, value: p.latency_ms })),
  };
}
