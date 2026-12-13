import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';

import { agoParts, durationParts } from './time';
import { DASH } from './units';

/** The current time, refreshed every `intervalMs` so relative times stay right. */
export function useNow(intervalMs = 30_000): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), intervalMs);
    return () => clearInterval(id);
  }, [intervalMs]);
  return now;
}

/** Relative time in the app language ("5 min ago"); "never" for a missing or zero time. */
export function useAgo(ts: number | null | undefined): string {
  const { t } = useTranslation();
  const now = useNow();
  if (ts === null || ts === undefined || !Number.isFinite(ts) || ts <= 0) return t('time.never');
  const { unit, n } = agoParts(ts, now);
  switch (unit) {
    case 'now':
      return t('time.justNow');
    case 'minutes':
      return t('time.minutesAgo', { n });
    case 'hours':
      return t('time.hoursAgo', { n });
    default:
      return t('time.daysAgo', { n });
  }
}

/** An uptime or alert duration in seconds, as days and hours, hours and minutes, or minutes. */
export function useDurationText(seconds: number | null | undefined): string {
  const { t } = useTranslation();
  if (seconds === null || seconds === undefined || !Number.isFinite(seconds)) return DASH;
  const { days, hours, minutes } = durationParts(seconds);
  if (days > 0) return t('time.durationDays', { d: days, h: hours });
  if (hours > 0) return t('time.durationHours', { h: hours, m: minutes });
  return t('time.durationMinutes', { m: minutes });
}
