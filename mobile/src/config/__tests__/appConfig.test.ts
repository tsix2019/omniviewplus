import type { ExpoConfig } from 'expo/config';

import createConfig from '../../../app.config';

function load(env: Record<string, string | undefined> = {}): ExpoConfig {
  const saved: Record<string, string | undefined> = {};
  for (const [key, value] of Object.entries(env)) {
    saved[key] = process.env[key];
    if (value === undefined) delete process.env[key];
    else process.env[key] = value;
  }
  try {
    return createConfig({ config: { name: '', slug: '' } } as never);
  } finally {
    for (const [key, value] of Object.entries(saved)) {
      if (value === undefined) delete process.env[key];
      else process.env[key] = value;
    }
  }
}

describe('app.config', () => {
  it('uses the project identifiers', () => {
    const config = load();
    expect(config.name).toBe('OmniViewPlus');
    expect(config.slug).toBe('omniviewplus');
    expect(config.scheme).toBe('ovp');
    expect(config.ios?.bundleIdentifier).toBe('com.tsix2019.omniviewplus');
    expect(config.android?.package).toBe('com.tsix2019.omniviewplus');
    expect(config.userInterfaceStyle).toBe('automatic');
  });

  it('takes the version from OVP_VERSION', () => {
    expect(load({ OVP_VERSION: undefined }).version).toBe('0.0.0');
    expect(load({ OVP_VERSION: '1.2.3' }).version).toBe('1.2.3');
  });

  it('registers the config plugins the app depends on', () => {
    const names = (load().plugins ?? []).map((p) => (Array.isArray(p) ? p[0] : p));
    expect(names).toEqual(
      expect.arrayContaining([
        'expo-router',
        'expo-secure-store',
        'expo-camera',
        'expo-localization',
        'expo-build-properties',
      ]),
    );
  });

  it('allows plain http hubs on both platforms', () => {
    const config = load();
    const build = (config.plugins ?? []).find((p) => Array.isArray(p) && p[0] === 'expo-build-properties');
    expect(build).toEqual(['expo-build-properties', { android: { usesCleartextTraffic: true } }]);
    expect(config.ios?.infoPlist?.NSAppTransportSecurity).toEqual({ NSAllowsArbitraryLoads: true });
  });
});
