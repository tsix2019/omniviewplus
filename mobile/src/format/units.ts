export const DASH = '\u2014';

type MaybeNumber = number | null | undefined;

function valid(value: MaybeNumber): value is number {
  return typeof value === 'number' && Number.isFinite(value);
}

/** toFixed without trailing zeros: 48.0 → "48", 12.50 → "12.5". */
function trimmed(value: number, digits: number): string {
  return Number(value.toFixed(digits)).toString();
}

export function formatPercent(value: MaybeNumber, digits = 1): string {
  return valid(value) ? `${trimmed(value, digits)}%` : DASH;
}

export function formatNumber(value: MaybeNumber, digits = 0): string {
  return valid(value) ? trimmed(value, digits) : DASH;
}

function scaled(value: number, step: number, units: readonly string[]): string {
  let v = value;
  let i = 0;
  while (Math.abs(v) >= step && i < units.length - 1) {
    v /= step;
    i += 1;
  }
  const text = i === 0 || Math.abs(v) >= 10 ? String(Math.round(v)) : trimmed(v, 1);
  return `${text} ${units[i]}`;
}

const BYTE_UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'] as const;
const RATE_UNITS = ['B/s', 'kB/s', 'MB/s', 'GB/s', 'TB/s'] as const;

/** Sizes in binary units (what operating systems show for memory and disks). */
export function formatBytes(value: MaybeNumber): string {
  return valid(value) ? scaled(value, 1024, BYTE_UNITS) : DASH;
}

/** Network and disk throughput in decimal units. */
export function formatRate(bytesPerSecond: MaybeNumber): string {
  return valid(bytesPerSecond) ? scaled(bytesPerSecond, 1000, RATE_UNITS) : DASH;
}

export function formatLatency(ms: MaybeNumber): string {
  if (!valid(ms)) return DASH;
  return ms < 1000 ? `${Math.round(ms)} ms` : `${trimmed(ms / 1000, 1)} s`;
}

export type UsageTone = 'default' | 'warning' | 'danger';

export function usageTone(pct: MaybeNumber): UsageTone {
  if (!valid(pct)) return 'default';
  if (pct >= 90) return 'danger';
  if (pct >= 75) return 'warning';
  return 'default';
}
