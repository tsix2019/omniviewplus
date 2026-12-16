import { beforeEach, describe, expect, it, vi, type Mock } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/client')>()),
  apiFetch: vi.fn(),
}))

import { apiFetch } from '@/api/client'
import { CAP, DEEP_TABS, deepTabState, type DeviceCaps } from './capabilities'
import {
  clientName,
  clientsTabVisible,
  fetchClientHistory,
  fetchClients,
  historySeries,
  loadClientSettings,
  saveClientSettings,
  type ClientItem,
} from './clients'

const item = (over: Partial<ClientItem>): ClientItem => ({
  key: 'a4:83:e7:12:34:56', mac: 'a4:83:e7:12:34:56', ip: '', hostname: '',
  rx_bps: null, tx_bps: null, rx_total: 0, tx_total: 0, last_seen: 0, active: false, ...over,
})

describe('clients model', () => {
  beforeEach(() => (apiFetch as Mock).mockReset().mockResolvedValue({}))

  it('builds the request paths', async () => {
    await fetchClients(5)
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/devices/5/clients')
    await fetchClientHistory(5, 'm-0011223344556677', '1h', 10_000_000)
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/devices/5/clients/history?key=m-0011223344556677&from=6400000&to=10000000')
    await saveClientSettings(true)
    expect(apiFetch).toHaveBeenLastCalledWith('PUT', '/api/v1/system/clients', { mask_mac: true })
    await loadClientSettings()
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/system/clients')
  })

  it('encodes a MAC address used as the history key', async () => {
    await fetchClientHistory(5, 'a4:83:e7:12:34:56', '24h', 100_000_000)
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/devices/5/clients/history?key=a4%3A83%3Ae7%3A12%3A34%3A56&from=13600000&to=100000000')
  })

  it('shows the tab only to operators on devices that report client data', () => {
    expect(clientsTabVisible({ capabilities: ['snapshot.clients'] }, true)).toBe(true)
    expect(clientsTabVisible({ capabilities: ['snapshot.clients'] }, false)).toBe(false)
    expect(clientsTabVisible({ capabilities: ['snapshot.services'] }, true)).toBe(false)
    expect(clientsTabVisible({ capabilities: [] }, true)).toBe(false)
  })

  it('names a client by host name, then IP, then MAC', () => {
    expect(clientName(item({ hostname: 'alice-iphone', ip: '192.168.1.23' }))).toBe('alice-iphone')
    expect(clientName(item({ ip: '192.168.1.23' }))).toBe('192.168.1.23')
    expect(clientName(item({ mac: 'a4:83:e7:**:**:**' }))).toBe('a4:83:e7:**:**:**')
  })

  it('turns a history into two chart series', () => {
    const s = historySeries({ key: 'k', from: 0, to: 2, rx: [{ ts: 1, avg: 10, max: 12 }], tx: [{ ts: 1, avg: 3, max: 4 }] }, 'Download', 'Upload')
    expect(s).toEqual([
      { name: 'Download', points: [[1, 10]] },
      { name: 'Upload', points: [[1, 3]] },
    ])
  })
})

describe('clients tab state', () => {
  const device = (over: Partial<DeviceCaps>): DeviceCaps => ({ capabilities: [], unsupported: [], agent_version: '0.7.0', ...over })

  it('is the last deep tab and has a capability string', () => {
    expect(DEEP_TABS[DEEP_TABS.length - 1]).toBe('clients')
    expect(CAP.snapshotClients).toBe('snapshot.clients')
  })

  it('lets the tab explain itself for connected agents, with or without the capability', () => {
    expect(deepTabState('clients', device({ capabilities: [CAP.snapshotClients] }), [])).toBe('ok')
    expect(deepTabState('clients', device({}), [])).toBe('ok')
    expect(deepTabState('clients', device({ agent_version: '' }), [])).toBe('no_data')
  })
})
