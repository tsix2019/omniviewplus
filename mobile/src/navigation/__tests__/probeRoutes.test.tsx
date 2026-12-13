import { screen } from '@testing-library/react-native';

import OverviewLayout from '../../../app/(tabs)/overview/_layout';
import ProbesRoute from '../../../app/(tabs)/overview/probes';
import ProbeRoute from '../../../app/probe/[id]';
import ProbeDetailScreen from '@/screens/probes/ProbeDetailScreen';
import ProbesScreen from '@/screens/probes/ProbesScreen';
import { resetStores } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';
import { palettes } from '@/theme/tokens';

import { probeHref, screenRoutes } from '../links';
import { stackScreenOptions } from '../stackColors';

// The native stack only exists on a device; this double renders its props.
jest.mock('expo-router', () => {
  const React = require('react');
  const { View } = require('react-native');
  const Stack = (props: { screenOptions?: unknown; children?: unknown }) =>
    React.createElement(View, { testID: 'tab-stack', screenOptions: props.screenOptions }, props.children);
  Stack.Screen = function Screen(props: { name: string; options?: unknown }) {
    return React.createElement(View, { testID: `stack-screen-${props.name}`, options: props.options });
  };
  return { Stack, router: { push: jest.fn() } };
});

beforeEach(async () => {
  await resetStores();
});

describe('probe routes', () => {
  it('open the probe list inside the overview tab, below its large-titled index', async () => {
    await renderWithProviders(<OverviewLayout />, { scheme: 'dark' });
    expect(screen.getByTestId('tab-stack').props.screenOptions).toEqual(stackScreenOptions(palettes.dark));
    expect(screen.getByTestId('stack-screen-index').props.options).toEqual({
      title: 'Overview',
      headerLargeTitleEnabled: true,
    });
    expect(screen.getByTestId('stack-screen-probes').props.options).toEqual({ title: 'Probes' });

    await renderWithProviders(<OverviewLayout />, { language: 'zh-CN' });
    expect(screen.getByTestId('stack-screen-probes').props.options).toEqual({ title: '探测' });
  });

  it('point the overview tile and probe links at real screens', () => {
    expect(screenRoutes.probes).toBe('/overview/probes');
    expect(ProbesRoute).toBe(ProbesScreen);
    expect(probeHref(3, 4)).toBe('/probe/3?device=4');
    expect(ProbeRoute).toBe(ProbeDetailScreen);
  });
});
