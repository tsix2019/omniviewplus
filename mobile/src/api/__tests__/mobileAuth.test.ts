import { createApiClient, type FetchLike, type HttpRequestInit } from '../client';
import { mobileLogin, mobileSignOut, pairComplete, parseMobileSession } from '../mobileAuth';

// Real p4-01 shape (preflight A7): device_id, a 32-hex hub id, push_available.
const SESSION = {
  token: 'ovp_mob_' + 'a'.repeat(43),
  widget_token: 'ovp_wgt_' + 'b'.repeat(43),
  device_id: 7,
  user: { id: 7, username: 'admin', role: 'admin' },
  hub: { id: 'f'.repeat(32), name: 'Home', version: '0.6.0', push_available: false },
};

function apiReturning(status: number, body: unknown) {
  const calls: { url: string; init: HttpRequestInit }[] = [];
  const fetchImpl: FetchLike = async (url, init) => {
    calls.push({ url, init });
    return {
      status,
      headers: { get: () => null },
      text: async () => (body === undefined ? '' : JSON.stringify(body)),
    };
  };
  return { calls, api: createApiClient({ baseUrl: 'https://hub.example.com', getToken: () => 'ovp_mob_old', fetchImpl }) };
}

describe('parseMobileSession', () => {
  it('reads the documented shape', () => {
    expect(parseMobileSession(SESSION)).toEqual({
      token: SESSION.token,
      widgetToken: SESSION.widget_token,
      user: { id: 7, username: 'admin', role: 'admin' },
      hub: { instanceId: 'f'.repeat(32), name: 'Home', version: '0.6.0', pushAvailable: false },
    });
  });

  it('reads whether the hub has a push relay (decision 3)', () => {
    const withRelay = { ...SESSION, hub: { ...SESSION.hub, push_available: true } };
    expect(parseMobileSession(withRelay).hub.pushAvailable).toBe(true);
    // Anything but the literal true hides push: the app never asks for permission without a relay.
    expect(parseMobileSession({ ...SESSION, hub: { ...SESSION.hub, push_available: 'true' } }).hub.pushAvailable).toBe(
      false,
    );
  });

  it('tolerates a missing or partial hub object', () => {
    expect(parseMobileSession({ ...SESSION, hub: undefined }).hub).toEqual({
      instanceId: null,
      name: null,
      version: null,
      pushAvailable: false,
    });
    expect(parseMobileSession({ ...SESSION, hub: { id: 42 } }).hub).toEqual({
      instanceId: '42',
      name: null,
      version: null,
      pushAvailable: false,
    });
  });

  it('rejects anything else', () => {
    const bad: unknown[] = [
      null,
      'ok',
      {},
      { ...SESSION, token: 'ovp_pat_x' },
      { ...SESSION, widget_token: '' },
      // Preflight B6: the whole token format is checked, not just the prefix.
      { ...SESSION, token: 'ovp_mob_' + 'a'.repeat(42) },
      { ...SESSION, token: 'ovp_mob_' + 'a'.repeat(44) },
      { ...SESSION, token: 'ovp_mob_' + 'a'.repeat(42) + '=' },
      { ...SESSION, widget_token: 'ovp_wgt_short' },
      { ...SESSION, widget_token: 'ovp_mob_' + 'b'.repeat(43) },
      { ...SESSION, token: SESSION.widget_token },
      { ...SESSION, user: { id: '7', username: 'admin', role: 'admin' } },
      { ...SESSION, user: { id: 7, username: 'admin', role: 'root' } },
      { ...SESSION, user: { id: 7, username: 'admin', role: 'toString' } },
    ];
    for (const value of bad) {
      expect(() => parseMobileSession(value)).toThrow(expect.objectContaining({ kind: 'bad_response' }));
    }
  });

  it('accepts every base64url character in a token', () => {
    const token = 'ovp_mob_' + 'Az09_-'.repeat(7) + 'x';
    expect(parseMobileSession({ ...SESSION, token }).token).toBe(token);
  });
});

describe('mobile auth calls', () => {
  it('pairComplete posts a typed code without a key and without a token', async () => {
    const { api, calls } = apiReturning(200, SESSION);
    const session = await pairComplete(api, { code: '12345678', name: 'Pixel 9', platform: 'android', app_version: '0.6.0' });
    expect(session.user.username).toBe('admin');
    expect(calls[0].url).toBe('https://hub.example.com/api/v1/mobile/pair/complete');
    expect(calls[0].init.method).toBe('POST');
    expect(calls[0].init.headers.Authorization).toBeUndefined();
    expect(JSON.parse(calls[0].init.body ?? '')).toEqual({
      code: '12345678',
      name: 'Pixel 9',
      platform: 'android',
      app_version: '0.6.0',
    });
  });

  it('pairComplete sends the QR key when there is one (P4-e)', async () => {
    const { api, calls } = apiReturning(200, SESSION);
    const key = 'Kk0_-'.repeat(4) + 'ab';
    await pairComplete(api, { code: '12345678', key, name: 'Pixel 9', platform: 'android', app_version: '0.6.0' });
    expect(JSON.parse(calls[0].init.body ?? '')).toEqual({
      code: '12345678',
      key,
      name: 'Pixel 9',
      platform: 'android',
      app_version: '0.6.0',
    });
  });

  it('shortens name and app_version by code points to what the hub accepts', async () => {
    const { api, calls } = apiReturning(200, SESSION);
    // 70 astral characters (two UTF-16 units each) and a long version string.
    const name = '  ' + '\u{1F4F1}'.repeat(70) + '  ';
    await pairComplete(api, { code: '12345678', name, platform: 'ios', app_version: '0.6.0-' + 'x'.repeat(40) });
    const sent = JSON.parse(calls[0].init.body ?? '') as { name: string; app_version: string };
    expect(Array.from(sent.name)).toHaveLength(64);
    expect(sent.name).toBe('\u{1F4F1}'.repeat(64));
    expect(Array.from(sent.app_version)).toHaveLength(32);
    expect(sent.app_version.startsWith('0.6.0-')).toBe(true);
  });

  it('mobileLogin posts the credentials without a token', async () => {
    const { api, calls } = apiReturning(200, SESSION);
    await mobileLogin(api, {
      username: 'admin',
      password: 'pw',
      totp: '123456',
      name: 'iPhone 17',
      platform: 'ios',
      app_version: '0.6.0',
    });
    expect(calls[0].url).toBe('https://hub.example.com/api/v1/mobile/login');
    expect(calls[0].init.headers.Authorization).toBeUndefined();
    expect(JSON.parse(calls[0].init.body ?? '')).toEqual({
      username: 'admin',
      password: 'pw',
      totp: '123456',
      name: 'iPhone 17',
      platform: 'ios',
      app_version: '0.6.0',
    });
  });

  it('mobileLogin trims the device name as well', async () => {
    const { api, calls } = apiReturning(200, SESSION);
    await mobileLogin(api, { username: 'a', password: 'b', name: 'n'.repeat(80), platform: 'ios', app_version: '0.6.0' });
    expect((JSON.parse(calls[0].init.body ?? '') as { name: string }).name).toBe('n'.repeat(64));
  });

  it('mobileSignOut deletes the device with its token', async () => {
    const { api, calls } = apiReturning(204, undefined);
    await mobileSignOut(api);
    expect(calls[0].url).toBe('https://hub.example.com/api/v1/mobile/self');
    expect(calls[0].init.method).toBe('DELETE');
    expect(calls[0].init.headers.Authorization).toBe('Bearer ovp_mob_old');
  });
});
