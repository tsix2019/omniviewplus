import { useIsFocused } from 'expo-router';

import type { AttentionItem, Severity } from '@/api/types';
import { formatNumber } from '@/format/units';

import { fetchAttention } from './fetchers';
import { keys } from './keys';
import { useHubQuery } from './useHubQuery';

/** The hub caches the list for 60 seconds; asking more often gains nothing. */
export const ATTENTION_REFRESH_MS = 60_000;

export type AttentionKind = AttentionItem['kind'];

export const SEVERITIES: readonly Severity[] = ['critical', 'warning', 'info'];

/** Display order of the kinds inside one severity group (web/src/models/attention.ts, KINDS). */
export const ATTENTION_KINDS: readonly AttentionKind[] = [
  'firing_alert',
  'agent_offline',
  'pool_degraded',
  'smart_warning',
  'disk_forecast',
  'cert_expiring',
  'domain_expiring',
  'traffic_high',
  'agent_outdated',
  'pkg_updates',
];

/** The list has no live events; a focused screen reloads it once a minute. */
export function useAttention() {
  const focused = useIsFocused();
  return useHubQuery(keys.attention(), fetchAttention, { refetchInterval: focused ? ATTENTION_REFRESH_MS : false });
}

/** Unknown kinds (a newer hub) sort after the known ones. */
function kindRank(kind: string): number {
  const i = (ATTENTION_KINDS as readonly string[]).indexOf(kind);
  return i === -1 ? ATTENTION_KINDS.length : i;
}

/** An unknown severity (a newer hub) is shown as info rather than dropped. */
export function normalizeSeverity(severity: string): Severity {
  return (SEVERITIES as readonly string[]).includes(severity) ? (severity as Severity) : 'info';
}

export function sortItems(items: readonly AttentionItem[]): AttentionItem[] {
  return [...items].sort(
    (a, b) =>
      SEVERITIES.indexOf(normalizeSeverity(a.severity)) - SEVERITIES.indexOf(normalizeSeverity(b.severity)) ||
      kindRank(a.kind) - kindRank(b.kind) ||
      a.title.localeCompare(b.title),
  );
}

export function groupBySeverity(items: readonly AttentionItem[]): { severity: Severity; items: AttentionItem[] }[] {
  return SEVERITIES.map((severity) => ({ severity, items: items.filter((i) => normalizeSeverity(i.severity) === severity) })).filter(
    (g) => g.items.length > 0,
  );
}

/** For alerts and disk health the hub's own detail is the only account of what is wrong. */
export function showsHubDetail(item: Pick<AttentionItem, 'kind' | 'detail'>): boolean {
  return (item.kind === 'firing_alert' || item.kind === 'smart_warning') && item.detail !== '';
}

export type AttentionTarget = { kind: 'device'; id: number } | { kind: 'alerts' } | { kind: 'probes' } | { kind: 'none' };

/** Built from the kind and device id only, never from the hub's link (web itemRoute). */
export function attentionTarget(item: Pick<AttentionItem, 'kind' | 'device_id'>): AttentionTarget {
  if (item.kind === 'firing_alert') return { kind: 'alerts' };
  if (item.device_id !== null) return { kind: 'device', id: item.device_id };
  if (item.kind === 'cert_expiring' || item.kind === 'domain_expiring') return { kind: 'probes' };
  return { kind: 'none' };
}

export interface AttentionMessage {
  key: string;
  params: Record<string, string | number>;
}

/**
 * The localized explanation, built from kind and value like web detailKey.
 * Plural keys take `count`. Null means "show the hub's English detail"
 * (a kind from a newer hub).
 */
export function attentionMessage(item: Pick<AttentionItem, 'kind' | 'value'>): AttentionMessage | null {
  const v = item.value;
  switch (item.kind) {
    case 'disk_forecast':
    case 'cert_expiring':
    case 'domain_expiring': {
      if (v !== null && v < 0) return { key: 'attention.expired', params: {} };
      // Floored: 9.9 days is not yet 10. Below one day the floor would say "0 days".
      if (v === null || v < 1) return { key: 'attention.lessThanDay', params: {} };
      const key = item.kind === 'disk_forecast' ? 'diskForecast' : item.kind === 'cert_expiring' ? 'certExpiring' : 'domainExpiring';
      return { key: `attention.${key}`, params: { count: Math.floor(v) } };
    }
    case 'agent_offline':
      return { key: 'attention.agentOffline', params: { count: v === null ? 0 : Math.round(v) } };
    case 'pkg_updates':
      return { key: 'attention.pkgUpdates', params: { count: v === null ? 0 : Math.round(v) } };
    case 'pool_degraded':
      return { key: v === 2 ? 'attention.poolFaulted' : 'attention.poolDegraded', params: {} };
    case 'smart_warning':
      return { key: 'attention.smartWarning', params: {} };
    case 'agent_outdated':
      return { key: 'attention.agentOutdated', params: {} };
    case 'traffic_high':
      return v === null ? null : { key: 'attention.trafficHigh', params: { pct: formatNumber(v, 1) } };
    case 'firing_alert':
      return { key: 'attention.firingAlert', params: {} };
    default:
      return null;
  }
}

const KIND_LABEL_KEYS: Record<AttentionKind, string> = {
  disk_forecast: 'attention.kindDiskForecast',
  cert_expiring: 'attention.kindCertExpiring',
  domain_expiring: 'attention.kindDomainExpiring',
  smart_warning: 'attention.kindSmartWarning',
  pool_degraded: 'attention.kindPoolDegraded',
  agent_offline: 'attention.kindAgentOffline',
  agent_outdated: 'attention.kindAgentOutdated',
  traffic_high: 'attention.kindTrafficHigh',
  pkg_updates: 'attention.kindPkgUpdates',
  firing_alert: 'attention.kindFiringAlert',
};

export function attentionKindKey(kind: AttentionKind): string | null {
  return KIND_LABEL_KEYS[kind] ?? null;
}
