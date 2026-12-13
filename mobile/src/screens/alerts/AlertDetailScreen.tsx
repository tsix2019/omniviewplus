import { router, Stack, useLocalSearchParams } from 'expo-router';
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import { apiErrorKey } from '@/api/errorKey';
import { isApiError } from '@/api/errors';
import { FreshnessBanner } from '@/components/FreshnessBanner';
import { alertDetail } from '@/data/alertText';
import { useAckAlert, useAlert, useAlertsLive } from '@/data/alerts';
import { alertDurationSeconds, canAck, isAckable, isAckGone } from '@/data/alertsModel';
import { formatDateTime } from '@/format/time';
import { formatNumber } from '@/format/units';
import { useDurationText, useNow } from '@/format/useNow';
import { deviceHref, parseIdParam } from '@/navigation/links';
import { useStackScreenOptions } from '@/navigation/stackColors';
import { useActiveHub } from '@/stores/hubs';
import { useTheme } from '@/theme/ThemeProvider';
import {
  AppText,
  Banner,
  Button,
  Card,
  EmptyState,
  ErrorState,
  ListRow,
  Screen,
  SeverityBadge,
  SkeletonList,
} from '@/ui';

/**
 * One alert, read from GET /api/v1/alerts/{id} (P4-f), with a cached copy
 * from the alert lists shown while it loads. Push notifications open it too
 * (openAlertFromPush).
 */
export default function AlertDetailScreen() {
  const { t, i18n } = useTranslation();
  const { spacing } = useTheme();
  const stackOptions = useStackScreenOptions();
  const id = parseIdParam(useLocalSearchParams().id);
  const hub = useActiveHub();
  const query = useAlert(id);
  const ack = useAckAlert();
  const now = useNow();
  useAlertsLive(id);
  const [pulling, setPulling] = useState(false);

  const alert = query.data;
  const duration = useDurationText(alert ? alertDurationSeconds(alert, now) : null);
  const allowAck = hub ? canAck(hub.user.role) : false;

  let content: ReactNode;
  if (id === null || (!alert && isApiError(query.error) && query.error.status === 404)) {
    content = <EmptyState title={t('alerts.notFound')} />;
  } else if (!alert) {
    content = query.isError ? (
      <ErrorState error={query.error} onRetry={() => void query.refetch()} />
    ) : (
      <SkeletonList rows={4} />
    );
  } else {
    const firing = alert.resolved_at === null;
    const detail = alertDetail(alert, t, i18n.language);
    content = (
      <>
        <Card>
          <View style={{ gap: spacing.sm }}>
            <SeverityBadge severity={alert.severity} />
            <AppText variant="title">{alert.title}</AppText>
            {detail !== '' ? <AppText variant="body">{detail}</AppText> : null}
          </View>
        </Card>
        <Card padded={false}>
          <ListRow
            title={t('alerts.device')}
            value={alert.device_name || t('alerts.hubProbe')}
            onPress={alert.device_id > 0 ? () => router.push(deviceHref(alert.device_id)) : undefined}
          />
          <ListRow title={t('alerts.state')} value={firing ? t('alerts.stateFiring') : t('alerts.stateResolved')} />
          <ListRow title={t('alerts.firedAt')} value={formatDateTime(alert.fired_at)} />
          {alert.resolved_at !== null ? (
            <ListRow title={t('alerts.resolvedAt')} value={formatDateTime(alert.resolved_at)} />
          ) : null}
          <ListRow title={t('alerts.duration')} value={duration} />
          {alert.value !== null ? <ListRow title={t('alerts.value')} value={formatNumber(alert.value, 2)} /> : null}
          {alert.acked_by !== '' ? (
            <ListRow
              title={t('alerts.ackedByTitle')}
              value={alert.acked_by}
              subtitle={alert.acked_at !== null ? formatDateTime(alert.acked_at) : undefined}
            />
          ) : null}
        </Card>
        {isAckable(alert) && allowAck ? (
          <Button label={t('alerts.ack')} loading={ack.isPending} onPress={() => ack.mutate(alert.id)} />
        ) : null}
        {isAckable(alert) && !allowAck ? (
          <AppText variant="footnote" tone="secondary">
            {t('alerts.ackNeedsOperator')}
          </AppText>
        ) : null}
        {ack.isError ? (
          isAckGone(ack.error) ? (
            <Banner tone="info" title={t('alerts.ackGone')} />
          ) : (
            <Banner tone="danger" title={t('alerts.ackFailed')} message={t(apiErrorKey(ack.error))} />
          )
        ) : null}
      </>
    );
  }

  const refresh = () => {
    setPulling(true);
    void query.refetch().finally(() => setPulling(false));
  };

  return (
    <>
      <Stack.Screen options={{ ...stackOptions, headerShown: true, title: t('alerts.detailTitle') }} />
      <Screen testID="alert-detail-screen" refreshing={pulling} onRefresh={id === null ? undefined : refresh}>
        {alert ? (
          <FreshnessBanner updatedAt={query.dataUpdatedAt} isFetching={query.isFetching} isError={query.isError} />
        ) : null}
        {content}
      </Screen>
    </>
  );
}
