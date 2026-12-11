import type { DeviceStatus, DeviceSummary, Overview, StreamDeviceStatus, StreamDeviceSummary } from '@/api/types'

export type StatusFilter = 'all' | DeviceStatus

export const SORT_KEYS = ['name', 'status', 'cpu', 'mem', 'disk_max', 'rx_bps', 'tx_bps', 'uptime', 'alerts_firing', 'last_seen'] as const
export type SortKey = (typeof SORT_KEYS)[number]

export interface OverviewFilter {
  query: string
  group: string
  status: StatusFilter
}

export interface DeviceSort {
  key: SortKey
  dir: 'asc' | 'desc'
}

export function matchesQuery(d: DeviceSummary, query: string): boolean {
  const words = query.toLowerCase().split(/\s+/).filter((w) => w !== '')
  if (words.length === 0) return true
  const hay = `${d.name} ${d.hostname} ${d.last_ip}`.toLowerCase()
  return words.every((w) => hay.includes(w))
}

export function filterDevices(list: readonly DeviceSummary[], f: OverviewFilter): DeviceSummary[] {
  return list.filter(
    (d) => (f.group === '' || d.group === f.group) && (f.status === 'all' || d.status === f.status) && matchesQuery(d, f.query),
  )
}

const STATUS_RANK: Record<DeviceStatus, number> = { online: 0, offline: 1, never: 2 }
const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })

function sortValue(d: DeviceSummary, key: SortKey): string | number | null {
  switch (key) {
    case 'name':
      return d.name
    case 'status':
      return STATUS_RANK[d.status]
    case 'last_seen':
      return d.last_seen > 0 ? d.last_seen : null
    default:
      return d[key]
  }
}

export function sortDevices(list: readonly DeviceSummary[], s: DeviceSort): DeviceSummary[] {
  const sign = s.dir === 'asc' ? 1 : -1
  return [...list].sort((a, b) => {
    const va = sortValue(a, s.key)
    const vb = sortValue(b, s.key)
    if (va === null && vb !== null) return 1
    if (vb === null && va !== null) return -1
    if (va !== null && vb !== null && va !== vb) {
      return sign * (typeof va === 'number' && typeof vb === 'number' ? va - vb : collator.compare(String(va), String(vb)))
    }
    return collator.compare(a.name, b.name)
  })
}

export function recount(ov: Overview): Overview['summary'] {
  const devices = ov.devices
  return {
    ...ov.summary,
    total: devices.length,
    online: devices.filter((d) => d.status === 'online').length,
    offline: devices.filter((d) => d.status === 'offline').length,
    never_connected: devices.filter((d) => d.status === 'never').length,
  }
}

export function applyStatusEvent(ov: Overview, ev: StreamDeviceStatus): Overview | null {
  const i = ov.devices.findIndex((d) => d.id === ev.id)
  if (i < 0) return null
  const old = ov.devices[i]!
  const status: DeviceStatus = ev.online ? 'online' : ev.last_seen > 0 ? 'offline' : 'never'
  const updated: DeviceSummary = ev.online
    ? { ...old, online: true, status, last_seen: ev.last_seen }
    : { ...old, online: false, status, last_seen: ev.last_seen, cpu: null, mem: null, disk_max: null, rx_bps: null, tx_bps: null }
  const devices = ov.devices.slice()
  devices[i] = updated
  const next = { ...ov, devices }
  return { ...next, summary: recount(next) }
}

export function applySummaryEvent(ov: Overview, ev: StreamDeviceSummary): Overview | null {
  const i = ov.devices.findIndex((d) => d.id === ev.id)
  if (i < 0) return null
  const devices = ov.devices.slice()
  devices[i] = { ...devices[i]!, cpu: ev.cpu, mem: ev.mem, disk_max: ev.disk_max, rx_bps: ev.rx_bps, tx_bps: ev.tx_bps }
  return { ...ov, devices }
}
