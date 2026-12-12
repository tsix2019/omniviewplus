import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { emptyPlanForm, GIB } from '@/models/traffic'
import { ApiError, apiFetch } from '@/api/client'
import { useTrafficStore } from './traffic'

const status = { configured: true, plan: { cycle_kind: 'manual' }, usage: { used_bytes: 5 } }
const history = { items: [{ cycle_start: 1, used_bytes: 5 }], next_cursor: null }

function deferred<T>(): { promise: Promise<T>; resolve: (v: T) => void; reject: (e: unknown) => void } {
  let resolve!: (v: T) => void
  let reject!: (e: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

describe('traffic store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockImplementation(async (_method, path) => (path.includes('/history') ? history : status))
  })

  it('loads the status and the recent cycles', async () => {
    const store = useTrafficStore()
    await store.load(7)
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/devices/7/traffic')
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/devices/7/traffic/history?limit=12')
    expect(store.get(7)).toEqual({ state: 'ready', status, history: history.items })
  })

  it('keeps the previous data when a reload fails', async () => {
    const store = useTrafficStore()
    await store.load(7)
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(500, 'internal', 'boom'))
    await store.load(7)
    expect(store.get(7)).toMatchObject({ state: 'error', status })
  })

  it('saves a plan with PUT and refreshes the history', async () => {
    const store = useTrafficStore()
    await store.savePlan(7, { ...emptyPlanForm('UTC'), quotaGiB: 10 })
    const put = vi.mocked(apiFetch).mock.calls.find((c) => c[0] === 'PUT')
    expect(put?.[1]).toBe('/api/v1/devices/7/traffic')
    expect(put?.[2]).toMatchObject({ cycle_kind: 'monthly', quota_bytes: 10 * GIB })
    expect(store.get(7)).toEqual({ state: 'ready', status, history: history.items })
  })

  it('calibrates, resets and deletes', async () => {
    const store = useTrafficStore()
    await store.calibrate(7, 3 * GIB)
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/devices/7/traffic/calibrate', { used_bytes: 3 * GIB })
    await store.reset(7)
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/devices/7/traffic/reset')
    await store.removePlan(7)
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/devices/7/traffic')
    expect(store.get(7)).toEqual({ state: 'ready', status: { configured: false }, history: [] })
  })

  it('leaves the data alone when a change is rejected', async () => {
    const store = useTrafficStore()
    await store.load(7)
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(409, 'conflict', 'monthly plans cannot be reset'))
    await expect(store.reset(7)).rejects.toBeInstanceOf(ApiError)
    expect(store.get(7)).toEqual({ state: 'ready', status, history: history.items })
  })

  it('drops the answer of a load that a change overtook', async () => {
    const store = useTrafficStore()
    const slow = deferred<unknown>()
    const stale = { configured: true, plan: { cycle_kind: 'manual' }, usage: { used_bytes: 1 } }
    vi.mocked(apiFetch).mockImplementationOnce(() => slow.promise as Promise<never>)
    const loading = store.load(7)
    await store.calibrate(7, 5)
    slow.resolve(stale)
    await loading
    expect(store.get(7)).toEqual({ state: 'ready', status, history: history.items })
  })

  it('keeps the newer answer when loads overlap', async () => {
    const store = useTrafficStore()
    const slow = deferred<unknown>()
    vi.mocked(apiFetch).mockImplementationOnce(() => slow.promise as Promise<never>)
    const first = store.load(7)
    await store.load(7)
    slow.reject(new ApiError(500, 'internal', 'late'))
    await first
    expect(store.get(7)).toEqual({ state: 'ready', status, history: history.items })
  })
})
