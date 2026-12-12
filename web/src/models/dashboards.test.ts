import { describe, expect, it } from 'vitest'
import {
  addWidget,
  applyGrid,
  canAddWidget,
  chartRefreshMs,
  defaultOptions,
  emptyLayout,
  MAX_WIDGETS,
  nextWidgetId,
  removeWidget,
  replaceWidget,
  stackedOrder,
  toGrid,
  unitForMetric,
  validateLayout,
  validateWidget,
  type DashboardLayout,
  type DashboardWidget,
} from './dashboards'

function widget(part: Partial<DashboardWidget>): DashboardWidget {
  return { id: 'w1', x: 0, y: 0, w: 4, h: 2, type: 'text', title: '', options: { text: 'hi' }, ...part } as DashboardWidget
}

describe('widget ids and placement', () => {
  it('picks the first free id', () => {
    expect(nextWidgetId([])).toBe('w1')
    expect(nextWidgetId([widget({ id: 'w1' }), widget({ id: 'w3' })])).toBe('w2')
  })

  it('adds a widget below the others with its default size and options', () => {
    const start: DashboardLayout = { cols: 12, widgets: [widget({ id: 'w1', y: 0, h: 3 }), widget({ id: 'w2', y: 2, h: 4 })] }
    const { layout, id } = addWidget(start, 'chart')
    expect(id).toBe('w3')
    expect(layout.widgets[2]).toEqual({
      id: 'w3', type: 'chart', title: '', x: 0, y: 6, w: 6, h: 4,
      options: { devices: [], metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' },
    })
    expect(start.widgets).toHaveLength(2)
  })

  it('narrows a default size to the column count', () => {
    expect(addWidget({ cols: 4, widgets: [] }, 'chart').layout.widgets[0].w).toBe(4)
  })

  it('stops at 40 widgets', () => {
    const full: DashboardLayout = { cols: 12, widgets: Array.from({ length: MAX_WIDGETS }, (_, i) => widget({ id: `w${i + 1}` })) }
    expect(canAddWidget(full)).toBe(false)
    expect(canAddWidget(emptyLayout())).toBe(true)
  })

  it('removes and replaces widgets by id', () => {
    const l: DashboardLayout = { cols: 12, widgets: [widget({ id: 'a' }), widget({ id: 'b' })] }
    expect(removeWidget(l, 'a').widgets.map((w) => w.id)).toEqual(['b'])
    expect(replaceWidget(l, widget({ id: 'b', title: 'new' })).widgets[1].title).toBe('new')
  })

  it('gives every new widget its own options object', () => {
    const a = defaultOptions('chart')
    a.devices.push(1)
    expect(defaultOptions('chart').devices).toEqual([])
  })
})

describe('grid conversion', () => {
  it('maps widgets to grid items and back, clamping to the columns', () => {
    const l: DashboardLayout = { cols: 12, widgets: [widget({ id: 'a', x: 1, y: 2, w: 3, h: 4 })] }
    expect(toGrid(l)).toEqual([{ i: 'a', x: 1, y: 2, w: 3, h: 4 }])
    const moved = applyGrid(l, [{ i: 'a', x: 11, y: 5, w: 3, h: 60 }])
    expect(moved.widgets[0]).toMatchObject({ x: 9, y: 5, w: 3, h: 50 })
  })

  it('keeps widgets the grid does not list', () => {
    const l: DashboardLayout = { cols: 12, widgets: [widget({ id: 'a', x: 1 }), widget({ id: 'b', x: 2 })] }
    expect(applyGrid(l, [{ i: 'a', x: 0, y: 0, w: 4, h: 2 }]).widgets.map((w) => w.x)).toEqual([0, 2])
  })

  it('orders widgets for a single column', () => {
    const ws = [widget({ id: 'c', x: 0, y: 4 }), widget({ id: 'b', x: 6, y: 0 }), widget({ id: 'a', x: 0, y: 0 })]
    expect(stackedOrder(ws).map((w) => w.id)).toEqual(['a', 'b', 'c'])
  })
})

describe('validation', () => {
  it('checks the options of each type', () => {
    expect(validateWidget(widget({ type: 'chart', options: defaultOptions('chart') }), 12)).toEqual(['dashboards.errors.noDevices'])
    expect(validateWidget(widget({ type: 'chart', options: { ...defaultOptions('chart'), devices: [1], metric: 'CPU' } }), 12)).toEqual(['dashboards.errors.metric'])
    expect(validateWidget(widget({ type: 'stat', options: defaultOptions('stat') }), 12)).toEqual(['dashboards.errors.noDevice'])
    expect(validateWidget(widget({ type: 'alert_list', options: { state: 'firing', limit: 0 } }), 12)).toEqual(['dashboards.errors.limit'])
    expect(validateWidget(widget({ type: 'text', options: { text: 'x'.repeat(4001) } }), 12)).toEqual(['dashboards.errors.text'])
    expect(validateWidget(widget({ title: 'x'.repeat(101) }), 12)).toEqual(['dashboards.errors.title'])
    expect(validateWidget(widget({ x: 10, w: 4 }), 12)).toEqual(['dashboards.errors.bounds'])
  })

  it('counts lengths in characters, as the hub does', () => {
    // Each emoji is two UTF-16 code units but one character for the hub.
    expect(validateWidget(widget({ title: '😀'.repeat(100) }), 12)).toEqual([])
    expect(validateWidget(widget({ title: '😀'.repeat(101) }), 12)).toEqual(['dashboards.errors.title'])
    expect(validateWidget(widget({ options: { text: '😀'.repeat(4000) } }), 12)).toEqual([])
    const chart = { ...defaultOptions('chart'), devices: [1], label: '😀'.repeat(128) }
    expect(validateWidget(widget({ type: 'chart', options: chart }), 12)).toEqual([])
    expect(validateWidget(widget({ type: 'status_list', options: { group: '😀'.repeat(65), show: 'devices' } }), 12)).toEqual(['dashboards.errors.group'])
  })

  it('checks the layout as a whole', () => {
    expect(validateLayout(emptyLayout())).toEqual([])
    expect(validateLayout({ cols: 12, widgets: [widget({ id: 'a' }), widget({ id: 'a' })] })).toEqual([{ key: 'dashboards.errors.duplicateId', widget: 1 }])
    const many = Array.from({ length: 41 }, (_, i) => widget({ id: `w${i}` }))
    expect(validateLayout({ cols: 12, widgets: many })).toEqual([{ key: 'dashboards.errors.tooMany' }])
  })

  it('names the widget at fault by its place in the list', () => {
    const layout = {
      cols: 12,
      widgets: [
        widget({ id: 'ok' }),
        widget({ id: 'bad id' }),
        widget({ id: 'w3', type: 'stat', options: defaultOptions('stat') }),
        widget({ id: 'w4', type: 'stat', options: defaultOptions('stat') }),
      ],
    } as DashboardLayout
    expect(validateLayout(layout)).toEqual([
      { key: 'dashboards.errors.badId', widget: 1 },
      { key: 'dashboards.errors.noDevice', widget: 2 },
      { key: 'dashboards.errors.noDevice', widget: 3 },
    ])
  })
})

describe('unitForMetric', () => {
  it('guesses units from metric names', () => {
    expect(unitForMetric('cpu.usage')).toBe('percent')
    expect(unitForMetric('container.cpu')).toBe('percent')
    expect(unitForMetric('traffic.quota_pct')).toBe('percent')
    expect(unitForMetric('net.rx_bps')).toBe('bps')
    expect(unitForMetric('mem.used')).toBe('bytes')
    expect(unitForMetric('container.mem')).toBe('bytes')
    expect(unitForMetric('net.rx_total')).toBe('bytes')
    expect(unitForMetric('temp.celsius')).toBe('celsius')
    expect(unitForMetric('gpu.temp')).toBe('celsius')
    expect(unitForMetric('fan.rpm')).toBe('rpm')
    expect(unitForMetric('traffic.days_left')).toBe('days')
    expect(unitForMetric('load.1')).toBe('none')
  })
})

describe('chartRefreshMs', () => {
  it('refreshes longer ranges less often', () => {
    expect(['1h', '6h', '24h', '7d', '30d', '1y'].map((r) => chartRefreshMs(r as never))).toEqual([60_000, 60_000, 60_000, 300_000, 900_000, 900_000])
  })
})
