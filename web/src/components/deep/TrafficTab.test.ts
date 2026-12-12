import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))
vi.mock('@/components/toast', () => ({ pushToast: vi.fn() }))

import { ApiError, apiFetch } from '@/api/client'
import { translate } from '@/i18n'
import type { Role } from '@/api/types'
import { pushToast } from '@/components/toast'
import { confirmAction } from '@/composables/useConfirm'
import type { Device } from '@/models/capabilities'
import { GIB } from '@/models/traffic'
import { mountOptions } from '@/test/mount'
import { signInAs } from '@/test/session'
import TrafficTab from './TrafficTab.vue'

const device = { id: 7, name: 'vps', capabilities: [], unsupported: [], agent_version: '0.1.0' } as unknown as Device

function configured(kind: 'monthly' | 'manual', used = 50 * GIB) {
  return {
    configured: true,
    plan: {
      iface: '', cycle_kind: kind, cycle_day: 1, cycle_days: 30, anchor_at: 0, tz: 'UTC', quota_bytes: 100 * GIB,
      direction: 'both', price: '$5/mo', updated_at: 1, expires_at: Date.UTC(2027, 5, 1),
    },
    usage: {
      cycle_start: Date.UTC(2027, 0, 1), cycle_end: Date.UTC(2027, 1, 1), rx_bytes: 30 * GIB, tx_bytes: 20 * GIB,
      adj_rx_bytes: 0, adj_tx_bytes: 0, used_bytes: used, quota_pct: 50, days_left: 12.5,
    },
  }
}

function serve(status: unknown) {
  vi.mocked(apiFetch).mockImplementation(async (method, path) => {
    if (path.includes('/history')) return { items: [{ cycle_start: Date.UTC(2027, 0, 1), rx_bytes: 0, tx_bytes: 0, adj_rx_bytes: 0, adj_tx_bytes: 0, used_bytes: 50 * GIB }], next_cursor: null }
    if (method === 'GET') return status
    return status
  })
}

async function mountTab(role: Role = 'operator') {
  const options = mountOptions()
  signInAs(role)
  const w = mount(TrafficTab, {
    props: { device, latest: [{ metric: 'net.rx_total', label: 'eth0', ts: 1, value: 1 }] },
    global: { ...options.global, stubs: { ...options.global.stubs, BaseChart: true, TrafficPlanDialog: true } },
  })
  await flushPromises()
  return w
}

describe('TrafficTab', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
  })

  it('offers to set up a plan when there is none', async () => {
    serve({ configured: false })
    const w = await mountTab()
    expect(w.text()).toContain('This device has no traffic plan yet.')
    expect(w.find('[data-action="setup"]').exists()).toBe(true)
  })

  it('shows the usage of the current cycle and the history', async () => {
    serve(configured('monthly'))
    const w = await mountTab()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/devices/7/traffic')
    const text = w.text()
    expect(text).toContain('50.0 GiB')
    expect(text).toContain('100.0 GiB')
    expect(text).toContain('50.0%')
    expect(text).toContain('$5/mo')
    expect(text).toContain('The rightmost bar is the current cycle')
    expect(w.findAllComponents({ name: 'BaseChart' })).toHaveLength(2)
    expect(w.find('[data-action="reset"]').exists()).toBe(false)
  })

  it('passes the interfaces the device reported to the plan form', async () => {
    serve(configured('monthly'))
    const w = await mountTab()
    expect(w.findComponent({ name: 'TrafficPlanDialog' }).props('ifaces')).toEqual(['eth0'])
  })

  it('calibrates with the value in GiB', async () => {
    serve(configured('monthly'))
    const w = await mountTab()
    await w.find('[data-action="calibrate"]').trigger('click')
    await w.find('[data-field="calibrate"]').setValue('60')
    await w.find('[data-action="calibrate-save"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/devices/7/traffic/calibrate', { used_bytes: 60 * GIB })
  })

  it('sends the exact usage when the calibration value is left as filled in', async () => {
    serve(configured('monthly', 1_000_000_000))
    const w = await mountTab()
    await w.find('[data-action="calibrate"]').trigger('click')
    expect((w.find('[data-field="calibrate"]').element as HTMLInputElement).value).toBe('0.93')
    await w.find('[data-action="calibrate-save"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/devices/7/traffic/calibrate', { used_bytes: 1_000_000_000 })
  })

  it('refuses an empty calibration value', async () => {
    serve(configured('monthly'))
    const w = await mountTab()
    await w.find('[data-action="calibrate"]').trigger('click')
    await w.find('[data-field="calibrate"]').setValue('')
    await w.find('[data-action="calibrate-save"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Enter a number of GiB between 0 and 8388608.')
    expect(vi.mocked(apiFetch).mock.calls.some((c) => c[0] === 'POST')).toBe(false)
  })

  it('resets a manual plan after confirmation', async () => {
    vi.mocked(confirmAction).mockResolvedValue(true)
    serve(configured('manual'))
    const w = await mountTab()
    await w.find('[data-action="reset"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/devices/7/traffic/reset')
  })

  it('reports a refused reset', async () => {
    vi.mocked(confirmAction).mockResolvedValue(true)
    serve(configured('manual'))
    const w = await mountTab()
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(403, 'forbidden', 'raw english refusal'))
    await w.find('[data-action="reset"]').trigger('click')
    await flushPromises()
    expect(pushToast).toHaveBeenCalledWith({ kind: 'error', message: translate('errors.forbidden') })
  })

  it('deletes the plan only after confirmation', async () => {
    vi.mocked(confirmAction).mockResolvedValue(false)
    serve(configured('monthly'))
    const w = await mountTab()
    await w.find('[data-action="delete"]').trigger('click')
    await flushPromises()
    expect(vi.mocked(apiFetch).mock.calls.some((c) => c[0] === 'DELETE')).toBe(false)
    vi.mocked(confirmAction).mockResolvedValue(true)
    await w.find('[data-action="delete"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/devices/7/traffic')
    expect(w.text()).toContain('This device has no traffic plan yet.')
  })

  it('is read-only for a viewer', async () => {
    serve(configured('manual'))
    const w = await mountTab('viewer')
    expect(w.find('[data-action]').exists()).toBe(false)
  })
})
