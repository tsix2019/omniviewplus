import { normalizeHubUrl } from '../url';

describe('normalizeHubUrl', () => {
  it('reports empty input', () => {
    expect(normalizeHubUrl('')).toEqual({ ok: false, reason: 'empty' });
    expect(normalizeHubUrl('   ')).toEqual({ ok: false, reason: 'empty' });
  });

  it('defaults to https and drops trailing slashes', () => {
    expect(normalizeHubUrl('mon.example.com')).toEqual({ ok: true, url: 'https://mon.example.com', insecure: false });
    expect(normalizeHubUrl(' https://mon.example.com/// ')).toEqual({
      ok: true,
      url: 'https://mon.example.com',
      insecure: false,
    });
    expect(normalizeHubUrl('localhost:4399')).toEqual({ ok: true, url: 'https://localhost:4399', insecure: false });
  });

  it('flags plain http as insecure', () => {
    expect(normalizeHubUrl('HTTP://192.168.1.10:4399/')).toEqual({
      ok: true,
      url: 'http://192.168.1.10:4399',
      insecure: true,
    });
    expect(normalizeHubUrl('http://[::1]:4399')).toEqual({ ok: true, url: 'http://[::1]:4399', insecure: true });
  });

  it('lower-cases the host but keeps the path', () => {
    expect(normalizeHubUrl('https://Example.COM/OVP/')).toEqual({
      ok: true,
      url: 'https://example.com/OVP',
      insecure: false,
    });
  });

  it.each([
    'ftp://example.com',
    'javascript://example.com',
    'ovp://example.com',
    'https://',
    'https://exa mple.com',
    'https://example.com:0',
    'https://example.com:99999',
    'https://example.com:',
    'https://example.com?x=1',
    'https://example.com/a?x=1',
    'https://example.com/#top',
    'https://-bad.example.com',
    'https://[::1',
  ])('rejects %s', (input) => {
    expect(normalizeHubUrl(input)).toEqual({ ok: false, reason: 'invalid' });
  });

  it.each([
    'https://user@example.com',
    'https://user:pass@example.com',
    'http://user:pass@192.168.1.10:4399/ovp',
    'user@example.com',
    'https://example.com@evil.example.com',
    'https://:pass@example.com',
  ])('rejects an address with user info: %s', (input) => {
    expect(normalizeHubUrl(input)).toEqual({ ok: false, reason: 'invalid' });
  });
});
