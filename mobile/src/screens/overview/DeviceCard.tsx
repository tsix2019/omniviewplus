import { memo } from 'react';
import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import type { DeviceSummary } from '@/api/types';
import { UsageBar } from '@/components/UsageBar';
import { DEVICE_STATUS_KEYS, deviceDotStatus } from '@/data/overviewModel';
import { formatPercent, formatRate } from '@/format/units';
import { useAgo } from '@/format/useNow';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Card, StatusDot } from '@/ui';

export interface DeviceCardProps {
  device: DeviceSummary;
  /** Stable across renders (useCallback), so an unchanged card skips rendering. */
  onOpen: (id: number) => void;
}

/**
 * One device of the overview. Memoised: a live event replaces only the changed
 * device object (data/live.ts keeps the others), so each event renders one card
 * rather than the whole list (review I3).
 */
export const DeviceCard = memo(function DeviceCard({ device, onOpen }: DeviceCardProps) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const lastSeen = useAgo(device.last_seen);
  // "Never connected" for a device that never was, not a "last seen" time.
  const status = t(DEVICE_STATUS_KEYS[device.status]);
  const online = device.status === 'online';
  const statusLine = device.status === 'offline' ? t('overview.statusSince', { status, ago: lastSeen }) : status;
  const rates = t('overview.rates', { rx: formatRate(device.rx_bps), tx: formatRate(device.tx_bps) });
  const alerts = device.alerts_firing > 0 ? t('overview.alertsFiring', { count: device.alerts_firing }) : null;
  const probes = device.probes_failing > 0 ? t('overview.probesFailing', { count: device.probes_failing }) : null;

  // The card is one button: its label says everything the card shows (review I1).
  const label = [
    online
      ? t('overview.deviceA11y', {
          name: device.name,
          status,
          cpu: formatPercent(device.cpu),
          mem: formatPercent(device.mem),
          disk: formatPercent(device.disk_max),
        })
      : null,
    online ? null : device.name,
    online ? null : statusLine,
    alerts,
    probes,
  ]
    .filter((part): part is string => part !== null)
    .join(t('overview.a11ySeparator'));

  return (
    <Card
      testID={`device-card-${device.id}`}
      onPress={() => onOpen(device.id)}
      accessibilityLabel={label}
      accessibilityHint={t('overview.deviceHint')}
    >
      {/* Covered by the card's label; on Android the bars would be extra stops. */}
      <View style={{ gap: spacing.sm }} importantForAccessibility="no-hide-descendants" accessibilityElementsHidden>
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: spacing.sm }}>
          <StatusDot status={deviceDotStatus(device.status)} />
          <AppText variant="headline" numberOfLines={1} style={{ flex: 1 }}>
            {device.name}
          </AppText>
          {device.group !== '' ? (
            <AppText variant="caption" tone="secondary">
              {device.group}
            </AppText>
          ) : null}
        </View>
        <AppText variant="footnote" tone="secondary">
          {statusLine}
        </AppText>
        {online ? (
          <>
            <UsageBar label={t('overview.cpu')} value={device.cpu} />
            <UsageBar label={t('overview.memory')} value={device.mem} />
            <UsageBar label={t('overview.disk')} value={device.disk_max} />
            <AppText variant="footnote" tone="secondary">
              {rates}
            </AppText>
          </>
        ) : null}
        {alerts !== null ? (
          <AppText variant="footnote" tone="danger" weight="600">
            {alerts}
          </AppText>
        ) : null}
        {probes !== null ? (
          <AppText variant="footnote" tone="warning" weight="600">
            {probes}
          </AppText>
        ) : null}
      </View>
    </Card>
  );
});
