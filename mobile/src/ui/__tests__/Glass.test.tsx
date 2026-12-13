import { screen, waitFor } from '@testing-library/react-native';
import { createRef } from 'react';
import { AccessibilityInfo, Text, View } from 'react-native';

import { renderWithProviders } from '@/test/render';
import { palettes } from '@/theme/tokens';

import { Glass, GlassGroup, glassModeFor, osMajorVersion, type GlassProps } from '../Glass';

describe('glassModeFor', () => {
  const base = { liquidGlass: false, reduceTransparency: false };

  it('uses liquid glass only on iOS 26+ when it is available', () => {
    expect(glassModeFor({ ...base, os: 'ios', version: 26, liquidGlass: true })).toBe('liquid');
    expect(glassModeFor({ ...base, os: 'ios', version: 27, liquidGlass: true })).toBe('liquid');
    expect(glassModeFor({ ...base, os: 'ios', version: 26, liquidGlass: false })).toBe('blur');
    expect(glassModeFor({ ...base, os: 'ios', version: 18, liquidGlass: true })).toBe('blur');
  });

  it('uses a translucent material on Android 12+ and an opaque surface below', () => {
    expect(glassModeFor({ ...base, os: 'android', version: 31 })).toBe('material');
    expect(glassModeFor({ ...base, os: 'android', version: 35 })).toBe('material');
    expect(glassModeFor({ ...base, os: 'android', version: 30 })).toBe('opaque');
  });

  it('is opaque when transparency is reduced or on other platforms', () => {
    expect(glassModeFor({ os: 'ios', version: 26, liquidGlass: true, reduceTransparency: true })).toBe('opaque');
    expect(glassModeFor({ os: 'android', version: 35, liquidGlass: false, reduceTransparency: true })).toBe('opaque');
    expect(glassModeFor({ ...base, os: 'web', version: 0 })).toBe('opaque');
  });
});

describe('osMajorVersion', () => {
  it('reads iOS strings and Android API levels', () => {
    expect(osMajorVersion('26.1')).toBe(26);
    expect(osMajorVersion('18')).toBe(18);
    expect(osMajorVersion(34)).toBe(34);
    expect(osMajorVersion('')).toBe(0);
  });
});

describe('Glass', () => {
  it('renders a GlassView in liquid mode', async () => {
    await renderWithProviders(
      <Glass mode="liquid" testID="g" interactive>
        <Text>inside</Text>
      </Glass>,
    );
    const glass = screen.getByTestId('g');
    expect(glass).toHaveProp('glassEffectStyle', 'regular');
    expect(glass).toHaveProp('isInteractive', true);
    expect(glass).toHaveProp('colorScheme', 'light');
    expect(screen.getByText('inside')).toBeOnTheScreen();
  });

  it('renders a system material blur in blur mode', async () => {
    await renderWithProviders(<Glass mode="blur" testID="g" />, { scheme: 'dark' });
    expect(screen.getByTestId('g')).toHaveProp('tint', 'systemMaterialDark');
    expect(screen.getByTestId('g')).toHaveStyle({ overflow: 'hidden' });
  });

  it('renders a translucent surface with a highlight on Android without a blur target', async () => {
    await renderWithProviders(<Glass mode="material" testID="g" />);
    const glass = screen.getByTestId('g');
    expect(glass).toHaveStyle({
      backgroundColor: palettes.light.surfaceTranslucent,
      borderWidth: 1,
      borderColor: palettes.light.highlight,
    });
    expect(glass).not.toHaveProp('blurMethod');
  });

  it('blurs the backdrop on Android when a blur target is given', async () => {
    // The exact ref type belongs to expo-blur; the test only needs a ref object.
    const target = createRef<View>() as unknown as NonNullable<GlassProps['blurTarget']>;
    await renderWithProviders(<Glass mode="material" testID="g" blurTarget={target} />);
    expect(screen.getByTestId('g')).toHaveProp('blurMethod', 'dimezisBlurViewSdk31Plus');
  });

  it('renders an opaque surface in opaque mode', async () => {
    await renderWithProviders(<Glass mode="opaque" testID="g" />);
    expect(screen.getByTestId('g')).toHaveStyle({ backgroundColor: palettes.light.surface });
  });

  it('becomes opaque when the system reduces transparency', async () => {
    const spy = jest.spyOn(AccessibilityInfo, 'isReduceTransparencyEnabled').mockResolvedValue(true);
    await renderWithProviders(<Glass testID="g" />);
    await waitFor(() => expect(screen.getByTestId('g')).toHaveStyle({ backgroundColor: palettes.light.surface }));
    spy.mockRestore();
  });
});

describe('GlassGroup', () => {
  it('uses GlassContainer only in liquid mode', async () => {
    await renderWithProviders(
      <GlassGroup mode="liquid" spacing={12} testID="group">
        <Text>a</Text>
      </GlassGroup>,
    );
    expect(screen.getByTestId('group')).toHaveProp('spacing', 12);
  });

  it('is a plain view otherwise', async () => {
    await renderWithProviders(
      <GlassGroup mode="opaque" spacing={12} testID="group">
        <Text>a</Text>
      </GlassGroup>,
    );
    expect(screen.getByTestId('group')).not.toHaveProp('spacing');
  });
});
