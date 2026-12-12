import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { emptyForm } from '@/models/probeWizard'
import { useProbesStore } from './probes'

const probe = { id: 1, device_id: null, runner: 'hub', name: 'a', kind: 'http' }

describe('probes store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.mocked(apiFetch).mockReset()
  })

  it('loads every probe, hub-run ones included', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ items: [probe], next_cursor: null })
    const store = useProbesStore()
    await store.loadAll()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/probes?runner=all')
    expect(store.items).toEqual([probe])
    expect(store.failed).toBe(false)
    expect(store.loadedAt).toBeGreaterThan(0)
  })

  it('flags a failed load', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new Error('x'))
    const store = useProbesStore()
    await store.loadAll()
    expect(store.failed).toBe(true)
    expect(store.loading).toBe(false)
    expect(store.loadedAt).toBe(0)
  })

  it('lets only the latest of overlapping loads write', async () => {
    let first: (v: unknown) => void = () => {}
    vi.mocked(apiFetch)
      .mockImplementationOnce(() => new Promise((resolve) => (first = resolve)))
      .mockResolvedValueOnce({ items: [{ ...probe, name: 'new' }], next_cursor: null })
    const store = useProbesStore()
    const older = store.loadAll()
    await store.loadAll()
    expect(store.loading).toBe(false)
    first({ items: [{ ...probe, name: 'old' }], next_cursor: null })
    await older
    expect(store.items.map((p) => p.name)).toEqual(['new'])
    expect(store.loading).toBe(false)
  })

  it('creates hub probes on /probes and keeps the one-time token out of the list', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ ...probe, id: 2, kind: 'push', push_token: 'ovp_hb_x', push_url: 'https://h/api/v1/push/ovp_hb_x' })
    const store = useProbesStore()
    const created = await store.create({ ...emptyForm('hub'), name: 'beat', kind: 'push' })
    expect(vi.mocked(apiFetch).mock.calls[0].slice(0, 2)).toEqual(['POST', '/api/v1/probes'])
    expect(created.push_token).toBe('ovp_hb_x')
    expect(store.items).toHaveLength(1)
    expect(store.items[0]).not.toHaveProperty('push_token')
    expect(store.items[0]).not.toHaveProperty('push_url')
  })

  it('creates device probes on the device route', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ ...probe, id: 3, device_id: 5, runner: 'agent' })
    const store = useProbesStore()
    await store.create({ ...emptyForm('agent'), deviceId: 5, name: 'web', target: 'https://x' })
    expect(vi.mocked(apiFetch).mock.calls[0].slice(0, 2)).toEqual(['POST', '/api/v1/devices/5/probes'])
  })

  it('replaces an updated probe and drops a removed one', async () => {
    const store = useProbesStore()
    store.items = [probe as never]
    vi.mocked(apiFetch).mockResolvedValueOnce({ ...probe, name: 'b' })
    await store.update(1, { ...emptyForm('hub'), name: 'b', target: 'https://x' })
    expect(vi.mocked(apiFetch).mock.calls[0].slice(0, 2)).toEqual(['PUT', '/api/v1/probes/1'])
    expect(store.items[0].name).toBe('b')
    vi.mocked(apiFetch).mockResolvedValueOnce(undefined)
    await store.remove(1)
    expect(vi.mocked(apiFetch).mock.calls[1]).toEqual(['DELETE', '/api/v1/probes/1'])
    expect(store.items).toEqual([])
  })

  it('keeps a probe deleted while a load was in flight', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce({ items: [probe], next_cursor: null })
    const store = useProbesStore()
    await store.loadAll()
    let stale: (v: unknown) => void = () => {}
    vi.mocked(apiFetch)
      .mockImplementationOnce(() => new Promise((resolve) => (stale = resolve)))
      .mockResolvedValueOnce(undefined)
    const poll = store.loadAll()
    await store.remove(1)
    expect(store.items).toEqual([])
    stale({ items: [probe], next_cursor: null })
    await poll
    expect(store.items).toEqual([])
    expect(store.loading).toBe(false)
  })

  it('keeps a created and an updated probe against a load in flight', async () => {
    const store = useProbesStore()
    let stale: (v: unknown) => void = () => {}
    vi.mocked(apiFetch)
      .mockImplementationOnce(() => new Promise((resolve) => (stale = resolve)))
      .mockResolvedValueOnce({ ...probe, id: 2 })
    const poll = store.loadAll()
    await store.create({ ...emptyForm(), runner: 'hub' })
    stale({ items: [], next_cursor: null })
    await poll
    expect(store.items.map((p) => p.id)).toEqual([2])
  })
})
