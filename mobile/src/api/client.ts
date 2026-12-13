import { ApiError } from './errors';

export interface HttpResponse {
  status: number;
  headers: { get(name: string): string | null };
  text(): Promise<string>;
}

export interface HttpRequestInit {
  method: string;
  headers: Record<string, string>;
  body?: string;
  signal?: AbortSignal;
  /**
   * Always 'omit': the hub authenticates the phone by its bearer token, and
   * the platform fetch would otherwise use the app-wide cookie jar, storing
   * any cookie a hub (or a proxy in front of it) sets and sending it back.
   */
  credentials: 'omit';
  /** Left out (the platform follows redirects) unless a request sets RequestOptions.redirect. */
  redirect?: RequestRedirectMode;
}

/**
 * 'error' fails the request on any redirect, so a bearer token never
 * follows one to another URL (the widget summary uses it, review M3).
 */
export type RequestRedirectMode = 'follow' | 'error';

export type FetchLike = (url: string, init: HttpRequestInit) => Promise<HttpResponse>;

export type QueryValue = string | number | boolean | null | undefined | readonly (string | number)[];
export type Query = Record<string, QueryValue>;

export interface RequestOptions {
  query?: Query;
  body?: unknown;
  signal?: AbortSignal;
  /** Send the bearer token. Default true. */
  auth?: boolean;
  timeoutMs?: number;
  redirect?: RequestRedirectMode;
}

export interface ApiClientOptions {
  baseUrl: string;
  getToken?: () => string | null | Promise<string | null>;
  /**
   * Called when a request that carried a token is answered with 401. It gets
   * the token that was sent, so a late 401 for an old token cannot sign out a
   * newer session of the same hub (preflight C1).
   */
  onUnauthorized?: (sentToken: string) => void;
  /** Default: the global fetch (expo/fetch on native since SDK 58). */
  fetchImpl?: FetchLike;
  /** Default 15000. */
  timeoutMs?: number;
}

export interface ApiClient {
  readonly baseUrl: string;
  url(path: string, query?: Query): string;
  request<T>(method: string, path: string, options?: RequestOptions): Promise<T>;
  get<T>(path: string, options?: Omit<RequestOptions, 'body'>): Promise<T>;
  post<T>(path: string, body?: unknown, options?: Omit<RequestOptions, 'body'>): Promise<T>;
  put<T>(path: string, body?: unknown, options?: Omit<RequestOptions, 'body'>): Promise<T>;
  patch<T>(path: string, body?: unknown, options?: Omit<RequestOptions, 'body'>): Promise<T>;
  delete<T>(path: string, options?: Omit<RequestOptions, 'body'>): Promise<T>;
}

const DEFAULT_TIMEOUT_MS = 15000;

export function trimBaseUrl(url: string): string {
  return url.replace(/\/+$/, '');
}

export function buildUrl(baseUrl: string, path: string, query?: Query): string {
  const base = trimBaseUrl(baseUrl);
  const suffix = path.startsWith('/') ? path : `/${path}`;
  const parts: string[] = [];
  if (query) {
    for (const [key, value] of Object.entries(query)) {
      if (value === undefined || value === null) continue;
      const values: readonly unknown[] = Array.isArray(value) ? value : [value];
      for (const item of values) parts.push(`${encodeURIComponent(key)}=${encodeURIComponent(String(item))}`);
    }
  }
  return parts.length > 0 ? `${base}${suffix}?${parts.join('&')}` : `${base}${suffix}`;
}

// Looked up at call time so tests can replace the global.
const defaultFetch: FetchLike = (url, init) => fetch(url, init);

function readErrorBody(data: unknown): { code: string; message: string } | null {
  if (typeof data !== 'object' || data === null) return null;
  const error = (data as { error?: unknown }).error;
  if (typeof error !== 'object' || error === null) return null;
  const { code, message } = error as { code?: unknown; message?: unknown };
  if (typeof code !== 'string') return null;
  return { code, message: typeof message === 'string' ? message : code };
}

/** Retry-After in seconds; the hub never sends the HTTP-date form. */
export function readRetryAfter(headers: { get(name: string): string | null } | undefined): number | null {
  const seconds = Number(headers?.get('Retry-After') ?? '');
  return Number.isFinite(seconds) && seconds > 0 ? seconds : null;
}

export function createApiClient(options: ApiClientOptions): ApiClient {
  const baseUrl = trimBaseUrl(options.baseUrl);
  const fetchImpl = options.fetchImpl ?? defaultFetch;

  async function request<T>(method: string, path: string, opts: RequestOptions = {}): Promise<T> {
    const headers: Record<string, string> = { Accept: 'application/json' };
    let sentToken: string | null = null;
    if (opts.auth !== false && options.getToken) {
      const token = await options.getToken();
      if (token) {
        headers.Authorization = `Bearer ${token}`;
        sentToken = token;
      }
    }
    let body: string | undefined;
    if (opts.body !== undefined) {
      headers['Content-Type'] = 'application/json';
      body = JSON.stringify(opts.body);
    }

    const controller = new AbortController();
    let timedOut = false;
    const timer = setTimeout(() => {
      timedOut = true;
      controller.abort();
    }, opts.timeoutMs ?? options.timeoutMs ?? DEFAULT_TIMEOUT_MS);
    const onCallerAbort = () => controller.abort();
    if (opts.signal?.aborted) controller.abort();
    else opts.signal?.addEventListener('abort', onCallerAbort);

    let status: number;
    let retryAfter: number | null;
    let text: string;
    try {
      const init: HttpRequestInit = { method, headers, body, signal: controller.signal, credentials: 'omit' };
      if (opts.redirect) init.redirect = opts.redirect;
      const response = await fetchImpl(buildUrl(baseUrl, path, opts.query), init);
      status = response.status;
      retryAfter = readRetryAfter(response.headers);
      text = status === 204 ? '' : await response.text();
    } catch (cause) {
      if (timedOut) throw new ApiError({ kind: 'timeout' });
      if (opts.signal?.aborted) throw new ApiError({ kind: 'aborted' });
      throw new ApiError({ kind: 'network', message: cause instanceof Error ? cause.message : String(cause) });
    } finally {
      clearTimeout(timer);
      opts.signal?.removeEventListener('abort', onCallerAbort);
    }

    let data: unknown;
    let parsed = true;
    if (text !== '') {
      try {
        data = JSON.parse(text);
      } catch {
        parsed = false;
      }
    }

    if (status >= 200 && status < 300) {
      if (!parsed) throw new ApiError({ kind: 'bad_response', status, message: 'the response is not JSON' });
      return data as T;
    }

    const error = readErrorBody(data);
    if (status === 401 && sentToken !== null) {
      try {
        options.onUnauthorized?.(sentToken);
      } catch {
        // The caller still gets the 401 below, not the callback's own failure.
      }
    }
    throw new ApiError({ kind: 'http', status, code: error?.code, message: error?.message, retryAfter });
  }

  return {
    baseUrl,
    url: (path, query) => buildUrl(baseUrl, path, query),
    request,
    get: (path, opts) => request('GET', path, opts),
    post: (path, body, opts) => request('POST', path, { ...opts, body }),
    put: (path, body, opts) => request('PUT', path, { ...opts, body }),
    patch: (path, body, opts) => request('PATCH', path, { ...opts, body }),
    delete: (path, opts) => request('DELETE', path, opts),
  };
}
