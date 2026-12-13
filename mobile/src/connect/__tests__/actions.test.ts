import AsyncStorage from '@react-native-async-storage/async-storage';

import { createApiClient, type FetchLike, type HttpRequestInit } from '@/api/client';
import { ApiError } from '@/api/errors';
import { usePushStatus } from '@/push/store';
import { __resetHubsForTests, getHubTokens, useHubs } from '@/stores/hubs';

import {
  connectWithCode,
  connectWithPassword,
  connectWithScan,
  defaultConnectDeps,
  type ConnectDeps,
} from '../actions';
import { parsePairingUri } from '../pairingUri';

const TOKEN = 'ovp_mob_' + 'a'.repeat(43);
const WIDGET = 'ovp_wgt_' + 'b'.repeat(43);
const KEY = 'AbCdEfGhIjKlMnOpQrSt_-';
const SESSION = {
  token: TOKEN,
  widget_token: WIDGET,
  device_id: 7,
  user: { id: 1, username: 'admin', role: 'admin' },
  hub: {
    id: '0123456789abcdef0123456789abcdef',
    name: 'Home',
    version: '0.6.0',
    push_available: false,
  },
};

function fakeHub(status: number, body: unknown, deviceName = 'Test Phone') {
  const calls: { url: string; init: HttpRequestInit }[] = [];
  const fetchImpl: FetchLike = async (url, init) => {
    calls.push({ url, init });
    return {
      status,
      headers: { get: () => null },
      text: async () => JSON.stringify(body),
    };
  };
  const deps: ConnectDeps = {
    ...defaultConnectDeps,
    api: (baseUrl) => createApiClient({ baseUrl, fetchImpl }),
    device: () => ({
      name: deviceName,
      platform: 'android',
      app_version: '0.0.0-test',
    }),
  };
  return { calls, deps };
}

beforeEach(async () => {
  __resetHubsForTests();
  usePushStatus.setState({ hubs: {} });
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
    expect(await getHubTokens(hub.id)).toEqual({
      token: TOKEN,
      widgetToken: WIDGET,
    });
  });

  it('never sends a key on manual entry', async () => {
    const { calls, deps } = fakeHub(200, SESSION);
    // @ts-expect-error manual entry takes no key
    await connectWithCode('https://hub.example.com', '12345678', deps, KEY);
    expect(JSON.parse(calls[0].init.body ?? '')).not.toHaveProperty('key');
  });

  it('adds the key and the QR link nowhere when scanning', async () => {
    const { calls, deps } = fakeHub(200, SESSION);
    const target = parsePairingUri(`ovp://pair?u=https%3A%2F%2Fhub.example.com&c=12345678&k=${KEY}`);
    expect(target).not.toBeNull();

    const { hub } = await connectWithScan(target!, deps);

    expect(JSON.parse(calls[0].init.body ?? '')).toMatchObject({
      code: '12345678',
      key: KEY,
    });
    expect(JSON.stringify(useHubs.getState().hubs)).not.toContain(KEY);
    const stored = await AsyncStorage.multiGet(await AsyncStorage.getAllKeys());
    expect(JSON.stringify(stored)).not.toContain(KEY);
    expect(JSON.stringify(await getHubTokens(hub.id))).not.toContain(KEY);
  });

  it('always sends the key of a parsed QR code', async () => {
    const { calls, deps } = fakeHub(200, SESSION);
    const target = parsePairingUri(`ovp://pair?u=http%3A%2F%2F10.0.0.5%3A4399&c=1234-5678&k=${KEY}`)!;
    await connectWithScan(target, deps);
    expect(calls[0].url).toBe('http://10.0.0.5:4399/api/v1/mobile/pair/complete');
    expect(JSON.parse(calls[0].init.body ?? '')).toMatchObject({
      code: '12345678',
      key: KEY,
    });
  });

  it.each(['', '   '])('refuses a scan without a key (%j) before any request', async (key) => {
    const { calls, deps } = fakeHub(200, SESSION);
    const target = {
      baseUrl: 'https://hub.example.com',
      code: '12345678',
      key,
      insecure: false,
    };
    await expect(connectWithScan(target, deps)).rejects.toThrow();
    expect(calls).toHaveLength(0);
    expect(useHubs.getState().hubs).toEqual([]);
  });

  it('does not retry without the key when a scan fails', async () => {
    const { calls, deps } = fakeHub(401, {
      error: { code: 'invalid_pair_code', message: 'wrong' },
    });
    const target = {
      baseUrl: 'https://hub.example.com',
      code: '12345678',
      key: KEY,
      insecure: false,
    };
    await expect(connectWithScan(target, deps)).rejects.toBeInstanceOf(ApiError);
    expect(calls).toHaveLength(1);
    expect(useHubs.getState().hubs).toEqual([]);
  });

  it('waits for the hub list before contacting the hub', async () => {
    const { calls, deps } = fakeHub(200, SESSION);
    let release!: () => void;
    const ready = new Promise<void>((resolve) => (release = resolve));
    const pending = connectWithCode('https://hub.example.com', '12345678', {
      ...deps,
      ready: () => ready,
    });
    await Promise.resolve();
    expect(calls).toHaveLength(0);
    release();
    await pending;
    expect(calls).toHaveLength(1);
  });

  it('adds nothing when pairing fails', async () => {
    const { deps } = fakeHub(401, {
      error: {
        code: 'invalid_pair_code',
        message: 'the pairing code is wrong',
      },
    });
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
    const failed = {
      outcome: 'failed' as const,
      error: new ApiError({ kind: 'network' }),
    };
    const stored = { id: 'h1' } as never;
    const addHub = jest.fn(async () => ({ hub: stored, revoke: failed }));

    const result = await connectWithCode('https://hub.example.com', '12345678', { ...deps, addHub });

    expect(addHub).toHaveBeenCalledWith(
      expect.objectContaining({
        baseUrl: 'https://hub.example.com',
        tokens: { token: TOKEN, widgetToken: WIDGET },
      }),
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
    expect(JSON.parse(calls[0].init.body ?? '')).toMatchObject({
      totp: '123456',
    });
  });

  it('passes the server error through', async () => {
    const { deps } = fakeHub(401, {
      error: { code: 'totp_required', message: 'code needed' },
    });
    await expect(
      connectWithPassword('https://hub.example.com', { username: 'admin', password: 'pw' }, deps),
    ).rejects.toMatchObject({
      kind: 'http',
      status: 401,
      code: 'totp_required',
    });
    expect(useHubs.getState().hubs).toEqual([]);
  });
});

describe('push after a new session', () => {
  it('records whether the hub has a push relay; the new session is not registered yet', async () => {
    const { deps } = fakeHub(200, { ...SESSION, hub: { ...SESSION.hub, push_available: true } });
    const { hub } = await connectWithCode('https://hub.example.com', '12345678', deps);
    expect(usePushStatus.getState().hubs[hub.id]).toMatchObject({ registered: false, pushAvailable: true, error: null });

    const again = fakeHub(200, SESSION);
    await connectWithPassword('https://hub.example.com', { username: 'admin', password: 'pw' }, again.deps);
    expect(usePushStatus.getState().hubs[hub.id]).toMatchObject({ registered: false, pushAvailable: false });
  });

  it('tells the push code about every kind of new session', async () => {
    const sessionAdded = jest.fn();
    const { deps } = fakeHub(200, { ...SESSION, hub: { ...SESSION.hub, push_available: true } });
    const withHook = { ...deps, sessionAdded };
    const first = await connectWithCode('https://hub.example.com', '12345678', withHook);
    const target = parsePairingUri(`ovp://pair?u=https%3A%2F%2Fhub.example.com&c=12345678&k=${KEY}`);
    await connectWithScan(target!, withHook);
    await connectWithPassword('https://hub.example.com', { username: 'admin', password: 'pw' }, withHook);
    expect(sessionAdded.mock.calls).toEqual([
      [first.hub.id, true],
      [first.hub.id, true],
      [first.hub.id, true],
    ]);
  });

  it('is not told about a session that was never stored', async () => {
    const sessionAdded = jest.fn();
    const { deps } = fakeHub(401, { error: { code: 'invalid_pair_code', message: 'no' } });
    await expect(connectWithCode('https://hub.example.com', '12345678', { ...deps, sessionAdded })).rejects.toBeInstanceOf(
      ApiError,
    );
    expect(sessionAdded).not.toHaveBeenCalled();
  });
});
