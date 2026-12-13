import { openHubStream, reconnectDelay, type HubStreamOptions, type StreamEvent, type StreamState, type StreamTransport } from '../stream';

interface Script {
  /** 0 means the transport itself rejects (network down). */
  status: number;
  /** Text chunks are UTF-8 encoded; byte chunks are sent as they are. */
  chunks?: (string | Uint8Array)[];
  /** After the chunks: 'close' ends the body, 'hang' waits until aborted. */
  end?: 'close' | 'hang';
  /** With end 'close': the body ends this long after the chunks instead of at once. */
  closeAfterMs?: number;
  /** A 200 gets Content-Type text/event-stream unless these headers set one. */
  headers?: Record<string, string>;
  /** The transport promise never settles and ignores the abort signal. */
  stall?: boolean;
}

const encoder = new TextEncoder();

function scripted(scripts: Script[]) {
  const calls: { url: string; headers: Record<string, string> }[] = [];
  const transport: StreamTransport = async (url, init) => {
    calls.push({ url, headers: init.headers });
    const script = scripts[Math.min(calls.length - 1, scripts.length - 1)];
    if (script.stall) return new Promise<never>(() => undefined);
    if (script.status === 0) throw new Error('network down');
    const lower: Record<string, string> = {};
    for (const [key, value] of Object.entries(script.headers ?? {})) lower[key.toLowerCase()] = value;
    const headers = { get: (name: string) => lower[name.toLowerCase()] ?? null };
    if (script.status !== 200) return { status: script.status, headers, body: null };
    lower['content-type'] ??= 'text/event-stream';
    const queue = [...(script.chunks ?? [])];
    return {
      status: 200,
      headers,
      body: {
        getReader: () => ({
          read: () => {
            const next = queue.shift();
            if (next !== undefined) {
              return Promise.resolve({ done: false, value: typeof next === 'string' ? encoder.encode(next) : next });
            }
            if (script.end === 'hang') {
              return new Promise<{ done: boolean; value?: Uint8Array }>((_resolve, reject) => {
                init.signal.addEventListener('abort', () => reject(new Error('aborted')));
              });
            }
            if (script.closeAfterMs !== undefined) {
              return new Promise<{ done: boolean; value?: Uint8Array }>((resolve, reject) => {
                const timer = setTimeout(() => resolve({ done: true }), script.closeAfterMs);
                init.signal.addEventListener('abort', () => {
                  clearTimeout(timer);
                  reject(new Error('aborted'));
                });
              });
            }
            return Promise.resolve({ done: true });
          },
          cancel: () => Promise.resolve(),
        }),
      },
    };
  };
  return { calls, transport };
}

function open(scripts: Script[], extra: Partial<HubStreamOptions> = {}) {
  const { calls, transport } = scripted(scripts);
  const events: StreamEvent[] = [];
  const states: StreamState[] = [];
  const onUnauthorized = jest.fn();
  const stream = openHubStream({
    url: 'http://hub/api/v1/stream?topics=overview',
    getToken: () => 'ovp_mob_abc',
    onEvent: (e) => events.push(e),
    onState: (s) => states.push(s),
    onUnauthorized,
    transport,
    random: () => 1,
    ...extra,
  });
  return { calls, events, states, onUnauthorized, stream };
}

const flush = () => jest.advanceTimersByTimeAsync(0);

describe('reconnectDelay', () => {
  it('doubles up to the cap and applies jitter', () => {
    expect(reconnectDelay(1, 1000, 30000, 1)).toBe(1000);
    expect(reconnectDelay(2, 1000, 30000, 1)).toBe(2000);
    expect(reconnectDelay(3, 1000, 30000, 1)).toBe(4000);
    expect(reconnectDelay(10, 1000, 30000, 1)).toBe(30000);
    expect(reconnectDelay(1, 1000, 30000, 0)).toBe(500);
  });
});

describe('openHubStream', () => {
  beforeEach(() => {
    jest.useFakeTimers();
  });

  afterEach(() => {
    jest.useRealTimers();
  });

  it('sends the token and delivers parsed events', async () => {
    const s = open([
      {
        status: 200,
        chunks: [': ok\n\n', 'event: device.status\ndata: {"id":1,"online":true,"last_seen":5}\n\n', 'data: plain\n\n'],
        end: 'hang',
      },
    ]);
    await flush();
    expect(s.calls).toHaveLength(1);
    expect(s.calls[0].url).toBe('http://hub/api/v1/stream?topics=overview');
    expect(s.calls[0].headers).toEqual({
      Accept: 'text/event-stream',
      'Cache-Control': 'no-cache',
      Authorization: 'Bearer ovp_mob_abc',
    });
    expect(s.events).toEqual([
      { event: 'device.status', data: { id: 1, online: true, last_seen: 5 } },
      { event: 'message', data: 'plain' },
    ]);
    expect(s.states).toEqual(['connecting', 'open']);

    s.stream.close();
    await flush();
    expect(s.states).toEqual(['connecting', 'open', 'closed']);
    expect(jest.getTimerCount()).toBe(0);
  });

  it('decodes UTF-8 split across chunks without the global TextDecoder (preflight C3)', async () => {
    const bytes = encoder.encode('event: device.status\ndata: {"name":"客厅 \u{1F4F1}"}\n\n');
    const at = bytes.indexOf(0xe5) + 1; // inside 客 (E5 AE A2)
    const emoji = bytes.indexOf(0xf0) + 2; // inside the 4-byte emoji
    const saved = globalThis.TextDecoder;
    // Hermes' TextDecoder stream mode is not verified (D10); the stream must not need it.
    (globalThis as { TextDecoder?: unknown }).TextDecoder = undefined;
    try {
      const s = open([
        {
          status: 200,
          chunks: [bytes.subarray(0, at), bytes.subarray(at, emoji), bytes.subarray(emoji)],
          end: 'hang',
        },
      ]);
      await flush();
      expect(s.events).toEqual([{ event: 'device.status', data: { name: '客厅 \u{1F4F1}' } }]);
      s.stream.close();
      await flush();
    } finally {
      globalThis.TextDecoder = saved;
    }
  });

  it('starts every connection with a fresh decoder', async () => {
    const bytes = encoder.encode('中');
    const s = open([
      // The first body ends in the middle of a character.
      { status: 200, chunks: ['data: a\n\n', bytes.subarray(0, 2)], end: 'close' },
      { status: 200, chunks: ['data: b\n\n'], end: 'hang' },
    ]);
    await flush();
    await jest.advanceTimersByTimeAsync(1000);
    expect(s.events).toEqual([
      { event: 'message', data: 'a' },
      { event: 'message', data: 'b' },
    ]);
    s.stream.close();
    await flush();
  });

  it('reconnects after the server closes the stream', async () => {
    const s = open([
      { status: 200, chunks: ['data: 1\n\n'], end: 'close' },
      { status: 200, chunks: ['data: 2\n\n'], end: 'hang' },
    ]);
    await flush();
    expect(s.calls).toHaveLength(1);
    expect(s.states).toEqual(['connecting', 'open', 'reconnecting']);

    await jest.advanceTimersByTimeAsync(999);
    expect(s.calls).toHaveLength(1);
    await jest.advanceTimersByTimeAsync(1);
    expect(s.calls).toHaveLength(2);
    expect(s.events).toEqual([
      { event: 'message', data: 1 },
      { event: 'message', data: 2 },
    ]);
    expect(s.states).toEqual(['connecting', 'open', 'reconnecting', 'open']);
    s.stream.close();
    await flush();
  });

  it('backs off exponentially while the network is down', async () => {
    const s = open([{ status: 0 }]);
    await flush();
    expect(s.calls).toHaveLength(1);
    await jest.advanceTimersByTimeAsync(1000);
    expect(s.calls).toHaveLength(2);
    await jest.advanceTimersByTimeAsync(1999);
    expect(s.calls).toHaveLength(2);
    await jest.advanceTimersByTimeAsync(1);
    expect(s.calls).toHaveLength(3);
    await jest.advanceTimersByTimeAsync(4000);
    expect(s.calls).toHaveLength(4);
    expect(s.states).toEqual(['connecting', 'reconnecting']);
    s.stream.close();
    await flush();
  });

  it('retries 429 and 5xx', async () => {
    const s = open([{ status: 429 }, { status: 503 }, { status: 200, end: 'hang' }]);
    await flush();
    await jest.advanceTimersByTimeAsync(1000);
    await jest.advanceTimersByTimeAsync(2000);
    expect(s.calls).toHaveLength(3);
    expect(s.states[s.states.length - 1]).toBe('open');
    s.stream.close();
    await flush();
  });

  it('waits at least Retry-After before retrying a 429 (preflight B7)', async () => {
    const s = open([{ status: 429, headers: { 'Retry-After': '10' } }, { status: 200, end: 'hang' }]);
    await flush();
    await jest.advanceTimersByTimeAsync(9999);
    expect(s.calls).toHaveLength(1);
    await jest.advanceTimersByTimeAsync(1);
    expect(s.calls).toHaveLength(2);
    s.stream.close();
    await flush();
  });

  it('keeps the longer backoff when Retry-After is shorter', async () => {
    const s = open([{ status: 429, headers: { 'Retry-After': '2' } }, { status: 200, end: 'hang' }], {
      backoff: { baseMs: 5000, maxMs: 30000 },
    });
    await flush();
    await jest.advanceTimersByTimeAsync(4999);
    expect(s.calls).toHaveLength(1);
    await jest.advanceTimersByTimeAsync(1);
    expect(s.calls).toHaveLength(2);
    s.stream.close();
    await flush();
  });

  it('caps Retry-After at 10 minutes', async () => {
    const s = open([{ status: 503, headers: { 'Retry-After': '3600' } }, { status: 200, end: 'hang' }]);
    await flush();
    await jest.advanceTimersByTimeAsync(599999);
    expect(s.calls).toHaveLength(1);
    await jest.advanceTimersByTimeAsync(1);
    expect(s.calls).toHaveLength(2);
    s.stream.close();
    await flush();
  });

  it('treats a connect that never answers as a drop (review I1)', async () => {
    const s = open([{ status: 200, stall: true }, { status: 200, chunks: ['data: 1\n\n'], end: 'hang' }], {
      idleTimeoutMs: 45000,
    });
    await flush();
    expect(s.states).toEqual(['connecting']);
    await jest.advanceTimersByTimeAsync(44999);
    expect(s.states).toEqual(['connecting']);
    await jest.advanceTimersByTimeAsync(1);
    expect(s.states).toEqual(['connecting', 'reconnecting']);
    expect(s.calls).toHaveLength(1);
    await jest.advanceTimersByTimeAsync(1000);
    expect(s.calls).toHaveLength(2);
    expect(s.events).toEqual([{ event: 'message', data: 1 }]);
    expect(s.states).toEqual(['connecting', 'reconnecting', 'open']);
    s.stream.close();
    await flush();
    expect(s.states[s.states.length - 1]).toBe('closed');
    expect(jest.getTimerCount()).toBe(0);
  });

  it('closes while a connect hangs', async () => {
    const s = open([{ status: 200, stall: true }]);
    await flush();
    expect(s.states).toEqual(['connecting']);
    s.stream.close();
    await flush();
    expect(s.states).toEqual(['connecting', 'closed']);
    expect(jest.getTimerCount()).toBe(0);
    await jest.advanceTimersByTimeAsync(120000);
    expect(s.calls).toHaveLength(1);
  });

  it('closes while getToken hangs', async () => {
    const s = open([{ status: 200, end: 'hang' }], { getToken: () => new Promise<string>(() => undefined) });
    await flush();
    s.stream.close();
    await flush();
    expect(s.calls).toHaveLength(0);
    expect(s.states).toEqual(['connecting', 'closed']);
    expect(jest.getTimerCount()).toBe(0);
  });

  it('stays open while keep-alives arrive more often than the idle timeout', async () => {
    const calls: number[] = [];
    const transport: StreamTransport = async (_url, init) => {
      calls.push(1);
      return {
        status: 200,
        headers: { get: (name: string) => (name.toLowerCase() === 'content-type' ? 'text/event-stream' : null) },
        body: {
          getReader: () => ({
            read: () =>
              new Promise<{ done: boolean; value?: Uint8Array }>((resolve, reject) => {
                const timer = setTimeout(() => resolve({ done: false, value: encoder.encode(': keep-alive\n\n') }), 20000);
                init.signal.addEventListener('abort', () => {
                  clearTimeout(timer);
                  reject(new Error('aborted'));
                });
              }),
            cancel: () => Promise.resolve(),
          }),
        },
      };
    };
    const states: StreamState[] = [];
    const stream = openHubStream({
      url: 'http://hub/api/v1/stream',
      getToken: () => 'ovp_mob_abc',
      onEvent: () => undefined,
      onState: (st) => states.push(st),
      transport,
      idleTimeoutMs: 45000,
    });
    await jest.advanceTimersByTimeAsync(100000);
    expect(calls).toHaveLength(1);
    expect(states).toEqual(['connecting', 'open']);
    stream.close();
    await flush();
    expect(states).toEqual(['connecting', 'open', 'closed']);
    expect(jest.getTimerCount()).toBe(0);
  });

  // Controller decision P4-l: a 200 that is not an event stream is a failure,
  // and the backoff only starts over after a connection stayed open maxMs.
  it('backs off on a 200 that is not an event stream, such as a login page', async () => {
    const s = open([
      { status: 200, headers: { 'Content-Type': 'text/html; charset=utf-8' }, chunks: ['data: no\n\n'], end: 'close' },
    ]);
    await flush();
    expect(s.calls).toHaveLength(1);
    await jest.advanceTimersByTimeAsync(1000);
    expect(s.calls).toHaveLength(2);
    await jest.advanceTimersByTimeAsync(1999);
    expect(s.calls).toHaveLength(2);
    await jest.advanceTimersByTimeAsync(1);
    expect(s.calls).toHaveLength(3);
    await jest.advanceTimersByTimeAsync(4000);
    expect(s.calls).toHaveLength(4);
    expect(s.events).toEqual([]);
    expect(s.states).toEqual(['connecting', 'reconnecting']);
    s.stream.close();
    await flush();
  });

  it('backs off on a 200 without a Content-Type', async () => {
    const s = open([{ status: 200, headers: { 'Content-Type': '' }, end: 'hang' }]);
    await flush();
    expect(s.states).toEqual(['connecting', 'reconnecting']);
    s.stream.close();
    await flush();
  });

  it('accepts the event-stream type in any case and with parameters', async () => {
    const s = open([{ status: 200, headers: { 'Content-Type': 'Text/Event-Stream ; charset=utf-8' }, chunks: ['data: 1\n\n'], end: 'hang' }]);
    await flush();
    expect(s.states).toEqual(['connecting', 'open']);
    expect(s.events).toEqual([{ event: 'message', data: 1 }]);
    s.stream.close();
    await flush();
  });

  it('keeps backing off when event streams close right after opening', async () => {
    const s = open([{ status: 200, chunks: [': ok\n\n'], end: 'close' }]);
    await flush();
    expect(s.calls).toHaveLength(1);
    await jest.advanceTimersByTimeAsync(1000);
    expect(s.calls).toHaveLength(2);
    await jest.advanceTimersByTimeAsync(1999);
    expect(s.calls).toHaveLength(2);
    await jest.advanceTimersByTimeAsync(1);
    expect(s.calls).toHaveLength(3);
    await jest.advanceTimersByTimeAsync(3999);
    expect(s.calls).toHaveLength(3);
    await jest.advanceTimersByTimeAsync(1);
    expect(s.calls).toHaveLength(4);
    s.stream.close();
    await flush();
  });

  it('starts the backoff over after a stream stayed open for maxMs', async () => {
    const s = open([
      { status: 200, end: 'close' },
      { status: 200, end: 'close' },
      // Open for exactly the 30 s ceiling, then dropped.
      { status: 200, chunks: [': ok\n\n'], end: 'close', closeAfterMs: 30000 },
      { status: 200, end: 'hang' },
    ]);
    await flush();
    await jest.advanceTimersByTimeAsync(1000); // second call
    await jest.advanceTimersByTimeAsync(2000); // third call, opens at t = 3000
    expect(s.calls).toHaveLength(3);
    await jest.advanceTimersByTimeAsync(30000); // dropped at t = 33000
    expect(s.calls).toHaveLength(3);
    await jest.advanceTimersByTimeAsync(999);
    expect(s.calls).toHaveLength(3);
    await jest.advanceTimersByTimeAsync(1); // the first delay again, not 4000
    expect(s.calls).toHaveLength(4);
    s.stream.close();
    await flush();
  });

  it('does not start the backoff over when a stream drops before maxMs', async () => {
    const s = open([
      { status: 200, end: 'close' },
      { status: 200, chunks: [': ok\n\n'], end: 'close', closeAfterMs: 29999 },
      { status: 200, end: 'hang' },
    ]);
    await flush();
    await jest.advanceTimersByTimeAsync(1000); // second call, opens at t = 1000
    await jest.advanceTimersByTimeAsync(29999); // dropped
    expect(s.calls).toHaveLength(2);
    await jest.advanceTimersByTimeAsync(1999);
    expect(s.calls).toHaveLength(2);
    await jest.advanceTimersByTimeAsync(1); // attempt 2: 2000
    expect(s.calls).toHaveLength(3);
    s.stream.close();
    await flush();
  });

  it('stops on 401 and reports the token that failed', async () => {
    const s = open([{ status: 401 }]);
    await flush();
    await jest.advanceTimersByTimeAsync(60000);
    expect(s.calls).toHaveLength(1);
    expect(s.onUnauthorized).toHaveBeenCalledTimes(1);
    // Preflight C1: a late 401 for an old token must not sign out a new session.
    expect(s.onUnauthorized).toHaveBeenCalledWith('ovp_mob_abc');
    expect(s.states).toEqual(['connecting', 'closed']);
  });

  it('stops on 401 without a callback when no token was sent', async () => {
    const s = open([{ status: 401 }], { getToken: () => null });
    await flush();
    expect(s.calls[0].headers.Authorization).toBeUndefined();
    expect(s.onUnauthorized).not.toHaveBeenCalled();
    expect(s.states).toEqual(['connecting', 'closed']);
  });

  it('stops on 403 and 404 without reporting unauthorized', async () => {
    for (const status of [403, 404]) {
      const s = open([{ status }]);
      await flush();
      await jest.advanceTimersByTimeAsync(60000);
      expect(s.calls).toHaveLength(1);
      expect(s.onUnauthorized).not.toHaveBeenCalled();
      expect(s.states).toEqual(['connecting', 'closed']);
    }
  });

  it('treats silence longer than the idle timeout as a drop', async () => {
    const s = open(
      [
        { status: 200, chunks: [': ok\n\n'], end: 'hang' },
        { status: 200, end: 'hang' },
      ],
      { idleTimeoutMs: 45000 },
    );
    await flush();
    expect(s.states).toEqual(['connecting', 'open']);
    await jest.advanceTimersByTimeAsync(45000);
    expect(s.states).toEqual(['connecting', 'open', 'reconnecting']);
    await jest.advanceTimersByTimeAsync(1000);
    expect(s.calls).toHaveLength(2);
    s.stream.close();
    await flush();
  });

  it('does nothing after close', async () => {
    const s = open([{ status: 0 }]);
    await flush();
    s.stream.close();
    s.stream.close();
    await jest.advanceTimersByTimeAsync(120000);
    expect(s.calls).toHaveLength(1);
    expect(s.states[s.states.length - 1]).toBe('closed');
    expect(jest.getTimerCount()).toBe(0);
  });

  it('delivers no events after close', async () => {
    const s = open([{ status: 200, chunks: ['data: 1\n\n'], end: 'hang' }]);
    s.stream.close();
    await flush();
    await jest.advanceTimersByTimeAsync(60000);
    expect(s.events).toEqual([]);
    expect(s.calls.length).toBeLessThanOrEqual(1);
    expect(s.states[s.states.length - 1]).toBe('closed');
  });
});
