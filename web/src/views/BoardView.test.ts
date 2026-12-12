import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { ApiError, apiFetch } from '@/api/client'
import { errorText } from '@/composables/useErrorText'
import { mountOptions } from '@/test/mount'
import BoardView from './BoardView.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)

const tooMany = () => new ApiError(400, 'bad_request', 'too many series')
const metricsCalls = () => api.mock.calls.filter((c) => String(c[1]).startsWith('/api/v1/metrics'))

const overview = { summary: {}, groups: [], devices: [{ id: 1, name: 'a' }, { id: 2, name: 'b' }, { id: 3, name: 'c' }] }
const point = (v: number) => [{ ts: 1, avg: v, max: v }]
const first = { from: 0, to: 1, series: [{ device_id: 1, metric: 'cpu.usage', label: '', points: point(10) }, { device_id: 2, metric: 'cpu.usage', label: '', points: point(20) }], next_cursor: 'c1' }
const second = { from: 0, to: 1, series: [{ device_id: 3, metric: 'cpu.usage', label: '', points: point(30) }], next_cursor: null }

async function mountBoard() {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/board', name: 'board', component: BoardView }, { path: '/devices/:id', name: 'device', component: BoardView }, { path: '/dashboards', name: 'dashboards', component: BoardView }] })
  await router.push('/board')
  const opts = mountOptions()
  const w = mount(BoardView, { global: { ...opts.global, plugins: [...opts.global.plugins, router], stubs: { teleport: true, MetricChart: true } } })
  await flushPromises()
  return w
}

describe('BoardView', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    api.mockReset()
  })
  afterEach(() => vi.useRealTimers())

  it('draws and ranks the series of every page', async () => {
    api.mockImplementation(async (_m, path) => {
      const p = String(path)
      if (p.startsWith('/api/v1/metrics')) return p.includes('cursor=') ? second : first
      return overview
    })
    const w = await mountBoard()
    expect(metricsCalls()).toHaveLength(2)
    expect(String(metricsCalls()[1]![1])).toMatch(/^\/api\/v1\/metrics\?metric=cpu\.usage&label=&from=\d+&to=\d+&cursor=c1$/)
    const chart = w.findComponent({ name: 'MetricChart' })
    expect((chart.props('series') as Array<{ name: string }>).map((s) => s.name)).toEqual(['a', 'b', 'c'])
    expect(w.findComponent({ name: 'DataTable' }).findAll('tbody tr').map((r) => r.find('td').text())).toEqual(['c', 'b', 'a'])
    expect(w.find('[data-notice="truncated"]').exists()).toBe(false)
  })

  it('says when it stopped at the series limit', async () => {
    let n = 0
    api.mockImplementation(async (_m, path) => {
      if (!String(path).startsWith('/api/v1/metrics')) return overview
      n++
      const ids = Array.from({ length: 300 }, (_, i) => (n - 1) * 300 + i + 1)
      return { from: 0, to: 1, series: ids.map((id) => ({ device_id: id, metric: 'cpu.usage', label: '', points: [] })), next_cursor: `c${n}` }
    })
    const w = await mountBoard()
    expect(metricsCalls()).toHaveLength(10)
    const notice = w.find('[data-notice="truncated"]')
    expect(notice.classes()).toEqual(expect.arrayContaining(['notice', 'notice--warn']))
    expect(notice.text()).toBe('Showing the first 3000 series; narrow the devices to see the rest.')
  })

  it('keeps the pages it has when a later page fails, and keeps refreshing', async () => {
    api.mockImplementation(async (_m, path) => {
      const p = String(path)
      if (!p.startsWith('/api/v1/metrics')) return overview
      if (p.includes('cursor=')) throw new ApiError(400, 'bad_request', 'invalid cursor')
      return first
    })
    const w = await mountBoard()
    expect(w.find('[role="alert"]').text()).toBe('The request was not accepted: invalid cursor')
    expect(w.find('[data-notice="truncated"]').text()).toBe('Showing the first 2 series; narrow the devices to see the rest.')
    const chart = w.findComponent({ name: 'MetricChart' })
    expect((chart.props('series') as Array<{ name: string }>).map((s) => s.name)).toEqual(['a', 'b'])
    expect(w.findComponent({ name: 'DataTable' }).findAll('tbody tr').map((r) => r.find('td').text())).toEqual(['b', 'a'])
    expect(metricsCalls()).toHaveLength(2)

    await vi.advanceTimersByTimeAsync(60_000)
    expect(metricsCalls()).toHaveLength(4)
  })

  it('shows only the error when the first page fails', async () => {
    api.mockImplementation(async (_m, path) => {
      if (String(path).startsWith('/api/v1/metrics')) throw new ApiError(400, 'bad_request', 'invalid metric')
      return overview
    })
    const w = await mountBoard()
    expect(w.find('[role="alert"]').text()).toBe('The request was not accepted: invalid metric')
    expect(w.findComponent({ name: 'MetricChart' }).exists()).toBe(false)
    expect(w.find('[data-notice="truncated"]').exists()).toBe(false)
  })

  it('skips the refresh tick while a load is still running', async () => {
    let release: (v: unknown) => void = () => {}
    api.mockImplementation(async (_m, path) => {
      const p = String(path)
      if (!p.startsWith('/api/v1/metrics')) return overview
      if (p.includes('cursor=')) return new Promise((resolve) => (release = resolve))
      return first
    })
    await mountBoard()
    expect(metricsCalls()).toHaveLength(2) // the second page hangs
    await vi.advanceTimersByTimeAsync(180_000)
    expect(metricsCalls()).toHaveLength(2)

    release(second)
    await flushPromises()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(metricsCalls()).toHaveLength(4)
  })

  it('links to the dashboards, which the bottom tab bar has no room for', async () => {
    api.mockResolvedValue({ series: [], items: [], total: 0, online: 0, offline: 0 })
    const w = await mountBoard()
    expect(w.find('.page__head a[href="/dashboards"]').text()).toBe('Dashboards')
  })

  it('maps only the too-many-series refusal to the dedicated text', () => {
    expect(errorText(tooMany())).toBe('Too many series to show at once. Narrow the selection.')
    expect(errorText(new ApiError(400, 'bad_request', 'invalid metric'))).toBe('The request was not accepted: invalid metric')
  })
})
