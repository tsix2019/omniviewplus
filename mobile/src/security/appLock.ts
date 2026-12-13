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
 * Whether returning to the foreground must lock the app. The time away counts
 * as long enough when either clock says so, and a clock that ran backwards
 * counts as long enough too (C6): turning the device clock back cannot extend
 * the grace period, and a sleeping device whose elapsed clock stood still
 * still locks by the wall clock.
 */
export function shouldLockOnResume(enabled: boolean, left: ClockReading | null, now: ClockReading): boolean {
  if (!enabled || left === null) return false;
  const wall = now.wall - left.wall;
  const elapsed = now.elapsed - left.elapsed;
  if (wall < 0 || elapsed < 0) return true;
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
