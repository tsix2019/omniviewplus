// Decision P4-u: the Android build turns off Firebase Messaging auto-init
// (plugins/withFcmAutoInitOff.js), so FCM registers only when something asks
// for a token. expo-notifications' getDevicePushTokenAsync is that explicit
// request: on Android it calls FirebaseMessaging.getInstance().getToken()
// (PushTokenModule.kt, expo-notifications 58.1.11), which creates the
// registration whatever the auto-init flag says. These tests pin down that
// the app asks for the token only once the user has turned push on.
import * as Notifications from 'expo-notifications';

import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';

import {
  changePushPreferences,
  defaultPushDeps,
  disablePush,
  enablePush,
  notePushSession,
  refreshPushAvailability,
  refreshPushRegistration,
  type PushDeps,
} from '../register';
import { usePushStatus } from '../store';

const getToken = Notifications.getDevicePushTokenAsync as jest.MockedFunction<
  typeof Notifications.getDevicePushTokenAsync
>;

// An Android build made with google-services.json, a hub with a relay. Only
// the token read is the real one (getNativePushToken), down to the mocked
// expo-notifications call.
function androidDeps(): PushDeps & { sync: jest.Mock } {
  return {
    ...defaultPushDeps,
    ready: jest.fn(async () => undefined),
    detect: jest.fn(async () => ({ capability: 'ok' as const, apnsEnv: '' as const })),
    offered: jest.fn(() => true),
    channels: jest.fn(async () => undefined),
    unobscured: jest.fn(async () => undefined),
    permission: jest.fn(async () => true),
    sync: jest.fn(async () => undefined),
  };
}

beforeEach(async () => {
  await resetStores();
  usePushStatus.setState({ hubs: {} });
  getToken.mockResolvedValue({ type: 'android', data: 'fcm-registration-token' });
});

describe('FCM registration (P4-u)', () => {
  it('never asks for a push token while push is off', async () => {
    const d = androidDeps();
    expect(usePrefs.getState().pushEnabled).toBe(false);
    await refreshPushRegistration(d);
    await refreshPushAvailability(d);
    await notePushSession('hub-1', true, d);
    await changePushPreferences({ minSeverity: 'critical' }, d);
    expect(getToken).not.toHaveBeenCalled();
    // Unregistrations carry no token.
    for (const call of d.sync.mock.calls) expect(call[0]).toBeNull();
  });

  it('asks for the token explicitly when the user turns push on, and registers it', async () => {
    const d = androidDeps();
    await expect(enablePush(d)).resolves.toBe('enabled');
    expect(getToken).toHaveBeenCalledTimes(1);
    expect(d.sync).toHaveBeenCalledWith({ provider: 'fcm', token: 'fcm-registration-token', env: '' });
  });

  it('does not ask for a token when the build or the hubs cannot use push', async () => {
    const noFcm = { ...androidDeps(), detect: jest.fn(async () => ({ capability: 'noFcm' as const, apnsEnv: '' as const })) };
    await expect(enablePush(noFcm)).resolves.toBe('unsupported');
    const noRelay = { ...androidDeps(), offered: jest.fn(() => false) };
    await expect(enablePush(noRelay)).resolves.toBe('unavailable');
    const denied = { ...androidDeps(), permission: jest.fn(async () => false) };
    await expect(enablePush(denied)).resolves.toBe('denied');
    expect(getToken).not.toHaveBeenCalled();
  });

  it('stops asking once the user turns push off again', async () => {
    const d = androidDeps();
    await enablePush(d);
    await disablePush(d);
    getToken.mockClear();
    await refreshPushRegistration(d);
    await refreshPushAvailability(d);
    expect(getToken).not.toHaveBeenCalled();
  });
});
