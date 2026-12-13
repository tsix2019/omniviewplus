import { router, useIsFocused } from 'expo-router';
import { useCallback, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import { FreshnessBanner } from '@/components/FreshnessBanner';
import { LiveIndicator } from '@/components/LiveIndicator';
import { useOverview, useOverviewLive } from '@/data/overview';
import { filterDevices, type DeviceSort } from '@/data/overviewModel';
import { deviceHref, screenRoutes } from '@/navigation/links';
import { routes } from '@/navigation/routes';
import { useActiveHub } from '@/stores/hubs';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Card, EmptyState, ErrorState, Screen, SegmentedControl, SkeletonList, TextField } from '@/ui';

import { DeviceCard } from './DeviceCard';
import { GroupChips } from './GroupChips';
import { SummaryTiles } from './SummaryTiles';

const LIVE_KEYS = {
  connecting: 'live.connecting',
  open: 'live.open',
  reconnecting: 'live.reconnecting',
  closed: 'live.closed',
} as const;

/**
 * The device list lives in Screen's ScrollView, not a FlatList: the native tab
 * bar only shrinks on scroll and scrolls to top on a tab press for a ScrollView
 * (plan library facts). Every card is therefore mounted; DeviceCard is
 * memoised with a stable onOpen, so a live event renders only the changed
 * card (review I3). A FlatList would only pay off for hundreds of devices.
 */
export default function OverviewScreen() {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const hub = useActiveHub();
  const focused = useIsFocused();
  const overview = useOverview({ poll: focused });
  const live = useOverviewLive();
  const [query, setQuery] = useState('');
  const [group, setGroup] = useState<string | null>(null);
  const [sort, setSort] = useState<DeviceSort>('status');
  // Only a pull shows the refresh spinner, not the background refetches live events cause.
  const [pulling, setPulling] = useState(false);
  const openDevice = useCallback((id: number) => router.push(deviceHref(id)), []);

  const data = overview.data;
  // A group that is gone (renamed, or another hub) filters nothing.
  const activeGroup = group !== null && data?.groups.includes(group) ? group : null;
  const devices = useMemo(
    () => (data ? filterDevices(data.devices, { query, group: activeGroup, sort }) : []),
    [data, query, activeGroup, sort],
  );

  if (!hub) return null;

  const sortOptions = [
    { value: 'status', label: t('overview.sortStatus') },
    { value: 'name', label: t('overview.sortName') },
    { value: 'cpu', label: t('overview.sortCpu') },
    { value: 'mem', label: t('overview.sortMem') },
  ] as const;

  const signedInAs = t('overview.signedInAs', { user: hub.user.username });
  // The card is one button, so it reads out what it shows.
  const hubLabel = [
    t('overview.hubA11y', { name: hub.name }),
    signedInAs,
    t('live.a11y', { state: t(LIVE_KEYS[live]) }),
  ].join(t('overview.a11ySeparator'));

  const refresh = () => {
    setPulling(true);
    void overview.refetch().finally(() => setPulling(false));
  };
  const retry = () => void overview.refetch();

  return (
    <Screen testID="overview-screen" bottomInset={false} refreshing={pulling} onRefresh={refresh}>
      <FreshnessBanner updatedAt={overview.dataUpdatedAt} isFetching={overview.isFetching} isError={overview.isError} />
      <Card onPress={() => router.push(screenRoutes.hubs)} accessibilityLabel={hubLabel} accessibilityHint={t('overview.hubHint')}>
        {/* Covered by the card's label; on Android the live indicator would be an extra stop. */}
        <View style={{ gap: spacing.xs }} importantForAccessibility="no-hide-descendants" accessibilityElementsHidden>
          <AppText variant="headline">{hub.name}</AppText>
          <AppText variant="footnote" tone="secondary">
            {signedInAs}
          </AppText>
          <LiveIndicator state={live} />
        </View>
      </Card>

      {data ? (
        <>
          <SummaryTiles
            summary={data.summary}
            onAlerts={() => router.navigate(routes.alerts)}
            onProbes={() => router.push(screenRoutes.probes)}
          />
          <TextField
            label={t('overview.searchLabel')}
            placeholder={t('overview.searchPlaceholder')}
            value={query}
            onChangeText={setQuery}
            autoCapitalize="none"
            autoCorrect={false}
            clearButtonMode="while-editing"
          />
          {data.groups.length > 0 ? <GroupChips groups={data.groups} value={activeGroup} onChange={setGroup} /> : null}
          <SegmentedControl
            options={sortOptions}
            value={sort}
            onChange={setSort}
            accessibilityLabel={t('overview.sortLabel')}
          />
          {data.devices.length === 0 ? (
            <EmptyState title={t('overview.emptyTitle')} message={t('overview.emptyMessage')} />
          ) : devices.length === 0 ? (
            <EmptyState title={t('overview.noMatches')} />
          ) : (
            devices.map((device) => (
              <DeviceCard key={device.id} device={device} onOpen={openDevice} />
            ))
          )}
        </>
      ) : overview.isError ? (
        <ErrorState error={overview.error} onRetry={retry} />
      ) : (
        <SkeletonList rows={4} />
      )}
    </Screen>
  );
}
