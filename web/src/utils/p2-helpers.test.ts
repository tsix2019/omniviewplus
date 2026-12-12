import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import { useAuthStore } from '@/stores/auth'
import { signInAs } from '@/test/session'
import { DASH, formatDate } from './format'
import { localTimeZone, timeZones } from './timezones'

describe('formatDate', () => {
  it('shows only the date and a dash for missing times', () => {
    expect(formatDate(Date.UTC(2027, 0, 15, 12), 'en')).toMatch(/2027/)
    expect(formatDate(Date.UTC(2027, 0, 15, 12), 'en')).not.toMatch(/:/)
    expect(formatDate(0)).toBe(DASH)
    expect(formatDate(null)).toBe(DASH)
    expect(formatDate(Number.NaN)).toBe(DASH)
  })
})

describe('timezones', () => {
  it('always offers UTC first and a local zone', () => {
    expect(timeZones()[0]).toBe('UTC')
    expect(timeZones().filter((z) => z === 'UTC')).toHaveLength(1)
    expect(localTimeZone()).not.toBe('')
  })
})

describe('signInAs', () => {
  it('puts a user with the role into the active auth store', () => {
    setActivePinia(createPinia())
    signInAs('operator', 4)
    const auth = useAuthStore()
    expect(auth.role).toBe('operator')
    expect(auth.user?.id).toBe(4)
    expect(auth.atLeast('viewer')).toBe(true)
    expect(auth.atLeast('admin')).toBe(false)
  })
})
