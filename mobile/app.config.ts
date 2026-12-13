import type { ConfigContext, ExpoConfig } from 'expo/config';

const APP_ID = 'com.tsix2019.omniviewplus';
const INSTALL_PERMISSION = 'android.permission.REQUEST_INSTALL_PACKAGES';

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
      blockedPermissions: channel === 'store' ? [INSTALL_PERMISSION] : [],
    },
    plugins: [
      'expo-router',
      'expo-secure-store',
      [
        'expo-camera',
        {
          cameraPermission: 'Allow $(PRODUCT_NAME) to use the camera to scan the pairing QR code.',
          recordAudioAndroid: false,
        },
      ],
      ['expo-localization', { supportedLocales: { ios: ['en', 'zh-Hans'], android: ['en', 'zh-CN'] } }],
      ['expo-build-properties', { android: { usesCleartextTraffic: true } }],
    ],
    extra: { channel },
  };
};
