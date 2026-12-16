import { apiFetch } from '@/api/client'
import { withQuery } from '@/api/query'
import type { Schemas } from '@/api/types'
import type { ChartSeries } from '@/charts/options'
import { CAP, hasCap, type Device } from '@/models/capabilities'
import { rangeWindow, type RangeKey } from '@/models/metrics'

// Per-client router traffic (hub/clients). Every call needs the operator
// role (the settings need admin); the hub answers 403 to viewers and to
// read-only API tokens, and records each view in the audit log.

export type ClientItem = Schemas['ClientItem']
export type ClientList = Schemas['ClientList']
export type ClientHistory = Schemas['ClientHistory']
export type ClientSettings = Schemas['ClientSettings']

// The agent reads nlbwmon once a minute, so polling faster shows nothing new.
export const CLIENTS_REFRESH_MS = 60_000

// clientsTabVisible: the agent declares snapshot.clients only while the
// feature is on and nlbwmon works; the data is for operators and above.
export function clientsTabVisible(device: Pick<Device, 'capabilities'>, canOperate: boolean): boolean {
  return canOperate && hasCap(device, CAP.snapshotClients)
}

export function fetchClients(deviceId: number): Promise<ClientList> {
  return apiFetch<ClientList>('GET', `/api/v1/devices/${deviceId}/clients`)
}

// fetchClientHistory: key is an item's key, a MAC or an opaque "m-…" value
// while masking is on; withQuery encodes it.
export function fetchClientHistory(deviceId: number, key: string, range: RangeKey, now = Date.now()): Promise<ClientHistory> {
  const { from, to } = rangeWindow(range, now)
  return apiFetch<ClientHistory>('GET', withQuery(`/api/v1/devices/${deviceId}/clients/history`, { key, from, to }))
}

export function loadClientSettings(): Promise<ClientSettings> {
  return apiFetch<ClientSettings>('GET', '/api/v1/system/clients')
}

export function saveClientSettings(maskMac: boolean): Promise<ClientSettings> {
  return apiFetch<ClientSettings>('PUT', '/api/v1/system/clients', { mask_mac: maskMac })
}

export function clientName(c: ClientItem): string {
  return c.hostname || c.ip || c.mac
}

export function historySeries(h: ClientHistory, rxName: string, txName: string): ChartSeries[] {
  return [
    { name: rxName, points: h.rx.map((p): [number, number] => [p.ts, p.avg]) },
    { name: txName, points: h.tx.map((p): [number, number] => [p.ts, p.avg]) },
  ]
}
