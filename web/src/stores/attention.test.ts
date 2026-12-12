import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { POLL_MS, useAttentionStore } from './attention'

const list = {
  generated_at: 1000,
  items: [
    { kind: 'pkg_updates', severity: 'info', device_id: 1, title: 'a', detail: '', value: 3, link: '/devices/1' },
    { kind: 'agent_offline', severity: 'critical', device_id: 2, title: 'b', detail: '', value: 10, link: '/devices/2' },
  ],
}

describe('attention store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.useFakeTimers()
    vi.setSystemTime(1_000_000)
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockResolvedValue(list)
  })
  afterEach(() => vi.useRealTimers())

  it('loads, sorts and counts', async () => {
    const store = useAttentionStore()
    await store.load()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/attention')
    expect(store.items.map((i) => i.title)).toEqual(['b', 'a'])
    expect(store.counts).toEqual({ critical: 1, warning: 0, info: 1 })
    expect(store.generatedAt).toBe(1000)
  })

  it('reuses the result for a minute unless forced', async () => {
    const store = useAttentionStore()
    await store.load()
    await store.load()
    expect(apiFetch).toHaveBeenCalledTimes(1)
    vi.setSystemTime(1_000_000 + 60_001)
    await store.load()
    expect(apiFetch).toHaveBeenCalledTimes(2)
    await store.load(true)
    expect(apiFetch).toHaveBeenCalledTimes(3)
  })

  it('shares a load that is still running', async () => {
    const store = useAttentionStore()
    const first = store.load()
    const second = store.load(true)
    expect(store.loading).toBe(true)
    await Promise.all([first, second])
    expect(apiFetch).toHaveBeenCalledTimes(1)
    expect(store.loading).toBe(false)
  })

  it('is loaded from the first answer on, even when a later load fails', async () => {
    const store = useAttentionStore()
    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('down'))
    await store.load()
    expect(store.loaded).toBe(false)
    await store.load(true)
    expect(store.loaded).toBe(true)
    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('down'))
    await store.load(true)
    expect(store.loaded).toBe(true)
  })

  it('flags a failure and keeps the old items', async () => {
    const store = useAttentionStore()
    await store.load()
    vi.mocked(apiFetch).mockRejectedValue(new Error('down'))
    await store.load(true)
    expect(store.failed).toBe(true)
    expect(store.items).toHaveLength(2)
    vi.mocked(apiFetch).mockResolvedValue(list)
    await store.load(true)
    expect(store.failed).toBe(false)
  })

  describe('polling', () => {
    let hidden = false
    beforeEach(() => {
      hidden = false
      Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden })
    })
    afterEach(() => {
      Reflect.deleteProperty(document, 'hidden')
    })

    function setHidden(v: boolean): void {
      hidden = v
      document.dispatchEvent(new Event('visibilitychange'))
    }

    it('shares one timer between its users and stops with the last', async () => {
      const store = useAttentionStore()
      store.startPolling()
      store.startPolling()
      expect(vi.getTimerCount()).toBe(1)
      store.stopPolling()
      expect(vi.getTimerCount()).toBe(1)
      await vi.advanceTimersByTimeAsync(POLL_MS)
      expect(apiFetch).toHaveBeenCalledTimes(1)
      store.stopPolling()
      expect(vi.getTimerCount()).toBe(0)
      store.stopPolling()
      store.startPolling()
      expect(vi.getTimerCount()).toBe(1)
      store.stopPolling()
      expect(vi.getTimerCount()).toBe(0)
    })

    it('skips a tick while hidden or still loading', async () => {
      const store = useAttentionStore()
      store.startPolling()
      hidden = true
      await vi.advanceTimersByTimeAsync(POLL_MS)
      expect(apiFetch).not.toHaveBeenCalled()
      hidden = false
      vi.mocked(apiFetch).mockReturnValue(new Promise(() => {}) as never)
      await vi.advanceTimersByTimeAsync(POLL_MS)
      expect(apiFetch).toHaveBeenCalledTimes(1)
      await vi.advanceTimersByTimeAsync(POLL_MS)
      expect(apiFetch).toHaveBeenCalledTimes(1)
      store.stopPolling()
    })

    it('reloads when the tab becomes visible again, only while polling', async () => {
      const store = useAttentionStore()
      await store.load()
      store.startPolling()
      setHidden(true)
      vi.setSystemTime(1_000_000 + POLL_MS + 1)
      setHidden(false)
      await vi.advanceTimersByTimeAsync(0)
      expect(apiFetch).toHaveBeenCalledTimes(2)
      // Back within the cache period: nothing to fetch.
      setHidden(true)
      setHidden(false)
      await vi.advanceTimersByTimeAsync(0)
      expect(apiFetch).toHaveBeenCalledTimes(2)
      store.stopPolling()
      vi.setSystemTime(1_000_000 + 3 * POLL_MS)
      setHidden(true)
      setHidden(false)
      await vi.advanceTimersByTimeAsync(0)
      expect(apiFetch).toHaveBeenCalledTimes(2)
    })

    it('restarts the poll interval after a visibility load', async () => {
      const store = useAttentionStore()
      store.startPolling()
      await vi.advanceTimersByTimeAsync(POLL_MS - 1000)
      setHidden(true)
      setHidden(false)
      await vi.advanceTimersByTimeAsync(0)
      expect(apiFetch).toHaveBeenCalledTimes(1)
      await vi.advanceTimersByTimeAsync(1000)
      expect(apiFetch).toHaveBeenCalledTimes(1)
      await vi.advanceTimersByTimeAsync(POLL_MS)
      expect(apiFetch).toHaveBeenCalledTimes(2)
      store.stopPolling()
    })
  })
})
