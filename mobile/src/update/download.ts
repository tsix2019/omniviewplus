// Downloads for the in-app update: redirects are followed by hand so that no
// request ever goes to a host outside GitHub and the origin the download
// started on (preflight A11; the Go client's API rule, applied here to the
// downloads too), and the APK is streamed into app-private storage under a
// size cap. Integrity still comes only from the signed SHA256SUMS: a download
// is never trusted because of the host it came from.
import { fetch as expoFetch } from 'expo/fetch';
import { Directory, File, FileMode, Paths } from 'expo-file-system';

import { mayFollowRedirect, parseHttpUrl, resolveLocation } from './hosts';
import { REQUEST_HEADERS, ReleaseError, type Fetcher, type FetchResponse } from './release';

/** The same cap as the Go client (internal/ghrelease maxRedirects). */
export const MAX_REDIRECTS = 10;

/** A fetch that does not follow redirects itself (expo/fetch with redirect: 'manual'). */
export type RawFetch = (
  url: string,
  init: { headers: Record<string, string>; redirect: 'manual' },
) => Promise<FetchResponse>;

// expo/fetch streams the body and, unlike React Native's XHR-based fetch,
// supports redirect: 'manual' (OkHttp with followRedirects(false) on Android).
const defaultRawFetch: RawFetch = (url, init) => expoFetch(url, init) as unknown as Promise<FetchResponse>;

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
 * is refused before it is contacted. Errors never contain a URL, which may
 * carry the user's mirror (preflight B8).
 */
export function guardedFetcher(raw: RawFetch = defaultRawFetch): Fetcher {
  return async (url, init) => {
    if (parseHttpUrl(url) === null) throw new ReleaseError('bad_response', 'invalid download address');
    const headers = { ...(init?.headers ?? {}) };
    let current = url;
    for (let redirects = 0; ; redirects++) {
      const response = await raw(current, { headers, redirect: 'manual' });
      if (!REDIRECTS.has(response.status)) return response;
      await discard(response);
      if (redirects >= MAX_REDIRECTS) throw new ReleaseError('bad_response', 'too many redirects');
      const next = resolveLocation(current, response.headers?.get('location'));
      if (next === null || !mayFollowRedirect(url, next)) {
        throw new ReleaseError('bad_response', 'download redirected to another host');
      }
      current = next;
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

const defaultDownloadDeps = (): DownloadDeps => ({ fetcher: guardedFetcher(), storage: fileStorage });

const tooLarge = () => new ReleaseError('bad_response', 'download exceeds its size cap');

function safely(action: () => void): void {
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
