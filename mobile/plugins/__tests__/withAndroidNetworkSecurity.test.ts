// Decision P4-t: Android trusts the CA certificates the user installed, through
// a network security config. Only CA trust changes: cleartext stays as the
// manifest's android:usesCleartextTraffic has it.

// The plugin is plain CommonJS so Expo can load it during prebuild.
const plugin = require('../withAndroidNetworkSecurity') as {
  NETWORK_SECURITY_RESOURCE: string;
  networkSecurityConfigXml(cleartextTrafficPermitted: boolean): string;
  applyNetworkSecurityAttribute(attributes: Record<string, string>): void;
  cleartextOption(props: unknown): boolean;
};

describe('networkSecurityConfigXml', () => {
  it('trusts the system and the user CA stores, and nothing else', () => {
    const xml = plugin.networkSecurityConfigXml(true);
    const anchors = /<trust-anchors>([\s\S]*?)<\/trust-anchors>/.exec(xml)?.[1] ?? '';
    expect([...anchors.matchAll(/<certificates src="([^"]+)"\s*\/>/g)].map((m) => m[1])).toEqual(['system', 'user']);
    // No pinning, no per-domain rules, no debug-only overrides.
    expect(xml).not.toMatch(/<pin-set|<domain-config|<debug-overrides|overridePins/);
    expect(xml.match(/<base-config\b/g)).toHaveLength(1);
  });

  it('carries the cleartext setting unchanged, because Android 7+ ignores the manifest flag once this file exists', () => {
    expect(plugin.networkSecurityConfigXml(true)).toContain('<base-config cleartextTrafficPermitted="true">');
    expect(plugin.networkSecurityConfigXml(false)).toContain('<base-config cleartextTrafficPermitted="false">');
  });
});

describe('applyNetworkSecurityAttribute', () => {
  it('points <application> at the generated resource', () => {
    const attributes: Record<string, string> = { 'android:usesCleartextTraffic': 'true' };
    plugin.applyNetworkSecurityAttribute(attributes);
    expect(plugin.NETWORK_SECURITY_RESOURCE).toBe('ovp_network_security_config');
    expect(attributes).toEqual({
      'android:usesCleartextTraffic': 'true',
      'android:networkSecurityConfig': '@xml/ovp_network_security_config',
    });
  });
});

describe('applyNetworkSecurityAttribute with an existing config', () => {
  it('accepts its own value again', () => {
    const attributes = { 'android:networkSecurityConfig': '@xml/ovp_network_security_config' };
    plugin.applyNetworkSecurityAttribute(attributes);
    expect(attributes['android:networkSecurityConfig']).toBe('@xml/ovp_network_security_config');
  });

  it('refuses to replace a config that is not ours', () => {
    const attributes = { 'android:networkSecurityConfig': '@xml/other_config' };
    expect(() => plugin.applyNetworkSecurityAttribute(attributes)).toThrow(/already has android:networkSecurityConfig="@xml\/other_config"/);
    expect(attributes['android:networkSecurityConfig']).toBe('@xml/other_config');
  });
});

describe('cleartextOption', () => {
  it('requires the cleartext setting to be passed explicitly', () => {
    expect(plugin.cleartextOption({ cleartextTrafficPermitted: true })).toBe(true);
    expect(plugin.cleartextOption({ cleartextTrafficPermitted: false })).toBe(false);
    expect(() => plugin.cleartextOption(undefined)).toThrow('cleartextTrafficPermitted');
    expect(() => plugin.cleartextOption({})).toThrow('cleartextTrafficPermitted');
    expect(() => plugin.cleartextOption({ cleartextTrafficPermitted: 'true' })).toThrow('cleartextTrafficPermitted');
  });
});
