import type { ConfigContext, ExpoConfig } from 'expo/config';

const APP_ID = 'com.tsix2019.omniviewplus';

export default ({ config }: ConfigContext): ExpoConfig => ({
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
  extra: {},
});
