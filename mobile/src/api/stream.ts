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
  /** Default { baseMs: 1000, maxMs: 30000 }. */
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

  async function pump(reader: StreamReader, current: AbortController): Promise<void> {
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

    // An abort (close, idle timeout) ends the loop even if the reader never
    // settles its pending read.
    let rejectAborted: (reason: Error) => void = () => undefined;
    const aborted = new Promise<never>((_resolve, reject) => {
      rejectAborted = reject;
    });
    aborted.catch(() => undefined);
    const onAbort = () => rejectAborted(new Error('aborted'));
    if (current.signal.aborted) onAbort();
    else current.signal.addEventListener('abort', onAbort);

    let idle: ReturnType<typeof setTimeout> | null = null;
    const arm = () => {
      if (idle) clearTimeout(idle);
      idle = setTimeout(() => current.abort(), idleMs);
    };
    arm();
    try {
      for (;;) {
        const { done, value } = await Promise.race([reader.read(), aborted]);
        if (done) {
          parser.push(decoder.end());
          return;
        }
        arm();
        if (value) parser.push(decoder.decode(value));
      }
    } finally {
      if (idle) clearTimeout(idle);
      current.signal.removeEventListener('abort', onAbort);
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
      try {
        const token = await options.getToken();
        if (closed) break;
        const headers: Record<string, string> = { Accept: 'text/event-stream', 'Cache-Control': 'no-cache' };
        if (token) headers.Authorization = `Bearer ${token}`;
        const response = await transport(options.url, { headers, signal: current.signal });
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
        } else if (response.status === 200 && response.body) {
          attempt = 0;
          setState('open');
          await pump(response.body.getReader(), current);
        } else {
          // 429 (too_many_streams, rate_limited), 5xx: wait at least as long
          // as the hub asks (preflight B7).
          retryAfterMs = (readRetryAfter(response.headers ?? undefined) ?? 0) * 1000;
          discard(response);
        }
      } catch {
        // Network error, abort or idle timeout: retry below.
      } finally {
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
