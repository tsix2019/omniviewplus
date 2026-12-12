import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/api/sse', () => ({ openStream: vi.fn(() => vi.fn()) }))

import { ApiError, apiFetch } from '@/api/client'
import { openStream } from '@/api/sse'
import type { AlertListOptions, ChartOptions, StatOptions } from '@/models/dashboards'
import { mountOptions } from '@/test/mount'
import WidgetFrame from '../WidgetFrame.vue'
import AlertListWidget from './AlertListWidget.vue'
import ChartWidget from './ChartWidget.vue'
import StatusListWidget from './StatusListWidget.vue'
import StatWidget from './StatWidget.vue'
import TextWidget from './TextWidget.vue'
import { forgetSharedLoads } from './sharedLoad'

const overview = {
  summary: {},
  groups: ['db'],
  devices: [
    { id: 1, name: 'web-1', group: '', status: 'online' },
    { id: 2, name: 'nas', group: 'db', status: 'offline' },
  ],
}

function series(deviceId: number) {
  return { device_id: deviceId, metric: 'cpu.usage', label: '', points: [{ ts: 1000, avg: 10 * deviceId, max: 20 * deviceId }, { ts: 2000, avg: 30, max: 40 }] }
}

const probes = [
  { id: 1, name: 'site', kind: 'http', runner: 'hub', device_id: null, enabled: true, agent_supported: true, last_ok: true },
  { id: 2, name: 'nas ping', kind: 'icmp', runner: 'agent', device_id: 2, enabled: true, agent_supported: true, last_ok: false },
]

const alert = {
  id: 9, rule_id: 1, device_id: 1, device_name: 'web-1', key: 'k', kind: 'metric', severity: 'critical', title: 'CPU high', detail: '',
  value: 99, fired_at: 1790000000000, resolved_at: null, last_notified_at: 0, acked_by: '', acked_at: null, escalated_at: 1790000100000, facts: null,
}

function withStubs() {
  const options = mountOptions()
  return { global: { ...options.global, stubs: { ...options.global.stubs, BaseChart: true } } }
}

beforeEach(() => {
  forgetSharedLoads()
  vi.mocked(openStream).mockClear()
  vi.mocked(apiFetch).mockReset()
  vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
    if (path === '/api/v1/overview') return overview
    if (path.startsWith('/api/v1/metrics?')) {
      // Like the hub: one series per known device, unknown ids are skipped.
      const ids = new URL(path, 'http://x').searchParams.getAll('device').map(Number)
      return { from: 0, to: 1, series: ids.filter((id) => id === 1 || id === 2).sort().map(series) }
    }
    const history = /^\/api\/v1\/devices\/(\d+)\/metrics/.exec(path)
    if (history) return { from: 0, to: 1, series: [series(Number(history[1]))] }
    if (path === '/api/v1/devices/1') return { device: { id: 1, name: 'web-1' }, latest: [{ metric: 'cpu.usage', label: '', ts: 1, value: 42 }] }
    if (path.startsWith('/api/v1/probes')) return { items: probes }
    if (path.startsWith('/api/v1/alerts')) return { items: [alert, { ...alert, id: 10, device_id: null, device_name: '', title: 'Site down', escalated_at: null }], next_cursor: null }
    throw new ApiError(404, 'not_found', `unexpected ${path}`)
  })
})

describe('ChartWidget', () => {
  it('draws one line per device with the chosen statistic, in the order of the options', async () => {
    const w = mount(ChartWidget, {
      props: { options: { devices: [2, 1], metric: 'cpu.usage', label: '', range: '24h', stat: 'max' }, title: 'CPU', height: 200 },
      ...withStubs(),
    })
    await flushPromises()
    const calls = vi.mocked(apiFetch).mock.calls.filter((c) => c[1].includes('metrics'))
    expect(calls).toHaveLength(1)
    expect(calls[0]).toEqual(['GET', expect.stringMatching(/^\/api\/v1\/metrics\?metric=cpu\.usage&label=&device=2&device=1&from=\d+&to=\d+$/)])
    const chart = w.findComponent({ name: 'BaseChart' })
    const option = chart.props('option') as { series: Array<{ name: string; data: unknown }> }
    expect(option.series.map((s) => s.name)).toEqual(['nas', 'web-1'])
    expect(option.series[1].data).toEqual([[1000, 20], [2000, 40]])
    expect(chart.props('label')).toBe('CPU')
  })

  it('names the devices that no longer exist and still draws the others', async () => {
    const w = mount(ChartWidget, {
      props: { options: { devices: [1, 9], metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' }, title: '', height: 200 },
      ...withStubs(),
    })
    await flushPromises()
    expect(w.text()).toContain('Deleted devices: #9')
    const option = w.findComponent({ name: 'BaseChart' }).props('option') as { series: Array<{ name: string }> }
    expect(option.series.map((s) => s.name)).toEqual(['web-1'])
  })

  it('refreshes a 7-day chart every 5 minutes', async () => {
    vi.useFakeTimers()
    vi.spyOn(Math, 'random').mockReturnValue(0)
    try {
      const w = mount(ChartWidget, { props: { options: { devices: [1], metric: 'cpu.usage', label: '', range: '7d', stat: 'avg' }, title: '', height: 200 }, ...withStubs() })
      await flushPromises()
      const metrics = () => vi.mocked(apiFetch).mock.calls.filter((c) => c[1].startsWith('/api/v1/metrics?')).length
      expect(metrics()).toBe(1)
      await vi.advanceTimersByTimeAsync(299_000)
      expect(metrics()).toBe(1)
      await vi.advanceTimersByTimeAsync(1_000)
      expect(metrics()).toBe(2)
      w.unmount()
    } finally {
      vi.useRealTimers()
    }
  })

  // pagedMetrics makes the hub answer /api/v1/metrics one series per page.
  function pagedMetrics() {
    const fallback = vi.mocked(apiFetch).getMockImplementation()!
    vi.mocked(apiFetch).mockImplementation(async (method, path, ...rest) => {
      if (!path.startsWith('/api/v1/metrics?')) return fallback(method, path, ...rest)
      const q = new URL(path, 'http://x').searchParams
      const ids = q.getAll('device').map(Number).sort()
      const at = Number(q.get('cursor') ?? 0)
      return { from: 0, to: 1, series: [series(ids[at]!)], next_cursor: at + 1 < ids.length ? String(at + 1) : null }
    })
  }

  it('draws the series of every page', async () => {
    pagedMetrics()
    const w = mount(ChartWidget, {
      props: { options: { devices: [2, 1], metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' }, title: '', height: 200 },
      ...withStubs(),
    })
    await flushPromises()
    const calls = vi.mocked(apiFetch).mock.calls.filter((c) => c[1].startsWith('/api/v1/metrics?'))
    expect(calls.map((c) => c[1].replace(/from=\d+&to=\d+/, 'W'))).toEqual([
      '/api/v1/metrics?metric=cpu.usage&label=&device=2&device=1&W',
      '/api/v1/metrics?metric=cpu.usage&label=&device=2&device=1&W&cursor=1',
    ])
    const option = w.findComponent({ name: 'BaseChart' }).props('option') as { series: Array<{ name: string }> }
    expect(option.series.map((s) => s.name)).toEqual(['nas', 'web-1'])
    expect(w.find('[data-notice="truncated"]').exists()).toBe(false)
  })

  it('shares the pages of one query between charts and keeps other queries apart', async () => {
    pagedMetrics()
    const chart = { metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' } as const
    const mounted = [
      mount(ChartWidget, { props: { options: { ...chart, devices: [1, 2] }, title: '', height: 200 }, ...withStubs() }),
      mount(ChartWidget, { props: { options: { ...chart, devices: [1, 2] }, title: '', height: 200 }, ...withStubs() }),
      // Another query whose pages hold the same series under other URLs.
      mount(ChartWidget, { props: { options: { ...chart, devices: [2, 1] }, title: '', height: 200 }, ...withStubs() }),
      mount(ChartWidget, { props: { options: { ...chart, devices: [2] }, title: '', height: 200 }, ...withStubs() }),
    ]
    await flushPromises()
    const asked = vi.mocked(apiFetch).mock.calls.map((c) => c[1]).filter((p) => p.startsWith('/api/v1/metrics?')).map((p) => p.replace(/&from=\d+&to=\d+/, ''))
    expect(asked.sort()).toEqual([
      '/api/v1/metrics?metric=cpu.usage&label=&device=1&device=2',
      '/api/v1/metrics?metric=cpu.usage&label=&device=1&device=2&cursor=1',
      '/api/v1/metrics?metric=cpu.usage&label=&device=2',
      '/api/v1/metrics?metric=cpu.usage&label=&device=2&device=1',
      '/api/v1/metrics?metric=cpu.usage&label=&device=2&device=1&cursor=1',
    ])
    const names = (w: (typeof mounted)[number]) =>
      (w.findComponent({ name: 'BaseChart' }).props('option') as { series: Array<{ name: string }> }).series.map((s) => s.name)
    expect(mounted.map(names)).toEqual([['web-1', 'nas'], ['web-1', 'nas'], ['nas', 'web-1'], ['nas']])
  })

  it('fails as a whole when a later page fails', async () => {
    pagedMetrics()
    const paged = vi.mocked(apiFetch).getMockImplementation()!
    vi.mocked(apiFetch).mockImplementation(async (method, path, ...rest) => {
      if (path.includes('cursor=')) throw new ApiError(400, 'bad_request', 'invalid cursor')
      return paged(method, path, ...rest)
    })
    const w = mount(ChartWidget, { props: { options: { devices: [1, 2], metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' }, title: '', height: 200 }, ...withStubs() })
    await flushPromises()
    expect(w.findComponent({ name: 'BaseChart' }).exists()).toBe(false)
    expect(w.findComponent({ name: 'HintBox' }).props('kind')).toBe('error')
  })

  it('says when it stopped at the series limit', async () => {
    vi.mocked(apiFetch).mockImplementation(async (_method, path) => {
      if (path === '/api/v1/overview') return overview
      const at = Number(new URL(path, 'http://x').searchParams.get('cursor') ?? 0)
      return { from: 0, to: 1, series: Array.from({ length: 300 }, () => series(1)), next_cursor: String(at + 1) }
    })
    const w = mount(ChartWidget, { props: { options: { devices: [1], metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' }, title: '', height: 200 }, ...withStubs() })
    await flushPromises()
    expect(vi.mocked(apiFetch).mock.calls.filter((c) => c[1].startsWith('/api/v1/metrics?'))).toHaveLength(10)
    expect(w.find('[data-notice="truncated"]').text()).toBe('Showing the first 3000 series; narrow the devices to see the rest.')
    expect(w.findComponent({ name: 'BaseChart' }).props('height')).toBe(176)

    // Clearing the devices forgets the truncation along with the chart.
    await w.setProps({ options: { devices: [], metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' } })
    await flushPromises()
    const state = w.vm as unknown as { truncated: boolean; shown: number }
    expect([state.truncated, state.shown]).toEqual([false, 0])
  })

  it('asks to be set up without devices', () => {
    const w = mount(ChartWidget, { props: { options: { devices: [], metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' }, title: '', height: 200 }, ...withStubs() })
    expect(w.text()).toContain('This widget is not set up yet.')
    expect(apiFetch).not.toHaveBeenCalled()
  })
})

describe('StatWidget', () => {
  it('shows the latest value with its unit and the device name', async () => {
    const w = mount(StatWidget, { props: { options: { device: 1, metric: 'cpu.usage', label: '' }, title: '', height: 120 }, ...withStubs() })
    await flushPromises()
    expect(w.text()).toContain('42.0%')
    expect(w.text()).toContain('web-1')
    expect(w.findComponent({ name: 'BaseChart' }).exists()).toBe(true)
  })

  it('leaves out the sparkline when the widget has no room for it', async () => {
    const w = mount(StatWidget, { props: { options: { device: 1, metric: 'cpu.usage', label: '' }, title: '', height: 66 }, ...withStubs() })
    await flushPromises()
    expect(w.text()).toContain('42.0%')
    expect(w.findComponent({ name: 'BaseChart' }).exists()).toBe(false)
  })

  it('stops polling a device that no longer exists until its options change', async () => {
    vi.useFakeTimers()
    try {
      const w = mount(StatWidget, { props: { options: { device: 9, metric: 'cpu.usage', label: '' }, title: '', height: 120 }, ...withStubs() })
      await flushPromises()
      expect(w.text()).toContain('This device no longer exists.')
      const calls = vi.mocked(apiFetch).mock.calls.length
      await vi.advanceTimersByTimeAsync(5 * 60_000)
      expect(vi.mocked(apiFetch).mock.calls.length).toBe(calls)
      await w.setProps({ options: { device: 1, metric: 'cpu.usage', label: '' } })
      await flushPromises()
      expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/devices/1')
      expect(w.text()).toContain('42.0%')
      w.unmount()
    } finally {
      vi.useRealTimers()
    }
  })

  it('says when its device no longer exists', async () => {
    const w = mount(StatWidget, { props: { options: { device: 9, metric: 'cpu.usage', label: '' }, title: '', height: 120 }, ...withStubs() })
    await flushPromises()
    expect(w.text()).toContain('This device no longer exists.')
    expect(w.findComponent({ name: 'BaseChart' }).exists()).toBe(false)
  })
})

describe('StatusListWidget', () => {
  it('lists the devices of a group from the live overview', async () => {
    const w = mount(StatusListWidget, { props: { options: { group: 'db', show: 'devices' }, title: '', height: 200 }, ...withStubs() })
    await flushPromises()
    const rows = w.findAll('li')
    expect(rows).toHaveLength(1)
    expect(rows[0].text()).toContain('nas')
    expect(rows[0].text()).toContain('Offline')
    expect(openStream).toHaveBeenCalledTimes(1)
    expect(vi.mocked(apiFetch).mock.calls.some((c) => c[1].startsWith('/api/v1/probes'))).toBe(false)
    w.unmount()
    expect(vi.mocked(openStream).mock.results[0]!.value).toHaveBeenCalled()
  })

  it('lists probes with their state', async () => {
    const w = mount(StatusListWidget, { props: { options: { group: '', show: 'probes' }, title: '', height: 200 }, ...withStubs() })
    await flushPromises()
    expect(w.findAll('li').map((li) => li.text())).toEqual([expect.stringContaining('nas ping'), expect.stringContaining('site')])
    expect(w.text()).toContain('Down')
    expect(w.text()).toContain('Up')
  })

  it('lists only the probes on the devices of a group', async () => {
    const w = mount(StatusListWidget, { props: { options: { group: 'db', show: 'probes' }, title: '', height: 200 }, ...withStubs() })
    await flushPromises()
    expect(w.findAll('li').map((li) => li.text())).toEqual([expect.stringContaining('nas ping')])
  })
})

describe('AlertListWidget', () => {
  it('loads the chosen alerts', async () => {
    const w = mount(AlertListWidget, { props: { options: { state: 'firing', limit: 5 }, title: '', height: 200 }, ...withStubs() })
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/alerts?state=firing&limit=5')
    const rows = w.findAll('li')
    expect(rows[0].text()).toContain('CPU high')
    expect(rows[0].text()).toContain('web-1')
    expect(rows[0].text()).toContain('Escalated')
    expect(rows[1].text()).toContain('Site down')
    expect(rows[1].text()).toContain('—')
    expect(rows[1].text()).not.toContain('Escalated')
  })
})

describe('TextWidget', () => {
  it('shows plain text only, keeping the line breaks', () => {
    const text = 'line 1\n<b>bold</b> https://example.com [x](javascript:alert(1))'
    const w = mount(TextWidget, { props: { options: { text }, title: '', height: 100 }, ...withStubs() })
    expect(w.find('p').element.textContent).toBe(text)
    expect(w.find('b').exists()).toBe(false)
    expect(w.find('a').exists()).toBe(false)
    expect(w.find('p').classes()).toContain('dash-text')
  })
})

describe('WidgetFrame', () => {
  it('shows the edit buttons only while editing', async () => {
    const w = mount(WidgetFrame, { props: { title: '', typeLabel: 'Chart', editing: false }, slots: { default: 'BODY' }, ...withStubs() })
    expect(w.find('header').exists()).toBe(false)
    expect(w.text()).toContain('BODY')
    await w.setProps({ editing: true })
    expect(w.find('header').text()).toContain('Chart')
    await w.find('[data-action="configure"]').trigger('click')
    await w.find('[data-action="remove-widget"]').trigger('click')
    expect(w.emitted('configure')).toHaveLength(1)
    expect(w.emitted('remove')).toHaveLength(1)
  })

  it('shows a title without the edit buttons when not editing', () => {
    const w = mount(WidgetFrame, { props: { title: 'CPU', typeLabel: 'Chart', editing: false }, ...withStubs() })
    expect(w.find('header').text()).toBe('CPU')
    expect(w.find('button').exists()).toBe(false)
  })
})

describe('widgets of one dashboard', () => {
  const calls = (prefix: string) => vi.mocked(apiFetch).mock.calls.filter((c) => c[1].startsWith(prefix)).length

  it('share identical requests', async () => {
    const chart = { devices: [1, 2], metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' } as const
    const mounted = [
      mount(ChartWidget, { props: { options: { ...chart, devices: [1, 2] }, title: 'a', height: 200 }, ...withStubs() }),
      mount(ChartWidget, { props: { options: { ...chart, devices: [1, 2] }, title: 'b', height: 200 }, ...withStubs() }),
      mount(StatWidget, { props: { options: { device: 1, metric: 'cpu.usage', label: '' }, title: '', height: 120 }, ...withStubs() }),
      mount(StatWidget, { props: { options: { device: 1, metric: 'cpu.usage', label: '' }, title: '', height: 120 }, ...withStubs() }),
      mount(AlertListWidget, { props: { options: { state: 'firing', limit: 5 }, title: '', height: 200 }, ...withStubs() }),
      mount(AlertListWidget, { props: { options: { state: 'firing', limit: 5 }, title: '', height: 200 }, ...withStubs() }),
    ]
    await flushPromises()
    expect(calls('/api/v1/metrics?')).toBe(1)
    expect(calls('/api/v1/devices/1/metrics')).toBe(1)
    expect(calls('/api/v1/devices/1') - calls('/api/v1/devices/1/metrics')).toBe(1)
    expect(calls('/api/v1/alerts')).toBe(1)
    expect(mounted[1]!.findComponent({ name: 'BaseChart' }).exists()).toBe(true)
    expect(mounted[5]!.text()).toContain('CPU high')
  })

  it('reload only when the options change in value, not when they are copied', async () => {
    const copy = <T>(v: T): T => JSON.parse(JSON.stringify(v)) as T
    const chartOptions: ChartOptions = { devices: [1], metric: 'cpu.usage', label: '', range: '24h', stat: 'avg' }
    const statOptions: StatOptions = { device: 1, metric: 'cpu.usage', label: '' }
    const alertOptions: AlertListOptions = { state: 'firing', limit: 5 }
    const chart = mount(ChartWidget, { props: { options: chartOptions, title: '', height: 200 }, ...withStubs() })
    const stat = mount(StatWidget, { props: { options: statOptions, title: '', height: 120 }, ...withStubs() })
    const alerts = mount(AlertListWidget, { props: { options: alertOptions, title: '', height: 200 }, ...withStubs() })
    await flushPromises()
    // Entering or leaving edit mode hands every widget a copy of its options.
    forgetSharedLoads()
    const before = vi.mocked(apiFetch).mock.calls.length
    await chart.setProps({ options: copy(chartOptions) })
    await stat.setProps({ options: copy(statOptions) })
    await alerts.setProps({ options: copy(alertOptions) })
    await flushPromises()
    expect(vi.mocked(apiFetch).mock.calls.length).toBe(before)
    await chart.setProps({ options: { ...chartOptions, stat: 'max' } })
    await alerts.setProps({ options: { state: 'all', limit: 5 } })
    await flushPromises()
    expect(calls('/api/v1/metrics?')).toBe(2)
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/alerts?state=all&limit=5')
  })

  it('load the probes once for several status lists', async () => {
    const options = withStubs()
    const props = { options: { group: '', show: 'probes' }, title: '', height: 200 } as const
    const a = mount(StatusListWidget, { props, ...options })
    const b = mount(StatusListWidget, { props, ...options })
    await flushPromises()
    expect(calls('/api/v1/probes')).toBe(1)
    expect(b.findAll('li')).toHaveLength(2)
    a.unmount()
    b.unmount()
  })
})
