import { describe, expect, it } from 'vitest'
import { emptySilenceForm, formToSilenceInput, fromLocalInput, silenceState, toLocalInput, validateSilenceForm } from './silences'

const NOW = new Date(2027, 0, 15, 10, 30).getTime()
const HOUR = 3_600_000
const ONE_SHOT = { recur: '', weekdays: 0, start_minute: 0, duration_min: 0, tz: 'UTC' }

describe('silence form', () => {
  it('converts datetime-local values in local time', () => {
    expect(toLocalInput(NOW)).toBe('2027-01-15T10:30')
    expect(fromLocalInput('2027-01-15T10:30')).toBe(NOW)
    expect(fromLocalInput('not a date')).toBeNull()
  })

  it('starts now for a preset duration', () => {
    expect(formToSilenceInput({ ...emptySilenceForm(NOW), reason: ' upgrade ' }, NOW)).toEqual({
      scope_type: 'global', scope_value: '', starts_at: 0, ends_at: NOW + 4 * HOUR, reason: 'upgrade', ...ONE_SHOT,
    })
  })

  it('uses explicit start and end times', () => {
    const f = { ...emptySilenceForm(NOW), scope_type: 'device' as const, scope_value: '7', startNow: false, startsAt: '2027-01-16T00:00', duration: 'custom' as const, endsAt: '2027-01-16T06:00' }
    const start = new Date(2027, 0, 16, 0, 0).getTime()
    expect(formToSilenceInput(f, NOW)).toEqual({ scope_type: 'device', scope_value: '7', starts_at: start, ends_at: start + 6 * HOUR, reason: '', ...ONE_SHOT })
  })

  it('validates scope, order and the 366-day limit', () => {
    expect(validateSilenceForm({ ...emptySilenceForm(NOW), scope_type: 'group' }, NOW)).toEqual({ scope_value: { key: 'validation.required' } })
    expect(validateSilenceForm({ ...emptySilenceForm(NOW), duration: 'custom', endsAt: toLocalInput(NOW - HOUR) }, NOW)).toEqual({ endsAt: { key: 'silences.endAfterStart' } })
    expect(validateSilenceForm({ ...emptySilenceForm(NOW), duration: 'custom', endsAt: toLocalInput(NOW + 400 * 24 * HOUR) }, NOW)).toEqual({ endsAt: { key: 'silences.tooLong' } })
    expect(validateSilenceForm({ ...emptySilenceForm(NOW), startNow: false, startsAt: '' }, NOW)).toEqual({ startsAt: { key: 'validation.required' } })
  })

  it('tells active from scheduled', () => {
    const s = { id: 1, scope_type: 'global' as const, scope_value: '', starts_at: NOW + HOUR, ends_at: NOW + 2 * HOUR, reason: '', created_by: 'a', created_at: 1, ...ONE_SHOT, recur: '' as const, active: false }
    expect(silenceState(s, NOW)).toBe('scheduled')
    expect(silenceState(s, NOW + HOUR)).toBe('active')
    // The hub's active flag is a snapshot from the list request.
    expect(silenceState({ ...s, active: true }, NOW)).toBe('active')
    expect(silenceState({ ...s, active: true }, NOW + 2 * HOUR)).toBe('ended')
    expect(silenceState(s, NOW + 3 * HOUR)).toBe('ended')
  })

  it('takes the state of a recurring silence from the hub', () => {
    const w = { id: 1, scope_type: 'global' as const, scope_value: '', starts_at: NOW - HOUR, ends_at: 0, reason: '', created_by: 'a', created_at: 1, recur: 'daily' as const, weekdays: 0, start_minute: 0, duration_min: 60, tz: 'UTC', active: false }
    expect(silenceState(w, NOW)).toBe('scheduled')
    expect(silenceState({ ...w, active: true }, NOW)).toBe('active')
    expect(silenceState({ ...w, active: true, ends_at: NOW - 1 }, NOW)).toBe('ended')
  })

  it('counts the reason in bytes, as the hub does', () => {
    // 67 CJK characters are 201 bytes in UTF-8.
    expect(validateSilenceForm({ ...emptySilenceForm(NOW), reason: '维'.repeat(67) }, NOW)).toEqual({ reason: { key: 'validation.maxBytes', params: { max: 200 } } })
    expect(validateSilenceForm({ ...emptySilenceForm(NOW), reason: '维'.repeat(66) }, NOW)).toEqual({})
  })
})
