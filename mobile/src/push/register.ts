import * as Notifications from 'expo-notifications';

import type { ApiClient } from '@/api/client';
import { apiErrorKey } from '@/api/errorKey';
import { ApiError } from '@/api/errors';
import { apiForHub } from '@/api/session';
import type { MobilePushRequest, MobilePushStatus, Severity } from '@/api/types';
import i18n from '@/i18n';
import { whenUnobscured } from '@/security/lockState';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { usePrefs, type PushPrivacy } from '@/stores/prefs';

import { detectPushEnvironment, type ApnsEnv, type PushEnvironment } from './capability';
import { setupNotificationChannels } from './channels';
import { getNativePushToken, type NativePushToken } from './nativeToken';
import { usePushStatus, type HubPushState } from './store';

// Nothing in this module logs: a push token must never reach a log, an error
// report, a query key or the persisted state (only the hub answers are kept).

export interface PushBody {
  provider: '' | 'apns' | 'fcm';
  token: string;
  env: ApnsEnv;
  min_severity: Severity;
  privacy: PushPrivacy;
}

export interface PushPrefs {
  minSeverity: Severity;
  privacy: PushPrivacy;
}

/** MobilePushRequest: a registration, or with no token an unregistration that keeps the preferences. */
export function pushBody(token: NativePushToken | null, prefs: PushPrefs): PushBody {
  const body: PushBody = {
    provider: token?.provider ?? '',
    token: token?.token ?? '',
    env: token?.env ?? '',
    min_severity: prefs.minSeverity,
    privacy: prefs.privacy,
  };
  // Typed against the generated schema so a renamed field fails `pnpm typecheck`.
  return body satisfies MobilePushRequest;
}

function parsePushStatus(raw: unknown): MobilePushStatus {
  const value = (typeof raw === 'object' && raw !== null ? raw : {}) as Record<string, unknown>;
  if (typeof value.registered !== 'boolean' || typeof value.push_available !== 'boolean') {
    throw new ApiError({ kind: 'bad_response', message: 'unexpected push status' });
  }
  return { registered: value.registered, push_available: value.push_available };
}

/**
 * PUT /api/v1/mobile/push with the phone token of that hub. When the hub
 * cannot be asked, what it said last still stands (it keeps the token it
 * has, P4-k): `previous` is kept and only the error is recorded.
 */
export async function registerHub(
  api: ApiClient,
  body: PushBody,
  now: number,
  previous?: HubPushState,
): Promise<HubPushState> {
  try {
    const status = parsePushStatus(await api.put<unknown>('/api/v1/mobile/push', body));
    return { registered: status.registered, pushAvailable: status.push_available, error: null, at: now };
  } catch (e) {
    return {
      registered: previous?.registered ?? false,
      pushAvailable: previous?.pushAvailable ?? false,
      error: apiErrorKey(e),
      at: now,
    };
  }
}

export interface SyncDeps {
  hubs(): readonly HubRecord[];
  api(hub: HubRecord): ApiClient;
  now(): number;
  state(hubId: string): HubPushState | undefined;
  save(hubId: string, state: HubPushState): void;
}

export const defaultSyncDeps: SyncDeps = {
  hubs: () => useHubs.getState().hubs,
  api: (hub) => apiForHub(hub),
  now: () => Date.now(),
  state: (hubId) => usePushStatus.getState().hubs[hubId],
  save: (hubId, state) => usePushStatus.getState().setHubState(hubId, state),
};

/**
 * Registers (token) or unregisters (null) this phone with every signed-in
 * hub, or only with `hubIds`. A hub that fails does not stop the others.
 */
export async function syncHubs(
  token: NativePushToken | null,
  prefs: PushPrefs,
  deps: SyncDeps = defaultSyncDeps,
  hubIds?: readonly string[],
): Promise<void> {
  const body = pushBody(token, prefs);
  for (const hub of deps.hubs()) {
    if (hub.signedOut || (hubIds && !hubIds.includes(hub.id))) continue;
    deps.save(hub.id, await registerHub(deps.api(hub), body, deps.now(), deps.state(hub.id)));
  }
}

/**
 * True when a signed-in hub reports a usable push relay. Without one the app
 * hides the push switch and never asks for notification permission
 * (decision 3, P4-c).
 */
export function pushOffered(hubs: readonly HubRecord[], statuses: Readonly<Record<string, HubPushState>>): boolean {
  return hubs.some((hub) => !hub.signedOut && statuses[hub.id]?.pushAvailable === true);
}

/** Signed-in hubs that may still hold this phone's token although push is off. */
function pendingUnregistrations(): string[] {
  const statuses = usePushStatus.getState().hubs;
  return useHubs
    .getState()
    .hubs.filter((hub) => !hub.signedOut && statuses[hub.id]?.registered === true)
    .map((hub) => hub.id);
}

/** True when notifications are allowed; asks the system only when `ask` is set and asking is possible. */
export async function notificationPermission(ask: boolean): Promise<boolean> {
  const current = await Notifications.getPermissionsAsync();
  if (current.granted) return true;
  if (!ask || !current.canAskAgain) return false;
  const answer = await Notifications.requestPermissionsAsync({
    ios: { allowAlert: true, allowBadge: true, allowSound: true },
  });
  return answer.granted;
}

/**
 * - `unsupported`: this build cannot receive native pushes (no FCM, no
 *   aps-environment, P4-r).
 * - `unavailable`: no signed-in hub has a push relay; nothing was asked.
 */
export type EnableOutcome = 'enabled' | 'denied' | 'unsupported' | 'unavailable' | 'failed';

export interface PushDeps {
  detect(): Promise<PushEnvironment>;
  /** pushOffered for the current hubs. */
  offered(): boolean;
  /** Resolves once the app lock no longer covers the app. */
  unobscured(): Promise<void>;
  permission(ask: boolean): Promise<boolean>;
  token(apnsEnv: ApnsEnv): Promise<NativePushToken>;
  channels(): Promise<void>;
  sync(token: NativePushToken | null, hubIds?: readonly string[]): Promise<void>;
}

export const defaultPushDeps: PushDeps = {
  detect: () => detectPushEnvironment(),
  offered: () => pushOffered(useHubs.getState().hubs, usePushStatus.getState().hubs),
  unobscured: whenUnobscured,
  permission: notificationPermission,
  token: getNativePushToken,
  // The channel names take no options.
  channels: () => setupNotificationChannels((key) => i18n.t(key)),
  sync: (token, hubIds) => {
    const prefs = usePrefs.getState();
    return syncHubs(token, { minSeverity: prefs.pushMinSeverity, privacy: prefs.pushPrivacy }, defaultSyncDeps, hubIds);
  },
};

/** The user turned push on: channels, permission (asked only here), token, then every hub. */
export async function enablePush(deps: PushDeps = defaultPushDeps): Promise<EnableOutcome> {
  const env = await deps.detect();
  if (env.capability !== 'ok') return 'unsupported';
  if (!deps.offered()) return 'unavailable';
  let token: NativePushToken;
  try {
    // Android 13+: the channels must exist before the permission prompt.
    await deps.channels();
    // The prompt would show above the lock screen (P4-h).
    await deps.unobscured();
    if (!(await deps.permission(true))) return 'denied';
    token = await deps.token(env.apnsEnv);
  } catch {
    return 'failed';
  }
  usePrefs.getState().setPushEnabled(true);
  await deps.sync(token);
  return 'enabled';
}

/** The user turned push off: every hub drops this phone's token. Failures are retried by refreshPushRegistration. */
export async function disablePush(deps: PushDeps = defaultPushDeps): Promise<void> {
  usePrefs.getState().setPushEnabled(false);
  await deps.sync(null);
}

/**
 * Launch, token rotation, a new hub session or changed preferences: register
 * again without prompting. While push is off it only retries unregistrations
 * that failed earlier. Never rejects on a token or permission failure; a
 * token that cannot be read right now leaves the hubs as they are.
 */
export async function refreshPushRegistration(deps: PushDeps = defaultPushDeps): Promise<void> {
  if (!usePrefs.getState().pushEnabled) {
    const pending = pendingUnregistrations();
    if (pending.length > 0) await deps.sync(null, pending);
    return;
  }
  let token: NativePushToken;
  try {
    const env = await deps.detect();
    if (env.capability !== 'ok') return;
    if (!(await deps.permission(false))) return;
    token = await deps.token(env.apnsEnv);
  } catch {
    return;
  }
  await deps.sync(token);
}

/**
 * Asks every hub again whether it has a push relay, for the notifications
 * screen. While push is off that is an unregistration (the hub answers
 * push_available to any PUT); while it is on, a registration.
 */
export async function refreshPushAvailability(deps: PushDeps = defaultPushDeps): Promise<void> {
  if (usePrefs.getState().pushEnabled) {
    await refreshPushRegistration(deps);
    return;
  }
  await deps.sync(null);
}

/**
 * A hub session was just saved (a new hub, or a re-pair at the same address,
 * maybe as another user): the hub has no push token for it yet. Records the
 * session's push_available and, while push is on, registers at once.
 */
export async function notePushSession(
  hubId: string,
  pushAvailable: boolean,
  deps: PushDeps = defaultPushDeps,
  now: () => number = Date.now,
): Promise<void> {
  usePushStatus.getState().setHubState(hubId, { registered: false, pushAvailable, error: null, at: now() });
  await refreshPushRegistration(deps);
}

export async function changePushPreferences(
  patch: { minSeverity?: Severity; privacy?: PushPrivacy },
  deps: PushDeps = defaultPushDeps,
): Promise<void> {
  const prefs = usePrefs.getState();
  if (patch.minSeverity) prefs.setPushMinSeverity(patch.minSeverity);
  if (patch.privacy) prefs.setPushPrivacy(patch.privacy);
  await refreshPushRegistration(deps);
}
