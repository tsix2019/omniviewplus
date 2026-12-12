import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { ApiError, apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import MetricPanel from './MetricPanel.vue'

const props = { deviceId: 7, metric: 'temp.celsius', unit: 'celsius', title: 'Temperature', range: '1h' } as const

function mountPanel() {
  const options = mountOptions()
  return mount(MetricPanel, { props, global: { ...options.global, stubs: { ...options.global.stubs, BaseChart: true } } })
}

describe('MetricPanel', () => {
  it('says it is loading, not that there is no data, until the first answer', async () => {
    let answer: (v: unknown) => void = () => {}
    vi.mocked(apiFetch).mockReturnValueOnce(new Promise((resolve) => (answer = resolve)) as never)
    const w = mountPanel()
    expect(w.text()).toContain('Loading…')
    expect(w.text()).not.toContain('No data yet.')
    answer({ series: [] })
    await flushPromises()
    expect(w.text()).not.toContain('Loading…')
    expect(w.text()).toContain('No data yet.')
  })

  it('draws the series once they arrive', async () => {
    vi.mocked(apiFetch).mockResolvedValueOnce({ series: [{ label: 'cpu', points: [{ ts: 1, avg: 40, max: 41 }] }] })
    const w = mountPanel()
    await flushPromises()
    expect(w.findComponent({ name: 'BaseChart' }).exists()).toBe(true)
    expect(w.text()).not.toContain('Loading…')
  })

  it('shows an error when the first load fails', async () => {
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(500, 'internal', 'boom'))
    const w = mountPanel()
    await flushPromises()
    expect(w.text()).toContain('Could not load the data.')
    expect(w.text()).not.toContain('Loading…')
  })
})
