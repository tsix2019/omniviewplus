import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { emptyPageInput, type StatusIncident, type StatusPage } from '@/models/statusPages'
import { apiFetch } from '@/api/client'
import { useStatusPagesStore } from './statusPages'

const page: StatusPage = { id: 1, slug: 'main', title: 'Main', description: '', domain: '', published: false, items: [], theme: 'auto', created_at: 1, updated_at: 1 }
const incident: StatusIncident = { id: 7, page_id: 1, title: 'Outage', status: 'investigating', body: '', created_at: 5, updated_at: 5 }

describe('status pages store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.mocked(apiFetch).mockReset()
  })

  it('loads, creates, updates and removes pages', async () => {
    const store = useStatusPagesStore()
    vi.mocked(apiFetch).mockResolvedValue({ items: [page], next_cursor: null })
    await store.loadAll()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/status-pages')
    const input = { ...emptyPageInput(), slug: 'b', title: 'B' }
    vi.mocked(apiFetch).mockResolvedValue({ ...page, id: 2, slug: 'b', title: 'B' })
    await store.create(input)
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/status-pages', input)
    vi.mocked(apiFetch).mockResolvedValue({ ...page, title: 'Renamed' })
    await store.update(1, { ...input, slug: 'main', title: 'Renamed' })
    expect(store.pages.map((p) => p.title)).toEqual(['B', 'Renamed'])
    vi.mocked(apiFetch).mockResolvedValue(undefined)
    await store.remove(2)
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/status-pages/2')
    expect(store.pages.map((p) => p.id)).toEqual([1])
  })

  it('marks a failed load and keeps only the latest of overlapping loads', async () => {
    const store = useStatusPagesStore()
    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('down'))
    await store.loadAll()
    expect(store.failed).toBe(true)
    let first: (v: unknown) => void = () => {}
    vi.mocked(apiFetch).mockImplementationOnce(() => new Promise((r) => (first = r)))
    vi.mocked(apiFetch).mockResolvedValueOnce({ items: [{ ...page, title: 'New' }], next_cursor: null })
    const a = store.loadAll()
    await store.loadAll()
    first({ items: [{ ...page, title: 'Old' }], next_cursor: null })
    await a
    expect(store.pages.map((p) => p.title)).toEqual(['New'])
    expect(store.failed).toBe(false)
  })

  it('manages the incidents of a page', async () => {
    const store = useStatusPagesStore()
    vi.mocked(apiFetch).mockResolvedValue({ items: [incident], next_cursor: null })
    await store.loadIncidents(1)
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/status-pages/1/incidents?limit=50')
    expect(store.moreIncidents[1]).toBe(false)
    vi.mocked(apiFetch).mockResolvedValue({ ...incident, id: 8, title: 'New' })
    await store.createIncident(1, { title: 'New', status: 'identified', body: '' })
    expect(store.incidents[1]!.map((i) => i.id)).toEqual([8, 7])
    vi.mocked(apiFetch).mockResolvedValue({ ...incident, status: 'resolved' })
    await store.updateIncident(incident, { title: 'Outage', status: 'resolved', body: '' })
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/status-incidents/7', { title: 'Outage', status: 'resolved', body: '' })
    expect(store.incidents[1]!.find((i) => i.id === 7)?.status).toBe('resolved')
    vi.mocked(apiFetch).mockResolvedValue(undefined)
    await store.removeIncident({ ...incident, status: 'resolved' })
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/status-incidents/7')
    expect(store.incidents[1]!.map((i) => i.id)).toEqual([8])
  })

  it('tells from the cursor whether older incidents exist', async () => {
    const store = useStatusPagesStore()
    vi.mocked(apiFetch).mockResolvedValue({ items: [incident], next_cursor: 'abc' })
    await store.loadIncidents(1)
    expect(store.moreIncidents[1]).toBe(true)
  })

  it('forgets the incidents of a removed page', async () => {
    const store = useStatusPagesStore()
    vi.mocked(apiFetch).mockResolvedValue({ items: [incident], next_cursor: null })
    await store.loadIncidents(1)
    vi.mocked(apiFetch).mockResolvedValue(undefined)
    await store.remove(1)
    expect(store.incidents[1]).toBeUndefined()
    expect(store.moreIncidents[1]).toBeUndefined()
  })
})
