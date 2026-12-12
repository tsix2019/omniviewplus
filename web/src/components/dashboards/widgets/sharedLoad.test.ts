import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { forgetSharedLoads, shareLoad, sharedGet, sharedNow, SHARE_MS } from './sharedLoad'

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

  it('rounds the time down so that equal queries get equal URLs', () => {
    vi.setSystemTime(12_345)
    expect(sharedNow()).toBe(10_000)
  })
})
