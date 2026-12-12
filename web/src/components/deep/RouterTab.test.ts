import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { mountOptions } from '@/test/mount'
import type { Device, LatestValue } from '@/models/capabilities'
import RouterTab from './RouterTab.vue'

const device = { id: 9, capabilities: [], unsupported: [], agent_version: '0.5.0' } as unknown as Device
const v = (metric: string, label: string, value: number): LatestValue => ({ metric, label, ts: 1, value })

function mountTab(latest: LatestValue[]) {
  const options = mountOptions()
  return mount(RouterTab, {
    props: { device, latest },
    global: { ...options.global, stubs: { ...options.global.stubs, MetricPanel: true } },
  })
}

describe('RouterTab', () => {
  it('shows WAN state, ping results, connections, leases and Wi-Fi clients', () => {
    const w = mountTab([
      v('wan.up', 'wan', 1),
      v('wan.up', 'wanb', 0),
      v('wan.mwan3_online', 'wan', 1),
      v('wan.latency_ms', 'wan:223.5.5.5', 8.4),
      v('wan.loss_pct', 'wan:223.5.5.5', 0),
      v('conntrack.count', '', 345),
      v('conntrack.max', '', 16384),
      v('wifi.clients', 'radio0:OpenWrt', 2),
      v('wifi.clients', 'radio1:Guest', 0),
      v('dhcp.leases', '', 3),
    ])
    const text = w.text()
    for (const want of ['wanb', 'Up', 'Down', 'Online', '223.5.5.5', '8.4 ms', '345 / 16384 (2.1%)', 'OpenWrt', 'Guest']) {
      expect(text).toContain(want)
    }
    const panels = w.findAllComponents({ name: 'MetricPanel' })
    expect(panels.map((p) => p.props('metric'))).toEqual(['wan.latency_ms', 'wan.loss_pct', 'conntrack.count', 'wifi.clients'])
    expect(panels[0].props('deviceId')).toBe(9)
    expect(panels[0].props('unit')).toBe('ms')
    expect(panels.map((p) => p.props('title'))).toEqual(['WAN latency', 'WAN packet loss', 'Connections', 'Wi-Fi clients'])
    expect(w.findAll('table').map((tb) => tb.attributes('aria-label'))).toEqual(['WAN interfaces', 'Wireless networks and clients'])
  })

  it('shows connections without a maximum and missing counts as a dash', () => {
    const w = mountTab([v('conntrack.count', '', 12.6)])
    const values = w.findAll('.p2-tile__value').map((x) => x.text())
    expect(values).toEqual(['13', '—', '—'])
  })

  it('explains what is missing', () => {
    const w = mountTab([v('dhcp.leases', '', 0)])
    expect(w.text()).toContain('No WAN interface reported.')
    expect(w.text()).toContain('No wireless network reported.')
    expect(w.findAllComponents({ name: 'MetricPanel' }).map((p) => p.props('metric'))).toEqual(['wan.latency_ms', 'wan.loss_pct'])
  })

  it('renders interface names and SSIDs as plain text', () => {
    const w = mountTab([v('wan.up', '<b>wan</b>', 1), v('wifi.clients', 'radio0:<img src=x>', 1)])
    expect(w.find('b').exists()).toBe(false)
    expect(w.find('img').exists()).toBe(false)
    expect(w.text()).toContain('<b>wan</b>')
    expect(w.text()).toContain('<img src=x>')
  })
})
