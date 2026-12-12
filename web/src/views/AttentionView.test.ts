import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { defineComponent, h, nextTick, ref } from 'vue'
import AttentionBadge from '@/components/attention/AttentionBadge.vue'
import { mountOptions } from '@/test/mount'
import AttentionView from './AttentionView.vue'

const items = [
  { kind: 'disk_forecast', severity: 'warning', device_id: 1, title: 'web-1: /data', detail: 'full in 9 days', value: 9.2, link: '/devices/1' },
  { kind: 'cert_expiring', severity: 'critical', device_id: null, title: 'site cert', detail: '', value: 3, link: '/probes' },
  { kind: 'pkg_updates', severity: 'info', device_id: 2, title: 'nas', detail: '', value: 12, link: '/devices/2' },
]

function linkTo(w: VueWrapper, text: string): unknown {
  return w.findAllComponents({ name: 'RouterLinkStub' }).find((l) => l.text() === text)?.props('to')
}

describe('AttentionView', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockResolvedValue({ generated_at: 1790000000000, items })
  })

  it('groups items by severity with localised details and links', async () => {
    const w = mount(AttentionView, mountOptions())
    await flushPromises()
    const groups = w.findAll('[data-severity]')
    expect(groups.map((g) => g.attributes('data-severity'))).toEqual(['critical', 'warning', 'info'])
    expect(groups[0].text()).toContain('Critical (1)')
    expect(groups[0].text()).toContain('site cert')
    expect(groups[0].text()).toContain('Certificate expires in 3 days')
    expect(groups[1].text()).toContain('Expected to be full in 9 days')
    expect(groups[2].text()).toContain('12 package updates available')
    expect(linkTo(w, 'site cert')).toEqual({ name: 'probes' })
    expect(linkTo(w, 'web-1: /data')).toEqual({ name: 'device', params: { id: 1 } })
  })

  it('filters by kind', async () => {
    const w = mount(AttentionView, mountOptions())
    await flushPromises()
    await w.find('[data-kind-filter="pkg_updates"]').trigger('click')
    expect(w.findAll('[data-item]')).toHaveLength(1)
    expect(w.find('[data-kind-filter="pkg_updates"]').attributes('aria-pressed')).toBe('true')
    await w.find('[data-kind-filter="pkg_updates"]').trigger('click')
    expect(w.findAll('[data-item]')).toHaveLength(3)
  })

  it('says all is well when there is nothing', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ generated_at: 1, items: [] })
    const w = mount(AttentionView, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('Nothing needs attention.')
  })

  it('shows item text as plain text and never links from it', async () => {
    vi.mocked(apiFetch).mockResolvedValue({
      generated_at: 1,
      items: [
        { kind: 'firing_alert', severity: 'critical', device_id: null, title: '<img src=x onerror=alert(1)>', detail: '<b>cpu</b> 97%', value: 97, link: 'javascript:alert(1)' },
        { kind: 'agent_offline', severity: 'critical', device_id: null, title: 'orphan', detail: '', value: 9, link: '/devices/9' },
        { kind: 'firing_alert', severity: 'warning', device_id: 4, title: 'disk on db', detail: '', value: 91, link: '/devices/4' },
      ],
    })
    const w = mount(AttentionView, mountOptions())
    await flushPromises()
    expect(w.find('img').exists()).toBe(false)
    expect(w.find('b').exists()).toBe(false)
    expect(w.text()).toContain('<img src=x onerror=alert(1)>')
    expect(w.text()).toContain('<b>cpu</b> 97%')
    expect(linkTo(w, '<img src=x onerror=alert(1)>')).toEqual({ name: 'alerts' })
    expect(linkTo(w, 'orphan')).toBeUndefined()
    expect(linkTo(w, 'disk on db')).toEqual({ name: 'alerts' })
    expect(w.text()).toContain('orphan')
  })

  it('says it is loading, not that all is well, until the first answer', async () => {
    vi.mocked(apiFetch).mockReturnValue(new Promise(() => {}) as never)
    const w = mount(AttentionView, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('Loading…')
    expect(w.text()).not.toContain('Nothing needs attention.')
  })

  it('shows a failed first load as an error', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new Error('down'))
    const w = mount(AttentionView, mountOptions())
    await flushPromises()
    expect(w.find('[data-kind="error"]').exists()).toBe(true)
    expect(w.text()).not.toContain('Nothing needs attention.')
  })
})

describe('AttentionView refresh', () => {
  let hidden = false
  beforeEach(() => {
    hidden = false
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden })
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] })
    vi.mocked(apiFetch).mockReset()
    vi.mocked(apiFetch).mockResolvedValue({ generated_at: 1790000000000, items })
  })
  afterEach(() => {
    vi.useRealTimers()
    Reflect.deleteProperty(document, 'hidden')
  })

  it('polls every minute but not while hidden or still loading', async () => {
    const w = mount(AttentionView, mountOptions())
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledTimes(1)
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledTimes(2)

    hidden = true
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledTimes(2)

    hidden = false
    vi.mocked(apiFetch).mockReturnValue(new Promise(() => {}) as never)
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledTimes(3)
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledTimes(3)
    w.unmount()
  })

  it('keeps the rows and says they are stale when a refresh fails', async () => {
    const w = mount(AttentionView, mountOptions())
    await flushPromises()
    expect(w.find('[data-notice="stale"]').exists()).toBe(false)
    vi.mocked(apiFetch).mockRejectedValue(new Error('down'))
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(w.findAll('[data-item]')).toHaveLength(3)
    expect(w.find('[data-notice="stale"]').text()).toBe('Could not refresh the list. These items may be out of date.')
    w.unmount()
  })

  it('shares one timer with the overview badge', async () => {
    const page = ref(true)
    const Both = defineComponent({ render: () => [h(AttentionBadge), page.value ? h(AttentionView) : null] })
    const w = mount(Both, mountOptions())
    await flushPromises()
    expect(vi.getTimerCount()).toBe(1)
    expect(apiFetch).toHaveBeenCalledTimes(1)
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledTimes(2)
    // The badge keeps polling once the page is gone.
    page.value = false
    await nextTick()
    expect(vi.getTimerCount()).toBe(1)
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledTimes(3)
    w.unmount()
    expect(vi.getTimerCount()).toBe(0)
  })

  it('clears the stale notice after a later success', async () => {
    const w = mount(AttentionView, mountOptions())
    await flushPromises()
    vi.mocked(apiFetch).mockRejectedValue(new Error('down'))
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(w.find('[data-notice="stale"]').exists()).toBe(true)
    vi.mocked(apiFetch).mockResolvedValue({ generated_at: 1790000060000, items })
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(w.find('[data-notice="stale"]').exists()).toBe(false)
    w.unmount()
  })

  it('keeps the empty state and adds the stale notice when a refresh after an empty list fails', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ generated_at: 1790000000000, items: [] })
    const w = mount(AttentionView, mountOptions())
    await flushPromises()
    vi.mocked(apiFetch).mockRejectedValue(new Error('down'))
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(w.find('[data-kind="error"]').exists()).toBe(false)
    expect(w.find('[data-notice="stale"]').exists()).toBe(true)
    expect(w.text()).toContain('Nothing needs attention.')
    w.unmount()
  })

  it('drops a kind filter whose kind a refresh removed', async () => {
    const w = mount(AttentionView, mountOptions())
    await flushPromises()
    await w.find('[data-kind-filter="pkg_updates"]').trigger('click')
    expect(w.findAll('[data-item]')).toHaveLength(1)
    vi.mocked(apiFetch).mockResolvedValue({ generated_at: 1790000060000, items: items.filter((i) => i.kind !== 'pkg_updates') })
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(w.find('[data-kind-filter="pkg_updates"]').exists()).toBe(false)
    expect(w.findAll('[data-item]')).toHaveLength(2)
    expect(w.findAll('[aria-pressed="true"]')).toHaveLength(0)
    w.unmount()
  })

  it('stops polling when it leaves the page', async () => {
    const w = mount(AttentionView, mountOptions())
    await flushPromises()
    w.unmount()
    vi.advanceTimersByTime(180_000)
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledTimes(1)
  })
})
