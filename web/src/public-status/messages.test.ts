import { describe, expect, it } from 'vitest'
import { formatMessage, MESSAGES, pickLocale } from './messages'

describe('public status messages', () => {
  it('has the same keys in both languages', () => {
    expect(Object.keys(MESSAGES['zh-CN']).sort()).toEqual(Object.keys(MESSAGES.en).sort())
  })
  it('uses the same placeholders in both languages', () => {
    const placeholders = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort()
    for (const [k, v] of Object.entries(MESSAGES.en)) expect(placeholders(MESSAGES['zh-CN'][k] ?? ''), k).toEqual(placeholders(v))
  })
  it('picks Chinese for any zh language tag', () => {
    expect(pickLocale(['zh-TW', 'en'])).toBe('zh-CN')
    expect(pickLocale(['de-DE', 'en-US'])).toBe('en')
    expect(pickLocale([])).toBe('en')
  })
  it('fills parameters', () => {
    expect(formatMessage('Updated {time}', { time: 'now' })).toBe('Updated now')
    expect(formatMessage('{a} and {b}', { a: 1 })).toBe('1 and {b}')
  })
})
