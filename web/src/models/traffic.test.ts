import { describe, expect, it } from 'vitest'
import {
  canReset,
  dateInput,
  emptyPlanForm,
  formToInput,
  GIB,
  gibToBytes,
  historyBars,
  MAX_BYTES,
  parseDateInput,
  planToForm,
  usageView,
  utf8Length,
  validatePlanForm,
  type TrafficCycle,
  type TrafficPlan,
} from './traffic'

const NOW = new Date(2027, 0, 15, 12, 0).getTime()

function plan(part: Partial<TrafficPlan>): TrafficPlan {
  return {
    iface: 'eth0', cycle_kind: 'days', cycle_day: 1, cycle_days: 30, anchor_at: new Date(2027, 0, 3).getTime(),
    tz: 'Asia/Shanghai', quota_bytes: 512 * GIB, direction: 'max', price: '$5/mo', updated_at: 1, ...part,
  }
}

function cycle(start: number, used: number): TrafficCycle {
  return { cycle_start: start, rx_bytes: used, tx_bytes: 0, adj_rx_bytes: 0, adj_tx_bytes: 0, used_bytes: used }
}

describe('dates', () => {
  it('round-trips a local calendar day', () => {
    const ms = parseDateInput('2027-01-03')
    expect(ms).toBe(new Date(2027, 0, 3).getTime())
    expect(dateInput(ms ?? 0)).toBe('2027-01-03')
    expect(dateInput(0)).toBe('')
    expect(dateInput(undefined)).toBe('')
  })
  it('rejects malformed or impossible dates', () => {
    expect(parseDateInput('')).toBeNull()
    expect(parseDateInput('2027-1-3')).toBeNull()
    expect(parseDateInput('2027-02-30')).toBeNull()
  })
})

describe('plan form', () => {
  it('starts with a monthly plan without quota', () => {
    expect(emptyPlanForm('UTC')).toEqual({
      iface: '', cycleKind: 'monthly', cycleDay: 1, cycleDays: 30, anchorDate: '', tz: 'UTC',
      quotaGiB: 0, direction: 'both', expiresDate: '', price: '', origin: null,
    })
  })

  it('converts a plan to the form and back without moving anything', () => {
    const p = plan({ expires_at: new Date(2027, 5, 30).getTime() })
    const f = planToForm(p)
    expect(f).toMatchObject({ iface: 'eth0', cycleKind: 'days', cycleDays: 30, anchorDate: '2027-01-03', quotaGiB: 512, direction: 'max', expiresDate: '2027-06-30', price: '$5/mo' })
    // The unchanged anchor is omitted: the hub keeps it for the same cycle kind.
    expect(formToInput(f)).toEqual({
      iface: 'eth0', cycle_kind: 'days', cycle_day: 0, cycle_days: 30, tz: 'Asia/Shanghai',
      quota_bytes: 512 * GIB, direction: 'max', expires_at: p.expires_at, price: '$5/mo',
    })
  })

  it('keeps an anchor, an expiry and a quota that are not on a day or GiB boundary', () => {
    const anchor = new Date(2027, 0, 3, 14, 37).getTime()
    const expires = new Date(2027, 5, 30, 9, 15).getTime()
    const p = plan({ cycle_kind: 'manual', anchor_at: anchor, expires_at: expires, quota_bytes: 1_000_000_000 })
    const f = planToForm(p)
    expect(f.quotaGiB).toBe(0.93)
    const input = formToInput(f)
    expect(input.anchor_at).toBeUndefined()
    expect(input.expires_at).toBe(expires)
    expect(input.quota_bytes).toBe(1_000_000_000)
    // Edited values are sent as the user entered them.
    expect(formToInput({ ...f, anchorDate: '2027-01-05' }).anchor_at).toBe(new Date(2027, 0, 5).getTime())
    expect(formToInput({ ...f, expiresDate: '2027-07-01' }).expires_at).toBe(new Date(2027, 6, 1).getTime())
    expect(formToInput({ ...f, expiresDate: '' }).expires_at).toBeUndefined()
    expect(formToInput({ ...f, quotaGiB: 1 }).quota_bytes).toBe(GIB)
  })

  it('sends an anchor only when the date was changed, whatever the cycle kind', () => {
    const f = planToForm(plan({ cycle_kind: 'days', anchor_at: new Date(2027, 0, 3, 14, 37).getTime() }))
    // The hub keeps the anchor for the same kind and starts now for another.
    expect(formToInput({ ...f, cycleKind: 'manual' }).anchor_at).toBeUndefined()
    expect(formToInput({ ...f, cycleKind: 'manual', anchorDate: '' }).anchor_at).toBeUndefined()
    expect(formToInput({ ...f, cycleKind: 'manual', anchorDate: '2027-01-04' }).anchor_at).toBe(new Date(2027, 0, 4).getTime())
  })

  it('omits the anchor for monthly plans and when left empty, and the expiry when empty', () => {
    const f = { ...emptyPlanForm('UTC'), anchorDate: '2027-01-03', quotaGiB: 1.5 }
    const input = formToInput(f)
    expect(input.anchor_at).toBeUndefined()
    expect(input.expires_at).toBeUndefined()
    expect(input.quota_bytes).toBe(Math.round(1.5 * GIB))
    expect(formToInput({ ...f, cycleKind: 'manual', anchorDate: '' }).anchor_at).toBeUndefined()
    expect(planToForm(plan({ cycle_kind: 'monthly' })).anchorDate).toBe('')
  })

  it('sends only the cycle field of the chosen kind, the other as 0 (the default)', () => {
    const f = { ...emptyPlanForm('UTC'), cycleDay: 0, cycleDays: 999 }
    expect(formToInput({ ...f, cycleDay: 15 })).toMatchObject({ cycle_day: 15, cycle_days: 0 })
    expect(formToInput({ ...f, cycleKind: 'days', cycleDays: 7 })).toMatchObject({ cycle_day: 0, cycle_days: 7 })
    expect(formToInput({ ...f, cycleKind: 'manual' })).toMatchObject({ cycle_day: 0, cycle_days: 0 })
    expect(validatePlanForm({ ...f, cycleKind: 'manual' }, NOW)).toEqual([])
  })

  it('validates ranges and dates', () => {
    const ok = emptyPlanForm('UTC')
    expect(validatePlanForm(ok, NOW)).toEqual([])
    expect(validatePlanForm({ ...ok, cycleDay: 0 }, NOW)).toEqual(['traffic.errors.cycleDay'])
    expect(validatePlanForm({ ...ok, cycleKind: 'days', cycleDays: 400 }, NOW)).toEqual(['traffic.errors.cycleDays'])
    expect(validatePlanForm({ ...ok, quotaGiB: -1 }, NOW)).toEqual(['traffic.errors.quota'])
    expect(validatePlanForm({ ...ok, cycleKind: 'manual', anchorDate: '2027-02-01' }, NOW)).toEqual(['traffic.errors.anchor'])
    expect(validatePlanForm({ ...ok, expiresDate: 'soon' }, NOW)).toEqual(['traffic.errors.expires'])
    expect(validatePlanForm({ ...ok, tz: '' }, NOW)).toEqual(['traffic.errors.tz'])
    expect(validatePlanForm({ ...ok, price: 'x'.repeat(65) }, NOW)).toEqual(['traffic.errors.price'])
  })

  it('rejects an empty number field', () => {
    const ok = emptyPlanForm('UTC')
    const blank = '' as unknown as number
    expect(validatePlanForm({ ...ok, quotaGiB: blank }, NOW)).toEqual(['traffic.errors.quota'])
    expect(validatePlanForm({ ...ok, cycleDay: blank }, NOW)).toEqual(['traffic.errors.cycleDay'])
  })

  it('counts the free-text limits in UTF-8 bytes after trimming, like the hub', () => {
    const ok = emptyPlanForm('UTC')
    expect(utf8Length('€')).toBe(3)
    expect(validatePlanForm({ ...ok, price: `  ${'x'.repeat(64)}  ` }, NOW)).toEqual([])
    expect(validatePlanForm({ ...ok, price: '€'.repeat(22) }, NOW)).toEqual(['traffic.errors.price'])
    expect(validatePlanForm({ ...ok, price: '€'.repeat(21) }, NOW)).toEqual([])
    expect(validatePlanForm({ ...ok, iface: 'e'.repeat(128) }, NOW)).toEqual([])
    expect(validatePlanForm({ ...ok, iface: 'é'.repeat(65) }, NOW)).toEqual(['traffic.errors.iface'])
    // The hub refuses more than 1024 raw bytes before it trims anything.
    expect(validatePlanForm({ ...ok, price: `${' '.repeat(1024)}x` }, NOW)).toEqual(['traffic.errors.price'])
    expect(validatePlanForm({ ...ok, iface: `${' '.repeat(1024)}x` }, NOW)).toEqual(['traffic.errors.iface'])
  })

  it('trims only the white space Go trims, so a byte order mark still counts', () => {
    const ok = emptyPlanForm('UTC')
    const price = `\uFEFF${'x'.repeat(62)}\uFEFF`
    expect(price.trim()).toHaveLength(62)
    expect(validatePlanForm({ ...ok, price }, NOW)).toEqual(['traffic.errors.price'])
    expect(validatePlanForm({ ...ok, price: `\u3000\u00A0${'x'.repeat(64)}\u2028\t` }, NOW)).toEqual([])
    expect(formToInput({ ...ok, iface: '\uFEFFeth0 ' }).iface).toBe('\uFEFFeth0')
  })

  it('refuses dates before 1970', () => {
    const ok = emptyPlanForm('UTC')
    expect(validatePlanForm({ ...ok, expiresDate: '1969-12-31' }, NOW)).toEqual(['traffic.errors.expires'])
    expect(validatePlanForm({ ...ok, cycleKind: 'manual', anchorDate: '1969-12-31' }, NOW)).toEqual(['traffic.errors.anchor'])
    expect(validatePlanForm({ ...ok, expiresDate: '1970-01-02' }, NOW)).toEqual([])
  })

  it('caps the quota at 2^53 bytes', () => {
    const ok = emptyPlanForm('UTC')
    expect(MAX_BYTES).toBe(2 ** 53)
    expect(validatePlanForm({ ...ok, quotaGiB: MAX_BYTES / GIB }, NOW)).toEqual([])
    expect(validatePlanForm({ ...ok, quotaGiB: MAX_BYTES / GIB + 0.01 }, NOW)).toEqual(['traffic.errors.quota'])
  })

  it('does not check an anchor it will not send', () => {
    const f = planToForm(plan({ cycle_kind: 'manual', anchor_at: new Date(2027, 0, 20).getTime() }))
    expect(validatePlanForm(f, NOW)).toEqual([])
  })
})

describe('usage', () => {
  it('is null without a plan', () => {
    expect(usageView({ configured: false })).toBeNull()
  })

  it('adds the calibration offsets to rx and tx', () => {
    const v = usageView({
      configured: true,
      plan: plan({}),
      usage: { cycle_start: 10, cycle_end: 20, rx_bytes: 100, tx_bytes: 50, adj_rx_bytes: 25, adj_tx_bytes: -60, used_bytes: 125, quota_pct: 12.5 },
    })
    expect(v).toEqual({ used: 125, rx: 125, tx: 0, quota: 512 * GIB, pct: 12.5, daysLeft: null, start: 10, end: 20 })
  })

  it('orders history oldest first', () => {
    const bars = historyBars([cycle(3e12, 30), cycle(2e12, 20), cycle(1e12, 10)], 'en')
    expect(bars.values).toEqual([10, 20, 30])
    expect(bars.categories).toHaveLength(3)
  })

  it('allows a reset only for days and manual plans', () => {
    expect(canReset(plan({ cycle_kind: 'monthly' }))).toBe(false)
    expect(canReset(plan({ cycle_kind: 'manual' }))).toBe(true)
  })

  it('converts GiB to bytes', () => {
    expect(gibToBytes(2)).toBe(2 * GIB)
    expect(gibToBytes(-1)).toBeNull()
    expect(gibToBytes(Number.NaN)).toBeNull()
    expect(gibToBytes(MAX_BYTES / GIB)).toBe(MAX_BYTES)
    expect(gibToBytes(MAX_BYTES / GIB + 1)).toBeNull()
  })
})
