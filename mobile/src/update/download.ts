// Downloads for the in-app update: redirects are followed by hand so that no
// request ever goes to a host outside GitHub and the origin the download
// started on (preflight A11; the Go client's API rule, applied here to the
// downloads too), and the APK is streamed into app-private storage under a
// size cap. Integrity still comes only from the signed SHA256SUMS: a download
// is never trusted because of the host it came from.
//
// Every request is bounded (review I1): React Native's OkHttp client has no
// connect or read timeout, so a silent connection would otherwise never end.
// No request sends or stores cookies (review I2): the Go client never uses a
// cookie jar either, and a cookie would identify the phone across checks.
import { fetch as expoFetch } from 'expo/fetch';
import { Directory, File, FileMode, Paths } from 'expo-file-system';

import { mayFollowRedirect, parseHttpUrl, resolveLocation } from './hosts';
import { REQUEST_HEADERS, ReleaseError, type Fetcher, type FetchResponse } from './release';

/** The same cap as the Go client (internal/ghrelease maxRedirects). */
export const MAX_REDIRECTS = 10;

export interface Timeouts {
  /** Give up when no response or no body bytes arrive for this long. */
  idleMs: number;
  /** Give up when the whole request takes longer than this. */
  totalMs: number;
}

/** The API answer, SHA256SUMS and its signature. */
export const SMALL_FILE_TIMEOUTS: Timeouts = { idleMs: 30_000, totalMs: 2 * 60_000 };
/** The APK (at most MAX_ASSET_BYTES). */
export const APK_TIMEOUTS: Timeouts = { idleMs: 30_000, totalMs: 30 * 60_000 };

interface BoundedInit {
  headers: Record<string, string>;
  credentials: 'omit';
  signal: AbortSignal;
}

/** A fetch that does not follow redirects itself (expo/fetch with redirect: 'manual'). */
export type RawFetch = (url: string, init: BoundedInit & { redirect: 'manual' }) => Promise<FetchResponse>;

/** A fetch that follows redirects itself (the GitHub API query; the host is checked afterwards). */
export type SignalFetch = (url: string, init: BoundedInit) => Promise<FetchResponse>;

// expo/fetch streams the body and supports redirect: 'manual' (OkHttp with
// followRedirects(false) on Android). Its default is credentials: 'include'
// with the app-wide cookie jar, hence 'omit' on every request.
const defaultRawFetch: RawFetch = (url, init) => expoFetch(url, init) as unknown as Promise<FetchResponse>;
// Looked up at call time so tests can replace the global.
const defaultSignalFetch: SignalFetch = (url, init) => fetch(url, init) as unknown as Promise<FetchResponse>;

/**
 * The timers of one request: an idle timer reset by every answer and chunk,
 * and an overall ceiling. When one fires, the request is aborted and every
 * pending step fails with ReleaseError('network'), so callers run their
 * normal failure path (delete the partial file, clear their busy flags).
 * The race does not rely on the fetch implementation honouring the signal.
 */
class Watchdog {
  private readonly controller = new AbortController();
  readonly signal = this.controller.signal;
  private readonly expired: Promise<never>;
  private reject: (e: unknown) => void = () => undefined;
  private idle: ReturnType<typeof setTimeout> | undefined;
  private readonly total: ReturnType<typeof setTimeout>;
  private done = false;

  constructor(private readonly timeouts: Timeouts) {
    this.expired = new Promise<never>((_, reject) => {
      this.reject = reject;
    });
    this.expired.catch(() => undefined);
    this.total = setTimeout(() => this.fire(), timeouts.totalMs);
    this.touch();
  }

  private touch(): void {
    if (this.done) return;
    clearTimeout(this.idle);
    this.idle = setTimeout(() => this.fire(), this.timeouts.idleMs);
  }

  private fire(): void {
    if (this.done) return;
    this.abort();
    this.reject(new ReleaseError('network', 'download timed out'));
  }

  /** The request is over: stop the timers. */
  stop(): void {
    this.done = true;
    clearTimeout(this.idle);
    clearTimeout(this.total);
  }

  /** The request failed or was given up: stop the timers and cancel the transfer. */
  abort(): void {
    this.stop();
    this.controller.abort();
  }

  /** Waits for p, failing when a timer fires first; a result counts as activity. */
  async guard<T>(p: Promise<T>): Promise<T> {
    const value = await Promise.race([p, this.expired]);
    this.touch();
    return value;
  }

  /** The response with its body reads bounded; the timers stop at the end of the body. */
  watch(response: FetchResponse): FetchResponse {
    const body = response.body;
    if (!response.ok || body === null || body === undefined) {
      this.stop();
      return response;
    }
    return {
      ok: response.ok,
      status: response.status,
      url: response.url,
      headers: response.headers,
      body: {
        getReader: () => {
          const reader = body.getReader();
          return {
            read: async () => {
              try {
                const chunk = await this.guard(reader.read());
                if (chunk.done) this.stop();
                return chunk;
              } catch (e) {
                this.abort();
                throw e;
              }
            },
            cancel: async () => {
              this.abort();
              await reader.cancel();
            },
          };
        },
      },
      arrayBuffer: async () => {
        try {
          return await this.guard(response.arrayBuffer());
        } finally {
          this.stop();
        }
      },
    };
  }
}

/**
 * A Fetcher for the GitHub API query (Task 4's fetchLatestRelease): the
 * platform fetch, which follows redirects (fetchLatestRelease checks the final
 * URL), without cookies and bounded by timeouts.
 */
export function timedFetcher(inner: SignalFetch = defaultSignalFetch, timeouts = SMALL_FILE_TIMEOUTS): Fetcher {
  return async (url, init) => {
    const dog = new Watchdog(timeouts);
    try {
      const response = await dog.guard(
        inner(url, { headers: { ...(init?.headers ?? {}) }, credentials: 'omit', signal: dog.signal }),
      );
      return dog.watch(response);
    } catch (e) {
      dog.abort();
      throw e;
    }
  };
}

const REDIRECTS = new Set([301, 302, 303, 307, 308]);

async function discard(response: FetchResponse): Promise<void> {
  try {
    await response.body?.getReader().cancel();
  } catch {
    // Nothing to release.
  }
}

/**
 * A Fetcher (usable with Task 4's fetchBytes) that follows at most
 * MAX_REDIRECTS redirects, each only where mayFollowRedirect allows: within
 * the starting origin, or to an https GitHub download host. Any other target
 * is refused before it is contacted. Requests carry no cookies and are bounded
 * by `timeouts` across all hops and the body. Errors never contain a URL,
 * which may carry the user's mirror (preflight B8).
 */
export function guardedFetcher(raw: RawFetch = defaultRawFetch, timeouts = SMALL_FILE_TIMEOUTS): Fetcher {
  return async (url, init) => {
    if (parseHttpUrl(url) === null) throw new ReleaseError('bad_response', 'invalid download address');
    const headers = { ...(init?.headers ?? {}) };
    const dog = new Watchdog(timeouts);
    try {
      let current = url;
      for (let redirects = 0; ; redirects++) {
        const response = await dog.guard(
          raw(current, { headers, redirect: 'manual', credentials: 'omit', signal: dog.signal }),
        );
        if (!REDIRECTS.has(response.status)) return dog.watch(response);
        await discard(response);
        if (redirects >= MAX_REDIRECTS) throw new ReleaseError('bad_response', 'too many redirects');
        const next = resolveLocation(current, response.headers?.get('location'));
        if (next === null || !mayFollowRedirect(url, next)) {
          throw new ReleaseError('bad_response', 'download redirected to another host');
        }
        current = next;
      }
    } catch (e) {
      dog.abort();
      throw e;
    }
  };
}

/** A file being written in app-private storage. */
export interface UpdateFile {
  /** content:// URI the package installer may read (Android). */
  readonly contentUri: string;
  write(bytes: Uint8Array): Promise<void>;
  close(): void;
  /** Closes and removes the file; safe to call more than once. */
  delete(): void;
  /** Lowercase hex SHA-256 of the file as stored. */
  sha256(): Promise<string>;
}

export interface UpdateStorage {
  /** Creates (or empties) the file `fileName`; the name must already be checked. */
  create(fileName: string): UpdateFile;
  /** Removes every downloaded file. */
  clear(): void;
}

const UPDATES_DIR = 'updates';

function updatesDir(): Directory {
  return new Directory(Paths.cache, UPDATES_DIR);
}

/**
 * The app's cache directory (Context.getCacheDir() on Android: private to the
 * app, and covered by expo-file-system's FileProvider for the installer).
 */
export const fileStorage: UpdateStorage = {
  create(fileName) {
    const dir = updatesDir();
    dir.create({ intermediates: true, idempotent: true });
    const file = new File(dir, fileName);
    file.create({ overwrite: true });
    const handle = file.open(FileMode.WriteOnly);
    let open = true;
    const close = () => {
      if (!open) return;
      open = false;
      handle.close();
    };
    return {
      get contentUri() {
        return file.contentUri;
      },
      write: (bytes) => handle.writeBytes(bytes),
      close,
      delete() {
        try {
          close();
        } finally {
          if (file.exists) file.delete();
        }
      },
      // Native and streaming (java.security.MessageDigest over the file).
      sha256: () => file.digest('SHA-256'),
    };
  },
  clear() {
    const dir = updatesDir();
    if (dir.exists) dir.delete();
  },
};

export interface DownloadDeps {
  fetcher: Fetcher;
  storage: UpdateStorage;
}

const defaultDownloadDeps = (): DownloadDeps => ({
  fetcher: guardedFetcher(defaultRawFetch, APK_TIMEOUTS),
  storage: fileStorage,
});

const tooLarge = () => new ReleaseError('bad_response', 'download exceeds its size cap');

/** Runs a clean-up step whose failure must not mask the real result. */
export function safely(action: () => void): void {
  try {
    action();
  } catch {
    // Best effort: the file sits in the cache directory and is cleared later.
  }
}

/**
 * Streams url into storage as fileName, refusing more than maxBytes: first by
 * the declared Content-Length (before the file is created), then at the first
 * chunk past the cap, which cancels the transfer. On any failure the partial
 * file is deleted. Errors are ReleaseError without the URL.
 */
export async function downloadToStorage(
  url: string,
  fileName: string,
  maxBytes: number,
  deps: DownloadDeps = defaultDownloadDeps(),
): Promise<UpdateFile> {
  let response: FetchResponse;
  try {
    response = await deps.fetcher(url, { headers: { 'User-Agent': REQUEST_HEADERS['User-Agent'] } });
  } catch (e) {
    throw e instanceof ReleaseError ? e : new ReleaseError('network', 'download failed');
  }
  if (!response.ok) {
    await discard(response);
    throw new ReleaseError('network', `download failed: HTTP ${response.status}`);
  }
  const declared = response.headers?.get('content-length')?.trim();
  if (declared !== undefined && /^[0-9]+$/.test(declared) && Number(declared) > maxBytes) {
    await discard(response);
    throw tooLarge();
  }
  const reader = response.body?.getReader();
  if (reader === undefined) throw new ReleaseError('bad_response', 'download cannot be streamed');

  let file: UpdateFile;
  try {
    file = deps.storage.create(fileName);
  } catch {
    await reader.cancel().catch(() => undefined);
    throw new ReleaseError('network', 'cannot store the download');
  }
  try {
    let total = 0;
    for (;;) {
      let chunk: { done: boolean; value?: Uint8Array };
      try {
        chunk = await reader.read();
      } catch {
        throw new ReleaseError('network', 'download failed while reading');
      }
      if (chunk.done) break;
      if (chunk.value === undefined) continue;
      total += chunk.value.byteLength;
      if (total > maxBytes) {
        await reader.cancel().catch(() => undefined);
        throw tooLarge();
      }
      await file.write(chunk.value);
    }
    file.close();
    return file;
  } catch (e) {
    safely(() => file.delete());
    throw e instanceof ReleaseError ? e : new ReleaseError('network', 'cannot store the download');
  }
}
