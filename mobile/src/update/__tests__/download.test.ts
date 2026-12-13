import { createHash } from 'node:crypto';

import { fetch as expoFetch } from 'expo/fetch';

import { downloadToStorage, guardedFetcher, MAX_REDIRECTS, type RawFetch, type UpdateStorage } from '../download';
import { fetchBytes, MAX_SUMS_BYTES, ReleaseError, type FetchResponse } from '../release';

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
  const raw = jest.fn(async (url: string, init: { headers: Record<string, string>; redirect: 'manual' }) => {
    expect(init.redirect).toBe('manual');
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

  it('uses expo/fetch with manual redirects by default', async () => {
    (expoFetch as unknown as jest.Mock).mockResolvedValueOnce(response({ chunks: [bytes('x')] }));
    await guardedFetcher()(GH, { headers: { 'User-Agent': 'OmniViewPlus' } });
    expect(expoFetch).toHaveBeenCalledWith(GH, { headers: { 'User-Agent': 'OmniViewPlus' }, redirect: 'manual' });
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
