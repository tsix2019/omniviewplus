import type { Unit } from '@/models/chartOptions'
import { RANGES, type RangeKey } from '@/models/metrics'
import type { Schemas } from '@/api/types'

export type Dashboard = Schemas['Dashboard']
export type DashboardInput = Schemas['DashboardInput']
export type DashboardLayout = Schemas['DashboardLayout']
export type DashboardWidget = Schemas['DashboardWidget']
export type WidgetType = DashboardWidget['type']
export type ChartOptions = Schemas['DashboardChartOptions']
export type StatOptions = Schemas['DashboardStatOptions']
export type StatusListOptions = Schemas['DashboardStatusListOptions']
export type AlertListOptions = Schemas['DashboardAlertListOptions']
export type TextOptions = Schemas['DashboardTextOptions']

export interface OptionsMap {
  chart: ChartOptions
  stat: StatOptions
  status_list: StatusListOptions
  alert_list: AlertListOptions
  text: TextOptions
}

// GridItem is the item shape of grid-layout-plus; i is the widget id. The
// library types ids as number | string, so the type allows both; toGrid always
// produces strings and applyGrid compares with String(i).
export interface GridItem {
  i: string | number
  x: number
  y: number
  w: number
  h: number
}

export const WIDGET_TYPES: WidgetType[] = ['chart', 'stat', 'status_list', 'alert_list', 'text']
export const MAX_WIDGETS = 40
export const DEFAULT_COLS = 12
export const MAX_CHART_DEVICES = 20
export const COMMON_METRICS = [
  'cpu.usage', 'mem.usage', 'swap.used', 'load.1', 'disk.usage', 'net.rx_bps', 'net.tx_bps',
  'temp.celsius', 'gpu.usage', 'container.cpu', 'container.mem', 'traffic.used', 'traffic.quota_pct',
]

// The limits of the hub (proto/openapi.yaml, hub/dashboard/layout.go). Text
// lengths are characters (runes) after the hub's cleaning, not UTF-16 units.
const METRIC_RE = /^[a-z][a-z0-9_.]{0,63}$/
const ID_RE = /^[A-Za-z0-9_-]{1,32}$/
const MAX_Y = 1000
const MAX_H = 50
const MAX_NAME = 80
const MAX_TITLE = 100
const MAX_LABEL = 128
const MAX_GROUP = 64
const MAX_TEXT = 4000
const MAX_ALERTS = 50

const SIZES: Record<WidgetType, { w: number; h: number }> = {
  chart: { w: 6, h: 4 },
  stat: { w: 3, h: 2 },
  status_list: { w: 6, h: 4 },
  alert_list: { w: 6, h: 4 },
  text: { w: 4, h: 2 },
}

function chars(s: string): number {
  return [...s].length
}

export function emptyLayout(): DashboardLayout {
  return { cols: DEFAULT_COLS, widgets: [] }
}

// validName tells whether the hub accepts a dashboard name (after trimming).
export function validName(name: string): boolean {
  const n = name.trim()
  return n !== '' && chars(n) <= MAX_NAME
}

export function defaultSize(type: WidgetType): { w: number; h: number } {
  return { ...SIZES[type] }
}

export function defaultOptions<T extends WidgetType>(type: T): OptionsMap[T] {
  const all: OptionsMap = {
    chart: { devices: [], metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' },
    stat: { device: 0, metric: 'cpu.usage', label: '' },
    status_list: { group: '', show: 'devices' },
    alert_list: { state: 'firing', limit: 10 },
    text: { text: '' },
  }
  return all[type]
}

export function nextWidgetId(widgets: DashboardWidget[]): string {
  const used = new Set(widgets.map((w) => w.id))
  let n = 1
  while (used.has(`w${n}`)) n++
  return `w${n}`
}

export function canAddWidget(layout: DashboardLayout): boolean {
  return layout.widgets.length < MAX_WIDGETS
}

function bottomOf(widgets: DashboardWidget[]): number {
  return widgets.reduce((max, w) => Math.max(max, w.y + w.h), 0)
}

// addWidget appends a widget of the given type in the first free row below
// every other widget. The layout passed in is not modified.
export function addWidget(layout: DashboardLayout, type: WidgetType): { layout: DashboardLayout; id: string } {
  const id = nextWidgetId(layout.widgets)
  const size = defaultSize(type)
  const w = Math.min(size.w, layout.cols)
  const added = { id, type, title: '', x: 0, y: Math.min(bottomOf(layout.widgets), MAX_Y), w, h: size.h, options: defaultOptions(type) } as DashboardWidget
  return { layout: { ...layout, widgets: [...layout.widgets, added] }, id }
}

export function removeWidget(layout: DashboardLayout, id: string): DashboardLayout {
  return { ...layout, widgets: layout.widgets.filter((w) => w.id !== id) }
}

export function replaceWidget(layout: DashboardLayout, widget: DashboardWidget): DashboardLayout {
  return { ...layout, widgets: layout.widgets.map((w) => (w.id === widget.id ? widget : w)) }
}

export function toGrid(layout: DashboardLayout): GridItem[] {
  return layout.widgets.map((w) => ({ i: w.id, x: w.x, y: w.y, w: w.w, h: w.h }))
}

function clamp(n: number, min: number, max: number): number {
  return Math.min(Math.max(Math.round(n), min), max)
}

// applyGrid copies the positions of grid-layout-plus back into the widgets,
// clamped to what the hub accepts.
export function applyGrid(layout: DashboardLayout, grid: GridItem[]): DashboardLayout {
  const byId = new Map(grid.map((g) => [String(g.i), g]))
  return {
    ...layout,
    widgets: layout.widgets.map((w) => {
      const g = byId.get(w.id)
      if (!g) return w
      const width = clamp(g.w, 1, layout.cols)
      return { ...w, w: width, x: clamp(g.x, 0, layout.cols - width), y: clamp(g.y, 0, MAX_Y), h: clamp(g.h, 1, MAX_H) }
    }),
  }
}

export function stackedOrder(widgets: DashboardWidget[]): DashboardWidget[] {
  return [...widgets].sort((a, b) => a.y - b.y || a.x - b.x)
}

export function validateWidget(w: DashboardWidget, cols: number): string[] {
  const errors: string[] = []
  if (chars(w.title) > MAX_TITLE) errors.push('dashboards.errors.title')
  if (w.x < 0 || w.w < 1 || w.x + w.w > cols || w.y < 0 || w.y > MAX_Y || w.h < 1 || w.h > MAX_H) errors.push('dashboards.errors.bounds')
  const metricOk = (m: string) => METRIC_RE.test(m)
  switch (w.type) {
    case 'chart': {
      const o = w.options as ChartOptions
      if (o.devices.length === 0) errors.push('dashboards.errors.noDevices')
      if (o.devices.length > MAX_CHART_DEVICES) errors.push('dashboards.errors.tooManyDevices')
      if (!metricOk(o.metric)) errors.push('dashboards.errors.metric')
      if (chars(o.label) > MAX_LABEL) errors.push('dashboards.errors.label')
      if (!(RANGES as readonly string[]).includes(o.range)) errors.push('dashboards.errors.range')
      break
    }
    case 'stat': {
      const o = w.options as StatOptions
      if (!(o.device >= 1)) errors.push('dashboards.errors.noDevice')
      if (!metricOk(o.metric)) errors.push('dashboards.errors.metric')
      if (chars(o.label) > MAX_LABEL) errors.push('dashboards.errors.label')
      break
    }
    case 'status_list': {
      const o = w.options as StatusListOptions
      if (chars(o.group) > MAX_GROUP) errors.push('dashboards.errors.group')
      break
    }
    case 'alert_list': {
      const o = w.options as AlertListOptions
      if (!Number.isInteger(o.limit) || o.limit < 1 || o.limit > MAX_ALERTS) errors.push('dashboards.errors.limit')
      break
    }
    case 'text': {
      const o = w.options as TextOptions
      if (chars(o.text) > MAX_TEXT) errors.push('dashboards.errors.text')
      break
    }
  }
  return errors
}

// LayoutIssue is one problem of a layout: an i18n key and, when it is about
// one widget, the index of that widget in layout.widgets (ids may be the
// problem, so they cannot name the widget).
export interface LayoutIssue {
  key: string
  widget?: number
}

export function validateLayout(layout: DashboardLayout): LayoutIssue[] {
  const issues: LayoutIssue[] = []
  if (layout.widgets.length > MAX_WIDGETS) issues.push({ key: 'dashboards.errors.tooMany' })
  const ids = new Set<string>()
  layout.widgets.forEach((w, widget) => {
    if (!ID_RE.test(w.id)) issues.push({ key: 'dashboards.errors.badId', widget })
    else if (ids.has(w.id)) issues.push({ key: 'dashboards.errors.duplicateId', widget })
    ids.add(w.id)
    for (const key of validateWidget(w, layout.cols)) issues.push({ key, widget })
  })
  return issues
}

// chartRefreshMs: how often a chart reloads. A point of a long range covers
// minutes or hours, so reloading it every minute changes nothing.
export function chartRefreshMs(range: RangeKey): number {
  if (range === '7d') return 5 * 60_000
  if (range === '30d' || range === '1y') return 15 * 60_000
  return 60_000
}

export function unitForMetric(metric: string): Unit {
  if (metric.endsWith('.usage') || metric.endsWith('_pct') || metric === 'container.cpu') return 'percent'
  if (metric.endsWith('_bps')) return 'bps'
  if (metric.startsWith('container.mem') || metric.startsWith('gpu.mem') || /(\.used|\.total|_total)$/.test(metric)) return 'bytes'
  if (metric.startsWith('temp.') || metric.endsWith('.temp') || metric.endsWith('.celsius')) return 'celsius'
  if (metric.startsWith('fan.') || metric.endsWith('.rpm')) return 'rpm'
  if (metric.endsWith('days_left')) return 'days'
  if (metric.endsWith('.power') || metric.endsWith('.watt')) return 'watt'
  return 'none'
}
