import { reactive } from 'vue'

export type StreamHandler = (event: string, data: unknown) => void

export interface StreamOptions {
  // onPoll is called every POLL_MS while the connection is down, and once
  // after it comes back, so the caller can reload what it shows.
  onPoll?: () => void
  // events lists extra event names to listen for (EventSource only delivers
  // named events that have a listener).
  events?: string[]
}

export const RETRY_MS = 5000
export const POLL_MS = 15000
export const DEFAULT_EVENTS = ['device.status', 'device.summary', 'metrics', 'probe', 'alert.fired', 'alert.resolved']

// Topic of the events that travel on the shared connection.
const EVENT_TOPIC: Record<string, string> = {
  'device.status': 'overview',
  'device.summary': 'overview',
  'alert.fired': 'alerts',
  'alert.resolved': 'alerts',
}

export const streamStatus = reactive({ disconnected: false })

interface Member {
  topics: string[]
  onEvent: StreamHandler
  onPoll?: () => void
  events: string[]
}

interface Conn {
  key: string
  members: Set<Member>
  topics: string
  es: EventSource | null
  listened: Set<string>
  down: boolean
  retry: ReturnType<typeof setTimeout> | null
  poll: ReturnType<typeof setInterval> | null
}

const SHARED = 'shared'
const conns = new Map<string, Conn>()

function keyOf(topic: string): string {
  return topic.startsWith('device:') ? topic : SHARED
}

function topicsOf(conn: Conn): string {
  const all = new Set<string>()
  for (const m of conn.members) for (const t of m.topics) all.add(t)
  return [...all].sort().join(',')
}

function refreshStatus(): void {
  streamStatus.disconnected = [...conns.values()].some((c) => c.down)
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
    if (!m.events.includes(name)) continue
    if (topic === undefined || m.topics.includes(topic)) m.onEvent(name, data)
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

function pollAll(conn: Conn): void {
  for (const m of [...conn.members]) m.onPoll?.()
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
  listen(conn)
  es.onopen = () => {
    if (conn.es !== es || !conn.down) return
    conn.down = false
    if (conn.poll) clearInterval(conn.poll)
    conn.poll = null
    refreshStatus()
    pollAll(conn)
  }
  es.onerror = () => {
    if (conn.es !== es) return
    es.close()
    conn.es = null
    if (!conn.down) {
      conn.down = true
      conn.poll = setInterval(() => pollAll(conn), POLL_MS)
      refreshStatus()
    }
    if (!conn.retry) conn.retry = setTimeout(() => connect(conn), RETRY_MS)
  }
}

function reconnectIfChanged(conn: Conn): void {
  if (topicsOf(conn) === conn.topics) {
    listen(conn)
    return
  }
  if (conn.retry) return // a retry is pending and will use the new topics
  conn.es?.close()
  conn.es = null
  connect(conn)
}

function close(conn: Conn): void {
  stopTimers(conn)
  conn.es?.close()
  conn.es = null
  conns.delete(conn.key)
  refreshStatus()
}

export function openStream(topics: string[], onEvent: StreamHandler, opts: StreamOptions = {}): () => void {
  const events = [...new Set([...DEFAULT_EVENTS, ...(opts.events ?? [])])]
  const byKey = new Map<string, string[]>()
  for (const t of topics) byKey.set(keyOf(t), [...(byKey.get(keyOf(t)) ?? []), t])
  const joined: Array<[Conn, Member]> = []
  for (const [key, ts] of byKey) {
    const member: Member = { topics: ts, onEvent, onPoll: opts.onPoll, events }
    let conn = conns.get(key)
    if (!conn) {
      conn = { key, members: new Set(), topics: '', es: null, listened: new Set(), down: false, retry: null, poll: null }
      conns.set(key, conn)
      conn.members.add(member)
      connect(conn)
    } else {
      conn.members.add(member)
      reconnectIfChanged(conn)
    }
    joined.push([conn, member])
  }
  let done = false
  return () => {
    if (done) return
    done = true
    for (const [conn, member] of joined) {
      conn.members.delete(member)
      if (conn.members.size === 0) close(conn)
      else reconnectIfChanged(conn)
    }
  }
}

export function resetStreamsForTest(): void {
  for (const conn of [...conns.values()]) close(conn)
}
