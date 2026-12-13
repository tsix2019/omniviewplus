import * as Notifications from 'expo-notifications';

import { getNativePushToken, toNativePushToken } from '../nativeToken';

describe('toNativePushToken', () => {
  it('takes the APNs device token as lowercase hex', () => {
    expect(toNativePushToken({ type: 'ios', data: 'AB'.repeat(32) }, 'sandbox')).toEqual({
      provider: 'apns',
      token: 'ab'.repeat(32),
      env: 'sandbox',
    });
  });

  it('takes the FCM registration token as is', () => {
    expect(toNativePushToken({ type: 'android', data: 'fcm:token_1-x' }, '')).toEqual({
      provider: 'fcm',
      token: 'fcm:token_1-x',
      env: '',
    });
  });

  it('accepts exactly what the hub accepts (hub/mobile/routes_devices.go)', () => {
    expect(toNativePushToken({ type: 'ios', data: 'a'.repeat(200) }, 'production').token).toHaveLength(200);
    expect(toNativePushToken({ type: 'android', data: 'x'.repeat(4096) }, '').token).toHaveLength(4096);
    expect(() => toNativePushToken({ type: 'ios', data: 'a'.repeat(31) }, 'production')).toThrow('not a native');
    expect(() => toNativePushToken({ type: 'ios', data: 'a'.repeat(201) }, 'production')).toThrow('not a native');
    expect(() => toNativePushToken({ type: 'android', data: 'x'.repeat(4097) }, '')).toThrow('not a native');
    // Printable ASCII only, like the hub's ^[!-~]+$.
    expect(() => toNativePushToken({ type: 'android', data: 'tökén' }, '')).toThrow('not a native');
    expect(() => toNativePushToken({ type: 'android', data: '' }, '')).toThrow('not a native');
  });

  it('never reports an Expo push token or a malformed token', () => {
    expect(() => toNativePushToken({ type: 'android', data: 'ExponentPushToken[abc]' }, '')).toThrow('not a native');
    expect(() => toNativePushToken({ type: 'ios', data: 'not-hex' }, 'production')).toThrow('not a native');
    expect(() => toNativePushToken({ type: 'android', data: 'has space' }, '')).toThrow('not a native');
    expect(() => toNativePushToken({ type: 'web', data: 'x' }, '')).toThrow('not a native');
    expect(() => toNativePushToken({ type: 'android', data: 42 }, '')).toThrow('not a native');
  });

  it('keeps the token out of the error message', () => {
    const secret = 'ExponentPushToken[secret-value]';
    expect(() => toNativePushToken({ type: 'android', data: secret }, '')).toThrow(
      expect.objectContaining({ message: expect.not.stringContaining('secret') }),
    );
  });
});

describe('getNativePushToken', () => {
  it('asks expo-notifications for the device token', async () => {
    await expect(getNativePushToken('production')).resolves.toEqual({
      provider: 'apns',
      token: 'ab'.repeat(32),
      env: 'production',
    });
    expect(Notifications.getDevicePushTokenAsync).toHaveBeenCalledTimes(1);
  });
});
