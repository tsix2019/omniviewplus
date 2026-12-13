import { meta } from '@/config/meta';

import { valid } from './semver';
import { isValidAssetName } from './verify';

const API_ORIGIN = 'https://api.github.com';

export const LATEST_RELEASE_URL = `${API_ORIGIN}/repos/${meta.repo}/releases/latest`;

/** The only headers sent: no app version, device or user information. */
export const REQUEST_HEADERS: Readonly<Record<string, string>> = {
  Accept: 'application/vnd.github+json',
  'User-Agent': 'OmniViewPlus',
};

// Size caps, the same as internal/ghrelease/client.go (preflight A11/C3).
/** The releases API answer. */
export const MAX_API_BYTES = 4 << 20;
/** SHA256SUMS. */
export const MAX_SUMS_BYTES = 1 << 20;
/** SHA256SUMS.sig. */
export const MAX_SIG_BYTES = 1 << 10;
/** A release asset such as the APK; check ReleaseAsset.size against it before downloading. */
export const MAX_ASSET_BYTES = 512 << 20;

export interface ReleaseAsset {
  name: string;
  url: string;
  /** As reported by the API; 0 when missing. */
  size: number;
}

export interface ReleaseInfo {
  /** Without the leading "v". */
  version: string;
  tag: string;
  pageUrl: string;
  notes: string;
  assets: ReleaseAsset[];
}

interface BodyReader {
  read(): Promise<{ done: boolean; value?: Uint8Array }>;
  cancel(): Promise<void>;
}

/** The part of a fetch Response this module uses. */
export interface FetchResponse {
  ok: boolean;
  status: number;
  /** Final URL after redirects, when the fetch implementation reports it. */
  url?: string;
  headers?: { get(name: string): string | null };
  /** A readable body (expo/fetch, WHATWG streams); without it arrayBuffer() is used. */
  body?: { getReader(): BodyReader } | null;
  arrayBuffer(): Promise<ArrayBuffer>;
}

export type Fetcher = (url: string, init?: { headers?: Record<string, string> }) => Promise<FetchResponse>;

/**
 * network: the request failed or was not answered with 2xx. bad_response: the
 * answer is not a usable release, comes from another host, or is over its
 * size cap. The message never contains a URL or the underlying error, because
 * a download URL may carry the user's mirror credentials (preflight B8).
 */
export class ReleaseError extends Error {
  readonly reason: 'network' | 'bad_response';

  constructor(reason: 'network' | 'bad_response', message: string) {
    super(message);
    this.name = 'ReleaseError';
    this.reason = reason;
  }
}

// Looked up at call time so tests can replace the global. Never with cookies:
// fetch defaults to the app-wide cookie jar, and a cookie set by GitHub or a
// mirror would identify the phone across checks (review I2; Go's client never
// uses a jar either).
const defaultFetcher: Fetcher = (url, init) =>
  fetch(url, { ...init, credentials: 'omit' }) as unknown as Promise<FetchResponse>;

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null;
}

export function parseRelease(raw: unknown): ReleaseInfo {
  const bad = (why: string) => new ReleaseError('bad_response', `unexpected release response: ${why}`);
  if (!isRecord(raw)) throw bad('not an object');
  const { tag_name: tag, html_url: pageUrl, body, assets } = raw;
  if (typeof tag !== 'string' || !valid(tag)) throw bad('tag_name');
  if (typeof pageUrl !== 'string') throw bad('html_url');
  if (!Array.isArray(assets)) throw bad('assets');
  const parsed: ReleaseAsset[] = [];
  for (const a of assets) {
    if (!isRecord(a) || typeof a.name !== 'string' || typeof a.browser_download_url !== 'string') continue;
    // Like Go, never expose names that fail the SHA256SUMS name rule.
    if (!isValidAssetName(a.name)) continue;
    parsed.push({ name: a.name, url: a.browser_download_url, size: typeof a.size === 'number' ? a.size : 0 });
  }
  return {
    version: tag.replace(/^v/, ''),
    tag,
    pageUrl,
    notes: typeof body === 'string' ? body : '',
    assets: parsed,
  };
}

const tooLarge = (what: string, limit: number) => new ReleaseError('bad_response', `${what} exceeds ${limit} bytes`);

/**
 * Cancels the body of a response that is refused before it is read, so the
 * transfer (and the fetcher's timers, which stop when the body is cancelled
 * or read to the end) ends now rather than at the fetcher's time-out.
 */
async function releaseBody(response: FetchResponse): Promise<void> {
  try {
    await response.body?.getReader().cancel();
  } catch {
    // Nothing to release.
  }
}

/**
 * Reads the body, refusing more than limit bytes: first by the declared
 * Content-Length, then while streaming (the reader is cancelled at the first
 * chunk past the cap), or, without a readable body, after arrayBuffer().
 */
async function readCapped(response: FetchResponse, limit: number, what: string): Promise<Uint8Array> {
  const declared = response.headers?.get('content-length')?.trim();
  if (declared !== undefined && /^[0-9]+$/.test(declared) && Number(declared) > limit) {
    await releaseBody(response);
    throw tooLarge(what, limit);
  }
  const reader = response.body?.getReader();
  if (reader === undefined) {
    let buffer: ArrayBuffer;
    try {
      buffer = await response.arrayBuffer();
    } catch {
      throw new ReleaseError('network', `${what} failed while reading`);
    }
    if (buffer.byteLength > limit) throw tooLarge(what, limit);
    return new Uint8Array(buffer);
  }
  const chunks: Uint8Array[] = [];
  let total = 0;
  for (;;) {
    let chunk: { done: boolean; value?: Uint8Array };
    try {
      chunk = await reader.read();
    } catch {
      throw new ReleaseError('network', `${what} failed while reading`);
    }
    if (chunk.done) break;
    if (chunk.value === undefined) continue;
    total += chunk.value.byteLength;
    if (total > limit) {
      await reader.cancel().catch(() => undefined);
      throw tooLarge(what, limit);
    }
    chunks.push(chunk.value);
  }
  const out = new Uint8Array(total);
  let offset = 0;
  for (const c of chunks) {
    out.set(c, offset);
    offset += c.byteLength;
  }
  return out;
}

/**
 * Asks the GitHub API (never a mirror) for the newest non-draft,
 * non-prerelease release. The answer must come from the API host and be at
 * most MAX_API_BYTES.
 */
export async function fetchLatestRelease(fetcher: Fetcher = defaultFetcher): Promise<ReleaseInfo> {
  let response: FetchResponse;
  try {
    response = await fetcher(LATEST_RELEASE_URL, { headers: { ...REQUEST_HEADERS } });
  } catch {
    throw new ReleaseError('network', 'release check failed');
  }
  if (!response.ok) throw new ReleaseError('network', `release check failed: HTTP ${response.status}`);
  // Like Go, refuse an answer redirected to another host.
  if (typeof response.url === 'string' && response.url !== '' && !response.url.startsWith(`${API_ORIGIN}/`)) {
    await releaseBody(response);
    throw new ReleaseError('bad_response', 'release response came from another host');
  }
  const bytes = await readCapped(response, MAX_API_BYTES, 'release response');
  let raw: unknown;
  try {
    raw = JSON.parse(new TextDecoder().decode(bytes));
  } catch {
    throw new ReleaseError('bad_response', 'release response is not JSON');
  }
  return parseRelease(raw);
}

/**
 * Downloads a small release file (SHA256SUMS with MAX_SUMS_BYTES, the
 * signature with MAX_SIG_BYTES) into memory, refusing more than maxBytes.
 */
export async function fetchBytes(
  url: string,
  maxBytes: number,
  fetcher: Fetcher = defaultFetcher,
): Promise<Uint8Array> {
  let response: FetchResponse;
  try {
    response = await fetcher(url, { headers: { 'User-Agent': REQUEST_HEADERS['User-Agent'] } });
  } catch {
    throw new ReleaseError('network', 'download failed');
  }
  if (!response.ok) throw new ReleaseError('network', `download failed: HTTP ${response.status}`);
  return readCapped(response, maxBytes, 'download');
}

/** OVP_GITHUB_MIRROR semantics: "<mirror>/<original URL>" for downloads only. */
export function mirrored(url: string, mirror: string): string {
  const prefix = mirror.trim().replace(/\/+$/, '');
  return prefix === '' ? url : `${prefix}/${url}`;
}
