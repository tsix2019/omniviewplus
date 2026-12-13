import type { Severity } from '@/api/types';

export type ColorScheme = 'light' | 'dark';

export interface Palette {
  /** Screen background (grouped style). */
  background: string;
  /** Opaque card surface. */
  surface: string;
  /** Card surface laid over a blur or another surface. */
  surfaceTranslucent: string;
  /** Inputs, secondary buttons, skeletons. */
  surfaceMuted: string;
  border: string;
  /** The 1px highlight stroke of glass surfaces on Android. */
  highlight: string;
  text: string;
  textSecondary: string;
  textTertiary: string;
  tint: string;
  onTint: string;
  danger: string;
  onDanger: string;
  warning: string;
  success: string;
  info: string;
  online: string;
  offline: string;
  unknown: string;
  overlay: string;
}

// Contrast ratios are checked by src/theme/__tests__/tokens.test.ts.
export const palettes: Record<ColorScheme, Palette> = {
  light: {
    background: '#F2F2F7',
    surface: '#FFFFFF',
    surfaceTranslucent: 'rgba(255,255,255,0.72)',
    surfaceMuted: '#E5E5EA',
    border: '#D1D1D6',
    highlight: 'rgba(255,255,255,0.9)',
    text: '#000000',
    textSecondary: '#5C5C61',
    textTertiary: '#8A8A8E',
    tint: '#0A64D8',
    onTint: '#FFFFFF',
    danger: '#C4001A',
    onDanger: '#FFFFFF',
    warning: '#A34A00',
    success: '#1B7A30',
    info: '#0A64D8',
    online: '#1B7A30',
    offline: '#C4001A',
    unknown: '#6E6E73',
    overlay: 'rgba(0,0,0,0.4)',
  },
  dark: {
    background: '#000000',
    surface: '#1C1C1E',
    surfaceTranslucent: 'rgba(44,44,46,0.72)',
    surfaceMuted: '#2C2C2E',
    border: '#38383A',
    highlight: 'rgba(255,255,255,0.14)',
    text: '#FFFFFF',
    textSecondary: '#AEAEB2',
    textTertiary: '#8E8E93',
    tint: '#4BA3FF',
    onTint: '#000000',
    danger: '#FF6B63',
    onDanger: '#000000',
    warning: '#FFB340',
    success: '#32D74B',
    info: '#4BA3FF',
    online: '#32D74B',
    offline: '#FF6B63',
    unknown: '#98989D',
    overlay: 'rgba(0,0,0,0.6)',
  },
};

export const spacing = { xxs: 2, xs: 4, sm: 8, md: 12, lg: 16, xl: 24, xxl: 32 } as const;

export const radius = { sm: 8, md: 12, lg: 20, pill: 999 } as const;

export type FontWeight = '400' | '500' | '600' | '700';

export type TextVariant = 'largeTitle' | 'title' | 'headline' | 'body' | 'callout' | 'subhead' | 'footnote' | 'caption';

// Sizes follow the iOS default Dynamic Type sizes. React Native scales them
// with the system font size because Text keeps allowFontScaling on.
export const typography: Record<TextVariant, { fontSize: number; lineHeight: number; fontWeight: FontWeight }> = {
  largeTitle: { fontSize: 34, lineHeight: 41, fontWeight: '700' },
  title: { fontSize: 22, lineHeight: 28, fontWeight: '700' },
  headline: { fontSize: 17, lineHeight: 22, fontWeight: '600' },
  body: { fontSize: 17, lineHeight: 22, fontWeight: '400' },
  callout: { fontSize: 16, lineHeight: 21, fontWeight: '400' },
  subhead: { fontSize: 15, lineHeight: 20, fontWeight: '400' },
  footnote: { fontSize: 13, lineHeight: 18, fontWeight: '400' },
  caption: { fontSize: 12, lineHeight: 16, fontWeight: '400' },
};

export interface Theme {
  scheme: ColorScheme;
  colors: Palette;
  spacing: typeof spacing;
  radius: typeof radius;
  typography: typeof typography;
}

const themes: Record<ColorScheme, Theme> = {
  light: { scheme: 'light', colors: palettes.light, spacing, radius, typography },
  dark: { scheme: 'dark', colors: palettes.dark, spacing, radius, typography },
};

export function makeTheme(scheme: ColorScheme): Theme {
  return themes[scheme];
}

export function severityColor(colors: Palette, severity: Severity): string {
  switch (severity) {
    case 'critical':
      return colors.danger;
    case 'warning':
      return colors.warning;
    default:
      return colors.info;
  }
}
