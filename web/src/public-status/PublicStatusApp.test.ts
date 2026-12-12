import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { applyTheme } from './boot'
import PublicStatusApp from './PublicStatusApp.vue'

enableAutoUnmount(afterEach)
afterEach(() => {
  vi.useRealTimers()
  delete document.documentElement.dataset.theme
})

const status = {
  title: 'Example Status',
  description: 'Service health',
  theme: 'dark',
  overall: 'degraded',
  generated_at: Date.UTC(2027, 0, 15, 12),
  items: [
    { name: 'Core', type: 'heading', status: 'unknown', uptime_24h: null, uptime_7d: null, uptime_30d: null, history: [] },
    { name: 'Public API', type: 'device', status: 'up', uptime_24h: 100, uptime_7d: 99.95, uptime_30d: null, history: [100, null, 97] },
    { name: 'Website', type: 'probe', status: 'down', uptime_24h: 80, uptime_7d: 98, uptime_30d: 99, history: [] },
  ],
  incidents: [{ title: 'Website unreachable', status: 'investigating', body: 'Line one\n<b>two</b>', created_at: 1, updated_at: 2 }],
}

function reply(code: number, body?: unknown, headers: Record<string, string> = {}): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), { status: code, headers: { 'Content-Type': 'application/json', ...headers } })
}

// flushPromises schedules with setImmediate, which these fakes leave alone.
const TIMERS: Parameters<typeof vi.useFakeTimers>[0] = { toFake: ['setTimeout', 'clearTimeout', 'setInterval', 'clearInterval', 'Date'] }

describe('PublicStatusApp', () => {
  it('shows the page with only the public request', async () => {
    const fetchFn = vi.fn(async () => reply(200, status))
    const w = mount(PublicStatusApp, { props: { slug: 'main', locale: 'en', fetchFn } })
    await flushPromises()
    expect(fetchFn).toHaveBeenCalledTimes(1)
    expect(fetchFn).toHaveBeenCalledWith('/api/v1/public/status/main', { credentials: 'omit', headers: { Accept: 'application/json' } })
    const text = w.text()
    expect(text).toContain('Example Status')
    expect(text).toContain('Some systems are degraded')
    expect(w.find('h2.ps-heading').text()).toBe('Core')
    expect(text).toContain('Public API')
    expect(text).toContain('99.95%')
    expect(text).toContain('No data')
    expect(text).toContain('Website unreachable')
    expect(text).toContain('<b>two</b>')
    expect(w.find('b').exists()).toBe(false)
    // The body keeps its line break (rendered with white-space: pre-wrap).
    expect(w.find('.ps-body').element.textContent).toBe('Line one\n<b>two</b>')
    expect(w.findAll('[data-level]').map((b) => b.attributes('data-level'))).toEqual(['ok', 'none', 'warn'])
    expect(w.emitted('theme')).toEqual([['dark']])
    expect(document.title).toBe('Example Status')
  })

  it('says when the page does not exist', async () => {
    const w = mount(PublicStatusApp, { props: { slug: 'nope', locale: 'en', fetchFn: vi.fn(async () => reply(404, { error: { code: 'not_found', message: 'x' } })) } })
    await flushPromises()
    expect(w.text()).toContain('This status page does not exist.')
    expect(w.find('button').exists()).toBe(false)
  })

  it('offers a retry when rate limited', async () => {
    const fetchFn = vi.fn(async () => reply(429, { error: { code: 'rate_limited', message: 'x' } }))
    const w = mount(PublicStatusApp, { props: { slug: 'main', locale: 'zh-CN', fetchFn } })
    await flushPromises()
    expect(w.text()).toContain('访问过于频繁')
    fetchFn.mockResolvedValueOnce(reply(200, status))
    await w.find('button').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Example Status')
  })

  it('holds the retry for the Retry-After wait the hub names', async () => {
    vi.useFakeTimers(TIMERS)
    const fetchFn = vi.fn(async () => reply(429, { error: { code: 'rate_limited', message: 'x' } }, { 'Retry-After': '3' }))
    const w = mount(PublicStatusApp, { props: { slug: 'main', locale: 'en', fetchFn } })
    await flushPromises()
    expect(w.text()).toContain('Too many requests.')
    expect(w.text()).toContain('You can try again in 3 s.')
    expect((w.find('button').element as HTMLButtonElement).disabled).toBe(true)
    vi.advanceTimersByTime(2000)
    await nextTick()
    expect(w.text()).toContain('You can try again in 1 s.')
    vi.advanceTimersByTime(1000)
    await nextTick()
    expect(w.text()).not.toContain('You can try again in')
    expect((w.find('button').element as HTMLButtonElement).disabled).toBe(false)
    fetchFn.mockResolvedValueOnce(reply(200, status))
    await w.find('button').trigger('click')
    await flushPromises()
    expect(w.text()).toContain('Example Status')
  })

  it('refreshes every minute, keeps the last view when a refresh fails and pauses while the tab is hidden', async () => {
    vi.useFakeTimers(TIMERS)
    const fetchFn = vi.fn(async () => reply(200, status))
    const w = mount(PublicStatusApp, { props: { slug: 'main', locale: 'en', fetchFn } })
    await flushPromises()
    expect(fetchFn).toHaveBeenCalledTimes(1)

    fetchFn.mockResolvedValueOnce(reply(500, { error: { code: 'internal', message: 'x' } }))
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(fetchFn).toHaveBeenCalledTimes(2)
    expect(w.text()).toContain('Example Status')
    expect(w.find('[role="alert"]').exists()).toBe(false)

    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(true)
    vi.advanceTimersByTime(180_000)
    await flushPromises()
    expect(fetchFn).toHaveBeenCalledTimes(2)

    hidden.mockReturnValue(false)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(fetchFn).toHaveBeenCalledTimes(3)
    vi.advanceTimersByTime(59_999)
    await flushPromises()
    expect(fetchFn).toHaveBeenCalledTimes(3)
    vi.advanceTimersByTime(1)
    await flushPromises()
    expect(fetchFn).toHaveBeenCalledTimes(4)

    w.unmount()
    vi.advanceTimersByTime(600_000)
    document.dispatchEvent(new Event('visibilitychange'))
    await flushPromises()
    expect(fetchFn).toHaveBeenCalledTimes(4)
  })

  it('drops the view once the page is unpublished', async () => {
    vi.useFakeTimers(TIMERS)
    const fetchFn = vi.fn(async () => reply(200, status))
    const w = mount(PublicStatusApp, { props: { slug: 'main', locale: 'en', fetchFn } })
    await flushPromises()
    fetchFn.mockResolvedValueOnce(reply(404, { error: { code: 'not_found', message: 'x' } }))
    vi.advanceTimersByTime(60_000)
    await flushPromises()
    expect(w.text()).toContain('This status page does not exist.')
    expect(w.text()).not.toContain('Public API')
  })
})

describe('applyTheme', () => {
  it('sets light or dark and follows the system otherwise', () => {
    applyTheme('dark')
    expect(document.documentElement.dataset.theme).toBe('dark')
    applyTheme('light')
    expect(document.documentElement.dataset.theme).toBe('light')
    applyTheme('auto')
    expect(document.documentElement.dataset.theme).toBeUndefined()
    applyTheme('light')
    applyTheme('<x>' as never)
    expect(document.documentElement.dataset.theme).toBeUndefined()
  })
})
