import { describe, expect, it } from 'vitest'
import { qrMatrix, qrPath } from './qr'

describe('qrMatrix', () => {
  it('encodes a square matrix with a two-module quiet zone', () => {
    const m = qrMatrix('otpauth://totp/OmniViewPlus:admin?secret=JBSWY3DPEHPK3PXP&issuer=OmniViewPlus')
    expect(m.length).toBeGreaterThanOrEqual(25)
    expect(m.every((row) => row.length === m.length)).toBe(true)
    expect(m[0]!.some(Boolean)).toBe(false) // quiet zone
    expect(m[1]!.some(Boolean)).toBe(false)
    expect(m[2]!.slice(2, 9)).toEqual([true, true, true, true, true, true, true]) // top edge of the finder pattern
  })
})

describe('qrPath', () => {
  it('draws one square per dark module', () => {
    expect(qrPath([[true, false], [false, true]])).toBe('M0 0h1v1h-1zM1 1h1v1h-1z')
    expect(qrPath([[false]])).toBe('')
  })
})
