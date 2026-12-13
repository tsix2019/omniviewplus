import { useHubs } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';

import { refreshPushAvailability, refreshPushRegistration } from './register';
import { usePushStatus, type HubPushState } from './store';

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

/**
 * A new token that did not reach every hub is sent again on a later
 * foreground (or launch) after this long, doubling after each failure up to
 * PUSH_ROTATION_RETRY_MAX_MS (review M2).
 */
export const PUSH_ROTATION_RETRY_MIN_MS = 60_000;
export const PUSH_ROTATION_RETRY_MAX_MS = PUSH_REFRESH_MIN_INTERVAL_MS;

export interface PushRefreshDeps {
  now(): number;
  pushEnabled(): boolean;
  /** refreshPushRegistration */
  registration(): Promise<void>;
  /** refreshPushAvailability */
  availability(): Promise<void>;
  /** A signed-in hub was sent a PUT (answered or failed) at or after `since`. */
  sentSince(since: number): boolean;
  /** A signed-in hub's PUT at or after `since` failed. */
  failedSince(since: number): boolean;
}

export interface PushRefreshThrottle {
  /**
   * Registers again unless that happened within PUSH_REFRESH_MIN_INTERVAL_MS;
   * `force` always does, and so does a due retry of a new token. Can reject.
   */
  registration(options?: { force?: boolean }): Promise<void>;
  /**
   * Asks every hub about its relay unless a PUT reached the hubs within
   * PUSH_AVAILABILITY_MIN_INTERVAL_MS; joins such a request still running.
   * Can reject.
   */
  availability(): Promise<void>;
  /**
   * A push token event. Reading the token (getDevicePushTokenAsync) fires the
   * token listener with the token just read, on iOS and Android alike, so the
   * first token seen is the one a registration has just read and sent; acting
   * on that echo would read the token again and loop. A token that differs
   * from the last one seen is new: it is registered at once.
   */
  tokenSeen(token: string): Promise<void>;
  /** The app came to the foreground: sends a new token again if it did not reach every hub and a retry is due. */
  retryRotation(): Promise<void>;
}

function recent(at: number | null, now: number, interval: number): boolean {
  // A clock that went backwards counts as expired.
  return at !== null && now >= at && now - at < interval;
}

export function createPushRefreshThrottle(deps: PushRefreshDeps): PushRefreshThrottle {
  let registeredAt: number | null = null;
  // When a PUT last reached the hubs (each answer carries push_available).
  let askedAt: number | null = null;
  // A run still going that will count as asking the hubs.
  let asking: Promise<void> | null = null;
  let lastToken: string | null = null;
  // A new token that did not reach every hub, while push is on.
  let rotation: { failedAt: number; delay: number } | null = null;

  const retryDue = (now: number): boolean =>
    rotation !== null && (now < rotation.failedAt || now - rotation.failedAt >= rotation.delay);

  const settleRotation = (failed: boolean) => {
    if (!failed || !deps.pushEnabled()) {
      rotation = null;
      return;
    }
    const delay = rotation ? Math.min(rotation.delay * 2, PUSH_ROTATION_RETRY_MAX_MS) : PUSH_ROTATION_RETRY_MIN_MS;
    rotation = { failedAt: deps.now(), delay };
  };

  const run = (job: () => Promise<void>, asks: boolean, tracksRotation: boolean): Promise<void> => {
    const start = deps.now();
    // Cleared inside the handlers below, not by a second handler on `done`:
    // that would mark a rejection as handled and hide a caller's missing
    // `.catch()` from the tests (review M4).
    const finished = () => {
      if (asking === done) asking = null;
    };
    const done: Promise<void> = job().then(
      () => {
        finished();
        // Only a PUT that was sent counts as asking the hubs (review M3).
        if (asks && deps.sentSince(start)) askedAt = start;
        if (tracksRotation) settleRotation(deps.failedSince(start));
      },
      (error: unknown) => {
        finished();
        if (tracksRotation) settleRotation(true);
        throw error;
      },
    );
    if (asks) asking = done;
    return done;
  };

  const registration = (options: { force?: boolean } = {}): Promise<void> => {
    const now = deps.now();
    const retry = retryDue(now);
    if (!options.force && !retry && recent(registeredAt, now, PUSH_REFRESH_MIN_INTERVAL_MS)) return Promise.resolve();
    registeredAt = now;
    // While push is on a registration PUTs to every hub, and each answer
    // carries push_available: that is an availability check too. Every
    // registration reads the current token, so it also delivers a new one.
    return run(deps.registration, deps.pushEnabled(), options.force === true || rotation !== null);
  };

  return {
    registration,
    availability: () => {
      if (asking) return asking;
      const now = deps.now();
      if (recent(askedAt, now, PUSH_AVAILABILITY_MIN_INTERVAL_MS)) return Promise.resolve();
      // It PUTs to every hub (a registration or an unregistration).
      registeredAt = now;
      return run(deps.availability, true, rotation !== null);
    },
    tokenSeen: (token) => {
      const previous = lastToken;
      lastToken = token;
      if (previous === null || previous === token) return Promise.resolve();
      return registration({ force: true });
    },
    retryRotation: () => {
      if (rotation !== null && !deps.pushEnabled()) rotation = null;
      if (!retryDue(deps.now())) return Promise.resolve();
      return registration({ force: true });
    },
  };
}

/** What each signed-in hub answered at or after `since`. */
function answersSince(since: number): HubPushState[] {
  const statuses = usePushStatus.getState().hubs;
  const answers: HubPushState[] = [];
  for (const hub of useHubs.getState().hubs) {
    const state = statuses[hub.id];
    if (!hub.signedOut && state !== undefined && state.at >= since) answers.push(state);
  }
  return answers;
}

function defaultDeps(): PushRefreshDeps {
  return {
    now: () => Date.now(),
    pushEnabled: () => usePrefs.getState().pushEnabled,
    registration: () => refreshPushRegistration(),
    availability: () => refreshPushAvailability(),
    sentSince: (since) => answersSince(since).length > 0,
    failedSince: (since) => answersSince(since).some((state) => state.error !== null),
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

/** Back in the foreground (Task 10): a new token that did not reach every hub is sent again. Can reject. */
export function retryPushRotation(): Promise<void> {
  return shared.retryRotation();
}

export function __resetPushRefreshForTests(): void {
  shared = createPushRefreshThrottle(defaultDeps());
}
