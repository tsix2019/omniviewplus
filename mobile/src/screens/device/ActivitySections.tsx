import { router } from 'expo-router';
import { memo, useMemo, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { AlertList, ProbeList } from '@/api/types';
import { AlertSummaryRow } from '@/components/AlertSummaryRow';
import { Section } from '@/components/Section';
import { PROBE_STATE_KEYS, probeState, probeSubtitle, sortProbes } from '@/data/probeModel';
import { stripHidden } from '@/format/text';
import { alertHref, probeHref } from '@/navigation/links';
import { AppText, Card, ErrorState, ListRow, SkeletonList } from '@/ui';

/**
 * What a section shows of its query. The query object itself is new on every
 * render; these fields keep their identity until the query changes, so the
 * memoised sections skip the screen's renders for live reports (review I1).
 * onRetry must be stable (useCallback over the query's refetch).
 */
export interface QueryState<T> {
  data: T | undefined;
  error: Error | null;
  onRetry: () => void;
}

export interface ProbesSectionProps extends QueryState<ProbeList> {
  deviceId: number;
  /** The device's capabilities, so a probe the agent does not run reads as on the probe screens. */
  capabilities: readonly string[];
}

/** The device's probes, failing ones first; each opens its probe. */
export const ProbesSection = memo(function ProbesSection({ deviceId, capabilities, data, error, onRetry }: ProbesSectionProps) {
  const { t } = useTranslation();
  const probes = useMemo(() => sortProbes(data?.items ?? []), [data]);
  let body: ReactNode;
  if (data) {
    body =
      probes.length === 0 ? (
        <AppText variant="footnote" tone="secondary">
          {t('device.noProbes')}
        </AppText>
      ) : (
        <Card padded={false}>
          {probes.map((probe) => (
            <ListRow
              key={probe.id}
              title={stripHidden(probe.name)}
              subtitle={probeSubtitle(probe, t)}
              value={t(PROBE_STATE_KEYS[probeState(probe, capabilities)])}
              onPress={() => router.push(probeHref(probe.id, deviceId))}
            />
          ))}
        </Card>
      );
  } else if (error) {
    body = <ErrorState error={error} onRetry={onRetry} />;
  } else {
    body = <SkeletonList rows={2} />;
  }
  return <Section title={t('device.probes')}>{body}</Section>;
});

/** The device's latest alerts, firing or resolved; each opens its alert. */
export const RecentAlertsSection = memo(function RecentAlertsSection({ data, error, onRetry }: QueryState<AlertList>) {
  const { t } = useTranslation();
  let body: ReactNode;
  if (data) {
    body =
      data.items.length === 0 ? (
        <AppText variant="footnote" tone="secondary">
          {t('device.noAlerts')}
        </AppText>
      ) : (
        <Card padded={false}>
          {data.items.map((alert) => (
            <AlertSummaryRow key={alert.id} alert={alert} onPress={() => router.push(alertHref(alert.id))} />
          ))}
        </Card>
      );
  } else if (error) {
    body = <ErrorState error={error} onRetry={onRetry} />;
  } else {
    body = <SkeletonList rows={2} />;
  }
  return <Section title={t('device.recentAlerts')}>{body}</Section>;
});
