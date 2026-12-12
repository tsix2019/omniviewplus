import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, apiFetch, REQUEST_TIMEOUT_MS, setApiErrorHook } from './client'
import { withQuery } from './query'

function reply(status: number, body?: unknown, headers: Record<string, string> = {}): Response {
  const text = body === undefined ? null : typeof body === 'string' ? body : JSON.stringify(body)
  return new Response(text, { status, headers })
}

function stubFetch(res: Response | { throws: unknown }) {
  const fn = vi.fn(async () => {
    if (!(res instanceof Response)) throw res.throws
    return res
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

afterEach(() => setApiErrorHook(null))

describe('apiFetch', () => {
  it('sends GET with the session cookie and no Content-Type', async () => {
    const fetch = stubFetch(reply(200, { required: false }))
    await expect(apiFetch('GET', '/api/v1/setup')).resolves.toEqual({ required: false })
    const [url, init] = fetch.mock.calls[0] as unknown as [string, RequestInit]
    expect(url).toBe('/api/v1/setup')
    expect(init.method).toBe('GET')
    expect(init.credentials).toBe('same-origin')
    expect(init.body).toBeUndefined()
    expect((init.headers as Record<string, string>)['Content-Type']).toBeUndefined()
  })

  it('sends Content-Type on bodiless state-changing requests and maps 204 to undefined', async () => {
    const fetch = stubFetch(reply(204))
    await expect(apiFetch('DELETE', '/api/v1/rules/3')).resolves.toBeUndefined()
    const init = (fetch.mock.calls[0] as unknown as [string, RequestInit])[1]
    expect((init.headers as Record<string, string>)['Content-Type']).toBe('application/json')
    expect(init.body).toBeUndefined()
  })

  it('serialises bodies as JSON', async () => {
    const fetch = stubFetch(reply(201, { id: 1 }))
    await apiFetch('POST', '/api/v1/devices', { name: 'nas' })
    const init = (fetch.mock.calls[0] as unknown as [string, RequestInit])[1]
    expect(init.body).toBe('{"name":"nas"}')
  })

  it('turns error bodies into ApiError and reports them to the hook', async () => {
    stubFetch(reply(409, { error: { code: 'setup_required', message: 'run setup' } }))
    const seen: ApiError[] = []
    setApiErrorHook((e) => seen.push(e))
    const err = await apiFetch('GET', '/api/v1/me').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 409, code: 'setup_required', message: 'run setup' })
    expect(seen).toHaveLength(1)
  })

  it('does not report silent requests', async () => {
    stubFetch(reply(401, { error: { code: 'invalid_credentials', message: 'no' } }))
    const hook = vi.fn()
    setApiErrorHook(hook)
    await expect(apiFetch('POST', '/api/v1/auth/login', {}, { silent: true })).rejects.toMatchObject({ code: 'invalid_credentials' })
    expect(hook).not.toHaveBeenCalled()
  })

  it('maps non-JSON failures, Retry-After and network errors', async () => {
    stubFetch(reply(502, '<html>bad gateway</html>'))
    await expect(apiFetch('GET', '/api/v1/overview')).rejects.toMatchObject({ status: 502, code: 'internal' })
    stubFetch(reply(429, { error: { code: 'locked', message: 'later' } }, { 'Retry-After': '900' }))
    await expect(apiFetch('POST', '/api/v1/auth/login', {})).rejects.toMatchObject({ code: 'locked', retryAfter: 900 })
    stubFetch({ throws: new TypeError('Failed to fetch') })
    await expect(apiFetch('GET', '/api/v1/overview')).rejects.toMatchObject({ status: 0, code: 'network' })
  })

  it('rethrows aborts without reporting them', async () => {
    const abort = new DOMException('aborted', 'AbortError')
    stubFetch({ throws: abort })
    const hook = vi.fn()
    setApiErrorHook(hook)
    await expect(apiFetch('GET', '/api/v1/overview')).rejects.toBe(abort)
    expect(hook).not.toHaveBeenCalled()
  })
})

// hang answers like a hub that never replies: it settles only when aborted.
function stubHangingFetch() {
  const fn = vi.fn(
    (_url: string, init: RequestInit) =>
      new Promise<Response>((_resolve, reject) => {
        init.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))
      }),
  )
  vi.stubGlobal('fetch', fn)
  return fn
}

describe('apiFetch timeout', () => {
  afterEach(() => vi.useRealTimers())

  it('gives up after REQUEST_TIMEOUT_MS with a timeout error the hook sees', async () => {
    vi.useFakeTimers()
    stubHangingFetch()
    const hook = vi.fn()
    setApiErrorHook(hook)
    const p = apiFetch('POST', '/api/v1/alerts/1/ack').catch((e: unknown) => e)
    await vi.advanceTimersByTimeAsync(REQUEST_TIMEOUT_MS - 1)
    expect(hook).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    const err = await p
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 0, code: 'timeout' })
    expect(hook).toHaveBeenCalledTimes(1)
    expect(REQUEST_TIMEOUT_MS).toBe(30_000)
  })

  it('also times out a body that stops arriving', async () => {
    vi.useFakeTimers()
    vi.stubGlobal(
      'fetch',
      vi.fn(async (_url: string, init: RequestInit) => ({
        ok: true,
        status: 200,
        headers: new Headers(),
        text: () => new Promise<string>((_r, reject) => init.signal?.addEventListener('abort', () => reject(new DOMException('aborted', 'AbortError')))),
      })),
    )
    const p = apiFetch('GET', '/api/v1/overview').catch((e: unknown) => e)
    await vi.advanceTimersByTimeAsync(REQUEST_TIMEOUT_MS)
    expect(await p).toMatchObject({ code: 'timeout' })
  })

  it('lets one call wait longer, or without limit when timeoutMs is 0', async () => {
    vi.useFakeTimers()
    stubHangingFetch()
    const long = apiFetch('POST', '/api/v1/system/backups', undefined, { timeoutMs: 600_000 }).catch((e: unknown) => e)
    let settled = false
    void long.then(() => (settled = true))
    await vi.advanceTimersByTimeAsync(REQUEST_TIMEOUT_MS * 2)
    expect(settled).toBe(false)
    await vi.advanceTimersByTimeAsync(600_000 - REQUEST_TIMEOUT_MS * 2)
    expect(await long).toMatchObject({ code: 'timeout' })

    const ctrl = new AbortController()
    const endless = apiFetch('GET', '/api/v1/overview', undefined, { timeoutMs: 0, signal: ctrl.signal }).catch((e: unknown) => e)
    expect(vi.getTimerCount()).toBe(0)
    await vi.advanceTimersByTimeAsync(24 * 3_600_000)
    ctrl.abort()
    expect(await endless).toMatchObject({ name: 'AbortError' })
  })

  it('still rethrows an abort by the caller, unreported, and leaves no timer behind', async () => {
    vi.useFakeTimers()
    stubHangingFetch()
    const hook = vi.fn()
    setApiErrorHook(hook)
    const ctrl = new AbortController()
    const p = apiFetch('GET', '/api/v1/overview', undefined, { signal: ctrl.signal }).catch((e: unknown) => e)
    ctrl.abort()
    expect(await p).toMatchObject({ name: 'AbortError' })
    expect(hook).not.toHaveBeenCalled()
    expect(vi.getTimerCount()).toBe(0)

    stubFetch(reply(200, { ok: true }))
    await apiFetch('GET', '/api/v1/overview')
    expect(vi.getTimerCount()).toBe(0)
  })
})

describe('withQuery', () => {
  it('repeats arrays, keeps empty strings and skips missing values', () => {
    expect(withQuery('/x', { metric: ['a', 'b'], label: '', from: undefined, to: null, q: 'a b' })).toBe('/x?metric=a&metric=b&label=&q=a+b')
    expect(withQuery('/x', {})).toBe('/x')
  })

  it('adds to a query the path already has', () => {
    expect(withQuery('/x?metric=a&label=', { cursor: 'abc' })).toBe('/x?metric=a&label=&cursor=abc')
    expect(withQuery('/x?metric=a', {})).toBe('/x?metric=a')
    expect(withQuery('/x?', { cursor: 'abc' })).toBe('/x?cursor=abc')
  })
})
