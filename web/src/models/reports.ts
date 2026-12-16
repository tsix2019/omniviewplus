// Periodic reports (phase 5 spec, section 5): the requests of the report
// pages, the form model of the edit dialog, and the formatting of a stored
// report. The number formats copy hub/report/format.go, so the history page
// shows the same figures as the report email.
import { ApiError, apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'
import { DASH } from '@/utils/format'
import { minuteToTime, timeToMinute, validZoneName } from './maintenance'
import { goTrimSpace } from './traffic'
import { utf8Length } from './validation'

export type Report = Schemas['Report']
export type ReportInput = Schemas['ReportInput']
export type ReportDoc = Schemas['ReportDoc']
export type ReportStat = Schemas['ReportStat']
export type Period = Report['period']
export type ReportScope = Report['scope_type']

export { minuteToTime, timeToMinute }

export const PERIODS: readonly Period[] = ['weekly', 'monthly']
export const REPORT_SCOPES: readonly ReportScope[] = ['global', 'group', 'device']

// The report languages of hub/report/locale.go (Locales()). Phase 5 plan 3
// adds its languages here and to the hub's table together.
export const REPORT_LOCALES = ['en', 'zh-CN'] as const
export type ReportLocale = (typeof REPORT_LOCALES)[number]
// Each language in its own name, as the panel's language picker shows it.
export const REPORT_LOCALE_LABEL_KEYS: Record<ReportLocale, string> = { en: 'lang.en', 'zh-CN': 'lang.zhCN' }

export function isReportLocale(s: string): s is ReportLocale {
  return (REPORT_LOCALES as readonly string[]).includes(s)
}

// The limits of the hub's report API (hub/report/routes.go).
export const MAX_NAME_BYTES = 100
export const DEFAULT_SEND_MINUTE = 540
// The windows of the "needs attention" list the report uses
// (hub/attention: ForecastHorizon, ExpiryDays).
export const FORECAST_DAYS = 14
export const EXPIRY_DAYS = 30
// Availability under this percentage is highlighted, as in the email.
export const LOW_AVAILABILITY = 99

// ---- requests -------------------------------------------------------------

export async function listReports(): Promise<Report[]> {
  return (await apiFetch<Schemas['ReportList']>('GET', '/api/v1/reports')).items
}

export function createReport(input: ReportInput): Promise<Report> {
  return apiFetch<Report>('POST', '/api/v1/reports', input)
}

export function updateReport(id: number, input: ReportInput): Promise<Report> {
  return apiFetch<Report>('PUT', `/api/v1/reports/${id}`, input)
}

export function deleteReport(id: number): Promise<void> {
  return apiFetch<void>('DELETE', `/api/v1/reports/${id}`)
}

// sendReportNow generates the latest complete period, stores it in the
// history and delivers it. It can take a few seconds.
export function sendReportNow(id: number): Promise<ReportDoc> {
  return apiFetch<ReportDoc>('POST', `/api/v1/reports/${id}/send-now`)
}

// reportHistory returns the stored reports, newest period first (at most 12).
export async function reportHistory(id: number): Promise<ReportDoc[]> {
  return (await apiFetch<Schemas['ReportHistory']>('GET', `/api/v1/reports/${id}/history`)).items
}

// The refusals of send-now that have their own text (reports.sendErrors.*).
export const SEND_NOW_ERRORS = ['report_disabled', 'rolling_up', 'report_changed', 'invalid_schedule', 'rate_limited'] as const

export function sendNowErrorKey(err: unknown): string | null {
  if (!(err instanceof ApiError)) return null
  return (SEND_NOW_ERRORS as readonly string[]).includes(err.code) ? `reports.sendErrors.${err.code}` : null
}

// ---- form -----------------------------------------------------------------

export interface ReportForm {
  name: string
  period: Period
  sendWeekday: number // 1 (Monday) to 7 (Sunday)
  sendDay: number // 1 to 28
  time: string // "HH:MM" in the report's zone
  tz: string
  scopeType: ReportScope
  scopeValue: string
  channelIds: number[]
  locale: string
  enabled: boolean
  // channelsRequired marks a stored report that is disabled and has no
  // channels: the hub leaves a report so when its last channel is deleted
  // (decision P5-l). Enabling it again needs channels, or allChannels: the
  // user's explicit choice of every enabled channel.
  channelsRequired: boolean
  allChannels: boolean
}

export const FORM_ERRORS = ['name', 'weekday', 'day', 'time', 'tz', 'scope', 'channels'] as const
export type FormError = (typeof FORM_ERRORS)[number]

// emptyForm is a new report: weekly on Monday 09:00 in the browser's zone,
// all devices, every enabled channel, in the panel's language.
export function emptyForm(tz: string, uiLocale: string): ReportForm {
  return {
    name: '',
    period: 'weekly',
    sendWeekday: 1,
    sendDay: 1,
    time: minuteToTime(DEFAULT_SEND_MINUTE),
    tz: tz || 'UTC',
    scopeType: 'global',
    scopeValue: '',
    channelIds: [],
    locale: isReportLocale(uiLocale) ? uiLocale : 'en',
    enabled: true,
    channelsRequired: false,
    allChannels: false,
  }
}

export function formFromReport(r: Report): ReportForm {
  return {
    name: r.name,
    period: r.period,
    sendWeekday: r.send_weekday,
    sendDay: r.send_day,
    time: minuteToTime(r.send_minute),
    tz: r.tz,
    scopeType: r.scope_type,
    scopeValue: r.scope_value,
    channelIds: [...r.channel_ids],
    locale: r.locale,
    enabled: r.enabled,
    channelsRequired: !r.enabled && r.channel_ids.length === 0,
    allChannels: false,
  }
}

function inRange(v: number, min: number, max: number): boolean {
  return Number.isInteger(v) && v >= min && v <= max
}

// needsChannelChoice tells whether the form would enable a report the hub
// disabled for lack of channels without the user choosing where it goes.
export function needsChannelChoice(f: ReportForm): boolean {
  return f.enabled && f.channelsRequired && f.channelIds.length === 0 && !f.allChannels
}

// validateForm checks what the hub checks (hub/report/routes.go buildReport)
// before anything is sent; only the day field of the chosen period counts.
export function validateForm(f: ReportForm): FormError[] {
  const errors: FormError[] = []
  const name = goTrimSpace(f.name)
  if (name === '' || utf8Length(name) > MAX_NAME_BYTES) errors.push('name')
  if (f.period === 'weekly' && !inRange(f.sendWeekday, 1, 7)) errors.push('weekday')
  if (f.period === 'monthly' && !inRange(f.sendDay, 1, 28)) errors.push('day')
  if (timeToMinute(f.time) === null) errors.push('time')
  if (!validZoneName(goTrimSpace(f.tz))) errors.push('tz')
  if (f.scopeType !== 'global' && goTrimSpace(f.scopeValue) === '') errors.push('scope')
  if (needsChannelChoice(f)) errors.push('channels')
  return errors
}

// toInput is the body of POST and PUT /api/v1/reports (PUT replaces the
// whole report). Call validateForm first. The day field of the other period
// is kept when it is valid and otherwise sent as 1, so that a value left
// over from switching the period cannot make the hub refuse the report.
export function toInput(f: ReportForm): ReportInput {
  return {
    name: goTrimSpace(f.name),
    period: f.period,
    send_weekday: inRange(f.sendWeekday, 1, 7) ? f.sendWeekday : 1,
    send_day: inRange(f.sendDay, 1, 28) ? f.sendDay : 1,
    send_minute: timeToMinute(f.time) ?? DEFAULT_SEND_MINUTE,
    tz: goTrimSpace(f.tz),
    scope_type: f.scopeType,
    scope_value: f.scopeType === 'global' ? '' : f.scopeValue,
    channel_ids: [...f.channelIds],
    locale: f.locale,
    enabled: f.enabled,
  }
}

// weekdayNames returns the long day names from Monday (index 0) to Sunday.
export function weekdayNames(locale: string): string[] {
  const fmt = new Intl.DateTimeFormat(locale, { weekday: 'long', timeZone: 'UTC' })
  const monday = Date.UTC(2024, 0, 1) // a Monday
  return [0, 1, 2, 3, 4, 5, 6].map((d) => fmt.format(new Date(monday + d * 86_400_000)))
}

// ---- formatting of a stored report -----------------------------------------

// zoneOf is the zone a report's dates are shown in: "" is UTC, as in the
// hub, and so is a zone this browser does not know.
export function zoneOf(tz: string): string {
  if (tz === '') return 'UTC'
  try {
    new Intl.DateTimeFormat('en-US', { timeZone: tz })
    return tz
  } catch {
    return 'UTC'
  }
}

function zonedParts(ms: number, tz: string): Record<string, string> {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone: zoneOf(tz),
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  }).formatToParts(new Date(ms))
  return Object.fromEntries(parts.map((p) => [p.type, p.value]))
}

// formatDay is the calendar date of ms in an IANA zone: 2027-02-22.
export function formatDay(ms: number, tz: string): string {
  const p = zonedParts(ms, tz)
  return `${p.year}-${p.month}-${p.day}`
}

// formatDayTime is ms in an IANA zone as 2027-03-01 09:00.
export function formatDayTime(ms: number, tz: string): string {
  const p = zonedParts(ms, tz)
  return `${p.year}-${p.month}-${p.day} ${p.hour}:${p.minute}`
}

// periodLabel is the first and the last day of [start, end) in the report's
// zone: "2027-02-22 – 2027-02-28".
export function periodLabel(doc: Pick<ReportDoc, 'period_start' | 'period_end' | 'tz'>): string {
  return `${formatDay(doc.period_start, doc.tz)} – ${formatDay(doc.period_end - 1, doc.tz)}`
}

// fmtFixed rounds half away from zero like Go's math.Round and never shows
// "-0"; a missing or non-finite value is a dash.
export function fmtFixed(v: number | null | undefined, decimals: number): string {
  if (v === null || v === undefined || !Number.isFinite(v)) return DASH
  const p = 10 ** decimals
  const r = (Math.sign(v) * Math.round(Math.abs(v) * p)) / p
  if (!Number.isFinite(r)) return DASH
  return (r === 0 ? 0 : r).toFixed(decimals)
}

// formatPct is a percentage with the given decimals: 96.42%, or a dash.
export function formatPct(v: number | null | undefined, decimals: number): string {
  const s = fmtFixed(v, decimals)
  return s === DASH ? DASH : `${s}%`
}

// formatChange is a change in percentage points: "+5.0", "-0.8", "0.0", "—".
export function formatChange(v: number | null | undefined): string {
  const s = fmtFixed(v, 1)
  return s !== DASH && Number(s) > 0 ? `+${s}` : s
}

const BYTE_UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB', 'EiB']

// formatReportBytes formats a byte count like the hub's fmtBytes: binary
// units, one decimal, and a value that would show as 1024.0 of a unit moves
// to the next one. The decimal is rounded exactly, ties to even, as Go's
// strconv does. (utils/format's formatBytes differs at those edges.)
export function formatReportBytes(n: number): string {
  if (!Number.isFinite(n)) return DASH
  const neg = n < 0
  const abs = BigInt(Math.trunc(Math.abs(n)))
  let i = 0
  let div = 1n
  // round(v, 1) >= 1024  <=>  v*10 >= 10239.5  <=>  abs*20 >= 20479*div
  while (i < BYTE_UNITS.length - 1 && abs * 20n >= 20479n * div) {
    div *= 1024n
    i++
  }
  const sign = neg ? '-' : ''
  if (i === 0) return `${sign}${abs} B`
  let tenths = (abs * 10n) / div
  const twice = ((abs * 10n) % div) * 2n
  if (twice > div || (twice === div && tenths % 2n === 1n)) tenths++
  return `${sign}${tenths / 10n}.${tenths % 10n} ${BYTE_UNITS[i]}`
}
