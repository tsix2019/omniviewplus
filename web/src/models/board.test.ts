import { describe, expect, it } from 'vitest'
import type { MetricsResponse } from '@/api/types'
import { boardMetric, boardPath, boardQueryToRoute, boardSeries, parseBoardQuery, rankRows } from './board'

const resp: MetricsResponse = {
  from: 0,
  to: 10,
  next_cursor: null,
  series: [
    { device_id: 1, metric: 'disk.usage', label: '/', points: [{ ts: 1, avg: 10, max: 12 }, { ts: 2, avg: 30, max: 31 }] },
    { device_id: 2, metric: 'disk.usage', label: '/', points: [{ ts: 1, avg: 50, max: 60 }] },
    { device_id: 2, metric: 'disk.usage', label: '/data', points: [] },
  ],
}
const names: Record<number, string> = { 1: 'nas', 2: 'vps' }
const name = (id: number) => names[id] ?? `#${id}`

describe('board', () => {
  it('builds the request path', () => {
    const cpu = boardMetric('cpu.usage')
    expect(boardPath(cpu, [], '1h', 3_600_000)).toBe('/api/v1/metrics?metric=cpu.usage&label=&from=0&to=3600000')
    expect(boardPath(boardMetric('disk.usage'), [1, 2], '1h', 3_600_000)).toBe('/api/v1/metrics?metric=disk.usage&device=1&device=2&from=0&to=3600000')
    expect(boardMetric('nope').metric).toBe('cpu.usage')
  })

  it('names series by device and label', () => {
    expect(boardSeries(resp, name).map((s) => s.name)).toEqual(['nas · /', 'vps · /', 'vps · /data'])
  })

  it('ranks by the latest value', () => {
    const rows = rankRows(resp, name)
    expect(rows.map((r) => [r.name, r.label, r.latest, r.avg, r.max])).toEqual([
      ['vps', '/', 50, 50, 60],
      ['nas', '/', 30, 20, 31],
      ['vps', '/data', null, null, null],
    ])
  })

  it('round-trips the query string', () => {
    const q = parseBoardQuery({ metric: 'net.rx_bps', range: '7d', devices: '3,1,x' })
    expect(q).toEqual({ metric: 'net.rx_bps', range: '7d', devices: [3, 1] })
    expect(boardQueryToRoute(q)).toEqual({ metric: 'net.rx_bps', range: '7d', devices: '3,1' })
    expect(parseBoardQuery({ range: 'forever' })).toEqual({ metric: 'cpu.usage', range: '1h', devices: [] })
    expect(boardQueryToRoute({ metric: 'cpu.usage', range: '1h', devices: [] })).toEqual({ metric: 'cpu.usage', range: '1h' })
  })
})
