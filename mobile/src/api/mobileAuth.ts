import type { ApiClient } from './client';
import { ApiError } from './errors';
import type { MobileLoginBody, MobilePairCompleteBody, Role } from './types';

export type MobilePlatform = 'ios' | 'android';

export interface MobileDeviceInfo {
  /** Shown in the panel's device list, e.g. "iPhone 17". */
  name: string;
  platform: MobilePlatform;
  app_version: string;
}

export interface PairCompleteRequest extends MobileDeviceInfo {
  /** The 8-digit pairing code. */
  code: string;
  /**
   * The k value of a scanned QR code (P4-e); leave it out when the user typed
   * the code. Never log, store or show it.
   */
  key?: string;
}

export interface MobileLoginRequest extends MobileDeviceInfo {
  username: string;
  password: string;
  totp?: string;
}

export interface MobileSession {
  token: string;
  widgetToken: string;
  user: { id: number; username: string; role: Role };
  hub: {
    instanceId: string | null;
    name: string | null;
    version: string | null;
    /** The hub has a push relay (an enabled "app" channel); anything but true counts as no relay. */
    pushAvailable: boolean;
  };
}

const ROLES: readonly Role[] = ['viewer', 'operator', 'admin'];

// Token formats from the phase 4 spec 4.2 / p4-01 OpenAPI (preflight B6).
const MOBILE_TOKEN = /^ovp_mob_[A-Za-z0-9_-]{43}$/;
export const WIDGET_TOKEN = /^ovp_wgt_[A-Za-z0-9_-]{43}$/;

// The hub answers 400 when a value has more characters (code points) than
// this, so the app shortens them first.
const MAX_NAME_CHARS = 64;
const MAX_APP_VERSION_CHARS = 32;

function bad(): ApiError {
  return new ApiError({ kind: 'bad_response', message: 'unexpected pairing response' });
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

/** Trims s and keeps at most max code points, never splitting a surrogate pair. */
function limitChars(s: string, max: number): string {
  const chars = Array.from(s.trim());
  return chars.length <= max ? chars.join('') : chars.slice(0, max).join('').trimEnd();
}

function deviceFields(info: MobileDeviceInfo): MobileDeviceInfo {
  return {
    name: limitChars(info.name, MAX_NAME_CHARS),
    platform: info.platform,
    app_version: limitChars(info.app_version, MAX_APP_VERSION_CHARS),
  };
}

/**
 * Validates the body of POST /mobile/pair/complete and POST /mobile/login:
 * {token, widget_token, device_id, user, hub}. The hub object is read leniently.
 */
export function parseMobileSession(raw: unknown): MobileSession {
  if (!isRecord(raw)) throw bad();
  const { token, widget_token: widgetToken, user, hub } = raw;
  if (typeof token !== 'string' || !MOBILE_TOKEN.test(token)) throw bad();
  if (typeof widgetToken !== 'string' || !WIDGET_TOKEN.test(widgetToken)) throw bad();
  if (!isRecord(user)) throw bad();
  const { id, username, role } = user;
  if (typeof id !== 'number' || typeof username !== 'string') throw bad();
  if (typeof role !== 'string' || !ROLES.includes(role as Role)) throw bad();

  const hubInfo = isRecord(hub) ? hub : {};
  const hubId = hubInfo.id;
  return {
    token,
    widgetToken,
    user: { id, username, role: role as Role },
    hub: {
      instanceId: typeof hubId === 'string' || typeof hubId === 'number' ? String(hubId) : null,
      name: typeof hubInfo.name === 'string' && hubInfo.name !== '' ? hubInfo.name : null,
      version: typeof hubInfo.version === 'string' && hubInfo.version !== '' ? hubInfo.version : null,
      pushAvailable: hubInfo.push_available === true,
    },
  };
}

export async function pairComplete(api: ApiClient, request: PairCompleteRequest): Promise<MobileSession> {
  // Typed against the generated schema so a renamed field fails `pnpm typecheck`.
  const body: MobilePairCompleteBody = { code: request.code, ...deviceFields(request) };
  if (request.key !== undefined) body.key = request.key;
  return parseMobileSession(await api.post<unknown>('/api/v1/mobile/pair/complete', body, { auth: false }));
}

export async function mobileLogin(api: ApiClient, request: MobileLoginRequest): Promise<MobileSession> {
  const body: MobileLoginBody = { username: request.username, password: request.password, ...deviceFields(request) };
  if (request.totp !== undefined) body.totp = request.totp;
  return parseMobileSession(await api.post<unknown>('/api/v1/mobile/login', body, { auth: false }));
}

/** Revokes this device on the hub ("sign out" in the app). */
export async function mobileSignOut(api: ApiClient): Promise<void> {
  await api.delete<void>('/api/v1/mobile/self');
}
