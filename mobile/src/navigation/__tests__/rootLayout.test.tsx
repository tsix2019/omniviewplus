import AsyncStorage from '@react-native-async-storage/async-storage';
import { render, screen } from '@testing-library/react-native';

import Index from '../../../app/index';
import RootLayout from '../../../app/_layout';
import i18n from '@/i18n';
import { useHubs } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { hubRecord, resetStores } from '@/test/fixtures';
import { nativeScheme } from '@/theme/ThemeProvider';
import { palettes } from '@/theme/tokens';

jest.mock('expo-router', () => {
  const React = require('react');
  const { Text, View } = require('react-native');
  return {
    Stack: (props: { screenOptions?: unknown }) =>
      React.createElement(View, { testID: 'root-stack', screenOptions: props.screenOptions }),
    Redirect: ({ href }: { href: unknown }) => React.createElement(Text, { testID: 'redirect' }, JSON.stringify(href)),
  };
});
jest.mock('expo-status-bar', () => ({ StatusBar: () => null }));
jest.mock('@/stores/hydration', () => ({ useStoresHydrated: jest.fn(() => false) }));
jest.mock('@/api/session', () => ({
  ...jest.requireActual('@/api/session'),
  useHubUserSync: jest.fn(),
}));
// Push, widgets and the update check have their own tests (src/services).
jest.mock('@/services/AppServices', () => ({ AppServices: jest.fn(() => null) }));

const { useStoresHydrated } = jest.requireMock('@/stores/hydration') as { useStoresHydrated: jest.Mock };
const { useHubUserSync } = jest.requireMock('@/api/session') as { useHubUserSync: jest.Mock };
const { AppServices } = jest.requireMock('@/services/AppServices') as { AppServices: jest.Mock };

let schemeCalls: jest.SpyInstance;

beforeEach(async () => {
  await resetStores();
  schemeCalls = jest.spyOn(nativeScheme, 'set').mockImplementation(() => {});
});

afterEach(() => {
  schemeCalls.mockRestore();
});

describe('RootLayout', () => {
  it('renders nothing until the stored preferences are read, so no default theme flashes', async () => {
    useStoresHydrated.mockReturnValue(false);
    usePrefs.setState({ themeMode: 'dark' });
    await render(<RootLayout />);
    expect(screen.queryByTestId('root-stack')).toBeNull();
    expect(schemeCalls).not.toHaveBeenCalled();
  });

  it('then renders the stack in the stored theme without passing through the system theme', async () => {
    useStoresHydrated.mockReturnValue(true);
    usePrefs.setState({ themeMode: 'dark' });
    await render(<RootLayout />);
    expect(screen.getByTestId('root-stack')).toHaveProp('screenOptions', {
      headerShown: false,
      animation: 'fade',
      contentStyle: { backgroundColor: palettes.dark.background },
    });
    expect(schemeCalls.mock.calls).toEqual([['dark']]);
  });

  it('keeps the active hub user in sync from the root', async () => {
    useStoresHydrated.mockReturnValue(false);
    await render(<RootLayout />);
    expect(useHubUserSync).toHaveBeenCalled();
    useHubUserSync.mockClear();
    useStoresHydrated.mockReturnValue(true);
    await render(<RootLayout />);
    expect(useHubUserSync).toHaveBeenCalled();
  });

  it('starts the app services only once the stores are read', async () => {
    useStoresHydrated.mockReturnValue(false);
    await render(<RootLayout />);
    expect(AppServices).not.toHaveBeenCalled();
    useStoresHydrated.mockReturnValue(true);
    await render(<RootLayout />);
    expect(AppServices).toHaveBeenCalled();
  });

  it('registers the notification handler and the background task when the module loads', () => {
    // app/_layout.tsx imports @/services/register first (index.ts does too).
    const Notifications = jest.requireMock('expo-notifications') as { setNotificationHandler: jest.Mock };
    const TaskManager = jest.requireMock('expo-task-manager') as { isTaskDefined: jest.Mock };
    jest.isolateModules(() => {
      require('../../../app/_layout');
    });
    expect(Notifications.setNotificationHandler).toHaveBeenCalled();
    expect(TaskManager.isTaskDefined).toHaveBeenCalledWith('ovp-widget-refresh');
  });

  it('applies the stored language as soon as the preferences are read', async () => {
    await i18n.changeLanguage('en');
    await AsyncStorage.setItem(
      'ovp.prefs.v1',
      JSON.stringify({ state: { themeMode: 'system', language: 'zh-CN' }, version: 1 }),
    );
    await usePrefs.persist.rehydrate();
    // No render needed: the layout module listens for the end of hydration.
    expect(i18n.language).toBe('zh-CN');
    await i18n.changeLanguage('en');
  });
});

describe('Index', () => {
  it('waits for the stored hubs', async () => {
    useStoresHydrated.mockReturnValue(false);
    await render(<Index />);
    expect(screen.queryByTestId('redirect')).toBeNull();
  });

  it('opens the add-hub flow without a usable hub', async () => {
    useStoresHydrated.mockReturnValue(true);
    useHubs.setState({ hubs: [hubRecord('a', true)], activeHubId: 'a' });
    await render(<Index />);
    expect(screen.getByTestId('redirect')).toHaveTextContent('"/connect"');
  });

  it('opens the tabs for a usable active hub', async () => {
    useStoresHydrated.mockReturnValue(true);
    useHubs.setState({ hubs: [hubRecord('a')], activeHubId: 'a' });
    await render(<Index />);
    expect(screen.getByTestId('redirect')).toHaveTextContent('"/overview"');
  });
});
