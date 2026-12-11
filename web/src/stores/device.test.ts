import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, apiFetch } from '@/api/client'
import { openStream } from '@/api/sse'
import type { DeviceDetail, MetricsResponse } from '@/api/types'
import { useDeviceStore } from './device'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/api/sse', () => ({ openStream: vi.fn(() => vi.fn()) }))
const api = vi.mocked(apiFetch)
const stream = vi.mocked(openStream)
const NOW = 1_790_000_000_000

const detail: DeviceDetail = {
  device: {
    id: 4, name: 'nas', group: '', note: '', hostname: 'nas', os: 'linux', arch: 'amd64', platform: 'debian', kernel: '6.1', agent_version: '0.1.0',
    install_type: 'binary', unsupported: [], last_seen: NOW - 1000, last_ip: '10.0.0.2', created_at: 1, online: true, status: 'online',
  },
  latest: [{ metric: 'cpu.usage', label: '', ts: NOW - 1000, value: 3 }],
}
const history: MetricsResponse = { from: NOW - 3_600_000, to: NOW, series: [{ device_id: 4, metric: 'cpu.usage', label: '', points: [] }] }

function route(method: string, path: string): unknown {
  if (path === '/api/v1/devices/4') return detail
  if (path === '/api/v1/devices/4/probes') return { items: [{ id: 9, device_id: 4, name: 'p', kind: 'tcp', target: 'a:1', interval_sec: 60, timeout_sec: 10, expect: '', expect_status: 0, severity: 'warning', enabled: true, last_ok: null, last_checked_at: 0 }], next_cursor: null }
  if (path.startsWith('/api/v1/alerts?')) return { items: [], next_cursor: null }
  if (path === '/api/v1/devices/4/inventory') return { hardware: null, hardware_updated_at: null, netinfo: null, netinfo_updated_at: null }
  if (path.startsWith('/api/v1/devices/4/metrics?')) return history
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
    const metricsPath = paths.find((p) => p.includes('/metrics?'))!
    const q = new URL(metricsPath, 'http://x').searchParams
    expect(q.getAll('metric')).toHaveLength(12)
    expect(Number(q.get('from'))).toBe(NOW - 3_600_000)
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
    const q = new URL(api.mock.calls[0]![1], 'http://x').searchParams
    expect(Number(q.get('from'))).toBe(NOW - 7 * 86_400_000)
    store.onEvent('metrics', { ts: NOW + 1000, samples: [{ metric: 'cpu.usage', label: '', value: 1 }] })
    expect(store.history!.series[0]!.points).toEqual([])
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

  it('lets only the latest range request write history and clear the loading flag', async () => {
    const store = useDeviceStore()
    await store.open(4)
    const slow = deferred<MetricsResponse>()
    const fast = deferred<MetricsResponse>()
    api.mockReset()
    api.mockReturnValueOnce(slow.promise as never).mockReturnValueOnce(fast.promise as never)
    const a = store.setRange('7d')
    const b = store.setRange('1h')
    const marker = (n: number): MetricsResponse => ({ from: n, to: n, series: [] })
    fast.resolve(marker(2))
    await b
    expect(store.history).toEqual(marker(2))
    expect(store.historyLoading).toBe(false)
    slow.resolve(marker(1))
    await a
    expect(store.history).toEqual(marker(2))
    expect(store.historyLoading).toBe(false)
  })

  it('keeps loading true while only a superseded request has finished', async () => {
    const store = useDeviceStore()
    await store.open(4)
    const first = deferred<MetricsResponse>()
    const second = deferred<MetricsResponse>()
    api.mockReset()
    api.mockReturnValueOnce(first.promise as never).mockReturnValueOnce(second.promise as never)
    const a = store.setRange('7d')
    const b = store.setRange('30d')
    first.resolve({ from: 1, to: 1, series: [] })
    await a
    expect(store.historyLoading).toBe(true)
    second.resolve({ from: 2, to: 2, series: [] })
    await b
    expect(store.historyLoading).toBe(false)
  })

  it('drops a probe history that was requested before a range change', async () => {
    const store = useDeviceStore()
    await store.open(4)
    const old = deferred<unknown>()
    api.mockReset()
    api.mockReturnValueOnce(old.promise as never)
    const p = store.loadProbeHistory(9)
    api.mockResolvedValueOnce({ from: 0, to: 0, series: [] } as never)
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
    pending.resolve({ id: 20, device_id: 4, name: 'x', kind: 'tcp', target: 'a:1', interval_sec: 60, timeout_sec: 10, expect: '', expect_status: 0, severity: 'warning', enabled: true, last_ok: null, last_checked_at: 0 })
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
