import { formatNumber } from '@/utils/format'
import type { Schemas } from '@/api/types'

export { severityTone } from '@/components/tone'

export type AttentionItem = Schemas['AttentionItem']
export type AttentionKind = AttentionItem['kind']
export type Severity = AttentionItem['severity']

export const SEVERITIES: Severity[] = ['critical', 'warning', 'info']

// Display order of the kinds inside one severity group.
export const KINDS: AttentionKind[] = [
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
]

// The kinds whose detail counts something; each has a singular key "<kind>One"
// for a count of one (the language files cannot hold plural forms).
const COUNTED = ['disk_forecast', 'cert_expiring', 'domain_expiring', 'agent_offline', 'pkg_updates'] as const

// Every key detailKey can return (for the language-file test).
export const DETAIL_KEYS: string[] = [
  ...KINDS.map((k) => `attention.detail.${k}`),
  'attention.detail.expired',
  'attention.detail.lessThanDay',
  'attention.detail.pool_faulted',
  ...COUNTED.map((k) => `attention.detail.${k}One`),
]

export function sortItems(items: AttentionItem[]): AttentionItem[] {
  return [...items].sort(
    (a, b) =>
      SEVERITIES.indexOf(a.severity) - SEVERITIES.indexOf(b.severity) ||
      KINDS.indexOf(a.kind) - KINDS.indexOf(b.kind) ||
      a.title.localeCompare(b.title),
  )
}

export function groupBySeverity(items: AttentionItem[]): Array<{ severity: Severity; items: AttentionItem[] }> {
  return SEVERITIES.map((severity) => ({ severity, items: items.filter((i) => i.severity === severity) })).filter((g) => g.items.length > 0)
}

export function countBySeverity(items: AttentionItem[]): Record<Severity, number> {
  const counts: Record<Severity, number> = { critical: 0, warning: 0, info: 0 }
  for (const i of items) counts[i.severity]++
  return counts
}

function counted(kind: (typeof COUNTED)[number], n: number): { key: string; params: Record<string, number> } {
  return { key: `attention.detail.${kind}${n === 1 ? 'One' : ''}`, params: { n } }
}

// detailKey picks the i18n key and parameters that replace the hub's English
// detail, based on kind and value (plan 4, AttentionItem.value).
export function detailKey(item: AttentionItem): { key: string; params: Record<string, string | number> } {
  const v = item.value
  switch (item.kind) {
    case 'disk_forecast':
    case 'cert_expiring':
    case 'domain_expiring':
      if (v !== null && v < 0) return { key: 'attention.detail.expired', params: {} }
      // Days left before a deadline are floored: 9.9 days is not yet 10, and
      // rounding up would promise time that is not there. Below one day the
      // floor would say "in 0 days", so that case has its own text.
      if (v === null || v < 1) return { key: 'attention.detail.lessThanDay', params: {} }
      return counted(item.kind, Math.floor(v))
    case 'pool_degraded':
      return { key: v === 2 ? 'attention.detail.pool_faulted' : 'attention.detail.pool_degraded', params: {} }
    case 'agent_offline':
    case 'pkg_updates':
      // Offline minutes are time already passed, not a deadline, so they are
      // rounded to the nearest minute, as the hub's own detail does (%.0f);
      // update counts are whole numbers anyway.
      return counted(item.kind, v === null ? 0 : Math.round(v))
    case 'traffic_high':
      return { key: 'attention.detail.traffic_high', params: { n: formatNumber(v, 1) } }
    default:
      return { key: `attention.detail.${item.kind}`, params: {} }
  }
}

// showsHubDetail tells whether the hub's own detail is shown next to the
// localised text: for alerts and disk health it is the only account of what
// is wrong (the alert detail, the SMART reasons).
export function showsHubDetail(item: AttentionItem): boolean {
  return (item.kind === 'firing_alert' || item.kind === 'smart_warning') && item.detail !== ''
}

export type ItemRoute = { name: 'device'; params: { id: number } } | { name: 'probes' } | { name: 'alerts' }

// itemRoute is where an item links to. It is built from the kind and the
// device id only, never from the hub's link or the item's text: alerts open
// the alerts page, where they are acknowledged; other device items open the
// device page; expiry items without a device come from hub-run probes.
export function itemRoute(item: AttentionItem): ItemRoute | null {
  if (item.kind === 'firing_alert') return { name: 'alerts' }
  if (item.device_id !== null) return { name: 'device', params: { id: item.device_id } }
  if (item.kind === 'cert_expiring' || item.kind === 'domain_expiring') return { name: 'probes' }
  return null
}
