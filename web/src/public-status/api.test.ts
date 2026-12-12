import { describe, expect, it } from 'vitest'
import { parseRetryAfter } from './api'

describe('parseRetryAfter', () => {
  const now = Date.UTC(2026, 11, 12, 4, 0, 0)

  it('reads the delay-seconds the hub sends', () => {
    expect(parseRetryAfter('45', now)).toBe(45)
    expect(parseRetryAfter(' 1 ', now)).toBe(1)
    expect(parseRetryAfter('0', now)).toBe(0)
  })

  it('ignores a missing or malformed value', () => {
    for (const v of [null, '', 'soon', '-5', '1.5', '1e3', '0x10', '45s', 'NaN']) expect(parseRetryAfter(v, now), String(v)).toBeNull()
  })

  it('caps a huge wait at five minutes', () => {
    expect(parseRetryAfter('301', now)).toBe(300)
    expect(parseRetryAfter('999999', now)).toBe(300)
    expect(parseRetryAfter('9'.repeat(400), now)).toBe(300)
  })

  it('accepts an HTTP date, counted from now and capped', () => {
    expect(parseRetryAfter('Sat, 12 Dec 2026 04:00:30 GMT', now)).toBe(30)
    expect(parseRetryAfter('Sat, 12 Dec 2026 03:59:00 GMT', now)).toBe(0)
    expect(parseRetryAfter('Sun, 13 Dec 2026 04:00:00 GMT', now)).toBe(300)
    expect(parseRetryAfter('Sat, 32 Dec 2026 04:00:00 GMT', now)).toBeNull()
  })
})
