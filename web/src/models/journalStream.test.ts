// @vitest-environment node
import { describe, expect, it, vi } from 'vitest'
import {
  CONNECTION_LOST,
  COMMON_UNITS,
  isUnitName,
  JOURNAL_PRIORITIES,
  journalStreamUrl,
  openJournalStream,
  type JournalEntry,
} from './journalStream'

function handlers() {
  return {
    onOpen: vi.fn<() => void>(),
    onEntry: vi.fn<(e: JournalEntry) => void>(),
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

describe('isUnitName', () => {
  it('accepts systemd unit names and rejects everything else', () => {
    for (const ok of ['nginx.service', 'user@1000.service', 'dev-disk-by\\x2duuid.device', 'a', 'a'.repeat(255)]) expect(isUnitName(ok), ok).toBe(true)
    for (const bad of ['', '-f', 'a b', 'a;b', 'nginx*', 'a/b', '单元', 'a'.repeat(256)]) expect(isUnitName(bad), bad).toBe(false)
    for (const u of COMMON_UNITS) expect(isUnitName(u), u).toBe(true)
  })
})

describe('JOURNAL_PRIORITIES', () => {
  it('lists the eight levels from most to least important', () => {
    expect(JOURNAL_PRIORITIES).toEqual(['emerg', 'alert', 'crit', 'err', 'warning', 'notice', 'info', 'debug'])
  })
})

describe('journalStreamUrl', () => {
  it('leaves out an empty unit and priority', () => {
    expect(journalStreamUrl(7, { unit: '', priority: '', tail: 100, follow: true })).toBe('/api/v1/devices/7/logs/journal?tail=100&follow=true')
  })
  it('passes unit and priority', () => {
    expect(journalStreamUrl(7, { unit: 'user@1000.service', priority: 'err', tail: 500, follow: true })).toBe(
      '/api/v1/devices/7/logs/journal?unit=user%401000.service&priority=err&tail=500&follow=true',
    )
  })
})

describe('openJournalStream', () => {
  it('delivers one entry per log event and ends on eof', async () => {
    const h = handlers()
    const fetchFn = vi.fn(async () =>
      streamOf([
        ': ping\n\nevent: log\ndata: {"ts":1,"unit":"a.service","priority":"err","text":"x\\ty"}\n\n',
        'event: log\ndata: {"ts":2,"unit":"","priority":"info","text":"a\\nb"}\n\nevent: eof\ndata: {"error":""}\n\n',
      ]),
    )
    openJournalStream('/x', h, fetchFn as unknown as typeof fetch)
    await vi.waitFor(() => expect(h.onEnd).toHaveBeenCalledWith(''))
    expect(fetchFn).toHaveBeenCalledWith(
      '/x',
      expect.objectContaining({ credentials: 'same-origin', headers: { Accept: 'text/event-stream' } }),
    )
    expect(h.onOpen).toHaveBeenCalledTimes(1)
    expect(h.onEntry.mock.calls).toEqual([
      [{ ts: 1, unit: 'a.service', priority: 'err', text: 'x\ty' }],
      [{ ts: 2, unit: '', priority: 'info', text: 'a\nb' }],
    ])
    expect(h.onFail).not.toHaveBeenCalled()
  })

  it('passes the reason of an eof on', async () => {
    const h = handlers()
    openJournalStream('/x', h, (async () => streamOf(['event: eof\ndata: {"error":"system logs are disabled"}\n\n'])) as unknown as typeof fetch)
    await vi.waitFor(() => expect(h.onEnd).toHaveBeenCalledWith('system logs are disabled'))
  })

  it('skips entries of an unknown shape', async () => {
    const h = handlers()
    openJournalStream(
      '/x',
      h,
      (async () =>
        streamOf([
          'event: log\ndata: {"ts":1,"unit":"a","priority":"loud","text":"x"}\n\n',
          'event: log\ndata: {"ts":"1","unit":"a","priority":"err","text":"x"}\n\n',
          'event: log\ndata: {"ts":1,"priority":"err","text":"x"}\n\n',
          'event: log\ndata: null\n\n',
          'event: log\ndata: {"ts":3,"unit":"b","priority":"debug","text":"ok"}\n\n',
          'event: eof\ndata: {"error":""}\n\n',
        ])) as unknown as typeof fetch,
    )
    await vi.waitFor(() => expect(h.onEnd).toHaveBeenCalledWith(''))
    expect(h.onEntry.mock.calls).toEqual([[{ ts: 3, unit: 'b', priority: 'debug', text: 'ok' }]])
  })

  it('reports the error code of a refused stream', async () => {
    const h = handlers()
    const refused = new Response(JSON.stringify({ error: { code: 'capability_missing', message: 'x' } }), { status: 409 })
    openJournalStream('/x', h, (async () => refused) as unknown as typeof fetch)
    await vi.waitFor(() => expect(h.onFail).toHaveBeenCalledWith('capability_missing', 409))
    expect(h.onOpen).not.toHaveBeenCalled()
  })

  it('reports a lost connection on a malformed frame', async () => {
    const h = handlers()
    openJournalStream('/x', h, (async () => streamOf(['event: log\ndata: {not json\n\n'])) as unknown as typeof fetch)
    await vi.waitFor(() => expect(h.onEnd).toHaveBeenCalledWith(CONNECTION_LOST))
    expect(h.onEntry).not.toHaveBeenCalled()
  })

  it('stays silent after it was stopped', async () => {
    const h = handlers()
    let release: (r: Response) => void = () => {}
    const pending = new Promise<Response>((resolve) => (release = resolve))
    const stop = openJournalStream('/x', h, (() => pending) as unknown as typeof fetch)
    stop()
    release(streamOf(['event: log\ndata: {"ts":1,"unit":"","priority":"info","text":"a"}\n\n']))
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(h.onOpen).not.toHaveBeenCalled()
    expect(h.onEntry).not.toHaveBeenCalled()
    expect(h.onEnd).not.toHaveBeenCalled()
  })
})
