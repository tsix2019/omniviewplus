import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import type { ExpoConfig } from 'expo/config';

import createConfig, { googleServicesFile, versionCodeFor, WIDGET_NAMES } from '../../../app.config';

const KEYS = [
  'OVP_VERSION',
  'OVP_CHANNEL',
  'OVP_GOOGLE_SERVICES_FILE',
  'OVP_IOS_PUSH',
  'OVP_APS_ENV',
] as const;

const TIME_SENSITIVE = 'com.apple.developer.usernotifications.time-sensitive';

function load(env: Partial<Record<(typeof KEYS)[number], string>> = {}): ExpoConfig {
  const saved = KEYS.map((k) => [k, process.env[k]] as const);
  for (const k of KEYS) delete process.env[k];
  Object.assign(process.env, env);
  try {
    return createConfig({ config: { name: '', slug: '' } } as never);
  } finally {
    for (const [k, v] of saved) {
      if (v === undefined) delete process.env[k];
      else process.env[k] = v;
    }
  }
}

function plugin(config: ExpoConfig, name: string): Record<string, unknown> | undefined {
  for (const p of config.plugins ?? []) {
    if (Array.isArray(p) && p[0] === name) return p[1] as Record<string, unknown>;
  }
  return undefined;
}

function pluginNames(config: ExpoConfig): string[] {
  return (config.plugins ?? []).map((p) => (Array.isArray(p) ? (p[0] as string) : (p as string)));
}

describe('versionCodeFor', () => {
  it('is major*10000 + minor*100 + patch', () => {
    expect(versionCodeFor('1.2.3')).toBe(10203);
    expect(versionCodeFor('0.12.5')).toBe(1205);
    expect(versionCodeFor('1.2.3-rc.1')).toBe(10203);
  });

  it('gives the phase-4 release 0.6.0 the versionCode 600', () => {
    expect(versionCodeFor('0.6.0')).toBe(600);
  });

  it('is at least 1 so development builds stay installable', () => {
    expect(versionCodeFor('0.0.0')).toBe(1);
  });

  it('rejects versions it cannot encode', () => {
    expect(() => versionCodeFor('1.2')).toThrow('OVP_VERSION must look like 1.2.3');
    expect(() => versionCodeFor('v1.2.3')).toThrow('OVP_VERSION must look like 1.2.3');
    expect(() => versionCodeFor('1.100.0')).toThrow('minor and patch must be below 100');
    expect(() => versionCodeFor('1.0.100')).toThrow('minor and patch must be below 100');
  });
});

describe('native configuration', () => {
  it('derives the build numbers from OVP_VERSION', () => {
    const config = load({ OVP_VERSION: '0.6.0' });
    expect(config.version).toBe('0.6.0');
    expect(config.android?.versionCode).toBe(600);
    expect(config.ios?.buildNumber).toBe('600');
  });

  it('registers notifications without the Expo push service', () => {
    const config = load();
    expect(plugin(config, 'expo-notifications')).toEqual({
      color: '#2563EB',
      defaultChannel: 'ovp_alerts',
      enableRemoteNotifications: false,
      mode: 'development',
    });
    expect(plugin(load({ OVP_IOS_PUSH: '1', OVP_APS_ENV: 'production' }), 'expo-notifications')?.mode).toBe(
      'production',
    );
  });

  // P4-t: the network security config only widens CA trust. Android 7+ ignores
  // android:usesCleartextTraffic once the config exists, so the plugin gets the
  // very value expo-build-properties writes into the manifest.
  it('trusts user CAs on Android with the cleartext setting the manifest already has', () => {
    for (const channel of ['direct', 'store']) {
      const config = load({ OVP_CHANNEL: channel });
      const buildProperties = plugin(config, 'expo-build-properties') as { android: { usesCleartextTraffic: boolean } };
      expect(plugin(config, './plugins/withAndroidNetworkSecurity')).toEqual({
        cleartextTrafficPermitted: buildProperties.android.usesCleartextTraffic,
      });
    }
    // Unchanged from phases 2 and 3: self-hosted hubs on a LAN often use http.
    expect((plugin(load(), 'expo-build-properties') as { android: { usesCleartextTraffic: boolean } }).android).toEqual({
      usesCleartextTraffic: true,
    });
  });

  // P4-u: Firebase Messaging registers only when the user turns push on.
  it('turns off Firebase Messaging auto-init on Android, with or without google-services.json', () => {
    expect(pluginNames(load())).toContain('./plugins/withFcmAutoInitOff');
  });

  it('rejects an unknown OVP_APS_ENV instead of guessing', () => {
    expect(() => load({ OVP_APS_ENV: 'prod' })).toThrow('OVP_APS_ENV must be "development" or "production"');
  });

  // P4-r: the default is the free-signing (personal team) configuration, so a
  // build that forgets a flag is the safe one. The published unsigned IPA is
  // built this way (P4-b): nothing may ask for push (aps-environment) or
  // time-sensitive notifications, whatever OVP_APS_ENV says.
  it('leaves every push entitlement out by default', () => {
    for (const config of [load(), load({ OVP_APS_ENV: 'production' }), load({ OVP_IOS_PUSH: '0' })]) {
      expect(config.ios?.entitlements).toEqual({});
      expect(plugin(config, 'expo-notifications')?.enableRemoteNotifications).toBe(false);
      expect(plugin(config, 'expo-notifications')).not.toHaveProperty('enableBackgroundRemoteNotifications');
      expect(plugin(config, 'expo-widgets')?.enablePushNotifications).toBe(false);
      expect(config.extra?.iosPush).toBe(false);
    }
  });

  it('adds push and time-sensitive notifications only with OVP_IOS_PUSH=1', () => {
    const push = load({ OVP_IOS_PUSH: '1' });
    expect(push.ios?.entitlements).toEqual({ [TIME_SENSITIVE]: true });
    expect(plugin(push, 'expo-notifications')?.enableRemoteNotifications).toBe(true);
    expect(push.extra?.iosPush).toBe(true);
    // Live Activities still get no push of their own.
    expect(plugin(push, 'expo-widgets')?.enablePushNotifications).toBe(false);
  });

  it('rejects an unknown OVP_IOS_PUSH instead of guessing', () => {
    expect(() => load({ OVP_IOS_PUSH: 'true' })).toThrow('OVP_IOS_PUSH must be "1", "0" or empty');
  });

  it('declares three widgets on both platforms and no live-activity push', () => {
    const widgets = plugin(load(), 'expo-widgets') as {
      groupIdentifier: string;
      enableAndroid: boolean;
      enablePushNotifications: boolean;
      widgets: {
        name: string;
        ios: { supportedFamilies: string[]; initialLayout: string };
        android: { initialLayout: string };
      }[];
    };
    expect(widgets.groupIdentifier).toBe('group.com.tsix2019.omniviewplus');
    expect(widgets.enableAndroid).toBe(true);
    expect(widgets.enablePushNotifications).toBe(false);
    expect(widgets.widgets.map((w) => w.name)).toEqual([...WIDGET_NAMES]);
    for (const w of widgets.widgets) {
      expect(w.ios.supportedFamilies).toEqual(['systemSmall', 'systemMedium']);
      expect(w.ios.initialLayout).toMatch(/^src\/widgets\/ios\/\w+\.tsx$/);
      expect(w.android.initialLayout).toMatch(/^src\/widgets\/android\/\w+\.tsx$/);
    }
  });

  it('adds the plan-4 plugins after the earlier ones', () => {
    const names = pluginNames(load());
    const earlier = names.indexOf('./plugins/withAndroidDataRules');
    expect(earlier).toBeGreaterThanOrEqual(0);
    for (const name of [
      'expo-notifications',
      'expo-widgets',
      'expo-background-task',
      './plugins/withReleaseSigning',
      './plugins/withAndroidNetworkSecurity',
      './plugins/withFcmAutoInitOff',
    ]) {
      expect(names.indexOf(name)).toBeGreaterThan(earlier);
    }
  });

  // expo-file-system declares WRITE_EXTERNAL_STORAGE (Android 12 and lower);
  // the app only writes to its own cache, which needs no permission. P4-r:
  // SYSTEM_ALERT_WINDOW (an Expo template default, "display over other apps")
  // and AD_ID (in case a Play-services library merges it) are never used.
  it('blocks permissions the app never uses, in both channels', () => {
    for (const channel of ['direct', 'store']) {
      expect(load({ OVP_CHANNEL: channel }).android?.blockedPermissions).toEqual(
        expect.arrayContaining([
          'android.permission.WRITE_EXTERNAL_STORAGE',
          'android.permission.SYSTEM_ALERT_WINDOW',
          'com.google.android.gms.permission.AD_ID',
        ]),
      );
      expect(load({ OVP_CHANNEL: channel }).android?.permissions ?? []).not.toContain(
        'android.permission.SYSTEM_ALERT_WINDOW',
      );
    }
  });

  describe('google-services.json', () => {
    let dir: string;
    beforeEach(() => {
      dir = mkdtempSync(join(tmpdir(), 'ovp-gs-'));
    });
    afterEach(() => {
      rmSync(dir, { recursive: true, force: true });
    });

    it('enables FCM only when the file exists', () => {
      const file = join(dir, 'google-services.json');
      writeFileSync(file, '{}');
      const withFcm = load({ OVP_GOOGLE_SERVICES_FILE: file });
      expect(withFcm.android?.googleServicesFile).toBe(file);
      expect(withFcm.extra?.fcm).toBe(true);

      // The default build follows whatever mobile/google-services.json is there.
      const fallback = googleServicesFile({});
      const without = load();
      expect(without.android?.googleServicesFile).toBe(fallback ?? undefined);
      expect(without.extra?.fcm).toBe(fallback !== null);
    });

    it('falls back to google-services.json in the project directory', () => {
      expect(googleServicesFile({}, dir)).toBeNull();
      writeFileSync(join(dir, 'google-services.json'), '{}');
      expect(googleServicesFile({}, dir)).toBe(join(dir, 'google-services.json'));
    });

    it('resolves a relative OVP_GOOGLE_SERVICES_FILE against the project, not the working directory', () => {
      writeFileSync(join(dir, 'firebase.json'), '{}');
      expect(googleServicesFile({ OVP_GOOGLE_SERVICES_FILE: 'firebase.json' }, dir)).toBe(join(dir, 'firebase.json'));
    });
  });

  it('fails loudly when an explicit google-services.json path is missing', () => {
    expect(() => googleServicesFile({ OVP_GOOGLE_SERVICES_FILE: '/nonexistent/google-services.json' })).toThrow(
      'OVP_GOOGLE_SERVICES_FILE points to a missing file',
    );
  });
});
