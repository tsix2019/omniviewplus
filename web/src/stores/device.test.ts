import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, apiFetch } from '@/api/client'
import { openStream } from '@/api/sse'
import type { DeviceDetail, MetricsResponse } from '@/api/types'
import { HISTORY_GROUPS } from '@/models/metrics'
import { useDeviceStore } from './device'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/api/sse', () => ({ openStream: vi.fn(() => vi.fn()) }))
const api = vi.mocked(apiFetch)
const stream = vi.mocked(openStream)
const NOW = 1_790_000_000_000

const detail: DeviceDetail = {
  device: {
    id: 4, name: 'nas', group: '', note: '', hostname: 'nas', os: 'linux', arch: 'amd64', platform: 'debian', kernel: '6.1', agent_version: '0.1.0',
    install_type: 'binary', unsupported: [], last_seen: NOW - 1000, last_ip: '10.0.0.2', created_at: 1, online: true, status: 'online', capabilities: [],
  },
  latest: [{ metric: 'cpu.usage', label: '', ts: NOW - 1000, value: 3 }],
}
const history: MetricsResponse = { from: NOW - 3_600_000, to: NOW, series: [{ device_id: 4, metric: 'cpu.usage', label: '', points: [] }] }
// metricsReply answers one group request with the history series it asked for.
function metricsReply(path: string): MetricsResponse {
  const asked = new URL(path, 'http://x').searchParams.getAll('metric')
  return { ...history, series: history.series.filter((s) => asked.includes(s.metric)) }
}

function route(method: string, path: string): unknown {
  if (path === '/api/v1/devices/4') return detail
  if (path === '/api/v1/devices/4/probes') return { items: [{ id: 9, device_id: 4, name: 'p', kind: 'tcp', target: 'a:1', interval_sec: 60, timeout_sec: 10, expect: '', expect_status: 0, severity: 'warning', enabled: true, last_ok: null, last_checked_at: 0, runner: 'agent', params: {}, last_value: null, agent_supported: true, created_at: 0 }], next_cursor: null }
  if (path.startsWith('/api/v1/alerts?')) return { items: [], next_cursor: null }
  if (path === '/api/v1/devices/4/inventory') return { hardware: null, hardware_updated_at: null, netinfo: null, netinfo_updated_at: null }
  if (path.startsWith('/api/v1/devices/4/metrics?')) return metricsReply(path)
  throw new Error(`unexpected ${method} ${path}`)
}

beforeEach(() => {
  setActivePinia(createPinia())
  vi.useFakeTimers()
  vi.setSystemTime(NOW)
  api.mockReset()
  api.mockImplementation(async (method, path) => route(method, path) as never)
  stream.mockClear()
})

afterEach(() => vi.useRealTimers())

describe('device store', () => {
  it('opens a device: loads everything and subscribes to its topic', async () => {
    const store = useDeviceStore()
    await store.open(4)
    const paths = api.mock.calls.map((c) => c[1])
    expect(paths).toContain('/api/v1/alerts?device=4&state=all&limit=10')
    // One history request per chart group keeps each under the hub's 300-series cap.
    const metricPaths = paths.filter((p) => p.includes('/metrics?'))
    expect(metricPaths).toHaveLength(HISTORY_GROUPS.length)
    const asked = metricPaths.map((p) => new URL(p, 'http://x').searchParams)
    expect(asked.map((q) => q.getAll('metric'))).toEqual(HISTORY_GROUPS.map((g) => [...g.metrics]))
    for (const q of asked) expect(Number(q.get('from'))).toBe(NOW - 3_600_000)
    expect(store.probes).toHaveLength(1)
    expect(stream.mock.calls[0]![0]).toEqual(['device:4', 'overview'])
  })

  it('applies live metrics, probe results and status changes', async () => {
    const store = useDeviceStore()
    await store.open(4)
    store.onEvent('metrics', { ts: NOW + 1000, samples: [{ metric: 'cpu.usage', label: '', value: 42 }] })
    expect(store.detail!.latest[0]!.value).toBe(42)
    expect(store.history!.series[0]!.points).toEqual([{ ts: NOW + 1000, avg: 42, max: 42 }])
    store.onEvent('probe', { id: 9, ok: false, latency_ms: 12, checked_at: NOW })
    expect(store.probes[0]).toMatchObject({ last_ok: false, last_checked_at: NOW })
    store.onEvent('device.status', { id: 5, online: false, last_seen: 1 })
    expect(store.detail!.device.online).toBe(true)
    store.onEvent('device.status', { id: 4, online: false, last_seen: NOW })
    expect(store.detail!.device).toMatchObject({ online: false, status: 'offline' })
  })

  it('reloads history for a new range and ignores live points outside 1h', async () => {
    const store = useDeviceStore()
    await store.open(4)
    api.mockClear()
    await store.setRange('7d')
    expect(api).toHaveBeenCalledTimes(HISTORY_GROUPS.length)
    for (const c of api.mock.calls) expect(Number(new URL(c[1], 'http://x').searchParams.get('from'))).toBe(NOW - 7 * 86_400_000)
    store.onEvent('metrics', { ts: NOW + 1000, samples: [{ metric: 'cpu.usage', label: '', value: 1 }] })
    expect(store.history!.series[0]!.points).toEqual([])
  })

  it('reloads history once after a stream gap, but not on every poll while down', async () => {
    const store = useDeviceStore()
    await store.open(4)
    const onPoll = stream.mock.calls[0]![2]!.onPoll!
    const historyCalls = () => api.mock.calls.filter((c) => c[1].includes('/metrics?')).length
    api.mockClear()
    onPoll('poll')
    await vi.advanceTimersByTimeAsync(0)
    expect(historyCalls()).toBe(0)
    expect(api.mock.calls.map((c) => c[1])).toEqual(['/api/v1/devices/4', '/api/v1/devices/4/probes'])

    // Back after a pause or an outage: live points would otherwise be joined
    // across the gap, so the history is fetched again.
    api.mockClear()
    vi.setSystemTime(NOW + 600_000)
    onPoll('resync')
    await vi.advanceTimersByTimeAsync(0)
    expect(historyCalls()).toBe(HISTORY_GROUPS.length)
    const from = new URL(api.mock.calls.find((c) => c[1].includes('/metrics?'))![1], 'http://x').searchParams.get('from')
    expect(Number(from)).toBe(NOW + 600_000 - 3_600_000)
  })

  it('does not draw live points for a group the hub refused as too many series', async () => {
    const store = useDeviceStore()
    api.mockImplementation(async (method, path) => {
      if (path.includes('metric=cpu.core.usage')) throw new ApiError(400, 'bad_request', 'too many series (412 > 300)')
      return route(method, path) as never
    })
    await store.open(4)
    store.onEvent('metrics', { ts: NOW + 1000, samples: [{ metric: 'cpu.core.usage', label: '0', value: 9 }, { metric: 'cpu.usage', label: '', value: 3 }] })
    expect(store.history!.series.map((s) => s.metric)).toEqual(['cpu.usage'])
    // The live value cards still get the sample.
    expect(store.detail!.latest.some((v) => v.metric === 'cpu.core.usage')).toBe(true)
  })

  it('closes the stream', async () => {
    const store = useDeviceStore()
    await store.open(4)
    const cancel = stream.mock.results[0]!.value as ReturnType<typeof vi.fn>
    store.close()
    expect(cancel).toHaveBeenCalled()
    expect(store.detail).toBeNull()
  })

  function deferred<T>() {
    let resolve!: (v: T) => void
    let reject!: (e: unknown) => void
    const promise = new Promise<T>((res, rej) => {
      resolve = res
      reject = rej
    })
    return { promise, resolve, reject }
  }

  // byRange answers every history request of a range with that range's promise.
  function byRange(answers: Record<string, Promise<MetricsResponse>>) {
    api.mockReset()
    api.mockImplementation(async (_m, path) => {
      const from = Number(new URL(path, 'http://x').searchParams.get('from'))
      const days = Math.round((NOW - from) / 86_400_000)
      const key = days >= 1 ? `${days}d` : '1h'
      return (await answers[key]!) as never
    })
  }
  const marker = (n: number): MetricsResponse => ({ from: n, to: n, series: [{ device_id: 4, metric: 'cpu.usage', label: String(n), points: [] }] })

  it('lets only the latest range request write history and clear the loading flag', async () => {
    const store = useDeviceStore()
    await store.open(4)
    const slow = deferred<MetricsResponse>()
    const fast = deferred<MetricsResponse>()
    byRange({ '7d': slow.promise, '1h': fast.promise })
    const a = store.setRange('7d')
    const b = store.setRange('1h')
    fast.resolve(marker(2))
    await b
    expect(store.history!.series.map((s) => s.label)).toEqual(HISTORY_GROUPS.map(() => '2'))
    expect(store.historyLoading).toBe(false)
    slow.resolve(marker(1))
    await a
    expect(store.history!.series.every((s) => s.label === '2')).toBe(true)
    expect(store.historyLoading).toBe(false)
  })

  it('keeps loading true while only a superseded request has finished', async () => {
    const store = useDeviceStore()
    await store.open(4)
    const first = deferred<MetricsResponse>()
    const second = deferred<MetricsResponse>()
    byRange({ '7d': first.promise, '30d': second.promise })
    const a = store.setRange('7d')
    const b = store.setRange('30d')
    first.resolve(marker(1))
    await a
    expect(store.historyLoading).toBe(true)
    second.resolve(marker(2))
    await b
    expect(store.historyLoading).toBe(false)
  })

  it('shows a too-many-series refusal in the affected group only and keeps the other charts', async () => {
    const store = useDeviceStore()
    await store.open(4)
    api.mockImplementation(async (method, path) => {
      if (path.includes('metric=cpu.core.usage')) throw new ApiError(400, 'bad_request', 'too many series (412 > 300)')
      return route(method, path) as never
    })
    await expect(store.loadHistory()).resolves.toBeUndefined()
    expect(store.historyTooMany).toEqual(['cpu.core.usage'])
    expect(store.history!.series.map((s) => s.metric)).toEqual(['cpu.usage'])

    api.mockImplementation(async (method, path) => {
      if (path.includes('metric=net.rx_bps')) throw new ApiError(0, 'network', 'down')
      return route(method, path) as never
    })
    await expect(store.loadHistory()).rejects.toMatchObject({ code: 'network' })
    expect(store.historyTooMany).toEqual([])
    expect(store.history!.series.map((s) => s.metric)).toEqual(['cpu.usage'])
    expect(store.historyLoading).toBe(false)
  })

  it('drops a probe history that was requested before a range change', async () => {
    const store = useDeviceStore()
    await store.open(4)
    const old = deferred<unknown>()
    api.mockReset()
    api.mockReturnValueOnce(old.promise as never)
    const p = store.loadProbeHistory(9)
    api.mockResolvedValue({ from: 0, to: 0, series: [] } as never)
    await store.setRange('7d')
    old.resolve({ probe_id: 9, points: [{ ts: 1 }] })
    await p
    expect(store.probeHistory).toEqual({})
  })

  it('ignores a stale 404 after switching devices', async () => {
    const store = useDeviceStore()
    const slow404 = deferred<unknown>()
    api.mockImplementation(async (method, path) => {
      if (path === '/api/v1/devices/7') return slow404.promise as never
      if (path.startsWith('/api/v1/devices/7/') || path.includes('device=7')) return { items: [], next_cursor: null } as never
      return route(method, path) as never
    })
    const a = store.open(7).catch(() => {})
    await store.open(4)
    slow404.reject(new ApiError(404, 'not_found', 'nope'))
    await a
    expect(store.notFound).toBe(false)
    expect(store.detail?.device.id).toBe(4)
  })

  it('does not touch probes when the device changed during save or delete', async () => {
    const store = useDeviceStore()
    await store.open(4)
    const pending = deferred<unknown>()
    api.mockReset()
    api.mockReturnValueOnce(pending.promise as never)
    const save = store.saveProbe({ name: 'x', kind: 'tcp', target: 'a:1', interval_sec: 60, timeout_sec: 10, expect: '', expect_status: 0, severity: 'warning', enabled: true })
    store.close()
    pending.resolve({ id: 20, device_id: 4, name: 'x', kind: 'tcp', target: 'a:1', interval_sec: 60, timeout_sec: 10, expect: '', expect_status: 0, severity: 'warning', enabled: true, last_ok: null, last_checked_at: 0, runner: 'agent', params: {}, last_value: null, agent_supported: true, created_at: 0 })
    await save
    expect(store.probes).toEqual([])

    api.mockImplementation(async (method, path) => route(method, path) as never)
    await store.open(4)
    const del = deferred<unknown>()
    api.mockReset()
    api.mockReturnValueOnce(del.promise as never)
    const removal = store.deleteProbe(9)
    store.close()
    store.probes = [{ id: 9 } as never]
    del.resolve(undefined)
    await removal
    expect(store.probes).toHaveLength(1)
  })
})
