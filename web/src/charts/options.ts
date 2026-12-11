import { DASH, formatClock, formatDateTime, formatValue, type ValueUnit } from '@/utils/format'
import type { ChartOption } from './echarts'

export interface ChartSeries {
  name: string
  points: Array<[number, number | null]>
}

export interface ChartColors {
  text: string
  grid: string
  tooltipBg: string
  border: string
  series: string[]
}

export function readChartColors(el: Element = document.documentElement): ChartColors {
  const css = getComputedStyle(el)
  const v = (name: string) => css.getPropertyValue(name).trim()
  return {
    text: v('--ovp-text-2'),
    grid: v('--ovp-grid-line'),
    tooltipBg: v('--ovp-surface-solid'),
    border: v('--ovp-border-strong'),
    series: [1, 2, 3, 4, 5, 6].map((i) => v(`--ovp-chart-${i}`)),
  }
}

function span(series: ChartSeries[]): number {
  let min = Infinity
  let max = -Infinity
  for (const s of series) {
    for (const [ts] of s.points) {
      if (ts < min) min = ts
      if (ts > max) max = ts
    }
  }
  return max > min ? max - min : 0
}

export function buildLineOption(
  series: ChartSeries[],
  unit: ValueUnit,
  colors: ChartColors,
  opts: { locale: string; yMax?: number },
): ChartOption {
  const withDate = span(series) > 36 * 3_600_000
  return {
    animation: false,
    color: colors.series,
    grid: { left: 8, right: 16, top: series.length > 1 ? 36 : 12, bottom: 8, containLabel: true },
    legend: { show: series.length > 1, type: 'scroll', top: 0, textStyle: { color: colors.text }, pageTextStyle: { color: colors.text } },
    tooltip: {
      trigger: 'axis',
      backgroundColor: colors.tooltipBg,
      borderColor: colors.border,
      textStyle: { color: colors.text },
      valueFormatter: (v: unknown) => formatValue(unit, typeof v === 'number' ? v : null),
    },
    xAxis: {
      type: 'time',
      axisLine: { lineStyle: { color: colors.grid } },
      axisLabel: { color: colors.text, hideOverlap: true, formatter: (v: number) => formatClock(v, opts.locale, withDate) },
      splitLine: { show: false },
    },
    yAxis: {
      type: 'value',
      min: 0,
      max: opts.yMax,
      axisLabel: { color: colors.text, formatter: (v: number) => formatValue(unit, v) },
      splitLine: { lineStyle: { color: colors.grid } },
    },
    series: series.map((s) => ({
      type: 'line',
      name: s.name,
      data: s.points,
      showSymbol: false,
      connectNulls: false,
      sampling: 'lttb',
      lineStyle: { width: 1.6 },
      areaStyle: series.length === 1 ? { opacity: 0.12 } : undefined,
    })),
  }
}

// chartTable is the text alternative of a chart: one row per timestamp.
export function chartTable(series: ChartSeries[], unit: ValueUnit, locale: string, maxRows = 120): { headers: string[]; rows: string[][] } {
  const times = [...new Set(series.flatMap((s) => s.points.map(([ts]) => ts)))].sort((a, b) => a - b)
  const lookup = series.map((s) => new Map(s.points))
  let picked = times
  if (times.length > maxRows) {
    const step = (times.length - 1) / (maxRows - 1)
    picked = Array.from({ length: maxRows }, (_, i) => times[Math.round(i * step)]!)
  }
  return {
    headers: ['', ...series.map((s) => s.name)],
    rows: picked.map((ts) => [formatDateTime(ts, locale), ...lookup.map((m) => (m.has(ts) ? formatValue(unit, m.get(ts) ?? null) : DASH))]),
  }
}

// words carries the translated "latest" and "max" so this module stays free of UI text.
export function chartSummary(title: string, series: ChartSeries[], unit: ValueUnit, words: { latest: string; max: string }): string {
  const parts = series.slice(0, 6).map((s) => {
    const values = s.points.map(([, v]) => v).filter((v): v is number => v !== null)
    const latest = values.length > 0 ? values[values.length - 1]! : null
    const max = values.length > 0 ? Math.max(...values) : null
    return `${s.name}: ${words.latest} ${formatValue(unit, latest)}, ${words.max} ${formatValue(unit, max)}.`
  })
  return [`${title}.`, ...parts].join(' ')
}
