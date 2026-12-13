import { agoParts, durationParts, formatClock, formatDateTime, formatDayMonth } from '../time';
import { DASH } from '../units';

describe('time', () => {
  const ts = new Date(2026, 0, 5, 7, 3).getTime();

  it('formats local dates and times', () => {
    expect(formatClock(ts)).toBe('07:03');
    expect(formatDayMonth(ts)).toBe('01-05');
    expect(formatDateTime(ts)).toBe('2026-01-05 07:03');
  });

  it('describes how long ago something happened', () => {
    const now = 1_000_000_000;
    expect(agoParts(now - 30_000, now)).toEqual({ unit: 'now', n: 0 });
    expect(agoParts(now + 5_000, now)).toEqual({ unit: 'now', n: 0 });
    expect(agoParts(now - 3 * 60_000, now)).toEqual({ unit: 'minutes', n: 3 });
    expect(agoParts(now - 2 * 3_600_000 - 1, now)).toEqual({ unit: 'hours', n: 2 });
    expect(agoParts(now - 3 * 86_400_000, now)).toEqual({ unit: 'days', n: 3 });
  });

  it('splits durations', () => {
    expect(durationParts(90_000)).toEqual({ days: 1, hours: 1, minutes: 0 });
    expect(durationParts(3_720)).toEqual({ days: 0, hours: 1, minutes: 2 });
    expect(durationParts(59)).toEqual({ days: 0, hours: 0, minutes: 0 });
  });

  it('switches unit exactly at the boundaries', () => {
    const now = 1_000_000_000;
    expect(agoParts(now - 59_999, now)).toEqual({ unit: 'now', n: 0 });
    expect(agoParts(now - 60_000, now)).toEqual({ unit: 'minutes', n: 1 });
    expect(agoParts(now - 3_599_999, now)).toEqual({ unit: 'minutes', n: 59 });
    expect(agoParts(now - 3_600_000, now)).toEqual({ unit: 'hours', n: 1 });
    expect(agoParts(now - 86_400_000, now)).toEqual({ unit: 'days', n: 1 });
    expect(durationParts(86_399)).toEqual({ days: 0, hours: 23, minutes: 59 });
    expect(durationParts(86_400)).toEqual({ days: 1, hours: 0, minutes: 0 });
  });

  it('never produces NaN', () => {
    const now = 1_000_000_000;
    expect(agoParts(Number.NaN, now)).toEqual({ unit: 'now', n: 0 });
    expect(agoParts(Infinity, now)).toEqual({ unit: 'now', n: 0 });
    expect(agoParts(now, Number.NaN)).toEqual({ unit: 'now', n: 0 });
    for (const bad of [Number.NaN, Infinity, -Infinity, -5]) {
      expect(durationParts(bad)).toEqual({ days: 0, hours: 0, minutes: 0 });
    }
    for (const bad of [Number.NaN, Infinity, 8.64e15 + 1]) {
      expect(formatClock(bad)).toBe(DASH);
      expect(formatDayMonth(bad)).toBe(DASH);
      expect(formatDateTime(bad)).toBe(DASH);
    }
  });

  it('formats across midnight in local time', () => {
    const late = new Date(2026, 11, 31, 23, 59).getTime();
    expect(formatDateTime(late)).toBe('2026-12-31 23:59');
    expect(formatDateTime(late + 60_000)).toBe('2027-01-01 00:00');
    expect(formatDayMonth(late + 60_000)).toBe('01-01');
  });
});
