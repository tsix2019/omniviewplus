import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { ApiError, apiFetch } from '@/api/client'
import { confirmAction, settleConfirm } from '@/composables/useConfirm'
import { dismissToast, toasts } from '@/components/toast'
import { useAuthStore } from '@/stores/auth'
import { mountOptions } from '@/test/mount'
import App from './App.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/api/sse', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/sse')>()), openStream: vi.fn(() => vi.fn()) }))
const api = vi.mocked(apiFetch)
const Blank = { render: () => null }

async function render() {
  const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/', name: 'overview', component: Blank }, { path: '/board', name: 'board', component: Blank }] })
  await router.push('/board')
  const opts = mountOptions()
  useAuthStore().replaceUser({ id: 1, username: 'u', role: 'viewer', locale: '', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 })
  const w = mount(App, {
    attachTo: document.body,
    global: {
      ...opts.global,
      plugins: [...opts.global.plugins, router],
      stubs: { ...opts.global.stubs, TopBar: true, SideNav: true, TabBar: true },
    },
  })
  await flushPromises()
  return { w, router }
}

beforeEach(() => {
  for (const t of [...toasts]) dismissToast(t.id)
  api.mockReset()
  api.mockImplementation(async (_m, path) => {
    if (path.startsWith('/api/v1/alerts')) throw new ApiError(0, 'network', 'down')
    if (path === '/api/v1/system/about') throw new ApiError(500, 'internal', 'boom')
    return undefined as never
  })
})

describe('App shell', () => {
  it('makes the shell inert while a dialog or confirm is open, and leaves toasts outside it', async () => {
    const { w } = await render()
    const root = w.get('.app-root').element
    expect(root.hasAttribute('inert')).toBe(false)
    void confirmAction({ title: 'T', message: 'M' })
    await flushPromises()
    expect(root.hasAttribute('inert')).toBe(true)
    expect(root.contains(document.querySelector('.toasts'))).toBe(false)
    expect(root.contains(document.querySelector('[role="dialog"]'))).toBe(false)
    expect(document.activeElement?.textContent).toBe('Cancel')
    settleConfirm(false)
    await flushPromises()
    expect(root.hasAttribute('inert')).toBe(false)
    w.unmount()
  })

  it('clears inert when the app unmounts with a dialog open', async () => {
    const { w } = await render()
    const root = w.get('.app-root').element
    void confirmAction({ title: 'T', message: 'M' })
    await flushPromises()
    expect(root.hasAttribute('inert')).toBe(true)
    w.unmount()
    const { openDialogCount } = await import('@/components/modal')
    expect(openDialogCount.value).toBe(0)
  })

  it('reports a failed load of the firing alerts once, and keeps the about load quiet', async () => {
    const { w } = await render()
    expect(toasts.map((t) => `${t.kind}: ${t.message}`)).toEqual(['error: The hub cannot be reached. Check your connection.'])
    w.unmount()
  })

  it('moves focus to the main region from the skip link without a router navigation', async () => {
    const { w, router } = await render()
    const before = router.currentRoute.value.fullPath
    const link = w.get('a.skip')
    const ev = new MouseEvent('click', { bubbles: true, cancelable: true })
    link.element.dispatchEvent(ev)
    await flushPromises()
    expect(ev.defaultPrevented).toBe(true)
    expect(document.activeElement).toBe(w.get('#main').element)
    expect(router.currentRoute.value.fullPath).toBe(before)
    w.unmount()
  })
})
