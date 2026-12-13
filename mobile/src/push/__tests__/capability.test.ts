import * as Application from 'expo-application';
import Constants from 'expo-constants';

import { apnsEnvFor, detectPushEnvironment, pushCapability } from '../capability';

type Extra = Record<string, unknown>;
const extra = Constants.expoConfig!.extra as Extra;
const original = { ...extra };

afterEach(() => {
  Object.assign(extra, original);
});

describe('pushCapability', () => {
  const base = { featureEnabled: true, fcmConfigured: true, iosPushBuild: true, apsEnvironment: 'production' as const };

  it('needs FCM on Android and an aps-environment on iOS', () => {
    expect(pushCapability({ ...base, os: 'android' })).toBe('ok');
    expect(pushCapability({ ...base, os: 'android', fcmConfigured: false })).toBe('noFcm');
    expect(pushCapability({ ...base, os: 'ios' })).toBe('ok');
    expect(pushCapability({ ...base, os: 'ios', apsEnvironment: null })).toBe('noApns');
  });

  it('treats an iOS build without OVP_IOS_PUSH as unable to receive pushes (P4-r)', () => {
    expect(pushCapability({ ...base, os: 'ios', iosPushBuild: false })).toBe('noApns');
    // A free-signing profile never carries the entitlement either.
    expect(pushCapability({ ...base, os: 'ios', iosPushBuild: false, apsEnvironment: null })).toBe('noApns');
  });

  it('is disabled when the feature table says so or on other platforms', () => {
    expect(pushCapability({ ...base, os: 'ios', featureEnabled: false })).toBe('disabled');
    expect(pushCapability({ ...base, os: 'web' })).toBe('disabled');
  });
});

describe('apnsEnvFor', () => {
  it('maps the entitlement to the hub field', () => {
    expect(apnsEnvFor('development')).toBe('sandbox');
    expect(apnsEnvFor('production')).toBe('production');
    expect(apnsEnvFor(null)).toBe('');
  });
});

describe('detectPushEnvironment', () => {
  it('reads the provisioning profile on an iOS push build', async () => {
    extra.iosPush = true;
    await expect(detectPushEnvironment('ios')).resolves.toEqual({ capability: 'ok', apnsEnv: 'production' });
    jest.mocked(Application.getIosPushNotificationServiceEnvironmentAsync).mockResolvedValueOnce('development');
    await expect(detectPushEnvironment('ios')).resolves.toEqual({ capability: 'ok', apnsEnv: 'sandbox' });
    jest.mocked(Application.getIosPushNotificationServiceEnvironmentAsync).mockResolvedValueOnce(null);
    await expect(detectPushEnvironment('ios')).resolves.toEqual({ capability: 'noApns', apnsEnv: '' });
  });

  it('does not crash when the profile cannot be read', async () => {
    extra.iosPush = true;
    jest
      .mocked(Application.getIosPushNotificationServiceEnvironmentAsync)
      .mockRejectedValueOnce(new Error('no embedded.mobileprovision'));
    await expect(detectPushEnvironment('ios')).resolves.toEqual({ capability: 'noApns', apnsEnv: '' });
  });

  it('skips the profile on an iOS build without push entitlements (the default, P4-r)', async () => {
    jest.mocked(Application.getIosPushNotificationServiceEnvironmentAsync).mockClear();
    // The test double of expo-constants has iosPush: false, like a build without OVP_IOS_PUSH=1.
    await expect(detectPushEnvironment('ios')).resolves.toEqual({ capability: 'noApns', apnsEnv: '' });
    expect(Application.getIosPushNotificationServiceEnvironmentAsync).not.toHaveBeenCalled();
  });

  it('uses the build flag on Android without touching the iOS API', async () => {
    jest.mocked(Application.getIosPushNotificationServiceEnvironmentAsync).mockClear();
    // The test double of expo-constants has fcm: false, i.e. a build without Firebase.
    await expect(detectPushEnvironment('android')).resolves.toEqual({ capability: 'noFcm', apnsEnv: '' });
    extra.fcm = true;
    await expect(detectPushEnvironment('android')).resolves.toEqual({ capability: 'ok', apnsEnv: '' });
    expect(Application.getIosPushNotificationServiceEnvironmentAsync).not.toHaveBeenCalled();
  });

  it('only accepts the literal true as a build flag', async () => {
    extra.fcm = 'true';
    await expect(detectPushEnvironment('android')).resolves.toEqual({ capability: 'noFcm', apnsEnv: '' });
  });
});
