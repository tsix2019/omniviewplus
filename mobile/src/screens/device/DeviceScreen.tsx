import { useQueryClient } from '@tanstack/react-query';
import { Stack, useLocalSearchParams } from 'expo-router';
import { useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Linking } from 'react-native';

import { isApiError } from '@/api/errors';
import { hubQueryKey } from '@/api/query';
import type { RangeKey } from '@/charts/ranges';
import { FreshnessBanner } from '@/components/FreshnessBanner';
import { useDevice, useDeviceLive } from '@/data/device';
import { indexLatest } from '@/data/deviceModel';
import { useActiveHubId } from '@/data/useHubQuery';
import { panelDeviceUrl, parseIdParam } from '@/navigation/links';
import { useStackScreenOptions } from '@/navigation/stackColors';
import { useActiveHub } from '@/stores/hubs';
import { EmptyState, ErrorState, Screen, SkeletonList } from '@/ui';

import { DeviceCharts } from './DeviceCharts';
import { DeviceHeader } from './DeviceHeader';
import { LiveCards } from './LiveCards';

/**
 * One device (/device/<id>), pushed over the tab bar on the root stack, with
 * its own native header. Live while focused (useDeviceLive): numbers, status,
 * probe results, snapshots and alerts of this device.
 */
export default function DeviceScreen() {
  const { t } = useTranslation();
  const stackOptions = useStackScreenOptions();
  const id = parseIdParam(useLocalSearchParams().id);
  const hub = useActiveHub();
  const hubId = useActiveHubId();
  const client = useQueryClient();
  const detail = useDevice(id);
  const live = useDeviceLive(id);
  const [range, setRange] = useState<RangeKey>('1h');
  // Only a pull shows the refresh spinner, not the refetches live events cause.
  const [pulling, setPulling] = useState(false);

  const data = detail.data;
  const index = useMemo(() => indexLatest(data?.latest ?? []), [data]);
  const notFound = id === null || (isApiError(detail.error) && detail.error.status === 404);

  const refresh = () => {
    if (id === null) return;
    setPulling(true);
    const charts = client.refetchQueries({ queryKey: hubQueryKey(hubId ?? 'none', 'metrics', id), type: 'active' });
    void Promise.allSettled([detail.refetch(), charts]).finally(() => setPulling(false));
  };

  let content: ReactNode;
  if (notFound) {
    content = <EmptyState title={t('device.notFound')} />;
  } else if (!data) {
    content = detail.isError ? (
      <ErrorState error={detail.error} onRetry={() => void detail.refetch()} />
    ) : (
      <SkeletonList rows={5} />
    );
  } else {
    content = (
      <>
        <FreshnessBanner updatedAt={detail.dataUpdatedAt} isFetching={detail.isFetching} isError={detail.isError} />
        <DeviceHeader
          device={data.device}
          index={index}
          live={live}
          onOpenPanel={hub ? () => void Linking.openURL(panelDeviceUrl(hub.baseUrl, data.device.id)) : undefined}
        />
        <LiveCards device={data.device} index={index} />
        <DeviceCharts device={data.device} range={range} onRangeChange={setRange} />
      </>
    );
  }

  return (
    <>
      <Stack.Screen options={{ ...stackOptions, headerShown: true, title: data?.device.name ?? t('device.title') }} />
      <Screen testID="device-screen" refreshing={pulling} onRefresh={refresh}>
        {content}
      </Screen>
    </>
  );
}
