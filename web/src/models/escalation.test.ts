import { describe, expect, it } from 'vitest'
import { validateEscalation } from './escalation'

describe('validateEscalation', () => {
  it('accepts no escalation and sane values', () => {
    expect(validateEscalation(0, [])).toEqual([])
    expect(validateEscalation(1800, [1, 2])).toEqual([])
    expect(validateEscalation(604800, [])).toEqual([])
    expect(validateEscalation(60, Array.from({ length: 20 }, (_, i) => i + 1))).toEqual([])
  })
  it('rejects bad delays and too many channels', () => {
    expect(validateEscalation(-60, [])).toEqual(['escalation.errors.delay'])
    expect(validateEscalation(604860, [])).toEqual(['escalation.errors.delay'])
    expect(validateEscalation(90.5, [])).toEqual(['escalation.errors.delay'])
    expect(validateEscalation(60, Array.from({ length: 21 }, (_, i) => i + 1))).toEqual(['escalation.errors.channels'])
  })
})
