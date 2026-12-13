import type { ReactNode } from 'react';
import { Pressable, View, type ViewStyle } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText } from './AppText';

export interface ListRowProps {
  title: string;
  subtitle?: string;
  value?: string;
  leading?: ReactNode;
  /** Interactive trailing content (a switch) keeps its own accessibility; with onPress it sits beside the pressable area. */
  trailing?: ReactNode;
  onPress?: () => void;
  chevron?: boolean;
  destructive?: boolean;
  accessibilityLabel?: string;
  accessibilityHint?: string;
  testID?: string;
}

export function ListRow({
  title,
  subtitle,
  value,
  leading,
  trailing,
  onPress,
  chevron,
  destructive = false,
  accessibilityLabel,
  accessibilityHint,
  testID,
}: ListRowProps) {
  const { spacing } = useTheme();
  // A pressable row with trailing content (a switch) keeps the trailing control outside
  // the pressable so screen readers can still reach it.
  const split = onPress !== undefined && trailing !== undefined;
  const showChevron = chevron ?? onPress !== undefined;
  const label = accessibilityLabel ?? [title, subtitle, value].filter((part): part is string => !!part).join(', ');
  const rowStyle: ViewStyle = {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.md,
    minHeight: 48,
    paddingVertical: spacing.sm,
  };

  const body = (
    <>
      {leading}
      <View style={{ flex: 1, gap: spacing.xxs }}>
        <AppText variant="body" tone={destructive ? 'danger' : 'primary'}>
          {title}
        </AppText>
        {subtitle ? (
          <AppText variant="footnote" tone="secondary">
            {subtitle}
          </AppText>
        ) : null}
      </View>
      {value ? (
        <AppText variant="body" tone="secondary" style={{ flexShrink: 1 }}>
          {value}
        </AppText>
      ) : null}
      {split ? null : trailing}
      {showChevron ? (
        <AppText variant="headline" tone="tertiary" accessible={false} importantForAccessibility="no">
          {'\u203A'}
        </AppText>
      ) : null}
    </>
  );

  if (!onPress) {
    return (
      <View
        testID={testID}
        style={rowStyle}
        accessible={trailing === undefined}
        accessibilityLabel={trailing === undefined ? label : undefined}
      >
        {body}
      </View>
    );
  }

  const pressable = (
    <Pressable
      testID={split ? undefined : testID}
      onPress={onPress}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityHint={accessibilityHint}
      style={({ pressed }) => [rowStyle, split && { flex: 1 }, { opacity: pressed ? 0.6 : 1 }]}
    >
      {body}
    </Pressable>
  );
  if (!split) return pressable;
  return (
    <View testID={testID} style={{ flexDirection: 'row', alignItems: 'center', gap: spacing.md }}>
      {pressable}
      {trailing}
    </View>
  );
}
