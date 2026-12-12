import { defineStore } from 'pinia'
import { ref } from 'vue'
import { toInput, type Probe, type ProbeCreated, type ProbeForm } from '@/models/probeWizard'
import { apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'

export const useProbesStore = defineStore('p2-probes', () => {
  const items = ref<Probe[]>([])
  const loading = ref(false)
  const failed = ref(false)
  // loadedAt is when the list last arrived (0: never), for the stale notice.
  const loadedAt = ref(0)

  // seq lets only the latest of overlapping loads (the page timer, Refresh,
  // a save) write.
  let seq = 0

  // changed drops any load still in flight: its answer may predate the
  // change and would bring back a deleted probe or hide a new one.
  function changed(): void {
    seq++
    loading.value = false
  }

  // loadAll fetches every probe: those run by agents and those run by the hub.
  async function loadAll(): Promise<void> {
    const mine = ++seq
    loading.value = true
    try {
      const list = await apiFetch<Schemas['ProbeList']>('GET', '/api/v1/probes?runner=all')
      if (mine !== seq) return
      items.value = list.items
      loadedAt.value = Date.now()
      failed.value = false
    } catch {
      if (mine === seq) failed.value = true
    } finally {
      if (mine === seq) loading.value = false
    }
  }

  // create returns the response as is: for a push probe it carries the
  // heartbeat token and URL, which the hub never shows again. The copy kept
  // in the list does not hold them.
  async function create(form: ProbeForm): Promise<ProbeCreated> {
    const path = form.runner === 'hub' ? '/api/v1/probes' : `/api/v1/devices/${form.deviceId}/probes`
    const created = await apiFetch<ProbeCreated>('POST', path, toInput(form))
    const probe: Partial<ProbeCreated> = { ...created }
    delete probe.push_token
    delete probe.push_url
    changed()
    items.value = [...items.value, probe as Probe]
    return created
  }

  async function update(id: number, form: ProbeForm): Promise<Probe> {
    const updated = await apiFetch<Probe>('PUT', `/api/v1/probes/${id}`, toInput(form))
    changed()
    items.value = items.value.map((p) => (p.id === id ? updated : p))
    return updated
  }

  async function remove(id: number): Promise<void> {
    await apiFetch<void>('DELETE', `/api/v1/probes/${id}`)
    changed()
    items.value = items.value.filter((p) => p.id !== id)
  }

  return { items, loading, failed, loadedAt, loadAll, create, update, remove }
})
