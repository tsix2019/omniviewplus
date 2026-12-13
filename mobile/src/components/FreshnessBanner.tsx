import { useIsFocused } from 'expo-router';
import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';

import { freshness } from '@/data/freshness';
import { useOnline } from '@/data/network';
import { useAgo, useNow } from '@/format/useNow';
import { announceUnlessLocked } from '@/security/lockState';
import { Banner } from '@/ui';

export interface FreshnessBannerProps {
  /** dataUpdatedAt of the screen's main query; 0 when there is no data. */
  updatedAt: number;
  isFetching: boolean;
  isError: boolean;
  testID?: string;
}

const TITLES = {
  offline: 'freshness.offlineTitle',
  failed: 'freshness.failedTitle',
  refreshing: 'freshness.refreshingTitle',
} as const;

type Kind = keyof typeof TITLES;

// Only these are announced, as Banner's live region did for warnings; a
// refresh happens on almost every refocus and is not worth an interruption.
const ANNOUNCED: ReadonlySet<Kind> = new Set<Kind>(['offline', 'failed']);

/** Banners that switch to the same state within this time announce it once. */
const DEDUPE_MS = 5_000;

// announceForAccessibility is global: every mounted banner reacts to the same
// network change, so one change must produce one announcement (re-review I2).
let lastAnnounced: { kind: Kind; at: number } | null = null;

function announceOnce(kind: Kind, title: string): void {
  const now = Date.now();
  if (lastAnnounced && lastAnnounced.kind === kind && now >= lastAnnounced.at && now - lastAnnounced.at < DEDUPE_MS) {
    return;
  }
  lastAnnounced = { kind, at: now };
  // Silent behind the app lock: the screen is hidden (Task 14 review M3).
  announceUnlessLocked(title);
}

export function __resetAnnouncementsForTests(): void {
  lastAnnounced = null;
}

/**
 * Says that the screen shows cached data, and how old it is. Renders nothing
 * for fresh data. The age ticks every minute, so the banner is not a live
 * region (TalkBack would read it again each time). Instead a change to
 * offline or failed after mount is announced by its title, only from the
 * focused screen and once across all mounted banners (review M2, re-review I2).
 */
export function FreshnessBanner({ updatedAt, isFetching, isError, testID = 'freshness-banner' }: FreshnessBannerProps) {
  const { t } = useTranslation();
  const online = useOnline();
  const now = useNow();
  const state = freshness({ updatedAt, isFetching, isError, online, now });
  const ago = useAgo(state.kind === 'fresh' ? null : state.updatedAt);
  const title = state.kind === 'fresh' ? null : t(TITLES[state.kind]);
  const focused = useIsFocused();

  // Updated even while unfocused, so a later focus never replays an old change.
  const shown = useRef(state.kind);
  useEffect(() => {
    if (shown.current === state.kind) return;
    shown.current = state.kind;
    if (!focused || state.kind === 'fresh' || title === null || !ANNOUNCED.has(state.kind)) return;
    announceOnce(state.kind, title);
  }, [state.kind, title, focused]);

  if (state.kind === 'fresh' || title === null) return null;
  return (
    <Banner
      testID={testID}
      tone={state.kind === 'refreshing' ? 'info' : 'warning'}
      title={title}
      message={t('freshness.showingFrom', { ago })}
      announce={false}
    />
  );
}
