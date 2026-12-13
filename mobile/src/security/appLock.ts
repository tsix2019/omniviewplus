/** Spec 7.3: with the lock on, returning after 5 minutes or more away needs authentication. */
export const LOCK_AFTER_MS = 5 * 60_000;
export const LOCK_AFTER_MINUTES = LOCK_AFTER_MS / 60_000;

/** cold: this run has not been unlocked yet; locked: must authenticate; unlocked: free to use. */
export type LockPhase = 'cold' | 'locked' | 'unlocked';

/**
 * One moment read from two clocks: the wall clock (Date.now, which the user
 * can change) and the elapsed clock (performance.now, which only moves
 * forward and ignores clock changes but may stand still while the device
 * sleeps). Both in milliseconds.
 */
export interface ClockReading {
  wall: number;
  elapsed: number;
}

export function readClock(): ClockReading {
  const perf = (globalThis as { performance?: { now?: () => number } }).performance;
  const wall = Date.now();
  return { wall, elapsed: typeof perf?.now === 'function' ? perf.now() : wall };
}

/**
 * How far the wall clock may fall behind the elapsed clock during one absence
 * before it counts as turned back. Covers small time-sync corrections.
 */
export const CLOCK_STEP_TOLERANCE_MS = 10_000;

/**
 * Whether returning to the foreground must lock the app (C6). It locks when:
 * - either clock shows 5 minutes or more away (a sleeping device, whose
 *   elapsed clock stands still, still locks by the wall clock);
 * - the elapsed clock ran backwards, or the wall clock by more than the
 *   tolerance (a small time-sync step on a short absence only adds nothing);
 * - the wall clock gained less time than the elapsed clock, by more than the
 *   tolerance: the wall clock was turned back (review I1).
 *
 * Known gap (review I1, spec 7.3): performance.now() stops while the device
 * sleeps (RN's steady_clock: CLOCK_MONOTONIC on Android, CLOCK_UPTIME_RAW on
 * iOS). After a sleep, setting the wall clock back to within 5 minutes of
 * leaving, and by no more than the time asleep, cannot be told apart from a
 * short absence. Closing it needs a native boot clock (Android
 * SystemClock.elapsedRealtime, iOS mach_continuous_time).
 */
export function shouldLockOnResume(enabled: boolean, left: ClockReading | null, now: ClockReading): boolean {
  if (!enabled || left === null) return false;
  const wall = now.wall - left.wall;
  const elapsed = now.elapsed - left.elapsed;
  if (elapsed < 0) return true;
  if (wall < -CLOCK_STEP_TOLERANCE_MS || wall - elapsed < -CLOCK_STEP_TOLERANCE_MS) return true;
  return wall >= LOCK_AFTER_MS || elapsed >= LOCK_AFTER_MS;
}

export type GateView = 'cover' | 'lock' | 'none';

/**
 * What the gate draws over the app: nothing, a plain cover or the lock screen.
 * - cover: the stores are not read yet, or the unlocked app is away from the
 *   foreground (C5: the app switcher snapshot shows the cover, never data);
 * - lock: the lock is on and this run is not unlocked (also while away, so the
 *   snapshot shows the lock screen).
 */
export function gateView(input: { hydrated: boolean; enabled: boolean; phase: LockPhase; away?: boolean }): GateView {
  if (!input.hydrated) return 'cover';
  if (!input.enabled) return 'none';
  if (input.phase !== 'unlocked') return 'lock';
  return input.away ? 'cover' : 'none';
}

/**
 * Whether the gate is drawn over the loaded app (the lock screen or the
 * cover): screens behind it must not use the camera or speak.
 */
export function lockObscures(input: { enabled: boolean; phase: LockPhase; away: boolean }): boolean {
  return gateView({ hydrated: true, ...input }) !== 'none';
}
