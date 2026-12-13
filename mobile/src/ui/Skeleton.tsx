import { useTranslation } from 'react-i18next';
import { View, type DimensionValue, type StyleProp, type ViewStyle } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { Card } from './Card';

export interface SkeletonProps {
  width?: DimensionValue;
  height?: number;
  radius?: number;
  style?: StyleProp<ViewStyle>;
  testID?: string;
}

/** A static placeholder block (no animation, so "reduce motion" needs no special case). */
export function Skeleton({ width = '100%', height = 16, radius, style, testID }: SkeletonProps) {
  const theme = useTheme();
  return (
    <View
      testID={testID}
      accessible={false}
      importantForAccessibility="no-hide-descendants"
      style={[{ width, height, borderRadius: radius ?? theme.radius.sm, backgroundColor: theme.colors.surfaceMuted }, style]}
    />
  );
}

export interface SkeletonListProps {
  rows?: number;
  testID?: string;
}

export function SkeletonList({ rows = 3, testID }: SkeletonListProps) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  return (
    <View
      testID={testID}
      accessible
      accessibilityLabel={t('common.loading')}
      accessibilityState={{ busy: true }}
      style={{ gap: spacing.md }}
    >
      {Array.from({ length: rows }, (_, index) => (
        <Card key={index} glass={false}>
          <View style={{ gap: spacing.sm }}>
            <Skeleton width="60%" height={18} />
            <Skeleton height={14} />
            <Skeleton width="40%" height={14} />
          </View>
        </Card>
      ))}
    </View>
  );
}
