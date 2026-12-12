import type { LatestValue } from '@/models/capabilities'
import { formatNumber } from '@/utils/format'

// Metric prefixes of the agent's router collector (phase 3 spec 2.3).
export const ROUTER_PREFIXES = ['wan.', 'conntrack.', 'wifi.', 'dhcp.'] as const

export function hasRouterMetrics(latest: LatestValue[]): boolean {
  return latest.some((v) => ROUTER_PREFIXES.some((prefix) => v.metric.startsWith(prefix)))
}

// splitLabel splits "<first>:<rest>" at the first colon, so IPv6 targets
// and SSIDs keep their own colons.
export function splitLabel(label: string): [string, string] {
  const i = label.indexOf(':')
  return i < 0 ? [label, ''] : [label.slice(0, i), label.slice(i + 1)]
}

export interface WanTarget {
  target: string
  latencyMs: number | null
  lossPct: number | null
}

export interface WanRow {
  iface: string
  up: boolean
  mwan3Online: boolean | null
  targets: WanTarget[]
}

const byText = (a: string, b: string): number => (a < b ? -1 : a > b ? 1 : 0)

export function wanRows(latest: LatestValue[]): WanRow[] {
  const rows = new Map<string, WanRow>()
  for (const v of latest) {
    if (v.metric === 'wan.up') rows.set(v.label, { iface: v.label, up: v.value >= 1, mwan3Online: null, targets: [] })
  }
  for (const v of latest) {
    if (v.metric === 'wan.mwan3_online') {
      const row = rows.get(v.label)
      if (row) row.mwan3Online = v.value >= 1
      continue
    }
    if (v.metric !== 'wan.latency_ms' && v.metric !== 'wan.loss_pct') continue
    const [iface, target] = splitLabel(v.label)
    const row = rows.get(iface)
    if (!row) continue
    let t = row.targets.find((x) => x.target === target)
    if (!t) {
      t = { target, latencyMs: null, lossPct: null }
      row.targets.push(t)
    }
    if (v.metric === 'wan.latency_ms') t.latencyMs = v.value
    else t.lossPct = v.value
  }
  const out = [...rows.values()].sort((a, b) => byText(a.iface, b.iface))
  for (const row of out) row.targets.sort((a, b) => byText(a.target, b.target))
  return out
}

export interface WifiRow {
  radio: string
  ssid: string
  clients: number
}

export function wifiRows(latest: LatestValue[]): WifiRow[] {
  return latest
    .filter((v) => v.metric === 'wifi.clients')
    .map((v) => {
      const [radio, ssid] = splitLabel(v.label)
      return { radio, ssid, clients: v.value }
    })
    .sort((a, b) => byText(a.radio, b.radio) || byText(a.ssid, b.ssid))
}

export function wifiTotal(rows: WifiRow[]): number {
  return rows.reduce((sum, row) => sum + row.clients, 0)
}

export function conntrackUsage(latest: LatestValue[]): { count: number; max: number | null; pct: number | null } | null {
  const count = latest.find((v) => v.metric === 'conntrack.count' && v.label === '')?.value
  if (count === undefined) return null
  const max = latest.find((v) => v.metric === 'conntrack.max' && v.label === '')?.value ?? null
  return { count, max, pct: max !== null && max > 0 ? Math.min((count / max) * 100, 100) : null }
}

export function formatMs(v: number): string {
  return `${formatNumber(v, v < 10 ? 1 : 0)} ms`
}
