import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';
import type { Palette } from '@/theme/tokens';

import { AppText, type TextTone } from './AppText';
import { Button } from './Button';

export type BannerTone = 'info' | 'success' | 'warning' | 'danger';

export interface BannerProps {
  tone: BannerTone;
  title: string;
  message?: string;
  actionLabel?: string;
  onAction?: () => void;
  /**
   * Default true: a warning or danger banner is an Android live region, read
   * out whenever its text changes. Pass false for a banner whose text changes
   * on its own (a ticking age) and announce its changes yourself.
   */
  announce?: boolean;
  testID?: string;
}

// A glyph per tone so the level never depends on color alone. U+FE0E asks for
// the text (not emoji) presentation.
const GLYPHS: Record<BannerTone, string> = {
  info: '\u2139\uFE0E',
  success: '\u2713',
  warning: '\u26A0\uFE0E',
  danger: '\u2715',
};

const ACCENTS: Record<BannerTone, keyof Palette> = {
  info: 'info',
  success: 'success',
  warning: 'warning',
  danger: 'danger',
};

const GLYPH_TONES: Record<BannerTone, TextTone> = {
  info: 'tint',
  success: 'success',
  warning: 'warning',
  danger: 'danger',
};

export function Banner({ tone, title, message, actionLabel, onAction, announce = true, testID }: BannerProps) {
  const { t } = useTranslation();
  const { colors, radius, spacing } = useTheme();
  const urgent = tone === 'warning' || tone === 'danger';
  return (
    <View
      testID={testID}
      accessibilityLiveRegion={!announce ? 'none' : tone === 'danger' ? 'assertive' : urgent ? 'polite' : 'none'}
      style={{
        flexDirection: 'row',
        gap: spacing.md,
        padding: spacing.md,
        borderRadius: radius.md,
        borderWidth: 1,
        borderColor: colors[ACCENTS[tone]],
        backgroundColor: colors.surface,
      }}
    >
      <AppText variant="headline" tone={GLYPH_TONES[tone]} accessibilityLabel={t(`banner.${tone}`)}>
        {GLYPHS[tone]}
      </AppText>
      <View style={{ flex: 1, gap: spacing.xs }}>
        <AppText variant="headline">{title}</AppText>
        {message ? (
          <AppText variant="subhead" tone="secondary">
            {message}
          </AppText>
        ) : null}
        {actionLabel && onAction ? <Button variant="plain" label={actionLabel} onPress={onAction} /> : null}
      </View>
    </View>
  );
}
