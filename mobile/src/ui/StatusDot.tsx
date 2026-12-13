import { useTranslation } from 'react-i18next';
import { View, type ViewStyle } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText } from './AppText';

export type DeviceStatus = 'online' | 'offline' | 'unknown';

export interface StatusDotProps {
  status: DeviceStatus;
  showLabel?: boolean;
  size?: number;
  testID?: string;
}

const STATUS_KEYS: Record<DeviceStatus, string> = {
  online: 'status.online',
  offline: 'status.offline',
  unknown: 'status.unknown',
};

export function StatusDot({ status, showLabel = false, size = 10, testID }: StatusDotProps) {
  const { t } = useTranslation();
  const { colors, spacing } = useTheme();
  const color = colors[status];
  const label = t(STATUS_KEYS[status]);
  // The shape differs as well as the color: filled dot, ring, dash.
  const shape: ViewStyle =
    status === 'online'
      ? { width: size, height: size, borderRadius: size / 2, backgroundColor: color }
      : status === 'offline'
        ? { width: size, height: size, borderRadius: size / 2, borderWidth: 2, borderColor: color }
        : { width: size, height: 2, borderRadius: 1, backgroundColor: color };

  return (
    <View
      testID={testID}
      accessible
      accessibilityLabel={label}
      style={{ flexDirection: 'row', alignItems: 'center', gap: spacing.xs }}
    >
      <View style={shape} />
      {showLabel ? (
        <AppText variant="footnote" tone="secondary">
          {label}
        </AppText>
      ) : null}
    </View>
  );
}
