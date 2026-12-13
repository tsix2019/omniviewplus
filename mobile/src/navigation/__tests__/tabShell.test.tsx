import { act, screen, within } from '@testing-library/react-native';

import AlertsRoute from '../../../app/(tabs)/alerts/index';
import AlertsLayout from '../../../app/(tabs)/alerts/_layout';
import AttentionRoute from '../../../app/(tabs)/attention/index';
import AttentionLayout from '../../../app/(tabs)/attention/_layout';
import OverviewRoute from '../../../app/(tabs)/overview/index';
import OverviewLayout from '../../../app/(tabs)/overview/_layout';
import SettingsRoute from '../../../app/(tabs)/settings/index';
import SettingsLayout from '../../../app/(tabs)/settings/_layout';
import TabsLayout from '../../../app/(tabs)/_layout';
import AlertsPlaceholder from '@/screens/tabs/AlertsPlaceholder';
import AttentionPlaceholder from '@/screens/tabs/AttentionPlaceholder';
import OverviewPlaceholder from '@/screens/tabs/OverviewPlaceholder';
import SettingsPlaceholder from '@/screens/tabs/SettingsPlaceholder';
import { useHubs } from '@/stores/hubs';
import { hubRecord, resetStores } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';
import { palettes } from '@/theme/tokens';

import { TabStack } from '../TabStack';
import { stackScreenOptions } from '../stackColors';
import { TAB_NAMES } from '../tabs';

// The native tab bar and the native stack only exist on a device; these
// doubles render their props so the shell's wiring can be checked.
jest.mock('expo-router/native-tabs', () => {
  const React = require('react');
  const { Text, View } = require('react-native');
  const NativeTabs = (props: Record<string, unknown> & { children?: unknown }) =>
    React.createElement(
      View,
      {
        testID: 'native-tabs',
        tintColor: props.tintColor,
        backgroundColor: props.backgroundColor,
        minimizeBehavior: props.minimizeBehavior,
      },
      props.children,
    );
  const Trigger = (props: { name: string; children?: unknown }) =>
    React.createElement(View, { testID: `trigger-${props.name}` }, props.children);
  Trigger.Icon = function Icon(props: { sf?: unknown; md?: unknown }) {
    return React.createElement(View, { testID: 'trigger-icon', sf: props.sf, md: props.md });
  };
  Trigger.Label = function Label(props: { children?: unknown }) {
    return React.createElement(Text, { testID: 'trigger-label' }, props.children);
  };
  NativeTabs.Trigger = Trigger;
  return { NativeTabs };
});
jest.mock('expo-router', () => {
  const React = require('react');
  const { Text, View } = require('react-native');
  const Stack = (props: { screenOptions?: unknown; children?: unknown }) =>
    React.createElement(View, { testID: 'tab-stack', screenOptions: props.screenOptions }, props.children);
  Stack.Screen = function Screen(props: { name: string; options?: unknown }) {
    return React.createElement(View, { testID: `stack-screen-${props.name}`, options: props.options });
  };
  return {
    Stack,
    Redirect: ({ href }: { href: unknown }) => React.createElement(Text, { testID: 'redirect' }, JSON.stringify(href)),
    router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
  };
});

beforeEach(async () => {
  await resetStores();
});

describe('TabsLayout', () => {
  it('sends the user to the add-hub flow when there is no active hub', async () => {
    await renderWithProviders(<TabsLayout />);
    expect(screen.getByTestId('redirect')).toHaveTextContent('"/connect"');
    expect(screen.queryByTestId('native-tabs')).toBeNull();
  });

  it('sends the user to the add-hub flow when the active hub is signed out', async () => {
    useHubs.setState({ hubs: [hubRecord('h1', true)], activeHubId: 'h1' });
    await renderWithProviders(<TabsLayout />);
    expect(screen.getByTestId('redirect')).toHaveTextContent('"/connect"');
    expect(screen.queryByTestId('native-tabs')).toBeNull();
  });

  it('shows the four tabs in order with translated labels and icons', async () => {
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
    await renderWithProviders(<TabsLayout />);
    expect(screen.queryByTestId('redirect')).toBeNull();

    const labels = screen.getAllByTestId('trigger-label').map((node) => node.props.children);
    expect(labels).toEqual(['Overview', 'Alerts', 'Attention', 'Settings']);
    for (const name of TAB_NAMES) {
      const icon = within(screen.getByTestId(`trigger-${name}`)).getByTestId('trigger-icon');
      expect(icon.props.sf).toEqual({ default: expect.any(String), selected: expect.stringMatching(/\.fill$/) });
      expect(typeof icon.props.md).toBe('string');
    }
  });

  it('labels the tabs in Chinese', async () => {
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
    await renderWithProviders(<TabsLayout />, { language: 'zh-CN' });
    const labels = screen.getAllByTestId('trigger-label').map((node) => node.props.children);
    expect(labels).toEqual(['总览', '告警', '关注', '设置']);
  });

  it('colours the tab bar from the theme and shrinks it on scroll', async () => {
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
    await renderWithProviders(<TabsLayout />, { scheme: 'dark' });
    const tabs = screen.getByTestId('native-tabs');
    expect(tabs.props.tintColor).toBe(palettes.dark.tint);
    expect(tabs.props.backgroundColor).toBe(palettes.dark.surface);
    expect(tabs.props.minimizeBehavior).toBe('onScrollDown');
  });

  it('leaves the tabs at once when the active hub is signed out', async () => {
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
    await renderWithProviders(<TabsLayout />);
    expect(screen.getByTestId('native-tabs')).toBeOnTheScreen();

    await act(async () => {
      useHubs.setState({ hubs: [hubRecord('h1', true)] });
    });
    expect(screen.getByTestId('redirect')).toHaveTextContent('"/connect"');
    expect(screen.queryByTestId('native-tabs')).toBeNull();
  });

  it('leaves the tabs at once when the active hub is removed', async () => {
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
    await renderWithProviders(<TabsLayout />);
    await act(async () => {
      useHubs.setState({ hubs: [], activeHubId: null });
    });
    expect(screen.getByTestId('redirect')).toHaveTextContent('"/connect"');
  });
});

describe('TabStack', () => {
  it('has one index screen with a large native title in theme colours', async () => {
    await renderWithProviders(<TabStack title="Overview" />, { scheme: 'dark' });
    expect(screen.getByTestId('tab-stack').props.screenOptions).toEqual(stackScreenOptions(palettes.dark));
    expect(screen.getByTestId('stack-screen-index').props.options).toEqual({
      title: 'Overview',
      headerLargeTitleEnabled: true,
    });
  });

  it.each([
    ['overview', OverviewLayout, 'Overview', '总览'],
    ['alerts', AlertsLayout, 'Alerts', '告警'],
    ['attention', AttentionLayout, 'Attention', '关注'],
    ['settings', SettingsLayout, 'Settings', '设置'],
  ] as const)('titles the %s stack with the tab name', async (_name, Layout, en, zh) => {
    await renderWithProviders(<Layout />);
    expect(screen.getByTestId('stack-screen-index').props.options).toMatchObject({ title: en });
    await screen.unmount();
    await renderWithProviders(<Layout />, { language: 'zh-CN' });
    expect(screen.getByTestId('stack-screen-index').props.options).toMatchObject({ title: zh });
  });
});

describe('tab routes', () => {
  it('only re-export the screens from src/screens/tabs', () => {
    expect(OverviewRoute).toBe(OverviewPlaceholder);
    expect(AlertsRoute).toBe(AlertsPlaceholder);
    expect(AttentionRoute).toBe(AttentionPlaceholder);
    expect(SettingsRoute).toBe(SettingsPlaceholder);
  });
});
