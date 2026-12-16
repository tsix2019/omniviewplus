import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, apiFetch } from '@/api/client'
import {
  emptyForm,
  fmtFixed,
  formatChange,
  formatDay,
  formatDayTime,
  formatPct,
  formatReportBytes,
  formFromReport,
  listReports,
  minuteToTime,
  needsChannelChoice,
  periodLabel,
  reportHistory,
  sendNowErrorKey,
  sendReportNow,
  timeToMinute,
  toInput,
  validateForm,
  weekdayNames,
  zoneOf,
  type Report,
} from './reports'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

const stored: Report = {
  id: 7,
  name: 'Weekly ops',
  period: 'monthly',
  send_weekday: 3,
  send_day: 28,
  send_minute: 0,
  tz: 'America/New_York',
  scope_type: 'group',
  scope_value: 'prod',
  channel_ids: [4, 2],
  locale: 'zh-CN',
  enabled: false,
  last_sent_at: null,
  created_at: 1,
}

describe('report requests', () => {
  beforeEach(() => vi.mocked(apiFetch).mockReset())

  it('use the report routes', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ items: [stored], next_cursor: null })
    expect(await listReports()).toEqual([stored])
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/reports')
    expect(await reportHistory(7)).toEqual([stored])
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/reports/7/history')
    await sendReportNow(7)
    expect(apiFetch).toHaveBeenLastCalledWith('POST', '/api/v1/reports/7/send-now')
  })

  it('names the send-now refusals that have their own text', () => {
    expect(sendNowErrorKey(new ApiError(409, 'rolling_up', 'x'))).toBe('reports.sendErrors.rolling_up')
    expect(sendNowErrorKey(new ApiError(429, 'rate_limited', 'x'))).toBe('reports.sendErrors.rate_limited')
    expect(sendNowErrorKey(new ApiError(409, 'report_disabled', 'x'))).toBe('reports.sendErrors.report_disabled')
    expect(sendNowErrorKey(new ApiError(404, 'not_found', 'x'))).toBeNull()
    expect(sendNowErrorKey(new Error('rolling_up'))).toBeNull()
  })
})

describe('report form model', () => {
  it('converts minutes of the day and times', () => {
    expect(minuteToTime(540)).toBe('09:00')
    expect(minuteToTime(0)).toBe('00:00')
    expect(minuteToTime(1439)).toBe('23:59')
    expect(timeToMinute('09:00')).toBe(540)
    expect(timeToMinute('23:59')).toBe(1439)
    expect(timeToMinute('24:00')).toBeNull()
    expect(timeToMinute('9:00')).toBeNull()
    expect(timeToMinute('')).toBeNull()
  })

  it('starts a new report with the defaults of the reports table', () => {
    expect(emptyForm('Asia/Shanghai', 'zh-CN')).toEqual({
      name: '',
      period: 'weekly',
      sendWeekday: 1,
      sendDay: 1,
      time: '09:00',
      tz: 'Asia/Shanghai',
      scopeType: 'global',
      scopeValue: '',
      channelIds: [],
      locale: 'zh-CN',
      enabled: true,
      channelsRequired: false,
      allChannels: false,
    })
    // An unsupported panel language and an unknown browser zone fall back.
    expect(emptyForm('', 'fr').locale).toBe('en')
    expect(emptyForm('', 'fr').tz).toBe('UTC')
  })

  it('round-trips a stored report through the form, midnight included', () => {
    const form = formFromReport(stored)
    expect(form.time).toBe('00:00')
    expect(toInput(form)).toEqual({
      name: 'Weekly ops',
      period: 'monthly',
      send_weekday: 3,
      send_day: 28,
      send_minute: 0,
      tz: 'America/New_York',
      scope_type: 'group',
      scope_value: 'prod',
      channel_ids: [4, 2],
      locale: 'zh-CN',
      enabled: false,
    })
  })

  it('keeps a report language this panel does not know', () => {
    expect(toInput(formFromReport({ ...stored, locale: 'ja' })).locale).toBe('ja')
  })

  it('trims like the hub and drops a stale scope value for the global scope', () => {
    const f = { ...emptyForm('UTC', 'en'), name: '  Fleet  ', tz: ' UTC ', scopeValue: 'old-group' }
    expect(toInput(f)).toMatchObject({ name: 'Fleet', tz: 'UTC', scope_type: 'global', scope_value: '' })
  })

  it('never sends a day the hub refuses for the period not chosen', () => {
    const f = { ...emptyForm('UTC', 'en'), name: 'x', period: 'weekly' as const, sendWeekday: 5, sendDay: 31 }
    expect(validateForm(f)).toEqual([])
    expect(toInput(f)).toMatchObject({ send_weekday: 5, send_day: 1 })
  })

  it('validates the fields', () => {
    const f = emptyForm('Asia/Shanghai', 'en')
    expect(validateForm(f)).toEqual(['name'])
    expect(validateForm({ ...f, name: 'x'.repeat(100) })).toEqual([])
    // 34 CJK characters are 102 bytes: over the 100-byte limit of the API.
    expect(validateForm({ ...f, name: '中'.repeat(34) })).toEqual(['name'])
    expect(validateForm({ ...f, name: '   ' })).toEqual(['name'])
    expect(validateForm({ ...f, name: 'x', time: '25:00', tz: ' ', scopeType: 'group' })).toEqual(['time', 'tz', 'scope'])
    expect(validateForm({ ...f, name: 'x', tz: 'Local' })).toEqual(['tz'])
    expect(validateForm({ ...f, name: 'x', period: 'monthly', sendDay: 29 })).toEqual(['day'])
    expect(validateForm({ ...f, name: 'x', period: 'monthly', sendDay: 1.5 })).toEqual(['day'])
    // Only the field of the selected period is checked.
    expect(validateForm({ ...f, name: 'x', period: 'weekly', sendDay: 29, sendWeekday: 8 })).toEqual(['weekday'])
  })

  it('asks for channels before enabling a report its last channel was taken from (P5-l)', () => {
    const orphan = formFromReport({ ...stored, enabled: false, channel_ids: [] })
    expect(orphan.channelsRequired).toBe(true)
    // Still disabled: nothing to choose yet.
    expect(validateForm(orphan)).toEqual([])
    const enabling = { ...orphan, enabled: true }
    expect(needsChannelChoice(enabling)).toBe(true)
    expect(validateForm(enabling)).toEqual(['channels'])
    expect(validateForm({ ...enabling, channelIds: [3] })).toEqual([])
    // Every enabled channel, chosen on purpose.
    expect(validateForm({ ...enabling, allChannels: true })).toEqual([])
    expect(toInput({ ...enabling, allChannels: true }).channel_ids).toEqual([])
    // A disabled report with channels, and an enabled one without, are fine.
    expect(formFromReport({ ...stored, enabled: false }).channelsRequired).toBe(false)
    expect(formFromReport({ ...stored, enabled: true, channel_ids: [] }).channelsRequired).toBe(false)
  })

  it('names the weekdays from Monday', () => {
    expect(weekdayNames('en')[0]).toBe('Monday')
    expect(weekdayNames('en')[6]).toBe('Sunday')
  })
})

describe('report formatting', () => {
  it('shows dates in the report time zone', () => {
    expect(formatDay(1803254400000, 'UTC')).toBe('2027-02-22')
    // Monday 00:00 in Shanghai is still Sunday in UTC.
    expect(formatDay(1803225600000, 'Asia/Shanghai')).toBe('2027-02-22')
    expect(formatDay(1803225600000, 'UTC')).toBe('2027-02-21')
    expect(formatDayTime(1803891600000, 'UTC')).toBe('2027-03-01 09:00')
    expect(formatDayTime(1803225600000, 'Asia/Shanghai')).toBe('2027-02-22 00:00')
  })

  it('treats an empty or unknown zone as UTC', () => {
    expect(zoneOf('')).toBe('UTC')
    expect(zoneOf('Mars/Olympus')).toBe('UTC')
    expect(zoneOf('Europe/Berlin')).toBe('Europe/Berlin')
    expect(formatDay(1803254400000, '')).toBe('2027-02-22')
  })

  it('labels a period with its first and last day', () => {
    expect(periodLabel({ period_start: 1803254400000, period_end: 1803859200000, tz: 'UTC' })).toBe('2027-02-22 – 2027-02-28')
    expect(periodLabel({ period_start: 1803225600000, period_end: 1803830400000, tz: 'Asia/Shanghai' })).toBe('2027-02-22 – 2027-02-28')
  })

  // The cases of hub/report/format_test.go.
  it('formats numbers like the email', () => {
    expect(formatPct(96.42, 2)).toBe('96.42%')
    expect(formatPct(100, 2)).toBe('100.00%')
    expect(formatPct(33.37, 1)).toBe('33.4%')
    expect(formatPct(null, 1)).toBe('—')
    expect(fmtFixed(-0.04, 1)).toBe('0.0')
    expect(fmtFixed(0.05, 1)).toBe('0.1')
    expect(fmtFixed(-0.05, 1)).toBe('-0.1')
    expect(fmtFixed(Number.NaN, 1)).toBe('—')
    expect(formatChange(5)).toBe('+5.0')
    expect(formatChange(-0.8)).toBe('-0.8')
    expect(formatChange(-0.04)).toBe('0.0')
    expect(formatChange(0.04)).toBe('0.0')
    expect(formatChange(null)).toBe('—')
  })

  it('formats bytes like the email', () => {
    expect(formatReportBytes(0)).toBe('0 B')
    expect(formatReportBytes(512)).toBe('512 B')
    expect(formatReportBytes(1023)).toBe('1023 B')
    expect(formatReportBytes(1536)).toBe('1.5 KiB')
    expect(formatReportBytes(429496729600)).toBe('400.0 GiB')
    expect(formatReportBytes(1099511627776)).toBe('1.0 TiB')
    // 1023.96 KiB would show as 1024.0 KiB: it moves on to MiB.
    expect(formatReportBytes(1048535)).toBe('1.0 MiB')
    expect(formatReportBytes(1048524)).toBe('1023.9 KiB')
    // An exact tie rounds to even, as Go's strconv does: 1.25 and 1.75 GiB.
    expect(formatReportBytes(1342177280)).toBe('1.2 GiB')
    expect(formatReportBytes(1879048192)).toBe('1.8 GiB')
    expect(formatReportBytes(-1536)).toBe('-1.5 KiB')
  })
})
