import { defineStore } from 'pinia'
import { ref } from 'vue'
import { INCIDENT_PAGE, type StatusIncident, type StatusIncidentInput, type StatusPage, type StatusPageInput } from '@/models/statusPages'
import { withQuery } from '@/api/query'
import { apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'

function byTitle(a: StatusPage, b: StatusPage): number {
  return a.title.localeCompare(b.title)
}

function without<T>(record: Record<number, T>, id: number): Record<number, T> {
  const out = { ...record }
  delete out[id]
  return out
}

export const useStatusPagesStore = defineStore('p2-status-pages', () => {
  const pages = ref<StatusPage[]>([])
  const loading = ref(false)
  const failed = ref(false)
  const incidents = ref<Record<number, StatusIncident[]>>({})
  // incidentCursor holds, per page, the hub's cursor for the incidents older
  // than the listed ones; null when there are none. The cursor is the id of
  // the last incident seen, so deleting a listed incident shifts nothing.
  const incidentCursor = ref<Record<number, string | null>>({})
  // incidentGen counts the (re)loads of each page's list, so an older batch
  // asked for before a reload is not appended to the new list.
  const incidentGen: Record<number, number> = {}

  // seq lets only the latest of overlapping loads write.
  let seq = 0

  function upsert(p: StatusPage): void {
    pages.value = [...pages.value.filter((x) => x.id !== p.id), p].sort(byTitle)
  }

  async function loadAll(): Promise<void> {
    const mine = ++seq
    loading.value = true
    try {
      const list = await apiFetch<Schemas['StatusPageList']>('GET', '/api/v1/status-pages')
      if (mine !== seq) return
      pages.value = list.items.slice().sort(byTitle)
      failed.value = false
    } catch {
      if (mine === seq) failed.value = true
    } finally {
      if (mine === seq) loading.value = false
    }
  }

  async function create(input: StatusPageInput): Promise<StatusPage> {
    const p = await apiFetch<StatusPage>('POST', '/api/v1/status-pages', input)
    upsert(p)
    return p
  }

  async function update(id: number, input: StatusPageInput): Promise<StatusPage> {
    const p = await apiFetch<StatusPage>('PUT', `/api/v1/status-pages/${id}`, input)
    upsert(p)
    return p
  }

  async function remove(id: number): Promise<void> {
    await apiFetch<void>('DELETE', `/api/v1/status-pages/${id}`)
    pages.value = pages.value.filter((p) => p.id !== id)
    incidents.value = without(incidents.value, id)
    incidentCursor.value = without(incidentCursor.value, id)
  }

  // loadIncidents loads the newest incidents of a page (first page only).
  async function loadIncidents(pageId: number): Promise<void> {
    const gen = (incidentGen[pageId] = (incidentGen[pageId] ?? 0) + 1)
    const list = await apiFetch<Schemas['StatusIncidentList']>('GET', withQuery(`/api/v1/status-pages/${pageId}/incidents`, { limit: INCIDENT_PAGE }))
    if (gen !== incidentGen[pageId]) return
    incidents.value = { ...incidents.value, [pageId]: list.items }
    incidentCursor.value = { ...incidentCursor.value, [pageId]: list.next_cursor }
  }

  // loadOlderIncidents appends the next batch of older incidents, if any.
  async function loadOlderIncidents(pageId: number): Promise<void> {
    const cursor = incidentCursor.value[pageId]
    if (cursor === null || cursor === undefined) return
    const gen = incidentGen[pageId]
    const list = await apiFetch<Schemas['StatusIncidentList']>(
      'GET',
      withQuery(`/api/v1/status-pages/${pageId}/incidents`, { limit: INCIDENT_PAGE, cursor }),
    )
    if (gen !== incidentGen[pageId] || incidentCursor.value[pageId] !== cursor) return
    const have = incidents.value[pageId] ?? []
    const seen = new Set(have.map((i) => i.id))
    incidents.value = { ...incidents.value, [pageId]: [...have, ...list.items.filter((i) => !seen.has(i.id))] }
    incidentCursor.value = { ...incidentCursor.value, [pageId]: list.next_cursor }
  }

  async function createIncident(pageId: number, input: StatusIncidentInput): Promise<StatusIncident> {
    const created = await apiFetch<StatusIncident>('POST', `/api/v1/status-pages/${pageId}/incidents`, input)
    incidents.value = { ...incidents.value, [pageId]: [created, ...(incidents.value[pageId] ?? [])] }
    return created
  }

  async function updateIncident(incident: StatusIncident, input: StatusIncidentInput): Promise<StatusIncident> {
    const updated = await apiFetch<StatusIncident>('PUT', `/api/v1/status-incidents/${incident.id}`, input)
    const list = incidents.value[incident.page_id] ?? []
    incidents.value = { ...incidents.value, [incident.page_id]: list.map((i) => (i.id === updated.id ? updated : i)) }
    return updated
  }

  async function removeIncident(incident: StatusIncident): Promise<void> {
    await apiFetch<void>('DELETE', `/api/v1/status-incidents/${incident.id}`)
    const list = incidents.value[incident.page_id] ?? []
    const rest = list.filter((i) => i.id !== incident.id)
    incidents.value = { ...incidents.value, [incident.page_id]: rest }
    // An emptied list would read "No incidents" while older ones exist.
    // The deletion itself succeeded, so a failed refill only leaves the button.
    if (rest.length === 0) await loadOlderIncidents(incident.page_id).catch(() => undefined)
  }

  return { pages, loading, failed, incidents, incidentCursor, loadAll, create, update, remove, loadIncidents, loadOlderIncidents, createIncident, updateIncident, removeIncident }
})
