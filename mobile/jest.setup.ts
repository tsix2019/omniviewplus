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
    // The same extra keys app.config.ts writes (plan 4 adds fcm and iosPush).
    expoConfig: {
      name: 'OmniViewPlus',
      version: '0.0.0-test',
      extra: { channel: 'direct', fcm: false, iosPush: false },
    },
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

// ---- Phase 4 plan 3: data screens ----

require('react-native-gesture-handler/jestSetup');

jest.mock('react-native-gesture-handler/ReanimatedSwipeable', () => {
  const React = require('react');
  const { View } = require('react-native');
  // Renders the row and its right-hand actions side by side so tests can press them.
  // The props type is inline: babel-plugin-jest-hoist rejects a type alias declared in the factory.
  function Swipeable(props: {
    children?: unknown;
    testID?: string;
    renderRightActions?: (progress: unknown, translation: unknown, methods: unknown) => unknown;
  }) {
    const methods = { close: () => {}, reset: () => {}, openLeft: () => {}, openRight: () => {} };
    return React.createElement(
      View,
      { testID: props.testID },
      props.children,
      props.renderRightActions ? props.renderRightActions({ value: 1 }, { value: -80 }, methods) : null,
    );
  }
  return { __esModule: true, default: Swipeable };
});

jest.mock('victory-native', () => {
  const React = require('react');
  const { View } = require('react-native');
  // Calls the chart's `children` render prop with points built from `data`, the
  // way the real chart does, and renders each Line as a View (testID
  // 'chart-line') and each Scatter as a View (testID 'chart-dot') carrying its
  // props. A render prop that throws, returns no lines or passes a line or dots
  // without a points array or colour fails the test.
  // The props types are inline: babel-plugin-jest-hoist rejects a type alias declared in the factory.
  function CartesianChart(props: {
    data: Record<string, unknown>[];
    xKey: string;
    yKeys: string[];
    domain?: unknown;
    xAxis?: unknown;
    yAxis?: unknown;
    children?: (args: unknown) => unknown;
  }) {
    if (typeof props.children !== 'function') throw new Error('CartesianChart double: children must be a render function');
    const points: Record<string, { x: number; xValue: unknown; y: number | null; yValue: number | null }[]> = {};
    for (const key of props.yKeys) {
      points[key] = props.data.map((row, index) => {
        if (row[props.xKey] === undefined) throw new Error(`CartesianChart double: row ${index} has no "${props.xKey}"`);
        const value = row[key];
        const y = typeof value === 'number' ? value : null;
        return { x: index, xValue: row[props.xKey], y, yValue: y };
      });
    }
    return React.createElement(
      View,
      {
        testID: 'cartesian-chart',
        data: props.data,
        xKey: props.xKey,
        yKeys: props.yKeys,
        domain: props.domain,
        xAxis: props.xAxis,
        yAxis: props.yAxis,
      },
      props.children({
        points,
        chartBounds: { left: 0, right: 300, top: 0, bottom: 180 },
        canvasSize: { width: 300, height: 180 },
      }),
    );
  }
  function Line(props: { points?: unknown; color?: unknown }) {
    if (!Array.isArray(props.points)) throw new Error('Line double: points must be an array');
    if (typeof props.color !== 'string' || props.color === '') throw new Error('Line double: color must be a colour string');
    return React.createElement(View, { testID: 'chart-line', ...props });
  }
  function Scatter(props: { points?: unknown; color?: unknown }) {
    if (!Array.isArray(props.points)) throw new Error('Scatter double: points must be an array');
    if (typeof props.color !== 'string' || props.color === '') throw new Error('Scatter double: color must be a colour string');
    return React.createElement(View, { testID: 'chart-dot', ...props });
  }
  return { CartesianChart, Line, Scatter };
});

jest.mock('react-native-skia', () => ({
  matchFont: jest.fn(() => ({ size: 11 })),
}));

jest.mock('expo-network', () => ({
  addNetworkStateListener: jest.fn(() => ({ remove: jest.fn() })),
  getNetworkStateAsync: jest.fn(async () => ({ isConnected: true, isInternetReachable: true })),
}));

// P4-p: screen capture protection while the app lock is on.
jest.mock('expo-screen-capture', () => ({
  preventScreenCaptureAsync: jest.fn(async () => undefined),
  allowScreenCaptureAsync: jest.fn(async () => undefined),
  enableAppSwitcherProtectionAsync: jest.fn(async () => undefined),
  disableAppSwitcherProtectionAsync: jest.fn(async () => undefined),
}));

jest.mock('expo-local-authentication', () => ({
  hasHardwareAsync: jest.fn(async () => true),
  isEnrolledAsync: jest.fn(async () => true),
  authenticateAsync: jest.fn(async () => ({ success: true })),
}));

// ---- Plan 4 (p4-04 Task 1): push, widgets, background work, updates ----

jest.mock('expo-notifications', () => ({
  DEFAULT_ACTION_IDENTIFIER: 'expo.modules.notifications.actions.DEFAULT',
  AndroidImportance: { UNKNOWN: 0, UNSPECIFIED: 1, NONE: 2, MIN: 3, LOW: 4, DEFAULT: 5, HIGH: 6, MAX: 7 },
  getPermissionsAsync: jest.fn(async () => ({ status: 'granted', granted: true, canAskAgain: true, expires: 'never' })),
  requestPermissionsAsync: jest.fn(async () => ({
    status: 'granted',
    granted: true,
    canAskAgain: true,
    expires: 'never',
  })),
  getDevicePushTokenAsync: jest.fn(async () => ({ type: 'ios', data: 'ab'.repeat(32) })),
  unregisterForNotificationsAsync: jest.fn(async () => undefined),
  addPushTokenListener: jest.fn(() => ({ remove: jest.fn() })),
  addNotificationReceivedListener: jest.fn(() => ({ remove: jest.fn() })),
  addNotificationResponseReceivedListener: jest.fn(() => ({ remove: jest.fn() })),
  getLastNotificationResponseAsync: jest.fn(async () => null),
  clearLastNotificationResponseAsync: jest.fn(async () => undefined),
  getLastNotificationResponse: jest.fn(() => null),
  clearLastNotificationResponse: jest.fn(),
  setNotificationHandler: jest.fn(),
  setNotificationChannelAsync: jest.fn(async () => null),
  setNotificationCategoryAsync: jest.fn(async () => null),
  scheduleNotificationAsync: jest.fn(async () => 'local-id'),
  dismissNotificationAsync: jest.fn(async () => undefined),
}));

jest.mock('expo-application', () => ({
  nativeApplicationVersion: '0.0.0-test',
  getIosPushNotificationServiceEnvironmentAsync: jest.fn(async () => 'production'),
}));

jest.mock('expo-widgets', () => ({
  createWidget: jest.fn((name: string) => ({
    name,
    updateSnapshot: jest.fn(),
    updateTimeline: jest.fn(),
    reload: jest.fn(),
  })),
  createLiveActivity: jest.fn((name: string) => ({
    name,
    start: jest.fn(() => ({
      getId: () => 'activity-1',
      update: jest.fn(async () => undefined),
      end: jest.fn(async () => undefined),
    })),
    getInstances: jest.fn(() => []),
  })),
  after: jest.fn((date: Date) => ({ after: date })),
  addUserInteractionListener: jest.fn(() => ({ remove: jest.fn() })),
}));

// Expo UI renders native views only; in tests every export is an empty
// component or a no-op modifier. (The "mock" prefix lets jest.mock use it.)
function mockEmptyNativeModule() {
  return new Proxy(
    { __esModule: true },
    { get: (target, key) => (key in target ? (target as Record<string | symbol, unknown>)[key] : () => null) },
  );
}
jest.mock('@expo/ui/swift-ui', () => mockEmptyNativeModule());
jest.mock('@expo/ui/swift-ui/modifiers', () => mockEmptyNativeModule());
jest.mock('@expo/ui/jetpack-compose', () => mockEmptyNativeModule());
jest.mock('@expo/ui/jetpack-compose/modifiers', () => mockEmptyNativeModule());

jest.mock('expo-task-manager', () => ({
  defineTask: jest.fn(),
  isTaskDefined: jest.fn(() => true),
  isTaskRegisteredAsync: jest.fn(async () => false),
}));

jest.mock('expo-background-task', () => ({
  BackgroundTaskResult: { Success: 1, Failed: 2 },
  BackgroundTaskStatus: { Restricted: 1, Available: 2 },
  getStatusAsync: jest.fn(async () => 2),
  registerTaskAsync: jest.fn(async () => undefined),
  unregisterTaskAsync: jest.fn(async () => undefined),
}));

jest.mock('expo-crypto', () => ({
  CryptoDigestAlgorithm: { SHA256: 'SHA-256' },
  digest: jest.fn(async (_algorithm: string, data: Uint8Array) => {
    const { createHash } = require('node:crypto');
    const out: Buffer = createHash('sha256').update(Buffer.from(data)).digest();
    return out.buffer.slice(out.byteOffset, out.byteOffset + out.byteLength);
  }),
}));

jest.mock('expo-file-system', () => {
  class File {
    uri: string;
    constructor(...parts: (string | { uri: string })[]) {
      this.uri = parts.map((p) => (typeof p === 'string' ? p : p.uri)).join('/');
    }
    get exists() {
      return false;
    }
    get contentUri() {
      return `content://test/${this.uri}`;
    }
    delete() {}
    async bytes() {
      return new Uint8Array();
    }
    static downloadFileAsync = jest.fn(async (_url: string, destination: unknown) => destination);
  }
  return { File, Paths: { cache: { uri: 'file:///cache' }, document: { uri: 'file:///document' } } };
});

jest.mock('expo-intent-launcher', () => ({
  ActivityAction: { MANAGE_UNKNOWN_APP_SOURCES: 'android.settings.MANAGE_UNKNOWN_APP_SOURCES' },
  startActivityAsync: jest.fn(async () => ({ resultCode: -1 })),
}));

jest.mock('expo-clipboard', () => ({
  setStringAsync: jest.fn(async () => true),
}));

// Task 16: one timeout for every test. With an empty transform cache the
// first test of a screen file pays for compiling React Native's lazily
// required modules and the screen (Babel), with every worker compiling at
// once; that took 6-8 s against Jest's default of 5 s (16 workers, Windows).
// Warm, those tests take about 0.5 s, so 30 s only matters on a cold cache
// or a slow machine, and a test that really hangs still fails.
jest.setTimeout(30_000);

// Task 16: answers a test left out on purpose (src/test/hang.ts) fail once the
// file is done, so their requests clear the client's 15 s timeout and the
// worker can exit instead of being force exited.
afterAll(() => {
  require('@/test/hang').settleHangingResponses();
});
