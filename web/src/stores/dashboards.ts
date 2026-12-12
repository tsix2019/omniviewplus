import { defineStore } from 'pinia'
import { ref } from 'vue'
import { emptyLayout, type Dashboard, type DashboardInput } from '@/models/dashboards'
import { apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'

function byName(a: Dashboard, b: Dashboard): number {
  return a.name.localeCompare(b.name)
}

export const useDashboardsStore = defineStore('p2-dashboards', () => {
  const items = ref<Dashboard[]>([])
  const loading = ref(false)
  const failed = ref(false)

  function upsert(d: Dashboard): void {
    items.value = [...items.value.filter((x) => x.id !== d.id), d].sort(byName)
  }

  // seq lets only the latest of overlapping list loads write.
  let seq = 0
  async function loadAll(): Promise<void> {
    const mine = ++seq
    loading.value = true
    try {
      const list = await apiFetch<Schemas['DashboardList']>('GET', '/api/v1/dashboards')
      if (mine !== seq) return
      items.value = list.items.slice().sort(byName)
      failed.value = false
    } catch {
      if (mine === seq) failed.value = true
    } finally {
      if (mine === seq) loading.value = false
    }
  }

  async function fetchOne(id: number): Promise<Dashboard> {
    const d = await apiFetch<Dashboard>('GET', `/api/v1/dashboards/${id}`)
    upsert(d)
    return d
  }

  async function create(name: string, shared: boolean): Promise<Dashboard> {
    const d = await apiFetch<Dashboard>('POST', '/api/v1/dashboards', { name, shared, layout: emptyLayout() })
    upsert(d)
    return d
  }

  async function save(id: number, input: DashboardInput): Promise<Dashboard> {
    const d = await apiFetch<Dashboard>('PUT', `/api/v1/dashboards/${id}`, input)
    upsert(d)
    return d
  }

  async function remove(id: number): Promise<void> {
    await apiFetch<void>('DELETE', `/api/v1/dashboards/${id}`)
    items.value = items.value.filter((d) => d.id !== id)
  }

  return { items, loading, failed, loadAll, fetchOne, create, save, remove }
})
