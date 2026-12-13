import { makeTheme, palettes, radius, severityColor, spacing, typography, type ColorScheme } from '../tokens';

function luminance(hex: string): number {
  const n = Number.parseInt(hex.slice(1), 16);
  const [r, g, b] = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map((v) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const SCHEMES: ColorScheme[] = ['light', 'dark'];

describe('palettes', () => {
  it.each(SCHEMES)('%s: body text is easy to read', (scheme) => {
    const p = palettes[scheme];
    expect(contrast(p.text, p.background)).toBeGreaterThanOrEqual(7);
    expect(contrast(p.text, p.surface)).toBeGreaterThanOrEqual(7);
    expect(contrast(p.textSecondary, p.surface)).toBeGreaterThanOrEqual(4.5);
    expect(contrast(p.textSecondary, p.background)).toBeGreaterThanOrEqual(4.5);
  });

  it.each(SCHEMES)('%s: text on filled buttons meets WCAG AA', (scheme) => {
    const p = palettes[scheme];
    expect(contrast(p.onTint, p.tint)).toBeGreaterThanOrEqual(4.5);
    expect(contrast(p.onDanger, p.danger)).toBeGreaterThanOrEqual(4.5);
  });

  it.each(SCHEMES)('%s: status colors are readable as text on surfaces', (scheme) => {
    const p = palettes[scheme];
    for (const key of ['tint', 'danger', 'warning', 'success', 'info', 'online', 'offline', 'unknown'] as const) {
      expect([key, contrast(p[key], p.surface) >= 4.5]).toEqual([key, true]);
      expect([key, contrast(p[key], p.background) >= 4.5]).toEqual([key, true]);
    }
  });

  it('both schemes define the same colors', () => {
    expect(Object.keys(palettes.dark).sort()).toEqual(Object.keys(palettes.light).sort());
  });
});

describe('scales', () => {
  it('grow monotonically', () => {
    const steps = [spacing.xxs, spacing.xs, spacing.sm, spacing.md, spacing.lg, spacing.xl, spacing.xxl];
    expect([...steps].sort((a, b) => a - b)).toEqual(steps);
    expect(radius.sm).toBeLessThan(radius.md);
    expect(radius.md).toBeLessThan(radius.lg);
    expect(typography.largeTitle.fontSize).toBeGreaterThan(typography.body.fontSize);
    expect(typography.body.fontSize).toBeGreaterThan(typography.caption.fontSize);
  });
});

describe('makeTheme', () => {
  it('picks the palette of the scheme', () => {
    expect(makeTheme('dark').colors).toBe(palettes.dark);
    expect(makeTheme('light').scheme).toBe('light');
  });

  it('maps severities to colors', () => {
    const p = palettes.light;
    expect(severityColor(p, 'info')).toBe(p.info);
    expect(severityColor(p, 'warning')).toBe(p.warning);
    expect(severityColor(p, 'critical')).toBe(p.danger);
  });
});
