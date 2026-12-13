import { createApiClient, type FetchLike } from '@/api/client';
import { isApiError } from '@/api/errors';
import { WIDGET_TOKEN } from '@/api/mobileAuth';
import type { Schemas, Severity } from '@/api/types';

export type MobileSummary = Schemas['MobileSummary'];

export type SummaryResult = { kind: 'ok'; summary: MobileSummary } | { kind: 'unauthorized' } | { kind: 'error' };

/** The hub's own limits (hub/mobile/summary.go); longer texts are shortened, never trusted to fit. */
const MAX_DEVICES = 4;
const MAX_NAME_CHARS = 64;
const MAX_TITLE_CHARS = 80;
const SEVERITIES: readonly Severity[] = ['info', 'warning', 'critical'];

export type SummaryDeviceStatus = MobileSummary['devices'][number]['status'];
const DEVICE_STATUSES: readonly SummaryDeviceStatus[] = ['online', 'offline', 'never'];

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isCount(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0;
}

function isId(value: unknown): value is number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value > 0;
}

function isTime(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

function isPercent(value: unknown): value is number | null {
  return value === null || (typeof value === 'number' && Number.isFinite(value));
}

// Line breaks become spaces; other control characters, bidi overrides and
// zero-width or invisible format characters (which could disguise a title
// on the home screen) are dropped.
const LINE_BREAKS = /[\t\n\r\u2028\u2029]/g;
const INVISIBLE = /[\u0000-\u001f\u007f-\u009f\u061c\u200b-\u200f\u202a-\u202e\u2060-\u2064\u2066-\u2069\ufeff]/g;

function cleanText(value: string, maxChars: number): string {
  const clean = value.replace(LINE_BREAKS, ' ').replace(INVISIBLE, '');
  return Array.from(clean).slice(0, maxChars).join('');
}

/**
 * The summary as the widgets may use it, or null when the body is not one.
 * Only the documented fields are copied (MobileSummary in proto/openapi.yaml),
 * so anything else a hub or a proxy adds never reaches the shared widget
 * storage.
 */
export function parseSummary(raw: unknown): MobileSummary | null {
  if (!isRecord(raw)) return null;
  const { at, hub_name: hubName, counts, devices, top_alert: top } = raw;
  if (!isTime(at) || typeof hubName !== 'string' || !isRecord(counts) || !Array.isArray(devices)) return null;
  const { online, offline, firing, probes_down: probesDown } = counts;
  if (!isCount(online) || !isCount(offline) || !isCount(firing) || !isCount(probesDown)) return null;

  const outDevices: MobileSummary['devices'] = [];
  for (const d of devices) {
    if (!isRecord(d)) return null;
    if (!isId(d.id) || typeof d.name !== 'string' || typeof d.online !== 'boolean') return null;
    if (!isPercent(d.cpu) || !isPercent(d.mem) || !isPercent(d.disk_max)) return null;
    // The three-way status (online, offline, never connected); a hub that
    // sends only the boolean gets online or offline. Both must agree.
    let status: SummaryDeviceStatus | null = null;
    if (d.status === undefined) status = d.online ? 'online' : 'offline';
    else if (DEVICE_STATUSES.includes(d.status as SummaryDeviceStatus)) status = d.status as SummaryDeviceStatus;
    if (status === null || (status === 'online') !== d.online) return null;
    if (outDevices.length < MAX_DEVICES) {
      outDevices.push({
        id: d.id,
        name: cleanText(d.name, MAX_NAME_CHARS),
        online: d.online,
        status,
        cpu: d.cpu,
        mem: d.mem,
        disk_max: d.disk_max,
      });
    }
  }

  let outTop: MobileSummary['top_alert'] = null;
  if (top !== null) {
    if (!isRecord(top)) return null;
    if (!isId(top.id) || !SEVERITIES.includes(top.severity as Severity)) return null;
    if (typeof top.title !== 'string' || !isTime(top.fired_at)) return null;
    outTop = {
      id: top.id,
      severity: top.severity as Severity,
      title: cleanText(top.title, MAX_TITLE_CHARS),
      fired_at: top.fired_at,
    };
  }

  return {
    at,
    hub_name: cleanText(hubName, MAX_NAME_CHARS),
    counts: { online, offline, firing, probes_down: probesDown },
    devices: outDevices,
    top_alert: outTop,
  };
}

/** Positive integer ids, each once, at most four (the route's limit). */
function deviceQuery(deviceIds: readonly number[]): string | undefined {
  const ids: number[] = [];
  for (const id of deviceIds) {
    if (ids.length >= MAX_DEVICES) break;
    if (isId(id) && !ids.includes(id)) ids.push(id);
  }
  return ids.length > 0 ? ids.join(',') : undefined;
}

/**
 * GET /api/v1/mobile/summary with the widget token (ovp_wgt_…), the one
 * route that token is for. Anything that is not a well-formed widget token
 * is never sent (it answers "unauthorized" at once), so the phone token can
 * not leave through here. A 401 means the phone was revoked; it is reported,
 * not acted on: the phone token's own 401 handling signs the hub out.
 */
export async function fetchSummary(
  baseUrl: string,
  widgetToken: string,
  deviceIds: readonly number[],
  fetchImpl?: FetchLike,
): Promise<SummaryResult> {
  if (!WIDGET_TOKEN.test(widgetToken)) return { kind: 'unauthorized' };
  const api = createApiClient({ baseUrl, getToken: () => widgetToken, fetchImpl, timeoutMs: 10_000 });
  const devices = deviceQuery(deviceIds);
  try {
    // A redirect fails the request rather than carry the token to another URL.
    const raw = await api.get<unknown>('/api/v1/mobile/summary', {
      query: devices ? { devices } : undefined,
      redirect: 'error',
    });
    const summary = parseSummary(raw);
    return summary ? { kind: 'ok', summary } : { kind: 'error' };
  } catch (e) {
    if (isApiError(e) && e.kind === 'http' && e.status === 401) return { kind: 'unauthorized' };
    return { kind: 'error' };
  }
}
