import { describe, expect, it } from 'vitest'
import {
  daysFromMask,
  emptyWindowForm,
  isRecurring,
  localInputToMs,
  maskFromDays,
  minuteToTime,
  timeToMinute,
  toSilenceInput,
  validateWindow,
  weekdayNames,
  windowSummary,
  type Silence,
} from './maintenance'

const NOW = new Date(2027, 0, 15, 8, 0).getTime()

function silence(part: Partial<Silence>): Silence {
  return {
    id: 1, scope_type: 'global', scope_value: '', starts_at: 0, ends_at: 0, reason: '', created_by: 'admin', created_at: 1,
    recur: 'weekly', weekdays: 0b0010001, start_minute: 960, duration_min: 120, tz: 'Asia/Shanghai', active: false, ...part,
  }
}

describe('weekday masks', () => {
  it('uses bit 0 for Monday and bit 6 for Sunday', () => {
    expect(maskFromDays([0, 4])).toBe(17)
    expect(maskFromDays([6])).toBe(64)
    expect(maskFromDays([0, 1, 2, 3, 4, 5, 6])).toBe(127)
    expect(daysFromMask(17)).toEqual([0, 4])
    expect(daysFromMask(0)).toEqual([])
  })
})

describe('times', () => {
  it('converts minutes of the day and back', () => {
    expect(minuteToTime(0)).toBe('00:00')
    expect(minuteToTime(965)).toBe('16:05')
    expect(timeToMinute('16:05')).toBe(965)
    expect(timeToMinute('24:00')).toBeNull()
    expect(timeToMinute('7:5')).toBeNull()
  })
  it('reads datetime-local values in the local zone', () => {
    expect(localInputToMs('')).toBe(0)
    expect(localInputToMs('2027-02-01T09:30')).toBe(new Date(2027, 1, 1, 9, 30).getTime())
    expect(localInputToMs('tomorrow')).toBeNull()
  })
})

describe('window form', () => {
  it('builds a weekly input', () => {
    const f = { ...emptyWindowForm('Asia/Shanghai'), days: [4, 0], start: '16:00', durationMin: 120, reason: ' backup ' }
    expect(toSilenceInput(f)).toEqual({
      scope_type: 'global', scope_value: '', recur: 'weekly', weekdays: 17, start_minute: 960, duration_min: 120,
      tz: 'Asia/Shanghai', starts_at: 0, ends_at: 0, reason: 'backup',
    })
  })

  it('sends no weekdays for a daily window and keeps the scope value', () => {
    const f = { ...emptyWindowForm('UTC'), recur: 'daily' as const, days: [1], scopeType: 'probe' as const, scopeValue: '51', until: '2027-03-01T00:00' }
    const input = toSilenceInput(f)
    expect(input.weekdays).toBe(0)
    expect(input.scope_value).toBe('51')
    expect(input.ends_at).toBe(new Date(2027, 2, 1).getTime())
  })

  it('validates every field', () => {
    const ok = { ...emptyWindowForm('UTC'), days: [0] }
    expect(validateWindow(ok, NOW)).toEqual([])
    expect(validateWindow({ ...ok, days: [] }, NOW)).toEqual(['maintenance.errors.days'])
    expect(validateWindow({ ...ok, recur: 'daily', days: [] }, NOW)).toEqual([])
    expect(validateWindow({ ...ok, scopeType: 'device', scopeValue: '' }, NOW)).toEqual(['maintenance.errors.scopeValue'])
    expect(validateWindow({ ...ok, start: '' }, NOW)).toEqual(['maintenance.errors.start'])
    expect(validateWindow({ ...ok, durationMin: 0 }, NOW)).toEqual(['maintenance.errors.duration'])
    expect(validateWindow({ ...ok, durationMin: 1441 }, NOW)).toEqual(['maintenance.errors.duration'])
    expect(validateWindow({ ...ok, tz: ' ' }, NOW)).toEqual(['maintenance.errors.tz'])
    expect(validateWindow({ ...ok, until: '2027-01-01T00:00' }, NOW)).toEqual(['maintenance.errors.until'])
    expect(validateWindow({ ...ok, from: '2027-02-01T00:00', until: '2027-01-20T00:00' }, NOW)).toEqual(['maintenance.errors.until'])
    expect(validateWindow({ ...ok, reason: 'x'.repeat(201) }, NOW)).toEqual(['maintenance.errors.reason'])
  })

  it('counts the reason in bytes, as the hub does', () => {
    const ok = { ...emptyWindowForm('UTC'), days: [0] }
    // 67 CJK characters are 201 bytes in UTF-8.
    expect(validateWindow({ ...ok, reason: '维'.repeat(67) }, NOW)).toEqual(['maintenance.errors.reason'])
    expect(validateWindow({ ...ok, reason: '维'.repeat(66) }, NOW)).toEqual([])
  })

  it('accepts only canonical zone names, like the hub', () => {
    const ok = { ...emptyWindowForm('UTC'), days: [0] }
    for (const tz of ['Asia/Shanghai', 'Etc/GMT+5', 'America/Argentina/Buenos_Aires', 'UTC']) {
      expect(validateWindow({ ...ok, tz }, NOW)).toEqual([])
    }
    for (const tz of ['Local', 'Asia//Shanghai', './Asia/Shanghai', 'Asia/../Shanghai', '/Asia/Shanghai', 'Asia/Shanghai/', 'Asia/Shang hai', 'A'.repeat(65)]) {
      expect(validateWindow({ ...ok, tz }, NOW)).toEqual(['maintenance.errors.tz'])
    }
  })
})

describe('summaries', () => {
  it('tells recurring silences apart', () => {
    expect(isRecurring({ recur: 'daily' })).toBe(true)
    expect(isRecurring({ recur: '' })).toBe(false)
  })

  it('names weekdays from Monday', () => {
    expect(weekdayNames('en')).toEqual(['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'])
  })

  it('summarises weekly, daily and overnight windows', () => {
    expect(windowSummary(silence({}), 'en')).toEqual({ days: ['Mon', 'Fri'], start: '16:00', end: '18:00', overnight: false })
    expect(windowSummary(silence({ recur: 'daily', weekdays: 0, start_minute: 1380, duration_min: 120 }), 'en')).toEqual({
      days: null, start: '23:00', end: '01:00', overnight: true,
    })
    expect(windowSummary(silence({ recur: 'daily', weekdays: 0, start_minute: 0, duration_min: 1440 }), 'en')).toEqual({
      days: null, start: '00:00', end: '00:00', overnight: true,
    })
  })
})
