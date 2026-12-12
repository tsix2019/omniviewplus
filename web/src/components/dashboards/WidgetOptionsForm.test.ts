import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import type { DashboardWidget } from '@/models/dashboards'
import { apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import WidgetOptionsForm from './WidgetOptionsForm.vue'

const chart = { id: 'w1', x: 0, y: 0, w: 6, h: 4, type: 'chart', title: '', options: { devices: [], metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' } } as DashboardWidget
const stat = { id: 'w2', x: 0, y: 0, w: 3, h: 2, type: 'stat', title: '', options: { device: 0, metric: 'cpu.usage', label: '' } } as DashboardWidget

describe('WidgetOptionsForm', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockResolvedValue({ summary: {}, groups: [], devices: [{ id: 1, name: 'web-1', group: '' }, { id: 2, name: 'nas', group: '' }] })
  })

  it('edits a copy of a chart widget and emits it', async () => {
    const w = mount(WidgetOptionsForm, { props: { open: true, widget: chart, cols: 12 }, ...mountOptions() })
    await flushPromises()
    await w.find('[data-field="title"]').setValue('Memory')
    await w.find('[data-device="1"]').setValue(true)
    await w.find('[data-device="2"]').setValue(true)
    await w.find('[data-field="metric"]').setValue('mem.usage')
    await w.find('[data-field="stat"]').setValue('max')
    await w.find('[data-action="save"]').trigger('click')
    const saved = w.emitted('save')?.[0][0] as DashboardWidget
    expect(saved).toMatchObject({ id: 'w1', title: 'Memory', options: { devices: [1, 2], metric: 'mem.usage', label: '', range: '24h', stat: 'max' } })
    expect((chart.options as { devices: number[] }).devices).toEqual([])
    expect(w.emitted('update:open')?.at(-1)).toEqual([false])
  })

  it('stops offering devices at the cap of 20 instead of dropping one', async () => {
    const devices = Array.from({ length: 21 }, (_, i) => ({ id: i + 1, name: `d${i + 1}`, group: '' }))
    vi.mocked(apiFetch).mockResolvedValue({ summary: {}, groups: [], devices })
    const full = { ...chart, options: { ...chart.options, devices: devices.slice(0, 20).map((d) => d.id) } } as DashboardWidget
    const w = mount(WidgetOptionsForm, { props: { open: true, widget: full, cols: 12 }, ...mountOptions() })
    await flushPromises()
    const box = (id: number) => w.find(`[data-device="${id}"]`).element as HTMLInputElement
    expect(box(21).disabled).toBe(true)
    expect(box(1).disabled).toBe(false)
    await w.find('[data-device="1"]').setValue(false)
    expect(box(21).disabled).toBe(false)
    await w.find('[data-device="21"]').setValue(true)
    expect(box(1).disabled).toBe(true)
    await w.find('[data-action="save"]').trigger('click')
    const saved = (w.emitted('save')?.[0][0] as DashboardWidget).options as { devices: number[] }
    expect(saved.devices).toHaveLength(20)
    expect(saved.devices).toContain(21)
    expect(saved.devices).not.toContain(1)
  })

  it('refuses a stat widget without a device', async () => {
    const w = mount(WidgetOptionsForm, { props: { open: true, widget: stat, cols: 12 }, ...mountOptions() })
    await flushPromises()
    await w.find('[data-action="save"]').trigger('click')
    expect(w.text()).toContain('Choose a device.')
    expect(w.emitted('save')).toBeUndefined()
  })

  it('keeps devices that no longer exist visible, so they can be removed', async () => {
    const stale = { ...chart, options: { ...chart.options, devices: [9, 1] } } as DashboardWidget
    const w = mount(WidgetOptionsForm, { props: { open: true, widget: stale, cols: 12 }, ...mountOptions() })
    await flushPromises()
    const box = w.find('[data-device="9"]')
    expect((box.element as HTMLInputElement).checked).toBe(true)
    expect(box.element.closest('label')?.textContent).toContain('#9 (deleted)')
    await box.setValue(false)
    await w.find('[data-action="save"]').trigger('click')
    expect((w.emitted('save')?.[0][0] as DashboardWidget).options).toMatchObject({ devices: [1] })
  })

  it('shows the stale device of a stat widget as selected', async () => {
    const stale = { ...stat, options: { device: 9, metric: 'cpu.usage', label: '' } } as DashboardWidget
    const w = mount(WidgetOptionsForm, { props: { open: true, widget: stale, cols: 12 }, ...mountOptions() })
    await flushPromises()
    const select = w.find('[data-field="device"]').element as HTMLSelectElement
    expect(select.value).toBe('9')
    expect(select.selectedOptions[0]?.textContent).toContain('#9 (deleted)')
  })

  it('edits the options of the other widget types', async () => {
    const alerts = { id: 'w3', x: 0, y: 0, w: 6, h: 4, type: 'alert_list', title: '', options: { state: 'firing', limit: 10 } } as DashboardWidget
    const w = mount(WidgetOptionsForm, { props: { open: true, widget: alerts, cols: 12 }, ...mountOptions() })
    await flushPromises()
    await w.find('[data-field="state"]').setValue('all')
    await w.find('[data-field="limit"]').setValue('51')
    await w.find('[data-action="save"]').trigger('click')
    expect(w.text()).toContain('Show between 1 and 50 alerts.')
    await w.find('[data-field="limit"]').setValue('20')
    await w.find('[data-action="save"]').trigger('click')
    expect((w.emitted('save')?.[0][0] as DashboardWidget).options).toEqual({ state: 'all', limit: 20 })
  })
})
