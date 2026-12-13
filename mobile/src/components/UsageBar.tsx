import { View } from 'react-native';

import { formatPercent, usageTone } from '@/format/units';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText } from '@/ui';

export interface UsageBarProps {
  label: string;
  value: number | null;
  testID?: string;
}

/** A labelled percentage bar. The number is always written out, the color only repeats it. */
export function UsageBar({ label, value, testID }: UsageBarProps) {
  const { colors, spacing, radius } = useTheme();
  const tone = usageTone(value);
  const fill = tone === 'danger' ? colors.danger : tone === 'warning' ? colors.warning : colors.tint;
  const pct = value === null || !Number.isFinite(value) ? 0 : Math.max(0, Math.min(100, value));
  const text = formatPercent(value);
  const a11y = `${label}, ${text}`;
  return (
    <View testID={testID} accessible accessibilityLabel={a11y} style={{ gap: spacing.xxs }}>
      <View style={{ flexDirection: 'row', justifyContent: 'space-between', gap: spacing.sm }}>
        <AppText variant="caption" tone="secondary">
          {label}
        </AppText>
        <AppText variant="caption" weight="600" tone={tone === 'default' ? 'primary' : tone}>
          {text}
        </AppText>
      </View>
      <View style={{ height: 6, borderRadius: radius.pill, backgroundColor: colors.surfaceMuted, overflow: 'hidden' }}>
        <View style={{ width: `${pct}%`, height: '100%', backgroundColor: fill }} />
      </View>
    </View>
  );
}
