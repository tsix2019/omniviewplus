import { defineStore } from 'pinia'
import { ref } from 'vue'
import { ApiError, apiFetch } from '@/api/client'
import { withQuery } from '@/api/query'
import { openStream } from '@/api/sse'
import type {
  Alert, AlertList, DeviceDetail, Inventory, MetricsResponse, Probe, ProbeHistory, ProbeInput, Schemas, StreamDeviceStatus, StreamMetrics, StreamProbe,
} from '@/api/types'
import { isTooManySeries } from '@/composables/useErrorText'
import { appendLive, applySamples, HISTORY_GROUPS, RANGE_MS, rangeWindow, type RangeKey } from '@/models/metrics'

type ProbeList = Schemas['ProbeList']

export const useDeviceStore = defineStore('device', () => {
  const id = ref<number | null>(null)
  const detail = ref<DeviceDetail | null>(null)
  const notFound = ref(false)
  const probes = ref<Probe[]>([])
  const alerts = ref<Alert[]>([])
  const inventory = ref<Inventory | null>(null)
  const range = ref<RangeKey>('1h')
  const history = ref<MetricsResponse | null>(null)
  const historyLoading = ref(false)
  // historyTooMany lists the metrics whose group the hub refused as too many
  // series; their charts say so instead of showing nothing.
  const historyTooMany = ref<string[]>([])
  const probeHistory = ref<Record<number, ProbeHistory>>({})
  let generation = 0
  // historyToken and probeEpoch order requests inside one device: only the
  // latest history request and the current range's probe histories may write.
  let historyToken = 0
  let probeEpoch = 0
  let cancel: (() => void) | null = null

  function base(): string {
    return `/api/v1/devices/${id.value}`
  }

  // guard drops answers, and errors, that arrive after the user moved to
  // another device or after a newer request replaced this one.
  async function guard<T>(p: Promise<T>, apply: (v: T) => void, current: () => boolean = () => true): Promise<void> {
    const gen = generation
    const fresh = () => gen === generation && current()
    let v: T
    try {
      v = await p
    } catch (e) {
      if (fresh()) throw e
      return
    }
    if (fresh()) apply(v)
  }

  async function loadDetail(): Promise<void> {
    try {
      await guard(apiFetch<DeviceDetail>('GET', base()), (v) => {
        detail.value = v
      })
    } catch (e) {
      // guard only rethrows errors of the current device.
      if (e instanceof ApiError && e.status === 404) notFound.value = true
      else throw e
    }
  }

  async function loadProbes(): Promise<void> {
    await guard(apiFetch<ProbeList>('GET', `${base()}/probes`), (v) => {
      probes.value = v.items
    })
  }

  async function loadAlerts(): Promise<void> {
    await guard(apiFetch<AlertList>('GET', withQuery('/api/v1/alerts', { device: id.value, state: 'all', limit: 10 })), (v) => {
      alerts.value = v.items
    })
  }

  async function loadInventory(): Promise<void> {
    await guard(apiFetch<Inventory>('GET', `${base()}/inventory`), (v) => {
      inventory.value = v
    })
  }

  // loadHistory asks for each chart group on its own (see HISTORY_GROUPS) and
  // shows what arrived. A too-many-series refusal stays inside its charts;
  // any other failure is rethrown once, after the rest is shown.
  async function loadHistory(): Promise<void> {
    const { from, to } = rangeWindow(range.value, Date.now())
    const token = ++historyToken
    const gen = generation
    const fresh = () => token === historyToken && gen === generation
    historyLoading.value = true
    try {
      const results = await Promise.allSettled(
        HISTORY_GROUPS.map((g) => apiFetch<MetricsResponse>('GET', withQuery(`${base()}/metrics`, { metric: [...g.metrics], from, to }))),
      )
      if (!fresh()) return
      const got: MetricsResponse[] = []
      const tooMany: string[] = []
      let failure: unknown = null
      results.forEach((r, i) => {
        if (r.status === 'fulfilled') got.push(r.value)
        else if (isTooManySeries(r.reason)) tooMany.push(...HISTORY_GROUPS[i]!.metrics)
        else failure ??= r.reason
      })
      if (got.length > 0 || failure === null) {
        history.value = {
          from: got.length > 0 ? Math.min(...got.map((v) => v.from)) : from,
          to: got.length > 0 ? Math.max(...got.map((v) => v.to)) : to,
          series: got.flatMap((v) => v.series),
        }
        historyTooMany.value = tooMany
      }
      if (failure !== null) throw failure
    } finally {
      if (fresh()) historyLoading.value = false
    }
  }

  async function loadProbeHistory(probeId: number): Promise<void> {
    const { from, to } = rangeWindow(range.value, Date.now())
    const epoch = probeEpoch
    await guard(
      apiFetch<ProbeHistory>('GET', withQuery(`/api/v1/probes/${probeId}/history`, { from, to })),
      (v) => {
        probeHistory.value = { ...probeHistory.value, [probeId]: v }
      },
      () => epoch === probeEpoch,
    )
  }

  async function setRange(r: RangeKey): Promise<void> {
    range.value = r
    probeEpoch++
    probeHistory.value = {}
    await loadHistory()
  }

  function onEvent(name: string, data: unknown): void {
    const d = detail.value
    if (!d) return
    if (name === 'metrics') {
      const ev = data as StreamMetrics
      detail.value = { device: { ...d.device, last_seen: ev.ts }, latest: applySamples(d.latest, ev) }
      if (range.value === '1h' && history.value) history.value = appendLive(history.value, ev, d.device.id, RANGE_MS['1h'], historyTooMany.value)
    } else if (name === 'probe') {
      const ev = data as StreamProbe
      probes.value = probes.value.map((p) => (p.id === ev.id ? { ...p, last_ok: ev.ok, last_checked_at: ev.checked_at } : p))
    } else if (name === 'device.status') {
      const ev = data as StreamDeviceStatus
      if (ev.id !== d.device.id) return
      const status = ev.online ? 'online' : ev.last_seen > 0 ? 'offline' : 'never'
      detail.value = { ...d, device: { ...d.device, online: ev.online, status, last_seen: ev.last_seen } }
    }
  }

  function close(): void {
    generation++
    historyToken++
    probeEpoch++
    historyLoading.value = false
    cancel?.()
    cancel = null
    id.value = null
    detail.value = null
    notFound.value = false
    probes.value = []
    alerts.value = []
    inventory.value = null
    history.value = null
    historyTooMany.value = []
    probeHistory.value = {}
  }

  async function open(deviceId: number): Promise<void> {
    close()
    id.value = deviceId
    cancel = openStream([`device:${deviceId}`, 'overview'], onEvent, {
      onPoll: (reason) => {
        void loadDetail().catch(() => {})
        void loadProbes().catch(() => {})
        // Live points would be joined straight across the gap, so after one
        // the history comes again (its token guard drops older answers).
        if (reason === 'resync') void loadHistory().catch(() => {})
      },
    })
    await Promise.all([loadDetail(), loadProbes(), loadAlerts(), loadInventory(), loadHistory()])
  }

  async function refreshInventory(): Promise<boolean> {
    const r = await apiFetch<Schemas['InventoryRefresh']>('POST', `${base()}/inventory/refresh`)
    return r.sent
  }

  async function upgradeAgent(): Promise<Schemas['DeviceUpgradeResponse']> {
    return apiFetch<Schemas['DeviceUpgradeResponse']>('POST', `${base()}/upgrade`, {})
  }

  async function saveProbe(input: ProbeInput, probeId?: number): Promise<Probe> {
    const gen = generation
    const saved = probeId
      ? await apiFetch<Probe>('PUT', `/api/v1/probes/${probeId}`, input)
      : await apiFetch<Probe>('POST', `${base()}/probes`, input)
    if (gen !== generation) return saved
    const others = probes.value.filter((p) => p.id !== saved.id)
    probes.value = [...others, saved].sort((a, b) => a.name.localeCompare(b.name))
    return saved
  }

  async function deleteProbe(probeId: number): Promise<void> {
    const gen = generation
    await apiFetch<void>('DELETE', `/api/v1/probes/${probeId}`)
    if (gen !== generation) return
    probes.value = probes.value.filter((p) => p.id !== probeId)
  }

  return {
    id, detail, notFound, probes, alerts, inventory, range, history, historyLoading, historyTooMany, probeHistory,
    open, close, loadDetail, loadProbes, loadAlerts, loadInventory, loadHistory, loadProbeHistory, setRange, onEvent,
    refreshInventory, upgradeAgent, saveProbe, deleteProbe,
  }
})
