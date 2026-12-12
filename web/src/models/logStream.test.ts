// @vitest-environment node
import { describe, expect, it, vi } from 'vitest'
import { CONNECTION_LOST, isContainerName, logStreamUrl, openLogStream, SseParser } from './logStream'

function handlers() {
  return {
    onOpen: vi.fn<() => void>(),
    onText: vi.fn<(text: string, ts: number) => void>(),
    onEnd: vi.fn<(reason: string) => void>(),
    onFail: vi.fn<(code: string, status: number) => void>(),
  }
}

function streamOf(chunks: string[]): Response {
  const enc = new TextEncoder()
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      for (const chunk of chunks) controller.enqueue(enc.encode(chunk))
      controller.close()
    },
  })
  return new Response(body, { status: 200, headers: { 'Content-Type': 'text/event-stream' } })
}

describe('SseParser', () => {
  it('parses frames that arrive in pieces and ignores comments', () => {
    const p = new SseParser()
    expect(p.push(': ok\n\nevent: log\nda')).toEqual([])
    expect(p.push('ta: {"a":1}\n\nevent: eof\r\ndata: {}\r\n\r\n')).toEqual([
      { event: 'log', data: '{"a":1}' },
      { event: 'eof', data: '{}' },
    ])
  })
})

describe('logStreamUrl', () => {
  it('builds the endpoint with tail and follow', () => {
    expect(logStreamUrl(7, 'web', 500, true)).toBe('/api/v1/devices/7/containers/web/logs?tail=500&follow=true')
  })
  it('encodes the container name as one path segment', () => {
    expect(logStreamUrl(7, '../x?y', 100, false)).toBe('/api/v1/devices/7/containers/..%2Fx%3Fy/logs?tail=100&follow=false')
  })
})

describe('isContainerName', () => {
  it('accepts the names the hub accepts and nothing else', () => {
    expect(['web', 'my_app.1-2', 'a'.repeat(128)].map(isContainerName)).toEqual([true, true, true])
    expect(['', '-web', '../x', 'a/b', 'a b', 'a%2Fb', 'a'.repeat(129)].map(isContainerName)).toEqual(Array(7).fill(false))
  })
})

describe('openLogStream', () => {
  it('delivers text in order and ends on eof', async () => {
    const h = handlers()
    const fetchFn = vi.fn(async () =>
      streamOf([
        ': ok\n\nevent: log\ndata: {"ts":1,"text":"a\\nb"}\n\n',
        'event: log\ndata: {"ts":2,"text":"c\\n"}\n\nevent: eof\ndata: {"error":"time limit reached"}\n\n',
      ]),
    )
    openLogStream('/x', h, fetchFn as unknown as typeof fetch)
    await vi.waitFor(() => expect(h.onEnd).toHaveBeenCalledWith('time limit reached'))
    expect(fetchFn).toHaveBeenCalledWith(
      '/x',
      expect.objectContaining({ credentials: 'same-origin', headers: { Accept: 'text/event-stream' } }),
    )
    expect(h.onOpen).toHaveBeenCalledTimes(1)
    expect(h.onText.mock.calls).toEqual([['a\nb', 1], ['c\n', 2]])
    expect(h.onFail).not.toHaveBeenCalled()
  })

  it('reports the error code of a refused stream', async () => {
    const h = handlers()
    const refused = new Response(JSON.stringify({ error: { code: 'agent_offline', message: 'x' } }), { status: 409 })
    openLogStream('/x', h, (async () => refused) as unknown as typeof fetch)
    await vi.waitFor(() => expect(h.onFail).toHaveBeenCalledWith('agent_offline', 409))
    expect(h.onOpen).not.toHaveBeenCalled()
    expect(h.onEnd).not.toHaveBeenCalled()
  })

  it('reports "error" when a refusal has no JSON body', async () => {
    const h = handlers()
    openLogStream('/x', h, (async () => new Response('<html>', { status: 502 })) as unknown as typeof fetch)
    await vi.waitFor(() => expect(h.onFail).toHaveBeenCalledWith('error', 502))
  })

  it('reports a lost connection when the stream closes without eof', async () => {
    const h = handlers()
    openLogStream('/x', h, (async () => streamOf(['event: log\ndata: {"ts":1,"text":"a"}\n\n'])) as unknown as typeof fetch)
    await vi.waitFor(() => expect(h.onEnd).toHaveBeenCalledWith(CONNECTION_LOST))
  })

  it('reports a lost connection when the request itself fails', async () => {
    const h = handlers()
    openLogStream('/x', h, (async () => Promise.reject(new TypeError('network'))) as unknown as typeof fetch)
    await vi.waitFor(() => expect(h.onEnd).toHaveBeenCalledWith(CONNECTION_LOST))
  })

  it('ends with a lost connection on a malformed frame instead of throwing', async () => {
    const h = handlers()
    openLogStream('/x', h, (async () => streamOf(['event: log\ndata: {not json\n\n'])) as unknown as typeof fetch)
    await vi.waitFor(() => expect(h.onEnd).toHaveBeenCalledWith(CONNECTION_LOST))
    expect(h.onText).not.toHaveBeenCalled()
  })

  it('stays silent after it was stopped', async () => {
    const h = handlers()
    let release: (r: Response) => void = () => {}
    const pending = new Promise<Response>((resolve) => (release = resolve))
    const stop = openLogStream('/x', h, (() => pending) as unknown as typeof fetch)
    stop()
    release(streamOf(['event: log\ndata: {"ts":1,"text":"a"}\n\nevent: eof\ndata: {"error":""}\n\n']))
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(h.onOpen).not.toHaveBeenCalled()
    expect(h.onText).not.toHaveBeenCalled()
    expect(h.onEnd).not.toHaveBeenCalled()
  })

  it('aborts the request when stopped', async () => {
    const h = handlers()
    let signal: AbortSignal | undefined
    const stop = openLogStream('/x', h, ((_url: string, init: RequestInit) => {
      signal = init.signal ?? undefined
      return new Promise<Response>(() => {})
    }) as unknown as typeof fetch)
    expect(signal?.aborted).toBe(false)
    stop()
    expect(signal?.aborted).toBe(true)
  })
})
