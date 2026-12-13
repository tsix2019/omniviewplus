import type { ConfigContext, ExpoConfig } from 'expo/config';

const APP_ID = 'com.tsix2019.omniviewplus';
const INSTALL_PERMISSION = 'android.permission.REQUEST_INSTALL_PACKAGES';
// expo-screen-capture (P4-p) declares these for its screenshot listener, which
// the app does not use; it only sets FLAG_SECURE. DETECT_SCREEN_CAPTURE stays:
// the module registers its Android 14 callback with it.
const UNUSED_MEDIA_PERMISSIONS = ['android.permission.READ_EXTERNAL_STORAGE', 'android.permission.READ_MEDIA_IMAGES'];

type Channel = 'direct' | 'store';

// OVP_CHANNEL selects the build channel. It is baked into the build
// (extra.channel) and cannot change at run time.
export function resolveChannel(raw: string | undefined): Channel {
  if (raw === undefined || raw === '' || raw === 'direct') return 'direct';
  if (raw === 'store') return 'store';
  throw new Error(`OVP_CHANNEL must be "direct" or "store", got "${raw}"`);
}

export default ({ config }: ConfigContext): ExpoConfig => {
  const channel = resolveChannel(process.env.OVP_CHANNEL);
  return {
    ...config,
    name: 'OmniViewPlus',
    slug: 'omniviewplus',
    version: process.env.OVP_VERSION ?? '0.0.0',
    scheme: 'ovp',
    orientation: 'default',
    userInterfaceStyle: 'automatic',
    platforms: ['ios', 'android'],
    ios: {
      bundleIdentifier: APP_ID,
      supportsTablet: true,
      infoPlist: {
        // Self-hosted hubs are often reached over plain http on a LAN. The app
        // warns and asks for confirmation before using such an address.
        NSAppTransportSecurity: { NSAllowsArbitraryLoads: true },
        ITSAppUsesNonExemptEncryption: false,
      },
    },
    android: {
      package: APP_ID,
      // Only the direct channel can install a downloaded APK. The store
      // channel also blocks the permission so no library can merge it in.
      permissions: channel === 'direct' ? [INSTALL_PERMISSION] : [],
      blockedPermissions: [...(channel === 'store' ? [INSTALL_PERMISSION] : []), ...UNUSED_MEDIA_PERMISSIONS],
      // The query cache (phase 4 plan 3) is plain AsyncStorage on disk. Keep it,
      // and the hub list, out of Android auto backup (p4-03 preflight C3).
      // Android 12+ device transfer ignores this; plugins/withAndroidDataRules.js covers it.
      allowBackup: false,
    },
    // Translated Info.plist strings (iOS only). InfoPlist.strings does not
    // expand $(PRODUCT_NAME), so these files spell out the app name.
    locales: { en: './locales/en.json', 'zh-Hans': './locales/zh-Hans.json' },
    plugins: [
      'expo-router',
      // The app installs its own Android backup and device-transfer rules
      // (./plugins/withAndroidDataRules.js), which keep secure-store's exclusion.
      ['expo-secure-store', { configureAndroidBackup: false }],
      [
        'expo-camera',
        {
          cameraPermission: 'Allow $(PRODUCT_NAME) to use the camera to scan the pairing QR code.',
          recordAudioAndroid: false,
        },
      ],
      ['expo-localization', { supportedLocales: { ios: ['en', 'zh-Hans'], android: ['en', 'zh-CN'] } }],
      ['expo-build-properties', { android: { usesCleartextTraffic: true } }],
      // Overrides the default Face ID text that expo-secure-store adds.
      ['expo-local-authentication', { faceIDPermission: 'Allow $(PRODUCT_NAME) to use Face ID to unlock the app.' }],
      // Keeps AsyncStorage (hub list, preferences, query cache) and secure-store
      // data out of Android cloud backup and device-to-device transfer.
      './plugins/withAndroidDataRules',
    ],
    extra: { channel },
  };
};
