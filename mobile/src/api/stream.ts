import { readRetryAfter } from './client';
import { createSseParser } from './sse';
import { fetchTransport } from './sseTransport';
import { createUtf8Decoder } from './utf8';

export type StreamState = 'connecting' | 'open' | 'reconnecting' | 'closed';

export interface StreamEvent {
  event: string;
  /** Parsed JSON, or the raw string when the data is not JSON. */
  data: unknown;
}

export interface StreamReader {
  read(): Promise<{ done: boolean; value?: Uint8Array }>;
  cancel(): Promise<void>;
}

export interface StreamResponse {
  status: number;
  /** Response headers; Retry-After is read from them. */
  headers?: { get(name: string): string | null } | null;
  body: { getReader(): StreamReader } | null;
}

export type StreamTransport = (
  url: string,
  init: { headers: Record<string, string>; signal: AbortSignal },
) => Promise<StreamResponse>;

export interface HubStreamOptions {
  url: string;
  getToken: () => string | null | Promise<string | null>;
  onEvent: (event: StreamEvent) => void;
  onState?: (state: StreamState) => void;
  /**
   * The hub answered 401 to a request that carried a token: the token was
   * revoked. The stream stops. Gets the token that was sent (preflight C1).
   */
  onUnauthorized?: (sentToken: string) => void;
  transport?: StreamTransport;
  /** Default { baseMs: 1000, maxMs: 30000 }. The attempt count starts over only after a stream stayed open for maxMs (P4-l). */
  backoff?: { baseMs: number; maxMs: number };
  /** The hub sends a keep-alive comment every 20 s. Default 45000. */
  idleTimeoutMs?: number;
  random?: () => number;
}

export interface HubStream {
  close(): void;
}

// The request itself is wrong or not allowed; retrying cannot help.
const FATAL_STATUS = new Set([400, 401, 403, 404]);

// A proxy in front of the hub may ask for hours; the stream retries after at
// most this long while the app is in the foreground.
const MAX_RETRY_AFTER_MS = 10 * 60 * 1000;

export function reconnectDelay(attempt: number, baseMs: number, maxMs: number, random: number): number {
  const exponential = Math.min(maxMs, baseMs * 2 ** (attempt - 1));
  return Math.round(exponential * (0.5 + random * 0.5));
}

// Frees a response body the stream will not read. expo/fetch may throw when
// the stream is already torn down (#49720), so every error is swallowed.
function discard(response: StreamResponse): void {
  try {
    void response.body
      ?.getReader()
      .cancel()
      .catch(() => undefined);
  } catch {
    // Ignore: the connection is gone either way.
  }
}

// True for text/event-stream, in any case and with any parameters. A 200 of
// another type (a captive portal's or a proxy's login page) is not the hub.
function isEventStream(response: StreamResponse): boolean {
  const type = response.headers?.get('Content-Type') ?? '';
  return type.split(';')[0].trim().toLowerCase() === 'text/event-stream';
}

// A promise that rejects once the signal aborts, so an await raced against
// it always unwinds even if the awaited operation ignores the signal.
function abortedPromise(signal: AbortSignal): { promise: Promise<never>; dispose(): void } {
  let onAbort: () => void = () => undefined;
  const promise = new Promise<never>((_resolve, reject) => {
    onAbort = () => reject(new Error('aborted'));
  });
  promise.catch(() => undefined);
  if (signal.aborted) onAbort();
  else signal.addEventListener('abort', onAbort);
  return { promise, dispose: () => signal.removeEventListener('abort', onAbort) };
}

export function openHubStream(options: HubStreamOptions): HubStream {
  const transport = options.transport ?? fetchTransport;
  const baseMs = options.backoff?.baseMs ?? 1000;
  const maxMs = options.backoff?.maxMs ?? 30000;
  const idleMs = options.idleTimeoutMs ?? 45000;
  const random = options.random ?? Math.random;

  let closed = false;
  let state: StreamState | null = null;
  let controller: AbortController | null = null;
  let sleepTimer: ReturnType<typeof setTimeout> | null = null;
  let wake: (() => void) | null = null;

  function setState(next: StreamState): void {
    if (state === next) return;
    state = next;
    options.onState?.(next);
  }

  function sleep(ms: number): Promise<void> {
    return new Promise((resolve) => {
      wake = resolve;
      sleepTimer = setTimeout(resolve, ms);
    });
  }

  async function pump(reader: StreamReader, aborted: Promise<never>, arm: () => void): Promise<void> {
    // Own decoder: Hermes' TextDecoder stream mode is not verified (preflight C3, D10).
    const decoder = createUtf8Decoder();
    const parser = createSseParser((message) => {
      let data: unknown = message.data;
      try {
        data = JSON.parse(message.data);
      } catch {
        // Not JSON: hand over the raw string.
      }
      if (!closed) options.onEvent({ event: message.event, data });
    });

    try {
      for (;;) {
        // Raced against the abort (close, idle timeout) so the loop ends even
        // if the reader never settles its pending read (#49720).
        const { done, value } = await Promise.race([reader.read(), aborted]);
        if (done) {
          parser.push(decoder.end());
          return;
        }
        arm();
        if (value) parser.push(decoder.decode(value));
      }
    } finally {
      try {
        // expo/fetch may throw here when the stream is already torn down.
        void reader.cancel().catch(() => undefined);
      } catch {
        // Ignore: the connection is gone either way.
      }
    }
  }

  async function run(): Promise<void> {
    let attempt = 0;
    while (!closed) {
      setState(attempt === 0 ? 'connecting' : 'reconnecting');
      const current = new AbortController();
      controller = current;
      let fatal = false;
      let retryAfterMs = 0;
      const aborted = abortedPromise(current.signal);
      // One timer bounds both the connect (token, request, response headers)
      // and every silence after it: no byte for idleMs counts as a drop. The
      // hub answers at once with `: ok`, then a keep-alive every 20 s.
      let idle: ReturnType<typeof setTimeout> | null = null;
      const arm = () => {
        if (idle) clearTimeout(idle);
        idle = setTimeout(() => current.abort(), idleMs);
      };
      arm();
      try {
        const token = await Promise.race([Promise.resolve(options.getToken()), aborted.promise]);
        if (closed) break;
        const headers: Record<string, string> = { Accept: 'text/event-stream', 'Cache-Control': 'no-cache' };
        if (token) headers.Authorization = `Bearer ${token}`;
        const pending = transport(options.url, { headers, signal: current.signal });
        let response: StreamResponse;
        try {
          response = await Promise.race([pending, aborted.promise]);
        } catch (err) {
          // Gave up waiting: free the response if it still arrives.
          void pending.then(discard, () => undefined);
          throw err;
        }
        if (closed) {
          discard(response);
          break;
        }
        if (response.status === 401) {
          fatal = true;
          discard(response);
          if (token) options.onUnauthorized?.(token);
        } else if (FATAL_STATUS.has(response.status)) {
          fatal = true;
          discard(response);
        } else if (response.status === 200 && response.body && isEventStream(response)) {
          setState('open');
          // Controller decision P4-l: the backoff starts over only after the
          // stream stayed open for the backoff ceiling, so a server or proxy
          // that accepts and drops at once still backs off.
          const openedAt = Date.now();
          try {
            await pump(response.body.getReader(), aborted.promise, arm);
          } finally {
            if (Date.now() - openedAt >= maxMs) attempt = 0;
          }
        } else {
          // 429 (too_many_streams, rate_limited), 5xx, or a 200 that is not
          // an event stream (P4-l): wait at least as long as the server asks
          // (preflight B7).
          retryAfterMs = Math.min((readRetryAfter(response.headers ?? undefined) ?? 0) * 1000, MAX_RETRY_AFTER_MS);
          discard(response);
        }
      } catch {
        // Network error, abort or idle timeout: retry below.
      } finally {
        if (idle) clearTimeout(idle);
        aborted.dispose();
        controller = null;
        current.abort();
      }
      if (closed || fatal) break;
      attempt += 1;
      setState('reconnecting');
      await sleep(Math.max(reconnectDelay(attempt, baseMs, maxMs, random()), retryAfterMs));
    }
    setState('closed');
  }

  void run();

  return {
    close() {
      if (closed) return;
      closed = true;
      controller?.abort();
      if (sleepTimer) clearTimeout(sleepTimer);
      wake?.();
    },
  };
}
