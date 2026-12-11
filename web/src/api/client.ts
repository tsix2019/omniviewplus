export type HttpMethod = 'GET' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly retryAfter: number | null

  constructor(status: number, code: string, message: string, retryAfter: number | null = null) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.retryAfter = retryAfter
  }
}

export interface RequestOptions {
  signal?: AbortSignal
  // silent skips the global error hook; the caller handles the error itself.
  silent?: boolean
  // timeoutMs replaces REQUEST_TIMEOUT_MS for calls the hub answers only
  // after slow work; 0 means no timeout.
  timeoutMs?: number
}

type ErrorHook = (err: ApiError) => void
let errorHook: ErrorHook | null = null

export function setApiErrorHook(fn: ErrorHook | null): void {
  errorHook = fn
}

function report(err: ApiError, opts: RequestOptions): ApiError {
  if (!opts.silent && errorHook) errorHook(err)
  return err
}

function parseError(res: Response, text: string): ApiError {
  const retry = Number.parseInt(res.headers.get('Retry-After') ?? '', 10)
  const retryAfter = Number.isFinite(retry) ? retry : null
  try {
    const body = JSON.parse(text) as { error?: { code?: unknown; message?: unknown } }
    if (body.error && typeof body.error.code === 'string') {
      return new ApiError(res.status, body.error.code, String(body.error.message ?? ''), retryAfter)
    }
  } catch {
    // not JSON: fall through
  }
  const code = res.status >= 500 ? 'internal' : `http_${res.status}`
  return new ApiError(res.status, code, res.statusText || code, retryAfter)
}

// REQUEST_TIMEOUT_MS bounds a whole request, body included. Without it a hub
// that stops answering (or a browser whose sockets are all taken) leaves
// every button spinning forever.
export const REQUEST_TIMEOUT_MS = 30_000

const isAbort = (e: unknown) => (e as { name?: unknown } | null)?.name === 'AbortError'

// apiFetch sends one JSON request to the hub. Every state-changing request
// carries Content-Type: application/json, even without a body, because the
// hub's CSRF check requires it for cookie sessions. A request that takes
// longer than REQUEST_TIMEOUT_MS (or opts.timeoutMs) fails with code "timeout"; an abort by the
// caller's own signal is rethrown as is and never reported.
export async function apiFetch<T>(method: HttpMethod, path: string, body?: unknown, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (method !== 'GET') headers['Content-Type'] = 'application/json'
  // A timer and a controller rather than AbortSignal.timeout, so the timeout
  // follows the page's (and the tests' fake) timers.
  const ctrl = new AbortController()
  let timedOut = false
  const ms = opts.timeoutMs ?? REQUEST_TIMEOUT_MS
  const timer = ms > 0
    ? setTimeout(() => {
      timedOut = true
      ctrl.abort()
    }, ms)
    : null
  const outer = opts.signal
  const forward = () => ctrl.abort()
  if (outer?.aborted) ctrl.abort()
  else outer?.addEventListener('abort', forward, { once: true })
  const failed = (e: unknown): unknown => {
    if (timedOut) return report(new ApiError(0, 'timeout', 'request timed out'), opts)
    // DOMException is not always an Error subclass (jsdom), so check the name.
    if (isAbort(e)) return e
    return report(new ApiError(0, 'network', e instanceof Error ? e.message : String(e)), opts)
  }
  try {
    let res: Response
    let text: string
    try {
      res = await fetch(path, {
        method,
        headers,
        credentials: 'same-origin',
        body: body === undefined ? undefined : JSON.stringify(body),
        signal: ctrl.signal,
      })
      if (res.status === 204) return undefined as T
      text = await res.text()
    } catch (e) {
      throw failed(e)
    }
    if (res.ok) return (text === '' ? undefined : JSON.parse(text)) as T
    throw report(parseError(res, text), opts)
  } finally {
    if (timer !== null) clearTimeout(timer)
    outer?.removeEventListener('abort', forward)
  }
}
