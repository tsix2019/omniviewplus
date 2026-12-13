import { screen } from '@testing-library/react-native';

import SettingsRoute from '../../../app/(tabs)/settings/index';
import HubsRoute from '../../../app/(tabs)/settings/hubs';
import NotificationsRoute from '../../../app/(tabs)/settings/notifications';
import StatusPagesRoute from '../../../app/(tabs)/settings/status-pages';
import WidgetsRoute from '../../../app/(tabs)/settings/widgets';
import SettingsLayout, { unstable_settings } from '../../../app/(tabs)/settings/_layout';
import HubsScreen from '@/screens/settings/HubsScreen';
import NotificationsScreen from '@/screens/settings/NotificationsScreen';
import SettingsScreen from '@/screens/settings/SettingsScreen';
import StatusPagesScreen from '@/screens/settings/StatusPagesScreen';
import WidgetSettingsScreen from '@/screens/settings/WidgetSettingsScreen';
import { resetStores } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';
import { palettes } from '@/theme/tokens';

import { screenRoutes } from '../links';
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

describe('settings routes', () => {
  it('stack the settings sub-screens below the large-titled index', async () => {
    await renderWithProviders(<SettingsLayout />, { scheme: 'dark' });
    expect(screen.getByTestId('tab-stack').props.screenOptions).toEqual(stackScreenOptions(palettes.dark));
    expect(screen.getByTestId('stack-screen-index').props.options).toEqual({
      title: 'Settings',
      headerLargeTitleEnabled: true,
    });
    expect(screen.getByTestId('stack-screen-hubs').props.options).toEqual({ title: 'Servers' });
    expect(screen.getByTestId('stack-screen-notifications').props.options).toEqual({ title: 'Notifications' });
    expect(screen.getByTestId('stack-screen-status-pages').props.options).toEqual({ title: 'Status pages' });
    expect(screen.getByTestId('stack-screen-about').props.options).toEqual({ title: 'About' });
    expect(screen.getByTestId('stack-screen-widgets').props.options).toEqual({ title: 'Widgets' });
    await screen.unmount();

    await renderWithProviders(<SettingsLayout />, { language: 'zh-CN' });
    expect(screen.getByTestId('stack-screen-hubs').props.options).toEqual({ title: '服务端' });
    expect(screen.getByTestId('stack-screen-status-pages').props.options).toEqual({ title: '状态页' });
    expect(screen.getByTestId('stack-screen-widgets').props.options).toEqual({ title: '小组件' });
  });

  it('keep the settings index under a sub-screen opened from another tab (the overview hub card)', () => {
    expect(unstable_settings).toEqual({ anchor: 'index' });
  });

  it('point the settings links at real screens', () => {
    expect(screenRoutes.hubs).toBe('/settings/hubs');
    expect(screenRoutes.notifications).toBe('/settings/notifications');
    expect(screenRoutes.statusPages).toBe('/settings/status-pages');
    expect(screenRoutes.widgets).toBe('/settings/widgets');
    expect(SettingsRoute).toBe(SettingsScreen);
    expect(HubsRoute).toBe(HubsScreen);
    expect(NotificationsRoute).toBe(NotificationsScreen);
    expect(StatusPagesRoute).toBe(StatusPagesScreen);
    expect(WidgetsRoute).toBe(WidgetSettingsScreen);
  });
});
