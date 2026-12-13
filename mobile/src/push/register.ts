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
import { whenHydrated } from '@/stores/whenHydrated';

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
    const state = await registerHub(deps.api(hub), body, deps.now(), deps.state(hub.id));
    // A hub removed while its request ran gets no new entry (review M4).
    if (deps.hubs().some((h) => h.id === hub.id)) deps.save(hub.id, state);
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

/** Signed-in hubs (of `hubIds`, if given) that may still hold this phone's token although push is off. */
function pendingUnregistrations(hubIds?: readonly string[]): string[] {
  const statuses = usePushStatus.getState().hubs;
  return useHubs
    .getState()
    .hubs.filter((hub) => !hub.signedOut && statuses[hub.id]?.registered === true)
    .map((hub) => hub.id)
    .filter((id) => !hubIds || hubIds.includes(id));
}

/**
 * True when notifications are allowed; asks the system only when `ask` is set
 * and asking is possible. The prompt shows above the app lock, so it waits
 * until nothing covers the app, right before asking (review M5).
 */
export async function notificationPermission(
  ask: boolean,
  unobscured: () => Promise<void> = whenUnobscured,
): Promise<boolean> {
  const current = await Notifications.getPermissionsAsync();
  if (current.granted) return true;
  if (!ask || !current.canAskAgain) return false;
  await unobscured();
  const answer = await Notifications.requestPermissionsAsync({
    ios: { allowAlert: true, allowBadge: true, allowSound: true },
  });
  return answer.granted;
}

/**
 * - `unsupported`: this build cannot receive native pushes (no FCM, no
 *   aps-environment, P4-r).
 * - `unavailable`: no signed-in hub has a push relay; nothing was asked.
 * - `failed`: a platform call failed or did not answer in time.
 * - `cancelled`: the user turned push off again before this finished; their
 *   later choice stands, so there is nothing to report (review M8).
 */
export type EnableOutcome = 'enabled' | 'denied' | 'unsupported' | 'unavailable' | 'failed' | 'cancelled';

export interface PushDeps {
  /** Resolves once the hubs, prefs and push-status stores are loaded (review M7). */
  ready(): Promise<void>;
  detect(): Promise<PushEnvironment>;
  /** pushOffered for the current hubs. */
  offered(): boolean;
  /** Resolves once the app lock no longer covers the app. */
  unobscured(): Promise<void>;
  permission(ask: boolean): Promise<boolean>;
  token(apnsEnv: ApnsEnv): Promise<NativePushToken>;
  channels(): Promise<void>;
  /** Builds the request from the preferences current when it is called. */
  sync(token: NativePushToken | null, hubIds?: readonly string[]): Promise<void>;
  /**
   * Deletes this phone's push registration with FCM (Firebase deleteToken)
   * or APNs (unregisterForRemoteNotifications), so it stops being refreshed
   * once the user turned push off (review M5). Rejects where the platform
   * cannot, e.g. a build without Firebase; the next enable registers again.
   */
  forgetToken(): Promise<void>;
}

export const defaultPushDeps: PushDeps = {
  ready: async () => {
    await Promise.all([whenHydrated(useHubs), whenHydrated(usePrefs), whenHydrated(usePushStatus)]);
  },
  detect: () => detectPushEnvironment(),
  offered: () => pushOffered(useHubs.getState().hubs, usePushStatus.getState().hubs),
  unobscured: whenUnobscured,
  permission: (ask) => notificationPermission(ask),
  token: getNativePushToken,
  // The channel names take no options.
  channels: () => setupNotificationChannels((key) => i18n.t(key)),
  sync: (token, hubIds) => {
    const prefs = usePrefs.getState();
    return syncHubs(token, { minSeverity: prefs.pushMinSeverity, privacy: prefs.pushPrivacy }, defaultSyncDeps, hubIds);
  },
  forgetToken: () => Notifications.unregisterForNotificationsAsync(),
};

// ---------------------------------------------------------------------------
// Every PUT goes through one FIFO queue (review I1). Two loops over the hubs
// running side by side could otherwise land an older registration or
// unregistration after a newer one. Each job decides between token and no
// token, and reads the preferences, when it starts, not when it was queued.

let queue: Promise<void> = Promise.resolve();

function serialized(deps: PushDeps, job: () => Promise<void>): Promise<void> {
  const run = queue.then(async () => {
    await deps.ready();
    await job();
  });
  // A failed job does not stop the ones after it.
  queue = run.catch(() => undefined);
  return run;
}

/** Resolves once every queued push job has finished. For tests. */
export function __pushQueueIdle(): Promise<void> {
  return queue;
}

/**
 * How long a native read (capability, permission state, push token) may take.
 * Inside the queue an unanswered read would otherwise hold back every later
 * job, an unregistration included (review I3). The permission prompt itself
 * is not bounded: it waits for the user, and never runs inside the queue.
 */
export const NATIVE_TIMEOUT_MS = 20_000;

/** Rejects when `promise` has not settled within NATIVE_TIMEOUT_MS; the late answer is ignored. */
function bounded<T>(promise: Promise<T>): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('push: native call timed out')), NATIVE_TIMEOUT_MS);
    promise.then(
      (value) => {
        clearTimeout(timer);
        resolve(value);
      },
      (error: unknown) => {
        clearTimeout(timer);
        reject(error);
      },
    );
  });
}

// Bumped by every enable and disable: an enable overtaken by a later choice
// (the user turned push off while the prompt was up) does not turn it on.
let choice = 0;

/** Registers with the hubs while push is on; while it is off, retries failed unregistrations only. */
async function registrationJob(deps: PushDeps, hubIds?: readonly string[]): Promise<void> {
  if (!usePrefs.getState().pushEnabled) {
    const pending = pendingUnregistrations(hubIds);
    if (pending.length > 0) await deps.sync(null, pending);
    return;
  }
  let token: NativePushToken;
  try {
    const env = await bounded(deps.detect());
    if (env.capability !== 'ok') return;
    if (!(await bounded(deps.permission(false)))) return;
    token = await bounded(deps.token(env.apnsEnv));
  } catch {
    // A token that cannot be read right now (or in time) leaves the hubs as they are.
    return;
  }
  if (!usePrefs.getState().pushEnabled) return; // turned off meanwhile; that job unregisters
  await (hubIds ? deps.sync(token, hubIds) : deps.sync(token));
}

/** The user turned push on: channels, permission (asked only here), token, then every hub. */
export async function enablePush(deps: PushDeps = defaultPushDeps): Promise<EnableOutcome> {
  const mine = ++choice;
  let token: NativePushToken;
  try {
    await deps.ready();
    const env = await bounded(deps.detect());
    if (env.capability !== 'ok') return 'unsupported';
    if (!deps.offered()) return 'unavailable';
    // Android 13+: the channels must exist before the permission prompt.
    await bounded(deps.channels());
    // The prompt would show above the lock screen (P4-h). Neither the lock
    // nor the user's answer is bounded.
    await deps.unobscured();
    if (!(await deps.permission(true))) return 'denied';
    token = await bounded(deps.token(env.apnsEnv));
  } catch {
    return 'failed';
  }
  if (choice !== mine) return 'cancelled';
  usePrefs.getState().setPushEnabled(true);
  await serialized(deps, async () => {
    if (usePrefs.getState().pushEnabled) await deps.sync(token);
  });
  return 'enabled';
}

/**
 * The user turned push off: the switch reads off at once, then every hub
 * drops this phone's token after any PUT already under way, and the phone
 * deletes its FCM/APNs registration (best effort, bounded; review M5).
 * Failed unregistrations are retried by refreshPushRegistration.
 */
export async function disablePush(deps: PushDeps = defaultPushDeps): Promise<void> {
  choice++;
  usePrefs.getState().setPushEnabled(false);
  await serialized(deps, async () => {
    // Turned on again meanwhile: that enable's own job registers.
    if (usePrefs.getState().pushEnabled) return;
    await deps.sync(null);
    if (usePrefs.getState().pushEnabled) return;
    try {
      await bounded(deps.forgetToken());
    } catch {
      // No Firebase in this build, or the platform did not answer: the hubs
      // no longer hold the token, which is what stops the pushes.
    }
  });
}

/**
 * Launch, token rotation or a foreground: register again without prompting.
 * While push is off it only retries unregistrations that failed earlier, at
 * every call, without backoff: the caller throttles (review M3). A token,
 * permission or capability read that fails or takes longer than
 * NATIVE_TIMEOUT_MS leaves the hubs as they are. It can still reject when
 * loading the stores or a hub sync throws, so fire-and-forget callers must
 * add a `.catch()` (review M9).
 */
export function refreshPushRegistration(deps: PushDeps = defaultPushDeps): Promise<void> {
  return serialized(deps, () => registrationJob(deps));
}

/**
 * Asks every hub again whether it has a push relay, for the notifications
 * screen. Nothing is sent on a build that cannot receive pushes (review M2).
 * While push is off that is an unregistration (the hub answers
 * push_available to any PUT); while it is on, a registration. Not
 * deduplicated: every call PUTs (and the hub audits it), so the screen calls
 * it once per visit (review M2). Can reject like refreshPushRegistration.
 */
export function refreshPushAvailability(deps: PushDeps = defaultPushDeps): Promise<void> {
  return serialized(deps, async () => {
    let env: PushEnvironment;
    try {
      env = await bounded(deps.detect());
    } catch {
      return;
    }
    if (env.capability !== 'ok') return;
    if (usePrefs.getState().pushEnabled) await registrationJob(deps);
    else await deps.sync(null);
  });
}

/**
 * A hub session was just saved (a new hub, or a re-pair at the same address,
 * maybe as another user): the hub has no push token for it yet. Records the
 * session's push_available at once and, while push is on, registers with
 * that hub only (review M1). Can reject like refreshPushRegistration.
 */
export function notePushSession(
  hubId: string,
  pushAvailable: boolean,
  deps: PushDeps = defaultPushDeps,
  now: () => number = Date.now,
): Promise<void> {
  usePushStatus.getState().setHubState(hubId, { registered: false, pushAvailable, error: null, at: now() });
  return serialized(deps, () => registrationJob(deps, [hubId]));
}

/**
 * Saves the preferences at once; the queued registration sends whatever is
 * current when it runs. Can reject like refreshPushRegistration.
 */
export function changePushPreferences(
  patch: { minSeverity?: Severity; privacy?: PushPrivacy },
  deps: PushDeps = defaultPushDeps,
): Promise<void> {
  const prefs = usePrefs.getState();
  if (patch.minSeverity) prefs.setPushMinSeverity(patch.minSeverity);
  if (patch.privacy) prefs.setPushPrivacy(patch.privacy);
  return serialized(deps, () => registrationJob(deps));
}
