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
    expect(store.incidentCursor[1]).toBeNull()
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

  it('loads older incidents from the cursor and appends them', async () => {
    const store = useStatusPagesStore()
    vi.mocked(apiFetch).mockResolvedValue({ items: [{ ...incident, id: 9 }, { ...incident, id: 8 }], next_cursor: '8' })
    await store.loadIncidents(1)
    expect(store.incidentCursor[1]).toBe('8')
    vi.mocked(apiFetch).mockResolvedValue({ items: [incident], next_cursor: null })
    await store.loadOlderIncidents(1)
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/status-pages/1/incidents?limit=50&cursor=8')
    expect(store.incidents[1]!.map((i) => i.id)).toEqual([9, 8, 7])
    expect(store.incidentCursor[1]).toBeNull()
    // Nothing older: no request.
    vi.mocked(apiFetch).mockClear()
    await store.loadOlderIncidents(1)
    expect(apiFetch).not.toHaveBeenCalled()
  })

  it('leaves no gap when an incident is deleted before older ones are loaded', async () => {
    const store = useStatusPagesStore()
    vi.mocked(apiFetch).mockResolvedValue({ items: [{ ...incident, id: 9 }, { ...incident, id: 8 }], next_cursor: '8' })
    await store.loadIncidents(1)
    vi.mocked(apiFetch).mockResolvedValue(undefined)
    await store.removeIncident({ ...incident, id: 8 })
    // The cursor is the id of the last incident seen, so the next page still starts right after it.
    vi.mocked(apiFetch).mockResolvedValue({ items: [incident], next_cursor: null })
    await store.loadOlderIncidents(1)
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/status-pages/1/incidents?limit=50&cursor=8')
    expect(store.incidents[1]!.map((i) => i.id)).toEqual([9, 7])
  })

  it('refills the list when the last listed incident is deleted and older ones exist', async () => {
    const store = useStatusPagesStore()
    vi.mocked(apiFetch).mockResolvedValue({ items: [{ ...incident, id: 9 }], next_cursor: '9' })
    await store.loadIncidents(1)
    vi.mocked(apiFetch).mockImplementation(async (method) => (method === 'DELETE' ? undefined : { items: [incident], next_cursor: null }))
    await store.removeIncident({ ...incident, id: 9 })
    expect(apiFetch).toHaveBeenLastCalledWith('GET', '/api/v1/status-pages/1/incidents?limit=50&cursor=9')
    expect(store.incidents[1]!.map((i) => i.id)).toEqual([7])
  })

  it('drops older incidents that arrive after the list was reloaded', async () => {
    const store = useStatusPagesStore()
    vi.mocked(apiFetch).mockResolvedValue({ items: [{ ...incident, id: 9 }], next_cursor: '9' })
    await store.loadIncidents(1)
    let answer: (v: unknown) => void = () => {}
    vi.mocked(apiFetch).mockImplementationOnce(() => new Promise((r) => (answer = r)))
    const older = store.loadOlderIncidents(1)
    vi.mocked(apiFetch).mockResolvedValueOnce({ items: [{ ...incident, id: 10 }, { ...incident, id: 9 }], next_cursor: '9' })
    await store.loadIncidents(1)
    answer({ items: [incident], next_cursor: null })
    await older
    expect(store.incidents[1]!.map((i) => i.id)).toEqual([10, 9])
    expect(store.incidentCursor[1]).toBe('9')
  })

  it('forgets the incidents of a removed page', async () => {
    const store = useStatusPagesStore()
    vi.mocked(apiFetch).mockResolvedValue({ items: [incident], next_cursor: null })
    await store.loadIncidents(1)
    vi.mocked(apiFetch).mockResolvedValue(undefined)
    await store.remove(1)
    expect(store.incidents[1]).toBeUndefined()
    expect(store.incidentCursor[1]).toBeUndefined()
  })
})
