import { describe, expect, it } from 'vitest'
import {
  MOBILE_PLATFORMS,
  PAIR_TTL_MS,
  formatCountdown,
  formatPairCode,
  formatUserIds,
  hubNow,
  newDeviceSince,
  parseAppConfig,
  parseUserIds,
  secondsLeft,
  type MobileDevice,
} from './mobilePairing'

const phone = (id: number, createdAt: number): MobileDevice => ({
  id, name: `p${id}`, platform: 'android', app_version: '', last_seen: 0, created_at: createdAt,
  push_enabled: false, push_provider: '', push_min_severity: 'warning', push_privacy: 'full', current: false,
})

describe('pairing code and countdown', () => {
  it('groups the code in fours', () => {
    expect(formatPairCode('12345678')).toBe('1234 5678')
    expect(formatPairCode('123')).toBe('123')
  })
  it('counts down in whole seconds and never below zero', () => {
    expect(secondsLeft(10_000, 0)).toBe(10)
    expect(secondsLeft(10_000, 9_001)).toBe(1)
    expect(secondsLeft(10_000, 10_000)).toBe(0)
    expect(secondsLeft(10_000, 12_000)).toBe(0)
  })
  it('formats m:ss', () => {
    expect(formatCountdown(300)).toBe('5:00')
    expect(formatCountdown(65)).toBe('1:05')
    expect(formatCountdown(0)).toBe('0:00')
  })
})

describe('hub time', () => {
  // The panel counts down and compares created_at on the hub's clock: the hub
  // issued the code at expires_at - PAIR_TTL_MS (or said what time it was),
  // and only the local time elapsed since the response counts.
  const expiresAt = 1_790_000_300_000
  const issued = expiresAt - PAIR_TTL_MS

  it('starts at the hub time of issue whatever the browser clock says', () => {
    for (const skew of [0, 3_600_000, -3_600_000]) {
      const received = issued + skew
      expect(hubNow({ expires_at: expiresAt }, received, received)).toBe(issued)
      expect(secondsLeft(expiresAt, hubNow({ expires_at: expiresAt }, received, received + 1000))).toBe(299)
      expect(secondsLeft(expiresAt, hubNow({ expires_at: expiresAt }, received, received + PAIR_TTL_MS))).toBe(0)
    }
  })

  it('uses the hub time of the response when the hub gives one', () => {
    expect(hubNow({ expires_at: expiresAt }, 5, 5, issued + 30_000)).toBe(issued + 30_000)
    expect(secondsLeft(expiresAt, hubNow({ expires_at: expiresAt }, 5, 1005, issued + 30_000))).toBe(269)
  })

  it('never runs backwards when the browser clock does', () => {
    expect(hubNow({ expires_at: expiresAt }, 10_000, 4_000)).toBe(issued)
  })
})

describe('newDeviceSince', () => {
  it('finds the phone that appeared during pairing', () => {
    const before = [phone(1, 100)]
    expect(newDeviceSince(before, [phone(1, 100)], 500)).toBeNull()
    expect(newDeviceSince(before, [phone(1, 100), phone(2, 600)], 500)?.id).toBe(2)
    expect(newDeviceSince(before, [phone(1, 100), phone(3, 400)], 500)).toBeNull() // older than the code
  })
})

describe('app channel config', () => {
  it('fills in defaults', () => {
    expect(parseAppConfig(undefined)).toEqual({ user_ids: [], relay: '' })
    expect(parseAppConfig({})).toEqual({ user_ids: [], relay: '' })
    expect(parseAppConfig(null)).toEqual({ user_ids: [], relay: '' })
    expect(parseAppConfig('x')).toEqual({ user_ids: [], relay: '' })
    expect(parseAppConfig([1, 2])).toEqual({ user_ids: [], relay: '' })
  })
  it('reads each field on its own', () => {
    expect(parseAppConfig({ relay: 'https://r' })).toEqual({ user_ids: [], relay: 'https://r' })
    expect(parseAppConfig({ user_ids: [2] })).toEqual({ user_ids: [2], relay: '' })
    expect(parseAppConfig({ user_ids: 2, relay: 7 })).toEqual({ user_ids: [], relay: '' })
  })
  it('ignores unknown fields', () => {
    expect(parseAppConfig({ user_ids: [1], relay: '', token: 'secret', extra: { a: 1 } })).toEqual({ user_ids: [1], relay: '' })
  })
  it('keeps only positive safe integer ids, once each and sorted', () => {
    expect(parseAppConfig({ user_ids: [3, 'x', 1], relay: 'https://r' })).toEqual({ user_ids: [1, 3], relay: 'https://r' })
    expect(parseAppConfig({ user_ids: [0, -1, 1.5, 2, 2, Number.MAX_SAFE_INTEGER + 1, null, '4'] }).user_ids).toEqual([2])
  })
  it('parses comma-separated user ids', () => {
    expect(parseUserIds('')).toEqual([])
    expect(parseUserIds(' 3, 1 ,3 ')).toEqual([1, 3])
    expect(parseUserIds('1, x')).toBeNull()
    expect(parseUserIds('0')).toBeNull()
    expect(formatUserIds([1, 3])).toBe('1, 3')
  })
  it('refuses ids that are not positive safe integers', () => {
    expect(parseUserIds('-1')).toBeNull()
    expect(parseUserIds('1.5')).toBeNull()
    expect(parseUserIds('00')).toBeNull()
    expect(parseUserIds(String(Number.MAX_SAFE_INTEGER))).toEqual([Number.MAX_SAFE_INTEGER])
    expect(parseUserIds('99999999999999999999')).toBeNull()
    expect(parseUserIds(`${Number.MAX_SAFE_INTEGER + 1}`)).toBeNull()
  })
  it('skips empty parts', () => {
    expect(parseUserIds('1,,2,')).toEqual([1, 2])
  })
  it('accepts the full-width comma of Chinese input', () => {
    expect(parseUserIds('3\uFF0C1')).toEqual([1, 3])
  })
})

describe('platforms', () => {
  it('lists the platforms a phone can report', () => {
    expect(MOBILE_PLATFORMS).toEqual(['ios', 'android'])
  })
})
