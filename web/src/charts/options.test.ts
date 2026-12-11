import { describe, expect, it } from 'vitest'
import { buildLineOption, chartSummary, chartTable, type ChartColors, type ChartSeries } from './options'

const colors: ChartColors = { text: '#111', grid: '#eee', tooltipBg: '#fff', border: '#ccc', series: ['#a', '#b'] }
const series: ChartSeries[] = [
  { name: 'rx', points: [[1000, 1], [2000, 3], [3000, null]] },
  { name: 'tx', points: [[2000, 10], [3000, 20]] },
]

describe('buildLineOption', () => {
  it('builds time-series lines with the theme colours', () => {
    const opt = buildLineOption(series, 'bps', colors, { locale: 'en' }) as Record<string, unknown>
    const s = opt.series as Array<{ type: string; name: string; data: unknown[]; showSymbol: boolean }>
    expect(s.map((x) => [x.type, x.name, x.data.length, x.showSymbol])).toEqual([
      ['line', 'rx', 3, false],
      ['line', 'tx', 2, false],
    ])
    expect(opt.color).toEqual(['#a', '#b'])
    expect(opt.animation).toBe(false)
    expect((opt.legend as { show: boolean }).show).toBe(true)
    expect((opt.yAxis as { max?: number }).max).toBeUndefined()
  })

  it('pins the axis for percentages and hides a single legend', () => {
    const opt = buildLineOption([series[0]!], 'percent', colors, { locale: 'en', yMax: 100 }) as Record<string, unknown>
    expect((opt.yAxis as { max?: number }).max).toBe(100)
    expect((opt.legend as { show: boolean }).show).toBe(false)
  })
})

describe('chartTable and chartSummary', () => {
  it('merges series by time', () => {
    const t = chartTable(series, 'number', 'en')
    expect(t.headers).toEqual(['', 'rx', 'tx'])
    expect(t.rows).toHaveLength(3)
    expect(t.rows[0]!.slice(1)).toEqual(['1.00', '—'])
    expect(t.rows[1]!.slice(1)).toEqual(['3.00', '10.00'])
  })

  it('samples long tables evenly', () => {
    const long: ChartSeries[] = [{ name: 'a', points: Array.from({ length: 1000 }, (_, i) => [i * 1000 + 1, i] as [number, number]) }]
    const t = chartTable(long, 'number', 'en', 100)
    expect(t.rows).toHaveLength(100)
    expect(t.rows.at(-1)![1]).toBe('999.00')
  })

  it('summarises latest and max values', () => {
    expect(chartSummary('Network', series, 'number', { latest: 'latest', max: 'max' })).toBe('Network. rx: latest 3.00, max 3.00. tx: latest 20.00, max 20.00.')
  })
})
