import { usePrefs } from '@/stores/prefs';

import { refreshPushAvailability, refreshPushRegistration } from './register';

// Every PUT /api/v1/mobile/push writes an audit entry on the hub, also when
// nothing changed (p4-04 Task 6 review M2, M3). The automatic triggers go
// through this throttle; what the user does (turning push on or off, changing
// the preferences) and a new session (notePushSession) are never throttled.
// Like register.ts, nothing here logs; the last token seen is kept in memory
// only, to compare it with the next one.

/** Re-registration at launch or on a token event at most this often. */
export const PUSH_REFRESH_MIN_INTERVAL_MS = 10 * 60_000;

/**
 * The notifications screen asks the hubs about their relay once per visit,
 * but at most this often, so going back and forth does not PUT every time.
 */
export const PUSH_AVAILABILITY_MIN_INTERVAL_MS = 60_000;

export interface PushRefreshDeps {
  now(): number;
  pushEnabled(): boolean;
  /** refreshPushRegistration */
  registration(): Promise<void>;
  /** refreshPushAvailability */
  availability(): Promise<void>;
}

export interface PushRefreshThrottle {
  /** Registers again unless that happened within PUSH_REFRESH_MIN_INTERVAL_MS; `force` always does. Can reject. */
  registration(options?: { force?: boolean }): Promise<void>;
  /** Asks every hub about its relay unless that happened within PUSH_AVAILABILITY_MIN_INTERVAL_MS. Can reject. */
  availability(): Promise<void>;
  /**
   * A push token event. Reading the token (getDevicePushTokenAsync) fires the
   * token listener with the token just read, on iOS and Android alike, so the
   * first token seen is the one a registration has just read and sent; acting
   * on that echo would read the token again and loop. A token that differs
   * from the last one seen is new: it is registered at once.
   */
  tokenSeen(token: string): Promise<void>;
}

function recent(at: number | null, now: number, interval: number): boolean {
  // A clock that went backwards counts as expired.
  return at !== null && now >= at && now - at < interval;
}

export function createPushRefreshThrottle(deps: PushRefreshDeps): PushRefreshThrottle {
  let registeredAt: number | null = null;
  let askedAt: number | null = null;
  let lastToken: string | null = null;

  const registration = (options: { force?: boolean } = {}): Promise<void> => {
    const now = deps.now();
    if (!options.force && recent(registeredAt, now, PUSH_REFRESH_MIN_INTERVAL_MS)) return Promise.resolve();
    registeredAt = now;
    // While push is on a registration PUTs to every hub, and each answer
    // carries push_available: that is an availability check too.
    if (deps.pushEnabled()) askedAt = now;
    return deps.registration();
  };

  return {
    registration,
    availability: () => {
      const now = deps.now();
      if (recent(askedAt, now, PUSH_AVAILABILITY_MIN_INTERVAL_MS)) return Promise.resolve();
      askedAt = now;
      // It PUTs to every hub (a registration or an unregistration).
      registeredAt = now;
      return deps.availability();
    },
    tokenSeen: (token) => {
      const previous = lastToken;
      lastToken = token;
      if (previous === null || previous === token) return Promise.resolve();
      return registration({ force: true });
    },
  };
}

function defaultDeps(): PushRefreshDeps {
  return {
    now: () => Date.now(),
    pushEnabled: () => usePrefs.getState().pushEnabled,
    registration: () => refreshPushRegistration(),
    availability: () => refreshPushAvailability(),
  };
}

let shared = createPushRefreshThrottle(defaultDeps());

/** Launch (Task 10): register again without prompting, throttled. Can reject; callers add a `.catch()`. */
export function requestPushRegistration(): Promise<void> {
  return shared.registration();
}

/**
 * The notifications screen (Task 11) on open: refreshPushAvailability,
 * throttled. Can reject; callers add a `.catch()`.
 */
export function requestPushAvailability(): Promise<void> {
  return shared.availability();
}

/** The push token listener (Task 10). Can reject; callers add a `.catch()`. */
export function notePushToken(token: string): Promise<void> {
  return shared.tokenSeen(token);
}

export function __resetPushRefreshForTests(): void {
  shared = createPushRefreshThrottle(defaultDeps());
}
