import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/api/sse', () => ({ openStream: vi.fn(() => vi.fn()) }))
vi.mock('./tabs', async () => {
  const { defineComponent, h } = await import('vue')
  const { hasRouterMetrics } = await import('@/models/router')
  const stub = (text: string) => defineComponent({ props: ['device', 'latest'], setup: () => () => h('div', { class: 'tab-body' }, text) })
  return {
    // Same shape as the real registry: the router entry is appended last.
    DEEP_TAB_COMPONENTS: [
      { key: 'sensors', component: stub('SENSORS') },
      { key: 'router', component: stub('ROUTER'), visible: hasRouterMetrics },
    ],
  }
})

import { mountOptions } from '@/test/mount'
import type { Device } from '@/models/capabilities'
import DeviceDeepSection from './DeviceDeepSection.vue'

const device = { id: 7, capabilities: ['snapshot.services'], unsupported: [], agent_version: '0.5.0' } as unknown as Device

describe('DeviceDeepSection with the router tab', () => {
  it('hides the router tab without router metrics', () => {
    const w = mount(DeviceDeepSection, { props: { device, latest: [{ metric: 'temp.celsius', label: 'cpu', ts: 1, value: 40 }] }, ...mountOptions() })
    const tabs = w.findAll('[role="tab"]')
    expect(tabs.map((t) => t.text())).toEqual(['Sensors'])
    expect(tabs[0]!.attributes('aria-selected')).toBe('true')
    expect(w.find('.tab-body').text()).toBe('SENSORS')
  })

  it('lists the router tab after the others when router metrics exist', async () => {
    const w = mount(DeviceDeepSection, { props: { device, latest: [{ metric: 'wan.up', label: 'wan', ts: 1, value: 1 }] }, ...mountOptions() })
    const tabs = w.findAll('[role="tab"]')
    expect(tabs.map((t) => t.text())).toEqual(['Sensors', 'Router'])
    await tabs[1]!.trigger('click')
    expect(w.find('.tab-body').text()).toBe('ROUTER')
  })
})
