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

const BYTE_UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'] as const;

/** Sizes in binary units, exactly as the web panel prints them (web/src/utils/format.ts). */
export function formatBytes(value: MaybeNumber): string {
  if (!valid(value)) return DASH;
  let v = Math.abs(value);
  let i = 0;
  while (v >= 1024 && i < BYTE_UNITS.length - 1) {
    v /= 1024;
    i += 1;
  }
  const text = i === 0 ? String(Math.round(v)) : v.toFixed(1);
  return `${value < 0 ? '-' : ''}${text} ${BYTE_UNITS[i]}`;
}

/** Throughput uses the same binary units as the panel, so both show the same number for the same data. */
export function formatRate(bytesPerSecond: MaybeNumber): string {
  return valid(bytesPerSecond) ? `${formatBytes(bytesPerSecond)}/s` : DASH;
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
