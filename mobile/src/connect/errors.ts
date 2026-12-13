import { apiErrorKey } from '@/api/errorKey';
import { isApiError } from '@/api/errors';

export type ConnectMode = 'pair' | 'login';

/**
 * The user kept the session already signed in at this address instead of the
 * other user's session a pairing link would have put in its place (review
 * Minor 1). The new session was revoked on the hub.
 */
export class PairingDeclinedError extends Error {
  constructor() {
    super('pairing declined: the signed-in session was kept');
    Object.setPrototypeOf(this, PairingDeclinedError.prototype);
    this.name = 'PairingDeclinedError';
  }
}

/**
 * The language-pack key explaining why adding a hub failed. Hub codes map to
 * errors.<code> through apiErrorKey (invalid_pair_code, too_many_devices,
 * password_login_disabled …); this adds the two cases that only make sense
 * while adding a hub. `mode` is kept for callers; both modes share the rules.
 */
export function connectErrorKey(err: unknown, _mode: ConnectMode): string {
  if (err instanceof PairingDeclinedError) return 'connect.replaceDeclined';
  if (!isApiError(err)) return 'errors.unknown';
  // A redirect: the address (scheme, host or path) needs fixing.
  if (err.code === 'redirected') return 'errors.redirected';
  // A success status that is not JSON: the address is some other website.
  if (err.kind === 'bad_response') return 'errors.not_hub';
  // The hub has no such route: it predates the mobile API.
  if (err.kind === 'http' && (err.status === 404 || err.status === 405)) return 'errors.hub_too_old';
  return apiErrorKey(err);
}

/** The password was right but the account needs a TOTP code. */
export function needsTotp(err: unknown): boolean {
  return isApiError(err) && err.code === 'totp_required';
}
