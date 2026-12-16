import { existsSync } from 'node:fs';
import { resolve } from 'node:path';

import type { ConfigContext, ExpoConfig } from 'expo/config';

const APP_ID = 'com.tsix2019.omniviewplus';
const INSTALL_PERMISSION = 'android.permission.REQUEST_INSTALL_PACKAGES';
// expo-screen-capture (P4-p) declares these for its screenshot listener, which
// the app does not use; it only sets FLAG_SECURE. DETECT_SCREEN_CAPTURE stays:
// the module registers its Android 14 callback with it.
const UNUSED_MEDIA_PERMISSIONS = ['android.permission.READ_EXTERNAL_STORAGE', 'android.permission.READ_MEDIA_IMAGES'];
// expo-file-system declares this (Android 12 and lower) for shared storage.
// The app only downloads into its own cache directory, which needs no permission.
const UNUSED_STORAGE_PERMISSIONS = ['android.permission.WRITE_EXTERNAL_STORAGE'];
// Decision P4-r: the Expo template's SYSTEM_ALERT_WINDOW ("display over other
// apps") and the advertising id, which a Play-services library could merge in.
// The app uses neither, in release or in development builds.
const UNUSED_SPECIAL_PERMISSIONS = ['android.permission.SYSTEM_ALERT_WINDOW', 'com.google.android.gms.permission.AD_ID'];
const TIME_SENSITIVE = 'com.apple.developer.usernotifications.time-sensitive';
// Self-hosted hubs are often reached over plain http on a LAN. The app warns
// and asks for confirmation before using such an address. The same value goes
// to the manifest (expo-build-properties) and to the network security config
// (P4-t), which Android 7+ follows instead of the manifest flag.
const USES_CLEARTEXT_TRAFFIC = true;

type Channel = 'direct' | 'store';

// OVP_CHANNEL selects the build channel. It is baked into the build
// (extra.channel) and cannot change at run time.
export function resolveChannel(raw: string | undefined): Channel {
  if (raw === undefined || raw === '' || raw === 'direct') return 'direct';
  if (raw === 'store') return 'store';
  throw new Error(`OVP_CHANNEL must be "direct" or "store", got "${raw}"`);
}

// Android versionCode = major*10000 + minor*100 + patch (at least 1), so
// 0.6.0 is 600. iOS uses the same number as its build number.
export function versionCodeFor(version: string): number {
  const match = /^(\d+)\.(\d+)\.(\d+)(?:[-+].*)?$/.exec(version);
  if (!match) throw new Error(`OVP_VERSION must look like 1.2.3, got "${version}"`);
  const [major, minor, patch] = [Number(match[1]), Number(match[2]), Number(match[3])];
  if (minor > 99 || patch > 99) {
    throw new Error(`OVP_VERSION ${version}: minor and patch must be below 100 to fit the versionCode`);
  }
  return Math.max(major * 10000 + minor * 100 + patch, 1);
}

// FCM is compiled in only when a google-services.json is available. Without
// it the Android app has no native push and hides the push settings. A
// relative OVP_GOOGLE_SERVICES_FILE is taken from the project directory, as
// Expo does for android.googleServicesFile.
export function googleServicesFile(
  env: Record<string, string | undefined> = process.env,
  projectDir: string = __dirname,
): string | null {
  const explicit = env.OVP_GOOGLE_SERVICES_FILE;
  if (explicit) {
    const path = resolve(projectDir, explicit);
    if (!existsSync(path)) throw new Error(`OVP_GOOGLE_SERVICES_FILE points to a missing file: ${explicit}`);
    return path;
  }
  const fallback = resolve(projectDir, 'google-services.json');
  return existsSync(fallback) ? fallback : null;
}

// iOS builds default to what a free Apple "Personal Team" can sign: no push
// (aps-environment) and no time-sensitive entitlement. The published unsigned
// IPA is built this way (P4-b), and a build that forgets a flag stays safe
// (P4-r). OVP_IOS_PUSH=1 adds both, for a paid developer team. Anything other
// than "1", "0" or empty is a typo and fails.
function resolveIosPush(raw: string | undefined): boolean {
  if (raw === undefined || raw === '' || raw === '0') return false;
  if (raw === '1') return true;
  throw new Error(`OVP_IOS_PUSH must be "1", "0" or empty, got "${raw}"`);
}

// The APNs environment written into aps-environment (used only with OVP_IOS_PUSH=1).
function resolveApsMode(raw: string | undefined): 'development' | 'production' {
  if (raw === undefined || raw === '' || raw === 'development') return 'development';
  if (raw === 'production') return 'production';
  throw new Error(`OVP_APS_ENV must be "development" or "production", got "${raw}"`);
}

export const WIDGET_NAMES = ['OvpStatus', 'OvpDevices', 'OvpAlert'] as const;

const WIDGET_FILES: Record<
  (typeof WIDGET_NAMES)[number],
  { file: string; displayName: string; description: string; cells: number }
> = {
  OvpStatus: {
    file: 'StatusWidget',
    displayName: 'OmniViewPlus status',
    description: 'Devices online and offline, and firing alerts.',
    cells: 2,
  },
  OvpDevices: {
    file: 'DevicesWidget',
    displayName: 'OmniViewPlus devices',
    description: 'CPU, memory and disk of the devices you choose.',
    cells: 4,
  },
  OvpAlert: {
    file: 'AlertWidget',
    displayName: 'OmniViewPlus alerts',
    description: 'The most severe firing alert.',
    cells: 2,
  },
};

const widgets = WIDGET_NAMES.map((name) => {
  const w = WIDGET_FILES[name];
  return {
    name,
    displayName: w.displayName,
    description: w.description,
    ios: {
      supportedFamilies: ['systemSmall', 'systemMedium'],
      initialLayout: `src/widgets/ios/${w.file}.tsx`,
    },
    android: {
      targetCellWidth: w.cells,
      targetCellHeight: 2,
      initialLayout: `src/widgets/android/${w.file}.tsx`,
    },
  };
});

export default ({ config }: ConfigContext): ExpoConfig => {
  const channel = resolveChannel(process.env.OVP_CHANNEL);
  const version = process.env.OVP_VERSION ?? '0.0.0';
  const buildNumber = versionCodeFor(version);
  const googleServices = googleServicesFile();
  const iosPush = resolveIosPush(process.env.OVP_IOS_PUSH);
  const apsMode = resolveApsMode(process.env.OVP_APS_ENV);
  return {
    ...config,
    name: 'OmniViewPlus',
    slug: 'omniviewplus',
    version,
    scheme: 'ovp',
    orientation: 'default',
    userInterfaceStyle: 'automatic',
    platforms: ['ios', 'android'],
    ios: {
      bundleIdentifier: APP_ID,
      buildNumber: String(buildNumber),
      supportsTablet: true,
      // Critical alerts use time-sensitive notifications, not Critical Alerts.
      entitlements: iosPush ? { [TIME_SENSITIVE]: true } : {},
      infoPlist: {
        // Self-hosted hubs are often reached over plain http on a LAN. The app
        // warns and asks for confirmation before using such an address.
        NSAppTransportSecurity: { NSAllowsArbitraryLoads: true },
        ITSAppUsesNonExemptEncryption: false,
      },
    },
    android: {
      package: APP_ID,
      versionCode: buildNumber,
      ...(googleServices ? { googleServicesFile: googleServices } : {}),
      // Only the direct channel can install a downloaded APK. The store
      // channel also blocks the permission so no library can merge it in.
      permissions: channel === 'direct' ? [INSTALL_PERMISSION] : [],
      blockedPermissions: [
        ...(channel === 'store' ? [INSTALL_PERMISSION] : []),
        ...UNUSED_MEDIA_PERMISSIONS,
        ...UNUSED_STORAGE_PERMISSIONS,
        ...UNUSED_SPECIAL_PERMISSIONS,
      ],
      // The query cache (phase 4 plan 3) is plain AsyncStorage on disk. Keep it,
      // and the hub list, out of Android auto backup (p4-03 preflight C3).
      // Android 12+ device transfer ignores this; plugins/withAndroidDataRules.js covers it.
      allowBackup: false,
    },
    // Translated Info.plist strings (iOS only). InfoPlist.strings does not
    // expand $(PRODUCT_NAME), so these files spell out the app name.
    locales: {
      en: './locales/en.json',
      'zh-Hans': './locales/zh-Hans.json',
      // Generated from zh-Hans.json with OpenCC, like src/i18n/zh-TW.json.
      'zh-Hant': './locales/zh-Hant.json',
      // Machine-drafted, like src/i18n/ja.json.
      ja: './locales/ja.json',
    },
    plugins: [
      'expo-router',
      // The app installs its own Android backup and device-transfer rules
      // (./plugins/withAndroidDataRules.js), which keep secure-store's exclusion.
      ['expo-secure-store', { configureAndroidBackup: false }],
      [
        'expo-camera',
        {
          cameraPermission: 'Allow $(PRODUCT_NAME) to use the camera to scan the pairing QR code.',
          // The app never records audio: no RECORD_AUDIO on Android and no
          // NSMicrophoneUsageDescription on iOS (review M1; check:manifest).
          microphonePermission: false,
          recordAudioAndroid: false,
        },
      ],
      [
        'expo-localization',
        { supportedLocales: { ios: ['en', 'zh-Hans', 'zh-Hant', 'ja'], android: ['en', 'zh-CN', 'zh-TW', 'ja'] } },
      ],
      ['expo-build-properties', { android: { usesCleartextTraffic: USES_CLEARTEXT_TRAFFIC } }],
      // Overrides the default Face ID text that expo-secure-store adds.
      ['expo-local-authentication', { faceIDPermission: 'Allow $(PRODUCT_NAME) to use Face ID to unlock the app.' }],
      // Keeps AsyncStorage (hub list, preferences, query cache) and secure-store
      // data out of Android cloud backup and device-to-device transfer.
      './plugins/withAndroidDataRules',
      [
        'expo-notifications',
        {
          color: '#2563EB',
          // Must match the channel ids the relay puts into FCM messages.
          defaultChannel: 'ovp_alerts',
          // false leaves aps-environment out (the default, P4-b / P4-r).
          enableRemoteNotifications: iosPush,
          mode: apsMode,
        },
      ],
      [
        'expo-widgets',
        {
          groupIdentifier: `group.${APP_ID}`,
          enableAndroid: true,
          // Live Activities are started by the app itself; the relay sends no
          // liveactivity pushes, so the widget extension needs no aps-environment.
          enablePushNotifications: false,
          widgets,
        },
      ],
      'expo-background-task',
      // Unsigned, own-keystore or debug-key release builds; see the plugin.
      './plugins/withReleaseSigning',
      // P4-t: trust the CA certificates the user installed (Android 7+ trusts
      // only the system store unless the app opts in). Cleartext is unchanged.
      ['./plugins/withAndroidNetworkSecurity', { cleartextTrafficPermitted: USES_CLEARTEXT_TRAFFIC }],
      // P4-u: Firebase Messaging registers only when the user turns push on.
      './plugins/withFcmAutoInitOff',
    ],
    extra: { channel, fcm: googleServices !== null, iosPush },
  };
};
