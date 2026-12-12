import type { Schemas } from '@/api/types'

export type TrafficStatus = Schemas['TrafficStatus']
export type TrafficPlan = Schemas['TrafficPlan']
export type TrafficPlanInput = Schemas['TrafficPlanInput']
export type TrafficCycle = Schemas['TrafficCycle']
export type CycleKind = TrafficPlan['cycle_kind']
export type Direction = TrafficPlan['direction']

export const GIB = 1024 ** 3
// MAX_BYTES is the hub's cap on quota_bytes and calibrate used_bytes (2^53).
export const MAX_BYTES = 2 ** 53
export const CYCLE_KINDS: CycleKind[] = ['monthly', 'days', 'manual']
export const DIRECTIONS: Direction[] = ['both', 'rx', 'tx', 'max']
export const HISTORY_LIMIT = 12

// Byte limits of the free-text fields (hub/traffic/routes.go): the trimmed
// value, and the raw value before the hub cleans it.
const MAX_IFACE_BYTES = 128
const MAX_PRICE_BYTES = 64
const MAX_TZ_BYTES = 64
const MAX_RAW_BYTES = 1024

// PlanOrigin remembers what the form was filled from, so that saving an
// edited plan sends back the stored values the user left alone instead of
// their rounded form values: the anchor (date inputs drop the time of day),
// the expiry, and the quota (shown with two decimals in GiB).
export interface PlanOrigin {
  cycleKind: CycleKind
  anchorDate: string
  expiresDate: string
  expiresAt: number | undefined
  quotaGiB: number
  quotaBytes: number
}

export interface PlanForm {
  iface: string
  cycleKind: CycleKind
  cycleDay: number
  cycleDays: number
  // YYYY-MM-DD in the browser's zone. Unused for monthly. Empty or left as
  // filled in, it is not sent: the hub then keeps the stored anchor for the
  // same cycle kind and starts the cycle now for another kind.
  anchorDate: string
  tz: string
  quotaGiB: number // 0 = no quota
  direction: Direction
  expiresDate: string // YYYY-MM-DD; empty = no expiry
  price: string
  origin: PlanOrigin | null // null for a new plan
}

function pad(n: number): string {
  return String(n).padStart(2, '0')
}

// GO_SPACE is Unicode White_Space, the set Go's strings.TrimSpace removes.
// String.prototype.trim also removes U+FEFF, which the hub keeps and counts.
const GO_SPACE = '[\\t\\n\\v\\f\\r \\u0085\\u00A0\\u1680\\u2000-\\u200A\\u2028\\u2029\\u202F\\u205F\\u3000]'
const GO_TRIM = new RegExp(`^${GO_SPACE}+|${GO_SPACE}+$`, 'g')

// goTrimSpace trims like the hub's strings.TrimSpace.
export function goTrimSpace(s: string): string {
  return s.replace(GO_TRIM, '')
}

// utf8Length counts the bytes of s in UTF-8, the way the hub limits text.
export function utf8Length(s: string): number {
  return new TextEncoder().encode(s).length
}

// dateInput formats Unix ms as the value of an <input type="date"> in the
// browser's zone; 0 and undefined give an empty string.
export function dateInput(ms: number | undefined): string {
  if (!ms) return ''
  const d = new Date(ms)
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`
}

// parseDateInput reads YYYY-MM-DD as local midnight; null when malformed or
// when the day does not exist (2027-02-30).
export function parseDateInput(s: string): number | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s)
  if (!m) return null
  const year = Number(m[1])
  const month = Number(m[2]) - 1
  const day = Number(m[3])
  const d = new Date(year, month, day)
  return d.getFullYear() === year && d.getMonth() === month && d.getDate() === day ? d.getTime() : null
}

export function emptyPlanForm(tz: string): PlanForm {
  return {
    iface: '', cycleKind: 'monthly', cycleDay: 1, cycleDays: 30, anchorDate: '', tz,
    quotaGiB: 0, direction: 'both', expiresDate: '', price: '', origin: null,
  }
}

export function planToForm(p: TrafficPlan): PlanForm {
  const anchorDate = p.cycle_kind === 'monthly' ? '' : dateInput(p.anchor_at)
  const expiresDate = dateInput(p.expires_at)
  const quotaGiB = Math.round((p.quota_bytes / GIB) * 100) / 100
  return {
    iface: p.iface,
    cycleKind: p.cycle_kind,
    cycleDay: p.cycle_day,
    cycleDays: p.cycle_days,
    anchorDate,
    tz: p.tz,
    quotaGiB,
    direction: p.direction,
    expiresDate,
    price: p.price,
    origin: { cycleKind: p.cycle_kind, anchorDate, expiresDate, expiresAt: p.expires_at, quotaGiB, quotaBytes: p.quota_bytes },
  }
}

// anchorToSend is the anchor date the form would send: only one the user
// changed. Nothing for monthly plans, for an empty field, or for the date
// the form was filled with, whatever the cycle kind: the hub then keeps the
// exact stored anchor (same kind) or starts the cycle now (another kind).
function anchorToSend(f: PlanForm): string | null {
  if (f.cycleKind === 'monthly' || f.anchorDate === '') return null
  if (f.origin && f.origin.anchorDate === f.anchorDate) return null
  return f.anchorDate
}

export function formToInput(f: PlanForm): TrafficPlanInput {
  const o = f.origin
  const input: TrafficPlanInput = {
    iface: goTrimSpace(f.iface),
    cycle_kind: f.cycleKind,
    // Only the cycle field of the chosen kind; the other is sent as 0, which
    // the hub reads as its default. A leftover value of another kind could
    // be out of range and make the hub refuse the whole plan.
    cycle_day: f.cycleKind === 'monthly' ? f.cycleDay : 0,
    cycle_days: f.cycleKind === 'days' ? f.cycleDays : 0,
    tz: goTrimSpace(f.tz),
    quota_bytes: o && f.quotaGiB === o.quotaGiB ? o.quotaBytes : Math.round(f.quotaGiB * GIB),
    direction: f.direction,
    price: goTrimSpace(f.price),
  }
  const anchor = anchorToSend(f)
  if (anchor !== null) {
    const at = parseDateInput(anchor)
    if (at !== null) input.anchor_at = at
  }
  if (o && o.expiresAt !== undefined && f.expiresDate === o.expiresDate) {
    input.expires_at = o.expiresAt
  } else if (f.expiresDate !== '') {
    const at = parseDateInput(f.expiresDate)
    if (at !== null) input.expires_at = at
  }
  return input
}

function intIn(n: number, min: number, max: number): boolean {
  return Number.isInteger(n) && n >= min && n <= max
}

// textTooLong applies the hub's two byte limits: max after trimming, and
// 1024 for the raw value.
function textTooLong(s: string, max: number): boolean {
  return utf8Length(s) > MAX_RAW_BYTES || utf8Length(goTrimSpace(s)) > max
}

// validatePlanForm mirrors the hub's checks (hub/traffic/routes.go) and
// returns i18n keys; an empty list means the form can be sent.
export function validatePlanForm(f: PlanForm, now: number): string[] {
  const errors: string[] = []
  if (f.cycleKind === 'monthly' && !intIn(f.cycleDay, 1, 31)) errors.push('traffic.errors.cycleDay')
  if (f.cycleKind === 'days' && !intIn(f.cycleDays, 1, 366)) errors.push('traffic.errors.cycleDays')
  if (typeof f.quotaGiB !== 'number' || gibToBytes(f.quotaGiB) === null) errors.push('traffic.errors.quota')
  const anchor = anchorToSend(f)
  if (anchor !== null) {
    const at = parseDateInput(anchor)
    // The hub refuses a negative anchor, and reads 0 as "not set".
    if (at === null || at <= 0 || at > now) errors.push('traffic.errors.anchor')
  }
  if (f.expiresDate !== '') {
    // expires_at has a minimum of 1: a day before 1970 is refused.
    const at = parseDateInput(f.expiresDate)
    if (at === null || at <= 0) errors.push('traffic.errors.expires')
  }
  const tz = goTrimSpace(f.tz)
  if (tz === '' || utf8Length(tz) > MAX_TZ_BYTES) errors.push('traffic.errors.tz')
  if (textTooLong(f.price, MAX_PRICE_BYTES)) errors.push('traffic.errors.price')
  if (textTooLong(f.iface, MAX_IFACE_BYTES)) errors.push('traffic.errors.iface')
  return errors
}

export interface UsageView {
  used: number
  rx: number
  tx: number
  quota: number
  pct: number | null
  daysLeft: number | null
  start: number
  end: number | null
}

export function usageView(s: TrafficStatus): UsageView | null {
  if (!s.configured || !s.plan || !s.usage) return null
  const u = s.usage
  return {
    used: u.used_bytes,
    rx: Math.max(0, u.rx_bytes + u.adj_rx_bytes),
    tx: Math.max(0, u.tx_bytes + u.adj_tx_bytes),
    quota: s.plan.quota_bytes,
    pct: u.quota_pct ?? null,
    daysLeft: u.days_left ?? null,
    start: u.cycle_start,
    end: u.cycle_end ?? null,
  }
}

// historyBars turns the newest-first API list into bars, oldest on the left.
// The first item of the API's first page is the current cycle, so it is the
// rightmost bar.
export function historyBars(items: TrafficCycle[], locale: string): { categories: string[]; values: number[] } {
  const fmt = new Intl.DateTimeFormat(locale, { year: '2-digit', month: 'short', day: 'numeric' })
  const ordered = [...items].reverse()
  return { categories: ordered.map((c) => fmt.format(new Date(c.cycle_start))), values: ordered.map((c) => c.used_bytes) }
}

export function canReset(plan: TrafficPlan): boolean {
  return plan.cycle_kind !== 'monthly'
}

// gibToBytes converts a GiB amount to whole bytes; null when it is not a
// number, negative, or above the hub's 2^53 cap.
export function gibToBytes(gib: number): number | null {
  if (!Number.isFinite(gib) || gib < 0) return null
  const bytes = Math.round(gib * GIB)
  return bytes <= MAX_BYTES ? bytes : null
}
