import { formatClock, formatDayMonth } from '@/format/time';

export const RANGE_KEYS = ['1h', '24h', '7d', '30d'] as const;

export type RangeKey = (typeof RANGE_KEYS)[number];

const HOUR = 3_600_000;

export const RANGE_MS: Record<RangeKey, number> = {
  '1h': HOUR,
  '24h': 24 * HOUR,
  '7d': 7 * 24 * HOUR,
  '30d': 30 * 24 * HOUR,
};

/** How often a chart of this range refetches while it is on screen. */
export const RANGE_REFRESH_MS: Record<RangeKey, number | false> = {
  '1h': 60_000,
  '24h': 300_000,
  '7d': false,
  '30d': false,
};

export function rangeWindow(range: RangeKey, now: number): { from: number; to: number } {
  return { from: now - RANGE_MS[range], to: now };
}

export function formatTick(ts: number, range: RangeKey): string {
  return range === '1h' || range === '24h' ? formatClock(ts) : formatDayMonth(ts);
}
