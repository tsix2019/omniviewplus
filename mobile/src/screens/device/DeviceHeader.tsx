import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import type { StreamState } from '@/api/stream';
import type { Device } from '@/api/types';
import { LiveIndicator } from '@/components/LiveIndicator';
import { latestValue, type LatestIndex } from '@/data/deviceModel';
import { DEVICE_STATUS_KEYS, deviceDotStatus } from '@/data/overviewModel';
import { DASH } from '@/format/units';
import { useAgo, useDurationText } from '@/format/useNow';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Button, Card, StatusDot } from '@/ui';

export interface DeviceHeaderProps {
  device: Device;
  index: LatestIndex;
  live: StreamState;
  onOpenPanel?: () => void;
}

/**
 * Status, address, system and agent of the device. A device that never
 * connected says so instead of a "last seen" time (status 'never'). The
 * address may be empty: the offline cache does not keep it (P4-m).
 */
export function DeviceHeader({ device, index, live, onOpenPanel }: DeviceHeaderProps) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const lastSeen = useAgo(device.last_seen);
  const uptime = useDurationText(latestValue(index, 'uptime'));
  const status = t(DEVICE_STATUS_KEYS[device.status]);
  const online = device.status === 'online';
  const where = [device.hostname, device.last_ip].filter((s) => s !== '').join(' · ');
  const system = [device.platform || device.os, device.kernel, device.arch].filter((s) => s !== '').join(' · ');

  return (
    <Card>
      <View style={{ gap: spacing.xs }}>
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: spacing.sm }}>
          <StatusDot status={deviceDotStatus(device.status)} />
          <AppText variant="headline" style={{ flex: 1 }}>
            {device.status === 'offline' ? t('device.statusSince', { status, ago: lastSeen }) : status}
          </AppText>
        </View>
        {where !== '' ? (
          <AppText variant="footnote" tone="secondary">
            {where}
          </AppText>
        ) : null}
        {system !== '' ? (
          <AppText variant="footnote" tone="secondary">
            {system}
          </AppText>
        ) : null}
        {device.group !== '' ? (
          <AppText variant="footnote" tone="secondary">
            {t('device.group', { group: device.group })}
          </AppText>
        ) : null}
        <AppText variant="footnote" tone="secondary">
          {t('device.agentVersion', { version: device.agent_version || DASH })}
        </AppText>
        {online ? (
          <AppText variant="footnote" tone="secondary">
            {t('device.uptime', { uptime })}
          </AppText>
        ) : null}
        {device.note !== '' ? <AppText variant="footnote">{device.note}</AppText> : null}
        <LiveIndicator state={live} />
        {onOpenPanel ? <Button variant="secondary" label={t('device.openInPanel')} onPress={onOpenPanel} /> : null}
      </View>
    </Card>
  );
}
