import { ActivityIndicator, Pressable } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText } from './AppText';

export type ButtonVariant = 'primary' | 'secondary' | 'plain' | 'destructive';

export interface ButtonProps {
  label: string;
  onPress: () => void;
  variant?: ButtonVariant;
  disabled?: boolean;
  /** Shows a spinner; the button is disabled and reported as busy. */
  loading?: boolean;
  accessibilityHint?: string;
  testID?: string;
}

interface Look {
  background: 'tint' | 'surfaceMuted' | 'danger' | null;
  text: 'onTint' | 'tint' | 'onDanger';
}

const LOOKS: Record<ButtonVariant, Look> = {
  primary: { background: 'tint', text: 'onTint' },
  secondary: { background: 'surfaceMuted', text: 'tint' },
  plain: { background: null, text: 'tint' },
  destructive: { background: 'danger', text: 'onDanger' },
};

export function Button({
  label,
  onPress,
  variant = 'primary',
  disabled = false,
  loading = false,
  accessibilityHint,
  testID,
}: ButtonProps) {
  const { colors, radius, spacing } = useTheme();
  const look = LOOKS[variant];
  const inactive = disabled || loading;

  return (
    <Pressable
      onPress={onPress}
      disabled={inactive}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityHint={accessibilityHint}
      accessibilityState={{ disabled: inactive, busy: loading }}
      testID={testID}
      style={({ pressed }) => ({
        minHeight: 50,
        borderRadius: radius.md,
        backgroundColor: look.background ? colors[look.background] : 'transparent',
        flexDirection: 'row',
        alignItems: 'center',
        justifyContent: 'center',
        gap: spacing.sm,
        paddingHorizontal: spacing.lg,
        paddingVertical: spacing.sm,
        opacity: inactive ? 0.5 : pressed ? 0.8 : 1,
      })}
    >
      {loading ? <ActivityIndicator color={colors[look.text]} /> : null}
      <AppText variant="headline" tone={look.text} align="center">
        {label}
      </AppText>
    </Pressable>
  );
}
