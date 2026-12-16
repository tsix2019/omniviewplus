import type {
  Alert,
  AlertFacts,
  AlertList,
  DeviceDetail,
  DeviceSummary,
  LatestValue,
  Overview,
  OverviewSummary,
  ProbeList,
  Severity,
  StreamDeviceStatus,
  StreamDeviceSummary,
  StreamMetrics,
  StreamProbe,
  StreamSnapshot,
} from '@/api/types';

// Live stream events (proto/openapi.yaml, GET /api/v1/stream) and how they
// change cached query data. Screens never render events directly: they parse
// an event here, then merge it into a cached query through ./liveCache.ts.
//
// Payloads come from the hub and are treated as untrusted JSON. A parser
// returns null for anything that does not match the schema exactly (unknown
// values, missing fields, wrong types), so a bad event is ignored rather than
// written into the cache. Nothing here logs a payload.

type Obj = Record<string, unknown>;

function isObj(value: unknown): value is Obj {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function has(obj: Obj, key: string): boolean {
  return Object.prototype.hasOwnProperty.call(obj, key) && obj[key] !== undefined;
}

function isNum(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

/** Ids of devices, probes and alerts: positive integers. */
function isId(value: unknown): value is number {
  return Number.isSafeInteger(value) && (value as number) > 0;
}

/** Unix milliseconds, counts and other whole numbers that are never negative. */
function isWhole(value: unknown): value is number {
  return Number.isSafeInteger(value) && (value as number) >= 0;
}

function isNumOrNull(value: unknown): value is number | null {
  return value === null || isNum(value);
}

function isWholeOrNull(value: unknown): value is number | null {
  return value === null || isWhole(value);
}

const SEVERITIES: readonly Severity[] = ['info', 'warning', 'critical'];
const ALERT_KINDS: readonly Alert['kind'][] = ['offline', 'metric', 'probe', 'anomaly'];
const SNAPSHOT_KINDS: readonly StreamSnapshot['kind'][] = ['containers', 'smart', 'pools', 'services'];

function oneOf<T extends string>(values: readonly T[], value: unknown): value is T {
  return typeof value === 'string' && (values as readonly string[]).includes(value);
}

/** The error's type name only, never its message (it may quote a payload). */
export function errorName(err: unknown): string {
  return err instanceof Error ? err.name : typeof err;
}

// ---- parsers -----------------------------------------------------------------

/** `device.status` on topic `overview`. */
export function parseDeviceStatus(data: unknown): StreamDeviceStatus | null {
  if (!isObj(data) || !isId(data.id) || typeof data.online !== 'boolean' || !isWhole(data.last_seen)) return null;
  return { id: data.id, online: data.online, last_seen: data.last_seen };
}

/** `device.summary` on topic `overview`. Every number must be present: a missing one would blank the screen's value. */
export function parseDeviceSummary(data: unknown): StreamDeviceSummary | null {
  if (!isObj(data) || !isId(data.id)) return null;
  const { cpu, mem, disk_max: diskMax, rx_bps: rxBps, tx_bps: txBps } = data;
  for (const key of ['cpu', 'mem', 'disk_max', 'rx_bps', 'tx_bps']) {
    if (!has(data, key) || !isNumOrNull(data[key])) return null;
  }
  return {
    id: data.id,
    cpu: cpu as number | null,
    mem: mem as number | null,
    disk_max: diskMax as number | null,
    rx_bps: rxBps as number | null,
    tx_bps: txBps as number | null,
  };
}

/** `metrics` on topic `device:<id>`. Malformed samples are dropped one by one. */
export function parseMetrics(data: unknown): StreamMetrics | null {
  if (!isObj(data) || !isWhole(data.ts) || !Array.isArray(data.samples)) return null;
  const samples: StreamMetrics['samples'] = [];
  for (const sample of data.samples) {
    if (isObj(sample) && typeof sample.metric === 'string' && typeof sample.label === 'string' && isNum(sample.value)) {
      samples.push({ metric: sample.metric, label: sample.label, value: sample.value });
    }
  }
  return { ts: data.ts, samples };
}

/** `probe` on topic `device:<id>`. */
export function parseProbe(data: unknown): StreamProbe | null {
  if (
    !isObj(data) ||
    !isId(data.id) ||
    typeof data.ok !== 'boolean' ||
    !isNum(data.latency_ms) ||
    !isWhole(data.checked_at)
  ) {
    return null;
  }
  return { id: data.id, ok: data.ok, latency_ms: data.latency_ms, checked_at: data.checked_at };
}

const FACT_STRINGS = ['metric', 'label', 'probe_kind', 'probe_target'] as const;
// Anomaly facts: the baseline mean, the expected range and the sensitivity.
const FACT_NUMBERS = ['sensitivity', 'mean', 'lo', 'hi'] as const;
const FACT_WHOLES = ['duration_sec', 'gap_sec', 'failures'] as const;

/** The alert's facts; undefined when they are malformed. Unknown fields are dropped. */
function parseFacts(value: unknown): AlertFacts | null | undefined {
  if (value === null) return null;
  if (!isObj(value)) return undefined;
  const facts: AlertFacts = {};
  for (const key of FACT_STRINGS) {
    if (!has(value, key)) continue;
    const field = value[key];
    if (typeof field !== 'string') return undefined;
    facts[key] = field;
  }
  for (const key of FACT_WHOLES) {
    if (!has(value, key)) continue;
    const field = value[key];
    if (!isWhole(field)) return undefined;
    facts[key] = field;
  }
  if (has(value, 'threshold')) {
    if (!isNum(value.threshold)) return undefined;
    facts.threshold = value.threshold;
  }
  for (const key of FACT_NUMBERS) {
    if (!has(value, key)) continue;
    const field = value[key];
    if (!isNum(field)) return undefined;
    facts[key] = field;
  }
  if (has(value, 'direction_both')) {
    if (typeof value.direction_both !== 'boolean') return undefined;
    facts.direction_both = value.direction_both;
  }
  if (has(value, 'op')) {
    if (value.op !== '>' && value.op !== '<') return undefined;
    facts.op = value.op;
  }
  return facts;
}

/**
 * `alert.fired` and `alert.resolved` on topic `alerts`: a whole Alert, checked
 * field by field. Malformed or missing facts become null (the app then shows
 * the hub's detail text) rather than dropping the event: facts only phrase the
 * text, and a dropped resolve would leave the alert firing on screen (review M4).
 */
export function parseAlert(data: unknown): Alert | null {
  if (!isObj(data)) return null;
  const facts = parseFacts(has(data, 'facts') ? data.facts : undefined) ?? null;
  if (
    !isId(data.id) ||
    !(data.rule_id === null || isId(data.rule_id)) ||
    !isWhole(data.device_id) ||
    typeof data.device_name !== 'string' ||
    typeof data.key !== 'string' ||
    !oneOf(ALERT_KINDS, data.kind) ||
    !oneOf(SEVERITIES, data.severity) ||
    typeof data.title !== 'string' ||
    typeof data.detail !== 'string' ||
    !isNumOrNull(data.value) ||
    !isWhole(data.fired_at) ||
    !isWholeOrNull(data.resolved_at) ||
    !isWhole(data.last_notified_at) ||
    typeof data.acked_by !== 'string' ||
    !isWholeOrNull(data.acked_at) ||
    (has(data, 'escalated_at') && !isWhole(data.escalated_at))
  ) {
    return null;
  }
  const alert: Alert = {
    id: data.id,
    rule_id: data.rule_id,
    device_id: data.device_id,
    device_name: data.device_name,
    key: data.key,
    kind: data.kind,
    severity: data.severity,
    title: data.title,
    detail: data.detail,
    value: data.value,
    fired_at: data.fired_at,
    resolved_at: data.resolved_at,
    last_notified_at: data.last_notified_at,
    acked_by: data.acked_by,
    acked_at: data.acked_at,
    facts,
  };
  if (has(data, 'escalated_at')) alert.escalated_at = data.escalated_at as number;
  return alert;
}

/** `snapshot` on topic `device:<id>`: only a notice that a new snapshot of `kind` was stored (preflight A3). */
export function parseSnapshotNotice(data: unknown): StreamSnapshot | null {
  if (!isObj(data) || !oneOf(SNAPSHOT_KINDS, data.kind) || !isWhole(data.updated_at)) return null;
  return { kind: data.kind, updated_at: data.updated_at };
}

// ---- reducers: pure, and they return the same object when nothing changes ----

function sameValue(a: unknown, b: unknown): boolean {
  if (Object.is(a, b)) return true;
  if (Array.isArray(a) || Array.isArray(b)) {
    if (!Array.isArray(a) || !Array.isArray(b) || a.length !== b.length) return false;
    return a.every((item, i) => sameValue(item, b[i]));
  }
  if (!isObj(a) || !isObj(b)) return false;
  const keysA = Object.keys(a).filter((k) => a[k] !== undefined);
  const keysB = Object.keys(b).filter((k) => b[k] !== undefined);
  return keysA.length === keysB.length && keysA.every((k) => sameValue(a[k], b[k]));
}

/** Device counts recomputed from the devices. A never-connected device is neither online nor offline. */
export function recount(summary: OverviewSummary, devices: readonly DeviceSummary[]): OverviewSummary {
  let online = 0;
  let offline = 0;
  let never = 0;
  for (const device of devices) {
    if (device.status === 'online') online += 1;
    else if (device.status === 'offline') offline += 1;
    else never += 1;
  }
  const next = { ...summary, total: devices.length, online, offline, never_connected: never };
  return sameValue(next, summary) ? summary : next;
}

function patchDevice(overview: Overview, id: number, patch: (device: DeviceSummary) => DeviceSummary): Overview {
  const at = overview.devices.findIndex((d) => d.id === id);
  if (at < 0) return overview;
  const before = overview.devices[at];
  const after = patch(before);
  if (sameValue(before, after)) return overview;
  const devices = overview.devices.slice();
  devices[at] = after;
  return { ...overview, devices, summary: recount(overview.summary, devices) };
}

/** An agent connected or disconnected. Offline clears the live numbers, as the hub's overview does. */
export function applyDeviceStatus(overview: Overview, event: StreamDeviceStatus): Overview {
  return patchDevice(overview, event.id, (d): DeviceSummary =>
    event.online
      ? { ...d, online: true, status: 'online', last_seen: event.last_seen }
      : {
          ...d,
          online: false,
          status: 'offline',
          last_seen: event.last_seen,
          cpu: null,
          mem: null,
          disk_max: null,
          rx_bps: null,
          tx_bps: null,
          uptime: null,
        },
  );
}

/** New key numbers of a device. Ignored unless the device is online: the hub never shows numbers of other devices. */
export function applyDeviceSummary(overview: Overview, event: StreamDeviceSummary): Overview {
  return patchDevice(overview, event.id, (d): DeviceSummary =>
    d.status !== 'online'
      ? d
      : { ...d, cpu: event.cpu, mem: event.mem, disk_max: event.disk_max, rx_bps: event.rx_bps, tx_bps: event.tx_bps },
  );
}

function latestKey(metric: string, label: string): string {
  return `${metric}\u0000${label}`;
}

/** Upserts the device's latest values by metric and label. A sample older than the cached value is skipped. */
export function applyMetrics(detail: DeviceDetail, event: StreamMetrics): DeviceDetail {
  const index = new Map<string, number>();
  detail.latest.forEach((value, i) => index.set(latestKey(value.metric, value.label), i));
  let latest: LatestValue[] | null = null;
  for (const sample of event.samples) {
    const key = latestKey(sample.metric, sample.label);
    const next: LatestValue = { metric: sample.metric, label: sample.label, ts: event.ts, value: sample.value };
    const at = index.get(key);
    if (at === undefined) {
      latest ??= detail.latest.slice();
      index.set(key, latest.length);
      latest.push(next);
      continue;
    }
    const old = (latest ?? detail.latest)[at];
    if (event.ts < old.ts || (event.ts === old.ts && Object.is(sample.value, old.value))) continue;
    latest ??= detail.latest.slice();
    latest[at] = next;
  }
  return latest ? { ...detail, latest } : detail;
}

/** Stores a probe's newest result. Unknown probes, older results and repeats change nothing. */
export function applyProbeResult(list: ProbeList, event: StreamProbe): ProbeList {
  const at = list.items.findIndex((p) => p.id === event.id);
  if (at < 0) return list;
  const probe = list.items[at];
  if (event.checked_at < probe.last_checked_at) return list;
  if (event.checked_at === probe.last_checked_at && probe.last_ok === event.ok) return list;
  const items = list.items.slice();
  items[at] = { ...probe, last_ok: event.ok, last_checked_at: event.checked_at };
  return { ...list, items };
}

/** Replaces a listed alert (for example after it was acknowledged). No-op when it is not listed or unchanged. */
export function replaceAlert(list: AlertList, alert: Alert): AlertList {
  const at = list.items.findIndex((a) => a.id === alert.id);
  if (at < 0 || sameValue(list.items[at], alert)) return list;
  const items = list.items.slice();
  items[at] = alert;
  return { ...list, items };
}

/**
 * Keeps the list of firing alerts in step with alert.fired / alert.resolved:
 * fired puts the alert on top (or replaces it), resolved removes it. Other
 * events change nothing.
 */
export function applyFiringEvent(list: AlertList, event: string, alert: Alert): AlertList {
  if (event !== 'alert.fired' && event !== 'alert.resolved') return list;
  const listed = list.items.some((a) => a.id === alert.id);
  if (event === 'alert.resolved' || alert.resolved_at !== null) {
    return listed ? { ...list, items: list.items.filter((a) => a.id !== alert.id) } : list;
  }
  if (listed) return replaceAlert(list, alert);
  return { ...list, items: [alert, ...list.items] };
}
