import * as Notifications from 'expo-notifications';

import type { ApnsEnv } from './capability';

/**
 * The phone's native push token. It is sent only to the hubs (PUT
 * /api/v1/mobile/push) and is never logged, persisted or put in a query key.
 */
export interface NativePushToken {
  provider: 'apns' | 'fcm';
  token: string;
  env: ApnsEnv;
}

// The same rules as the hub (hub/mobile/routes_devices.go).
const APNS_TOKEN = /^[0-9a-fA-F]{32,200}$/;
const FCM_TOKEN = /^[!-~]{1,4096}$/;

/** The hub accepts native tokens only; an Expo push token must never be reported. */
export function toNativePushToken(raw: { type: string; data: unknown }, apnsEnv: ApnsEnv): NativePushToken {
  const data = typeof raw.data === 'string' ? raw.data : '';
  if (raw.type === 'ios' && APNS_TOKEN.test(data)) {
    return { provider: 'apns', token: data.toLowerCase(), env: apnsEnv === '' ? 'production' : apnsEnv };
  }
  if (raw.type === 'android' && FCM_TOKEN.test(data) && !data.startsWith('ExponentPushToken')) {
    return { provider: 'fcm', token: data, env: '' };
  }
  // Names the platform only: the value itself must not reach an error report.
  throw new Error(`push: not a native ${raw.type === 'ios' ? 'ios' : raw.type === 'android' ? 'android' : 'unknown'} push token`);
}

export async function getNativePushToken(apnsEnv: ApnsEnv): Promise<NativePushToken> {
  const raw = await Notifications.getDevicePushTokenAsync();
  return toNativePushToken(raw, apnsEnv);
}
