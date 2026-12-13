import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import type { StreamState } from '@/api/stream';
import { useTheme } from '@/theme/ThemeProvider';
// The display status of a dot, not the hub's DeviceStatus in @/api/types.
import { AppText, StatusDot, type DeviceStatus as UiDeviceStatus } from '@/ui';

/** The language-pack key naming each live-update state; the overview's hub control reads it too. */
export const LIVE_STATE_KEYS: Readonly<Record<StreamState, string>> = {
  connecting: 'live.connecting',
  open: 'live.open',
  reconnecting: 'live.reconnecting',
  closed: 'live.closed',
};

const DOTS: Record<StreamState, UiDeviceStatus> = {
  connecting: 'unknown',
  open: 'online',
  reconnecting: 'unknown',
  closed: 'offline',
};

export interface LiveIndicatorProps {
  state: StreamState;
}

/** The state of a screen's live updates: a status dot and a word, read as one element. */
export function LiveIndicator({ state }: LiveIndicatorProps) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const text = t(LIVE_STATE_KEYS[state]);
  return (
    <View
      accessible
      accessibilityLabel={t('live.a11y', { state: text })}
      style={{ flexDirection: 'row', alignItems: 'center', gap: spacing.xs }}
    >
      <StatusDot status={DOTS[state]} size={8} />
      <AppText variant="caption" tone="secondary">
        {text}
      </AppText>
    </View>
  );
}
