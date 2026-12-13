import type { ReactNode } from 'react';
import { View } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';
import { AppText } from '@/ui';

export interface SectionProps {
  title: string;
  children: ReactNode;
  testID?: string;
}

/** A titled block of a screen. The title is a header for screen readers. */
export function Section({ title, children, testID }: SectionProps) {
  const { spacing } = useTheme();
  return (
    <View testID={testID} style={{ gap: spacing.sm }}>
      <AppText variant="headline" accessibilityRole="header">
        {title}
      </AppText>
      {children}
    </View>
  );
}
