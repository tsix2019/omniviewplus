import { describe, expect, it } from 'vitest'
import type { MetricsResponse } from '@/api/types'
import { appendLive, applySamples, buildHistoryCharts, HISTORY_GROUPS, HISTORY_METRICS, latestLabels, latestValue, rangeWindow } from './metrics'

const resp: MetricsResponse = {
  from: 0,
  to: 3000,
  next_cursor: null,
  series: [
    { device_id: 1, metric: 'cpu.usage', label: '', points: [{ ts: 1000, avg: 10, max: 12 }] },
    { device_id: 1, metric: 'cpu.core.usage', label: '10', points: [{ ts: 1000, avg: 1, max: 1 }] },
    { device_id: 1, metric: 'cpu.core.usage', label: '2', points: [{ ts: 1000, avg: 2, max: 2 }] },
    { device_id: 1, metric: 'net.rx_bps', label: '', points: [{ ts: 1000, avg: 100, max: 100 }] },
    { device_id: 1, metric: 'net.rx_bps', label: 'eth0', points: [{ ts: 1000, avg: 60, max: 60 }] },
    { device_id: 1, metric: 'net.tx_bps', label: 'eth0', points: [{ ts: 1000, avg: 40, max: 40 }] },
    { device_id: 1, metric: 'diskio.read_bps', label: 'sda', points: [{ ts: 1000, avg: 5, max: 5 }] },
    { device_id: 1, metric: 'disk.usage', label: '/', points: [{ ts: 1000, avg: 50, max: 50 }] },
  ],
}
const name = (m: string, l: string) => (l ? `${m}:${l}` : m)

describe('ranges and latest values', () => {
  it('computes windows', () => {
    expect(rangeWindow('6h', 10 * 3_600_000)).toEqual({ from: 4 * 3_600_000, to: 10 * 3_600_000 })
  })

  it('reads and updates latest values', () => {
    const latest = [
      { metric: 'cpu.usage', label: '', ts: 1, value: 5 },
      { metric: 'disk.usage', label: '/data', ts: 1, value: 1 },
      { metric: 'disk.usage', label: '/', ts: 1, value: 2 },
    ]
    expect(latestValue(latest, 'cpu.usage')).toBe(5)
    expect(latestValue(latest, 'mem.usage')).toBeNull()
    expect(latestLabels(latest, 'disk.usage')).toEqual(['/', '/data'])
    const next = applySamples(latest, { ts: 9, samples: [{ metric: 'cpu.usage', label: '', value: 7 }, { metric: 'mem.usage', label: '', value: 3 }] })
    expect(latestValue(next, 'cpu.usage')).toBe(7)
    expect(latestValue(next, 'mem.usage')).toBe(3)
    expect(next.find((v) => v.metric === 'cpu.usage')!.ts).toBe(9)
    expect(latest[0]!.value).toBe(5)
  })
})

describe('appendLive', () => {
  it('appends samples, adds new series and trims old points', () => {
    const next = appendLive(resp, { ts: 5000, samples: [{ metric: 'cpu.usage', label: '', value: 20 }, { metric: 'net.rx_bps', label: 'wlan0', value: 1 }, { metric: 'uptime', label: '', value: 9 }] }, 1, 3500)
    const cpu = next.series.find((s) => s.metric === 'cpu.usage')!
    expect(cpu.points).toEqual([{ ts: 1000, avg: 10, max: 12 }, { ts: 5000, avg: 20, max: 20 }].filter((p) => p.ts >= 1500))
    expect(next.series.some((s) => s.metric === 'net.rx_bps' && s.label === 'wlan0')).toBe(true)
    expect(next.series.some((s) => s.metric === 'uptime')).toBe(false)
    expect(next.to).toBe(5000)
  })

  it('skips a sample that is not newer than the last point', () => {
    const last = resp.series.find((s) => s.metric === 'cpu.usage')!.points.at(-1)!
    const next = appendLive(resp, { ts: last.ts, samples: [{ metric: 'cpu.usage', label: '', value: 99 }] }, 1, 1_000_000)
    expect(next.series.find((s) => s.metric === 'cpu.usage')!.points.at(-1)).toEqual(last)
    const older = appendLive(resp, { ts: last.ts - 1, samples: [{ metric: 'cpu.usage', label: '', value: 99 }] }, 1, 1_000_000)
    expect(older.series.find((s) => s.metric === 'cpu.usage')!.points).toEqual(resp.series.find((s) => s.metric === 'cpu.usage')!.points)
  })
})

describe('appendLive with refused groups', () => {
  it('leaves out metrics whose history the hub refused as too many series', () => {
    const base = { from: 0, to: 0, series: [], next_cursor: null }
    const ev = { ts: 10, samples: [{ metric: 'cpu.core.usage', label: '0', value: 5 }, { metric: 'cpu.usage', label: '', value: 7 }] }
    const next = appendLive(base, ev, 1, 1_000_000, ['cpu.core.usage'])
    expect(next.series.map((s) => s.metric)).toEqual(['cpu.usage'])
  })
})

describe('buildHistoryCharts', () => {
  it('builds fixed and per-label charts and marks unsupported ones', () => {
    const charts = buildHistoryCharts(resp, ['load.1', 'diskio.busy'], name)
    const ids = charts.map((c) => c.id)
    expect(ids).toEqual(['cpu', 'mem', 'load', 'net', 'cores', 'disk', 'nic:eth0', 'io:sda', 'busy'])
    expect(charts.find((c) => c.id === 'load')!.unsupported).toBe(true)
    expect(charts.find((c) => c.id === 'busy')!.unsupported).toBe(true)
    expect(charts.find((c) => c.id === 'cores')!.series.map((s) => s.name)).toEqual(['cpu.core.usage:2', 'cpu.core.usage:10'])
    expect(charts.find((c) => c.id === 'nic:eth0')!.series.map((s) => s.name)).toEqual(['net.rx_bps:eth0', 'net.tx_bps:eth0'])
    expect(charts.find((c) => c.id === 'nic:eth0')!.title).toEqual({ key: 'device.chart.nic', params: { name: 'eth0' } })
    expect(charts.find((c) => c.id === 'net')!.series).toHaveLength(1)
    expect(charts.find((c) => c.id === 'cpu')!.series[0]!.points).toEqual([[1000, 10]])
  })

  it('marks the charts of a group the hub refused for too many series', () => {
    const kept = resp.series.filter((s) => !s.metric.startsWith('diskio.') && s.metric !== 'cpu.core.usage')
    const charts = buildHistoryCharts({ ...resp, series: kept }, [], name, ['cpu.core.usage', 'diskio.read_bps', 'diskio.write_bps', 'diskio.busy'])
    const flagged = charts.filter((c) => c.tooMany).map((c) => c.id)
    // Per-disk charts cannot be listed without their series, so one stands in for them.
    expect(flagged).toEqual(['cores', 'io', 'busy'])
    expect(charts.find((c) => c.id === 'io')!.title).toEqual({ key: 'device.chart.diskIoAll' })
    expect(charts.find((c) => c.id === 'cpu')!.tooMany).toBe(false)
  })
})

describe('HISTORY_GROUPS', () => {
  it('splits the device history into one request per chart group, covering every metric once', () => {
    expect(HISTORY_GROUPS.map((g) => g.id)).toEqual(['system', 'cores', 'net', 'disk', 'diskio', 'busy'])
    expect(HISTORY_GROUPS.find((g) => g.id === 'cores')!.metrics).toEqual(['cpu.core.usage'])
    const all = HISTORY_GROUPS.flatMap((g) => g.metrics)
    expect(new Set(all).size).toBe(all.length)
    expect([...all].sort()).toEqual([...HISTORY_METRICS].sort())
    expect(HISTORY_METRICS).toHaveLength(12)
  })
})
