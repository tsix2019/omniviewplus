import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { mountOptions } from '@/test/mount'
import type { Device } from '@/models/capabilities'
import SensorsTab from './SensorsTab.vue'

const device = { id: 7, capabilities: [], unsupported: [], agent_version: '0.2.0' } as unknown as Device

describe('SensorsTab', () => {
  it('shows current values per sensor and one chart per metric', () => {
    const options = mountOptions()
    const w = mount(SensorsTab, {
      props: {
        device,
        latest: [
          { metric: 'temp.celsius', label: 'coretemp', ts: 1, value: 55.26 },
          { metric: 'fan.rpm', label: 'fan1', ts: 1, value: 1200 },
        ],
      },
      global: { ...options.global, stubs: { ...options.global.stubs, MetricPanel: true } },
    })
    expect(w.text()).toContain('coretemp')
    expect(w.text()).toContain('55.3 °C')
    expect(w.text()).toContain('1200 RPM')
    const panels = w.findAllComponents({ name: 'MetricPanel' })
    expect(panels.map((p) => p.props('metric'))).toEqual(['temp.celsius', 'fan.rpm'])
    expect(panels[0].props('deviceId')).toBe(7)
  })

  it('explains when there are no fans', () => {
    const options = mountOptions()
    const w = mount(SensorsTab, {
      props: { device, latest: [{ metric: 'temp.celsius', label: 'cpu', ts: 1, value: 40 }] },
      global: { ...options.global, stubs: { ...options.global.stubs, MetricPanel: true } },
    })
    expect(w.text()).toContain('No fans reported.')
  })
})
