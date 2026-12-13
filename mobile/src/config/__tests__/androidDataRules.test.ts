import type { ExpoConfig } from 'expo/config';

import createConfig from '../../../app.config';

// The plugin is plain CommonJS so Expo can load it during prebuild.
const rules = require('../../../plugins/withAndroidDataRules') as {
  BACKUP_RULES: string;
  DATA_EXTRACTION_RULES: string;
  BACKUP_RULES_RESOURCE: string;
  DATA_EXTRACTION_RULES_RESOURCE: string;
  applyBackupAttributes(attributes: Record<string, string>): void;
};

function load(): ExpoConfig {
  return createConfig({ config: { name: '', slug: '' } } as never);
}

/** The <include>/<exclude> lines of one section, e.g. "device-transfer". */
function section(xml: string, name: string): string[] {
  const body = new RegExp(`<${name}>([\\s\\S]*?)</${name}>`).exec(xml)?.[1] ?? '';
  return body
    .split('\n')
    .map((line) => line.trim())
    .filter((line) => line.startsWith('<include') || line.startsWith('<exclude'));
}

// Only these may leave the phone: shared preferences other than secure-store's
// and the widgets' (expo-widgets keeps the hub name, device names and the
// alert title there, p4-04 Task 8 review M7). AsyncStorage (the hub list, the
// preferences and the persisted query cache) lives in the RKStorage
// database, which is not included and so stays behind.
const ONLY_PLAIN_PREFS = [
  '<include domain="sharedpref" path="."/>',
  '<exclude domain="sharedpref" path="SecureStore"/>',
  '<exclude domain="sharedpref" path="expo.modules.widgets.xml"/>',
];

describe('Android backup and device-transfer rules', () => {
  it('replaces the expo-secure-store rules with the app’s own', () => {
    const plugins = load().plugins ?? [];
    expect(plugins).toContainEqual(['expo-secure-store', { configureAndroidBackup: false }]);
    expect(plugins).toContain('./plugins/withAndroidDataRules');
  });

  it('keeps AsyncStorage and secure-store data out of Android 12+ cloud backup and device transfer', () => {
    expect(section(rules.DATA_EXTRACTION_RULES, 'cloud-backup')).toEqual(ONLY_PLAIN_PREFS);
    expect(section(rules.DATA_EXTRACTION_RULES, 'device-transfer')).toEqual(ONLY_PLAIN_PREFS);
    expect(rules.DATA_EXTRACTION_RULES).not.toMatch(/domain="(database|root|file|external)"/);
  });

  it('does the same for Android 11 and lower', () => {
    expect(section(rules.BACKUP_RULES, 'full-backup-content')).toEqual(ONLY_PLAIN_PREFS);
  });

  it('points the application at the app’s rules', () => {
    const attributes: Record<string, string> = {
      'android:fullBackupContent': '@xml/secure_store_backup_rules',
      'android:dataExtractionRules': '@xml/secure_store_data_extraction_rules',
    };
    rules.applyBackupAttributes(attributes);
    expect(attributes['android:fullBackupContent']).toBe(`@xml/${rules.BACKUP_RULES_RESOURCE}`);
    expect(attributes['android:dataExtractionRules']).toBe(`@xml/${rules.DATA_EXTRACTION_RULES_RESOURCE}`);
  });
});
