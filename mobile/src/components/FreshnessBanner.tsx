import { useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { AccessibilityInfo } from 'react-native';

import { freshness } from '@/data/freshness';
import { useOnline } from '@/data/network';
import { useAgo, useNow } from '@/format/useNow';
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

/**
 * Says that the screen shows cached data, and how old it is. Renders nothing
 * for fresh data. The age ticks every minute, so the banner is not a live
 * region (TalkBack would read it again each time); a change of state after
 * mount is announced once instead, by its title (review M2).
 */
export function FreshnessBanner({ updatedAt, isFetching, isError, testID = 'freshness-banner' }: FreshnessBannerProps) {
  const { t } = useTranslation();
  const online = useOnline();
  const now = useNow();
  const state = freshness({ updatedAt, isFetching, isError, online, now });
  const ago = useAgo(state.kind === 'fresh' ? null : state.updatedAt);
  const title = state.kind === 'fresh' ? null : t(TITLES[state.kind]);

  const shown = useRef(state.kind);
  useEffect(() => {
    if (shown.current === state.kind) return;
    shown.current = state.kind;
    if (title !== null) AccessibilityInfo.announceForAccessibility(title);
  }, [state.kind, title]);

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
