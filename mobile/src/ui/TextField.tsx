import { useState } from 'react';
import { TextInput, View, type TextInputProps } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText } from './AppText';

export interface TextFieldProps
  extends Omit<TextInputProps, 'style' | 'placeholderTextColor' | 'editable' | 'accessibilityLabel'> {
  label: string;
  helper?: string;
  error?: string | null;
  disabled?: boolean;
}

export function TextField({ label, helper, error, disabled = false, onFocus, onBlur, ...input }: TextFieldProps) {
  const { colors, radius, spacing, typography } = useTheme();
  const [focused, setFocused] = useState(false);
  const borderColor = error ? colors.danger : focused ? colors.tint : colors.border;

  return (
    <View style={{ gap: spacing.xs }}>
      {/* The input carries the label for screen readers; hide the visual copy. */}
      <AppText variant="subhead" tone="secondary" accessibilityElementsHidden importantForAccessibility="no">
        {label}
      </AppText>
      <TextInput
        {...input}
        editable={!disabled}
        accessibilityLabel={label}
        accessibilityHint={error ?? helper}
        accessibilityState={{ disabled }}
        placeholderTextColor={colors.textTertiary}
        onFocus={(event) => {
          setFocused(true);
          onFocus?.(event);
        }}
        onBlur={(event) => {
          setFocused(false);
          onBlur?.(event);
        }}
        style={{
          minHeight: 48,
          borderRadius: radius.md,
          borderWidth: error ? 2 : 1,
          borderColor,
          backgroundColor: colors.surface,
          color: colors.text,
          paddingHorizontal: spacing.md,
          paddingVertical: spacing.sm,
          fontSize: typography.body.fontSize,
          opacity: disabled ? 0.5 : 1,
        }}
      />
      {error ? (
        <View style={{ flexDirection: 'row', gap: spacing.xs }}>
          <AppText variant="footnote" tone="danger" accessible={false} importantForAccessibility="no">
            {'\u26A0\uFE0E'}
          </AppText>
          <AppText variant="footnote" tone="danger" accessibilityLiveRegion="polite" style={{ flex: 1 }}>
            {error}
          </AppText>
        </View>
      ) : helper ? (
        <AppText variant="footnote" tone="secondary">
          {helper}
        </AppText>
      ) : null}
    </View>
  );
}
