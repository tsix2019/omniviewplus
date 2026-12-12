import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { ApiError, apiFetch } from '@/api/client'
import type { Probe } from '@/models/probeWizard'
import { mountOptions } from '@/test/mount'
import ProbeDetailsDialog from './ProbeDetailsDialog.vue'

const probe = { id: 1, name: 'site', kind: 'http' } as unknown as Probe
type Point = { ts: number; ok_count: number; total: number; latency_ms: number; detail: string }

function serve(points: Point[]): void {
  vi.mocked(apiFetch).mockResolvedValue({ probe_id: 1, from: 0, to: 1, resolution: 'raw', points })
}

async function open() {
  const options = mountOptions()
  const w = mount(ProbeDetailsDialog, {
    props: { open: true, probe },
    global: { ...options.global, stubs: { ...options.global.stubs, MetricChart: true } },
  })
  await flushPromises()
  return w
}

describe('ProbeDetailsDialog', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
  })

  it('says when the last 6 hours hold no result', async () => {
    serve([])
    const w = await open()
    expect(w.text()).toContain('No results in the last 6 hours.')
    expect(w.find('[data-detail="last-failure"]').exists()).toBe(false)
  })

  it('says when nothing failed', async () => {
    serve([{ ts: 1, ok_count: 1, total: 1, latency_ms: 5, detail: '' }])
    const w = await open()
    expect(w.text()).toContain('1 checks, 0 failed')
    expect(w.text()).toContain('No failure in the last 6 hours.')
    expect(w.find('[data-detail="last-failure"]').exists()).toBe(false)
  })

  it('shows a failure without a recorded reason', async () => {
    serve([{ ts: 1, ok_count: 0, total: 1, latency_ms: 0, detail: '' }])
    const w = await open()
    expect(w.find('[data-detail="last-failure"]').text()).toBe('No reason was recorded.')
  })

  it('shows the latest failure, not an older one', async () => {
    serve([
      { ts: 1, ok_count: 0, total: 1, latency_ms: 0, detail: 'old' },
      { ts: 2, ok_count: 0, total: 1, latency_ms: 0, detail: 'new' },
      { ts: 3, ok_count: 1, total: 1, latency_ms: 5, detail: '' },
    ])
    const w = await open()
    expect(w.find('[data-detail="last-failure"]').text()).toBe('new')
  })

  it('says the history could not be loaded', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(500, 'internal', 'boom'))
    const w = await open()
    expect(w.find('.p2-hint[data-kind="error"]').text()).toBe('Could not load the data. Try again.')
    expect(w.text()).not.toContain('No results')
  })
})
