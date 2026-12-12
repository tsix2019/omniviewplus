import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { ApiError, apiFetch } from '@/api/client'
import type { Overview } from '@/api/types'
import { mountOptions } from '@/test/mount'
import OverviewView from './OverviewView.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/api/sse', () => ({ openStream: vi.fn(() => vi.fn()) }))
const api = vi.mocked(apiFetch)
const Blank = { render: () => null }

const data: Overview = {
  summary: { total: 3, online: 2, offline: 1, never_connected: 0, firing_alerts: 0, failing_probes: 0 },
  groups: [],
  devices: [],
}

async function render() {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', name: 'overview', component: OverviewView }, { path: '/alerts', name: 'alerts', component: Blank }] })
  await router.push('/')
  const opts = mountOptions()
  // The attention badge has its own tests and its own request.
  const w = mount(OverviewView, { global: { ...opts.global, plugins: [...opts.global.plugins, router], stubs: { ...opts.global.stubs, AttentionBadge: true } } })
  await flushPromises()
  return w
}

describe('OverviewView first load', () => {
  it('shows the error with a retry instead of zero counts, then the data once it loads', async () => {
    api.mockReset()
    api.mockRejectedValueOnce(new ApiError(0, 'network', 'down'))
    const w = await render()
    expect(w.text()).toContain('The hub cannot be reached. Check your connection.')
    expect(w.text()).not.toContain('0 devices')
    expect(w.find('[aria-label="Summary"]').exists()).toBe(false)

    api.mockResolvedValueOnce(data)
    await w.findAll('button').find((b) => b.text() === 'Retry')!.trigger('click')
    await flushPromises()
    expect(w.text()).toContain('3 devices')
    expect(w.find('[aria-label="Summary"]').exists()).toBe(true)
    expect(w.text()).not.toContain('Retry')
  })

  it('puts the attention badge above the summary', async () => {
    api.mockReset()
    api.mockResolvedValueOnce(data)
    const w = await render()
    const html = w.html()
    expect(html).toContain('attention-badge-stub')
    expect(html.indexOf('attention-badge-stub')).toBeLessThan(html.indexOf('aria-label="Summary"'))
  })

  it('says it is loading until the first answer', async () => {
    api.mockReset()
    api.mockReturnValueOnce(new Promise(() => {}) as never)
    const w = await render()
    expect(w.text()).toContain('Loading…')
    expect(w.find('[aria-label="Summary"]').exists()).toBe(false)
  })
})
