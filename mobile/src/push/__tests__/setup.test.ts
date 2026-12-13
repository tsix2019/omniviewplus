import * as Notifications from 'expo-notifications';

import { useHubs } from '@/stores/hubs';
import { hubRecord, newHub, resetStores } from '@/test/fixtures';

import { installNotificationHandler, notificationBehavior, setupNotificationCategories } from '../setup';

describe('notification setup', () => {
  it('shows pushes in the foreground and keeps info quiet', () => {
    expect(notificationBehavior({ hub: null, alertId: null, event: 'fired', severity: 'critical' })).toEqual({
      shouldShowBanner: true,
      shouldShowList: true,
      shouldPlaySound: true,
      shouldSetBadge: false,
    });
    expect(notificationBehavior({ hub: null, alertId: null, event: 'fired', severity: 'info' }).shouldPlaySound).toBe(false);
  });

  it('keeps the app own ongoing notification silent in the foreground', async () => {
    // The ongoing critical-alert notification (Android) is redrawn on every
    // widget refresh; it stays in the list but never pops up or sounds.
    const silent = { shouldShowBanner: false, shouldShowList: true, shouldPlaySound: false, shouldSetBadge: false };
    expect(notificationBehavior({ hub: null, alertId: 1, event: 'ongoing', severity: null })).toEqual(silent);
    const hub = 'a'.repeat(32);
    await resetStores();
    useHubs.setState({ hubs: [{ ...hubRecord('h1'), instanceId: hub }], activeHubId: 'h1' });
    installNotificationHandler();
    const { handleNotification } = jest.mocked(Notifications.setNotificationHandler).mock.calls.at(-1)![0]!;
    const ongoing = { request: { content: { data: { hub, alert_id: '9', event: 'ongoing' } }, trigger: null } };
    await expect(handleNotification(ongoing as never)).resolves.toEqual(silent);
  });

  it('installs the handler', () => {
    installNotificationHandler();
    expect(Notifications.setNotificationHandler).toHaveBeenCalledWith({ handleNotification: expect.any(Function) });
  });

  it('the installed handler reads the push it is given', async () => {
    installNotificationHandler();
    const { handleNotification } = jest.mocked(Notifications.setNotificationHandler).mock.calls.at(-1)![0]!;
    const passive = {
      request: { content: { data: null }, trigger: { type: 'push', payload: { aps: { 'interruption-level': 'passive' } } } },
    };
    await expect(handleNotification(passive as never)).resolves.toMatchObject({
      shouldShowBanner: true,
      shouldPlaySound: false,
    });
  });

  it('hides, in the foreground, pushes from a hub that is not signed in here', async () => {
    const hub = 'a'.repeat(32);
    await resetStores();
    expect(notificationBehavior({ hub, alertId: 1, event: 'fired', severity: 'critical' }, false)).toEqual({
      shouldShowBanner: false,
      shouldShowList: false,
      shouldPlaySound: false,
      shouldSetBadge: false,
    });
    installNotificationHandler();
    const { handleNotification } = jest.mocked(Notifications.setNotificationHandler).mock.calls.at(-1)![0]!;
    const fromHub = {
      request: { content: { data: { hub, alert_id: '1', event: 'fired', severity: 'critical' } }, trigger: null },
    };
    await expect(handleNotification(fromHub as never)).resolves.toMatchObject({ shouldShowBanner: false });
    useHubs.setState({ hubs: [{ ...hubRecord('h1'), instanceId: hub }], activeHubId: 'h1' });
    await expect(handleNotification(fromHub as never)).resolves.toMatchObject({ shouldShowBanner: true });
    useHubs.setState({ hubs: [{ ...hubRecord('h1', true), instanceId: hub }], activeHubId: 'h1' });
    await expect(handleNotification(fromHub as never)).resolves.toMatchObject({ shouldShowBanner: false });
  });

  it('waits for the stored hubs before judging a push from a cold start', async () => {
    const hub = 'a'.repeat(32);
    await resetStores();
    await useHubs.getState().addHub({ ...newHub('https://one.example.com'), instanceId: hub });
    const loaded = jest.spyOn(useHubs.persist, 'hasHydrated').mockReturnValue(false);
    installNotificationHandler();
    const { handleNotification } = jest.mocked(Notifications.setNotificationHandler).mock.calls.at(-1)![0]!;
    const fromHub = {
      request: { content: { data: { hub, alert_id: '1', event: 'fired', severity: 'critical' } }, trigger: null },
    };
    let result: unknown = null;
    const pending = handleNotification(fromHub as never).then((r) => {
      result = r;
    });
    for (let i = 0; i < 5; i++) await Promise.resolve();
    expect(result).toBeNull();
    loaded.mockRestore();
    await useHubs.persist.rehydrate();
    await pending;
    expect(result).toMatchObject({ shouldShowBanner: true, shouldShowList: true });
  });

  it('registers the acknowledge action for fired alerts', async () => {
    await setupNotificationCategories((key) => `t:${key}`, true);
    expect(Notifications.setNotificationCategoryAsync).toHaveBeenCalledWith('OVP_ALERT_FIRED', [
      {
        identifier: 'ack',
        buttonTitle: 't:push.ackAction',
        options: { opensAppToForeground: true, isAuthenticationRequired: true, isDestructive: false },
      },
    ]);
  });

  it('registers the category without the button when no hub lets this user acknowledge', async () => {
    await setupNotificationCategories((key) => `t:${key}`, false);
    expect(Notifications.setNotificationCategoryAsync).toHaveBeenCalledWith('OVP_ALERT_FIRED', []);
  });
});
