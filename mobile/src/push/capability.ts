import * as Application from 'expo-application';
import Constants from 'expo-constants';
import { Platform } from 'react-native';

import { features } from '@/config/features';

export type PushCapability = 'ok' | 'disabled' | 'noFcm' | 'noApns';
export type ApnsEnv = '' | 'production' | 'sandbox';
type ApsEnvironment = 'development' | 'production' | null;

export interface CapabilityInput {
  os: string;
  featureEnabled: boolean;
  /** extra.fcm: the Android build was made with a google-services.json. */
  fcmConfigured: boolean;
  /**
   * extra.iosPush: the iOS build was made with OVP_IOS_PUSH=1 and so declares
   * aps-environment (P4-r). Without it the app has no push entitlement,
   * whatever profile it is later signed with.
   */
  iosPushBuild: boolean;
  /** aps-environment of the embedded provisioning profile; null when there is none (simulator, free signing). */
  apsEnvironment: ApsEnvironment;
}

export function pushCapability(input: CapabilityInput): PushCapability {
  if (!input.featureEnabled) return 'disabled';
  if (input.os === 'android') return input.fcmConfigured ? 'ok' : 'noFcm';
  if (input.os === 'ios') return input.iosPushBuild && input.apsEnvironment ? 'ok' : 'noApns';
  return 'disabled';
}

export function apnsEnvFor(aps: ApsEnvironment): ApnsEnv {
  if (aps === 'development') return 'sandbox';
  if (aps === 'production') return 'production';
  return '';
}

export interface PushEnvironment {
  capability: PushCapability;
  apnsEnv: ApnsEnv;
}

function buildFlag(name: 'fcm' | 'iosPush'): boolean {
  const extra: unknown = Constants.expoConfig?.extra;
  return typeof extra === 'object' && extra !== null && (extra as Record<string, unknown>)[name] === true;
}

/** Whether this build on this phone can receive native pushes. Never rejects. */
export async function detectPushEnvironment(os: string = Platform.OS): Promise<PushEnvironment> {
  const iosPushBuild = buildFlag('iosPush');
  let aps: ApsEnvironment = null;
  // Without the entitlement there is nothing to read (P4-r).
  if (os === 'ios' && iosPushBuild) {
    try {
      const value = await Application.getIosPushNotificationServiceEnvironmentAsync();
      aps = value === 'development' || value === 'production' ? value : null;
    } catch {
      aps = null;
    }
  }
  const capability = pushCapability({
    os,
    featureEnabled: features.push,
    fcmConfigured: buildFlag('fcm'),
    iosPushBuild,
    apsEnvironment: aps,
  });
  return { capability, apnsEnv: capability === 'ok' ? apnsEnvFor(aps) : '' };
}
