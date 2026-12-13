import type { ApiClient } from '@/api/client';
import { mobileLogin, pairComplete, type MobileDeviceInfo, type MobileSession } from '@/api/mobileAuth';
import { addHubSession, publicApi, revokeSessionToken, type RevokeResult } from '@/api/session';
import { notePushSession } from '@/push/register';
import { useHubs, type HubRecord, type HubUser, type NewHub } from '@/stores/hubs';
import { whenStoreLoaded } from '@/stores/persistSafety';

import { deviceInfo } from './device';
import { PairingDeclinedError } from './errors';
import type { PairingTarget } from './pairingUri';

export interface ConnectResult {
  hub: HubRecord;
  /** What happened to the previous session of the same address; 'failed' must be shown to the user. */
  revoke: RevokeResult;
}

/** The two accounts of a pairing link that would replace a signed-in session. */
export interface ReplaceQuestion {
  /** The user name signed in at this address now. */
  current: string;
  /** The user name the pairing link signs in as. */
  next: string;
}

export interface ConnectDeps {
  api(baseUrl: string): ApiClient;
  addHub(input: NewHub): Promise<ConnectResult>;
  device(): MobileDeviceInfo;
  /** Resolves once the stored hub list is loaded; awaited before any request so a used code is never lost. */
  ready(): Promise<void>;
  /**
   * A session was stored for `hubId`; `pushAvailable` is the hub's
   * push_available. The hub holds no push token for the new session yet.
   * Must not throw; the connect result does not wait for it.
   */
  sessionAdded?(hubId: string, pushAvailable: boolean): void;
  /** The user of the signed-in record stored for this address, or null. */
  signedInUser?(baseUrl: string): HubUser | null;
  /**
   * A scanned code or pairing link would replace that user's session with
   * another user's: resolve true to replace it (review Minor 1). Without
   * this, the new session is discarded.
   */
  confirmReplace?(question: ReplaceQuestion): Promise<boolean>;
  /** Ends a new session the user declined to keep, on the hub; best effort. */
  discard?(baseUrl: string, token: string): Promise<void>;
}

/**
 * Resolves once the persisted hub list has been read. Adding a hub before
 * that would be overwritten when hydration finishes (a deep link can open
 * the pairing screen before the start screen has waited for it).
 */
export function whenHubsHydrated(): Promise<void> {
  // A hub list that could not be read or migrated counts as loaded (empty).
  return whenStoreLoaded(useHubs);
}

export const defaultConnectDeps: ConnectDeps = {
  api: publicApi,
  addHub: (input) => addHubSession(input),
  device: deviceInfo,
  ready: whenHubsHydrated,
  sessionAdded: (hubId, pushAvailable) => {
    // Never rejects in practice; a failure only means the next refresh registers.
    notePushSession(hubId, pushAvailable).catch(() => undefined);
  },
  signedInUser: (baseUrl) => useHubs.getState().hubs.find((h) => h.baseUrl === baseUrl && !h.signedOut)?.user ?? null,
  discard: async (baseUrl, token) => {
    await revokeSessionToken(baseUrl, token);
  },
};

/**
 * Someone else's pairing link (a viewer sending an admin their own link, say)
 * must not silently swap the signed-in account: acknowledgements and pushes
 * would then run as that user. The new user is known only once the hub has
 * answered, so the question comes after pairing; a "no" revokes the new
 * session and keeps the stored one. The same user pairing again is not asked.
 */
async function confirmReplacement(baseUrl: string, session: MobileSession, deps: ConnectDeps): Promise<void> {
  const current = deps.signedInUser?.(baseUrl) ?? null;
  if (!current || (current.id === session.user.id && current.username === session.user.username)) return;
  let replace = false;
  try {
    replace = (await deps.confirmReplace?.({ current: current.username, next: session.user.username })) === true;
  } catch {
    replace = false;
  }
  if (replace) return;
  try {
    await deps.discard?.(baseUrl, session.token);
  } catch {
    // Offline: the new session stays listed in the web panel until revoked there.
  }
  throw new PairingDeclinedError();
}

async function storeSession(baseUrl: string, session: MobileSession, deps: ConnectDeps): Promise<ConnectResult> {
  const result = await deps.addHub(sessionToNewHub(baseUrl, session));
  deps.sessionAdded?.(result.hub.id, session.hub.pushAvailable);
  return result;
}

export function sessionToNewHub(baseUrl: string, session: MobileSession): NewHub {
  return {
    baseUrl,
    name: session.hub.name,
    instanceId: session.hub.instanceId,
    version: session.hub.version,
    user: session.user,
    tokens: { token: session.token, widgetToken: session.widgetToken },
  };
}

/**
 * Pairs with a code the user typed. Never sends a key: a wrong code counts
 * toward the hub's 5-attempt limit for manual entry.
 */
export async function connectWithCode(
  baseUrl: string,
  code: string,
  deps: ConnectDeps = defaultConnectDeps,
): Promise<ConnectResult> {
  await deps.ready();
  const session = await pairComplete(deps.api(baseUrl), {
    ...deps.device(),
    code,
  });
  return storeSession(baseUrl, session, deps);
}

/**
 * Pairs from a scanned QR code or a deep link. Always sends the 128-bit key
 * (P4-e), exactly once and never retried without it; an empty key is refused
 * before any request. The key is never logged, kept or shown.
 */
export async function connectWithScan(
  target: PairingTarget,
  deps: ConnectDeps = defaultConnectDeps,
): Promise<ConnectResult> {
  if (target.key.trim() === '') throw new Error('a scanned pairing code needs its key');
  await deps.ready();
  const session = await pairComplete(deps.api(target.baseUrl), {
    ...deps.device(),
    code: target.code,
    key: target.key,
  });
  await confirmReplacement(target.baseUrl, session, deps);
  return storeSession(target.baseUrl, session, deps);
}

export interface PasswordCredentials {
  username: string;
  password: string;
  totp?: string;
}

/** Signs in with user name and password (plus TOTP when the account has it) and makes the hub active. */
export async function connectWithPassword(
  baseUrl: string,
  credentials: PasswordCredentials,
  deps: ConnectDeps = defaultConnectDeps,
): Promise<ConnectResult> {
  await deps.ready();
  const totp = credentials.totp?.trim();
  const session = await mobileLogin(deps.api(baseUrl), {
    ...deps.device(),
    username: credentials.username,
    password: credentials.password,
    ...(totp ? { totp } : {}),
  });
  return storeSession(baseUrl, session, deps);
}
