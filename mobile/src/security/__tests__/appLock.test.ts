import {
  CLOCK_STEP_TOLERANCE_MS,
  gateView,
  LOCK_AFTER_MINUTES,
  LOCK_AFTER_MS,
  lockObscures,
  readClock,
  shouldLockOnResume,
} from '../appLock';

const at = (wall: number, elapsed: number = wall) => ({ wall, elapsed });

describe('shouldLockOnResume', () => {
  it('locks after five minutes in the background when enabled', () => {
    expect(LOCK_AFTER_MS).toBe(300_000);
    expect(LOCK_AFTER_MINUTES).toBe(5);
    expect(shouldLockOnResume(true, at(1_000), at(1_000 + LOCK_AFTER_MS))).toBe(true);
    expect(shouldLockOnResume(true, at(1_000), at(1_000 + LOCK_AFTER_MS - 1))).toBe(false);
    expect(shouldLockOnResume(false, at(1_000), at(1_000 + 10 * LOCK_AFTER_MS))).toBe(false);
    expect(shouldLockOnResume(true, null, at(10 * LOCK_AFTER_MS))).toBe(false);
  });

  it('treats a device clock turned back as a long absence (C6)', () => {
    // Wall clock moved back while away; the elapsed clock shows only a minute.
    expect(shouldLockOnResume(true, at(10_000_000, 500), at(9_000_000, 60_500))).toBe(true);
  });

  it('cannot be kept unlocked by turning the clock back part of the way (C6)', () => {
    // Away for ten minutes, clock turned back by nine: the wall clock says one
    // minute, the elapsed clock (unaffected by clock changes) says ten.
    const left = at(10_000_000, 500);
    const now = { wall: 10_000_000 + 60_000, elapsed: 500 + 10 * 60_000 };
    expect(shouldLockOnResume(true, left, now)).toBe(true);
  });

  it('still locks when the elapsed clock stood still while the device slept', () => {
    // Some platforms stop the elapsed clock during sleep; the wall clock still counts.
    expect(shouldLockOnResume(true, at(1_000, 500), { wall: 1_000 + LOCK_AFTER_MS, elapsed: 600 })).toBe(true);
  });

  it('locks when, after a sleep, the clock was turned back by more than the sleep (review I1)', () => {
    // Slept 60 minutes and was awake for 1: the elapsed clock shows 1 minute.
    // The clock was then set to read 30 s after leaving, a rollback of 60.5
    // minutes: the wall clock lost more time than the elapsed clock gained.
    const left = at(10_000_000, 500);
    expect(shouldLockOnResume(true, left, { wall: 10_000_000 + 30_000, elapsed: 500 + 60_000 })).toBe(true);
  });

  it('known gap (review I1): a rollback within the time asleep is not detected without a native boot clock', () => {
    // Slept 60 minutes, awake 1; the clock set to read 2 minutes after leaving.
    // performance.now() stood still during the sleep, so nothing in JS can
    // tell this from a real 2-minute absence. Spec 7.3 and checklist 17.17.
    const left = at(10_000_000, 500);
    expect(shouldLockOnResume(true, left, { wall: 10_000_000 + 2 * 60_000, elapsed: 500 + 60_000 })).toBe(false);
  });

  it('ignores a small step back of the wall clock, such as a time sync', () => {
    expect(CLOCK_STEP_TOLERANCE_MS).toBe(10_000);
    const left = at(10_000_000, 500);
    const away = 60_000;
    expect(shouldLockOnResume(true, left, { wall: 10_000_000 + away - 5_000, elapsed: 500 + away })).toBe(false);
    expect(
      shouldLockOnResume(true, left, { wall: 10_000_000 + away - CLOCK_STEP_TOLERANCE_MS - 1, elapsed: 500 + away }),
    ).toBe(true);
  });

  it('tolerates a small step back on a short absence too (re-review M-b)', () => {
    // Two seconds away (a notification shade), the wall clock synced back 5 s.
    const left = at(10_000_000, 500);
    expect(shouldLockOnResume(true, left, { wall: 10_000_000 - 5_000, elapsed: 2_500 })).toBe(false);
    expect(shouldLockOnResume(true, left, { wall: 10_000_000 - CLOCK_STEP_TOLERANCE_MS - 1, elapsed: 2_500 })).toBe(
      true,
    );
  });

  it('does not lock on a short absence when both clocks agree', () => {
    expect(shouldLockOnResume(true, at(1_000, 500), { wall: 61_000, elapsed: 60_500 })).toBe(false);
  });
});

describe('readClock', () => {
  it('reads the wall clock and the elapsed clock', () => {
    jest.spyOn(Date, 'now').mockReturnValue(1_234);
    jest.spyOn(performance, 'now').mockReturnValue(56.5);
    expect(readClock()).toEqual({ wall: 1_234, elapsed: 56.5 });
    jest.restoreAllMocks();
  });
});

describe('gateView', () => {
  it('covers until the stores are read, then locks only when enabled and not unlocked', () => {
    expect(gateView({ hydrated: false, enabled: false, phase: 'cold' })).toBe('cover');
    expect(gateView({ hydrated: true, enabled: false, phase: 'cold' })).toBe('none');
    expect(gateView({ hydrated: true, enabled: true, phase: 'cold' })).toBe('lock');
    expect(gateView({ hydrated: true, enabled: true, phase: 'locked' })).toBe('lock');
    expect(gateView({ hydrated: true, enabled: true, phase: 'unlocked' })).toBe('none');
  });

  it('covers an unlocked app while it is away from the foreground (C5)', () => {
    expect(gateView({ hydrated: true, enabled: true, phase: 'unlocked', away: true })).toBe('cover');
    expect(gateView({ hydrated: true, enabled: true, phase: 'locked', away: true })).toBe('lock');
    expect(gateView({ hydrated: true, enabled: false, phase: 'unlocked', away: true })).toBe('none');
  });
});

describe('lockObscures', () => {
  it('is true while the lock screen or the cover is up', () => {
    expect(lockObscures({ enabled: false, phase: 'cold', away: true })).toBe(false);
    expect(lockObscures({ enabled: true, phase: 'cold', away: false })).toBe(true);
    expect(lockObscures({ enabled: true, phase: 'locked', away: false })).toBe(true);
    expect(lockObscures({ enabled: true, phase: 'unlocked', away: true })).toBe(true);
    expect(lockObscures({ enabled: true, phase: 'unlocked', away: false })).toBe(false);
  });
});
