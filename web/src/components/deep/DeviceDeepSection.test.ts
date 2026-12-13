import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/api/sse', () => ({ openStream: vi.fn(() => vi.fn()) }))
vi.mock('./tabs', async () => {
  const { defineComponent, h } = await import('vue')
  const stub = (text: string) => defineComponent({ props: ['device', 'latest'], setup: () => () => h('div', { class: 'tab-body' }, text) })
  return {
    DEEP_TAB_COMPONENTS: [
      { key: 'sensors', component: stub('SENSORS') },
      { key: 'containers', component: stub('CONTAINERS') },
      // Listed only when a gpu.* value exists.
      { key: 'gpu', component: stub('GPU'), visible: (latest: Array<{ metric: string }>) => latest.some((v) => v.metric.startsWith('gpu.')) },
      // Listed only for a device that reports the capability (looks at the device, not latest).
      {
        key: 'services',
        component: stub('SERVICES'),
        visible: (_latest: unknown[], dev: { capabilities: string[] }) => dev.capabilities.includes('snapshot.services'),
      },
    ],
  }
})

import { apiFetch } from '@/api/client'
import { openStream, type StreamOptions } from '@/api/sse'
import type { Device } from '@/models/capabilities'
import { useSnapshotStore } from '@/stores/snapshots'
import { mountOptions } from '@/test/mount'
import DeviceDeepSection from './DeviceDeepSection.vue'

function device(part: Partial<Device>): Device {
  return { id: 7, capabilities: [], unsupported: [], agent_version: '0.2.0', ...part } as Device
}

describe('DeviceDeepSection', () => {
  beforeEach(() => {
    vi.mocked(openStream).mockClear()
    vi.mocked(apiFetch).mockReset()
  })

  it('tells the user to upgrade a phase 1 agent instead of showing the tab', () => {
    const w = mount(DeviceDeepSection, { props: { device: device({ agent_version: '0.1.0' }), latest: [] }, ...mountOptions() })
    expect(w.find('[data-kind="needs_upgrade"]').exists()).toBe(true)
    expect(w.find('.tab-body').exists()).toBe(false)
  })

  it('renders the active tab and switches with a click and the arrow keys', async () => {
    const w = mount(DeviceDeepSection, {
      props: {
        device: device({ capabilities: ['snapshot.containers'] }),
        latest: [{ metric: 'temp.celsius', label: 'cpu', ts: 1, value: 40 }],
      },
      ...mountOptions(),
    })
    const tabs = w.findAll('[role="tab"]')
    expect(tabs.map((t) => t.text())).toEqual(['Sensors', 'Containers'])
    expect(tabs[0]!.attributes('aria-selected')).toBe('true')
    // Only the selected tab points at a panel: the others' panels are not rendered.
    expect(tabs.map((t) => t.attributes('aria-controls'))).toEqual(['deep-panel-sensors', undefined])
    expect(w.find('.tab-body').text()).toBe('SENSORS')
    await tabs[1]!.trigger('click')
    expect(w.find('.tab-body').text()).toBe('CONTAINERS')
    expect(w.find('[role="tabpanel"]').attributes('aria-labelledby')).toBe('deep-tab-containers')
    await tabs[1]!.trigger('keydown', { key: 'ArrowLeft' })
    expect(w.find('.tab-body').text()).toBe('SENSORS')
  })

  it('names the install option when containers are not available', async () => {
    // A phase 2 agent (it announces a capability) without --enable-docker.
    const w = mount(DeviceDeepSection, { props: { device: device({ capabilities: ['snapshot.services'] }), latest: [] }, ...mountOptions() })
    await w.find('#deep-tab-containers').trigger('click')
    const hint = w.find('[data-kind="unsupported"]')
    expect(hint.exists()).toBe(true)
    expect(hint.text()).toContain('--enable-docker')
  })

  it('leaves containers to the package or the container instead of naming an install option', async () => {
    for (const [installType, text] of [['package', 'package'], ['docker', 'Docker socket']] as const) {
      const w = mount(DeviceDeepSection, {
        props: { device: device({ capabilities: ['snapshot.services'], install_type: installType }), latest: [] },
        ...mountOptions(),
      })
      await w.find('#deep-tab-containers').trigger('click')
      const hint = w.find('[data-kind="unsupported"]')
      expect(hint.text()).toContain(text)
      expect(hint.text()).not.toContain('--enable')
      w.unmount()
    }
  })

  it('lists a tab with visible() only while it returns true', async () => {
    const w = mount(DeviceDeepSection, {
      props: { device: device({}), latest: [{ metric: 'gpu.usage', label: '0:RTX', ts: 1, value: 5 }] },
      ...mountOptions(),
    })
    expect(w.findAll('[role="tab"]').map((t) => t.text())).toEqual(['Sensors', 'Containers', 'GPU'])
    await w.findAll('[role="tab"]')[2]!.trigger('click')
    expect(w.find('[role="tabpanel"]').attributes('aria-labelledby')).toBe('deep-tab-gpu')
    await w.setProps({ latest: [] })
    expect(w.findAll('[role="tab"]').map((t) => t.text())).toEqual(['Sensors', 'Containers'])
    expect(w.find('[role="tabpanel"]').attributes('aria-labelledby')).toBe('deep-tab-sensors')
  })

  it('passes the device to visible() as the second argument', async () => {
    const w = mount(DeviceDeepSection, { props: { device: device({}), latest: [] }, ...mountOptions() })
    expect(w.find('#deep-tab-services').exists()).toBe(false)
    await w.setProps({ device: device({ capabilities: ['snapshot.services'] }) })
    expect(w.find('#deep-tab-services').exists()).toBe(true)
  })

  it('forwards snapshot events of the device stream to the store and unsubscribes', async () => {
    const stop = vi.fn()
    vi.mocked(openStream).mockReturnValue(stop)
    vi.mocked(apiFetch).mockResolvedValue({ kind: 'containers', updated_at: 9, data: { total: 0, truncated: false, containers: [] } })
    const w = mount(DeviceDeepSection, { props: { device: device({}), latest: [] }, ...mountOptions() })
    expect(openStream).toHaveBeenCalledWith(['device:7'], expect.any(Function), { events: ['snapshot'], onPoll: expect.any(Function) })
    const onEvent = vi.mocked(openStream).mock.calls[0]![1]
    onEvent('metrics', { ts: 1, samples: [] })
    expect(apiFetch).not.toHaveBeenCalled()
    // The store only reloads kinds a tab has loaded; the containers tab is one.
    await useSnapshotStore().load(7, 'containers')
    vi.mocked(apiFetch).mockClear()
    onEvent('snapshot', { kind: 'containers', updated_at: 10 })
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/devices/7/snapshots/containers')
    w.unmount()
    expect(stop).toHaveBeenCalledTimes(1)
  })

  it('reloads the loaded snapshots when the stream may have missed events', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ kind: 'containers', updated_at: 9, data: { total: 0, truncated: false, containers: [] } })
    mount(DeviceDeepSection, { props: { device: device({}), latest: [] }, ...mountOptions() })
    const store = useSnapshotStore()
    await store.load(7, 'containers')
    vi.mocked(apiFetch).mockClear()
    const opts = vi.mocked(openStream).mock.calls[0]![2] as StreamOptions
    opts.onPoll!('resync')
    await flushPromises()
    // Only what a tab has loaded; smart, pools and services were never asked for.
    expect(vi.mocked(apiFetch).mock.calls.map((c) => c[1])).toEqual(['/api/v1/devices/7/snapshots/containers'])
  })

  it('forgets the snapshots of the device when the page goes away or shows another device', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ kind: 'containers', updated_at: 9, data: { total: 0, truncated: false, containers: [] } })
    const w = mount(DeviceDeepSection, { props: { device: device({}), latest: [] }, ...mountOptions() })
    const store = useSnapshotStore()
    await store.load(7, 'containers')
    await w.setProps({ device: device({ id: 8 }) })
    expect(store.get(7, 'containers')).toBeUndefined()
    await store.load(8, 'containers')
    w.unmount()
    expect(store.get(8, 'containers')).toBeUndefined()
  })
})
