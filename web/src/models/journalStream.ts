import { withQuery } from '@/api/query'
import type { Schemas } from '@/api/types'
import { CONNECTION_LOST, openEventStream } from '@/models/logStream'

export { CONNECTION_LOST }

export const JOURNAL_PRIORITIES = ['emerg', 'alert', 'crit', 'err', 'warning', 'notice', 'info', 'debug'] as const
export type JournalPriority = (typeof JOURNAL_PRIORITIES)[number]

export type JournalEntry = Schemas['JournalEntry']

export interface JournalQuery {
  unit: string
  priority: JournalPriority | ''
  tail: number
  follow: boolean
}

// Same alphabet as validate.UnitName on the hub and the agent.
const UNIT_RE = /^[a-zA-Z0-9_@:.\\][a-zA-Z0-9_@:.\\-]{0,254}$/

export function isUnitName(s: string): boolean {
  return UNIT_RE.test(s)
}

// Suggestions for the unit field, after the failed units of the device.
export const COMMON_UNITS = [
  'ssh.service',
  'sshd.service',
  'cron.service',
  'docker.service',
  'containerd.service',
  'nginx.service',
  'NetworkManager.service',
  'systemd-networkd.service',
  'systemd-journald.service',
  'ovp-agent.service',
] as const

export function journalStreamUrl(deviceId: number, q: JournalQuery): string {
  return withQuery(`/api/v1/devices/${deviceId}/logs/journal`, {
    unit: q.unit === '' ? undefined : q.unit,
    priority: q.priority === '' ? undefined : q.priority,
    tail: q.tail,
    follow: q.follow,
  })
}

function isJournalEntry(data: unknown): data is JournalEntry {
  if (typeof data !== 'object' || data === null) return false
  const e = data as Record<string, unknown>
  return (
    typeof e.ts === 'number' &&
    typeof e.unit === 'string' &&
    typeof e.text === 'string' &&
    (JOURNAL_PRIORITIES as readonly unknown[]).includes(e.priority)
  )
}

export interface JournalStreamHandlers {
  onOpen(): void
  onEntry(e: JournalEntry): void
  // reason: '' for a normal end, CONNECTION_LOST, or the reason sent by the hub.
  onEnd(reason: string): void
  // The hub refused to open the stream; code is error.code of the response.
  onFail(code: string, status: number): void
}

// openJournalStream reads the journal stream of a device through the same
// fetch reader as container logs (openEventStream): no reconnect by itself,
// readable error codes. Entries of an unknown shape are skipped. The
// returned function aborts the stream; no handler is called afterwards.
export function openJournalStream(url: string, handlers: JournalStreamHandlers, fetchFn: typeof fetch = fetch): () => void {
  return openEventStream(
    url,
    {
      onOpen: () => handlers.onOpen(),
      onLog: (data) => {
        if (isJournalEntry(data)) handlers.onEntry({ ts: data.ts, unit: data.unit, priority: data.priority, text: data.text })
      },
      onEnd: (reason) => handlers.onEnd(reason),
      onFail: (code, status) => handlers.onFail(code, status),
    },
    fetchFn,
  )
}
