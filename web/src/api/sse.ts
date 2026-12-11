import { reactive } from 'vue'

export type StreamHandler = (event: string, data: unknown) => void

// PollReason tells onPoll why it runs: 'poll' every POLL_MS while the
// connection is down, 'resync' once when events may have been missed (the
// connection came back, the tab was shown again after a pause, or the topics
// changed). A resync is the place to reload what live events extend, such as
// a chart, since the points of the gap are missing.
export type PollReason = 'poll' | 'resync'

export interface StreamOptions {
  onPoll?: (reason: PollReason) => void
  // events lists extra event names to listen for (EventSource only delivers
  // named events that have a listener).
  events?: string[]
}

export const RETRY_MS = 5000
export const POLL_MS = 15000
// A hidden tab keeps its stream this long before closing it, so a quick tab
// switch does not reconnect and reload everything.
export const HIDDEN_GRACE_MS = 10_000
export const DEFAULT_EVENTS = ['device.status', 'device.summary', 'metrics', 'probe', 'alert.fired', 'alert.resolved']

// Which subscribers an event on the shared connection is for. "metrics" and
// "probe" carry no device id, so they belong to the one device topic the
// shared connection carries.
const DEVICE = 'device'
const EVENT_TOPIC: Record<string, string> = {
  'device.status': 'overview',
  'device.summary': 'overview',
  'alert.fired': 'alerts',
  'alert.resolved': 'alerts',
  metrics: DEVICE,
  probe: DEVICE,
}

export const streamStatus = reactive({ disconnected: false })

interface Member {
  topics: string[]
  onEvent: StreamHandler
  onPoll?: (reason: PollReason) => void
  events: string[]
  // connected is set once a connection that carries this member has opened;
  // only such members can have missed events.
  connected: boolean
}

interface Conn {
  key: string
  members: Set<Member>
  topics: string
  es: EventSource | null
  open: boolean
  listened: Set<string>
  down: boolean
  retry: ReturnType<typeof setTimeout> | null
  poll: ReturnType<typeof setInterval> | null
  // resync asks the next open to reload: 'all' members (after a pause) or the
  // 'connected' ones (after a topic change dropped events in between).
  resync: 'none' | 'connected' | 'all'
  scheduled: boolean
}

// One connection per tab carries every topic. Device events cannot be told
// apart on one connection, so a second device topic at the same time (the
// panel never shows two devices at once) gets a connection of its own.
const SHARED = 'shared'
const conns = new Map<string, Conn>()
let paused = false
let hiddenTimer: ReturnType<typeof setTimeout> | null = null
let visibilityHooked = false

const isDevice = (t: string) => t.startsWith('device:')

function topicsOf(conn: Conn): string {
  const all = new Set<string>()
  for (const m of conn.members) for (const t of m.topics) all.add(t)
  return [...all].sort().join(',')
}

function deviceTopicOf(conn: Conn | undefined): string | null {
  if (!conn) return null
  for (const m of conn.members) for (const t of m.topics) if (isDevice(t)) return t
  return null
}

function keyOf(topic: string): string {
  if (!isDevice(topic)) return SHARED
  const current = deviceTopicOf(conns.get(SHARED))
  return current === null || current === topic ? SHARED : topic
}

function refreshStatus(): void {
  streamStatus.disconnected = [...conns.values()].some((c) => c.down)
}

function wants(m: Member, topic: string | undefined): boolean {
  if (topic === undefined) return true
  if (topic === DEVICE) return m.topics.some(isDevice)
  return m.topics.includes(topic)
}

function deliver(conn: Conn, name: string, raw: string): void {
  let data: unknown
  try {
    data = JSON.parse(raw)
  } catch {
    return
  }
  const topic = conn.key === SHARED ? EVENT_TOPIC[name] : undefined
  for (const m of [...conn.members]) {
    if (!m.events.includes(name) || !wants(m, topic)) continue
    // One failing subscriber must not keep the event from the others.
    try {
      m.onEvent(name, data)
    } catch (e) {
      console.error(e)
    }
  }
}

function listen(conn: Conn): void {
  const es = conn.es
  if (!es) return
  for (const m of conn.members) {
    for (const name of m.events) {
      if (conn.listened.has(name)) continue
      conn.listened.add(name)
      es.addEventListener(name, (e) => deliver(conn, name, (e as MessageEvent<string>).data))
    }
  }
}

function poll(conn: Conn, which: 'connected' | 'all', reason: PollReason): void {
  for (const m of [...conn.members]) if (which === 'all' || m.connected) m.onPoll?.(reason)
}

function stopTimers(conn: Conn): void {
  if (conn.retry) clearTimeout(conn.retry)
  if (conn.poll) clearInterval(conn.poll)
  conn.retry = null
  conn.poll = null
}

function connect(conn: Conn): void {
  conn.retry = null
  conn.topics = topicsOf(conn)
  conn.listened = new Set()
  const es = new EventSource(`/api/v1/stream?topics=${encodeURIComponent(conn.topics)}`)
  conn.es = es
  conn.open = false
  listen(conn)
  es.onopen = () => {
    if (conn.es !== es) return
    conn.open = true
    const which = conn.down ? 'all' : conn.resync
    conn.resync = 'none'
    if (conn.down) {
      conn.down = false
      if (conn.poll) clearInterval(conn.poll)
      conn.poll = null
      refreshStatus()
    }
    if (which !== 'none') poll(conn, which, 'resync')
    for (const m of conn.members) m.connected = true
  }
  es.onerror = () => {
    if (conn.es !== es) return
    es.close()
    conn.es = null
    conn.open = false
    if (!conn.down) {
      conn.down = true
      conn.poll = setInterval(() => poll(conn, 'all', 'poll'), POLL_MS)
      refreshStatus()
    }
    if (!conn.retry) conn.retry = setTimeout(() => connect(conn), RETRY_MS)
  }
}

function close(conn: Conn): void {
  stopTimers(conn)
  conn.es?.close()
  conn.es = null
  conn.open = false
  conns.delete(conn.key)
  refreshStatus()
}

// apply brings a connection in line with its members. It runs once per tick
// (see schedule), so leaving one page and opening the next reconnects once.
function apply(conn: Conn): void {
  conn.scheduled = false
  if (conns.get(conn.key) !== conn) return
  if (conn.members.size === 0) {
    close(conn)
    return
  }
  if (paused) return
  if (conn.es && topicsOf(conn) === conn.topics) {
    listen(conn)
    if (conn.open) for (const m of conn.members) m.connected = true
    return
  }
  if (conn.retry) return // a retry is pending and will use the new topics
  if (conn.es) {
    conn.es.close()
    conn.es = null
    conn.open = false
    if (conn.resync === 'none') conn.resync = 'connected'
  }
  connect(conn)
}

function schedule(conn: Conn): void {
  if (conn.scheduled) return
  conn.scheduled = true
  void Promise.resolve().then(() => apply(conn))
}

function pause(): void {
  hiddenTimer = null
  paused = true
  for (const conn of conns.values()) {
    stopTimers(conn)
    conn.es?.close()
    conn.es = null
    conn.open = false
    conn.down = false
    conn.resync = 'all'
  }
  refreshStatus()
}

function resume(): void {
  paused = false
  for (const conn of conns.values()) {
    conn.resync = 'all'
    schedule(conn)
  }
}

function onVisibility(): void {
  if (document.hidden) {
    if (!paused && !hiddenTimer) hiddenTimer = setTimeout(pause, HIDDEN_GRACE_MS)
    return
  }
  if (hiddenTimer) clearTimeout(hiddenTimer)
  hiddenTimer = null
  if (paused) resume()
}

function hookVisibility(): void {
  if (visibilityHooked || typeof document === 'undefined') return
  visibilityHooked = true
  document.addEventListener('visibilitychange', onVisibility)
  if (document.hidden) pause() // a tab opened in the background waits until it is shown
}

export function openStream(topics: string[], onEvent: StreamHandler, opts: StreamOptions = {}): () => void {
  hookVisibility()
  const events = [...new Set([...DEFAULT_EVENTS, ...(opts.events ?? [])])]
  const byKey = new Map<string, string[]>()
  for (const t of topics) byKey.set(keyOf(t), [...(byKey.get(keyOf(t)) ?? []), t])
  const joined: Array<[Conn, Member]> = []
  for (const [key, ts] of byKey) {
    const member: Member = { topics: ts, onEvent, onPoll: opts.onPoll, events, connected: false }
    let conn = conns.get(key)
    if (!conn) {
      conn = { key, members: new Set(), topics: '', es: null, open: false, listened: new Set(), down: false, retry: null, poll: null, resync: 'none', scheduled: false }
      conns.set(key, conn)
    }
    conn.members.add(member)
    schedule(conn)
    joined.push([conn, member])
  }
  let done = false
  return () => {
    if (done) return
    done = true
    for (const [conn, member] of joined) {
      conn.members.delete(member)
      schedule(conn)
    }
  }
}

export function resetStreamsForTest(): void {
  for (const conn of [...conns.values()]) close(conn)
  if (hiddenTimer) clearTimeout(hiddenTimer)
  hiddenTimer = null
  paused = false
  if (visibilityHooked) document.removeEventListener('visibilitychange', onVisibility)
  visibilityHooked = false
}
