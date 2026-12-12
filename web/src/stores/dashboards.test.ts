import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { useDashboardsStore } from './dashboards'

const d1 = { id: 1, name: 'b', owner_id: 1, owner_name: 'admin', shared: false, can_edit: true, layout: { cols: 12, widgets: [] }, created_at: 1, updated_at: 2 }
const d2 = { ...d1, id: 2, name: 'a' }

describe('dashboards store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.mocked(apiFetch).mockReset()
  })

  it('loads the list sorted by name', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ items: [d1, d2] })
    const store = useDashboardsStore()
    await store.loadAll()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/dashboards')
    expect(store.items.map((d) => d.name)).toEqual(['a', 'b'])
    expect(store.failed).toBe(false)
  })

  it('says when the list could not be loaded', async () => {
    vi.mocked(apiFetch).mockImplementation(async () => {
      throw new Error('offline')
    })
    const store = useDashboardsStore()
    await store.loadAll()
    expect(store.failed).toBe(true)
    expect(store.loading).toBe(false)
  })

  it('creates an empty dashboard', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ ...d1, id: 3, name: 'new' })
    const store = useDashboardsStore()
    const created = await store.create('new', true)
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/dashboards', { name: 'new', shared: true, layout: { cols: 12, widgets: [] } })
    expect(created.id).toBe(3)
    expect(store.items.map((d) => d.id)).toEqual([3])
  })

  it('fetches, saves and removes one dashboard', async () => {
    const store = useDashboardsStore()
    vi.mocked(apiFetch).mockResolvedValue({ items: [d1, d2] })
    await store.loadAll()
    vi.mocked(apiFetch).mockResolvedValue({ ...d1, name: 'fresh' })
    expect((await store.fetchOne(1)).name).toBe('fresh')
    expect(store.items.find((d) => d.id === 1)?.name).toBe('fresh')
    const input = { name: 'saved', shared: false, layout: { cols: 12, widgets: [] } }
    vi.mocked(apiFetch).mockResolvedValue({ ...d1, ...input })
    await store.save(1, input)
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/dashboards/1', input)
    expect(store.items.find((d) => d.id === 1)?.name).toBe('saved')
    vi.mocked(apiFetch).mockResolvedValue(undefined)
    await store.remove(2)
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/dashboards/2')
    expect(store.items.map((d) => d.id)).toEqual([1])
  })

  it('keeps only the latest of overlapping list loads', async () => {
    const store = useDashboardsStore()
    let release: (v: unknown) => void = () => {}
    vi.mocked(apiFetch).mockImplementationOnce(() => new Promise((r) => (release = r)))
    const first = store.loadAll()
    vi.mocked(apiFetch).mockResolvedValueOnce({ items: [d2] })
    await store.loadAll()
    release({ items: [d1, d2] })
    await first
    expect(store.items.map((d) => d.id)).toEqual([2])
  })
})
