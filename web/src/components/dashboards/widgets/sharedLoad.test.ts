import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { forgetSharedLoads, shareLoad, sharedGet, sharedLoadSize, sharedNow, SHARE_MS } from './sharedLoad'

describe('sharedLoad', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    forgetSharedLoads()
    vi.mocked(apiFetch).mockReset()
  })
  afterEach(() => vi.useRealTimers())

  it('runs one request for callers that ask while it is in flight', async () => {
    let release: (v: unknown) => void = () => {}
    vi.mocked(apiFetch).mockImplementation(() => new Promise((r) => (release = r)))
    const a = sharedGet('/api/v1/overview')
    const b = sharedGet('/api/v1/overview')
    release({ ok: 1 })
    expect(await a).toEqual({ ok: 1 })
    expect(await b).toEqual({ ok: 1 })
    expect(apiFetch).toHaveBeenCalledTimes(1)
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/overview')
  })

  it('reuses an answer for 5 seconds after it arrived', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ ok: 1 })
    await sharedGet('/x')
    vi.advanceTimersByTime(SHARE_MS - 1)
    await sharedGet('/x')
    expect(apiFetch).toHaveBeenCalledTimes(1)
    vi.advanceTimersByTime(1)
    await sharedGet('/x')
    expect(apiFetch).toHaveBeenCalledTimes(2)
    await sharedGet('/y')
    expect(apiFetch).toHaveBeenCalledTimes(3)
  })

  it('does not keep failures', async () => {
    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('down')).mockResolvedValue({ ok: 1 })
    await expect(sharedGet('/x')).rejects.toThrow('down')
    expect(await sharedGet('/x')).toEqual({ ok: 1 })
    expect(apiFetch).toHaveBeenCalledTimes(2)
  })

  it('shares any task by key', async () => {
    const run = vi.fn(async () => 7)
    expect(await Promise.all([shareLoad('probes', run), shareLoad('probes', run)])).toEqual([7, 7])
    expect(run).toHaveBeenCalledTimes(1)
  })

  it('forgets answers once they are too old, so polling new URLs does not grow memory', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ ok: 1 })
    // A wall display: every minute two charts ask for a new from/to window.
    for (let minute = 0; minute < 24 * 60; minute++) {
      await sharedGet(`/api/v1/metrics?a&to=${minute}`)
      await sharedGet(`/api/v1/metrics?b&to=${minute}`)
      await vi.advanceTimersByTimeAsync(60_000)
    }
    expect(sharedLoadSize()).toBe(0)
    await sharedGet('/x')
    expect(sharedLoadSize()).toBe(1)
    await vi.advanceTimersByTimeAsync(SHARE_MS)
    expect(sharedLoadSize()).toBe(0)
  })

  it('drops a failed request at once', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new Error('down'))
    await expect(sharedGet('/x')).rejects.toThrow('down')
    expect(sharedLoadSize()).toBe(0)
  })

  it('keeps a newer entry when an older one under the same key expires', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ ok: 1 })
    await sharedGet('/x')
    forgetSharedLoads()
    await vi.advanceTimersByTimeAsync(2_000)
    await sharedGet('/x')
    // The first entry expires now; the second one, 2 s younger, must stay.
    await vi.advanceTimersByTimeAsync(SHARE_MS - 2_000)
    expect(sharedLoadSize()).toBe(1)
    await sharedGet('/x')
    expect(apiFetch).toHaveBeenCalledTimes(2)
    await vi.advanceTimersByTimeAsync(2_000)
    expect(sharedLoadSize()).toBe(0)
  })

  it('rounds the time down so that equal queries get equal URLs', () => {
    vi.setSystemTime(12_345)
    expect(sharedNow()).toBe(10_000)
  })
})
