import { API_ERROR_KEYS, apiErrorKey, apiErrorParams, hasErrorCodeKey } from '../errorKey';
import { ApiError } from '../errors';

// Preflight B1: error keys follow the web panel, errors.<server code> in
// snake_case; the app's own (transport) errors use snake_case too.
describe('apiErrorKey', () => {
  it('maps transport failures', () => {
    expect(apiErrorKey(new ApiError({ kind: 'network' }))).toBe('errors.network');
    expect(apiErrorKey(new ApiError({ kind: 'timeout' }))).toBe('errors.timeout');
    expect(apiErrorKey(new ApiError({ kind: 'aborted' }))).toBe('errors.aborted');
    expect(apiErrorKey(new ApiError({ kind: 'bad_response' }))).toBe('errors.bad_response');
  });

  it('explains a refused redirect (review I2)', () => {
    expect(apiErrorKey(new ApiError({ kind: 'bad_response', code: 'redirected' }))).toBe('errors.redirected');
    expect(API_ERROR_KEYS).toContain('errors.redirected');
  });

  it('maps known server codes to errors.<code>', () => {
    const cases: [number, string][] = [
      [401, 'invalid_credentials'],
      [401, 'totp_required'],
      [401, 'invalid_totp'],
      [429, 'locked'],
      [429, 'rate_limited'],
      [409, 'setup_required'],
      [403, 'password_change_required'],
      [403, 'session_required'],
      [429, 'too_many_streams'],
      [401, 'unauthorized'],
      [403, 'forbidden'],
      [404, 'not_found'],
      [500, 'internal'],
      [401, 'invalid_pair_code'],
      [409, 'too_many_devices'],
      [403, 'password_login_disabled'],
    ];
    for (const [status, code] of cases) {
      expect(apiErrorKey(new ApiError({ kind: 'http', status, code }))).toBe(`errors.${code}`);
    }
  });

  it('falls back on the status for unknown codes', () => {
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 401, code: 'x' }))).toBe('errors.unauthorized');
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 403, code: 'x' }))).toBe('errors.forbidden');
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 404, code: 'x' }))).toBe('errors.not_found');
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 429, code: 'x' }))).toBe('errors.rate_limited');
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 503, code: 'x' }))).toBe('errors.internal');
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 502 }))).toBe('errors.internal');
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 418, code: 'x' }))).toBe('errors.unknown');
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 400, code: 'bad_request' }))).toBe('errors.unknown');
  });

  it('does not treat inherited object keys as codes', () => {
    expect(hasErrorCodeKey('constructor')).toBe(false);
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 418, code: 'toString' }))).toBe('errors.unknown');
  });

  it('handles values that are not ApiError', () => {
    expect(apiErrorKey(new Error('boom'))).toBe('errors.unknown');
    expect(apiErrorKey(undefined)).toBe('errors.unknown');
  });

  it('lists every key it can return', () => {
    expect(hasErrorCodeKey('locked')).toBe(true);
    expect(hasErrorCodeKey('nope')).toBe(false);
    expect(API_ERROR_KEYS).toContain('errors.unknown');
    expect(API_ERROR_KEYS).toContain('errors.locked');
    expect(API_ERROR_KEYS).toContain('errors.bad_response');
    expect(new Set(API_ERROR_KEYS).size).toBe(API_ERROR_KEYS.length);
    for (const key of API_ERROR_KEYS) expect(key).toMatch(/^errors\.[a-z][a-z0-9_]*$/);
  });
});

describe('apiErrorParams', () => {
  it('turns Retry-After into whole minutes, at least 1 (preflight A8, B7)', () => {
    const locked = (retryAfter: number | null) => new ApiError({ kind: 'http', status: 429, code: 'locked', retryAfter });
    expect(apiErrorParams(locked(900))).toEqual({ seconds: 900, minutes: 15 });
    expect(apiErrorParams(locked(61))).toEqual({ seconds: 61, minutes: 2 });
    expect(apiErrorParams(locked(5))).toEqual({ seconds: 5, minutes: 1 });
    expect(apiErrorParams(locked(null))).toEqual({ seconds: 0, minutes: 1 });
    expect(apiErrorParams(new Error('boom'))).toEqual({ seconds: 0, minutes: 1 });
  });
});
