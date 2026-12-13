import type { ApiClient } from '@/api/client';
import { mobileLogin, pairComplete, type MobileDeviceInfo, type MobileSession } from '@/api/mobileAuth';
import { addHubSession, publicApi, type RevokeResult } from '@/api/session';
import { notePushSession } from '@/push/register';
import { useHubs, type HubRecord, type NewHub } from '@/stores/hubs';
import { whenStoreLoaded } from '@/stores/persistSafety';

import { deviceInfo } from './device';
import type { PairingTarget } from './pairingUri';

export interface ConnectResult {
  hub: HubRecord;
  /** What happened to the previous session of the same address; 'failed' must be shown to the user. */
  revoke: RevokeResult;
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
};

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
