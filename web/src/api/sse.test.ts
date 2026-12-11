import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { openStream, POLL_MS, resetStreamsForTest, RETRY_MS, streamStatus } from './sse'

class FakeEventSource {
  static all: FakeEventSource[] = []
  url: string
  closed = false
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  private listeners = new Map<string, Array<(e: MessageEvent) => void>>()
  constructor(url: string) {
    this.url = url
    FakeEventSource.all.push(this)
  }
  addEventListener(name: string, fn: (e: MessageEvent) => void) {
    this.listeners.set(name, [...(this.listeners.get(name) ?? []), fn])
  }
  close() {
    this.closed = true
  }
  emit(name: string, data: unknown) {
    for (const fn of this.listeners.get(name) ?? []) fn(new MessageEvent(name, { data: JSON.stringify(data) }))
  }
  get topics() {
    return new URL(this.url, 'http://x').searchParams.get('topics')
  }
  static open() {
    return FakeEventSource.all.filter((s) => !s.closed)
  }
}

beforeEach(() => {
  FakeEventSource.all = []
  vi.useFakeTimers()
  vi.stubGlobal('EventSource', FakeEventSource)
})

afterEach(() => {
  resetStreamsForTest()
  vi.useRealTimers()
})

describe('openStream', () => {
  it('shares one connection between non-device topics', () => {
    openStream(['overview'], () => {})
    openStream(['alerts'], () => {})
    const open = FakeEventSource.open()
    expect(open).toHaveLength(1)
    expect(open[0]!.topics).toBe('alerts,overview')
    expect(FakeEventSource.all[0]!.closed).toBe(true)
  })

  it('routes events to the subscribers of their topic', () => {
    const overview = vi.fn()
    const alerts = vi.fn()
    openStream(['overview'], overview)
    openStream(['alerts'], alerts)
    const es = FakeEventSource.open()[0]!
    es.emit('device.status', { id: 1, online: true, last_seen: 5 })
    es.emit('alert.fired', { id: 9 })
    expect(overview).toHaveBeenCalledWith('device.status', { id: 1, online: true, last_seen: 5 })
    expect(overview).toHaveBeenCalledTimes(1)
    expect(alerts).toHaveBeenCalledWith('alert.fired', { id: 9 })
  })

  it('opens a separate connection per device topic', () => {
    const dev = vi.fn()
    openStream(['overview'], () => {})
    openStream(['device:12'], dev)
    const open = FakeEventSource.open()
    expect(open.map((s) => s.topics).sort()).toEqual(['device:12', 'overview'])
    open.find((s) => s.topics === 'device:12')!.emit('metrics', { ts: 1, samples: [] })
    expect(dev).toHaveBeenCalledWith('metrics', { ts: 1, samples: [] })
  })

  it('retries every 5 s, polls every 15 s while down and resyncs once on reconnect', () => {
    const poll = vi.fn()
    openStream(['overview'], () => {}, { onPoll: poll })
    FakeEventSource.all[0]!.onerror?.()
    expect(streamStatus.disconnected).toBe(true)
    expect(FakeEventSource.all[0]!.closed).toBe(true)
    vi.advanceTimersByTime(RETRY_MS)
    expect(FakeEventSource.all).toHaveLength(2)
    FakeEventSource.all[1]!.onerror?.()
    vi.advanceTimersByTime(POLL_MS - RETRY_MS)
    expect(poll).toHaveBeenCalledTimes(1)
    vi.advanceTimersByTime(RETRY_MS)
    const latest = FakeEventSource.all.at(-1)!
    latest.onopen?.()
    expect(streamStatus.disconnected).toBe(false)
    expect(poll).toHaveBeenCalledTimes(2)
    vi.advanceTimersByTime(POLL_MS * 3)
    expect(poll).toHaveBeenCalledTimes(2)
  })

  it('closes the connection when the last subscriber leaves', () => {
    const a = openStream(['overview'], () => {})
    const b = openStream(['overview'], () => {})
    a()
    expect(FakeEventSource.open()).toHaveLength(1)
    b()
    b()
    expect(FakeEventSource.open()).toHaveLength(0)
  })

  it('listens to extra event names on request', () => {
    const fn = vi.fn()
    openStream(['attention'], fn, { events: ['attention.changed'] })
    FakeEventSource.open()[0]!.emit('attention.changed', { n: 1 })
    expect(fn).toHaveBeenCalledWith('attention.changed', { n: 1 })
  })
})
