import Constants from 'expo-constants';
import * as Device from 'expo-device';
import { Platform } from 'react-native';

import type { MobileDeviceInfo, MobilePlatform } from '@/api/mobileAuth';
import { stripHidden } from '@/format/text';

const MAX_NAME_CHARS = 64;

// The hub also drops control and format (bidi) characters from names and
// refuses a name that is empty afterwards, so they must not count as text.
function clean(name: string | null | undefined): string {
  return stripHidden(name ?? '');
}

/**
 * The name shown in the web panel's device list, e.g. "iPhone 17". Never
 * empty (the hub refuses an empty name) and at most 64 code points.
 */
export function pickDeviceName(
  modelName: string | null | undefined,
  deviceName: string | null | undefined,
  platform: MobilePlatform,
): string {
  const name = clean(modelName) || clean(deviceName) || (platform === 'ios' ? 'iPhone' : 'Android');
  return Array.from(name).slice(0, MAX_NAME_CHARS).join('').trim();
}

export function currentPlatform(): MobilePlatform {
  return Platform.OS === 'ios' ? 'ios' : 'android';
}

export function deviceInfo(): MobileDeviceInfo {
  const platform = currentPlatform();
  return {
    name: pickDeviceName(Device.modelName, Device.deviceName, platform),
    platform,
    app_version: Constants.expoConfig?.version ?? '0.0.0',
  };
}
