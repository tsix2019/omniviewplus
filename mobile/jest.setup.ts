// Test doubles for every native module the app uses. Tests rely on these
// shapes; change them only together with the tests that use them.

jest.mock('@react-native-async-storage/async-storage', () =>
  require('@react-native-async-storage/async-storage/jest/async-storage-mock'),
);

jest.mock('expo-secure-store', () => {
  const mem = new Map<string, string>();
  return {
    AFTER_FIRST_UNLOCK: 'AFTER_FIRST_UNLOCK',
    WHEN_UNLOCKED: 'WHEN_UNLOCKED',
    getItemAsync: jest.fn(async (key: string) => mem.get(key) ?? null),
    setItemAsync: jest.fn(async (key: string, value: string) => {
      mem.set(key, value);
    }),
    deleteItemAsync: jest.fn(async (key: string) => {
      mem.delete(key);
    }),
    __reset: () => mem.clear(),
  };
});

jest.mock('expo-constants', () => ({
  __esModule: true,
  default: {
    expoConfig: { name: 'OmniViewPlus', version: '0.0.0-test', extra: { channel: 'direct' } },
  },
}));

jest.mock('expo-localization', () => ({
  getLocales: jest.fn(() => [{ languageTag: 'en-US', languageCode: 'en' }]),
}));

jest.mock('expo-device', () => ({
  modelName: 'Test Phone',
  deviceName: 'Test Device',
}));

jest.mock('expo-glass-effect', () => {
  const React = require('react');
  const { View } = require('react-native');
  return {
    GlassView: (props: Record<string, unknown>) => React.createElement(View, props),
    GlassContainer: (props: Record<string, unknown>) => React.createElement(View, props),
    isLiquidGlassAvailable: jest.fn(() => false),
    isGlassEffectAPIAvailable: jest.fn(() => false),
  };
});

jest.mock('expo-blur', () => {
  const React = require('react');
  const { View } = require('react-native');
  return {
    BlurView: (props: Record<string, unknown>) => React.createElement(View, props),
    BlurTargetView: (props: Record<string, unknown>) => React.createElement(View, props),
  };
});

jest.mock('expo-camera', () => {
  const React = require('react');
  const { View } = require('react-native');
  return {
    CameraView: (props: Record<string, unknown>) =>
      React.createElement(View, { testID: 'camera-view', ...props }),
    useCameraPermissions: jest.fn(() => [
      { granted: true, canAskAgain: true, status: 'granted' },
      jest.fn(),
      jest.fn(),
    ]),
  };
});

jest.mock('expo/fetch', () => ({
  fetch: jest.fn(),
}));
