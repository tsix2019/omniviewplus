import { useQueryClient } from '@tanstack/react-query';
import { Stack, useLocalSearchParams } from 'expo-router';
import { useCallback, useMemo, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Linking } from 'react-native';

import { isApiError } from '@/api/errors';
import { hubQueryKey } from '@/api/query';
import type { RangeKey } from '@/charts/ranges';
import { FreshnessBanner } from '@/components/FreshnessBanner';
import { useDevice, useDeviceAlerts, useDeviceLive, useDeviceProbes, useInventory } from '@/data/device';
import { indexLatest } from '@/data/deviceModel';
import { useActiveHubId } from '@/data/useHubQuery';
import { panelDeviceUrl, parseIdParam } from '@/navigation/links';
import { useStackScreenOptions } from '@/navigation/stackColors';
import { useActiveHub } from '@/stores/hubs';
import { EmptyState, ErrorState, Screen, SkeletonList } from '@/ui';

import { ProbesSection, RecentAlertsSection } from './ActivitySections';
import { DeviceCharts } from './DeviceCharts';
import { DeviceHeader } from './DeviceHeader';
import { HardwareSection } from './HardwareSection';
import { LiveCards } from './LiveCards';
import { ResourceSections } from './ResourceSections';
import { RouterSection } from './RouterSection';
import { SnapshotSections } from './SnapshotSections';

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
  const probes = useDeviceProbes(id);
  const alerts = useDeviceAlerts(id);
  const inventory = useInventory(id);
  const live = useDeviceLive(id);
  const [range, setRange] = useState<RangeKey>('1h');
  // Only a pull shows the refresh spinner, not the refetches live events cause.
  const [pulling, setPulling] = useState(false);

  const data = detail.data;
  const index = useMemo(() => indexLatest(data?.latest ?? []), [data]);
  // Stable retries, so the memoised sections skip renders for live reports (review I1).
  const { refetch: refetchProbes } = probes;
  const { refetch: refetchAlerts } = alerts;
  const { refetch: refetchInventory } = inventory;
  const retryProbes = useCallback(() => void refetchProbes(), [refetchProbes]);
  const retryAlerts = useCallback(() => void refetchAlerts(), [refetchAlerts]);
  const retryInventory = useCallback(() => void refetchInventory(), [refetchInventory]);
  const notFound = id === null || (isApiError(detail.error) && detail.error.status === 404);

  const refresh = () => {
    if (id === null) return;
    setPulling(true);
    const active = (kind: string) => client.refetchQueries({ queryKey: hubQueryKey(hubId ?? 'none', kind, id), type: 'active' });
    void Promise.allSettled([
      detail.refetch(),
      probes.refetch(),
      alerts.refetch(),
      inventory.refetch(),
      active('metrics'),
      active('snapshot'),
    ]).finally(() => setPulling(false));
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
        <RouterSection latest={data.latest} lastSeen={data.device.last_seen} />
        <DeviceCharts deviceId={data.device.id} unsupported={data.device.unsupported} range={range} onRangeChange={setRange} />
        <ResourceSections index={index} />
        <ProbesSection
          deviceId={data.device.id}
          capabilities={data.device.capabilities}
          data={probes.data}
          error={probes.error}
          onRetry={retryProbes}
        />
        <RecentAlertsSection data={alerts.data} error={alerts.error} onRetry={retryAlerts} />
        <HardwareSection data={inventory.data} error={inventory.error} onRetry={retryInventory} />
        <SnapshotSections deviceId={data.device.id} capabilities={data.device.capabilities} />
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
