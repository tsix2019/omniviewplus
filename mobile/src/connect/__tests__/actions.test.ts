import AsyncStorage from '@react-native-async-storage/async-storage';

import { createApiClient, type FetchLike, type HttpRequestInit } from '@/api/client';
import { ApiError } from '@/api/errors';
import { __resetHubsForTests, getHubTokens, useHubs } from '@/stores/hubs';

import { connectWithCode, connectWithPassword, defaultConnectDeps, type ConnectDeps } from '../actions';

const TOKEN = 'ovp_mob_' + 'a'.repeat(43);
const WIDGET = 'ovp_wgt_' + 'b'.repeat(43);
const KEY = 'AbCdEfGhIjKlMnOpQrSt_-';
const SESSION = {
  token: TOKEN,
  widget_token: WIDGET,
  device_id: 7,
  user: { id: 1, username: 'admin', role: 'admin' },
  hub: { id: '0123456789abcdef0123456789abcdef', name: 'Home', version: '0.6.0', push_available: false },
};

function fakeHub(status: number, body: unknown, deviceName = 'Test Phone') {
  const calls: { url: string; init: HttpRequestInit }[] = [];
  const fetchImpl: FetchLike = async (url, init) => {
    calls.push({ url, init });
    return { status, headers: { get: () => null }, text: async () => JSON.stringify(body) };
  };
  const deps: ConnectDeps = {
    ...defaultConnectDeps,
    api: (baseUrl) => createApiClient({ baseUrl, fetchImpl }),
    device: () => ({ name: deviceName, platform: 'android', app_version: '0.0.0-test' }),
  };
  return { calls, deps };
}

beforeEach(async () => {
  __resetHubsForTests();
  await AsyncStorage.clear();
  (jest.requireMock('expo-secure-store') as { __reset(): void }).__reset();
});

describe('connectWithCode', () => {
  it('pairs without a token or key and stores the hub as the active one', async () => {
    const { calls, deps } = fakeHub(200, SESSION);

    const { hub, revoke } = await connectWithCode('https://hub.example.com', '12345678', deps);

    expect(calls).toHaveLength(1);
    expect(calls[0].url).toBe('https://hub.example.com/api/v1/mobile/pair/complete');
    expect(calls[0].init.method).toBe('POST');
    expect(calls[0].init.headers.Authorization).toBeUndefined();
    expect(JSON.parse(calls[0].init.body ?? '')).toEqual({
      name: 'Test Phone',
      platform: 'android',
      app_version: '0.0.0-test',
      code: '12345678',
    });
    expect(hub).toMatchObject({
      baseUrl: 'https://hub.example.com',
      name: 'Home',
      instanceId: '0123456789abcdef0123456789abcdef',
      version: '0.6.0',
      user: { id: 1, username: 'admin', role: 'admin' },
      signedOut: false,
    });
    expect(revoke.outcome).toBe('no_session');
    expect(useHubs.getState().activeHubId).toBe(hub.id);
    expect(await getHubTokens(hub.id)).toEqual({ token: TOKEN, widgetToken: WIDGET });
  });

  it('sends the QR key when given, and stores it nowhere', async () => {
    const { calls, deps } = fakeHub(200, SESSION);

    const { hub } = await connectWithCode('https://hub.example.com', '12345678', deps, KEY);

    expect(JSON.parse(calls[0].init.body ?? '')).toMatchObject({ code: '12345678', key: KEY });
    expect(JSON.stringify(useHubs.getState().hubs)).not.toContain(KEY);
    expect(JSON.stringify(await AsyncStorage.getAllKeys())).not.toContain(KEY);
    expect(JSON.stringify(await getHubTokens(hub.id))).not.toContain(KEY);
  });

  it('does not retry without the key when a key attempt fails', async () => {
    const { calls, deps } = fakeHub(401, { error: { code: 'invalid_pair_code', message: 'wrong' } });
    await expect(connectWithCode('https://hub.example.com', '12345678', deps, KEY)).rejects.toBeInstanceOf(ApiError);
    expect(calls).toHaveLength(1);
    expect(useHubs.getState().hubs).toEqual([]);
  });

  it('adds nothing when pairing fails', async () => {
    const { deps } = fakeHub(401, { error: { code: 'invalid_pair_code', message: 'the pairing code is wrong' } });
    await expect(connectWithCode('https://hub.example.com', '12345678', deps)).rejects.toBeInstanceOf(ApiError);
    expect(useHubs.getState().hubs).toEqual([]);
  });

  it('trims a long device name to 64 code points', async () => {
    const { calls, deps } = fakeHub(200, SESSION, '\u{1F4F1}'.repeat(80));
    await connectWithCode('https://hub.example.com', '12345678', deps);
    expect(Array.from(JSON.parse(calls[0].init.body ?? '').name)).toHaveLength(64);
  });

  it('passes the revoke outcome of a re-pair through to the caller', async () => {
    const { deps } = fakeHub(200, SESSION);
    const failed = { outcome: 'failed' as const, error: new ApiError({ kind: 'network' }) };
    const stored = { id: 'h1' } as never;
    const addHub = jest.fn(async () => ({ hub: stored, revoke: failed }));

    const result = await connectWithCode('https://hub.example.com', '12345678', { ...deps, addHub });

    expect(addHub).toHaveBeenCalledWith(
      expect.objectContaining({ baseUrl: 'https://hub.example.com', tokens: { token: TOKEN, widgetToken: WIDGET } }),
    );
    expect(result).toEqual({ hub: stored, revoke: failed });
  });
});

describe('connectWithPassword', () => {
  it('sends the credentials and leaves out an empty code', async () => {
    const { calls, deps } = fakeHub(200, SESSION);

    await connectWithPassword('http://10.0.2.2:4399', { username: 'admin', password: 'pw', totp: '  ' }, deps);

    expect(calls[0].url).toBe('http://10.0.2.2:4399/api/v1/mobile/login');
    expect(JSON.parse(calls[0].init.body ?? '')).toEqual({
      name: 'Test Phone',
      platform: 'android',
      app_version: '0.0.0-test',
      username: 'admin',
      password: 'pw',
    });
  });

  it('sends a trimmed TOTP code', async () => {
    const { calls, deps } = fakeHub(200, SESSION);
    await connectWithPassword('https://hub.example.com', { username: 'admin', password: 'pw', totp: ' 123456 ' }, deps);
    expect(JSON.parse(calls[0].init.body ?? '')).toMatchObject({ totp: '123456' });
  });

  it('passes the server error through', async () => {
    const { deps } = fakeHub(401, { error: { code: 'totp_required', message: 'code needed' } });
    await expect(
      connectWithPassword('https://hub.example.com', { username: 'admin', password: 'pw' }, deps),
    ).rejects.toMatchObject({ kind: 'http', status: 401, code: 'totp_required' });
    expect(useHubs.getState().hubs).toEqual([]);
  });
});
