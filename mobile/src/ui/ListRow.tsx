import type { ReactNode } from 'react';
import { Pressable, View, type ViewStyle } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText } from './AppText';

export interface ListRowProps {
  title: string;
  subtitle?: string;
  value?: string;
  leading?: ReactNode;
  /** Interactive trailing content (a switch) keeps its own accessibility. */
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
        <AppText variant="body" tone="secondary" style={{ flexShrink: 1 }} numberOfLines={1}>
          {value}
        </AppText>
      ) : null}
      {trailing}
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

  return (
    <Pressable
      testID={testID}
      onPress={onPress}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityHint={accessibilityHint}
      style={({ pressed }) => [rowStyle, { opacity: pressed ? 0.6 : 1 }]}
    >
      {body}
    </Pressable>
  );
}
