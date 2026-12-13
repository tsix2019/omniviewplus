import { router, Stack, useIsFocused, useLocalSearchParams } from 'expo-router';
import type { TFunction } from 'i18next';
import { useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import { MetricChart } from '@/charts/MetricChart';
import { FreshnessBanner } from '@/components/FreshnessBanner';
import { useDeviceLive } from '@/data/device';
import {
  hasLatencyChart,
  latencySeries,
  PROBE_STATE_KEYS,
  probeKindKey,
  probeState,
  probeTitle,
  probeValue,
  uptimePercent,
  useProbe,
  useProbeHistory,
} from '@/data/probes';
import { stripHidden } from '@/format/text';
import { formatPercent } from '@/format/units';
import { useAgo, useDurationText } from '@/format/useNow';
import { deviceHref, parseIdParam } from '@/navigation/links';
import { useStackScreenOptions } from '@/navigation/stackColors';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Banner, Card, EmptyState, ErrorState, ListRow, Screen, SkeletonList, StatTile } from '@/ui';

/** Whole minutes from two minutes up read as a duration ("5 min", "12 h 0 min"); shorter or odd intervals in seconds. */
function useIntervalText(t: TFunction, seconds: number): string {
  const whole = Number.isFinite(seconds) && seconds >= 120 && seconds % 60 === 0;
  const duration = useDurationText(whole ? seconds : null);
  return whole ? duration : t('probe.everySeconds', { n: seconds });
}

/**
 * One probe (spec 7.2): its state and last value, availability over 24 hours
 * and the latency chart. Opened from a device (`?device=`), the probe comes
 * from the device's list and follows the device's live results; otherwise it
 * comes from the list of every probe, polled while focused (hub-run probes
 * send no live events).
 */
export default function ProbeDetailScreen() {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const stackOptions = useStackScreenOptions();
  const focused = useIsFocused();
  const params = useLocalSearchParams<{ id?: string | string[]; device?: string | string[] }>();
  const id = parseIdParam(params.id);
  const deviceId = id === null ? null : parseIdParam(params.device);
  const { probe, query } = useProbe(id, deviceId, { poll: focused });
  const history = useProbeHistory(id);
  useDeviceLive(deviceId);
  const lastChecked = useAgo(probe && probe.last_checked_at > 0 ? probe.last_checked_at : null);
  const interval = useIntervalText(t, probe?.interval_sec ?? Number.NaN);
  const uptime = uptimePercent(history.data?.points ?? []);
  const series = useMemo(
    () => (history.data ? [latencySeries(history.data.points, t('probe.latency'))] : []),
    [history.data, t],
  );

  const [pulling, setPulling] = useState(false);
  const refresh = () => {
    setPulling(true);
    void Promise.all([query.refetch(), history.refetch()]).finally(() => setPulling(false));
  };

  let content: ReactNode;
  if (id === null || (query.data && !probe)) {
    content = <EmptyState title={t('probe.notFound')} />;
  } else if (!probe) {
    content = query.isError ? <ErrorState error={query.error} onRetry={() => void query.refetch()} /> : <SkeletonList rows={4} />;
  } else {
    const value = probeValue(probe);
    const kindKey = probeKindKey(probe.kind);
    const target = stripHidden(probe.target);
    const ownerId = probe.device_id;
    content = (
      <>
        <FreshnessBanner updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} isError={query.isError} />
        {!probe.agent_supported ? (
          <Banner tone="warning" title={t('probe.agentUpgradeTitle')} message={t('probe.agentUpgradeMessage')} />
        ) : null}
        <Card>
          <View style={{ gap: spacing.xs }}>
            <AppText variant="title">{t(PROBE_STATE_KEYS[probeState(probe)])}</AppText>
            <AppText variant="footnote" tone="secondary">
              {t('probe.checkedAgo', { ago: lastChecked })}
            </AppText>
            {value ? <AppText variant="body">{t(value.key, value.params)}</AppText> : null}
          </View>
        </Card>
        <StatTile label={t('probe.uptime24h')} value={formatPercent(uptime, 2)} />
        <Card>
          <ListRow title={t('probe.kind')} value={kindKey ? t(kindKey) : stripHidden(probe.kind)} />
          {target !== '' ? <ListRow title={t('probe.target')} value={target} /> : null}
          <ListRow title={t('probe.interval')} value={interval} />
          <ListRow
            title={t('probe.runsOn')}
            value={ownerId === null ? t('probe.hubRunner') : t('probe.agentRunner')}
            onPress={ownerId === null ? undefined : () => router.push(deviceHref(ownerId))}
          />
        </Card>
        {hasLatencyChart(probe.kind) ? (
          <MetricChart
            title={t('probe.latencyChart')}
            series={series}
            range="24h"
            unit="ms"
            loading={history.isPending}
            error={history.isError && !history.data ? history.error : undefined}
            onRetry={() => void history.refetch()}
          />
        ) : null}
      </>
    );
  }

  return (
    <>
      <Stack.Screen
        options={{ ...stackOptions, headerShown: true, title: probe ? probeTitle(probe) : t('probe.title') }}
      />
      <Screen testID="probe-detail-screen" refreshing={pulling} onRefresh={refresh}>
        {content}
      </Screen>
    </>
  );
}
