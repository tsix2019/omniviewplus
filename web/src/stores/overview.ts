import { defineStore } from 'pinia'
import { computed, reactive, ref, watch } from 'vue'
import { apiFetch } from '@/api/client'
import { openStream } from '@/api/sse'
import type { DeviceSummary, Overview, StreamDeviceStatus, StreamDeviceSummary } from '@/api/types'
import {
  applyStatusEvent, applySummaryEvent, filterDevices, SORT_KEYS, sortDevices, type DeviceSort, type OverviewFilter,
} from '@/models/overview'

const VIEW_KEY = 'ovp.overview.view'
const SORT_KEY = 'ovp.overview.sort'
const RELOAD_DELAY_MS = 1000
const REFRESH_MS = 60_000

function readView(): 'cards' | 'table' {
  try {
    return localStorage.getItem(VIEW_KEY) === 'table' ? 'table' : 'cards'
  } catch {
    return 'cards'
  }
}

function readSort(): DeviceSort {
  try {
    const v = JSON.parse(localStorage.getItem(SORT_KEY) ?? 'null') as Partial<DeviceSort> | null
    if (v && SORT_KEYS.includes(v.key as DeviceSort['key']) && (v.dir === 'asc' || v.dir === 'desc')) return { key: v.key!, dir: v.dir }
  } catch {
    // ignore broken values
  }
  return { key: 'name', dir: 'asc' }
}

function save(key: string, value: string): void {
  try {
    localStorage.setItem(key, value)
  } catch {
    // storage disabled
  }
}

export const useOverviewStore = defineStore('overview', () => {
  const data = ref<Overview | null>(null)
  const loading = ref(false)
  // loadError is the failure of the latest load, so the page can say why it
  // has nothing to show instead of showing zeros.
  const loadError = ref<unknown>(null)
  const filter = reactive<OverviewFilter>({ query: '', group: '', status: 'all' })
  const sort = ref<DeviceSort>(readSort())
  const view = ref<'cards' | 'table'>(readView())

  const devices = computed<DeviceSummary[]>(() => data.value?.devices ?? [])
  const groups = computed<string[]>(() => data.value?.groups ?? [])
  const visible = computed(() => sortDevices(filterDevices(devices.value, filter), sort.value))

  watch(view, (v) => save(VIEW_KEY, v))
  watch(sort, (s) => save(SORT_KEY, JSON.stringify(s)), { deep: true })

  // seq lets only the latest of overlapping loads write.
  let seq = 0
  async function load(): Promise<void> {
    const mine = ++seq
    loading.value = true
    try {
      const v = await apiFetch<Overview>('GET', '/api/v1/overview')
      if (mine !== seq) return
      data.value = v
      loadError.value = null
    } catch (e) {
      if (mine === seq) loadError.value = e
      throw e
    } finally {
      if (mine === seq) loading.value = false
    }
  }

  async function ensureLoaded(): Promise<void> {
    if (!data.value) await load()
  }

  let reloadTimer: ReturnType<typeof setTimeout> | null = null
  function scheduleReload(): void {
    if (reloadTimer) return
    reloadTimer = setTimeout(() => {
      reloadTimer = null
      void load().catch(() => {})
    }, RELOAD_DELAY_MS)
  }

  function onEvent(name: string, payload: unknown): void {
    if (name.startsWith('alert.')) {
      scheduleReload()
      return
    }
    if (!data.value) return
    let next: Overview | null | undefined
    if (name === 'device.status') next = applyStatusEvent(data.value, payload as StreamDeviceStatus)
    else if (name === 'device.summary') next = applySummaryEvent(data.value, payload as StreamDeviceSummary)
    else return
    if (next) data.value = next
    else scheduleReload()
  }

  let users = 0
  let cancel: (() => void) | null = null
  let refresh: ReturnType<typeof setInterval> | null = null

  function startLive(): void {
    users++
    if (cancel) return
    cancel = openStream(['overview', 'alerts'], onEvent, { onPoll: () => void load().catch(() => {}) })
    refresh = setInterval(() => void load().catch(() => {}), REFRESH_MS)
  }

  function stopLive(): void {
    users = Math.max(0, users - 1)
    if (users > 0 || !cancel) return
    cancel()
    cancel = null
    if (refresh) clearInterval(refresh)
    refresh = null
  }

  function clearFilter(): void {
    filter.query = ''
    filter.group = ''
    filter.status = 'all'
  }

  function deviceName(id: number): string {
    return devices.value.find((d) => d.id === id)?.name ?? `#${id}`
  }

  return { data, loading, loadError, filter, sort, view, devices, groups, visible, load, ensureLoaded, onEvent, startLive, stopLive, clearFilter, deviceName }
})
