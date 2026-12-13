import type { ExpoConfig } from 'expo/config';

import createConfig, { resolveChannel } from '../../../app.config';

const INSTALL = 'android.permission.REQUEST_INSTALL_PACKAGES';

function load(channel: string | undefined): ExpoConfig {
  const saved = process.env.OVP_CHANNEL;
  if (channel === undefined) delete process.env.OVP_CHANNEL;
  else process.env.OVP_CHANNEL = channel;
  try {
    return createConfig({ config: { name: '', slug: '' } } as never);
  } finally {
    if (saved === undefined) delete process.env.OVP_CHANNEL;
    else process.env.OVP_CHANNEL = saved;
  }
}

describe('resolveChannel', () => {
  it('defaults to direct', () => {
    expect(resolveChannel(undefined)).toBe('direct');
    expect(resolveChannel('')).toBe('direct');
    expect(resolveChannel('direct')).toBe('direct');
  });

  it('accepts store', () => {
    expect(resolveChannel('store')).toBe('store');
  });

  it('rejects anything else', () => {
    expect(() => resolveChannel('Store')).toThrow('OVP_CHANNEL must be "direct" or "store"');
    expect(() => resolveChannel('beta')).toThrow('OVP_CHANNEL must be "direct" or "store"');
  });
});

describe('channel in the app config', () => {
  it('direct declares REQUEST_INSTALL_PACKAGES', () => {
    for (const value of [undefined, 'direct']) {
      const config = load(value);
      expect(config.extra?.channel).toBe('direct');
      expect(config.android?.permissions).toContain(INSTALL);
      expect(config.android?.blockedPermissions ?? []).not.toContain(INSTALL);
    }
  });

  it('store blocks REQUEST_INSTALL_PACKAGES', () => {
    const config = load('store');
    expect(config.extra?.channel).toBe('store');
    expect(config.android?.permissions ?? []).not.toContain(INSTALL);
    expect(config.android?.blockedPermissions).toContain(INSTALL);
  });

  // expo-screen-capture (P4-p) declares media-read permissions for its
  // screenshot listener, which the app does not use.
  it('both channels block the media permissions the screen-capture module brings', () => {
    for (const value of ['direct', 'store']) {
      const blocked = load(value).android?.blockedPermissions ?? [];
      expect(blocked).toEqual(
        expect.arrayContaining(['android.permission.READ_EXTERNAL_STORAGE', 'android.permission.READ_MEDIA_IMAGES']),
      );
    }
  });

  it('both channels share the application id', () => {
    expect(load('store').android?.package).toBe(load('direct').android?.package);
    expect(load('store').ios?.bundleIdentifier).toBe(load('direct').ios?.bundleIdentifier);
  });
});
