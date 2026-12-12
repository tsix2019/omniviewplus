import type { Silence, SilenceInput } from '@/api/types'
import type { ScopeType } from './rules'
import { maxBytes, required, type FormErrors } from './validation'

export type SilenceDuration = '1h' | '4h' | '24h' | '7d' | 'custom'
export const SILENCE_DURATIONS: readonly SilenceDuration[] = ['1h', '4h', '24h', '7d', 'custom']

const HOUR = 3_600_000
const DURATION_MS: Record<Exclude<SilenceDuration, 'custom'>, number> = { '1h': HOUR, '4h': 4 * HOUR, '24h': 24 * HOUR, '7d': 7 * 24 * HOUR }
const MAX_MS = 366 * 24 * HOUR

export interface SilenceForm {
  scope_type: ScopeType
  scope_value: string
  startNow: boolean
  startsAt: string
  duration: SilenceDuration
  endsAt: string
  reason: string
}

const pad = (n: number) => String(n).padStart(2, '0')

export function toLocalInput(ms: number): string {
  const d = new Date(ms)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

export function fromLocalInput(s: string): number | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})$/.exec(s.trim())
  if (!m) return null
  const ms = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]), Number(m[4]), Number(m[5])).getTime()
  return Number.isFinite(ms) ? ms : null
}

export function emptySilenceForm(now: number): SilenceForm {
  return { scope_type: 'global', scope_value: '', startNow: true, startsAt: toLocalInput(now), duration: '4h', endsAt: toLocalInput(now + 4 * HOUR), reason: '' }
}

function window(f: SilenceForm, now: number): { start: number | null; end: number | null } {
  const start = f.startNow ? now : fromLocalInput(f.startsAt)
  if (start === null) return { start, end: null }
  const end = f.duration === 'custom' ? fromLocalInput(f.endsAt) : start + DURATION_MS[f.duration]
  return { start, end }
}

export function formToSilenceInput(f: SilenceForm, now: number): SilenceInput {
  const { start, end } = window(f, now)
  return {
    scope_type: f.scope_type,
    scope_value: f.scope_type === 'global' ? '' : f.scope_value.trim(),
    starts_at: f.startNow ? 0 : (start ?? 0),
    ends_at: end ?? 0,
    reason: f.reason.trim(),
    // The form creates one-shot silences only; recurring windows are not editable here yet.
    recur: '',
    weekdays: 0,
    start_minute: 0,
    duration_min: 0,
    tz: 'UTC',
  }
}

export function validateSilenceForm(f: SilenceForm, now: number): FormErrors<'scope_value' | 'startsAt' | 'endsAt' | 'reason'> {
  const e: FormErrors<'scope_value' | 'startsAt' | 'endsAt' | 'reason'> = {}
  if (f.scope_type !== 'global') {
    const scope = required(f.scope_value)
    if (scope) e.scope_value = scope
  }
  // The hub limits the reason to 200 bytes.
  const reason = maxBytes(f.reason.trim(), 200)
  if (reason) e.reason = reason
  const { start, end } = window(f, now)
  if (start === null) {
    e.startsAt = { key: 'validation.required' }
    return e
  }
  if (end === null) e.endsAt = { key: 'validation.required' }
  else if (end <= start || end <= now) e.endsAt = { key: 'silences.endAfterStart' }
  else if (end - start > MAX_MS) e.endsAt = { key: 'silences.tooLong' }
  return e
}

export type SilenceState = 'active' | 'scheduled' | 'ended'

// silenceState combines the hub's `active` flag, a snapshot taken when the
// list was loaded, with the clock. A recurring silence is active only inside
// its window, which only the hub computes; a one-shot silence is active from
// its start to its end. ends_at 0 means a recurring silence never ends.
export function silenceState(s: Silence, now: number): SilenceState {
  if (s.ends_at > 0 && s.ends_at <= now) return 'ended'
  if (s.recur !== '') return s.active ? 'active' : 'scheduled'
  return s.active || s.starts_at <= now ? 'active' : 'scheduled'
}
