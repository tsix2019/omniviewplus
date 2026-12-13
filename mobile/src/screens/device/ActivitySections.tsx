import type { UseQueryResult } from '@tanstack/react-query';
import { router } from 'expo-router';
import { useMemo, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { AlertList, ProbeList } from '@/api/types';
import { AlertSummaryRow } from '@/components/AlertSummaryRow';
import { Section } from '@/components/Section';
import { PROBE_STATE_KEYS, probeState, probeSubtitle, sortProbes } from '@/data/probeModel';
import { alertHref, probeHref } from '@/navigation/links';
import { AppText, Card, ErrorState, ListRow, SkeletonList } from '@/ui';

/** The device's probes, failing ones first; each opens its probe. */
export function ProbesSection({ deviceId, query }: { deviceId: number; query: UseQueryResult<ProbeList, Error> }) {
  const { t } = useTranslation();
  const probes = useMemo(() => sortProbes(query.data?.items ?? []), [query.data]);
  let body: ReactNode;
  if (query.data) {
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
              title={probe.name}
              subtitle={probeSubtitle(probe, t)}
              value={t(PROBE_STATE_KEYS[probeState(probe)])}
              onPress={() => router.push(probeHref(probe.id, deviceId))}
            />
          ))}
        </Card>
      );
  } else if (query.isError) {
    body = <ErrorState error={query.error} onRetry={() => void query.refetch()} />;
  } else {
    body = <SkeletonList rows={2} />;
  }
  return <Section title={t('device.probes')}>{body}</Section>;
}

/** The device's latest alerts, firing or resolved; each opens its alert. */
export function RecentAlertsSection({ query }: { query: UseQueryResult<AlertList, Error> }) {
  const { t } = useTranslation();
  let body: ReactNode;
  if (query.data) {
    body =
      query.data.items.length === 0 ? (
        <AppText variant="footnote" tone="secondary">
          {t('device.noAlerts')}
        </AppText>
      ) : (
        <Card padded={false}>
          {query.data.items.map((alert) => (
            <AlertSummaryRow key={alert.id} alert={alert} onPress={() => router.push(alertHref(alert.id))} />
          ))}
        </Card>
      );
  } else if (query.isError) {
    body = <ErrorState error={query.error} onRetry={() => void query.refetch()} />;
  } else {
    body = <SkeletonList rows={2} />;
  }
  return <Section title={t('device.recentAlerts')}>{body}</Section>;
}
