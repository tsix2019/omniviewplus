import { withQuery } from '@/api/query'
import type { Schemas } from '@/api/types'

export const CONNECTION_LOST = 'connection_lost'

export interface SseFrame {
  event: string
  data: string
}

// SseParser splits a text/event-stream into frames. Comment lines (": ping")
// and frames without data are dropped.
export class SseParser {
  private buf = ''

  push(chunk: string): SseFrame[] {
    this.buf = (this.buf + chunk).replace(/\r\n/g, '\n')
    const frames: SseFrame[] = []
    let end = this.buf.indexOf('\n\n')
    while (end !== -1) {
      const block = this.buf.slice(0, end)
      this.buf = this.buf.slice(end + 2)
      let event = 'message'
      const data: string[] = []
      for (const line of block.split('\n')) {
        if (line.startsWith(':')) continue
        if (line.startsWith('event:')) event = line.slice(6).trim()
        else if (line.startsWith('data:')) data.push(line.slice(5).replace(/^ /, ''))
      }
      if (data.length > 0) frames.push({ event, data: data.join('\n') })
      end = this.buf.indexOf('\n\n')
    }
    return frames
  }
}

export interface LogStreamHandlers {
  onOpen(): void
  onText(text: string, ts: number): void
  // reason: '' for a normal end, CONNECTION_LOST, or the reason sent by the hub.
  onEnd(reason: string): void
  // The hub refused to open the stream; code is error.code of the response.
  onFail(code: string, status: number): void
}

// The container name is one path segment: encodeURIComponent keeps a name
// from the address bar from changing the path (the hub also checks it
// against ^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$).
export function logStreamUrl(deviceId: number, name: string, tail: number, follow: boolean): string {
  return withQuery(`/api/v1/devices/${deviceId}/containers/${encodeURIComponent(name)}/logs`, { tail, follow })
}

// openLogStream reads the container log stream with fetch (not EventSource:
// the status and error code of a refused stream must be readable, and the
// stream must not reconnect by itself). With a session cookie the hub wants
// Accept: text/event-stream (403 event_stream_required otherwise); a
// same-origin fetch sends Sec-Fetch-Site: same-origin. The returned function
// aborts the request, which ends the stream on the agent too; no handler is
// called afterwards.
export function openLogStream(url: string, handlers: LogStreamHandlers, fetchFn: typeof fetch = fetch): () => void {
  const controller = new AbortController()
  let finished = false
  const finish = (fn: () => void): void => {
    if (finished) return
    finished = true
    fn()
  }

  void (async () => {
    let res: Response
    try {
      res = await fetchFn(url, {
        credentials: 'same-origin',
        headers: { Accept: 'text/event-stream' },
        signal: controller.signal,
      })
    } catch {
      finish(() => handlers.onEnd(CONNECTION_LOST))
      return
    }
    if (finished) return
    if (!res.ok || !res.body) {
      let code = 'error'
      try {
        const body = (await res.json()) as { error?: { code?: unknown } }
        if (typeof body.error?.code === 'string') code = body.error.code
      } catch {
        // not a JSON error body
      }
      finish(() => handlers.onFail(code, res.status))
      return
    }
    handlers.onOpen()
    const reader = res.body.getReader()
    const decoder = new TextDecoder()
    const parser = new SseParser()
    try {
      for (;;) {
        const { done, value } = await reader.read()
        if (done || finished) break
        for (const frame of parser.push(decoder.decode(value, { stream: true }))) {
          if (finished) break
          if (frame.event === 'log') {
            const log = JSON.parse(frame.data) as Schemas['LogEvent']
            if (typeof log.text === 'string') handlers.onText(log.text, log.ts)
          } else if (frame.event === 'eof') {
            const eof = JSON.parse(frame.data) as Schemas['LogEof']
            void reader.cancel().catch(() => {})
            finish(() => handlers.onEnd(typeof eof.error === 'string' ? eof.error : ''))
            return
          }
        }
      }
    } catch {
      // aborted, a network error or a malformed frame: reported below unless stopped
      void reader.cancel().catch(() => {})
    }
    finish(() => handlers.onEnd(CONNECTION_LOST))
  })()

  return () => {
    finished = true
    controller.abort()
  }
}

// END_REASONS maps the eof reasons the hub documents (openapi
// streamContainerLogs) to keys under containerLogs.reason. Any other text
// (for example an error of the container runtime) is shown as sent.
export const END_REASONS: Readonly<Record<string, string>> = {
  'time limit reached': 'timeLimit',
  'agent disconnected': 'agentDisconnected',
  'agent reconnected': 'agentReconnected',
  'client too slow': 'clientTooSlow',
  'too many streams': 'tooManyStreams',
  'container logs are disabled': 'logsDisabled',
  'hub shutting down': 'hubShutdown',
  'credentials no longer valid': 'credentialsRevoked',
  'credentials could not be checked': 'credentialsUnchecked',
}

// FAIL_CODES are the error codes of a refused stream that have their own
// text under containerLogs.fail; others use containerLogs.fail.other.
export const FAIL_CODES = [
  'capability_missing',
  'agent_offline',
  'too_many_streams',
  'forbidden',
  'read_only_token',
  'event_stream_required',
  'unauthorized',
  'bad_request',
  'not_found',
] as const

const CONTAINER_NAME = /^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,127}$/

// isContainerName applies the hub's rule for container names (openapi
// streamContainerLogs), so a name from the address bar that cannot exist is
// refused before any request.
export function isContainerName(name: string): boolean {
  return CONTAINER_NAME.test(name)
}
