import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import type { Severity } from '@/api/types';
import { useTheme } from '@/theme/ThemeProvider';
import { severityColor } from '@/theme/tokens';

import { AppText } from './AppText';

export interface SeverityBadgeProps {
  severity: Severity;
  testID?: string;
}

const SEVERITY_KEYS: Record<Severity, string> = {
  info: 'severity.info',
  warning: 'severity.warning',
  critical: 'severity.critical',
};

const GLYPHS: Record<Severity, string> = {
  info: '\u2139\uFE0E',
  warning: '\u26A0\uFE0E',
  critical: '\u203C\uFE0E',
};

export function SeverityBadge({ severity, testID }: SeverityBadgeProps) {
  const { t } = useTranslation();
  const { colors, radius, spacing } = useTheme();
  const color = severityColor(colors, severity);
  const label = t(SEVERITY_KEYS[severity]);
  return (
    <View
      testID={testID}
      accessible
      accessibilityLabel={label}
      style={{
        flexDirection: 'row',
        alignItems: 'center',
        alignSelf: 'flex-start',
        gap: spacing.xxs,
        paddingHorizontal: spacing.sm,
        paddingVertical: spacing.xxs,
        borderRadius: radius.pill,
        borderWidth: 1,
        borderColor: color,
      }}
    >
      <AppText variant="caption" weight="700" style={{ color }}>
        {GLYPHS[severity]}
      </AppText>
      <AppText variant="caption" weight="600" style={{ color }}>
        {label}
      </AppText>
    </View>
  );
}
