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

// apiFetch sends one JSON request to the hub. Every state-changing request
// carries Content-Type: application/json, even without a body, because the
// hub's CSRF check requires it for cookie sessions.
export async function apiFetch<T>(method: HttpMethod, path: string, body?: unknown, opts: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  if (method !== 'GET') headers['Content-Type'] = 'application/json'
  let res: Response
  try {
    res = await fetch(path, {
      method,
      headers,
      credentials: 'same-origin',
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: opts.signal,
    })
  } catch (e) {
    // DOMException is not always an Error subclass (jsdom), so check the name.
    if ((e as { name?: unknown } | null)?.name === 'AbortError') throw e
    throw report(new ApiError(0, 'network', e instanceof Error ? e.message : String(e)), opts)
  }
  if (res.status === 204) return undefined as T
  const text = await res.text()
  if (res.ok) return (text === '' ? undefined : JSON.parse(text)) as T
  throw report(parseError(res, text), opts)
}
