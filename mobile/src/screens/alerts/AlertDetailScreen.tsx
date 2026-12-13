import { router, Stack, useLocalSearchParams } from 'expo-router';
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import { isApiError } from '@/api/errors';
import { FreshnessBanner } from '@/components/FreshnessBanner';
import { alertDetail } from '@/data/alertText';
import { useAlert, useAlertsLive } from '@/data/alerts';
import { alertDurationSeconds, canAck, isAckable } from '@/data/alertsModel';
import { formatDateTime } from '@/format/time';
import { formatNumber } from '@/format/units';
import { useDurationText, useNow } from '@/format/useNow';
import { deviceHref, parseIdParam } from '@/navigation/links';
import { routes } from '@/navigation/routes';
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

import { useAckFeedback } from './useAckFeedback';

/** The alert is gone from the hub: back to where the user came from, or to the alert list. */
function leave(): void {
  if (router.canGoBack()) router.back();
  else router.replace(routes.alerts);
}

/**
 * One alert, read from GET /api/v1/alerts/{id} (P4-f), with a cached copy
 * from the alert lists shown while it loads. Push notifications open it too
 * (openAlertFromPush).
 *
 * With review=ack (a notification's "Review & acknowledge", P4-s) it asks the
 * user to acknowledge, on the hub's own copy of the alert as just fetched,
 * never on the text of the push (which anyone holding the push token could
 * forge): a prompt naming the hub, or why there is nothing to acknowledge.
 * Nothing is posted until the user presses Acknowledge.
 */
export default function AlertDetailScreen() {
  const { t, i18n } = useTranslation();
  const { spacing } = useTheme();
  const stackOptions = useStackScreenOptions();
  const params = useLocalSearchParams();
  const id = parseIdParam(params.id);
  const review = params.review === 'ack';
  const [reviewed, setReviewed] = useState(false);
  // The review belongs to this visit: what was on screen before it opened
  // does not count, and neither does another hub switched to later.
  const [mountedAt] = useState(Date.now);
  const hub = useActiveHub();
  const [openedHubId] = useState(() => hub?.id ?? null);
  const query = useAlert(id);
  const ack = useAckFeedback({ onGone: leave });
  const now = useNow();
  useAlertsLive(id);
  const [pulling, setPulling] = useState(false);

  const alert = query.data;
  const duration = useDurationText(alert ? alertDurationSeconds(alert, now) : null);
  const allowAck = hub ? canAck(hub.user.role) : false;
  // The review prompt only stands on the hub's answer to a GET that completed
  // after this screen opened. dataUpdatedAt moves only when a fetch succeeds:
  // a copy restored from disk keeps its stored time, and live patches
  // (mergeLive) keep the time of the fetch they patch. So a placeholder from
  // the lists, a restored copy, a live-patched copy and the copy a failed
  // refetch left never show it. It also stays with the hub it was opened for.
  const sameHub = hub !== null && hub.id === openedHubId;
  const reviewReady =
    review &&
    sameHub &&
    !reviewed &&
    query.isSuccess &&
    !query.isPlaceholderData &&
    query.isFetchedAfterMount &&
    query.dataUpdatedAt >= mountedAt;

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
    let reviewBanner: ReactNode = null;
    if (reviewReady) {
      if (!firing) reviewBanner = <Banner tone="info" title={t('push.reviewResolved')} testID="ack-review" />;
      else if (alert.acked_by !== '')
        reviewBanner = (
          <Banner tone="info" title={t('push.reviewAcked', { user: alert.acked_by })} testID="ack-review" />
        );
      else if (allowAck)
        reviewBanner = (
          <Banner
            tone="warning"
            title={t('push.reviewTitle', { hub: hub?.name ?? '' })}
            message={t('push.reviewMessage')}
            testID="ack-review"
          />
        );
    }
    content = (
      <>
        {reviewBanner}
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
        {isAckable(alert) && allowAck && (!review || reviewReady || (reviewed && sameHub)) ? (
          <Button
            label={t('alerts.ack')}
            loading={ack.pendingId === alert.id}
            onPress={() => {
              setReviewed(true);
              ack.acknowledge(alert.id);
            }}
          />
        ) : null}
        {isAckable(alert) && !allowAck ? (
          <AppText variant="footnote" tone="secondary">
            {t('alerts.ackNeedsOperator')}
          </AppText>
        ) : null}
        {/* A 404 leaves the screen (useAckFeedback announces it); other failures stay here. */}
        {ack.failure && !ack.failure.gone ? (
          <Banner tone="danger" title={ack.failure.title} message={ack.failure.message} announce={false} />
        ) : null}
      </>
    );
  }

  const refresh = () => {
    setPulling(true);
    ack.clear();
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
