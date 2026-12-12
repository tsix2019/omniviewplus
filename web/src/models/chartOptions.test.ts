import { describe, expect, it } from 'vitest'
import { formatDateTime } from '@/utils/format'
import { barChart, formatUnit, lineChart, ringChart, sparkChart, themeOption } from './chartOptions'

describe('formatUnit', () => {
  it('formats by unit', () => {
    expect(formatUnit(55.26, 'celsius')).toBe('55.3 °C')
    expect(formatUnit(1200, 'rpm')).toBe('1200 RPM')
    expect(formatUnit(250, 'percent')).toBe('250.0%')
    expect(formatUnit(2048, 'bytes')).toBe('2.0 KiB')
    expect(formatUnit(2048, 'bps')).toBe('2.0 KiB/s')
    expect(formatUnit(75.5, 'watt')).toBe('75.5 W')
    expect(formatUnit(3, 'days')).toBe('3.0 d')
    expect(formatUnit(3, 'none')).toBe('3')
    // Same text as the probe pages' ValueUnit 'ms'.
    expect(formatUnit(8.4, 'ms')).toBe('8 ms')
  })
})

describe('lineChart', () => {
  const series = [
    { name: 'cpu', points: [[1000, 1], [2000, 2]] as Array<[number, number]> },
    { name: 'gpu', points: [[1000, 5]] as Array<[number, number]> },
  ]
  it('builds one line per series on a time axis without a fixed maximum', () => {
    const { option } = lineChart(series, 'percent', 'Time')
    const s = option.series as Array<{ type: string; name: string; data: unknown }>
    expect(s.map((x) => x.name)).toEqual(['cpu', 'gpu'])
    expect(s[0]!.type).toBe('line')
    expect(s[0]!.data).toEqual([[1000, 1], [2000, 2]])
    expect((option.xAxis as { type: string }).type).toBe('time')
    expect((option.yAxis as { max?: number }).max).toBeUndefined()
  })
  it('builds a table with one row per timestamp and a dash for gaps', () => {
    const { table } = lineChart(series, 'percent', 'Time')
    expect(table.head).toEqual(['Time', 'cpu', 'gpu'])
    expect(table.rows).toHaveLength(2)
    expect(table.rows[0]!.slice(1)).toEqual(['1.0%', '5.0%'])
    expect(table.rows[1]!.slice(1)).toEqual(['2.0%', '—'])
  })
  it('writes the table times in the local time of the given locale', () => {
    const at = Date.UTC(2027, 0, 15, 12, 30)
    const { table } = lineChart([{ name: 'a', points: [[at, 1]] }], 'none', 'Time', 'en')
    expect(table.rows[0]![0]).toBe(formatDateTime(at, 'en'))
  })
  it('keeps the table short for long series', () => {
    const long = [{ name: 'a', points: Array.from({ length: 500 }, (_, i) => [i * 1000, i] as [number, number]) }]
    expect(lineChart(long, 'none', 'Time').table.rows.length).toBeLessThanOrEqual(24)
  })
})

describe('ringChart', () => {
  it('splits used and free and never goes negative', () => {
    const { option, table } = ringChart(150, 100, 'Used', 'Free', 'bytes')
    const data = (option.series as Array<{ data: Array<{ name: string; value: number }> }>)[0]!.data
    expect(data).toEqual([{ name: 'Used', value: 150 }, { name: 'Free', value: 0 }])
    expect(table.rows).toEqual([['Used', '150 B'], ['Free', '0 B']])
  })
})

describe('barChart', () => {
  it('builds a category axis and a table', () => {
    const { option, table } = barChart(['Jan', 'Feb'], [1024, 2048], 'bytes', 'Cycle', 'Used')
    expect((option.xAxis as { data: string[] }).data).toEqual(['Jan', 'Feb'])
    expect((option.series as Array<{ type: string; data: number[] }>)[0]).toMatchObject({ type: 'bar', data: [1024, 2048] })
    expect(table).toEqual({ head: ['Cycle', 'Used'], rows: [['Jan', '1.0 KiB'], ['Feb', '2.0 KiB']] })
  })
})

describe('sparkChart', () => {
  it('hides axes', () => {
    const option = sparkChart([[1, 1], [2, 2]])
    expect((option.xAxis as { show: boolean }).show).toBe(false)
    expect((option.yAxis as { show: boolean }).show).toBe(false)
  })
})

describe('themeOption', () => {
  const colors = { text: '#111', grid: '#eee', tooltipBg: '#fff', border: '#ccc', series: ['#a', '#b'] }

  it('adds the palette, text, grid lines and tooltip colours of the theme', () => {
    const { option } = lineChart([{ name: 'a', points: [[1, 1]] }], 'percent', 'Time')
    const themed = themeOption(option, colors, false)
    expect(themed.color).toEqual(['#a', '#b'])
    expect(themed.animation).toBe(true)
    expect(themed.textStyle).toEqual({ color: '#111' })
    expect(themed.tooltip).toMatchObject({ trigger: 'axis', backgroundColor: '#fff', borderColor: '#ccc', textStyle: { color: '#111' } })
    expect(themed.legend).toMatchObject({ type: 'scroll', textStyle: { color: '#111' }, pageTextStyle: { color: '#111' } })
    const y = themed.yAxis as { axisLabel: { color: string; formatter: unknown }; splitLine: { lineStyle: { color: string } } }
    expect(y.axisLabel.color).toBe('#111')
    expect(typeof y.axisLabel.formatter).toBe('function')
    expect(y.splitLine.lineStyle.color).toBe('#eee')
    expect((themed.xAxis as { axisLine: { lineStyle: { color: string } } }).axisLine.lineStyle.color).toBe('#eee')
  })

  it('keeps what the caller set and adds nothing it did not ask for', () => {
    const themed = themeOption({ animation: false, series: [] }, colors, true)
    expect(themed.animation).toBe(false)
    expect(themed.tooltip).toBeUndefined()
    expect(themed.legend).toBeUndefined()
    expect(themed.xAxis).toBeUndefined()
    expect(themeOption({ series: [] }, colors, true).animation).toBe(false)
    const spark = themeOption(sparkChart([[1, 1]]), colors, false)
    expect((spark.xAxis as { show: boolean }).show).toBe(false)
  })
})
