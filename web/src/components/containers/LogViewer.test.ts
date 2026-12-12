import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter, type Router } from 'vue-router'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/models/logStream', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/models/logStream')>()),
  openLogStream: vi.fn(),
}))
vi.mock('@/utils/navigation', () => ({ hardNavigate: vi.fn() }))
vi.mock('@/models/lineAssembler', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/models/lineAssembler')>()
  return { ...actual, filterLines: vi.fn(actual.filterLines) }
})

import { HIDDEN_GRACE_MS } from '@/api/sse'
import { filterLines } from '@/models/lineAssembler'
import { CONNECTION_LOST, openLogStream, type LogStreamHandlers } from '@/models/logStream'
import { useAuthStore } from '@/stores/auth'
import { mountOptions } from '@/test/mount'
import { signInAs } from '@/test/session'
import { hardNavigate } from '@/utils/navigation'
import LogViewer from './LogViewer.vue'

const blank = { render: () => null }
function routerAt(): Router {
  return createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/', name: 'overview', component: blank },
      { path: '/devices/:id/containers/:name', name: 'container-detail', component: blank },
      { path: '/login', name: 'login', component: blank, meta: { public: true } },
      { path: '/account', name: 'account', component: blank },
      { path: '/setup', name: 'setup', component: blank, meta: { public: true } },
    ],
  })
}

// options gives the viewer a router as well: refusals go through the
// global error routing, which needs the current route.
function options(router: Router = routerAt()): ReturnType<typeof mountOptions> {
  const o = mountOptions()
  o.global.plugins.push(router)
  return o
}

// Mounted viewers listen on document: unmount each one after its test.
enableAutoUnmount(afterEach)

const stop = vi.fn()

function lastHandlers(): LogStreamHandlers {
  const calls = vi.mocked(openLogStream).mock.calls
  return calls[calls.length - 1]![1]
}

// New lines are drawn at most every 150 ms; FRAME is a little more.
const FRAME = 200
async function settle(w: { vm: { $nextTick(): Promise<void> } }): Promise<void> {
  vi.advanceTimersByTime(FRAME)
  await w.vm.$nextTick()
}

let hidden = false
function setHidden(value: boolean): void {
  hidden = value
  document.dispatchEvent(new Event('visibilitychange'))
}

describe('LogViewer', () => {
  beforeEach(() => {
    stop.mockClear()
    vi.mocked(openLogStream).mockReset()
    vi.mocked(openLogStream).mockReturnValue(stop)
    hidden = false
    Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden })
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('opens the stream and shows assembled lines', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    expect(vi.mocked(openLogStream).mock.calls[0]![0]).toBe('/api/v1/devices/7/containers/web/logs?tail=100&follow=true')
    expect(w.text()).toContain('Connecting…')
    const h = lastHandlers()
    h.onOpen()
    h.onText('one\ntw', 1)
    h.onText('o\n', 2)
    await settle(w)
    expect(w.find('[data-log]').text()).toBe('one\ntwo')
    expect(w.text()).toContain('Live')
    expect(w.text()).toContain('Showing 2 of 2 lines')
  })

  it('announces only stream state changes, not the log text or the line count', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    const h = lastHandlers()
    h.onOpen()
    h.onText('a\nb\n', 1)
    await settle(w)
    const log = w.find('[data-log]')
    // The body is rewritten on every chunk: it must not be a live region.
    expect(log.attributes('aria-live')).toBe('off')
    expect(log.attributes('role')).toBe('region')
    expect(log.attributes('aria-label')).toBe('Log output of web')
    // The only live region holds the stream state; the count changes with every chunk.
    const live = w.findAll('[role="status"], [role="log"], [role="alert"], [aria-live="polite"], [aria-live="assertive"]')
    expect(live.map((e) => e.text())).toEqual(['Live'])
    expect(w.text()).toContain('Showing 2 of 2 lines')
  })

  it('draws a burst of chunks once, and does not filter again while paused', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    const h = lastHandlers()
    await settle(w)
    vi.mocked(filterLines).mockClear()
    for (let i = 0; i < 20; i++) {
      h.onText(`line ${i}\n`, i)
      await w.vm.$nextTick()
    }
    await settle(w)
    expect(filterLines).toHaveBeenCalledTimes(1)
    expect(w.text()).toContain('Showing 20 of 20 lines')
    await w.find('[data-action="pause"]').trigger('click')
    vi.mocked(filterLines).mockClear()
    for (let i = 0; i < 20; i++) {
      h.onText(`more ${i}\n`, i)
      await settle(w)
    }
    expect(filterLines).not.toHaveBeenCalled()
    expect(w.text()).toContain('Showing 20 of 40 lines')
  })

  it('shows log text as plain text, never as markup', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    lastHandlers().onText('<img src=x onerror="alert(1)"> <a href="https://evil.example">x</a>\n', 1)
    await settle(w)
    const log = w.find('[data-log]')
    expect(log.find('img').exists()).toBe(false)
    expect(log.find('a').exists()).toBe(false)
    expect(log.text()).toBe('<img src=x onerror="alert(1)"> <a href="https://evil.example">x</a>')
  })

  it('filters by keyword without losing lines', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    lastHandlers().onText('GET /a 200\nGET /b 500\n', 1)
    await settle(w)
    await w.find('input[type="search"]').setValue('500')
    expect(w.find('[data-log]').text()).toBe('GET /b 500')
    expect(w.text()).toContain('Showing 1 of 2 lines')
  })

  it('freezes the view while paused and catches up on resume', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    const h = lastHandlers()
    h.onText('a\n', 1)
    await w.find('[data-action="pause"]').trigger('click')
    h.onText('b\n', 2)
    await settle(w)
    expect(w.find('[data-log]').text()).toBe('a')
    expect(w.text()).toContain('Paused')
    await w.find('[data-action="pause"]').trigger('click')
    expect(w.find('[data-log]').text()).toBe('a\nb')
  })

  it('shows the end reason, flushes the last partial line and offers to reconnect', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    const h = lastHandlers()
    h.onText('partial', 1)
    h.onEnd('time limit reached')
    await settle(w)
    expect(w.find('[data-log]').text()).toBe('partial')
    // A documented reason is translated (A8-3).
    expect(w.text()).toContain('The stream ended: the 30-minute limit was reached.')
    await w.find('[data-action="reconnect"]').trigger('click')
    expect(openLogStream).toHaveBeenCalledTimes(2)
    // The reconnect starts from a cleared buffer: the tail is sent again.
    expect(w.find('[data-log]').text()).toBe('')
  })

  it('shows an undocumented end reason as sent, and a lost connection', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    lastHandlers().onEnd('Error: \u001b]0;title\u0007No such \u202econtainer: web')
    await settle(w)
    // Shown as sent, but cleaned like a log line.
    expect(w.find('[role="status"]').text()).toBe('The stream ended: Error: No such container: web')
    await w.find('[data-action="reconnect"]').trigger('click')
    lastHandlers().onEnd(CONNECTION_LOST)
    await settle(w)
    expect(w.text()).toContain('The connection was lost.')
  })

  it('explains a refused stream', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    lastHandlers().onFail('agent_offline', 409)
    await settle(w)
    expect(w.text()).toContain('The agent is offline.')
    expect(w.find('[data-action="reconnect"]').exists()).toBe(true)
  })

  it('sends the user to the login page, back to this page, when the session has ended', async () => {
    const router = routerAt()
    await router.push('/devices/7/containers/web?from=tab')
    const o = options(router)
    signInAs('operator')
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...o })
    lastHandlers().onFail('unauthorized', 401)
    await settle(w)
    expect(useAuthStore().user).toBeNull()
    expect(hardNavigate).toHaveBeenCalledTimes(1)
    const target = new URL(vi.mocked(hardNavigate).mock.calls[0]![0], 'http://hub')
    expect(target.pathname).toBe('/login')
    expect(target.searchParams.get('redirect')).toBe('/devices/7/containers/web?from=tab')
  })

  it('routes a required password change like every other request', async () => {
    const router = routerAt()
    await router.push('/devices/7/containers/web')
    const o = options(router)
    signInAs('operator')
    mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...o })
    lastHandlers().onFail('password_change_required', 403)
    await flushPromises()
    expect(useAuthStore().user?.must_change_password).toBe(true)
    expect(router.currentRoute.value.fullPath).toBe('/account?force=1')
    expect(hardNavigate).not.toHaveBeenCalled()
  })

  it('reopens the stream when the tail changes and stops it on unmount', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    await w.find('select').setValue('500')
    expect(stop).toHaveBeenCalledTimes(1)
    expect(vi.mocked(openLogStream).mock.calls[1]![0]).toContain('tail=500')
    w.unmount()
    expect(stop).toHaveBeenCalledTimes(2)
  })

  it('clears its draw and hidden-tab timers on unmount', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    const h = lastHandlers()
    h.onOpen()
    // A chunk schedules a draw, and hiding the tab schedules the close.
    h.onText('a\n', 1)
    setHidden(true)
    expect(vi.getTimerCount()).toBe(2)
    w.unmount()
    expect(vi.getTimerCount()).toBe(0)
    expect(stop).toHaveBeenCalledTimes(1)
    vi.advanceTimersByTime(HIDDEN_GRACE_MS)
    expect(stop).toHaveBeenCalledTimes(1)
  })

  it('reopens the stream for another container', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    lastHandlers().onText('old\n', 1)
    await w.setProps({ name: 'db' })
    expect(stop).toHaveBeenCalledTimes(1)
    expect(vi.mocked(openLogStream).mock.calls[1]![0]).toBe('/api/v1/devices/7/containers/db/logs?tail=100&follow=true')
    expect(w.find('[data-log]').text()).toBe('')
  })

  it('closes the stream while the tab is hidden and reopens it into a cleared buffer', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    const h = lastHandlers()
    h.onOpen()
    h.onText('a\nb\n', 1)
    // A short switch away keeps the stream.
    setHidden(true)
    vi.advanceTimersByTime(HIDDEN_GRACE_MS - 1)
    setHidden(false)
    vi.advanceTimersByTime(HIDDEN_GRACE_MS)
    expect(stop).not.toHaveBeenCalled()
    // A longer one closes it, so it holds no agent slot or browser connection.
    setHidden(true)
    vi.advanceTimersByTime(HIDDEN_GRACE_MS)
    expect(stop).toHaveBeenCalledTimes(1)
    await settle(w)
    expect(w.text()).toContain('The stream was closed while the tab was hidden.')
    expect(w.find('[data-log]').text()).toBe('a\nb')
    setHidden(false)
    await settle(w)
    expect(openLogStream).toHaveBeenCalledTimes(2)
    // The tail lines come again, so the old ones are not kept twice.
    expect(w.find('[data-log]').text()).toBe('')
    w.unmount()
    // The listener is gone with the component.
    setHidden(true)
    vi.advanceTimersByTime(HIDDEN_GRACE_MS)
    setHidden(false)
    expect(openLogStream).toHaveBeenCalledTimes(2)
  })

  it('does not reopen a stream that had ended when the tab is shown again', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    lastHandlers().onEnd('')
    setHidden(true)
    vi.advanceTimersByTime(HIDDEN_GRACE_MS)
    setHidden(false)
    await settle(w)
    expect(openLogStream).toHaveBeenCalledTimes(1)
    expect(w.text()).toContain('The stream ended.')
  })

  it('keeps the end reason of a stream that ends during the hidden grace time', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    const h = lastHandlers()
    h.onOpen()
    setHidden(true)
    h.onEnd('time limit reached')
    vi.advanceTimersByTime(HIDDEN_GRACE_MS)
    setHidden(false)
    await settle(w)
    expect(openLogStream).toHaveBeenCalledTimes(1)
    expect(w.find('[role="status"]').text()).toBe('The stream ended: the 30-minute limit was reached.')
    expect(w.find('[data-action="reconnect"]').exists()).toBe(true)
  })

  it('keeps the frozen lines of a paused viewer that was closed while hidden', async () => {
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    const h = lastHandlers()
    h.onOpen()
    h.onText('a\n', 1)
    await w.find('[data-action="pause"]').trigger('click')
    h.onText('b\n', 2)
    setHidden(true)
    vi.advanceTimersByTime(HIDDEN_GRACE_MS)
    expect(stop).toHaveBeenCalledTimes(1)
    setHidden(false)
    await settle(w)
    // No automatic reopen: that would replace what the user was reading.
    expect(openLogStream).toHaveBeenCalledTimes(1)
    expect(w.find('[data-log]').text()).toBe('a')
    expect(w.find('[role="status"]').text()).toBe('The stream was closed while the tab was hidden. Reconnect to continue.')
    expect(w.find('[data-action="download"]').attributes('disabled')).toBeUndefined()
    await w.find('[data-action="reconnect"]').trigger('click')
    expect(openLogStream).toHaveBeenCalledTimes(2)
  })

  it('downloads the whole buffer, ignoring the filter', async () => {
    // jsdom has no object URLs; add the two functions the download uses.
    const blobs: Blob[] = []
    Object.assign(URL, { createObjectURL: (b: Blob) => (blobs.push(b), 'blob:x'), revokeObjectURL: vi.fn() })
    let name = ''
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      name = this.download
    })
    const w = mount(LogViewer, { props: { deviceId: 7, name: 'web' }, ...options() })
    lastHandlers().onText('a\nb\n', 1)
    await settle(w)
    await w.find('input[type="search"]').setValue('a')
    await w.find('[data-action="pause"]').trigger('click')
    lastHandlers().onText('c\n', 2)
    await w.find('[data-action="download"]').trigger('click')
    expect(click).toHaveBeenCalledTimes(1)
    expect(name).toMatch(/^web-.+\.log$/)
    // Every buffered line, not only the filtered or the frozen ones.
    expect(blobs[0]!.size).toBe('a\nb\nc\n'.length)
  })
})
