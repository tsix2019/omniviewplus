import { defineStore } from 'pinia'
import { ref } from 'vue'
import { ApiError, apiFetch } from '@/api/client'
import type { Schemas } from '@/api/types'

export type SnapshotKind = 'containers' | 'smart' | 'pools' | 'services'

export interface SnapshotDataMap {
  containers: Schemas['ContainersSnapshot']
  smart: Schemas['SmartSnapshot']
  pools: Schemas['PoolsSnapshot']
  services: Schemas['ServicesSnapshot']
}

export interface SnapshotEntry<K extends SnapshotKind = SnapshotKind> {
  status: 'loading' | 'ready' | 'missing' | 'error'
  updatedAt: number
  data: SnapshotDataMap[K] | null
}

const KINDS: readonly string[] = ['containers', 'smart', 'pools', 'services']

function isKind(value: unknown): value is SnapshotKind {
  return typeof value === 'string' && KINDS.includes(value)
}

export const useSnapshotStore = defineStore('p2-snapshots', () => {
  const entries = ref<Record<string, SnapshotEntry>>({})
  // seq holds the number of the latest load per key: an answer that arrives
  // after a newer load started is dropped, so a slow old response never
  // replaces a newer one. The numbers come from one counter and are never
  // reused, so a load started before clear() can never match a later one.
  const seq = new Map<string, number>()
  let counter = 0

  function get<K extends SnapshotKind>(deviceId: number, kind: K): SnapshotEntry<K> | undefined {
    return entries.value[`${deviceId}:${kind}`] as SnapshotEntry<K> | undefined
  }

  async function load(deviceId: number, kind: SnapshotKind): Promise<void> {
    const key = `${deviceId}:${kind}`
    const mine = ++counter
    seq.set(key, mine)
    if (!entries.value[key]) entries.value[key] = { status: 'loading', updatedAt: 0, data: null }
    try {
      const res = await apiFetch<Schemas['SnapshotResponse']>('GET', `/api/v1/devices/${deviceId}/snapshots/${kind}`)
      if (seq.get(key) !== mine) return
      entries.value[key] = { status: 'ready', updatedAt: res.updated_at, data: res.data as SnapshotDataMap[SnapshotKind] }
    } catch (err) {
      if (seq.get(key) !== mine) return
      const prev = entries.value[key]
      if (err instanceof ApiError && err.code === 'snapshot_not_found') {
        entries.value[key] = { status: 'missing', updatedAt: 0, data: null }
      } else {
        entries.value[key] = { status: 'error', updatedAt: prev?.updatedAt ?? 0, data: prev?.data ?? null }
      }
    }
  }

  // onEvent handles the SSE event "snapshot" ({kind, updated_at}): it only
  // says that something changed, so the snapshot is fetched again. Kinds
  // nobody has loaded for this device are not fetched: no view shows them.
  async function onEvent(deviceId: number, payload: unknown): Promise<void> {
    if (typeof payload !== 'object' || payload === null) return
    const { kind, updated_at: updatedAt } = payload as { kind?: unknown; updated_at?: unknown }
    if (!isKind(kind) || typeof updatedAt !== 'number') return
    const current = get(deviceId, kind)
    if (!current) return
    if (current.status === 'ready' && current.updatedAt >= updatedAt) return
    await load(deviceId, kind)
  }

  // clear forgets every snapshot of a device, for example when the user
  // leaves its page. Answers of loads still in flight are dropped.
  function clear(deviceId: number): void {
    const prefix = `${deviceId}:`
    const kept: Record<string, SnapshotEntry> = {}
    for (const [key, entry] of Object.entries(entries.value)) if (!key.startsWith(prefix)) kept[key] = entry
    entries.value = kept
    for (const key of [...seq.keys()]) if (key.startsWith(prefix)) seq.delete(key)
  }

  return { entries, get, load, onEvent, clear }
})
