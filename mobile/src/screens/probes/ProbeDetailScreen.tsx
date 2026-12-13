import { router, Stack, useIsFocused, useLocalSearchParams } from 'expo-router';
import type { TFunction } from 'i18next';
import { useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import { MetricChart } from '@/charts/MetricChart';
import { FreshnessBanner } from '@/components/FreshnessBanner';
import { useDevice } from '@/data/device';
import { useOverview } from '@/data/overview';
import { latencySeries, PROBE_STATE_KEYS, probeState, uptimePercent, type ProbeState } from '@/data/probeModel';
import {
  hasLatencyChart,
  historyPoints,
  intervalSeconds,
  probeKindKey,
  probeTitle,
  probeValue,
  useProbe,
  useProbeHistory,
  useProbeLive,
} from '@/data/probes';
import { stripHidden } from '@/format/text';
import { DASH, formatPercent } from '@/format/units';
import { useAgo, useDurationText } from '@/format/useNow';
import { deviceHref, parseIdParam } from '@/navigation/links';
import { useStackScreenOptions } from '@/navigation/stackColors';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Banner, Card, EmptyState, ErrorState, ListRow, Screen, SkeletonList, StatTile } from '@/ui';

/** Whole minutes from two minutes up read as a duration ("5 min", "12 h 0 min"); shorter or odd intervals in seconds. */
function useIntervalText(t: TFunction, seconds: number | null): string {
  const whole = seconds !== null && seconds >= 120 && seconds % 60 === 0;
  const duration = useDurationText(whole ? seconds : null);
  if (seconds === null) return DASH;
  return whole ? duration : t('probe.everySeconds', { n: seconds });
}

/** Why the agent does not run the probe (web probeStatus): a banner title and message. */
const UNSUPPORTED_TEXT: Partial<Record<ProbeState, { title: string; message: string }>> = {
  needsUpgrade: { title: 'probe.agentUpgradeTitle', message: 'probe.agentUpgradeMessage' },
  notAvailable: { title: 'probe.notAvailableTitle', message: 'probe.notAvailableMessage' },
};

function capabilitiesOf(data: unknown): string[] | null {
  const caps = (data as { device?: { capabilities?: unknown } } | undefined)?.device?.capabilities;
  return Array.isArray(caps) && caps.every((c) => typeof c === 'string') ? caps : null;
}

/** A device's name as shown, or null when `name` is not a non-empty string. */
function shownName(name: unknown): string | null {
  const text = typeof name === 'string' ? stripHidden(name) : '';
  return text === '' ? null : text;
}

/**
 * One probe (spec 7.2): its state and last value, availability over 24 hours
 * and the latency chart. Opened from a device (`?device=`), the probe comes
 * from the device's list and follows the device's live probe results
 * (topic device:<id> only); otherwise it comes from the list of every probe,
 * polled while focused (hub-run probes send no live events). Nothing polls
 * while the screen is covered. A probe the agent does not run says why, as
 * the panel does, from the device's capabilities; those are read again on a
 * pull, a resync and (without a device stream) a return to the foreground,
 * so the reason follows an agent upgrade. "Runs on" names the device from
 * its details when read, otherwise from the cached overview, which is never
 * requested here.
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
  const history = useProbeHistory(id, { poll: focused });
  // The device's capabilities tell why its agent does not run the probe; read
  // only for such a probe (usually cached by the device screen). Opened from a
  // device, the stream's resync reads them again; opened from the list of
  // every probe there is no stream, so the return to the foreground does.
  const unsupportedOn = probe && probe.agent_supported === false ? probe.device_id : null;
  const device = useDevice(unsupportedOn, { refetchOnWindowFocus: deviceId === null });
  useProbeLive(deviceId, { device: unsupportedOn !== null });
  const overview = useOverview({ enabled: false });
  const state = probe ? probeState(probe, capabilitiesOf(device.data)) : null;
  const lastChecked = useAgo(probe && probe.last_checked_at > 0 ? probe.last_checked_at : null);
  const interval = useIntervalText(t, probe ? intervalSeconds(probe) : null);
  const points = useMemo(() => historyPoints(history.data), [history.data]);
  const uptime = uptimePercent(points);
  const series = useMemo(
    () => (history.data ? [latencySeries(points, t('probe.latency'))] : []),
    [history.data, points, t],
  );

  const [pulling, setPulling] = useState(false);
  const refresh = () => {
    setPulling(true);
    const deviceRefetch = unsupportedOn !== null ? [device.refetch()] : [];
    void Promise.all([query.refetch(), history.refetch(), ...deviceRefetch]).finally(() => setPulling(false));
  };

  let content: ReactNode;
  if (id === null || (query.data && !probe)) {
    content = <EmptyState title={t('probe.notFound')} />;
  } else if (!probe) {
    content = query.isError ? <ErrorState error={query.error} onRetry={() => void query.refetch()} /> : <SkeletonList rows={4} />;
  } else {
    const value = probeValue(probe);
    const unsupported = state ? UNSUPPORTED_TEXT[state] : undefined;
    const kindKey = probeKindKey(probe.kind);
    const target = stripHidden(probe.target);
    const ownerId = probe.device_id;
    const ownerName =
      ownerId === null
        ? null
        : (shownName(device.data?.device?.name) ??
          shownName(overview.data?.devices?.find((d) => d.id === ownerId)?.name));
    content = (
      <>
        <FreshnessBanner updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} isError={query.isError} />
        {unsupported ? <Banner tone="warning" title={t(unsupported.title)} message={t(unsupported.message)} /> : null}
        <Card>
          <View style={{ gap: spacing.xs }}>
            <AppText variant="title">{t(PROBE_STATE_KEYS[state ?? 'unknown'])}</AppText>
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
            value={ownerId === null ? t('probe.hubRunner') : (ownerName ?? t('probe.agentRunner'))}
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
