import { describe, expect, it } from 'vitest'
import { ApiError } from '@/api/client'
import { errorText } from './useErrorText'

describe('errorText', () => {
  it('explains a request that timed out', () => {
    expect(errorText(new ApiError(0, 'timeout', 'aborted'))).toBe('The hub did not answer in time. Check your connection and try again.')
  })

  it('shows the reason from the hub for a generic bad request, which has no key of its own', () => {
    const err = new ApiError(400, 'bad_request', 'recover_threshold must be below threshold for op ">"')
    expect(errorText(err)).toBe('The request was not accepted: recover_threshold must be below threshold for op ">"')
    expect(errorText(new ApiError(400, 'bad_request', ''))).toBe('The request was not accepted. Check the values you entered.')
  })

  it('keeps the localized text for codes that have one', () => {
    expect(errorText(new ApiError(400, 'invalid_totp', 'bad code'))).toBe('The verification code is not valid.')
    expect(errorText(new ApiError(400, 'some_new_code', 'hub says why'))).toBe('hub says why')
    expect(errorText(new ApiError(400, 'bad_request', 'too many series (400 > 300)'))).toBe('Too many series to show at once. Narrow the selection.')
  })
})
