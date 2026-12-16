import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { ApiError, apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import ReportHistoryView from './ReportHistoryView.vue'

// The hand-worked example of the backend (hub/report build_test.go), as the
// history API returns it.
const newest = {
  version: 1,
  report_id: 7,
  name: 'Weekly ops',
  period: 'weekly',
  tz: 'UTC',
  locale: 'zh-CN',
  scope_type: 'global',
  scope_value: '',
  scope_name: '',
  period_start: 1803254400000,
  period_end: 1803859200000,
  prev_start: 1802649600000,
  generated_at: 1803891600000,
  device_count: 3,
  availability: [
    { device_id: 1, device_name: 'web-1', percent: 96.42 },
    { device_id: 2, device_name: 'db-1', percent: 100 },
  ],
  alerts: {
    total: 5,
    critical: 1,
    warning: 3,
    info: 1,
    top_devices: [{ device_id: 1, device_name: 'web-1', total: 3, critical: 1, warning: 2, info: 0 }],
  },
  resources: [
    {
      device_id: 1,
      device_name: 'web-1',
      cpu: { avg: 25, peak: 50, avg_change: 5, peak_change: 20 },
      mem: { avg: 33.37, peak: 36, avg_change: null, peak_change: null },
      disk: { avg: null, peak: null, avg_change: null, peak_change: null },
    },
  ],
  disk_forecasts: [{ device_id: 2, device_name: 'db-1', mount: '/var', days: 10 }],
  expiring: [{ probe_id: 12, name: 'example.com', kind: 'domain', device_id: 0, device_name: '', days_left: 3 }],
  traffic: [
    { device_id: 2, device_name: 'db-1', cycle_start: 1803859200000, used_bytes: 429496729600, quota_bytes: 1099511627776, percent: 39.06 },
    { device_id: 3, device_name: 'nas', cycle_start: 1803859200000, used_bytes: 1536, quota_bytes: 0, percent: null },
  ],
}
const older = { ...newest, name: 'Older week', period_start: 1802649600000, period_end: 1803254400000, prev_start: 1802044800000 }

function history(items: unknown[]) {
  vi.mocked(apiFetch).mockResolvedValue({ items, next_cursor: null })
}

beforeEach(() => {
  vi.mocked(apiFetch).mockReset()
})

function cells(row: { findAll: (s: string) => { text: () => string }[] }): string[] {
  return row.findAll('td').map((c) => c.text())
}

describe('ReportHistoryView', () => {
  it('shows the newest stored report with the numbers of the email', async () => {
    history([newest, older])
    const w = mount(ReportHistoryView, { ...mountOptions(), props: { id: 7 } })
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/reports/7/history')
    const text = w.get('[data-test="history-doc"]').text()
    // The panel's language, not the report's (zh-CN).
    expect(text).toContain('Weekly report: Weekly ops')
    expect(text).toContain('2027-02-22 – 2027-02-28 (UTC) · All devices · Devices: 3')
    expect(text).toContain('Generated 2027-03-01 09:00 (UTC)')
    expect(cells(w.get('[data-test="history-availability"] tbody tr'))).toEqual(['web-1', '96.42%'])
    expect(w.get('[data-test="history-availability"] tbody tr td.history__low').text()).toBe('96.42%')
    expect(w.get('[data-test="history-alerts"]').text()).toBe('5 alerts (critical 1, warning 3, info 1)')
    expect(cells(w.get('[data-test="history-resources"] tbody tr'))).toEqual(['web-1', '25.0%', '50.0%', '+5.0', '33.4%', '36.0%', '—', '—', '—', '—'])
    expect(cells(w.get('[data-test="history-forecasts"] tbody tr'))).toEqual(['db-1', '/var', '10.0 days'])
    expect(cells(w.get('[data-test="history-expiring"] tbody tr'))).toEqual(['example.com', 'Domain', 'Hub', '3.0 days'])
    const traffic = w.findAll('[data-test="history-traffic"] tbody tr')
    expect(cells(traffic[0]!)).toEqual(['db-1', '2027-03-01', '400.0 GiB', '1.0 TiB', '39.1%'])
    expect(cells(traffic[1]!)).toEqual(['nas', '2027-03-01', '1.5 KiB', 'No quota', '—'])
    expect(text).toContain('Disks predicted to be full within 14 days')
    expect(text).toContain('Certificates and domains expiring within 30 days')
  })

  it('shows the same report in Chinese', async () => {
    history([newest])
    const w = mount(ReportHistoryView, { ...mountOptions('zh-CN'), props: { id: 7 } })
    await flushPromises()
    const text = w.get('[data-test="history-doc"]').text()
    expect(text).toContain('周报：Weekly ops')
    expect(w.get('[data-test="history-alerts"]').text()).toBe('告警 5 次（严重 1，警告 3，提示 1）')
    expect(cells(w.get('[data-test="history-forecasts"] tbody tr'))).toEqual(['db-1', '/var', '10.0 天'])
  })

  it('opens the period named in the link of a notification', async () => {
    history([newest, older])
    const w = mount(ReportHistoryView, { ...mountOptions(), props: { id: 7, period: older.period_start } })
    await flushPromises()
    expect(w.get('[data-test="history-doc"]').text()).toContain('Older week')
    expect((w.get('[data-test="history-select"]').element as HTMLSelectElement).value).toBe(String(older.period_start))
    expect(w.find('[data-test="history-missing"]').exists()).toBe(false)

    await w.get('[data-test="history-select"]').setValue(String(newest.period_start))
    expect(w.get('[data-test="history-doc"]').text()).toContain('Weekly ops')
  })

  it('says when the linked period is no longer stored', async () => {
    history([newest, older])
    const w = mount(ReportHistoryView, { ...mountOptions(), props: { id: 7, period: 1 } })
    await flushPromises()
    expect(w.get('[data-test="history-missing"]').text()).toContain('no longer stored')
    expect(w.get('[data-test="history-doc"]').text()).toContain('Weekly ops')
  })

  it('labels the select and the periods in the report zone', async () => {
    history([{ ...newest, tz: 'Asia/Shanghai', period_start: 1803225600000, period_end: 1803830400000 }])
    const w = mount(ReportHistoryView, { ...mountOptions(), props: { id: 7 } })
    await flushPromises()
    const select = w.get('[data-test="history-select"]')
    expect(w.get(`label[for="${select.attributes('id')}"]`).text()).toBe('Period')
    expect(select.get('option').text()).toBe('2027-02-22 – 2027-02-28')
  })

  it('explains an empty history and shows errors', async () => {
    history([])
    const empty = mount(ReportHistoryView, { ...mountOptions(), props: { id: 7 } })
    await flushPromises()
    expect(empty.get('[data-test="history-empty"]').text()).toContain('the last 12 are kept')

    vi.mocked(apiFetch).mockRejectedValue(new ApiError(404, 'not_found', 'report not found'))
    const missing = mount(ReportHistoryView, { ...mountOptions(), props: { id: 9 } })
    await flushPromises()
    expect(missing.get('[role="alert"]').text()).toBe('Not found. It may have been deleted.')
  })
})
