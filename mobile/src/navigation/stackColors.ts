import type { Stack } from 'expo-router';
import { useMemo, type ComponentProps } from 'react';

import { useTheme } from '@/theme/ThemeProvider';
import type { Palette } from '@/theme/tokens';

type ScreenOptionsProp = NonNullable<ComponentProps<typeof Stack>['screenOptions']>;

/** The object form of <Stack screenOptions> (not the callback form). */
export type StackScreenOptions = Exclude<ScreenOptionsProp, (...args: never[]) => unknown>;

/** Native headers in the theme's colors. Large titles are switched on per screen. */
export function stackScreenOptions(colors: Palette): StackScreenOptions {
  return {
    headerTintColor: colors.tint,
    headerTitleStyle: { color: colors.text },
    headerStyle: { backgroundColor: colors.background },
    headerShadowVisible: false,
    contentStyle: { backgroundColor: colors.background },
  };
}

export function useStackScreenOptions(): StackScreenOptions {
  const { colors } = useTheme();
  return useMemo(() => stackScreenOptions(colors), [colors]);
}
