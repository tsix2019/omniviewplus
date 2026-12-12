import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { fetchDeviceHistory, labelsOf, toLineSeries, valueOf, valuesByLabel } from './metricHistory'

const latest = [
  { metric: 'temp.celsius', label: 'nvme', ts: 1, value: 40 },
  { metric: 'temp.celsius', label: 'cpu', ts: 1, value: 55 },
  { metric: 'gpu.usage', label: '0:RTX', ts: 1, value: 9 },
]

describe('metricHistory', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
  })

  it('requests a window ending now', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ from: 0, to: 0, series: [] })
    await fetchDeviceHistory(7, 'temp.celsius', '1h', undefined, 10_000_000)
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/devices/7/metrics?metric=temp.celsius&from=6400000&to=10000000')
    await fetchDeviceHistory(7, 'container.cpu', '1h', 'web', 10_000_000)
    expect(vi.mocked(apiFetch).mock.calls[1][1]).toContain('label=web')
  })

  it('turns the response into line series', () => {
    const res = { from: 0, to: 1, series: [{ device_id: 7, metric: 'm', label: 'a', points: [{ ts: 5, avg: 1, max: 3 }] }], next_cursor: null }
    expect(toLineSeries(res, 'avg', (s) => s.label)).toEqual([{ name: 'a', points: [[5, 1]] }])
    expect(toLineSeries(res, 'max', (s) => `x-${s.label}`)).toEqual([{ name: 'x-a', points: [[5, 3]] }])
  })

  it('reads latest values by label', () => {
    expect(valuesByLabel(latest, 'temp.celsius')).toEqual([{ label: 'cpu', value: 55 }, { label: 'nvme', value: 40 }])
    expect(valueOf(latest, 'gpu.usage', '0:RTX')).toBe(9)
    expect(valueOf(latest, 'gpu.usage', '1:X')).toBeUndefined()
    expect(labelsOf(latest, 'temp.')).toEqual(['cpu', 'nvme'])
  })
})
