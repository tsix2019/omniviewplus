import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError, apiFetch, setApiErrorHook } from './client'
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

describe('withQuery', () => {
  it('repeats arrays, keeps empty strings and skips missing values', () => {
    expect(withQuery('/x', { metric: ['a', 'b'], label: '', from: undefined, to: null, q: 'a b' })).toBe('/x?metric=a&metric=b&label=&q=a+b')
    expect(withQuery('/x', {})).toBe('/x')
  })
})
