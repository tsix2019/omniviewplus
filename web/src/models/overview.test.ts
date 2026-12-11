import { describe, expect, it } from 'vitest'
import type { DeviceSummary, Overview } from '@/api/types'
import { applyStatusEvent, applySummaryEvent, filterDevices, matchesQuery, recount, sortDevices } from './overview'

function dev(over: Partial<DeviceSummary>): DeviceSummary {
  return {
    id: 1, name: 'nas', group: '', note: '', hostname: 'nas.lan', os: 'linux', arch: 'amd64', platform: 'debian', agent_version: '0.1.0',
    last_ip: '192.168.1.10', last_seen: 1000, online: true, status: 'online', cpu: 10, mem: 20, disk_max: 30, rx_bps: 1, tx_bps: 2,
    uptime: 100, probes_total: 0, probes_failing: 0, alerts_firing: 0, ...over,
  }
}

const list = [
  dev({ id: 1, name: 'nas', group: 'home', cpu: 50 }),
  dev({ id: 2, name: 'router', group: 'home', hostname: 'openwrt', last_ip: '192.168.1.1', cpu: null, online: false, status: 'offline' }),
  dev({ id: 3, name: 'web-1', group: 'cloud', hostname: 'vps', last_ip: '203.0.113.5', cpu: 5, status: 'never', online: false, last_seen: 0 }),
]

describe('filtering', () => {
  it('matches name, hostname and ip, every word must match', () => {
    expect(matchesQuery(list[1]!, 'OPENWRT')).toBe(true)
    expect(matchesQuery(list[2]!, '203.0.113')).toBe(true)
    expect(matchesQuery(list[0]!, 'nas 192.168')).toBe(true)
    expect(matchesQuery(list[0]!, 'nas cloud')).toBe(false)
    expect(matchesQuery(list[0]!, '  ')).toBe(true)
  })

  it('filters by group and status', () => {
    expect(filterDevices(list, { query: '', group: 'home', status: 'all' }).map((d) => d.id)).toEqual([1, 2])
    expect(filterDevices(list, { query: '', group: '', status: 'never' }).map((d) => d.id)).toEqual([3])
  })
})

describe('sorting', () => {
  it('puts missing values last and breaks ties by name', () => {
    expect(sortDevices(list, { key: 'cpu', dir: 'desc' }).map((d) => d.id)).toEqual([1, 3, 2])
    expect(sortDevices(list, { key: 'cpu', dir: 'asc' }).map((d) => d.id)).toEqual([3, 1, 2])
    expect(sortDevices(list, { key: 'status', dir: 'asc' }).map((d) => d.status)).toEqual(['online', 'offline', 'never'])
    expect(sortDevices(list, { key: 'name', dir: 'desc' }).map((d) => d.name)).toEqual(['web-1', 'router', 'nas'])
  })
})

describe('live events', () => {
  const ov: Overview = {
    summary: { total: 3, online: 1, offline: 1, never_connected: 1, firing_alerts: 2, failing_probes: 1 },
    groups: ['cloud', 'home'],
    devices: list,
  }

  it('applies status changes and recounts', () => {
    const next = applyStatusEvent(ov, { id: 1, online: false, last_seen: 2000 })!
    expect(next.devices[0]).toMatchObject({ online: false, status: 'offline', last_seen: 2000, cpu: null, mem: null })
    expect(next.summary).toEqual({ total: 3, online: 0, offline: 2, never_connected: 1, firing_alerts: 2, failing_probes: 1 })
    const back = applyStatusEvent(next, { id: 3, online: true, last_seen: 3000 })!
    expect(back.devices[2]).toMatchObject({ online: true, status: 'online' })
    expect(recount(back)).toMatchObject({ online: 1, offline: 2, never_connected: 0 })
    expect(applyStatusEvent(ov, { id: 99, online: true, last_seen: 1 })).toBeNull()
  })

  it('applies summaries without touching the counts', () => {
    const next = applySummaryEvent(ov, { id: 1, cpu: 99, mem: 1, disk_max: 2, rx_bps: 3, tx_bps: 4 })!
    expect(next.devices[0]).toMatchObject({ cpu: 99, mem: 1, disk_max: 2, rx_bps: 3, tx_bps: 4 })
    expect(next.summary).toBe(ov.summary)
    expect(applySummaryEvent(ov, { id: 42, cpu: 1, mem: 1, disk_max: 1, rx_bps: 1, tx_bps: 1 })).toBeNull()
  })
})
