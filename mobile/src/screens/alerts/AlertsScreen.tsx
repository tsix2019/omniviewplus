import { router } from 'expo-router';
import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { apiErrorKey } from '@/api/errorKey';
import { FreshnessBanner } from '@/components/FreshnessBanner';
import { useAckAlert, useAlertHistory, useAlertsLive, useFiringAlerts } from '@/data/alerts';
import { canAck, historyItems, isAckGone } from '@/data/alertsModel';
import { alertHref } from '@/navigation/links';
import { useActiveHub } from '@/stores/hubs';
import { Banner, Button, Card, EmptyState, ErrorState, Screen, SegmentedControl, SkeletonList } from '@/ui';

import { AlertRow } from './AlertRow';

type Segment = 'firing' | 'history';

/**
 * Firing and past alerts. The firing list follows the stream (a fired alert
 * appears without a refresh); the history is read 50 at a time. The lists
 * live in Screen's ScrollView, not a FlatList, so the native tab bar shrinks
 * on scroll and a tab press scrolls to the top (as on the overview).
 */
export default function AlertsScreen() {
  const { t } = useTranslation();
  const hub = useActiveHub();
  const [segment, setSegment] = useState<Segment>('firing');
  const firing = useFiringAlerts();
  const history = useAlertHistory(segment === 'history');
  const ack = useAckAlert();
  useAlertsLive();
  // Only a pull shows the refresh spinner, not the refetches live events and focus cause.
  const [pulling, setPulling] = useState(false);

  if (!hub) return null;

  const allowAck = canAck(hub.user.role);
  const rowProps = {
    canAck: allowAck,
    onAck: (id: number) => ack.mutate(id),
    onOpen: (id: number) => router.push(alertHref(id)),
  };
  const acking = (id: number) => ack.isPending && ack.variables === id;

  let body: ReactNode;
  if (segment === 'firing') {
    if (firing.data) {
      body =
        firing.data.items.length === 0 ? (
          <EmptyState title={t('alerts.noneFiringTitle')} message={t('alerts.noneFiringMessage')} />
        ) : (
          <>
            <Card padded={false}>
              {firing.data.items.map((alert) => (
                <AlertRow key={alert.id} alert={alert} acking={acking(alert.id)} {...rowProps} />
              ))}
            </Card>
            {/* More than one page is firing: say so rather than cut the list silently (preflight A13). */}
            {firing.data.next_cursor ? <Banner tone="info" title={t('alerts.moreFiring')} /> : null}
          </>
        );
    } else if (firing.isError) {
      body = <ErrorState error={firing.error} onRetry={() => void firing.refetch()} />;
    } else {
      body = <SkeletonList rows={4} />;
    }
  } else if (history.data) {
    const items = historyItems(history.data.pages);
    body =
      items.length === 0 ? (
        <EmptyState title={t('alerts.noHistory')} />
      ) : (
        <>
          <Card padded={false}>
            {items.map((alert) => (
              <AlertRow key={alert.id} alert={alert} acking={acking(alert.id)} {...rowProps} />
            ))}
          </Card>
          {history.hasNextPage ? (
            <Button
              variant="secondary"
              label={t('alerts.loadMore')}
              loading={history.isFetchingNextPage}
              onPress={() => void history.fetchNextPage()}
            />
          ) : null}
        </>
      );
  } else if (history.isError) {
    body = <ErrorState error={history.error} onRetry={() => void history.refetch()} />;
  } else {
    body = <SkeletonList rows={4} />;
  }

  const active = segment === 'firing' ? firing : history;
  const refresh = () => {
    setPulling(true);
    void active.refetch().finally(() => setPulling(false));
  };

  let ackBanner: ReactNode = null;
  if (ack.isError) {
    ackBanner = isAckGone(ack.error) ? (
      <Banner tone="info" title={t('alerts.ackGone')} />
    ) : (
      <Banner tone="danger" title={t('alerts.ackFailed')} message={t(apiErrorKey(ack.error))} />
    );
  }

  return (
    <Screen testID="alerts-screen" bottomInset={false} refreshing={pulling} onRefresh={refresh}>
      <SegmentedControl
        options={[
          { value: 'firing', label: t('alerts.segmentFiring') },
          { value: 'history', label: t('alerts.segmentHistory') },
        ]}
        value={segment}
        onChange={setSegment}
        accessibilityLabel={t('alerts.segmentLabel')}
      />
      <FreshnessBanner updatedAt={active.dataUpdatedAt} isFetching={active.isFetching} isError={active.isError} />
      {ackBanner}
      {body}
    </Screen>
  );
}
