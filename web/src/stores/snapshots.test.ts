import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { ApiError, apiFetch } from '@/api/client'
import { useSnapshotStore } from './snapshots'

const containers = { total: 1, truncated: false, containers: [] }

describe('snapshot store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.mocked(apiFetch).mockReset()
  })

  it('loads a snapshot', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ kind: 'containers', updated_at: 50, data: containers })
    const store = useSnapshotStore()
    await store.load(7, 'containers')
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/devices/7/snapshots/containers')
    expect(store.get(7, 'containers')).toEqual({ status: 'ready', updatedAt: 50, data: containers })
  })

  it('marks a snapshot the agent never sent as missing', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(404, 'snapshot_not_found', 'none'))
    const store = useSnapshotStore()
    await store.load(7, 'smart')
    expect(store.get(7, 'smart')).toEqual({ status: 'missing', updatedAt: 0, data: null })
  })

  it('keeps the previous data when a reload fails', async () => {
    const store = useSnapshotStore()
    vi.mocked(apiFetch).mockResolvedValueOnce({ kind: 'containers', updated_at: 50, data: containers })
    await store.load(7, 'containers')
    vi.mocked(apiFetch).mockRejectedValueOnce(new Error('offline'))
    await store.load(7, 'containers')
    expect(store.get(7, 'containers')).toEqual({ status: 'error', updatedAt: 50, data: containers })
  })

  it('reloads on a newer snapshot event and ignores stale or malformed ones', async () => {
    const store = useSnapshotStore()
    vi.mocked(apiFetch).mockResolvedValue({ kind: 'containers', updated_at: 50, data: containers })
    await store.load(7, 'containers')
    await store.onEvent(7, { kind: 'containers', updated_at: 50 })
    await store.onEvent(7, { kind: 'bogus', updated_at: 99 })
    await store.onEvent(7, null)
    expect(apiFetch).toHaveBeenCalledTimes(1)
    await store.onEvent(7, { kind: 'containers', updated_at: 60 })
    expect(apiFetch).toHaveBeenCalledTimes(2)
  })

  it('ignores events for kinds that were never loaded', async () => {
    const store = useSnapshotStore()
    await store.onEvent(7, { kind: 'services', updated_at: 60 })
    expect(apiFetch).not.toHaveBeenCalled()
    expect(store.get(7, 'services')).toBeUndefined()
  })

  it('keeps the newest answer when loads overlap', async () => {
    const store = useSnapshotStore()
    let answerOld: (v: unknown) => void = () => {}
    let failOld: (e: unknown) => void = () => {}
    vi.mocked(apiFetch)
      .mockImplementationOnce(() => new Promise((resolve) => (answerOld = resolve)))
      .mockResolvedValueOnce({ kind: 'containers', updated_at: 60, data: containers })
      .mockImplementationOnce(() => new Promise((_, reject) => (failOld = reject)))
      .mockResolvedValueOnce({ kind: 'containers', updated_at: 70, data: containers })
    const first = store.load(7, 'containers')
    await store.load(7, 'containers')
    answerOld({ kind: 'containers', updated_at: 50, data: { total: 0, truncated: false, containers: [] } })
    await first
    expect(store.get(7, 'containers')).toEqual({ status: 'ready', updatedAt: 60, data: containers })

    const third = store.load(7, 'containers')
    await store.load(7, 'containers')
    failOld(new Error('offline'))
    await third
    expect(store.get(7, 'containers')).toEqual({ status: 'ready', updatedAt: 70, data: containers })
  })

  it('forgets every kind of one device, and drops answers of loads started before', async () => {
    const store = useSnapshotStore()
    vi.mocked(apiFetch).mockResolvedValue({ kind: 'containers', updated_at: 50, data: containers })
    await store.load(7, 'containers')
    await store.load(7, 'services')
    await store.load(8, 'containers')
    let answerOld: (v: unknown) => void = () => {}
    vi.mocked(apiFetch).mockImplementationOnce(() => new Promise((resolve) => (answerOld = resolve)))
    const inFlight = store.load(7, 'smart')

    store.clear(7)
    expect(store.get(7, 'containers')).toBeUndefined()
    expect(store.get(7, 'services')).toBeUndefined()
    expect(store.get(7, 'smart')).toBeUndefined()
    expect(store.get(8, 'containers')).toEqual({ status: 'ready', updatedAt: 50, data: containers })
    // Events no longer reload what was cleared.
    vi.mocked(apiFetch).mockClear()
    await store.onEvent(7, { kind: 'containers', updated_at: 60 })
    expect(apiFetch).not.toHaveBeenCalled()

    // The user comes back and a new load starts before the old one answers:
    // the old answer must not win.
    vi.mocked(apiFetch).mockResolvedValueOnce({ kind: 'smart', updated_at: 90, data: { disks: [] } })
    await store.load(7, 'smart')
    answerOld({ kind: 'smart', updated_at: 10, data: { disks: [] } })
    await inFlight
    expect(store.get(7, 'smart')).toEqual({ status: 'ready', updatedAt: 90, data: { disks: [] } })
  })
})
