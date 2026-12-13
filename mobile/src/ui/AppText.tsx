import { Text, type TextProps } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';
import type { FontWeight, Palette, TextVariant } from '@/theme/tokens';

export type TextTone =
  | 'primary'
  | 'secondary'
  | 'tertiary'
  | 'tint'
  | 'onTint'
  | 'onDanger'
  | 'danger'
  | 'warning'
  | 'success';

const TONE_COLORS: Record<TextTone, keyof Palette> = {
  primary: 'text',
  secondary: 'textSecondary',
  tertiary: 'textTertiary',
  tint: 'tint',
  onTint: 'onTint',
  onDanger: 'onDanger',
  danger: 'danger',
  warning: 'warning',
  success: 'success',
};

export interface AppTextProps extends TextProps {
  variant?: TextVariant;
  tone?: TextTone;
  weight?: FontWeight;
  align?: 'auto' | 'left' | 'center' | 'right';
}

/** Text in the app's type scale. Font scaling stays on (Dynamic Type / font size setting). */
export function AppText({ variant = 'body', tone = 'primary', weight, align, style, ...rest }: AppTextProps) {
  const { colors, typography } = useTheme();
  const type = typography[variant];
  return (
    <Text
      {...rest}
      style={[
        {
          color: colors[TONE_COLORS[tone]],
          fontSize: type.fontSize,
          lineHeight: type.lineHeight,
          fontWeight: weight ?? type.fontWeight,
          textAlign: align,
        },
        style,
      ]}
    />
  );
}
