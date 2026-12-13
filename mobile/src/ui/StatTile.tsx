import { View } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText, type TextTone } from './AppText';
import { Card } from './Card';

export type StatTone = 'default' | 'success' | 'warning' | 'danger';

export interface StatTileProps {
  label: string;
  value: string | number;
  tone?: StatTone;
  caption?: string;
  onPress?: () => void;
  accessibilityHint?: string;
  testID?: string;
}

const TONES: Record<StatTone, TextTone> = {
  default: 'primary',
  success: 'success',
  warning: 'warning',
  danger: 'danger',
};

export function StatTile({ label, value, tone = 'default', caption, onPress, accessibilityHint, testID }: StatTileProps) {
  const { spacing } = useTheme();
  const shown = String(value);
  const a11y = [label, shown, caption].filter((part): part is string => !!part).join(', ');
  const body = (
    <View style={{ gap: spacing.xxs }}>
      <AppText variant="title" tone={TONES[tone]} numberOfLines={1}>
        {shown}
      </AppText>
      <AppText variant="footnote" tone="secondary" numberOfLines={2}>
        {label}
      </AppText>
      {caption ? (
        <AppText variant="caption" tone="tertiary" numberOfLines={1}>
          {caption}
        </AppText>
      ) : null}
    </View>
  );

  if (onPress) {
    return (
      <Card onPress={onPress} accessibilityLabel={a11y} accessibilityHint={accessibilityHint} testID={testID} style={{ flex: 1 }}>
        {body}
      </Card>
    );
  }
  return (
    <Card accessibilityLabel={a11y} testID={testID} style={{ flex: 1 }}>
      {body}
    </Card>
  );
}
