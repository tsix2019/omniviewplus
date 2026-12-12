import type { ChartColors } from '@/charts/options'
import { DASH, formatBytes, formatDateTime, formatNumber, formatPercent, formatRate, formatValue } from '@/utils/format'

export interface ChartTable {
  head: string[]
  rows: string[][]
}

export interface LineSeries {
  name: string
  points: Array<[number, number]>
}

export type Unit = 'percent' | 'bytes' | 'bps' | 'celsius' | 'rpm' | 'watt' | 'days' | 'ms' | 'none'

export interface ChartSpec {
  option: Record<string, unknown>
  table: ChartTable
}

const MAX_TABLE_ROWS = 24

export function formatUnit(v: number, unit: Unit): string {
  switch (unit) {
    case 'percent':
      return formatPercent(v)
    case 'bytes':
      return formatBytes(v)
    case 'bps':
      return formatRate(v)
    case 'celsius':
      return `${formatNumber(v, 1)} °C`
    case 'rpm':
      return `${formatNumber(v)} RPM`
    case 'watt':
      return `${formatNumber(v, 1)} W`
    case 'days':
      return `${formatNumber(v, 1)} d`
    case 'ms':
      // Same text as the probe pages' charts (ValueUnit 'ms').
      return formatValue('ms', v)
    default:
      return formatNumber(v, Number.isInteger(v) ? 0 : 2)
  }
}

// sample keeps at most max evenly spaced items, always including the last one.
function sample<T>(items: T[], max: number): T[] {
  if (items.length <= max) return items
  const out: T[] = []
  const step = (items.length - 1) / (max - 1)
  for (let i = 0; i < max; i++) out.push(items[Math.round(i * step)]!)
  return out
}

// lineChart draws one line per series over time. The y axis has no fixed
// maximum: container.cpu is a percentage that may exceed 100. The table
// shows the times in the viewer's local time, like the phase 1 charts.
export function lineChart(series: LineSeries[], unit: Unit, timeLabel: string, locale?: string): ChartSpec {
  const stamps = [...new Set(series.flatMap((s) => s.points.map((p) => p[0])))].sort((a, b) => a - b)
  const lookup = series.map((s) => new Map(s.points))
  const rows = sample(stamps, MAX_TABLE_ROWS).map((ts) => [
    formatDateTime(ts, locale),
    ...lookup.map((m) => (m.has(ts) ? formatUnit(m.get(ts) as number, unit) : DASH)),
  ])
  return {
    option: {
      tooltip: { trigger: 'axis', valueFormatter: (v: unknown) => formatUnit(Number(v), unit) },
      legend: { type: 'scroll', bottom: 0 },
      grid: { left: 56, right: 16, top: 16, bottom: 40 },
      xAxis: { type: 'time' },
      yAxis: { type: 'value', axisLabel: { formatter: (v: number) => formatUnit(v, unit) } },
      series: series.map((s) => ({ type: 'line', name: s.name, showSymbol: false, data: s.points })),
    },
    table: { head: [timeLabel, ...series.map((s) => s.name)], rows },
  }
}

export function ringChart(used: number, total: number, usedLabel: string, freeLabel: string, unit: Unit): ChartSpec {
  const free = Math.max(total - used, 0)
  return {
    option: {
      tooltip: { trigger: 'item', valueFormatter: (v: unknown) => formatUnit(Number(v), unit) },
      series: [
        {
          type: 'pie',
          radius: ['62%', '82%'],
          avoidLabelOverlap: false,
          label: { show: false },
          data: [
            { name: usedLabel, value: used },
            { name: freeLabel, value: free },
          ],
        },
      ],
    },
    table: { head: [], rows: [[usedLabel, formatUnit(used, unit)], [freeLabel, formatUnit(free, unit)]] },
  }
}

export function barChart(categories: string[], values: number[], unit: Unit, categoryLabel: string, valueLabel: string): ChartSpec {
  return {
    option: {
      tooltip: { trigger: 'axis', valueFormatter: (v: unknown) => formatUnit(Number(v), unit) },
      grid: { left: 64, right: 16, top: 16, bottom: 32 },
      xAxis: { type: 'category', data: categories },
      yAxis: { type: 'value', axisLabel: { formatter: (v: number) => formatUnit(v, unit) } },
      series: [{ type: 'bar', name: valueLabel, data: values }],
    },
    table: { head: [categoryLabel, valueLabel], rows: categories.map((c, i) => [c, formatUnit(values[i] ?? 0, unit)]) },
  }
}

// sparkChart is a bare line without axes, used inside stat widgets.
export function sparkChart(points: Array<[number, number]>): Record<string, unknown> {
  return {
    grid: { left: 0, right: 0, top: 2, bottom: 2 },
    xAxis: { type: 'time', show: false },
    yAxis: { type: 'value', show: false, scale: true },
    series: [{ type: 'line', showSymbol: false, data: points, areaStyle: { opacity: 0.15 } }],
  }
}

type Obj = Record<string, unknown>

function isObj(v: unknown): v is Obj {
  return typeof v === 'object' && v !== null && !Array.isArray(v)
}

function part(v: unknown): Obj {
  return isObj(v) ? v : {}
}

function themeAxis(axis: unknown, colors: ChartColors): unknown {
  if (Array.isArray(axis)) return axis.map((a) => themeAxis(a, colors))
  if (!isObj(axis)) return axis
  const line = part(axis.axisLine)
  const split = part(axis.splitLine)
  return {
    ...axis,
    axisLabel: { color: colors.text, ...part(axis.axisLabel) },
    axisLine: { ...line, lineStyle: { color: colors.grid, ...part(line.lineStyle) } },
    splitLine: { ...split, lineStyle: { color: colors.grid, ...part(split.lineStyle) } },
  }
}

// themeOption adds the phase 1 chart colours of the current theme (palette,
// text, grid lines, tooltip surface) and honours reduced motion, the way
// charts/options.ts does for the phase 1 line charts. Settings the caller
// made win over these defaults, and no component is added that the caller
// did not ask for.
export function themeOption(option: Obj, colors: ChartColors, reduceMotion: boolean): Obj {
  const out: Obj = { animation: !reduceMotion, color: colors.series, textStyle: { color: colors.text }, ...option }
  if (isObj(option.tooltip)) {
    const tooltip = option.tooltip
    out.tooltip = {
      backgroundColor: colors.tooltipBg,
      borderColor: colors.border,
      ...tooltip,
      textStyle: { color: colors.text, ...part(tooltip.textStyle) },
    }
  }
  if (isObj(option.legend)) {
    const legend = option.legend
    out.legend = {
      ...legend,
      textStyle: { color: colors.text, ...part(legend.textStyle) },
      pageTextStyle: { color: colors.text, ...part(legend.pageTextStyle) },
    }
  }
  if (option.xAxis !== undefined) out.xAxis = themeAxis(option.xAxis, colors)
  if (option.yAxis !== undefined) out.yAxis = themeAxis(option.yAxis, colors)
  return out
}
