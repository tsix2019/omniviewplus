import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { GIB, type TrafficPlan } from '@/models/traffic'
import { ApiError, apiFetch } from '@/api/client'
import { translate } from '@/i18n'
import { mountOptions } from '@/test/mount'
import TrafficPlanDialog from './TrafficPlanDialog.vue'

const stored: TrafficPlan = {
  iface: 'eth0', cycle_kind: 'manual', cycle_day: 1, cycle_days: 30, anchor_at: new Date(2026, 10, 3, 14, 37).getTime(),
  tz: 'UTC', quota_bytes: 1_000_000_000, direction: 'both', price: '', updated_at: 1, expires_at: new Date(2027, 5, 30, 9, 15).getTime(),
}

function putBody(): Record<string, unknown> | undefined {
  return vi.mocked(apiFetch).mock.calls.find((c) => c[0] === 'PUT')?.[2] as Record<string, unknown> | undefined
}

describe('TrafficPlanDialog', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (_m, path) => (path.includes('/history') ? { items: [], next_cursor: null } : { configured: true }))
  })

  it('sends the plan and emits saved', async () => {
    const w = mount(TrafficPlanDialog, { props: { open: true, deviceId: 7, plan: null, ifaces: ['eth0'] }, ...mountOptions() })
    await w.find('[data-field="cycleKind"]').setValue('days')
    await w.find('[data-field="cycleDays"]').setValue('28')
    await w.find('[data-field="quota"]').setValue('500')
    await w.find('[data-field="iface"]').setValue('eth0')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    const put = vi.mocked(apiFetch).mock.calls.find((c) => c[0] === 'PUT')
    expect(put?.[1]).toBe('/api/v1/devices/7/traffic')
    expect(put?.[2]).toMatchObject({ iface: 'eth0', cycle_kind: 'days', cycle_days: 28, quota_bytes: 500 * GIB })
    expect(w.emitted('saved')).toHaveLength(1)
    expect(w.emitted('update:open')?.at(-1)).toEqual([false])
  })

  it('shows validation errors and sends nothing', async () => {
    const w = mount(TrafficPlanDialog, { props: { open: true, deviceId: 7, plan: null, ifaces: [] }, ...mountOptions() })
    await w.find('[data-field="cycleDay"]').setValue('0')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('The start day must be between 1 and 31.')
    expect(apiFetch).not.toHaveBeenCalled()
  })

  it('counts the price note in bytes and has no character limit on the field', async () => {
    const w = mount(TrafficPlanDialog, { props: { open: true, deviceId: 7, plan: null, ifaces: [] }, ...mountOptions() })
    expect(w.find('[data-field="price"]').attributes('maxlength')).toBeUndefined()
    await w.find('[data-field="price"]').setValue('€'.repeat(22))
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('The price note can be at most 64 bytes (UTF-8).')
    expect(apiFetch).not.toHaveBeenCalled()
  })

  it('saves an unchanged plan without moving its anchor, expiry or quota', async () => {
    const w = mount(TrafficPlanDialog, { props: { open: true, deviceId: 7, plan: stored, ifaces: [] }, ...mountOptions() })
    expect((w.find('[data-field="anchor"]').element as HTMLInputElement).value).toBe('2026-11-03')
    expect(w.text()).toContain('Leave empty to keep the current start.')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    const body = putBody()
    expect(body).not.toHaveProperty('anchor_at')
    expect(body).toMatchObject({ cycle_kind: 'manual', quota_bytes: 1_000_000_000, expires_at: stored.expires_at })
  })

  it('says when the cycle starts now', async () => {
    const w = mount(TrafficPlanDialog, { props: { open: true, deviceId: 7, plan: stored, ifaces: [] }, ...mountOptions() })
    await w.find('[data-field="cycleKind"]').setValue('days')
    expect(w.text()).toContain('With another cycle kind the cycle starts now, unless you pick a different date.')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(putBody()).not.toHaveProperty('anchor_at')
    const fresh = mount(TrafficPlanDialog, { props: { open: true, deviceId: 8, plan: null, ifaces: [] }, ...mountOptions() })
    await fresh.find('[data-field="cycleKind"]').setValue('manual')
    expect(fresh.text()).toContain('Leave empty to start the cycle now.')
  })

  it('shows the hub refusal and stays open', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(400, 'bad_request', 'tz must be an IANA time zone name'))
    const w = mount(TrafficPlanDialog, { props: { open: true, deviceId: 7, plan: null, ifaces: [] }, ...mountOptions() })
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain(translate('errors.bad_request_detail', { detail: 'tz must be an IANA time zone name' }))
    expect(w.emitted('saved')).toBeUndefined()
  })

  it('shows a coded refusal in the local language, not the hub text', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(403, 'forbidden', 'raw english refusal'))
    const w = mount(TrafficPlanDialog, { props: { open: true, deviceId: 7, plan: null, ifaces: [] }, ...mountOptions() })
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(w.text()).toContain(translate('errors.forbidden'))
    expect(w.text()).not.toContain('raw english refusal')
  })
})
