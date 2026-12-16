import { flushPromises, mount, RouterLinkStub } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/components/toast', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/components/toast')>()), pushToast: vi.fn() }))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))
vi.mock('@/utils/timezones', () => ({ timeZones: () => ['UTC', 'Asia/Shanghai'], localTimeZone: () => 'Asia/Shanghai' }))

import { ApiError, apiFetch } from '@/api/client'
import { pushToast } from '@/components/toast'
import { confirmAction } from '@/composables/useConfirm'
import { mountOptions } from '@/test/mount'
import { signInAs } from '@/test/session'
import SettingsReportsView from './SettingsReportsView.vue'

const report = {
  id: 7,
  name: 'Weekly ops',
  period: 'weekly',
  send_weekday: 1,
  send_day: 1,
  send_minute: 540,
  tz: 'Asia/Shanghai',
  scope_type: 'global',
  scope_value: '',
  channel_ids: [],
  locale: 'en',
  enabled: true,
  last_sent_at: null,
  created_at: 1,
}
// Left disabled by the hub when its last channel was deleted (P5-l).
const orphan = { ...report, id: 9, name: 'Monthly db', period: 'monthly', send_day: 28, send_minute: 0, scope_type: 'device', scope_value: '5', enabled: false }
const channels = [
  { id: 3, name: 'ops mail', type: 'email', enabled: true, config: {}, min_severity: 'info', created_at: 1 },
  { id: 4, name: 'phones', type: 'app', enabled: true, config: {}, min_severity: 'info', created_at: 1 },
  { id: 6, name: 'old chat', type: 'slack', enabled: false, config: {}, min_severity: 'info', created_at: 1 },
]

let sendNow: () => Promise<unknown>

beforeEach(() => {
  vi.mocked(apiFetch).mockReset()
  vi.mocked(pushToast).mockReset()
  vi.mocked(confirmAction).mockClear()
  sendNow = async () => ({ period_start: 1803225600000, period_end: 1803830400000, tz: 'Asia/Shanghai' })
  vi.mocked(apiFetch).mockImplementation(async (method, path, body) => {
    if (method === 'GET' && path === '/api/v1/reports') return { items: [report, orphan], next_cursor: null }
    if (method === 'GET' && path === '/api/v1/channels') return { items: channels, next_cursor: null }
    if (method === 'GET' && path === '/api/v1/overview') return { summary: {}, groups: ['prod'], devices: [{ id: 5, name: 'web-1', group: 'prod' }] }
    if (method === 'POST' && path === '/api/v1/reports') return { ...report, ...(body as object), id: 8 }
    if (method === 'PUT' && path === '/api/v1/reports/9') return { ...orphan, ...(body as object) }
    if (method === 'POST' && path === '/api/v1/reports/7/send-now') return sendNow()
    if (method === 'DELETE' && path === '/api/v1/reports/7') return undefined
    throw new Error(`unexpected request ${method} ${path}`)
  })
})

async function mountView(locale: 'en' | 'zh-CN' = 'en') {
  const options = mountOptions(locale)
  signInAs('operator')
  const w = mount(SettingsReportsView, options)
  await flushPromises()
  return w
}

function posts(): unknown[][] {
  return vi.mocked(apiFetch).mock.calls.filter(([method]) => method === 'POST' || method === 'PUT')
}

describe('SettingsReportsView', () => {
  it('lists the reports with their schedule, scope and channels', async () => {
    const w = await mountView()
    const row = w.get('[data-report="7"]').text()
    expect(row).toContain('Weekly ops')
    expect(row).toContain('Weekly report')
    expect(row).toContain('Monday 09:00 (Asia/Shanghai)')
    expect(row).toContain('All devices')
    expect(row).toContain('All enabled channels')
    expect(row).toContain('Never')
    expect(row).not.toContain('Not sent on schedule')
    const other = w.get('[data-report="9"]').text()
    expect(other).toContain('Day 28 of each month 00:00 (Asia/Shanghai)')
    expect(other).toContain('Device web-1')
    expect(other).toContain('Not sent on schedule')
    expect(other).toContain('Choose channels before enabling')
  })

  it('shows the list in Chinese', async () => {
    const w = await mountView('zh-CN')
    expect(w.get('[data-report="9"]').text()).toContain('每月 28 日 00:00 (Asia/Shanghai)')
    expect(w.get('[data-report="7"]').text()).toContain('周报')
  })

  it('creates a report with the defaults, offering no app channel', async () => {
    const w = await mountView()
    await w.get('[data-action="new"]').trigger('click')
    expect(w.find('[data-channel="4"]').exists()).toBe(false)
    expect(w.find('[data-channel="6"]').exists()).toBe(true)
    expect((w.get('[data-field="tz"]').element as HTMLInputElement).value).toBe('Asia/Shanghai')
    expect(w.find('[data-test="no-channels"]').exists()).toBe(false)
    await w.get('[data-field="name"]').setValue('Fleet weekly')
    await w.get('[data-channel="3"]').setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/reports', {
      name: 'Fleet weekly',
      period: 'weekly',
      send_weekday: 1,
      send_day: 1,
      send_minute: 540,
      tz: 'Asia/Shanghai',
      scope_type: 'global',
      scope_value: '',
      channel_ids: [3],
      locale: 'en',
      enabled: true,
    })
    expect(pushToast).toHaveBeenCalledWith({ kind: 'success', message: 'Report saved.' })
    expect(w.find('[data-report="8"]').exists()).toBe(true)
  })

  it('does not send an invalid form', async () => {
    const w = await mountView()
    await w.get('[data-action="new"]').trigger('click')
    await w.get('[data-field="tz"]').setValue('')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(posts()).toHaveLength(0)
    expect(w.text()).toContain('Enter a name of up to 100 bytes.')
    expect(w.text()).toContain('Enter an IANA time zone such as Asia/Shanghai.')
    expect(w.get('[data-field="name"]').attributes('aria-invalid')).toBe('true')
  })

  it('shows the reason the hub gives for refusing a report', async () => {
    const w = await mountView()
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(400, 'bad_request', 'tz must be an IANA time zone name such as Europe/Berlin'))
    await w.get('[data-action="new"]').trigger('click')
    await w.get('[data-field="name"]').setValue('x')
    await w.get('[data-field="tz"]').setValue('Mars/Olympus')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(w.get('.notice--crit').text()).toBe('The request was not accepted: tz must be an IANA time zone name such as Europe/Berlin')
  })

  it('asks for channels before enabling a report that lost its last channel (P5-l)', async () => {
    const w = await mountView()
    await w.get('[data-report="9"] [data-action="edit"]').trigger('click')
    expect(w.find('[data-test="channels-required"]').exists()).toBe(false)
    await w.get('[data-field="enabled"]').setValue(true)
    expect(w.find('[data-test="channels-required"]').exists()).toBe(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(posts()).toHaveLength(0)
    expect(w.text()).toContain('Choose the channels, or confirm every enabled channel.')

    await w.get('[data-channel="3"]').setValue(true)
    expect(w.find('[data-test="channels-required"]').exists()).toBe(false)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/reports/9', expect.objectContaining({ enabled: true, channel_ids: [3], send_day: 28, send_minute: 0, scope_value: '5' }))
    expect(w.get('[data-report="9"]').text()).not.toContain('Not sent on schedule')
  })

  it('enables such a report for every channel only when the user says so', async () => {
    const w = await mountView()
    await w.get('[data-report="9"] [data-action="edit"]').trigger('click')
    await w.get('[data-field="enabled"]').setValue(true)
    await w.get('[data-field="allChannels"]').setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/reports/9', expect.objectContaining({ enabled: true, channel_ids: [] }))
  })

  it('sends a report now and names the period in the report zone', async () => {
    const w = await mountView()
    await w.get('[data-report="7"] [data-action="send"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/reports/7/send-now')
    expect(pushToast).toHaveBeenCalledWith({ kind: 'success', message: '"Weekly ops" for 2027-02-22 – 2027-02-28 was sent.' })
  })

  it('marks the button busy while the report is generated', async () => {
    let finish: (v: unknown) => void = () => {}
    sendNow = () => new Promise((resolve) => (finish = resolve))
    const w = await mountView()
    const button = w.get('[data-report="7"] [data-action="send"]')
    await button.trigger('click')
    expect(button.attributes('disabled')).toBeDefined()
    expect(button.attributes('aria-busy')).toBe('true')
    expect(button.text()).toBe('Sending…')
    finish({ period_start: 1803225600000, period_end: 1803830400000, tz: 'Asia/Shanghai' })
    await flushPromises()
    expect(button.attributes('disabled')).toBeUndefined()
  })

  it.each([
    [new ApiError(409, 'rolling_up', 'x'), 'The data of the latest period is still being rolled up, which takes about 2 hours after the period ends. Try again later.'],
    [new ApiError(409, 'report_disabled', 'x'), 'This report is disabled. Enable it first; if deleting a channel disabled it, choose its channels again.'],
    [new ApiError(429, 'rate_limited', 'x'), 'This report was sent on request less than a minute ago. Wait a minute and try again.'],
    [new ApiError(404, 'not_found', 'report not found'), 'Not found. It may have been deleted.'],
  ])('explains a refused send-now (%s)', async (err, text) => {
    sendNow = () => Promise.reject(err)
    const w = await mountView()
    await w.get('[data-report="7"] [data-action="send"]').trigger('click')
    await flushPromises()
    expect(pushToast).toHaveBeenCalledWith({ kind: 'error', message: text })
  })

  it('deletes a report after confirmation', async () => {
    const w = await mountView()
    await w.get('[data-report="7"] [data-action="delete"]').trigger('click')
    await flushPromises()
    expect(confirmAction).toHaveBeenCalledWith(expect.objectContaining({ message: 'Delete the report "Weekly ops" and its stored history?', danger: true }))
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/reports/7')
    expect(w.find('[data-report="7"]').exists()).toBe(false)
  })

  it('links each report to its history', async () => {
    const w = await mountView()
    const link = w.get('[data-report="7"]').findComponent(RouterLinkStub)
    expect(link.props('to')).toEqual({ name: 'settings-report-history', params: { id: 7 } })
    expect(link.text()).toBe('History')
  })

  it('warns when no email or chat channel is enabled', async () => {
    vi.mocked(apiFetch).mockImplementation(async (method, path) => {
      if (path === '/api/v1/reports') return { items: [], next_cursor: null }
      if (path === '/api/v1/channels') return { items: [channels[1], channels[2]], next_cursor: null }
      if (path === '/api/v1/overview') return { summary: {}, groups: [], devices: [] }
      throw new Error(`unexpected request ${method} ${path}`)
    })
    const w = await mountView()
    expect(w.get('[data-test="reports-empty"]').text()).toBe('No reports yet.')
    await w.get('[data-action="new"]').trigger('click')
    expect(w.get('[data-test="no-channels"]').text()).toContain('No email or chat channel is enabled')
  })

  it('says why the list could not be loaded', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(403, 'forbidden', 'forbidden'))
    const w = await mountView()
    expect(w.get('[role="alert"]').text()).toBe('Your role does not allow this.')
  })
})
