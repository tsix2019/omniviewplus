import { useTranslation } from 'react-i18next';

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

/** Says that the screen shows cached data, and how old it is. Renders nothing for fresh data. */
export function FreshnessBanner({ updatedAt, isFetching, isError, testID = 'freshness-banner' }: FreshnessBannerProps) {
  const { t } = useTranslation();
  const online = useOnline();
  const now = useNow();
  const state = freshness({ updatedAt, isFetching, isError, online, now });
  const ago = useAgo(state.kind === 'fresh' ? null : state.updatedAt);
  if (state.kind === 'fresh') return null;
  return (
    <Banner
      testID={testID}
      tone={state.kind === 'refreshing' ? 'info' : 'warning'}
      title={t(TITLES[state.kind])}
      message={t('freshness.showingFrom', { ago })}
    />
  );
}
