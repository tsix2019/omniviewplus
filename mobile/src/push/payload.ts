import type { Severity } from '@/api/types';
import { parseIdParam } from '@/navigation/ids';

/** The part of an expo-notifications Notification this module reads. */
export interface PushLike {
  request: { content: { data?: unknown }; trigger?: unknown };
}

export interface PushData {
  /** Hub instance id (32 hex digits), matching HubRecord.instanceId. */
  hub: string | null;
  alertId: number | null;
  /** fired | resolved | repeat | escalated | test | security | digest, or "ongoing" for the local notification. */
  event: string | null;
  severity: Severity | null;
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v);
}

const SEVERITIES: readonly Severity[] = ['info', 'warning', 'critical'];

// hub/notify: the events a phone push carries, plus the app's own local one.
const EVENTS: readonly string[] = ['fired', 'resolved', 'repeat', 'escalated', 'test', 'security', 'digest', 'ongoing'];

// The hub's instance id (hub/store HubInstanceID: 16 random bytes, hex).
const HUB_ID = /^[0-9a-f]{32}$/;

// APNs carries no severity; the relay maps it to the interruption level.
const LEVEL_TO_SEVERITY: Record<string, Severity> = {
  'time-sensitive': 'critical',
  active: 'warning',
  passive: 'info',
};

/**
 * The routing data of a push: which hub, which alert, which event. Only these
 * keys are read, each checked against what the hub sends; anything else is
 * null, so a payload for an unknown hub (or none) is simply not routable. The
 * title and body are never read here: the system shows them as plain text
 * (P4-d), and nothing in the app opens a link from a push.
 */
export function extractPushData(n: PushLike): PushData {
  const sources: Record<string, unknown>[] = [];
  const request: unknown = n?.request;
  const content = isRecord(request) ? request.content : null;
  if (isRecord(content) && isRecord(content.data)) sources.push(content.data);
  const trigger = isRecord(request) ? request.trigger : null;
  let level: unknown = null;
  if (isRecord(trigger) && trigger.type === 'push') {
    // iOS: the whole userInfo; alert_id, hub and event sit next to aps.
    const payload = trigger.payload;
    if (isRecord(payload)) {
      sources.push(payload);
      if (isRecord(payload.body)) sources.push(payload.body);
      if (isRecord(payload.aps)) level = payload.aps['interruption-level'];
    }
    // Android: the FCM data map.
    const remote = trigger.remoteMessage;
    if (isRecord(remote) && isRecord(remote.data)) sources.push(remote.data);
  }

  const pick = (key: string): string | null => {
    for (const s of sources) {
      const v = s[key];
      if (typeof v === 'string' && v !== '') return v;
    }
    return null;
  };

  const hubRaw = pick('hub');
  const eventRaw = pick('event');
  const severityRaw = pick('severity');
  const severity =
    severityRaw !== null && (SEVERITIES as readonly string[]).includes(severityRaw)
      ? (severityRaw as Severity)
      : typeof level === 'string'
        ? (LEVEL_TO_SEVERITY[level] ?? null)
        : null;
  return {
    hub: hubRaw !== null && HUB_ID.test(hubRaw) ? hubRaw : null,
    alertId: parseIdParam(pick('alert_id') ?? undefined),
    event: eventRaw !== null && EVENTS.includes(eventRaw) ? eventRaw : null,
    severity,
  };
}
