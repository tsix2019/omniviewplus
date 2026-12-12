import { describe, expect, it } from 'vitest'
import { deepTabState, type DeviceCaps, type LatestValue } from './capabilities'
import { conntrackUsage, formatMs, hasRouterMetrics, splitLabel, wanRows, wifiRows, wifiTotal } from './router'

const v = (metric: string, label: string, value: number): LatestValue => ({ metric, label, ts: 1, value })

const latest: LatestValue[] = [
  v('cpu.usage', '', 12),
  v('wan.up', 'wanb', 0),
  v('wan.up', 'wan', 1),
  v('wan.up', 'wan6', 1),
  v('wan.mwan3_online', 'wan', 1),
  v('wan.mwan3_online', 'wanb', 0),
  v('wan.latency_ms', 'wan:223.5.5.5', 8.4),
  v('wan.loss_pct', 'wan:223.5.5.5', 0),
  v('wan.loss_pct', 'wan:1.1.1.1', 100),
  v('wan.latency_ms', 'wan6:2400:3200::1', 21),
  v('wan.loss_pct', 'wan6:2400:3200::1', 33.3),
  v('wan.loss_pct', 'ghost:9.9.9.9', 5),
  v('conntrack.count', '', 345),
  v('conntrack.max', '', 16384),
  v('wifi.clients', 'radio1:Guest', 0),
  v('wifi.clients', 'radio0:OpenWrt', 2),
  v('wifi.clients', 'radio1:OpenWrt_5G', 1),
  v('dhcp.leases', '', 3),
]

describe('router model', () => {
  it('detects router metrics', () => {
    expect(hasRouterMetrics(latest)).toBe(true)
    expect(hasRouterMetrics([v('cpu.usage', '', 1), v('net.rx_bps', 'eth0', 1)])).toBe(false)
    expect(hasRouterMetrics([v('dhcp.leases', '', 0)])).toBe(true)
  })

  it('splits labels at the first colon only', () => {
    expect(splitLabel('wan6:2400:3200::1')).toEqual(['wan6', '2400:3200::1'])
    expect(splitLabel('radio0:My:SSID')).toEqual(['radio0', 'My:SSID'])
    expect(splitLabel('plain')).toEqual(['plain', ''])
  })

  it('groups WAN state, mwan3 and ping results per interface', () => {
    expect(wanRows(latest)).toEqual([
      {
        iface: 'wan', up: true, mwan3Online: true,
        targets: [
          { target: '1.1.1.1', latencyMs: null, lossPct: 100 },
          { target: '223.5.5.5', latencyMs: 8.4, lossPct: 0 },
        ],
      },
      { iface: 'wan6', up: true, mwan3Online: null, targets: [{ target: '2400:3200::1', latencyMs: 21, lossPct: 33.3 }] },
      { iface: 'wanb', up: false, mwan3Online: false, targets: [] },
    ])
  })

  it('lists Wi-Fi networks and the total', () => {
    const rows = wifiRows(latest)
    expect(rows).toEqual([
      { radio: 'radio0', ssid: 'OpenWrt', clients: 2 },
      { radio: 'radio1', ssid: 'Guest', clients: 0 },
      { radio: 'radio1', ssid: 'OpenWrt_5G', clients: 1 },
    ])
    expect(wifiTotal(rows)).toBe(3)
  })

  it('computes conntrack usage', () => {
    const c = conntrackUsage(latest)
    expect(c?.count).toBe(345)
    expect(c?.max).toBe(16384)
    expect(c?.pct).toBeCloseTo(2.1057, 3)
    expect(conntrackUsage([v('conntrack.count', '', 5)])).toEqual({ count: 5, max: null, pct: null })
    expect(conntrackUsage([])).toBeNull()
  })

  it('formats latency', () => {
    expect(formatMs(8.4)).toBe('8.4 ms')
    expect(formatMs(41.6)).toBe('42 ms')
  })

  it('shows the router tab only as ok when router metrics exist', () => {
    const d: DeviceCaps = { capabilities: [], unsupported: [], agent_version: '0.5.0' }
    expect(deepTabState('router', d, latest)).toBe('ok')
    expect(deepTabState('router', d, [v('cpu.usage', '', 1)])).toBe('no_data')
  })
})
