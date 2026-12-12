import { defineStore } from 'pinia'
import { ref } from 'vue'
import { formToInput, HISTORY_LIMIT, type PlanForm, type TrafficCycle, type TrafficStatus } from '@/models/traffic'
import { withQuery } from '@/api/query'
import { apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'

export interface TrafficEntry {
  state: 'loading' | 'ready' | 'error'
  status: TrafficStatus | null
  history: TrafficCycle[]
}

function base(deviceId: number): string {
  return `/api/v1/devices/${deviceId}/traffic`
}

export const useTrafficStore = defineStore('p2-traffic', () => {
  const entries = ref<Record<number, TrafficEntry>>({})
  // seq holds the number of the latest request per device that may write
  // its entry: a load, or the history refresh after a change. An answer that
  // arrives after a newer one started is dropped, so a slow load never puts
  // back the status a change just replaced.
  const seq = new Map<number, number>()
  let counter = 0

  function next(deviceId: number): number {
    const mine = ++counter
    seq.set(deviceId, mine)
    return mine
  }

  function get(deviceId: number): TrafficEntry | undefined {
    return entries.value[deviceId]
  }

  function fetchHistory(deviceId: number): Promise<Schemas['TrafficHistory']> {
    return apiFetch<Schemas['TrafficHistory']>('GET', withQuery(`${base(deviceId)}/history`, { limit: HISTORY_LIMIT }))
  }

  async function load(deviceId: number): Promise<void> {
    const mine = next(deviceId)
    const prev = entries.value[deviceId]
    entries.value[deviceId] = { state: 'loading', status: prev?.status ?? null, history: prev?.history ?? [] }
    try {
      const [status, history] = await Promise.all([apiFetch<TrafficStatus>('GET', base(deviceId)), fetchHistory(deviceId)])
      if (seq.get(deviceId) !== mine) return
      entries.value[deviceId] = { state: 'ready', status, history: history.items }
    } catch {
      if (seq.get(deviceId) !== mine) return
      const cur = entries.value[deviceId]
      entries.value[deviceId] = { state: 'error', status: cur?.status ?? null, history: cur?.history ?? [] }
    }
  }

  // apply stores the status a change returned, then refreshes the cycle
  // list: a reset or a calibration changes it. A failed refresh keeps the
  // old list.
  async function apply(deviceId: number, status: TrafficStatus): Promise<void> {
    const mine = next(deviceId)
    entries.value[deviceId] = { state: 'ready', status, history: entries.value[deviceId]?.history ?? [] }
    try {
      const history = await fetchHistory(deviceId)
      if (seq.get(deviceId) !== mine) return
      entries.value[deviceId] = { ...entries.value[deviceId], history: history.items }
    } catch {
      // keep the previous list
    }
  }

  async function savePlan(deviceId: number, form: PlanForm): Promise<void> {
    await apply(deviceId, await apiFetch<TrafficStatus>('PUT', base(deviceId), formToInput(form)))
  }

  async function removePlan(deviceId: number): Promise<void> {
    await apiFetch<void>('DELETE', base(deviceId))
    next(deviceId)
    entries.value[deviceId] = { state: 'ready', status: { configured: false }, history: [] }
  }

  async function calibrate(deviceId: number, usedBytes: number): Promise<void> {
    await apply(deviceId, await apiFetch<TrafficStatus>('POST', `${base(deviceId)}/calibrate`, { used_bytes: usedBytes }))
  }

  async function reset(deviceId: number): Promise<void> {
    await apply(deviceId, await apiFetch<TrafficStatus>('POST', `${base(deviceId)}/reset`))
  }

  return { entries, get, load, savePlan, removePlan, calibrate, reset }
})
