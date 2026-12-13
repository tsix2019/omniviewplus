import type { ReactNode } from 'react';
import { Pressable, type StyleProp, type ViewStyle } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { Glass } from './Glass';

interface CardBase {
  children: ReactNode;
  padded?: boolean;
  /** false: always an opaque surface (dense lists, skeletons). */
  glass?: boolean;
  style?: StyleProp<ViewStyle>;
  testID?: string;
}

interface StaticCard extends CardBase {
  onPress?: undefined;
  /** When given, the card is read as one element with this label. */
  accessibilityLabel?: string;
  accessibilityHint?: undefined;
}

interface PressableCard extends CardBase {
  onPress: () => void;
  accessibilityLabel: string;
  accessibilityHint?: string;
}

export type CardProps = StaticCard | PressableCard;

export function Card(props: CardProps) {
  const { children, padded = true, glass = true, style, testID } = props;
  const { spacing, radius } = useTheme();
  const surfaceStyle = [padded && { padding: spacing.lg }, style];
  const mode = glass ? undefined : 'opaque';

  if (props.onPress === undefined) {
    const labelled = props.accessibilityLabel !== undefined;
    return (
      <Glass
        mode={mode}
        radius={radius.lg}
        testID={testID}
        accessible={labelled ? true : undefined}
        accessibilityLabel={props.accessibilityLabel}
        style={surfaceStyle}
      >
        {children}
      </Glass>
    );
  }

  return (
    <Pressable
      onPress={props.onPress}
      accessibilityRole="button"
      accessibilityLabel={props.accessibilityLabel}
      accessibilityHint={props.accessibilityHint}
      testID={testID}
      // Scale instead of opacity: glass must not sit under a parent with opacity < 1.
      style={({ pressed }) => ({ minHeight: 44, transform: [{ scale: pressed ? 0.98 : 1 }] })}
    >
      <Glass mode={mode} radius={radius.lg} style={surfaceStyle}>
        {children}
      </Glass>
    </Pressable>
  );
}
