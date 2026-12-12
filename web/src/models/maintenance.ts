import type { Schemas } from '@/api/types'
import { utf8Length } from './validation'

export type Silence = Schemas['Silence']
export type SilenceInput = Schemas['SilenceInput']
export type ScopeType = SilenceInput['scope_type']
export type Recur = 'daily' | 'weekly'

export const WINDOW_SCOPES: readonly ScopeType[] = ['global', 'group', 'device', 'probe']

const DAY_MINUTES = 1440
const MAX_REASON_BYTES = 200
const MAX_TZ_BYTES = 64

// maskFromDays turns day indexes (0 = Monday ... 6 = Sunday) into the API's
// weekday bit mask (bit 0 = Monday).
export function maskFromDays(days: number[]): number {
  return days.reduce((mask, d) => mask | (1 << d), 0)
}

export function daysFromMask(mask: number): number[] {
  return [0, 1, 2, 3, 4, 5, 6].filter((d) => (mask & (1 << d)) !== 0)
}

function pad(n: number): string {
  return String(n).padStart(2, '0')
}

export function minuteToTime(min: number): string {
  const m = ((min % DAY_MINUTES) + DAY_MINUTES) % DAY_MINUTES
  return `${pad(Math.floor(m / 60))}:${pad(m % 60)}`
}

// timeToMinute reads the "HH:MM" value of an <input type="time">.
export function timeToMinute(s: string): number | null {
  const m = /^(\d{2}):(\d{2})$/.exec(s)
  if (!m) return null
  const h = Number(m[1])
  const min = Number(m[2])
  return h < 24 && min < 60 ? h * 60 + min : null
}

// localInputToMs reads the value of an <input type="datetime-local"> in the
// browser's zone. An empty value means "not set" and gives 0.
export function localInputToMs(s: string): number | null {
  if (s === '') return 0
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/.exec(s)
  if (!m) return null
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]), Number(m[4]), Number(m[5]))
  return Number.isNaN(d.getTime()) ? null : d.getTime()
}

// validZoneName mirrors the hub's syntax check (hub/tzname): "/"-separated
// segments of letters, digits, "_", "+" and "-", none empty, "." or "..",
// at most 64 bytes, and not "Local". Whether the zone exists is left to the
// hub.
export function validZoneName(tz: string): boolean {
  if (tz === '' || tz === 'Local' || utf8Length(tz) > MAX_TZ_BYTES) return false
  return tz.split('/').every((seg) => seg !== '.' && seg !== '..' && /^[A-Za-z0-9_+-]+$/.test(seg))
}

export interface WindowForm {
  scopeType: ScopeType
  scopeValue: string
  recur: Recur
  days: number[]
  start: string // HH:MM in tz
  durationMin: number
  tz: string
  from: string // datetime-local in the browser's zone; '' = now
  until: string // datetime-local in the browser's zone; '' = never
  reason: string
}

export function emptyWindowForm(tz: string): WindowForm {
  return { scopeType: 'global', scopeValue: '', recur: 'weekly', days: [], start: '02:00', durationMin: 60, tz, from: '', until: '', reason: '' }
}

export function validateWindow(f: WindowForm, now: number): string[] {
  const errors: string[] = []
  if (f.scopeType !== 'global' && f.scopeValue.trim() === '') errors.push('maintenance.errors.scopeValue')
  if (f.recur === 'weekly' && f.days.length === 0) errors.push('maintenance.errors.days')
  if (timeToMinute(f.start) === null) errors.push('maintenance.errors.start')
  if (!Number.isInteger(f.durationMin) || f.durationMin < 1 || f.durationMin > DAY_MINUTES) errors.push('maintenance.errors.duration')
  if (!validZoneName(f.tz.trim())) errors.push('maintenance.errors.tz')
  const from = localInputToMs(f.from)
  const until = localInputToMs(f.until)
  if (from === null) errors.push('maintenance.errors.from')
  if (until === null || (until !== 0 && (until <= now || (from !== null && until <= from)))) errors.push('maintenance.errors.until')
  if (utf8Length(f.reason.trim()) > MAX_REASON_BYTES) errors.push('maintenance.errors.reason')
  return errors
}

export function toSilenceInput(f: WindowForm): SilenceInput {
  return {
    scope_type: f.scopeType,
    scope_value: f.scopeType === 'global' ? '' : f.scopeValue.trim(),
    recur: f.recur,
    weekdays: f.recur === 'weekly' ? maskFromDays(f.days) : 0,
    start_minute: timeToMinute(f.start) ?? 0,
    duration_min: f.durationMin,
    tz: f.tz.trim(),
    starts_at: localInputToMs(f.from) ?? 0,
    ends_at: localInputToMs(f.until) ?? 0,
    reason: f.reason.trim(),
  }
}

export function isRecurring(s: Pick<Silence, 'recur'>): boolean {
  return (s.recur ?? '') !== ''
}

// weekdayNames returns short day names from Monday to Sunday.
export function weekdayNames(locale: string): string[] {
  const fmt = new Intl.DateTimeFormat(locale, { weekday: 'short', timeZone: 'UTC' })
  const monday = Date.UTC(2024, 0, 1) // a Monday
  return [0, 1, 2, 3, 4, 5, 6].map((d) => fmt.format(new Date(monday + d * 86_400_000)))
}

export interface WindowSummary {
  days: string[] | null // null = every day
  start: string
  end: string
  overnight: boolean
}

export function windowSummary(s: Silence, locale: string): WindowSummary {
  const names = weekdayNames(locale)
  return {
    days: s.recur === 'weekly' ? daysFromMask(s.weekdays).map((d) => names[d]) : null,
    start: minuteToTime(s.start_minute),
    end: minuteToTime(s.start_minute + s.duration_min),
    overnight: s.start_minute + s.duration_min >= DAY_MINUTES,
  }
}
