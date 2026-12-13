import { DASH } from './units';

function pad(n: number): string {
  return String(n).padStart(2, '0');
}

function dateOf(ts: number): Date | null {
  const d = new Date(ts);
  return Number.isNaN(d.getTime()) ? null : d;
}

export function formatClock(ts: number): string {
  const d = dateOf(ts);
  if (!d) return DASH;
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function formatDayMonth(ts: number): string {
  const d = dateOf(ts);
  if (!d) return DASH;
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
}

export function formatDateTime(ts: number): string {
  const d = dateOf(ts);
  if (!d) return DASH;
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${formatClock(ts)}`;
}

export type AgoUnit = 'now' | 'minutes' | 'hours' | 'days';

export function agoParts(ts: number, now: number): { unit: AgoUnit; n: number } {
  if (!Number.isFinite(ts) || !Number.isFinite(now)) return { unit: 'now', n: 0 };
  const seconds = Math.max(0, now - ts) / 1000;
  if (seconds < 60) return { unit: 'now', n: 0 };
  if (seconds < 3600) return { unit: 'minutes', n: Math.floor(seconds / 60) };
  if (seconds < 86_400) return { unit: 'hours', n: Math.floor(seconds / 3600) };
  return { unit: 'days', n: Math.floor(seconds / 86_400) };
}

export interface DurationParts {
  days: number;
  hours: number;
  minutes: number;
}

export function durationParts(seconds: number): DurationParts {
  const total = Number.isFinite(seconds) ? Math.max(0, Math.floor(seconds)) : 0;
  return {
    days: Math.floor(total / 86_400),
    hours: Math.floor((total % 86_400) / 3600),
    minutes: Math.floor((total % 3600) / 60),
  };
}
