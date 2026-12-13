import type { Probe, ProbeHistoryPoint, ProbeKind } from '@/api/types';
import type { ChartSeries } from '@/charts/series';
import { stripHidden } from '@/format/text';

/**
 * What a probe row shows, as web/src/models/probeWizard.ts probeStatus does:
 * needsUpgrade and notAvailable are probes the agent does not run
 * (agent_supported false).
 */
export type ProbeState = 'ok' | 'failing' | 'unknown' | 'disabled' | 'needsUpgrade' | 'notAvailable';

export const PROBE_STATE_KEYS = {
  ok: 'probe.stateOk',
  failing: 'probe.stateFailing',
  unknown: 'probe.stateUnknown',
  disabled: 'probe.stateDisabled',
  needsUpgrade: 'probe.stateNeedsUpgrade',
  notAvailable: 'probe.stateNotAvailable',
} as const satisfies Record<ProbeState, string>;

/** Agent capability strings (proto/capability/capability.go), as web/src/models/capabilities.ts CAP. */
const CAP_DNS = 'probe.dns';
const CAP_HTTP_JSON = 'probe.http_json';

/** The agent capability each kind needs (web KINDS); kinds without one run on every agent. */
const KIND_CAPABILITY: Readonly<Record<string, string>> = {
  icmp: 'probe.icmp',
  dns: CAP_DNS,
  tls: 'probe.tls',
  multistep: 'probe.multistep',
  container: 'probe.container',
};

type StatusFields = Pick<Probe, 'enabled' | 'last_ok'> & Partial<Pick<Probe, 'agent_supported' | 'kind' | 'params'>>;

/** web probeCapability: the kind's capability, or probe.http_json for an http probe with a JSON condition. */
function probeCapability(probe: StatusFields): string | null {
  if (probe.kind === 'http' && probe.params?.json_path) return CAP_HTTP_JSON;
  return probe.kind !== undefined && Object.prototype.hasOwnProperty.call(KIND_CAPABILITY, probe.kind)
    ? KIND_CAPABILITY[probe.kind]
    : null;
}

/**
 * web missingReason: why an agent announcing `caps` cannot run what needs
 * `cap`. A phase 2 agent always announces probe.dns and leaves out the others
 * only when it lacks the permission; an older agent announces nothing.
 */
function missingReason(cap: string | null, caps: readonly string[]): 'needsUpgrade' | 'notAvailable' | null {
  if (cap === null || caps.includes(cap)) return null;
  return caps.includes(CAP_DNS) ? 'notAvailable' : 'needsUpgrade';
}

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

/** The language-pack key naming a probe kind (preflight A12); null for a kind this app does not know. */
export function probeKindKey(kind: string): string | null {
  return Object.prototype.hasOwnProperty.call(PROBE_KIND_KEYS, kind) ? PROBE_KIND_KEYS[kind as ProbeKind] : null;
}

/** The part of i18next's t these helpers use. */
export type Translate = (key: string) => string;

/** The kind in the reader's language; a kind this app does not know (a newer hub) as the hub names it. */
export function probeKindName(kind: string, t: Translate): string {
  const key = probeKindKey(kind);
  return key ? t(key) : stripHidden(kind);
}

/**
 * web probeStatus: paused first; then a probe the agent does not run, with the
 * reason from the device's capabilities when they are known, otherwise guessed
 * from the kind (ICMP and containers usually lack a permission, every other
 * kind needs a newer agent); then the last result. A missing result (null or
 * absent) is "no result yet".
 */
export function probeState(probe: StatusFields, caps: readonly string[] | null = null): ProbeState {
  if (!probe.enabled) return 'disabled';
  if (probe.agent_supported === false) {
    const known = caps === null ? null : missingReason(probeCapability(probe), caps);
    return known ?? (probe.kind === 'icmp' || probe.kind === 'container' ? 'notAvailable' : 'needsUpgrade');
  }
  if (probe.last_ok === null || probe.last_ok === undefined) return 'unknown';
  return probe.last_ok ? 'ok' : 'failing';
}

const ORDER: Record<ProbeState, number> = {
  failing: 0,
  needsUpgrade: 1,
  notAvailable: 1,
  unknown: 2,
  ok: 3,
  disabled: 4,
};

/** Failing, not run by the agent, no result yet, OK, paused; then by name. */
export function sortProbes(list: readonly Probe[]): Probe[] {
  return [...list].sort(
    (a, b) => ORDER[probeState(a)] - ORDER[probeState(b)] || a.name.localeCompare(b.name) || a.id - b.id,
  );
}

/** "HTTP · https://…"; just the kind when the probe has no target (a heartbeat). */
export function probeSubtitle(probe: Pick<Probe, 'kind' | 'target'>, t: Translate): string {
  const kind = probeKindName(probe.kind, t);
  const target = stripHidden(probe.target);
  return target === '' ? kind : `${kind} · ${target}`;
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
