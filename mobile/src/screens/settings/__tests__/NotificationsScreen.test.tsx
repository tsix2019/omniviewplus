import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';
import * as Notifications from 'expo-notifications';
import { Linking } from 'react-native';

import { detectPushEnvironment } from '@/push/capability';
import { requestPushAvailability } from '@/push/refreshThrottle';
import { changePushPreferences, disablePush, enablePush } from '@/push/register';
import { usePushStatus, type HubPushState } from '@/push/store';
import { __resetHubsForTests, useHubs } from '@/stores/hubs';
import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';
import { hubRecord } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';

import NotificationsScreen, { hubPushStatus } from '../NotificationsScreen';

jest.mock('expo-router', () => ({ router: { push: jest.fn() } }));
jest.mock('@/push/capability', () => ({ detectPushEnvironment: jest.fn() }));
jest.mock('@/push/refreshThrottle', () => ({ requestPushAvailability: jest.fn(async () => undefined) }));
jest.mock('@/push/register', () => ({
  ...jest.requireActual('@/push/register'),
  enablePush: jest.fn(async () => 'enabled'),
  disablePush: jest.fn(async () => undefined),
  changePushPreferences: jest.fn(async () => undefined),
}));

const { router } = jest.requireMock('expo-router') as { router: Record<'push', jest.Mock> };

const RELAY: HubPushState = { registered: false, pushAvailable: true, error: null, at: 1 };
const NO_RELAY: HubPushState = { registered: false, pushAvailable: false, error: null, at: 1 };
const DENIED = 'Notifications for OmniViewPlus are turned off in the system settings.';

function hub(id: string, signedOut = false) {
  return { ...hubRecord(id, signedOut), name: `Hub ${id}` };
}

beforeEach(() => {
  jest.clearAllMocks();
  __resetHubsForTests();
  __resetPrefsForTests();
  usePushStatus.setState({ hubs: { h1: RELAY } });
  useHubs.setState({ hubs: [hub('h1')], activeHubId: 'h1' });
  jest.mocked(detectPushEnvironment).mockResolvedValue({ capability: 'ok', apnsEnv: 'production' });
  jest.spyOn(Linking, 'openURL').mockResolvedValue(undefined);
  jest.spyOn(Linking, 'openSettings').mockResolvedValue(undefined);
});

/** The screen once the capability check has answered. */
async function renderScreen(language: 'en' | 'zh-CN' = 'en') {
  await renderWithProviders(<NotificationsScreen />, { language });
  await waitFor(() => expect(detectPushEnvironment).toHaveBeenCalled());
  await screen.findByTestId('notifications-ready');
}

describe('hubPushStatus', () => {
  it('explains every state', () => {
    const at = 1;
    expect(hubPushStatus(hub('x', true), RELAY).key).toBe('notifications.hubSignedOut');
    expect(hubPushStatus(hub('x'), undefined).key).toBe('notifications.hubPending');
    expect(hubPushStatus(hub('x'), { registered: false, pushAvailable: false, error: 'errors.network', at })).toEqual({
      key: 'notifications.hubFailed',
      reason: 'errors.network',
    });
    // Before any registration the hub's answer at pairing already says whether it has a relay.
    expect(hubPushStatus(hub('x'), NO_RELAY).key).toBe('notifications.hubNoRelay');
    expect(hubPushStatus(hub('x'), { registered: true, pushAvailable: false, error: null, at }).key).toBe(
      'notifications.hubNoRelay',
    );
    expect(hubPushStatus(hub('x'), RELAY).key).toBe('notifications.hubAvailable');
    expect(hubPushStatus(hub('x'), { registered: true, pushAvailable: true, error: null, at }).key).toBe(
      'notifications.hubRegistered',
    );
  });
});

describe('NotificationsScreen without push', () => {
  it('points Android builds without Firebase to the server channels and asks nothing', async () => {
    jest.mocked(detectPushEnvironment).mockResolvedValue({ capability: 'noFcm', apnsEnv: '' });
    await renderScreen();
    expect(screen.getByText('Push is not available in this build')).toBeOnTheScreen();
    expect(screen.queryByTestId('push-enable')).toBeNull();
    expect(screen.getByText('Get alerts through the server channels')).toBeOnTheScreen();
    expect(screen.getByText(/add an ntfy, Bark or Telegram channel there/)).toBeOnTheScreen();
    expect(requestPushAvailability).not.toHaveBeenCalled();
    expect(Notifications.getPermissionsAsync).not.toHaveBeenCalled();
  });

  it('points sideloaded iPhone builds to the server channels', async () => {
    jest.mocked(detectPushEnvironment).mockResolvedValue({ capability: 'noApns', apnsEnv: '' });
    await renderScreen();
    expect(screen.getByText('Push is not available in this iPhone build')).toBeOnTheScreen();
    expect(screen.queryByTestId('push-enable')).toBeNull();
  });

  it('hides the switch while no server has a push relay (decision 3) and explains it', async () => {
    usePushStatus.setState({ hubs: { h1: NO_RELAY } });
    await renderScreen();
    expect(screen.queryByTestId('push-enable')).toBeNull();
    expect(screen.queryAllByRole('switch')).toEqual([]);
    expect(screen.getByText('None of your servers has a push relay')).toBeOnTheScreen();
    expect(screen.getByText(/No push relay\. An administrator can add an "app" channel/)).toBeOnTheScreen();
    expect(screen.getByText('Get alerts through the server channels')).toBeOnTheScreen();
  });

  it('asks the hubs about their relay once on open, through the throttle, and survives a failure', async () => {
    jest.mocked(requestPushAvailability).mockRejectedValueOnce(new Error('offline'));
    await renderScreen();
    expect(requestPushAvailability).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId('push-enable')).toBeOnTheScreen();
  });

  it('shows the switch once a hub reports a relay', async () => {
    usePushStatus.setState({ hubs: { h1: NO_RELAY } });
    await renderScreen();
    expect(screen.queryByTestId('push-enable')).toBeNull();
    await act(async () => usePushStatus.getState().setHubState('h1', RELAY));
    expect(await screen.findByTestId('push-enable')).toBeOnTheScreen();
  });

  it('ignores the relay of a signed-out hub', async () => {
    useHubs.setState({ hubs: [hub('h1', true)], activeHubId: 'h1' });
    await renderScreen();
    expect(screen.queryByTestId('push-enable')).toBeNull();
    expect(screen.getByText('Signed out')).toBeOnTheScreen();
  });
});

describe('NotificationsScreen with a relay', () => {
  it('enables push from the switch', async () => {
    await renderScreen();
    await fireEvent(screen.getByTestId('push-enable'), 'valueChange', true);
    expect(enablePush).toHaveBeenCalledTimes(1);
  });

  it('shows the denied banner and opens the system settings', async () => {
    jest.mocked(enablePush).mockResolvedValueOnce('denied');
    await renderScreen();
    await fireEvent(screen.getByTestId('push-enable'), 'valueChange', true);
    expect(await screen.findByText(DENIED)).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('Open system settings'));
    expect(Linking.openSettings).toHaveBeenCalled();
  });

  it('shows the denied banner on open when the system no longer asks', async () => {
    jest
      .mocked(Notifications.getPermissionsAsync)
      .mockResolvedValueOnce({ status: 'denied', granted: false, canAskAgain: false, expires: 'never' } as never);
    usePrefs.setState({ pushEnabled: true });
    await renderScreen();
    expect(await screen.findByText(DENIED)).toBeOnTheScreen();
  });

  it('says when the relay went away meanwhile', async () => {
    jest.mocked(enablePush).mockResolvedValueOnce('unavailable');
    await renderScreen();
    await fireEvent(screen.getByTestId('push-enable'), 'valueChange', true);
    expect(await screen.findByText('None of your servers has a push relay')).toBeOnTheScreen();
  });

  it('says when the system gave no token', async () => {
    jest.mocked(enablePush).mockResolvedValueOnce('failed');
    await renderScreen();
    await fireEvent(screen.getByTestId('push-enable'), 'valueChange', true);
    expect(await screen.findByText('Could not get a push token from the system. Try again later.')).toBeOnTheScreen();
  });

  it('treats a rejected enable as a failure', async () => {
    jest.mocked(enablePush).mockRejectedValueOnce(new Error('store'));
    await renderScreen();
    await fireEvent(screen.getByTestId('push-enable'), 'valueChange', true);
    expect(await screen.findByText('Could not get a push token from the system. Try again later.')).toBeOnTheScreen();
  });

  it('says nothing when the enable was cancelled by a later choice', async () => {
    jest.mocked(enablePush).mockResolvedValueOnce('cancelled');
    await renderScreen();
    await fireEvent(screen.getByTestId('push-enable'), 'valueChange', true);
    await waitFor(() => expect(screen.getByTestId('push-enable')).not.toBeDisabled());
    expect(screen.queryByText(/Could not get a push token/)).toBeNull();
    expect(screen.queryByText(/turned off in the system settings/)).toBeNull();
    expect(screen.queryByText('None of your servers has a push relay')).toBeNull();
  });

  it('turns push off', async () => {
    usePrefs.setState({ pushEnabled: true });
    await renderScreen();
    await fireEvent(screen.getByTestId('push-enable'), 'valueChange', false);
    expect(disablePush).toHaveBeenCalledTimes(1);
  });

  it('keeps the switch while push is on, so it can be turned off after the relay went away', async () => {
    usePrefs.setState({ pushEnabled: true });
    usePushStatus.setState({ hubs: { h1: { registered: true, pushAvailable: false, error: null, at: 1 } } });
    await renderScreen();
    expect(screen.getByTestId('push-enable')).toBeOnTheScreen();
  });

  it('shows the preferences and each hub once enabled', async () => {
    usePrefs.setState({ pushEnabled: true });
    useHubs.setState({ hubs: [hub('h1'), hub('h2'), hub('h3')], activeHubId: 'h1' });
    usePushStatus.setState({
      hubs: {
        h1: { registered: true, pushAvailable: true, error: null, at: 1 },
        h2: { registered: true, pushAvailable: false, error: null, at: 1 },
        h3: { registered: true, pushAvailable: true, error: 'errors.network', at: 1 },
      },
    });
    await renderScreen();
    expect(screen.getByText('Registered for push')).toBeOnTheScreen();
    expect(screen.getByText(/No push relay\./)).toBeOnTheScreen();
    expect(screen.getByText(/^Last check failed: /)).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('radio', { name: 'Critical' }));
    expect(changePushPreferences).toHaveBeenCalledWith({ minSeverity: 'critical' });
    jest.mocked(changePushPreferences).mockRejectedValueOnce(new Error('store'));
    await fireEvent.press(screen.getByRole('radio', { name: 'Generic' }));
    expect(changePushPreferences).toHaveBeenCalledWith({ privacy: 'generic' });
  });

  it('hides the preferences while push is off', async () => {
    await renderScreen();
    expect(screen.queryByRole('radio', { name: 'Critical' })).toBeNull();
    expect(screen.queryByTestId('push-ongoing')).toBeNull();
  });

  it('switches the critical-alert activity off', async () => {
    usePrefs.setState({ pushEnabled: true });
    await renderScreen();
    await fireEvent(screen.getByTestId('push-ongoing'), 'valueChange', false);
    expect(usePrefs.getState().pushOngoing).toBe(false);
  });
});

describe('NotificationsScreen links', () => {
  it('opens the widget settings', async () => {
    await renderScreen();
    await fireEvent.press(screen.getByText('Home screen widgets'));
    expect(router.push).toHaveBeenCalledWith('/settings/widgets');
  });

  it('opens the app guide in the app language', async () => {
    await renderScreen();
    await fireEvent.press(screen.getByText('Notifications in the app guide'));
    expect(Linking.openURL).toHaveBeenLastCalledWith('https://tsix2019.github.io/omniviewplus/guide/mobile-app');
    await screen.unmount();
    usePrefs.setState({ language: 'zh-CN' });
    await renderScreen('zh-CN');
    await fireEvent.press(screen.getByText('App 指南中的通知说明'));
    expect(Linking.openURL).toHaveBeenLastCalledWith('https://tsix2019.github.io/omniviewplus/zh/guide/mobile-app');
  });

  it('is translated', async () => {
    usePrefs.setState({ pushEnabled: true, language: 'zh-CN' });
    await renderScreen('zh-CN');
    expect(screen.getByRole('switch', { name: '推送通知' })).toBeOnTheScreen();
    expect(screen.getByText('通过服务端的通知渠道接收告警')).toBeOnTheScreen();
    expect(screen.getByText('桌面小组件')).toBeOnTheScreen();
  });
});
