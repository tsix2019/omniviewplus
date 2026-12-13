import { act } from '@testing-library/react-native';
import * as Notifications from 'expo-notifications';
import { useState } from 'react';
import { AppState, type AppStateStatus } from 'react-native';

import { queryClient } from '@/api/query';
import i18n from '@/i18n';
import { PUSH_REFRESH_WINDOW_MS } from '@/push/foregroundRefresh';
import { __resetPushRefreshForTests, PUSH_ROTATION_RETRY_MIN_MS } from '@/push/refreshThrottle';
import { refreshPushRegistration } from '@/push/register';
import { handleNotificationResponse } from '@/push/response';
import { setupNotificationCategories } from '@/push/setup';
import { setupNotificationChannels } from '@/push/channels';
import { usePushStatus } from '@/push/store';
import { __resetHubsForTests, useHubs, type HubRecord } from '@/stores/hubs';
import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';
import { renderWithProviders } from '@/test/render';
import { autoCheckForUpdate } from '@/update/check';
import { registerWidgetRefreshTask } from '@/widgets/backgroundTask';
import { refreshWidgets } from '@/widgets/refresh';
import { watchWidgets } from '@/widgets/watch';

import { AppServices } from '../AppServices';

let mockNavigationKey: string | undefined = 'root';
let mockHydrated = true;
const mockStopWatching = jest.fn();

jest.mock('expo-router', () => ({
  useRootNavigationState: () => (mockNavigationKey ? { key: mockNavigationKey } : undefined),
  router: { push: jest.fn() },
}));
jest.mock('@/stores/hydration', () => ({ useStoresHydrated: () => mockHydrated }));
jest.mock('@/push/register', () => ({
  refreshPushRegistration: jest.fn(async () => undefined),
  refreshPushAvailability: jest.fn(async () => undefined),
}));
jest.mock('@/push/setup', () => ({ setupNotificationCategories: jest.fn(async () => undefined) }));
jest.mock('@/push/channels', () => ({ setupNotificationChannels: jest.fn(async () => undefined) }));
jest.mock('@/push/response', () => ({ handleNotificationResponse: jest.fn(async () => undefined) }));
jest.mock('@/widgets/refresh', () => ({ refreshWidgets: jest.fn(async () => 'ok') }));
jest.mock('@/widgets/watch', () => ({ watchWidgets: jest.fn(() => mockStopWatching) }));
jest.mock('@/widgets/backgroundTask', () => ({ registerWidgetRefreshTask: jest.fn(async () => undefined) }));
jest.mock('@/update/check', () => ({ autoCheckForUpdate: jest.fn(async () => null) }));

const INSTANCE = 'a'.repeat(32);

function hub(id: string, role: HubRecord['user']['role'] = 'viewer'): HubRecord {
  return {
    id,
    baseUrl: `https://${id}.example.com`,
    name: id,
    instanceId: id === 'h1' ? INSTANCE : 'b'.repeat(32),
    version: null,
    user: { id: 1, username: 'u', role },
    addedAt: 0,
    signedOut: false,
  };
}

function response(id: string, data: Record<string, string> = { hub: INSTANCE, alert_id: '9' }) {
  return {
    actionIdentifier: 'expo.modules.notifications.actions.DEFAULT',
    notification: {
      date: 0,
      request: { identifier: id, content: { data: {} }, trigger: { type: 'push', payload: data } },
    },
  };
}

const flush = () => act(async () => new Promise((resolve) => setTimeout(resolve, 0)));

function lastListener<T>(fn: (listener: T) => unknown): T {
  return jest.mocked(fn).mock.calls.at(-1)![0];
}

/** Calls the AppState listener AppServices registered. The preset's AppState is a mock. */
function foreground(state: AppStateStatus): void {
  const calls = jest.mocked(AppState.addEventListener).mock.calls.filter((c) => c[0] === 'change');
  (calls.at(-1)![1] as (s: AppStateStatus) => void)(state);
}

beforeEach(() => {
  mockNavigationKey = 'root';
  mockHydrated = true;
  __resetHubsForTests();
  __resetPrefsForTests();
  __resetPushRefreshForTests();
  usePushStatus.setState({ hubs: {} });
  useHubs.setState({ hubs: [hub('h1')], activeHubId: 'h1' });
});

describe('AppServices', () => {
  it('starts push, widgets and the update check once the stores are loaded', async () => {
    await renderWithProviders(<AppServices />);
    await flush();
    expect(refreshPushRegistration).toHaveBeenCalledTimes(1);
    expect(registerWidgetRefreshTask).toHaveBeenCalledTimes(1);
    expect(refreshWidgets).toHaveBeenCalledTimes(1);
    expect(watchWidgets).toHaveBeenCalledTimes(1);
    expect(autoCheckForUpdate).toHaveBeenCalledTimes(1);
    // The only hub's user is a viewer: the category gets no acknowledge button.
    expect(setupNotificationCategories).toHaveBeenLastCalledWith(expect.any(Function), false);
    expect(setupNotificationChannels).toHaveBeenCalled();
  });

  it('starts nothing before the stores are loaded', async () => {
    mockHydrated = false;
    await renderWithProviders(<AppServices />);
    await flush();
    expect(refreshPushRegistration).not.toHaveBeenCalled();
    expect(refreshWidgets).not.toHaveBeenCalled();
    expect(watchWidgets).not.toHaveBeenCalled();
    expect(autoCheckForUpdate).not.toHaveBeenCalled();
    expect(setupNotificationCategories).not.toHaveBeenCalled();
    expect(Notifications.addNotificationResponseReceivedListener).not.toHaveBeenCalled();
    expect(Notifications.addPushTokenListener).not.toHaveBeenCalled();
  });

  it('stops the widget watcher when it unmounts', async () => {
    const { unmount } = await renderWithProviders(<AppServices />);
    await flush();
    await unmount();
    expect(mockStopWatching).toHaveBeenCalledTimes(1);
  });

  it('catches every fire-and-forget call that fails (review M4)', async () => {
    // Jest 30 already fails a test on an unhandled rejection; this listener
    // makes the check explicit and independent of the runner.
    const unhandled = jest.fn();
    process.on('unhandledRejection', unhandled);
    let clock = 5_000_000;
    const now = jest.spyOn(Date, 'now').mockImplementation(() => clock);
    try {
      usePrefs.setState({ pushEnabled: true });
      const fail = (what: string) => async () => {
        throw new Error(what);
      };
      jest.mocked(refreshPushRegistration).mockImplementation(fail('store'));
      jest.mocked(refreshWidgets).mockImplementation(fail('widgets'));
      jest.mocked(registerWidgetRefreshTask).mockImplementation(fail('task'));
      jest.mocked(autoCheckForUpdate).mockImplementation(fail('update'));
      jest.mocked(setupNotificationCategories).mockImplementation(fail('category'));
      jest.mocked(setupNotificationChannels).mockImplementation(fail('channels'));
      jest.mocked(handleNotificationResponse).mockImplementation(fail('response'));
      const invalidate = jest.spyOn(queryClient, 'invalidateQueries').mockImplementation(fail('cache'));
      jest.mocked(Notifications.clearLastNotificationResponse).mockImplementation(() => {
        throw new Error('clear');
      });
      await renderWithProviders(<AppServices />);
      await flush();
      // Launch calls; then a tap, a push received, a token change and a foreground.
      lastListener(Notifications.addNotificationResponseReceivedListener)(response('n1') as never);
      lastListener(Notifications.addNotificationReceivedListener)(response('n2').notification as never);
      const onToken = lastListener(Notifications.addPushTokenListener);
      onToken({ type: 'android', data: 'token-1' });
      onToken({ type: 'android', data: 'token-2' });
      await flush();
      // The new token failed: a foreground a minute later retries it.
      clock += PUSH_ROTATION_RETRY_MIN_MS;
      foreground('active');
      // And a hub removed while forgetting its push status fails.
      const forgetHub = usePushStatus.getState().forgetHub;
      usePushStatus.setState({
        forgetHub: () => {
          throw new Error('forget');
        },
      });
      await act(async () => {
        useHubs.setState({ hubs: [], activeHubId: null });
      });
      usePushStatus.setState({ forgetHub });
      await flush();
      await act(async () => new Promise((resolve) => setImmediate(resolve)));
      expect(refreshPushRegistration).toHaveBeenCalledTimes(3);
      expect(handleNotificationResponse).toHaveBeenCalledTimes(1);
      // The push's refresh waits for its window; 'refreshes once per window'
      // below checks that a failing invalidate is caught there too.
      expect(unhandled).not.toHaveBeenCalled();
      invalidate.mockRestore();
    } finally {
      now.mockRestore();
      process.off('unhandledRejection', unhandled);
      jest.mocked(refreshPushRegistration).mockImplementation(async () => undefined);
      jest.mocked(refreshWidgets).mockImplementation(async () => 'ok');
      jest.mocked(registerWidgetRefreshTask).mockImplementation(async () => undefined);
      jest.mocked(autoCheckForUpdate).mockImplementation(async () => null);
      jest.mocked(setupNotificationCategories).mockImplementation(async () => undefined);
      jest.mocked(setupNotificationChannels).mockImplementation(async () => undefined);
      jest.mocked(handleNotificationResponse).mockImplementation(async () => undefined);
      jest.mocked(Notifications.clearLastNotificationResponse).mockImplementation(() => undefined);
    }
  });

  it('offers the acknowledge button once a hub lets the user acknowledge', async () => {
    await renderWithProviders(<AppServices />);
    await flush();
    await act(async () => {
      useHubs.setState({ hubs: [hub('h1', 'operator')] });
    });
    expect(setupNotificationCategories).toHaveBeenLastCalledWith(expect.any(Function), true);
    // Signed out of that hub: the button goes again.
    await act(async () => {
      useHubs.setState({ hubs: [{ ...hub('h1', 'operator'), signedOut: true }] });
    });
    expect(setupNotificationCategories).toHaveBeenLastCalledWith(expect.any(Function), false);
  });

  it('renames the category button and the channels when the language changes', async () => {
    await renderWithProviders(<AppServices />);
    await flush();
    jest.mocked(setupNotificationCategories).mockClear();
    jest.mocked(setupNotificationChannels).mockClear();
    await act(async () => {
      await i18n.changeLanguage('zh-CN');
    });
    expect(setupNotificationCategories).toHaveBeenCalledTimes(1);
    expect(setupNotificationChannels).toHaveBeenCalledTimes(1);
    const translate = jest.mocked(setupNotificationChannels).mock.calls[0]![0];
    expect(translate('push.channelAlerts')).toBe(i18n.t('push.channelAlerts', { lng: 'zh-CN' }));
  });

  it('forgets the push status and widget devices of a removed hub', async () => {
    usePushStatus.getState().setHubState('h1', { registered: true, pushAvailable: true, error: null, at: 1 });
    usePushStatus.getState().setHubState('h2', { registered: true, pushAvailable: true, error: null, at: 1 });
    useHubs.setState({ hubs: [hub('h1'), hub('h2')] });
    usePrefs.getState().toggleWidgetDevice('h1', 3);
    await renderWithProviders(<AppServices />);
    await flush();
    await act(async () => {
      useHubs.setState({ hubs: [hub('h2')], activeHubId: 'h2' });
    });
    expect(usePushStatus.getState().hubs.h1).toBeUndefined();
    expect(usePushStatus.getState().hubs.h2).toBeDefined();
    expect(usePrefs.getState().widgetDevices.h1).toBeUndefined();
  });

  it('does not register with every hub again when one is added', async () => {
    // notePushSession (connect/actions) registers with the new hub only.
    await renderWithProviders(<AppServices />);
    await flush();
    jest.mocked(refreshPushRegistration).mockClear();
    await act(async () => {
      useHubs.setState({ hubs: [hub('h1'), hub('h2')] });
    });
    expect(refreshPushRegistration).not.toHaveBeenCalled();
  });

  describe('notification taps', () => {
    it('handles the notification that launched the app exactly once', async () => {
      const cold = response('n1');
      jest.mocked(Notifications.getLastNotificationResponse).mockReturnValueOnce(cold as never);
      await renderWithProviders(<AppServices />);
      await flush();
      const listener = lastListener(Notifications.addNotificationResponseReceivedListener);
      listener(cold as never);
      expect(handleNotificationResponse).toHaveBeenCalledTimes(1);
      expect(handleNotificationResponse).toHaveBeenCalledWith(cold);
      expect(Notifications.clearLastNotificationResponse).toHaveBeenCalled();
      listener(response('n2') as never);
      expect(handleNotificationResponse).toHaveBeenCalledTimes(2);
    });

    it('also when the listener delivers the launching tap first', async () => {
      const cold = response('n1');
      // The listener is registered before the last response is read.
      jest.mocked(Notifications.getLastNotificationResponse).mockImplementationOnce(() => {
        lastListener(Notifications.addNotificationResponseReceivedListener)(cold as never);
        return cold as never;
      });
      await renderWithProviders(<AppServices />);
      await flush();
      expect(handleNotificationResponse).toHaveBeenCalledTimes(1);
    });

    it('waits for the root navigator before opening anything', async () => {
      mockNavigationKey = undefined;
      jest.mocked(Notifications.getLastNotificationResponse).mockReturnValueOnce(response('n1') as never);
      let renderAgain = () => undefined as void;
      function Harness() {
        const [, setTick] = useState(0);
        renderAgain = () => setTick((n) => n + 1);
        return <AppServices />;
      }
      await renderWithProviders(<Harness />);
      await flush();
      lastListener(Notifications.addNotificationResponseReceivedListener)(response('n2') as never);
      expect(handleNotificationResponse).not.toHaveBeenCalled();
      mockNavigationKey = 'root';
      await act(async () => renderAgain());
      await flush();
      expect(jest.mocked(handleNotificationResponse).mock.calls.map((c) => c[0].notification)).toEqual([
        response('n1').notification,
        response('n2').notification,
      ]);
    });

    it('opens the ongoing notification again on a second tap (review M1)', async () => {
      await renderWithProviders(<AppServices />);
      await flush();
      const listener = lastListener(Notifications.addNotificationResponseReceivedListener);
      listener(response('ovp-ongoing-alert') as never);
      listener(response('ovp-ongoing-alert') as never);
      expect(handleNotificationResponse).toHaveBeenCalledTimes(2);
    });

    it('survives a platform without a last-response record', async () => {
      jest.mocked(Notifications.getLastNotificationResponse).mockImplementationOnce(() => {
        throw new Error('unavailable');
      });
      await renderWithProviders(<AppServices />);
      await flush();
      lastListener(Notifications.addNotificationResponseReceivedListener)(response('n1') as never);
      expect(handleNotificationResponse).toHaveBeenCalledTimes(1);
    });
  });

  it('refreshes the widgets when the app returns to the foreground', async () => {
    await renderWithProviders(<AppServices />);
    await flush();
    jest.mocked(refreshWidgets).mockClear();
    foreground('background');
    expect(refreshWidgets).not.toHaveBeenCalled();
    foreground('active');
    expect(refreshWidgets).toHaveBeenCalledTimes(1);
  });

  describe('pushes received in the foreground', () => {
    afterEach(() => {
      jest.useRealTimers();
    });

    it('refreshes what the pushes concern once per window, never the whole hub (review I1)', async () => {
      const invalidate = jest.spyOn(queryClient, 'invalidateQueries');
      await renderWithProviders(<AppServices />);
      await flush();
      jest.useFakeTimers();
      jest.mocked(refreshWidgets).mockClear();
      const onReceived = lastListener(Notifications.addNotificationReceivedListener);
      for (let i = 0; i < 10; i++) onReceived(response(`n${i}`).notification as never);
      expect(invalidate).not.toHaveBeenCalled();
      expect(refreshWidgets).not.toHaveBeenCalled();
      await act(async () => {
        await jest.advanceTimersByTimeAsync(PUSH_REFRESH_WINDOW_MS);
      });
      const keysAsked = invalidate.mock.calls.map((c) => c[0]?.queryKey);
      expect(keysAsked).toEqual([
        ['hub', 'h1', 'alerts', 'firing'],
        ['hub', 'h1', 'alert', 9],
        ['hub', 'h1', 'overview'],
        ['hub', 'h1', 'attention'],
      ]);
      for (const call of invalidate.mock.calls) expect(call[1]).toEqual({ cancelRefetch: false });
      expect(refreshWidgets).toHaveBeenCalledTimes(1);
      invalidate.mockRestore();
    });

    it('catches a failing refresh and drops a pending one when it unmounts', async () => {
      const unhandled = jest.fn();
      process.on('unhandledRejection', unhandled);
      const invalidate = jest.spyOn(queryClient, 'invalidateQueries').mockRejectedValue(new Error('cache'));
      try {
        const { unmount } = await renderWithProviders(<AppServices />);
        await flush();
        jest.useFakeTimers();
        const onReceived = lastListener(Notifications.addNotificationReceivedListener);
        onReceived(response('n1').notification as never);
        await act(async () => {
          await jest.advanceTimersByTimeAsync(PUSH_REFRESH_WINDOW_MS);
        });
        expect(invalidate).toHaveBeenCalled();
        invalidate.mockClear();
        onReceived(response('n2').notification as never);
        await unmount();
        await jest.advanceTimersByTimeAsync(PUSH_REFRESH_WINDOW_MS);
        expect(invalidate).not.toHaveBeenCalled();
        jest.useRealTimers();
        await new Promise((resolve) => setImmediate(resolve));
        expect(unhandled).not.toHaveBeenCalled();
      } finally {
        process.off('unhandledRejection', unhandled);
        invalidate.mockRestore();
      }
    });

    it('ignores the app own ongoing notification and pushes from hubs not in the app', async () => {
      const invalidate = jest.spyOn(queryClient, 'invalidateQueries');
      await renderWithProviders(<AppServices />);
      await flush();
      jest.mocked(refreshWidgets).mockClear();
      const onReceived = lastListener(Notifications.addNotificationReceivedListener);
      // Redrawing the ongoing notification would arrive here again: a loop.
      const ongoing = {
        request: { content: { data: { hub: INSTANCE, alert_id: '9', event: 'ongoing' } }, trigger: null },
      };
      jest.useFakeTimers();
      onReceived(ongoing as never);
      onReceived(response('n4', { hub: 'c'.repeat(32), alert_id: '1' }).notification as never);
      await act(async () => {
        await jest.advanceTimersByTimeAsync(PUSH_REFRESH_WINDOW_MS);
      });
      expect(invalidate).not.toHaveBeenCalled();
      expect(refreshWidgets).not.toHaveBeenCalled();
      invalidate.mockRestore();
    });
  });

  describe('push token changes', () => {
    it('ignores the echo of the token it just read and registers a new one', async () => {
      await renderWithProviders(<AppServices />);
      await flush();
      const onToken = lastListener(Notifications.addPushTokenListener);
      jest.mocked(refreshPushRegistration).mockClear();
      onToken({ type: 'android', data: 'token-1' });
      onToken({ type: 'android', data: 'token-1' });
      expect(refreshPushRegistration).not.toHaveBeenCalled();
      onToken({ type: 'android', data: 'token-2' });
      expect(refreshPushRegistration).toHaveBeenCalledTimes(1);
    });

    it('sends a new token again on a later foreground when it did not get through (review M2)', async () => {
      usePrefs.setState({ pushEnabled: true });
      let clock = 5_000_000;
      const now = jest.spyOn(Date, 'now').mockImplementation(() => clock);
      try {
        await renderWithProviders(<AppServices />);
        await flush();
        const onToken = lastListener(Notifications.addPushTokenListener);
        onToken({ type: 'android', data: 'token-1' });
        jest.mocked(refreshPushRegistration).mockClear();
        jest.mocked(refreshPushRegistration).mockRejectedValueOnce(new Error('offline'));
        onToken({ type: 'android', data: 'token-2' });
        await flush();
        expect(refreshPushRegistration).toHaveBeenCalledTimes(1);
        // The echo of token-2 changes nothing; a foreground a minute later retries.
        onToken({ type: 'android', data: 'token-2' });
        foreground('active');
        expect(refreshPushRegistration).toHaveBeenCalledTimes(1);
        clock += PUSH_ROTATION_RETRY_MIN_MS;
        foreground('active');
        expect(refreshPushRegistration).toHaveBeenCalledTimes(2);
        await flush();
        // That one got through: later foregrounds send nothing more.
        clock += PUSH_ROTATION_RETRY_MIN_MS;
        foreground('active');
        expect(refreshPushRegistration).toHaveBeenCalledTimes(2);
      } finally {
        now.mockRestore();
      }
    });
  });
});
