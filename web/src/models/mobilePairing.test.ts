import { describe, expect, it } from 'vitest'
import {
  formatCountdown,
  formatPairCode,
  formatUserIds,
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
    expect(parseAppConfig({ user_ids: [3, 'x', 1], relay: 'https://r' })).toEqual({ user_ids: [3, 1], relay: 'https://r' })
  })
  it('parses comma-separated user ids', () => {
    expect(parseUserIds('')).toEqual([])
    expect(parseUserIds(' 3, 1 ,3 ')).toEqual([1, 3])
    expect(parseUserIds('1, x')).toBeNull()
    expect(parseUserIds('0')).toBeNull()
    expect(formatUserIds([1, 3])).toBe('1, 3')
  })
})
