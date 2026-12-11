import { createPinia, setActivePinia } from 'pinia'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, apiFetch } from '@/api/client'
import { openStream } from '@/api/sse'
import type { Overview } from '@/api/types'
import { useOverviewStore } from './overview'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/api/sse', () => ({ openStream: vi.fn(() => vi.fn()) }))
const api = vi.mocked(apiFetch)
const stream = vi.mocked(openStream)

const data: Overview = {
  summary: { total: 1, online: 1, offline: 0, never_connected: 0, firing_alerts: 0, failing_probes: 0 },
  groups: [],
  devices: [
    {
      id: 7, name: 'nas', group: '', note: '', hostname: 'nas', os: 'linux', arch: 'amd64', platform: 'debian', agent_version: '0.1.0',
      last_ip: '10.0.0.2', last_seen: 1, online: true, status: 'online', cpu: 1, mem: 2, disk_max: 3, rx_bps: 4, tx_bps: 5, uptime: 6,
      probes_total: 0, probes_failing: 0, alerts_firing: 0,
    },
  ],
}

beforeEach(() => {
  setActivePinia(createPinia())
  localStorage.clear()
  api.mockReset()
  stream.mockClear()
  vi.useFakeTimers()
})

afterEach(() => vi.useRealTimers())

describe('overview store', () => {
  it('loads, streams and stops with the last user', async () => {
    api.mockResolvedValue(data)
    const store = useOverviewStore()
    await store.load()
    expect(api).toHaveBeenCalledWith('GET', '/api/v1/overview')
    store.startLive()
    store.startLive()
    expect(stream).toHaveBeenCalledTimes(1)
    expect(stream.mock.calls[0]![0]).toEqual(['overview', 'alerts'])
    const cancel = stream.mock.results[0]!.value as ReturnType<typeof vi.fn>
    store.stopLive()
    expect(cancel).not.toHaveBeenCalled()
    store.stopLive()
    expect(cancel).toHaveBeenCalledTimes(1)
  })

  it('updates devices from events and reloads on alerts or unknown devices', async () => {
    api.mockResolvedValue(data)
    const store = useOverviewStore()
    await store.load()
    store.onEvent('device.summary', { id: 7, cpu: 77, mem: 2, disk_max: 3, rx_bps: 4, tx_bps: 5 })
    expect(store.devices[0]!.cpu).toBe(77)
    api.mockClear()
    store.onEvent('alert.fired', { id: 1 })
    store.onEvent('device.status', { id: 99, online: true, last_seen: 5 })
    await vi.advanceTimersByTimeAsync(1000)
    expect(api).toHaveBeenCalledTimes(1)
  })

  it('filters, sorts and remembers the view', async () => {
    api.mockResolvedValue(data)
    const store = useOverviewStore()
    await store.load()
    store.filter.query = 'nope'
    expect(store.visible).toEqual([])
    store.clearFilter()
    expect(store.visible).toHaveLength(1)
    store.view = 'table'
    store.sort = { key: 'cpu', dir: 'desc' }
    await vi.advanceTimersByTimeAsync(0)
    expect(localStorage.getItem('ovp.overview.view')).toBe('table')
    expect(JSON.parse(localStorage.getItem('ovp.overview.sort')!)).toEqual({ key: 'cpu', dir: 'desc' })
    expect(store.deviceName(7)).toBe('nas')
    expect(store.deviceName(8)).toBe('#8')
  })

  it('keeps the first-load error until a load works, and lets only the latest load write', async () => {
    const store = useOverviewStore()
    api.mockRejectedValueOnce(new ApiError(0, 'network', 'down'))
    await expect(store.load()).rejects.toMatchObject({ code: 'network' })
    expect(store.data).toBeNull()
    expect(store.loadError).toMatchObject({ code: 'network' })

    let slow!: (v: Overview) => void
    api.mockReturnValueOnce(new Promise((r) => (slow = r)) as never)
    api.mockResolvedValueOnce(data)
    const first = store.load()
    await store.load()
    expect(store.loadError).toBeNull()
    expect(store.data).toEqual(data)
    slow({ ...data, groups: ['stale'] })
    await first
    expect(store.groups).toEqual([])
    expect(store.loading).toBe(false)
  })
})
