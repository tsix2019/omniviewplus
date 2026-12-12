import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

const loaded = vi.hoisted(() => ({ app: 0 }))
vi.mock('./boot-app', () => {
  loaded.app++
  return {}
})

const fixture = {
  title: 'Example Status',
  description: '',
  theme: 'dark',
  overall: 'up',
  generated_at: 1790000000000,
  items: [{ name: 'Public API', type: 'device', status: 'up', uptime_24h: 100, uptime_7d: 100, uptime_30d: 100, history: [100] }],
  incidents: [],
}

describe('entry point', () => {
  const fetchMock = vi.fn<typeof fetch>()

  beforeEach(() => {
    vi.resetModules()
    loaded.app = 0
    document.head.innerHTML = ''
    document.body.innerHTML = '<div id="app"></div>'
    window.history.replaceState(null, '', '/')
    fetchMock.mockReset()
    fetchMock.mockImplementation(async () => new Response(JSON.stringify(fixture), { status: 200, headers: { 'Content-Type': 'application/json' } }))
    vi.stubGlobal('fetch', fetchMock)
    vi.stubGlobal('EventSource', vi.fn(() => { throw new Error('the public page must not open a stream') }))
    vi.stubGlobal('XMLHttpRequest', vi.fn(() => { throw new Error('the public page must not use XMLHttpRequest') }))
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    delete document.documentElement.dataset.theme
  })

  async function boot(): Promise<void> {
    const { ready } = await import('./main')
    await ready
    await flushPromises()
  }

  it('renders the status page of the meta tag (custom domain root) with one public request only', async () => {
    document.head.innerHTML = '<meta name="ovp-status-slug" content="main">'
    await boot()
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(String(fetchMock.mock.calls[0]![0])).toBe('/api/v1/public/status/main')
    // No cookies: the panel's session never reaches the public request.
    expect(fetchMock.mock.calls[0]![1]).toMatchObject({ credentials: 'omit' })
    expect(loaded.app).toBe(0)
    expect(document.body.textContent).toContain('Example Status')
    expect(document.documentElement.dataset.theme).toBe('dark')
  })

  it('renders /status/<slug> without the meta tag and still requests nothing else', async () => {
    window.history.replaceState(null, '', '/status/main')
    await boot()
    expect(fetchMock.mock.calls.map((c) => String(c[0]))).toEqual(['/api/v1/public/status/main'])
    expect(loaded.app).toBe(0)
  })

  it('boots the panel for every other path', async () => {
    window.history.replaceState(null, '', '/devices/1')
    await boot()
    expect(loaded.app).toBe(1)
    expect(fetchMock).not.toHaveBeenCalled()
  })
})
