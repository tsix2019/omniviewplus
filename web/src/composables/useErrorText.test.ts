import { describe, expect, it } from 'vitest'
import { ApiError } from '@/api/client'
import { errorText } from './useErrorText'

describe('errorText', () => {
  it('explains a request that timed out', () => {
    expect(errorText(new ApiError(0, 'timeout', 'aborted'))).toBe('The hub did not answer in time. Check your connection and try again.')
  })
})
