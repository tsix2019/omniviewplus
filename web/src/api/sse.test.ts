import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { HIDDEN_GRACE_MS, openStream, POLL_MS, resetStreamsForTest, RETRY_MS, streamStatus } from './sse'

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

// Connections follow their subscribers once per tick.
const tick = () => Promise.resolve()

let hidden = false
function setHidden(value: boolean) {
  hidden = value
  document.dispatchEvent(new Event('visibilitychange'))
}

beforeEach(() => {
  FakeEventSource.all = []
  hidden = false
  vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
  vi.useFakeTimers()
  vi.stubGlobal('EventSource', FakeEventSource)
})

afterEach(() => {
  resetStreamsForTest()
  vi.useRealTimers()
})

describe('openStream', () => {
  it('opens one connection per tab for every topic, including a device', async () => {
    openStream(['overview'], () => {})
    openStream(['alerts'], () => {})
    openStream(['device:12', 'overview'], () => {})
    await tick()
    expect(FakeEventSource.all).toHaveLength(1)
    expect(FakeEventSource.open()[0]!.topics).toBe('alerts,device:12,overview')
  })

  it('routes events to the subscribers of their topic', async () => {
    const overview = vi.fn()
    const alerts = vi.fn()
    const device = vi.fn()
    openStream(['overview'], overview)
    openStream(['alerts'], alerts)
    openStream(['device:12'], device)
    await tick()
    const es = FakeEventSource.open()[0]!
    es.emit('device.status', { id: 1, online: true, last_seen: 5 })
    es.emit('alert.fired', { id: 9 })
    es.emit('metrics', { ts: 1, samples: [] })
    es.emit('probe', { id: 3, ok: true, latency_ms: 1, checked_at: 1 })
    expect(overview.mock.calls).toEqual([['device.status', { id: 1, online: true, last_seen: 5 }]])
    expect(alerts.mock.calls).toEqual([['alert.fired', { id: 9 }]])
    expect(device.mock.calls.map((c) => c[0])).toEqual(['metrics', 'probe'])
  })

  it('reconnects once when one page leaves and the next one joins', async () => {
    openStream(['alerts'], () => {})
    const leave = openStream(['overview', 'alerts'], () => {})
    await tick()
    leave()
    openStream(['device:4', 'overview'], () => {})
    await tick()
    expect(FakeEventSource.all).toHaveLength(2)
    expect(FakeEventSource.open().map((s) => s.topics)).toEqual(['alerts,device:4,overview'])
  })

  it('moves to the next device on the same connection', async () => {
    const a = vi.fn()
    const b = vi.fn()
    const leave = openStream(['device:4'], a)
    await tick()
    leave()
    openStream(['device:5'], b)
    await tick()
    expect(FakeEventSource.open().map((s) => s.topics)).toEqual(['device:5'])
    FakeEventSource.open()[0]!.emit('metrics', { ts: 2, samples: [] })
    expect(a).not.toHaveBeenCalled()
    expect(b).toHaveBeenCalledTimes(1)
  })

  it('keeps device events apart when two devices are watched at once', async () => {
    const a = vi.fn()
    const b = vi.fn()
    openStream(['device:4'], a)
    openStream(['device:5'], b)
    await tick()
    expect(FakeEventSource.open().map((s) => s.topics).sort()).toEqual(['device:4', 'device:5'])
    FakeEventSource.open().find((s) => s.topics === 'device:5')!.emit('metrics', { ts: 1, samples: [] })
    expect(a).not.toHaveBeenCalled()
    expect(b).toHaveBeenCalledTimes(1)
  })

  it('reloads the subscribers that may have missed events while the topics changed', async () => {
    const old = vi.fn()
    const fresh = vi.fn()
    openStream(['alerts'], () => {}, { onPoll: old })
    await tick()
    FakeEventSource.all[0]!.onopen?.()
    expect(old).not.toHaveBeenCalled()
    openStream(['overview'], () => {}, { onPoll: fresh })
    await tick()
    FakeEventSource.all[1]!.onopen?.()
    expect(old.mock.calls).toEqual([['resync']])
    // The new subscriber loads its own data when it starts.
    expect(fresh).not.toHaveBeenCalled()
  })

  it('retries every 5 s, polls every 15 s while down and resyncs once on reconnect', async () => {
    const poll = vi.fn()
    openStream(['overview'], () => {}, { onPoll: poll })
    await tick()
    FakeEventSource.all[0]!.onerror?.()
    expect(streamStatus.disconnected).toBe(true)
    expect(FakeEventSource.all[0]!.closed).toBe(true)
    vi.advanceTimersByTime(RETRY_MS)
    expect(FakeEventSource.all).toHaveLength(2)
    FakeEventSource.all[1]!.onerror?.()
    vi.advanceTimersByTime(POLL_MS - RETRY_MS)
    expect(poll.mock.calls).toEqual([['poll']])
    vi.advanceTimersByTime(RETRY_MS)
    const latest = FakeEventSource.all.at(-1)!
    latest.onopen?.()
    expect(streamStatus.disconnected).toBe(false)
    // The reload after the gap says so: callers reload more than on a poll.
    expect(poll.mock.calls).toEqual([['poll'], ['resync']])
    vi.advanceTimersByTime(POLL_MS * 3)
    expect(poll).toHaveBeenCalledTimes(2)
  })

  it('closes the connection when the last subscriber leaves', async () => {
    const a = openStream(['overview'], () => {})
    const b = openStream(['overview'], () => {})
    await tick()
    a()
    await tick()
    expect(FakeEventSource.open()).toHaveLength(1)
    b()
    b()
    await tick()
    expect(FakeEventSource.open()).toHaveLength(0)
  })

  it('listens to extra event names on request', async () => {
    const fn = vi.fn()
    openStream(['attention'], fn, { events: ['attention.changed'] })
    await tick()
    FakeEventSource.open()[0]!.emit('attention.changed', { n: 1 })
    expect(fn).toHaveBeenCalledWith('attention.changed', { n: 1 })
  })

  it('keeps delivering when one subscriber throws', async () => {
    const err = vi.spyOn(console, 'error').mockImplementation(() => {})
    const good = vi.fn()
    openStream(['overview'], () => {
      throw new Error('boom')
    })
    openStream(['overview'], good)
    await tick()
    FakeEventSource.open()[0]!.emit('device.status', { id: 1 })
    expect(good).toHaveBeenCalledTimes(1)
    expect(err).toHaveBeenCalled()
  })
})

describe('openStream in a hidden tab', () => {
  it('closes the stream while the tab is hidden and reloads everything when it is back', async () => {
    const poll = vi.fn()
    openStream(['alerts'], () => {}, { onPoll: poll })
    openStream(['device:3', 'overview'], () => {}, { onPoll: poll })
    await tick()
    FakeEventSource.all[0]!.onopen?.()

    setHidden(true)
    vi.advanceTimersByTime(HIDDEN_GRACE_MS - 1)
    expect(FakeEventSource.open()).toHaveLength(1)
    vi.advanceTimersByTime(1)
    expect(FakeEventSource.open()).toHaveLength(0)
    expect(streamStatus.disconnected).toBe(false)
    // Paused, not down: no retries or polls in the background.
    vi.advanceTimersByTime(POLL_MS * 4)
    expect(FakeEventSource.all).toHaveLength(1)
    expect(poll).not.toHaveBeenCalled()

    setHidden(false)
    await tick()
    expect(FakeEventSource.open().map((s) => s.topics)).toEqual(['alerts,device:3,overview'])
    FakeEventSource.open()[0]!.onopen?.()
    expect(poll.mock.calls).toEqual([['resync'], ['resync']])
  })

  it('keeps the stream through a quick tab switch', async () => {
    openStream(['alerts'], () => {})
    await tick()
    setHidden(true)
    vi.advanceTimersByTime(HIDDEN_GRACE_MS / 2)
    setHidden(false)
    vi.advanceTimersByTime(HIDDEN_GRACE_MS * 2)
    await tick()
    expect(FakeEventSource.all).toHaveLength(1)
    expect(FakeEventSource.open()).toHaveLength(1)
  })

  it('does not connect while hidden and joins on the first visible tick', async () => {
    const poll = vi.fn()
    hidden = true
    openStream(['alerts'], () => {}, { onPoll: poll })
    await tick()
    vi.advanceTimersByTime(HIDDEN_GRACE_MS)
    expect(FakeEventSource.open()).toHaveLength(0)
    openStream(['overview'], () => {})
    await tick()
    expect(FakeEventSource.all).toHaveLength(0)
    setHidden(false)
    await tick()
    expect(FakeEventSource.open().map((s) => s.topics)).toEqual(['alerts,overview'])
  })
})
