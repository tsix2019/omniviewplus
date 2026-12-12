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
  // moreIncidents records, per page, that the hub has incidents older than
  // the listed ones (its cursor was not null).
  const moreIncidents = ref<Record<number, boolean>>({})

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
    moreIncidents.value = without(moreIncidents.value, id)
  }

  // loadIncidents loads the newest incidents of a page (first page only).
  async function loadIncidents(pageId: number): Promise<void> {
    const list = await apiFetch<Schemas['StatusIncidentList']>('GET', withQuery(`/api/v1/status-pages/${pageId}/incidents`, { limit: INCIDENT_PAGE }))
    incidents.value = { ...incidents.value, [pageId]: list.items }
    moreIncidents.value = { ...moreIncidents.value, [pageId]: list.next_cursor !== null }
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
    incidents.value = { ...incidents.value, [incident.page_id]: list.filter((i) => i.id !== incident.id) }
  }

  return { pages, loading, failed, incidents, moreIncidents, loadAll, create, update, remove, loadIncidents, createIncident, updateIncident, removeIncident }
})
