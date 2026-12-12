import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { apiFetch } from '@/api/client'
import { openStream } from '@/api/sse'
import type { Alert } from '@/api/types'
import { useAlertsStore } from './alerts'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/api/sse', () => ({ openStream: vi.fn(() => vi.fn()) }))
const api = vi.mocked(apiFetch)
const stream = vi.mocked(openStream)

function alert(id: number, over: Partial<Alert> = {}): Alert {
  return {
    id, rule_id: 1, device_id: 2, device_name: 'nas', key: `k${id}`, kind: 'metric', severity: 'warning', title: `A${id}`, detail: '',
    value: 91, fired_at: id, resolved_at: null, last_notified_at: 0, acked_by: '', acked_at: null, facts: null, ...over,
  }
}

beforeEach(() => {
  setActivePinia(createPinia())
  api.mockReset()
  stream.mockClear()
})

describe('alerts store', () => {
  it('pages through firing alerts until the cursor is null', async () => {
    api.mockResolvedValueOnce({ items: [alert(1)], next_cursor: 'c2' }).mockResolvedValueOnce({ items: [alert(2)], next_cursor: null })
    const store = useAlertsStore()
    await store.loadFiring()
    expect(api.mock.calls.map((c) => c[1])).toEqual(['/api/v1/alerts?state=firing&limit=200', '/api/v1/alerts?state=firing&limit=200&cursor=c2'])
    expect(store.firingCount).toBe(2)
  })

  it('loads history pages', async () => {
    api.mockResolvedValueOnce({ items: [alert(3)], next_cursor: 'n' }).mockResolvedValueOnce({ items: [alert(4)], next_cursor: null })
    const store = useAlertsStore()
    await store.loadHistory()
    await store.loadHistory(true)
    expect(api).toHaveBeenLastCalledWith('GET', '/api/v1/alerts?state=all&limit=50&cursor=n')
    expect(store.history.map((a) => a.id)).toEqual([3, 4])
    expect(store.historyCursor).toBe('')
  })

  it('applies fired and resolved events', async () => {
    api.mockResolvedValueOnce({ items: [alert(1)], next_cursor: null })
    const store = useAlertsStore()
    await store.loadHistory()
    store.onEvent('alert.fired', alert(5))
    expect(store.firing.map((a) => a.id)).toEqual([5])
    expect(store.history.map((a) => a.id)).toEqual([5, 1])
    store.onEvent('alert.resolved', alert(5, { resolved_at: 9 }))
    expect(store.firing).toEqual([])
    expect(store.history[0]!.resolved_at).toBe(9)
  })

  it('keeps the stored escalated_at when a resolved event lacks it', async () => {
    api.mockResolvedValueOnce({ items: [alert(6, { escalated_at: 50 }), alert(7)], next_cursor: null })
    const store = useAlertsStore()
    await store.loadHistory()
    store.onEvent('alert.resolved', alert(6, { resolved_at: 90 }))
    store.onEvent('alert.resolved', alert(7, { resolved_at: 91, escalated_at: 70 }))
    expect(store.history.map((a) => [a.resolved_at, a.escalated_at])).toEqual([[90, 50], [91, 70]])
  })

  it('acknowledges with a bodiless POST and replaces the row', async () => {
    const store = useAlertsStore()
    store.onEvent('alert.fired', alert(7))
    api.mockResolvedValueOnce(alert(7, { acked_by: 'ops', acked_at: 3 }))
    await store.ack(7)
    expect(api).toHaveBeenCalledWith('POST', '/api/v1/alerts/7/ack')
    expect(store.firing[0]!.acked_by).toBe('ops')
  })

  it('shares one stream between users', () => {
    const store = useAlertsStore()
    store.startLive()
    store.startLive()
    expect(stream).toHaveBeenCalledTimes(1)
    expect(stream.mock.calls[0]![0]).toEqual(['alerts'])
    store.stopLive()
    store.stopLive()
    expect(stream.mock.results[0]!.value).toHaveBeenCalledTimes(1)
  })
})
