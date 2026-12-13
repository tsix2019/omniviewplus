import type { ApiClient } from "@/api/client";
import {
  mobileLogin,
  pairComplete,
  type MobileDeviceInfo,
  type MobileSession,
} from "@/api/mobileAuth";
import { addHubSession, publicApi, type RevokeResult } from "@/api/session";
import { useHubs, type HubRecord, type NewHub } from "@/stores/hubs";

import { deviceInfo } from "./device";
import type { PairingTarget } from "./pairingUri";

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
}

/**
 * Resolves once the persisted hub list has been read. Adding a hub before
 * that would be overwritten when hydration finishes (a deep link can open
 * the pairing screen before the start screen has waited for it).
 */
export function whenHubsHydrated(): Promise<void> {
  if (useHubs.persist.hasHydrated()) return Promise.resolve();
  return new Promise((resolve) => {
    const off = useHubs.persist.onFinishHydration(() => {
      off();
      resolve();
    });
  });
}

export const defaultConnectDeps: ConnectDeps = {
  api: publicApi,
  addHub: (input) => addHubSession(input),
  device: deviceInfo,
  ready: whenHubsHydrated,
};

export function sessionToNewHub(
  baseUrl: string,
  session: MobileSession,
): NewHub {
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
  return deps.addHub(sessionToNewHub(baseUrl, session));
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
  if (target.key.trim() === "")
    throw new Error("a scanned pairing code needs its key");
  await deps.ready();
  const session = await pairComplete(deps.api(target.baseUrl), {
    ...deps.device(),
    code: target.code,
    key: target.key,
  });
  return deps.addHub(sessionToNewHub(target.baseUrl, session));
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
  return deps.addHub(sessionToNewHub(baseUrl, session));
}
