import { createHash } from 'node:crypto';

import { fetch as expoFetch } from 'expo/fetch';

import {
  APK_TIMEOUTS,
  downloadToStorage,
  guardedFetcher,
  MAX_REDIRECTS,
  SMALL_FILE_TIMEOUTS,
  timedFetcher,
  type RawFetch,
  type SignalFetch,
  type UpdateStorage,
} from '../download';
import { fetchBytes, fetchLatestRelease, MAX_SUMS_BYTES, ReleaseError, type FetchResponse } from '../release';

const GH = 'https://github.com/tsix2019/omniviewplus/releases/download/v0.6.0/OmniViewPlus_0.6.0_android.apk';
const STORAGE_HOST = 'https://release-assets.githubusercontent.com/blob?sig=1';

interface Served {
  status?: number;
  location?: string;
  contentLength?: string;
  chunks?: Uint8Array[];
  /** Throw from read() after the chunks. */
  failRead?: boolean;
}

function response(s: Served): FetchResponse & { cancel: jest.Mock } {
  const chunks = s.chunks ?? []; // consumed in place, so a test can see what was never read
  const cancel = jest.fn(async () => undefined);
  const status = s.status ?? 200;
  const headers: Record<string, string> = {};
  if (s.location !== undefined) headers.location = s.location;
  if (s.contentLength !== undefined) headers['content-length'] = s.contentLength;
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: { get: (name: string) => headers[name.toLowerCase()] ?? null },
    body: {
      getReader: () => ({
        read: async () => {
          const value = chunks.shift();
          if (value !== undefined) return { done: false, value };
          if (s.failRead) throw new Error('connection reset');
          return { done: true };
        },
        cancel,
      }),
    },
    arrayBuffer: async () => {
      throw new Error('the download must stream');
    },
    cancel,
  };
}

/** A raw fetch that serves `routes` by URL and records every request. */
function server(routes: Record<string, Served>) {
  const raw = jest.fn(async (url: string, init: Parameters<RawFetch>[1]) => {
    expect(init.redirect).toBe('manual');
    expect(init.credentials).toBe('omit');
    const route = routes[url];
    if (route === undefined) throw new Error(`unexpected request to ${url}`);
    return response(route);
  });
  return raw as jest.Mock & RawFetch;
}

function memoryStorage() {
  const files = new Map<string, { bytes: number[]; closed: boolean; deleted: boolean }>();
  const storage: UpdateStorage & { clear: jest.Mock } = {
    create: (name: string) => {
      const entry = { bytes: [] as number[], closed: false, deleted: false };
      files.set(name, entry);
      return {
        contentUri: `content://test/${name}`,
        write: async (chunk: Uint8Array) => {
          if (entry.closed) throw new Error('write after close');
          entry.bytes.push(...chunk);
        },
        close: () => {
          entry.closed = true;
        },
        delete: () => {
          entry.closed = true;
          entry.deleted = true;
          entry.bytes = [];
        },
        sha256: async () => createHash('sha256').update(Uint8Array.from(entry.bytes)).digest('hex'),
      };
    },
    clear: jest.fn(),
  };
  return { storage, files };
}

const bytes = (text: string) => new TextEncoder().encode(text);

describe('guardedFetcher', () => {
  it('follows GitHub to its storage host and sends only the User-Agent', async () => {
    const raw = server({
      [GH]: { status: 302, location: STORAGE_HOST },
      [STORAGE_HOST]: { chunks: [bytes('apk')] },
    });
    const res = await guardedFetcher(raw)(GH, { headers: { 'User-Agent': 'OmniViewPlus' } });
    expect(res.status).toBe(200);
    expect(raw).toHaveBeenCalledTimes(2);
    for (const call of raw.mock.calls) expect(call[1].headers).toEqual({ 'User-Agent': 'OmniViewPlus' });
    // Ends the transfer and with it the request's timers.
    await res.body?.getReader().cancel();
  });

  it('never contacts a host outside GitHub and the starting origin', async () => {
    const raw = server({ [GH]: { status: 302, location: 'https://evil.example/app.apk' } });
    await expect(guardedFetcher(raw)(GH)).rejects.toMatchObject({ reason: 'bad_response' });
    expect(raw).toHaveBeenCalledTimes(1);
  });

  it('refuses a mirror that redirects to a third host', async () => {
    const start = `https://mirror.example.com/${GH}`;
    const raw = server({ [start]: { status: 301, location: 'https://cdn.example.net/app.apk' } });
    await expect(guardedFetcher(raw)(start)).rejects.toBeInstanceOf(ReleaseError);
    expect(raw).toHaveBeenCalledTimes(1);
  });

  it('refuses a redirect without a usable Location and stops after ten redirects', async () => {
    await expect(guardedFetcher(server({ [GH]: { status: 302 } }))(GH)).rejects.toMatchObject({
      reason: 'bad_response',
    });
    const loop = server({ [GH]: { status: 307, location: GH } });
    await expect(guardedFetcher(loop)(GH)).rejects.toMatchObject({ reason: 'bad_response' });
    expect(loop).toHaveBeenCalledTimes(MAX_REDIRECTS + 1);
  });

  it('refuses a start URL that is not http(s) or carries credentials', async () => {
    const raw = server({});
    await expect(guardedFetcher(raw)('https://user:pw@github.com/x')).rejects.toMatchObject({
      reason: 'bad_response',
    });
    expect(raw).not.toHaveBeenCalled();
  });

  it('caps SHA256SUMS through Task 4 fetchBytes', async () => {
    const raw = server({ [GH]: { chunks: [new Uint8Array(MAX_SUMS_BYTES + 1)] } });
    await expect(fetchBytes(GH, MAX_SUMS_BYTES, guardedFetcher(raw))).rejects.toMatchObject({
      reason: 'bad_response',
    });
  });

  it('uses expo/fetch with manual redirects, no cookies and an abort signal by default', async () => {
    (expoFetch as unknown as jest.Mock).mockResolvedValueOnce(response({ chunks: [bytes('x')] }));
    const res = await guardedFetcher()(GH, { headers: { 'User-Agent': 'OmniViewPlus' } });
    expect(expoFetch).toHaveBeenCalledWith(GH, {
      headers: { 'User-Agent': 'OmniViewPlus' },
      redirect: 'manual',
      credentials: 'omit',
      signal: expect.any(AbortSignal),
    });
    // Reading to the end stops the timers.
    const reader = res.body!.getReader();
    while (!(await reader.read()).done);
  });
});

describe('downloadToStorage', () => {
  it('streams the file into app storage', async () => {
    const { storage, files } = memoryStorage();
    const raw = server({
      [GH]: { status: 302, location: STORAGE_HOST },
      [STORAGE_HOST]: { chunks: [bytes('fake '), bytes('apk')] },
    });
    const file = await downloadToStorage(GH, 'app.apk', 100, { fetcher: guardedFetcher(raw), storage });
    expect(file.contentUri).toBe('content://test/app.apk');
    expect(await file.sha256()).toBe(createHash('sha256').update('fake apk').digest('hex'));
    expect(files.get('app.apk')).toMatchObject({ closed: true, deleted: false });
  });

  it('refuses a declared size over the cap before creating the file', async () => {
    const { storage, files } = memoryStorage();
    const raw = server({ [GH]: { contentLength: '101', chunks: [bytes('x')] } });
    await expect(downloadToStorage(GH, 'app.apk', 100, { fetcher: guardedFetcher(raw), storage })).rejects.toBeInstanceOf(
      ReleaseError,
    );
    expect(files.size).toBe(0);
  });

  it('stops at the first chunk past the cap and deletes the partial file', async () => {
    const { storage, files } = memoryStorage();
    const served = { chunks: [new Uint8Array(60), new Uint8Array(60), new Uint8Array(60)] };
    const res = response(served);
    const fetcher = jest.fn(async () => res);
    await expect(downloadToStorage(GH, 'app.apk', 100, { fetcher, storage })).rejects.toMatchObject({
      reason: 'bad_response',
    });
    expect(res.cancel).toHaveBeenCalled();
    expect(files.get('app.apk')).toMatchObject({ closed: true, deleted: true });
    expect(served.chunks).toHaveLength(1); // the third chunk was never read
  });

  it('deletes the partial file when the connection fails', async () => {
    const { storage, files } = memoryStorage();
    const raw = server({ [GH]: { chunks: [bytes('half')], failRead: true } });
    await expect(downloadToStorage(GH, 'app.apk', 100, { fetcher: guardedFetcher(raw), storage })).rejects.toMatchObject(
      { reason: 'network' },
    );
    expect(files.get('app.apk')).toMatchObject({ closed: true, deleted: true });
  });

  it('refuses a non-2xx answer and a body that cannot stream', async () => {
    const { storage, files } = memoryStorage();
    await expect(
      downloadToStorage(GH, 'app.apk', 100, { fetcher: guardedFetcher(server({ [GH]: { status: 404 } })), storage }),
    ).rejects.toMatchObject({ reason: 'network' });
    const noBody = { ...response({}), body: null };
    await expect(downloadToStorage(GH, 'app.apk', 100, { fetcher: async () => noBody, storage })).rejects.toMatchObject({
      reason: 'bad_response',
    });
    expect(files.size).toBe(0);
  });

  it('never puts the URL into the error message (preflight B8)', async () => {
    const { storage } = memoryStorage();
    const start = 'https://mirror.example.com/secret-path/x.apk';
    const err = await downloadToStorage(start, 'app.apk', 100, {
      fetcher: guardedFetcher(server({ [start]: { status: 302, location: 'https://evil.example/token123' } })),
      storage,
    }).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ReleaseError);
    expect(String((err as Error).message)).not.toMatch(/secret-path|evil|token123/);
  });
});

/** A reader whose read() never settles until the signal aborts (if the fake honours it at all). */
function stalled(afterChunks: Uint8Array[] = []): FetchResponse & { cancel: jest.Mock } {
  return { ...response({}), ...stallingBody(afterChunks) };
}

function stallingBody(chunks: Uint8Array[]) {
  const cancel = jest.fn(async () => undefined);
  return {
    cancel,
    body: {
      getReader: () => ({
        read: () => {
          const value = chunks.shift();
          return value !== undefined ? Promise.resolve({ done: false, value }) : new Promise<never>(() => undefined);
        },
        cancel,
      }),
    },
  };
}

describe('timeouts (review I1)', () => {
  beforeEach(() => {
    jest.useFakeTimers();
  });
  afterEach(() => {
    jest.useRealTimers();
  });

  it('gives up when no bytes arrive for the idle timeout and aborts the request', async () => {
    let signal: AbortSignal | undefined;
    const raw = jest.fn(async (_url: string, init: Parameters<RawFetch>[1]) => {
      signal = init.signal;
      return stalled([bytes('x')]);
    }) as jest.Mock & RawFetch;
    const done = fetchBytes(GH, MAX_SUMS_BYTES, guardedFetcher(raw)).catch((e: unknown) => e);
    await jest.advanceTimersByTimeAsync(SMALL_FILE_TIMEOUTS.idleMs + 1);
    expect(await done).toMatchObject({ reason: 'network' });
    expect(signal?.aborted).toBe(true);
  });

  it('gives up when the server never answers', async () => {
    const raw = jest.fn(() => new Promise<never>(() => undefined)) as unknown as RawFetch;
    const done = guardedFetcher(raw)(GH).catch((e: unknown) => e);
    await jest.advanceTimersByTimeAsync(SMALL_FILE_TIMEOUTS.idleMs + 1);
    expect(await done).toMatchObject({ reason: 'network' });
  });

  it('keeps going while bytes arrive, but stops at the overall ceiling', async () => {
    // One byte every idle/2: never idle, but endless.
    let reads = 0;
    const endless: FetchResponse = {
      ...response({}),
      body: {
        getReader: () => ({
          read: () =>
            new Promise((resolve) => {
              reads++;
              setTimeout(() => resolve({ done: false, value: new Uint8Array(1) }), SMALL_FILE_TIMEOUTS.idleMs / 2);
            }),
          cancel: async () => undefined,
        }),
      },
    };
    const done = fetchBytes(GH, MAX_SUMS_BYTES, guardedFetcher(async () => endless)).catch((e: unknown) => e);
    await jest.advanceTimersByTimeAsync(SMALL_FILE_TIMEOUTS.totalMs + SMALL_FILE_TIMEOUTS.idleMs);
    expect(await done).toMatchObject({ reason: 'network' });
    expect(reads).toBeGreaterThan(2);
  });

  it('deletes the partial APK when the download stalls, and a retry works', async () => {
    const { storage, files } = memoryStorage();
    const first = downloadToStorage(GH, 'app.apk', 100, {
      fetcher: guardedFetcher(async () => stalled([bytes('half')]), APK_TIMEOUTS),
      storage,
    }).catch((e: unknown) => e);
    await jest.advanceTimersByTimeAsync(APK_TIMEOUTS.idleMs + 1);
    expect(await first).toMatchObject({ reason: 'network' });
    expect(files.get('app.apk')).toMatchObject({ closed: true, deleted: true });

    const retry = await downloadToStorage(GH, 'app.apk', 100, {
      fetcher: guardedFetcher(server({ [GH]: { chunks: [bytes('whole')] } }), APK_TIMEOUTS),
      storage,
    });
    expect(await retry.sha256()).toBe(createHash('sha256').update('whole').digest('hex'));
  });

  it('clears its timers once the body is read', async () => {
    const res = await guardedFetcher(server({ [GH]: { chunks: [bytes('x')] } }))(GH);
    const reader = res.body!.getReader();
    while (!(await reader.read()).done);
    expect(jest.getTimerCount()).toBe(0);
  });
});

describe('timedFetcher', () => {
  it('sends no cookies and an abort signal, and bounds the GitHub API query', async () => {
    jest.useFakeTimers();
    try {
      const inner = jest.fn(() => new Promise<never>(() => undefined)) as unknown as SignalFetch & jest.Mock;
      const done = fetchLatestRelease(timedFetcher(inner)).catch((e: unknown) => e);
      await jest.advanceTimersByTimeAsync(SMALL_FILE_TIMEOUTS.idleMs + 1);
      expect(await done).toMatchObject({ reason: 'network' });
      expect(inner).toHaveBeenCalledWith(expect.stringContaining('api.github.com'), {
        headers: expect.objectContaining({ 'User-Agent': 'OmniViewPlus' }),
        credentials: 'omit',
        signal: expect.any(AbortSignal),
      });
    } finally {
      jest.useRealTimers();
    }
  });

  it('keeps the final URL so the API host check still applies', async () => {
    jest.useFakeTimers();
    try {
      const res = { ...response({ chunks: [bytes('{}')] }), url: 'https://evil.example/x' };
      await expect(fetchLatestRelease(timedFetcher(async () => res))).rejects.toMatchObject({ reason: 'bad_response' });
      // The refused body is cancelled, which stops the request's timers at once.
      expect(jest.getTimerCount()).toBe(0);
    } finally {
      jest.useRealTimers();
    }
  });
});
