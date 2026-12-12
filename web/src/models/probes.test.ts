import { describe, expect, it } from 'vitest'
import { availability, probeSeries } from './probes'

describe('probe history', () => {
  it('turns history into chart series', () => {
    const h = { probe_id: 3, from: 0, to: 1, resolution: '1h' as const, points: [
      { ts: 1, ok_count: 3, total: 4, latency_ms: 20, detail: '' },
      { ts: 2, ok_count: 0, total: 0, latency_ms: 0, detail: '' },
    ] }
    const s = probeSeries(h, { latency: 'Latency', success: 'Success' })
    expect(s.latency[0]!.points).toEqual([[1, 20], [2, null]])
    expect(s.success[0]!.points).toEqual([[1, 75], [2, null]])
    expect(availability(h)).toBe(75)
  })
})
