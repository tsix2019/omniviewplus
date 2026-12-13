import { act, renderHook } from '@testing-library/react-native';
import { AppState, type AppStateStatus } from 'react-native';

import { getHubToken, useHubs } from '@/stores/hubs';
import { loadTokens } from '@/stores/secureTokens';
import { fakeResponse, mobileToken, newHub, resetStores } from '@/test/fixtures';

import { ApiError } from '../errors';
import { hubQueryKey, queryClient } from '../query';
import { addHubSession, apiForHub, forgetHub, publicApi, refreshHubUser, useApi, useHubUserSync } from '../session';

const fetchMock = jest.fn();

function me(role: string, id = 1, username = 'admin') {
  return {
    user: {
      id,
      username,
      role,
      locale: '',
      totp_enabled: false,
      must_change_password: false,
      disabled: false,
      created_at: 1,
    },
    via_token: true,
    read_only: false,
  };
}

function record(id: string) {
  return useHubs.getState().hubs.find((h) => h.id === id);
}

beforeEach(async () => {
  await resetStores();
  queryClient.clear();
  fetchMock.mockReset();
  (globalThis as { fetch: unknown }).fetch = fetchMock;
});

afterEach(() => {
  jest.useRealTimers();
  jest.restoreAllMocks();
});

describe('hubQueryKey', () => {
  it('prefixes every key with the hub id', () => {
    expect(hubQueryKey('h1', 'overview')).toEqual(['hub', 'h1', 'overview']);
    expect(hubQueryKey('h1', 'device', 12, { range: '1h' })).toEqual(['hub', 'h1', 'device', 12, { range: '1h' }]);
  });
});

describe('queryClient', () => {
  it('does not retry 4xx answers and retries the rest twice', () => {
    const retry = queryClient.getDefaultOptions().queries?.retry as (n: number, e: unknown) => boolean;
    expect(queryClient.getDefaultOptions().queries?.staleTime).toBe(10_000);
    expect(retry(0, new ApiError({ kind: 'http', status: 404 }))).toBe(false);
    expect(retry(0, new ApiError({ kind: 'http', status: 503 }))).toBe(true);
    expect(retry(1, new ApiError({ kind: 'network' }))).toBe(true);
    expect(retry(2, new ApiError({ kind: 'timeout' }))).toBe(false);
  });
});

describe('apiForHub', () => {
  it('sends the hub token to the hub address', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock.mockResolvedValue(fakeResponse(200, { ok: true }));

    await apiForHub(hub).get('/api/v1/me');

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe('https://mon.example.com/api/v1/me');
    expect(init.headers.Authorization).toBe(`Bearer ${mobileToken('a')}`);
  });

  it('reuses the client of a hub', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    expect(apiForHub(hub)).toBe(apiForHub(hub));
    expect(apiForHub({ id: hub.id, baseUrl: 'https://other.example.com' })).not.toBe(apiForHub(hub));
  });

  it('signs the hub out on 401 and drops its cached data only', async () => {
    const a = await useHubs.getState().addHub(newHub('https://a.example.com'));
    const b = await useHubs.getState().addHub(newHub('https://b.example.com'));
    queryClient.setQueryData(hubQueryKey(a.id, 'overview'), { n: 1 });
    queryClient.setQueryData(hubQueryKey(b.id, 'overview'), { n: 2 });
    fetchMock.mockResolvedValue(fakeResponse(401, { error: { code: 'unauthorized', message: 'revoked' } }));

    await expect(apiForHub(a).get('/api/v1/me')).rejects.toMatchObject({ status: 401, code: 'unauthorized' });
    await act(async () => undefined);

    expect(record(a.id)?.signedOut).toBe(true);
    expect(await getHubToken(a.id)).toBeNull();
    expect(queryClient.getQueryData(hubQueryKey(a.id, 'overview'))).toBeUndefined();
    expect(queryClient.getQueryData(hubQueryKey(b.id, 'overview'))).toEqual({ n: 2 });
  });

  // Preflight C1: add -> sign out -> add again -> the old token's 401 arrives.
  it('keeps a newer session when a 401 for an older token arrives late', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    let answer: (value: unknown) => void = () => undefined;
    fetchMock.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
    const old = apiForHub(hub).get('/api/v1/overview').catch((e: unknown) => e);
    await act(async () => undefined);

    await useHubs.getState().signOutHub(hub.id);
    await useHubs.getState().addHub(newHub('https://mon.example.com', 'b'));
    answer(fakeResponse(401, { error: { code: 'unauthorized', message: 'revoked' } }));
    expect(await old).toMatchObject({ status: 401 });
    await act(async () => undefined);

    expect(record(hub.id)?.signedOut).toBe(false);
    expect(await getHubToken(hub.id)).toBe(mobileToken('b'));
    expect(await loadTokens(hub.id)).toEqual(newHub('x', 'b').tokens);
  });

  it('drops cached data when a hub is removed', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    queryClient.setQueryData(hubQueryKey(hub.id, 'overview'), { n: 1 });
    await useHubs.getState().removeHub(hub.id);
    expect(queryClient.getQueryData(hubQueryKey(hub.id, 'overview'))).toBeUndefined();
  });
});

describe('publicApi', () => {
  it('sends no token', async () => {
    fetchMock.mockResolvedValue(fakeResponse(200, {}));
    await publicApi('https://mon.example.com/').post('/api/v1/mobile/login', { username: 'a' });
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe('https://mon.example.com/api/v1/mobile/login');
    expect(init.headers.Authorization).toBeUndefined();
  });
});

describe('useApi', () => {
  it('is null without a usable hub and a client otherwise', async () => {
    const empty = await renderHook(() => useApi());
    expect(empty.result.current).toBeNull();
    await empty.unmount();

    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    const active = await renderHook(() => useApi());
    expect(active.result.current?.baseUrl).toBe('https://mon.example.com');
    await active.unmount();

    await useHubs.getState().signOutHub(hub.id);
    const signedOut = await renderHook(() => useApi());
    expect(signedOut.result.current).toBeNull();
  });
});

// Preflight C2 and p4-03 preflight C2: revoke on the hub first, report failures.
describe('forgetHub', () => {
  it('revokes the phone on the hub with its token, then removes the hub', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    fetchMock.mockResolvedValue(fakeResponse(204));

    await expect(forgetHub(hub.id)).resolves.toEqual({ outcome: 'revoked', error: null });

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe('https://mon.example.com/api/v1/mobile/self');
    expect(init.method).toBe('DELETE');
    expect(init.headers.Authorization).toBe(`Bearer ${mobileToken('a')}`);
    expect(useHubs.getState().hubs).toEqual([]);
    expect(await loadTokens(hub.id)).toBeNull();
  });

  it('counts a 401 as already revoked', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock.mockResolvedValue(fakeResponse(401, { error: { code: 'unauthorized', message: 'revoked' } }));
    await expect(forgetHub(hub.id)).resolves.toEqual({ outcome: 'revoked', error: null });
    expect(useHubs.getState().hubs).toEqual([]);
  });

  it('removes the hub locally but reports a failed revoke', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock.mockResolvedValue(fakeResponse(503, { error: { code: 'internal', message: 'down' } }));

    const result = await forgetHub(hub.id);

    expect(result.outcome).toBe('failed');
    expect(result.error).toMatchObject({ kind: 'http', status: 503 });
    expect(useHubs.getState().hubs).toEqual([]);
    expect(await loadTokens(hub.id)).toBeNull();
  });

  it('reports a network failure', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock.mockRejectedValue(new Error('offline'));
    const result = await forgetHub(hub.id);
    expect(result.outcome).toBe('failed');
    expect(result.error).toMatchObject({ kind: 'network' });
    expect(useHubs.getState().hubs).toEqual([]);
  });

  it('gives up on the hub after 5 seconds', async () => {
    jest.useFakeTimers();
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock.mockImplementation(
      (_url: string, init: { signal: AbortSignal }) =>
        new Promise((_resolve, reject) => init.signal.addEventListener('abort', () => reject(new Error('aborted')))),
    );

    const pending = forgetHub(hub.id);
    await jest.advanceTimersByTimeAsync(4999);
    expect(record(hub.id)).toBeDefined();
    await jest.advanceTimersByTimeAsync(1);

    const result = await pending;
    expect(result.outcome).toBe('failed');
    expect(result.error).toMatchObject({ kind: 'timeout' });
    expect(useHubs.getState().hubs).toEqual([]);
  });

  it('does not call the hub for a signed-out hub', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    await useHubs.getState().signOutHub(hub.id);
    await expect(forgetHub(hub.id)).resolves.toEqual({ outcome: 'no_session', error: null });
    expect(fetchMock).not.toHaveBeenCalled();
    expect(useHubs.getState().hubs).toEqual([]);
  });

  it('ignores unknown hubs', async () => {
    await expect(forgetHub('missing')).resolves.toEqual({ outcome: 'no_session', error: null });
    expect(fetchMock).not.toHaveBeenCalled();
  });
});

describe('addHubSession', () => {
  it('adds a new hub without calling it', async () => {
    const { hub, revoke } = await addHubSession(newHub('https://mon.example.com'));
    expect(revoke).toEqual({ outcome: 'no_session', error: null });
    expect(fetchMock).not.toHaveBeenCalled();
    expect(useHubs.getState().activeHubId).toBe(hub.id);
  });

  it('revokes the previous session when the same address is paired again', async () => {
    const first = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    fetchMock.mockResolvedValue(fakeResponse(204));

    const { hub, revoke } = await addHubSession(newHub('https://mon.example.com', 'b'));

    expect(revoke).toEqual({ outcome: 'revoked', error: null });
    expect(hub.id).toBe(first.id);
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe('https://mon.example.com/api/v1/mobile/self');
    expect(init.method).toBe('DELETE');
    expect(init.headers.Authorization).toBe(`Bearer ${mobileToken('a')}`);
    expect(await getHubToken(hub.id)).toBe(mobileToken('b'));
  });

  it('keeps the new session when the old one was already revoked', async () => {
    await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    fetchMock.mockResolvedValue(fakeResponse(401, { error: { code: 'unauthorized', message: 'revoked' } }));

    const { hub, revoke } = await addHubSession(newHub('https://mon.example.com', 'b'));
    await act(async () => undefined);

    expect(revoke.outcome).toBe('revoked');
    expect(record(hub.id)?.signedOut).toBe(false);
    expect(await loadTokens(hub.id)).toEqual(newHub('x', 'b').tokens);
  });

  it('keeps the new session and reports a failed revoke', async () => {
    await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    fetchMock.mockRejectedValue(new Error('offline'));

    const { hub, revoke } = await addHubSession(newHub('https://mon.example.com', 'b'));

    expect(revoke.outcome).toBe('failed');
    expect(revoke.error).toMatchObject({ kind: 'network' });
    expect(record(hub.id)?.signedOut).toBe(false);
    expect(await getHubToken(hub.id)).toBe(mobileToken('b'));
  });

  it('has nothing to revoke when the old session is signed out', async () => {
    const first = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    await useHubs.getState().signOutHub(first.id);
    const { revoke } = await addHubSession(newHub('https://mon.example.com', 'b'));
    expect(revoke.outcome).toBe('no_session');
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it('does not revoke anything when saving the new session fails', async () => {
    const first = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    const SecureStore = jest.requireMock('expo-secure-store') as { setItemAsync: jest.Mock };
    SecureStore.setItemAsync.mockRejectedValueOnce(new Error('keychain unavailable'));

    await expect(addHubSession(newHub('https://mon.example.com', 'b'))).rejects.toThrow('keychain');

    expect(fetchMock).not.toHaveBeenCalled();
    expect(await getHubToken(first.id)).toBe(mobileToken('a'));
  });
});

// Preflight B5: the role is otherwise written only once, at pairing.
describe('refreshHubUser', () => {
  it('stores the user and role the hub reports', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock.mockResolvedValue(fakeResponse(200, me('viewer', 1, 'renamed')));

    await expect(refreshHubUser(hub)).resolves.toEqual({ id: 1, username: 'renamed', role: 'viewer' });

    expect(fetchMock.mock.calls[0][0]).toBe('https://mon.example.com/api/v1/me');
    expect(record(hub.id)?.user).toEqual({ id: 1, username: 'renamed', role: 'viewer' });
  });

  it('leaves the record alone when nothing changed', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    const before = record(hub.id);
    fetchMock.mockResolvedValue(fakeResponse(200, me('admin')));
    await refreshHubUser(hub);
    expect(record(hub.id)).toBe(before);
  });

  it('ignores an answer for another user', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock.mockResolvedValue(fakeResponse(200, me('viewer', 2, 'someone')));
    await expect(refreshHubUser(hub)).resolves.toBeNull();
    expect(record(hub.id)?.user.role).toBe('admin');
  });

  it('ignores bad answers and errors', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock.mockResolvedValueOnce(fakeResponse(200, me('root')));
    await expect(refreshHubUser(hub)).resolves.toBeNull();
    fetchMock.mockRejectedValueOnce(new Error('offline'));
    await expect(refreshHubUser(hub)).resolves.toBeNull();
    expect(record(hub.id)?.user.role).toBe('admin');
  });

  it('shares one request between concurrent callers', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock.mockResolvedValue(fakeResponse(200, me('operator')));
    const [one, two] = await Promise.all([refreshHubUser(hub), refreshHubUser(hub)]);
    expect(one).toEqual(two);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it('runs when a request is refused with 403 forbidden', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock
      .mockResolvedValueOnce(fakeResponse(403, { error: { code: 'forbidden', message: 'needs operator' } }))
      .mockResolvedValueOnce(fakeResponse(200, me('viewer')));

    await expect(apiForHub(hub).post('/api/v1/alerts/1/ack')).rejects.toMatchObject({ status: 403 });
    await act(async () => undefined);

    expect(fetchMock).toHaveBeenCalledTimes(2);
    expect(fetchMock.mock.calls[1][0]).toBe('https://mon.example.com/api/v1/me');
    expect(record(hub.id)?.user.role).toBe('viewer');
  });

  it('does not run for other 403 answers', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock.mockResolvedValue(fakeResponse(403, { error: { code: 'password_change_required', message: 'x' } }));
    await expect(apiForHub(hub).get('/api/v1/overview')).rejects.toMatchObject({ status: 403 });
    await act(async () => undefined);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});

describe('useHubUserSync', () => {
  let appStateListener: ((next: AppStateStatus) => void) | null = null;

  beforeEach(() => {
    appStateListener = null;
    jest.spyOn(AppState, 'addEventListener').mockImplementation((_type, listener) => {
      appStateListener = listener as (next: AppStateStatus) => void;
      return { remove: jest.fn() } as never;
    });
  });

  it('refreshes the active hub user on start and after the app was in the background', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock.mockResolvedValue(fakeResponse(200, me('operator')));

    await renderHook(() => useHubUserSync());
    await act(async () => undefined);
    expect(fetchMock).toHaveBeenCalledTimes(1);
    expect(record(hub.id)?.user.role).toBe('operator');

    await act(async () => appStateListener?.('inactive'));
    await act(async () => appStateListener?.('active'));
    expect(fetchMock).toHaveBeenCalledTimes(1);

    await act(async () => appStateListener?.('background'));
    await act(async () => appStateListener?.('active'));
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('does nothing without a signed-in hub', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    await useHubs.getState().signOutHub(hub.id);
    await renderHook(() => useHubUserSync());
    await act(async () => appStateListener?.('background'));
    await act(async () => appStateListener?.('active'));
    expect(fetchMock).not.toHaveBeenCalled();
  });
});
