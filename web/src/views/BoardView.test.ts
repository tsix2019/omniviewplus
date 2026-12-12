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

async function mountBoard() {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/board', name: 'board', component: BoardView }, { path: '/devices/:id', name: 'device', component: BoardView }, { path: '/dashboards', name: 'dashboards', component: BoardView }] })
  await router.push('/board')
  const opts = mountOptions()
  const w = mount(BoardView, { global: { ...opts.global, plugins: [...opts.global.plugins, router], stubs: { teleport: true } } })
  await flushPromises()
  return w
}

describe('BoardView', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    api.mockReset()
  })
  afterEach(() => vi.useRealTimers())

  it('shows a readable message instead of the chart on "too many series" and does not retry', async () => {
    api.mockImplementation(async (_m, path) => {
      if (String(path).startsWith('/api/v1/metrics')) throw tooMany()
      return { items: [], total: 0, online: 0, offline: 0 }
    })
    const w = await mountBoard()
    const alert = w.find('[role="alert"]')
    expect(alert.text()).toBe('Too many series to show at once. Narrow the selection.')
    expect(w.find('[role="img"]').exists()).toBe(false)
    expect(metricsCalls()).toHaveLength(1)

    await vi.advanceTimersByTimeAsync(180_000)
    expect(metricsCalls()).toHaveLength(1)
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
