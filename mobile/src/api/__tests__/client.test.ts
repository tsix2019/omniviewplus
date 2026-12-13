import {
  buildUrl,
  createApiClient,
  TOKEN_READ_TIMEOUT_MS,
  trimBaseUrl,
  type FetchLike,
  type HttpRequestInit,
  type HttpResponse,
} from '../client';
import { ApiError } from '../errors';

function fakeResponse(status: number, body?: unknown, headers: Record<string, string> = {}): HttpResponse {
  const lower: Record<string, string> = {};
  for (const [key, value] of Object.entries(headers)) lower[key.toLowerCase()] = value;
  return {
    status,
    headers: { get: (name) => lower[name.toLowerCase()] ?? null },
    text: async () => (body === undefined ? '' : typeof body === 'string' ? body : JSON.stringify(body)),
  };
}

function recorder(response: HttpResponse) {
  const calls: { url: string; init: HttpRequestInit }[] = [];
  const fetchImpl: FetchLike = async (url, init) => {
    calls.push({ url, init });
    return response;
  };
  return { calls, fetchImpl };
}

describe('buildUrl', () => {
  it('joins the base and the path and drops trailing slashes', () => {
    expect(trimBaseUrl('https://hub.example.com///')).toBe('https://hub.example.com');
    expect(buildUrl('https://hub.example.com/', '/api/v1/me')).toBe('https://hub.example.com/api/v1/me');
    expect(buildUrl('https://hub.example.com/ovp', 'api/v1/me')).toBe('https://hub.example.com/ovp/api/v1/me');
  });

  it('encodes the query, repeats arrays and skips empty values', () => {
    expect(
      buildUrl('http://h', '/x', { metric: ['cpu', 'mem'], label: '', from: 5, skip: undefined, none: null, ok: true }),
    ).toBe('http://h/x?metric=cpu&metric=mem&label=&from=5&ok=true');
    expect(buildUrl('http://h', '/x', { topics: 'overview,device:12' })).toBe('http://h/x?topics=overview%2Cdevice%3A12');
  });
});

describe('createApiClient', () => {
  afterEach(() => {
    jest.useRealTimers();
  });

  it('sends the bearer token and returns the parsed body', async () => {
    const { calls, fetchImpl } = recorder(fakeResponse(200, { user: { id: 1 } }));
    const api = createApiClient({ baseUrl: 'https://hub.example.com/', getToken: async () => 'ovp_mob_abc', fetchImpl });

    const body = await api.get<{ user: { id: number } }>('/api/v1/me', { query: { a: 1 } });

    expect(body).toEqual({ user: { id: 1 } });
    expect(calls).toHaveLength(1);
    expect(calls[0].url).toBe('https://hub.example.com/api/v1/me?a=1');
    expect(calls[0].init.method).toBe('GET');
    expect(calls[0].init.headers).toEqual({ Accept: 'application/json', Authorization: 'Bearer ovp_mob_abc' });
    expect(calls[0].init.body).toBeUndefined();
  });

  it('never sends or stores cookies: the hub authenticates the phone by its bearer token', async () => {
    const { calls, fetchImpl } = recorder(fakeResponse(200, {}));
    const api = createApiClient({ baseUrl: 'https://hub.example.com', getToken: () => 'ovp_mob_abc', fetchImpl });
    await api.get('/a');
    await api.post('/b', { x: 1 }, { auth: false });
    expect(calls.map((c) => c.init.credentials)).toEqual(['omit', 'omit']);
  });

  it('passes credentials: omit to the platform fetch by default', async () => {
    const realFetch = global.fetch;
    const spy = jest.fn(async () => fakeResponse(200, {}));
    global.fetch = spy as unknown as typeof fetch;
    try {
      await createApiClient({ baseUrl: 'https://hub.example.com' }).get('/a');
      expect(spy).toHaveBeenCalledWith('https://hub.example.com/a', expect.objectContaining({ credentials: 'omit' }));
    } finally {
      global.fetch = realFetch;
    }
  });

  it('refuses redirects by default, so a token or password never follows one (review I2)', async () => {
    const { calls, fetchImpl } = recorder(fakeResponse(200, {}));
    const api = createApiClient({ baseUrl: 'https://hub.example.com', getToken: () => 'ovp_mob_abc', fetchImpl });
    await api.get('/a');
    await api.post('/api/v1/mobile/login', { username: 'u', password: 'p' }, { auth: false });
    await api.put('/api/v1/mobile/push', {});
    await api.delete('/api/v1/mobile/self');
    await api.get('/b', { redirect: 'follow' });
    expect(calls.map((c) => c.init.redirect)).toEqual(['error', 'error', 'error', 'error', 'follow']);
  });

  it('passes redirect: error to the platform fetch by default', async () => {
    const realFetch = global.fetch;
    const spy = jest.fn(async () => fakeResponse(200, {}));
    global.fetch = spy as unknown as typeof fetch;
    try {
      await createApiClient({ baseUrl: 'https://hub.example.com' }).get('/a');
      expect(spy).toHaveBeenCalledWith('https://hub.example.com/a', expect.objectContaining({ redirect: 'error' }));
    } finally {
      global.fetch = realFetch;
    }
  });

  it('reports a refused redirect as redirected, not as a network failure', async () => {
    // expo/fetch's message when redirect is 'error' (FetchRedirectException).
    const fetchImpl: FetchLike = async () => {
      throw new Error("fetch failed: Redirect is not allowed when redirect mode is 'error'");
    };
    const api = createApiClient({ baseUrl: 'https://hub.example.com', fetchImpl });
    await expect(api.get('/x')).rejects.toMatchObject({ kind: 'bad_response', code: 'redirected' });
  });

  it('treats a 3xx answer handed back by the platform as a redirect', async () => {
    const onUnauthorized = jest.fn();
    for (const status of [301, 302, 307, 308]) {
      const { fetchImpl } = recorder(fakeResponse(status, '', { Location: 'http://elsewhere.example/' }));
      const api = createApiClient({ baseUrl: 'https://hub.example.com', getToken: () => 'ovp_mob_abc', onUnauthorized, fetchImpl });
      await expect(api.get('/x')).rejects.toMatchObject({ kind: 'bad_response', code: 'redirected', status });
    }
    expect(onUnauthorized).not.toHaveBeenCalled();
  });

  describe('reading the token (review I3)', () => {
    it('gives up on a token read that never settles: a timeout, no request and no sign-out', async () => {
      jest.useFakeTimers();
      const { calls, fetchImpl } = recorder(fakeResponse(200, {}));
      const onUnauthorized = jest.fn();
      const api = createApiClient({
        baseUrl: 'http://h',
        getToken: () => new Promise<string | null>(() => undefined),
        onUnauthorized,
        fetchImpl,
      });
      const outcome = api.get('/x').catch((e: unknown) => e);
      await jest.advanceTimersByTimeAsync(TOKEN_READ_TIMEOUT_MS - 1);
      let settled = false;
      void outcome.then(() => {
        settled = true;
      });
      await Promise.resolve();
      expect(settled).toBe(false);
      await jest.advanceTimersByTimeAsync(1);
      const error = await outcome;
      expect(error).toBeInstanceOf(ApiError);
      expect(error).toMatchObject({ kind: 'timeout', code: 'timeout' });
      expect(calls).toHaveLength(0);
      expect(onUnauthorized).not.toHaveBeenCalled();
      expect(jest.getTimerCount()).toBe(0);
    });

    it('is bounded by a shorter request timeout too', async () => {
      jest.useFakeTimers();
      const { fetchImpl } = recorder(fakeResponse(200, {}));
      const api = createApiClient({ baseUrl: 'http://h', getToken: () => new Promise<string>(() => undefined), fetchImpl });
      const outcome = api.get('/x', { timeoutMs: 1000 }).catch((e: unknown) => e);
      await jest.advanceTimersByTimeAsync(1000);
      expect(await outcome).toMatchObject({ kind: 'timeout' });
    });

    it('stops waiting for the token when the caller aborts', async () => {
      const { calls, fetchImpl } = recorder(fakeResponse(200, {}));
      const api = createApiClient({ baseUrl: 'http://h', getToken: () => new Promise<string>(() => undefined), fetchImpl });
      const controller = new AbortController();
      const outcome = api.get('/x', { signal: controller.signal }).catch((e: unknown) => e);
      await Promise.resolve();
      controller.abort();
      expect(await outcome).toMatchObject({ kind: 'aborted' });
      expect(calls).toHaveLength(0);
    });

    it('sends the token when the read settles in time', async () => {
      jest.useFakeTimers();
      const { calls, fetchImpl } = recorder(fakeResponse(200, {}));
      const api = createApiClient({
        baseUrl: 'http://h',
        getToken: () => new Promise<string>((resolve) => setTimeout(() => resolve('ovp_mob_abc'), 4000)),
        fetchImpl,
      });
      const outcome = api.get('/x');
      await jest.advanceTimersByTimeAsync(4000);
      await outcome;
      expect(calls[0].init.headers.Authorization).toBe('Bearer ovp_mob_abc');
      expect(jest.getTimerCount()).toBe(0);
    });
  });

  it('sends no Authorization header without a token or with auth: false', async () => {
    const { calls, fetchImpl } = recorder(fakeResponse(200, {}));
    await createApiClient({ baseUrl: 'http://h', getToken: () => null, fetchImpl }).get('/a');
    await createApiClient({ baseUrl: 'http://h', getToken: () => 'ovp_mob_abc', fetchImpl }).get('/b', { auth: false });
    await createApiClient({ baseUrl: 'http://h', fetchImpl }).get('/c');
    for (const call of calls) expect(call.init.headers.Authorization).toBeUndefined();
  });

  it('serializes a JSON body', async () => {
    const { calls, fetchImpl } = recorder(fakeResponse(200, { ok: true }));
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    await api.post('/api/v1/mobile/login', { username: 'a', password: 'b' }, { auth: false });
    expect(calls[0].init.method).toBe('POST');
    expect(calls[0].init.headers['Content-Type']).toBe('application/json');
    expect(calls[0].init.body).toBe('{"username":"a","password":"b"}');
  });

  it('returns undefined for 204', async () => {
    const { calls, fetchImpl } = recorder(fakeResponse(204));
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    await expect(api.delete('/api/v1/mobile/self')).resolves.toBeUndefined();
    expect(calls[0].init.method).toBe('DELETE');
  });

  it('maps a server error to ApiError', async () => {
    const { fetchImpl } = recorder(fakeResponse(404, { error: { code: 'not_found', message: 'no such device' } }));
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    const err = await api.get('/api/v1/devices/9').catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ kind: 'http', status: 404, code: 'not_found', message: 'no such device', retryAfter: null });
  });

  it('uses http_<status> when the error body is not the hub format', async () => {
    const { fetchImpl } = recorder(fakeResponse(502, '<html>bad gateway</html>'));
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    await expect(api.get('/x')).rejects.toMatchObject({ kind: 'http', status: 502, code: 'http_502' });
  });

  it('reads Retry-After', async () => {
    const { fetchImpl } = recorder(
      fakeResponse(429, { error: { code: 'locked', message: 'too many attempts' } }, { 'Retry-After': '120' }),
    );
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    await expect(api.post('/api/v1/mobile/login', {}, { auth: false })).rejects.toMatchObject({
      code: 'locked',
      status: 429,
      retryAfter: 120,
    });
  });

  it('ignores a Retry-After that is not a positive number of seconds', async () => {
    for (const value of ['0', '-5', 'Wed, 21 Oct 2026 07:28:00 GMT', '']) {
      const { fetchImpl } = recorder(fakeResponse(429, { error: { code: 'rate_limited', message: 'slow down' } }, { 'Retry-After': value }));
      const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
      await expect(api.get('/x')).rejects.toMatchObject({ code: 'rate_limited', retryAfter: null });
    }
  });

  it('calls onUnauthorized with the sent token, only when a token was sent', async () => {
    const { fetchImpl } = recorder(fakeResponse(401, { error: { code: 'unauthorized', message: 'sign in' } }));
    const onUnauthorized = jest.fn();

    const withToken = createApiClient({ baseUrl: 'http://h', getToken: () => 'ovp_mob_abc', onUnauthorized, fetchImpl });
    await expect(withToken.get('/api/v1/me')).rejects.toMatchObject({ status: 401, code: 'unauthorized' });
    expect(onUnauthorized).toHaveBeenCalledTimes(1);
    // Preflight C1: the callback learns which token failed, so a late 401 for
    // an old token cannot sign out a newer session of the same hub.
    expect(onUnauthorized).toHaveBeenCalledWith('ovp_mob_abc');

    await expect(withToken.post('/api/v1/mobile/login', {}, { auth: false })).rejects.toMatchObject({ status: 401 });
    const noToken = createApiClient({ baseUrl: 'http://h', getToken: () => null, onUnauthorized, fetchImpl });
    await expect(noToken.get('/api/v1/me')).rejects.toMatchObject({ status: 401 });
    expect(onUnauthorized).toHaveBeenCalledTimes(1);
  });

  it('still rejects with the 401 ApiError when onUnauthorized throws', async () => {
    const { fetchImpl } = recorder(fakeResponse(401, { error: { code: 'unauthorized', message: 'sign in' } }));
    const onUnauthorized = jest.fn(() => {
      throw new Error('secure store failed');
    });
    const api = createApiClient({ baseUrl: 'http://h', getToken: () => 'ovp_mob_abc', onUnauthorized, fetchImpl });
    const err = await api.get('/api/v1/me').catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ status: 401, code: 'unauthorized' });
    expect(onUnauthorized).toHaveBeenCalledTimes(1);
  });

  it('reports a network failure', async () => {
    const fetchImpl: FetchLike = async () => {
      throw new TypeError('Network request failed');
    };
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    await expect(api.get('/x')).rejects.toMatchObject({ kind: 'network', status: 0, code: 'network_error' });
  });

  it('reports a 2xx body that is not JSON', async () => {
    const { fetchImpl } = recorder(fakeResponse(200, '<!doctype html>'));
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    await expect(api.get('/x')).rejects.toMatchObject({ kind: 'bad_response', code: 'bad_response' });
  });

  it('times out', async () => {
    jest.useFakeTimers();
    const fetchImpl: FetchLike = (_url, init) =>
      new Promise<HttpResponse>((_resolve, reject) => {
        init.signal?.addEventListener('abort', () => reject(new Error('aborted')));
      });
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl, timeoutMs: 5000 });
    const outcome = api.get('/x').catch((e: unknown) => e);
    await jest.advanceTimersByTimeAsync(5000);
    expect(await outcome).toMatchObject({ kind: 'timeout', code: 'timeout' });
  });

  it('reports a caller abort', async () => {
    const fetchImpl: FetchLike = (_url, init) =>
      new Promise<HttpResponse>((_resolve, reject) => {
        init.signal?.addEventListener('abort', () => reject(new Error('aborted')));
      });
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    const controller = new AbortController();
    const outcome = api.get('/x', { signal: controller.signal }).catch((e: unknown) => e);
    await Promise.resolve();
    controller.abort();
    expect(await outcome).toMatchObject({ kind: 'aborted', code: 'aborted' });
  });
});
