import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import { useAttentionStore } from '@/stores/attention'
import AttentionBadge from './AttentionBadge.vue'

describe('AttentionBadge', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockResolvedValue({ generated_at: 1, items: [] })
  })

  it('links to the attention page with the counts', async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      generated_at: 1,
      items: [
        { kind: 'agent_offline', severity: 'critical', device_id: 1, title: 'a', detail: '', value: 6, link: '/devices/1' },
        { kind: 'pkg_updates', severity: 'info', device_id: 1, title: 'a', detail: '', value: 2, link: '/devices/1' },
      ],
    })
    const w = mount(AttentionBadge, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('2 items need attention')
    expect(w.text()).toContain('1 critical')
    expect(w.findComponent({ name: 'RouterLinkStub' }).props('to')).toEqual({ name: 'attention' })
  })

  it('says one item in the singular and leaves out a zero critical count', async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      generated_at: 1,
      items: [{ kind: 'pkg_updates', severity: 'info', device_id: 1, title: 'a', detail: '', value: 2, link: '/devices/1' }],
    })
    const w = mount(AttentionBadge, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('1 item needs attention')
    expect(w.text()).not.toContain('critical')
  })

  it('stays quiet when nothing needs attention', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ generated_at: 1, items: [] })
    const w = mount(AttentionBadge, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('Nothing needs attention.')
  })

  it('keeps saying nothing needs attention while the list reloads', async () => {
    const w = mount(AttentionBadge, mountOptions())
    await flushPromises()
    vi.mocked(apiFetch).mockReturnValue(new Promise(() => {}))
    void useAttentionStore().load(true)
    await flushPromises()
    expect(w.text()).toContain('Nothing needs attention.')
  })

  it('says nothing before the first answer', () => {
    vi.mocked(apiFetch).mockReturnValue(new Promise(() => {}))
    const w = mount(AttentionBadge, mountOptions())
    expect(w.text()).toBe('')
  })

  it('shows nothing when the list cannot be loaded', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new Error('down'))
    const w = mount(AttentionBadge, mountOptions())
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/attention')
    expect(w.text()).toBe('')
  })
})
