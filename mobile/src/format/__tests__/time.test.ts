import { agoParts, durationParts, formatClock, formatDateTime, formatDayMonth } from '../time';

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
});
