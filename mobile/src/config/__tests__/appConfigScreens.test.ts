import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import type { ExpoConfig } from 'expo/config';

import createConfig from '../../../app.config';

const ROOT = join(__dirname, '..', '..', '..');
const FACE_ID = 'Allow $(PRODUCT_NAME) to use Face ID to unlock the app.';

function load(): ExpoConfig {
  return createConfig({ config: { name: '', slug: '' } } as never);
}

function iosLocales(config: ExpoConfig): string[] {
  const localization = (config.plugins ?? []).find((p) => Array.isArray(p) && p[0] === 'expo-localization');
  return (localization as [string, { supportedLocales: { ios: string[] } }])[1].supportedLocales.ios;
}

function faceIdText(path: string): unknown {
  const json = JSON.parse(readFileSync(join(ROOT, path), 'utf8')) as { ios?: Record<string, unknown> };
  return json.ios?.NSFaceIDUsageDescription;
}

describe('app.config for the data screens', () => {
  it('registers expo-local-authentication with a Face ID message', () => {
    expect(load().plugins ?? []).toContainEqual(['expo-local-authentication', { faceIDPermission: FACE_ID }]);
  });

  it('keeps the plugins of plan 2', () => {
    const names = (load().plugins ?? []).map((p) => (Array.isArray(p) ? p[0] : p));
    // Plan 4 appends its plugins (push, widgets, background task, signing) after these.
    expect(names.slice(0, 7)).toEqual([
      'expo-router',
      'expo-secure-store',
      'expo-camera',
      'expo-localization',
      'expo-build-properties',
      'expo-local-authentication',
      './plugins/withAndroidDataRules',
    ]);
  });

  // Preflight C3: the query cache is plain AsyncStorage, so it must not go to Android cloud backup.
  it('turns off Android auto backup', () => {
    expect(load().android?.allowBackup).toBe(false);
  });

  it('translates the Face ID message for every iOS language the app supports', () => {
    const config = load();
    const locales = (config.locales ?? {}) as Record<string, string>;
    expect(Object.keys(locales).sort()).toEqual([...iosLocales(config)].sort());
    const texts = Object.values(locales).map(faceIdText);
    for (const text of texts) {
      expect(typeof text).toBe('string');
      expect((text as string).length).toBeGreaterThan(0);
      // InfoPlist.strings does not expand build settings, so the name is written out.
      expect(text).not.toContain('$(');
      expect(text).toContain('OmniViewPlus');
    }
    expect(new Set(texts).size).toBe(texts.length);
  });

  it('declares the four app languages to iOS and Android (p5-03 Task 24)', () => {
    const config = load();
    const localization = (config.plugins ?? []).find((p) => Array.isArray(p) && p[0] === 'expo-localization');
    expect(localization).toEqual([
      'expo-localization',
      { supportedLocales: { ios: ['en', 'zh-Hans', 'zh-Hant', 'ja'], android: ['en', 'zh-CN', 'zh-TW', 'ja'] } },
    ]);
  });

  it('gives every native strings file the same keys as English', () => {
    const locales = (load().locales ?? {}) as Record<string, string>;
    const keysOf = (path: string) => {
      const json = JSON.parse(readFileSync(join(ROOT, path), 'utf8')) as Record<string, Record<string, unknown>>;
      return Object.entries(json).flatMap(([platform, strings]) => Object.keys(strings).map((k) => `${platform}.${k}`));
    };
    const english = keysOf(locales.en).sort();
    for (const [name, path] of Object.entries(locales)) {
      expect([name, keysOf(path).sort()]).toEqual([name, english]);
    }
  });
});
