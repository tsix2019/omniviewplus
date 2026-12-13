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
  onPress: () => void;
}

export function DeviceCard({ device, onPress }: DeviceCardProps) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const lastSeen = useAgo(device.last_seen);
  // "Never connected" for a device that never was, not a "last seen" time.
  const status = t(DEVICE_STATUS_KEYS[device.status]);
  const online = device.status === 'online';
  const rates = t('overview.rates', { rx: formatRate(device.rx_bps), tx: formatRate(device.tx_bps) });

  return (
    <Card
      testID={`device-card-${device.id}`}
      onPress={onPress}
      accessibilityLabel={t('overview.deviceA11y', {
        name: device.name,
        status,
        cpu: formatPercent(device.cpu),
        mem: formatPercent(device.mem),
        disk: formatPercent(device.disk_max),
      })}
      accessibilityHint={t('overview.deviceHint')}
    >
      <View style={{ gap: spacing.sm }}>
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
          {device.status === 'offline' ? t('overview.statusSince', { status, ago: lastSeen }) : status}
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
        {device.alerts_firing > 0 ? (
          <AppText variant="footnote" tone="danger" weight="600">
            {t('overview.alertsFiring', { count: device.alerts_firing })}
          </AppText>
        ) : null}
        {device.probes_failing > 0 ? (
          <AppText variant="footnote" tone="warning" weight="600">
            {t('overview.probesFailing', { count: device.probes_failing })}
          </AppText>
        ) : null}
      </View>
    </Card>
  );
}
