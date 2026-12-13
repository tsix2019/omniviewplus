import {
  fetchBytes,
  fetchLatestRelease,
  LATEST_RELEASE_URL,
  MAX_API_BYTES,
  MAX_ASSET_BYTES,
  MAX_SIG_BYTES,
  MAX_SUMS_BYTES,
  mirrored,
  parseRelease,
  ReleaseError,
  REQUEST_HEADERS,
  type Fetcher,
  type FetchResponse,
} from '../release';

const RAW = {
  tag_name: 'v1.2.0',
  html_url: 'https://github.com/tsix2019/omniviewplus/releases/tag/v1.2.0',
  body: 'Notes',
  assets: [
    { name: 'SHA256SUMS', browser_download_url: 'https://github.com/x/SHA256SUMS', size: 100 },
    { name: 'OmniViewPlus_1.2.0_android.apk', browser_download_url: 'https://github.com/x/app.apk', size: 1000 },
  ],
};

interface FakeOptions {
  ok?: boolean;
  status?: number;
  url?: string;
  contentLength?: string;
  /** Serve the body as a stream of these chunk sizes instead of arrayBuffer() only. */
  chunks?: number[];
}

interface Fake {
  response: FetchResponse;
  arrayBuffer: jest.Mock;
  read: jest.Mock;
  cancel: jest.Mock;
}

function fake(body: Uint8Array | string, options: FakeOptions = {}): Fake {
  const bytes = typeof body === 'string' ? new TextEncoder().encode(body) : body;
  const arrayBuffer = jest.fn(async () => bytes.slice().buffer as ArrayBuffer);
  const cancel = jest.fn(async () => undefined);
  let offset = 0;
  let next = 0;
  const read = jest.fn(async () => {
    const sizes = options.chunks ?? [];
    if (offset >= bytes.length) return { done: true, value: undefined };
    const size = sizes[next++] ?? bytes.length - offset;
    const value = bytes.slice(offset, offset + size);
    offset += size;
    return { done: false, value };
  });
  const headers = new Map<string, string>();
  if (options.contentLength !== undefined) headers.set('content-length', options.contentLength);
  const response: FetchResponse = {
    ok: options.ok ?? true,
    status: options.status ?? 200,
    url: options.url,
    headers: { get: (name: string) => headers.get(name.toLowerCase()) ?? null },
    body: options.chunks ? { getReader: () => ({ read, cancel }) } : null,
    arrayBuffer,
  };
  return { response, arrayBuffer, read, cancel };
}

function serve(f: Fake): jest.Mock<ReturnType<Fetcher>, Parameters<Fetcher>> {
  return jest.fn<ReturnType<Fetcher>, Parameters<Fetcher>>(async () => f.response);
}

async function reasonOf(p: Promise<unknown>): Promise<string> {
  try {
    await p;
    return 'resolved';
  } catch (e) {
    return e instanceof ReleaseError ? e.reason : `unexpected: ${String(e)}`;
  }
}

describe('parseRelease', () => {
  it('reads the fields the app needs', () => {
    expect(parseRelease(RAW)).toEqual({
      version: '1.2.0',
      tag: 'v1.2.0',
      pageUrl: 'https://github.com/tsix2019/omniviewplus/releases/tag/v1.2.0',
      notes: 'Notes',
      assets: [
        { name: 'SHA256SUMS', url: 'https://github.com/x/SHA256SUMS', size: 100 },
        { name: 'OmniViewPlus_1.2.0_android.apk', url: 'https://github.com/x/app.apk', size: 1000 },
      ],
    });
  });

  it('accepts a release without notes or a "v" prefix', () => {
    expect(parseRelease({ ...RAW, body: null }).notes).toBe('');
    expect(parseRelease({ ...RAW, tag_name: '1.2.0' }).version).toBe('1.2.0');
  });

  it('drops assets whose names fail the SHA256SUMS name rule, like internal/ghrelease', () => {
    const assets = [
      ...RAW.assets,
      { name: '../evil.apk', browser_download_url: 'https://github.com/x/evil', size: 1 },
      { name: '.hidden', browser_download_url: 'https://github.com/x/hidden', size: 1 },
      { name: 'no-url' },
      'not an object',
    ];
    expect(parseRelease({ ...RAW, assets }).assets.map((a) => a.name)).toEqual([
      'SHA256SUMS',
      'OmniViewPlus_1.2.0_android.apk',
    ]);
  });

  it('rejects responses that are not a release', () => {
    for (const bad of [
      null,
      'x',
      {},
      { ...RAW, tag_name: 'latest' },
      { ...RAW, tag_name: 'vv1.2.0' },
      { ...RAW, html_url: 7 },
      { ...RAW, assets: 'x' },
    ]) {
      expect(() => parseRelease(bad)).toThrow(ReleaseError);
    }
  });
});

describe('fetchLatestRelease', () => {
  it('sends one plain request with no device or user information', async () => {
    const fetcher = serve(fake(JSON.stringify(RAW)));
    await expect(fetchLatestRelease(fetcher)).resolves.toMatchObject({ version: '1.2.0' });
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(fetcher).toHaveBeenCalledWith('https://api.github.com/repos/tsix2019/omniviewplus/releases/latest', {
      headers: { Accept: 'application/vnd.github+json', 'User-Agent': 'OmniViewPlus' },
    });
    expect(LATEST_RELEASE_URL).toBe('https://api.github.com/repos/tsix2019/omniviewplus/releases/latest');
    expect(REQUEST_HEADERS).toEqual({ Accept: 'application/vnd.github+json', 'User-Agent': 'OmniViewPlus' });
  });

  it('maps failures to network and bad_response', async () => {
    expect(await reasonOf(fetchLatestRelease(serve(fake('{}', { ok: false, status: 403 }))))).toBe('network');
    expect(await reasonOf(fetchLatestRelease(() => Promise.reject(new Error('offline'))))).toBe('network');
    expect(await reasonOf(fetchLatestRelease(serve(fake('{"nope": true}'))))).toBe('bad_response');
    expect(await reasonOf(fetchLatestRelease(serve(fake('<html>login</html>'))))).toBe('bad_response');
  });

  it('accepts the answer only from the API host', async () => {
    const same = fake(JSON.stringify(RAW), { url: LATEST_RELEASE_URL });
    await expect(fetchLatestRelease(serve(same))).resolves.toMatchObject({ version: '1.2.0' });
    const elsewhere = fake(JSON.stringify(RAW), { url: 'https://api.github.com.evil.example/releases/latest' });
    expect(await reasonOf(fetchLatestRelease(serve(elsewhere)))).toBe('bad_response');
  });

  it('caps the API answer at 4 MiB', async () => {
    const declared = fake(JSON.stringify(RAW), { contentLength: String(MAX_API_BYTES + 1) });
    expect(await reasonOf(fetchLatestRelease(serve(declared)))).toBe('bad_response');
    expect(declared.arrayBuffer).not.toHaveBeenCalled();
    const padded = JSON.stringify({ ...RAW, body: 'x'.repeat(MAX_API_BYTES) });
    expect(await reasonOf(fetchLatestRelease(serve(fake(padded))))).toBe('bad_response');
  });
});

describe('the default fetcher', () => {
  const realFetch = global.fetch;
  afterEach(() => {
    global.fetch = realFetch;
  });

  it('sends no cookies (review I2)', async () => {
    const f = fake(JSON.stringify(RAW));
    const spy = jest.fn(async () => f.response);
    global.fetch = spy as unknown as typeof fetch;
    await fetchLatestRelease();
    await fetchBytes('https://github.com/x/SHA256SUMS', MAX_SUMS_BYTES);
    expect(spy).toHaveBeenCalledTimes(2);
    for (const call of spy.mock.calls as unknown as [string, { credentials?: string }][]) {
      expect(call[1].credentials).toBe('omit');
    }
  });
});

describe('downloads', () => {
  it('uses the same caps as internal/ghrelease', () => {
    expect(MAX_API_BYTES).toBe(4 << 20);
    expect(MAX_SUMS_BYTES).toBe(1 << 20);
    expect(MAX_SIG_BYTES).toBe(1 << 10);
    expect(MAX_ASSET_BYTES).toBe(512 << 20);
  });

  it('prefixes download URLs with the mirror only when one is set', () => {
    expect(mirrored('https://github.com/a/b', '')).toBe('https://github.com/a/b');
    expect(mirrored('https://github.com/a/b', '  ')).toBe('https://github.com/a/b');
    expect(mirrored('https://github.com/a/b', 'https://mirror.example.com/')).toBe(
      'https://mirror.example.com/https://github.com/a/b',
    );
  });

  it('fetches bytes with only the User-Agent header and fails on non-2xx', async () => {
    const fetcher = serve(fake('abc'));
    const bytes = await fetchBytes('https://x', MAX_SIG_BYTES, fetcher);
    expect(new TextDecoder().decode(bytes)).toBe('abc');
    expect(fetcher).toHaveBeenCalledWith('https://x', { headers: { 'User-Agent': 'OmniViewPlus' } });
    expect(await reasonOf(fetchBytes('https://x', MAX_SIG_BYTES, serve(fake('', { ok: false, status: 404 }))))).toBe(
      'network',
    );
    expect(await reasonOf(fetchBytes('https://x', MAX_SIG_BYTES, () => Promise.reject(new Error('reset'))))).toBe(
      'network',
    );
  });

  it('accepts a body of exactly the cap', async () => {
    const bytes = await fetchBytes('https://x', 8, serve(fake('12345678')));
    expect(bytes).toHaveLength(8);
    const streamed = await fetchBytes('https://x', 8, serve(fake('12345678', { chunks: [3, 3, 2] })));
    expect(new TextDecoder().decode(streamed)).toBe('12345678');
  });

  it('refuses a body whose declared length is over the cap without reading it', async () => {
    const f = fake('123456789', { contentLength: '9', chunks: [9] });
    expect(await reasonOf(fetchBytes('https://x', 8, serve(f)))).toBe('bad_response');
    expect(f.arrayBuffer).not.toHaveBeenCalled();
    expect(f.read).not.toHaveBeenCalled();
  });

  it('refuses a body over the cap when no length is declared', async () => {
    expect(await reasonOf(fetchBytes('https://x', 8, serve(fake('123456789'))))).toBe('bad_response');
  });

  it('stops reading a streamed body as soon as it passes the cap', async () => {
    const f = fake('x'.repeat(100), { contentLength: '4', chunks: [4, 4, 4] });
    expect(await reasonOf(fetchBytes('https://x', 8, serve(f)))).toBe('bad_response');
    expect(f.read).toHaveBeenCalledTimes(3);
    expect(f.cancel).toHaveBeenCalled();
    expect(f.arrayBuffer).not.toHaveBeenCalled();
  });

  it('keeps URLs and the underlying error out of error messages', async () => {
    const url = 'https://user:secret@mirror.example.com/https://github.com/x/SHA256SUMS';
    const failures = [
      fetchBytes(url, MAX_SUMS_BYTES, () => Promise.reject(new Error(`connect failed: ${url}`))),
      fetchBytes(url, MAX_SUMS_BYTES, serve(fake('', { ok: false, status: 500 }))),
      fetchBytes(url, 1, serve(fake('xx'))),
    ];
    for (const p of failures) {
      const e = await p.then(
        () => null,
        (err: unknown) => err,
      );
      expect(e).toBeInstanceOf(ReleaseError);
      expect((e as Error).message).not.toMatch(/secret|mirror|github|connect/);
    }
  });
});
