import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))

import { apiFetch } from '@/api/client'
import type { Role } from '@/api/types'
import { confirmAction } from '@/composables/useConfirm'
import { useOverviewStore } from '@/stores/overview'
import { useProbesStore } from '@/stores/probes'
import { useSettingsStore } from '@/stores/settings'
import { mountOptions } from '@/test/mount'
import { signInAs } from '@/test/session'
import MaintenanceWindows from './MaintenanceWindows.vue'

const base = { starts_at: 0, ends_at: 0, reason: '', created_by: 'admin', created_at: 1, tz: 'UTC', active: false }
const weekly = { ...base, id: 1, scope_type: 'probe', scope_value: '51', recur: 'weekly', weekdays: 17, start_minute: 960, duration_min: 120, tz: 'Asia/Shanghai', reason: 'backup', active: true }
const daily = { ...base, id: 4, scope_type: 'probe', scope_value: '99', recur: 'daily', weekdays: 0, start_minute: 1380, duration_min: 120, reason: '<b>x</b>' }
const oneShot = { ...base, id: 2, scope_type: 'global', scope_value: '', recur: '', weekdays: 0, start_minute: 0, duration_min: 0, ends_at: 9e12 }

// The silences page loads the stores this card reads (one GET of the
// silences for both tables); the tests do the same before looking.
async function mountAs(role: Role = 'operator') {
  const options = mountOptions()
  signInAs(role)
  await Promise.all([useSettingsStore().loadSilences().catch(() => {}), useOverviewStore().ensureLoaded(), useProbesStore().loadAll()])
  const w = mount(MaintenanceWindows, options)
  await flushPromises()
  return w
}

describe('MaintenanceWindows', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (method, path, body) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: ['db'], devices: [{ id: 5, name: 'nas', group: 'db' }] }
      if (path.startsWith('/api/v1/probes')) return { items: [{ id: 51, name: 'website', kind: 'http', runner: 'hub', device_id: null }] }
      if (method === 'POST') return { ...base, id: 3, ...(body as object), active: false }
      if (method === 'DELETE') return undefined
      return { items: [weekly, daily, oneShot], next_cursor: null }
    })
  })

  it('lists only recurring silences with their schedule', async () => {
    const w = await mountAs()
    const rows = w.findAll('tbody tr')
    expect(rows).toHaveLength(2)
    expect(rows[0].text()).toContain('Probe website')
    expect(rows[0].text()).toContain('Mon, Fri')
    expect(rows[0].text()).toContain('16:00–18:00')
    expect(rows[0].text()).toContain('Asia/Shanghai')
    expect(rows[0].text()).toContain('In window')
    expect(rows[0].text()).toContain('Always')
    expect(rows[0].text()).not.toContain('1970')
    expect(rows[1].text()).toContain('Probe #99')
    expect(rows[1].text()).toContain('Every day 23:00–01:00 (next day)')
    expect(rows[1].text()).toContain('Waiting')
  })

  it('renders the reason as plain text', async () => {
    const w = await mountAs()
    expect(w.find('tbody b').exists()).toBe(false)
    expect(w.findAll('tbody tr')[1].text()).toContain('<b>x</b>')
  })

  it('creates a weekly window', async () => {
    const w = await mountAs()
    await w.find('[data-action="add"]').trigger('click')
    await w.find('[data-field="scopeType"]').setValue('group')
    await w.find('[data-field="scopeValue"]').setValue('db')
    await w.find('[data-day="1"]').setValue(true)
    await w.find('[data-field="start"]').setValue('02:30')
    await w.find('[data-field="duration"]').setValue('90')
    await w.find('[data-field="tz"]').setValue('UTC')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/silences', {
      scope_type: 'group', scope_value: 'db', recur: 'weekly', weekdays: 2, start_minute: 150, duration_min: 90,
      tz: 'UTC', starts_at: 0, ends_at: 0, reason: '',
    })
    expect(w.findAll('tbody tr')).toHaveLength(3)
  })

  it('shows the errors and sends nothing for an invalid form', async () => {
    const w = await mountAs()
    await w.find('[data-action="add"]').trigger('click')
    await w.find('[data-field="tz"]').setValue('Local')
    await w.find('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(apiFetch).not.toHaveBeenCalledWith('POST', expect.anything(), expect.anything())
    const alert = w.find('[role="alert"]')
    expect(alert.text()).toContain('Choose at least one weekday.')
    expect(alert.text()).toContain('Enter a time zone name such as Asia/Shanghai.')
  })

  it('deletes after confirmation', async () => {
    vi.mocked(confirmAction).mockResolvedValue(true)
    const w = await mountAs()
    await w.find('[data-action="delete"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/silences/1')
    expect(w.findAll('tbody tr')).toHaveLength(1)
  })

  it('hides the controls from a viewer', async () => {
    const w = await mountAs('viewer')
    expect(w.findAll('tbody tr')).toHaveLength(2)
    expect(w.find('[data-action]').exists()).toBe(false)
  })

  it('uses the one-shot table tones for its states', async () => {
    const w = await mountAs()
    const rows = w.findAll('tbody tr')
    expect(rows[0].find('.pill').classes()).toContain('pill--warn')
    expect(rows[1].find('.pill').classes()).toContain('pill--info')
  })

  it('says the list could not be loaded instead of showing it empty', async () => {
    vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [] }
      if (path.startsWith('/api/v1/probes')) return { items: [] }
      throw new Error('down')
    })
    const w = await mountAs()
    expect(w.find('.p2-hint[data-kind="error"]').exists()).toBe(true)
    expect(w.text()).not.toContain('No maintenance windows.')
  })

  it('explains daylight saving time under the zone', async () => {
    const w = await mountAs()
    await w.find('[data-action="add"]').trigger('click')
    expect(w.text()).toContain('daylight saving')
  })
})
