import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import type { ExpoConfig } from 'expo/config';

import createConfig, { googleServicesFile, versionCodeFor, WIDGET_NAMES } from '../../../app.config';

const KEYS = [
  'OVP_VERSION',
  'OVP_CHANNEL',
  'OVP_GOOGLE_SERVICES_FILE',
  'OVP_IOS_PERSONAL_TEAM',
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
      enableRemoteNotifications: true,
      mode: 'development',
    });
    expect(plugin(load({ OVP_APS_ENV: 'production' }), 'expo-notifications')?.mode).toBe('production');
  });

  it('rejects an unknown OVP_APS_ENV instead of guessing', () => {
    expect(() => load({ OVP_APS_ENV: 'prod' })).toThrow('OVP_APS_ENV must be "development" or "production"');
  });

  it('asks for time-sensitive notifications unless built for a free personal team', () => {
    expect(load().ios?.entitlements).toEqual({ [TIME_SENSITIVE]: true });
    const free = load({ OVP_IOS_PERSONAL_TEAM: '1' });
    expect(free.ios?.entitlements).toEqual({});
    expect(plugin(free, 'expo-notifications')?.enableRemoteNotifications).toBe(false);
    expect(free.extra?.personalTeam).toBe(true);
    expect(load().extra?.personalTeam).toBe(false);
  });

  // P4-b: the published unsigned IPA is built for free signing. Nothing in
  // that configuration may ask for push (aps-environment) or time-sensitive
  // notifications, whatever OVP_APS_ENV says.
  it('leaves every push entitlement out of the free-signing build', () => {
    const free = load({ OVP_IOS_PERSONAL_TEAM: '1', OVP_APS_ENV: 'production' });
    expect(free.ios?.entitlements).toEqual({});
    expect(plugin(free, 'expo-notifications')?.enableRemoteNotifications).toBe(false);
    expect(plugin(free, 'expo-notifications')).not.toHaveProperty('enableBackgroundRemoteNotifications');
    expect(plugin(free, 'expo-widgets')?.enablePushNotifications).toBe(false);
    expect(JSON.stringify(free)).not.toContain(TIME_SENSITIVE);
    expect(JSON.stringify(free)).not.toContain('aps-environment');
  });

  it('rejects an unknown OVP_IOS_PERSONAL_TEAM instead of adding push entitlements', () => {
    expect(load({ OVP_IOS_PERSONAL_TEAM: '0' }).extra?.personalTeam).toBe(false);
    expect(() => load({ OVP_IOS_PERSONAL_TEAM: 'true' })).toThrow('OVP_IOS_PERSONAL_TEAM must be "1", "0" or empty');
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

  it('adds the background task and release signing plugins after the earlier ones', () => {
    const names = pluginNames(load());
    expect(names).toEqual(expect.arrayContaining(['expo-background-task', './plugins/withReleaseSigning']));
    expect(names.indexOf('./plugins/withAndroidDataRules')).toBeGreaterThanOrEqual(0);
  });

  // expo-file-system declares WRITE_EXTERNAL_STORAGE (Android 12 and lower).
  // The app only writes to its own cache, which needs no permission.
  it('blocks the external-storage write permission expo-file-system brings, in both channels', () => {
    for (const channel of ['direct', 'store']) {
      expect(load({ OVP_CHANNEL: channel }).android?.blockedPermissions).toContain(
        'android.permission.WRITE_EXTERNAL_STORAGE',
      );
    }
  });

  it('enables FCM only when google-services.json exists', () => {
    const dir = mkdtempSync(join(tmpdir(), 'ovp-gs-'));
    const file = join(dir, 'google-services.json');
    writeFileSync(file, '{}');
    const withFcm = load({ OVP_GOOGLE_SERVICES_FILE: file });
    expect(withFcm.android?.googleServicesFile).toBe(file);
    expect(withFcm.extra?.fcm).toBe(true);

    const without = load();
    expect(without.android?.googleServicesFile).toBeUndefined();
    expect(without.extra?.fcm).toBe(false);
  });

  it('fails loudly when an explicit google-services.json path is missing', () => {
    expect(() => googleServicesFile({ OVP_GOOGLE_SERVICES_FILE: '/nonexistent/google-services.json' })).toThrow(
      'OVP_GOOGLE_SERVICES_FILE points to a missing file',
    );
  });
});
