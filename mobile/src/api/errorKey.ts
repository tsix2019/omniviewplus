import { isApiError } from './errors';

// Language-pack keys follow the web panel (preflight B1): a hub error code
// maps to errors.<code> unchanged, so both clients word the same code the same
// way. These are the hub codes the app has its own text for.
const SERVER_CODES = [
  'unauthorized',
  'forbidden',
  'not_found',
  'internal',
  'invalid_credentials',
  'totp_required',
  'invalid_totp',
  'locked',
  'rate_limited',
  'setup_required',
  'password_change_required',
  'session_required',
  'too_many_streams',
  // Phone routes (phase 4 plan 1).
  'invalid_pair_code',
  'too_many_devices',
  'password_login_disabled',
] as const;

const KNOWN_CODES: ReadonlySet<string> = new Set(SERVER_CODES);

// Failures without a hub code; snake_case like the hub codes.
const LOCAL_KEYS = [
  'errors.unknown',
  'errors.network',
  'errors.timeout',
  'errors.aborted',
  'errors.bad_response',
  'errors.redirected',
];

/** Every language-pack key apiErrorKey can return. */
export const API_ERROR_KEYS: readonly string[] = [
  ...new Set([...SERVER_CODES.map((code) => `errors.${code}`), ...LOCAL_KEYS]),
];

/** True when the app has text of its own for this hub error code. */
export function hasErrorCodeKey(code: string): boolean {
  return KNOWN_CODES.has(code);
}

/** Maps any thrown value to the language-pack key of a message for the user. */
export function apiErrorKey(err: unknown): string {
  if (!isApiError(err)) return 'errors.unknown';
  switch (err.kind) {
    case 'network':
      return 'errors.network';
    case 'timeout':
      return 'errors.timeout';
    case 'aborted':
      return 'errors.aborted';
    case 'bad_response':
      // The client refuses redirects (createApiClient): the address is wrong.
      return err.code === 'redirected' ? 'errors.redirected' : 'errors.bad_response';
    case 'http':
      break;
  }
  if (hasErrorCodeKey(err.code)) return `errors.${err.code}`;
  if (err.status === 401) return 'errors.unauthorized';
  if (err.status === 403) return 'errors.forbidden';
  if (err.status === 404) return 'errors.not_found';
  if (err.status === 429) return 'errors.rate_limited';
  if (err.status >= 500) return 'errors.internal';
  return 'errors.unknown';
}

/**
 * Interpolation values for the message of apiErrorKey(err), as the web panel
 * passes them: Retry-After in seconds and in whole minutes (rounded up, at
 * least 1), e.g. for errors.locked "Try again in {{minutes}} minutes".
 */
export function apiErrorParams(err: unknown): { seconds: number; minutes: number } {
  const seconds = isApiError(err) ? (err.retryAfter ?? 0) : 0;
  return { seconds, minutes: Math.max(1, Math.ceil(seconds / 60)) };
}
