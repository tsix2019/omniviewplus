import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import OidcLoginBlock from './OidcLoginBlock.vue'

function mountBlock(props: Partial<{ oidcError: string | null; redirect: string; hideOidc: boolean; navigate: (url: string) => void }> = {}) {
  return mount(OidcLoginBlock, {
    props: { oidcError: null, navigate: vi.fn(), ...props },
    slots: { default: '<form data-testid="password">PASSWORD FORM</form>' },
    ...mountOptions(),
  })
}

describe('OidcLoginBlock', () => {
  // Braces: a beforeEach that returns a function makes Vitest call it as the
  // teardown, which would call the apiFetch mock once more after the test.
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
  })

  it('only shows the password form when OIDC is off', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ password: true, password_admin_only: false, oidc: { enabled: false, label: '' } })
    const w = mountBlock()
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/auth/providers', undefined, { silent: true })
    expect(w.find('[data-action="oidc"]').exists()).toBe(false)
    expect(w.find('[data-testid="password"]').exists()).toBe(true)
  })

  it('starts the OIDC flow with a full page navigation', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ password: true, password_admin_only: false, oidc: { enabled: true, label: '' } })
    const navigate = vi.fn()
    const w = mountBlock({ navigate })
    await flushPromises()
    const button = w.find('[data-action="oidc"]')
    expect(button.text()).toBe('Sign in with single sign-on')
    await button.trigger('click')
    expect(navigate).toHaveBeenCalledWith('/api/v1/auth/oidc/start')
    expect(w.find('[data-testid="password"]').exists()).toBe(true)
  })

  it('passes the page to return to after the sign-in', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ password: true, password_admin_only: false, oidc: { enabled: true, label: '' } })
    const navigate = vi.fn()
    const w = mountBlock({ navigate, redirect: '/devices/3' })
    await flushPromises()
    await w.find('[data-action="oidc"]').trigger('click')
    expect(navigate).toHaveBeenCalledWith('/api/v1/auth/oidc/start?redirect=%2Fdevices%2F3')
  })

  it('uses the admin label as text and folds the password form for admins only', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ password: true, password_admin_only: true, oidc: { enabled: true, label: '<b>Company SSO</b>' } })
    const w = mountBlock()
    await flushPromises()
    expect(w.find('[data-action="oidc"]').text()).toBe('<b>Company SSO</b>')
    expect(w.find('[data-action="oidc"] b').exists()).toBe(false)
    const toggle = w.get('[data-action="admin-password"]')
    expect(toggle.text()).toBe('Administrator sign-in')
    expect(toggle.attributes('aria-expanded')).toBe('false')
    const panel = w.get(`#${toggle.attributes('aria-controls')}`)
    expect(panel.find('[data-testid="password"]').exists()).toBe(true)
    expect(panel.attributes('hidden')).toBeDefined()
    await toggle.trigger('click')
    expect(toggle.attributes('aria-expanded')).toBe('true')
    expect(panel.attributes('hidden')).toBeUndefined()
  })

  it('keeps the password form mounted and focused while the providers load', async () => {
    for (const adminOnly of [false, true]) {
      let answer: (v: unknown) => void = () => {}
      vi.mocked(apiFetch).mockImplementation(() => new Promise((resolve) => (answer = resolve)))
      const w = mount(OidcLoginBlock, {
        props: { oidcError: null, navigate: vi.fn() },
        slots: { default: '<form data-testid="password"><input data-testid="user" /></form>' },
        attachTo: document.body,
        ...mountOptions(),
      })
      const input = w.get('[data-testid="user"]').element as HTMLInputElement
      input.focus()
      answer({ password: true, password_admin_only: adminOnly, oidc: { enabled: true, label: '' } })
      await flushPromises()
      expect(w.find('[data-action="oidc"]').exists()).toBe(true)
      expect(w.get('[data-testid="user"]').element).toBe(input)
      expect(document.activeElement).toBe(input)
      if (adminOnly) expect(w.get('[data-action="admin-password"]').attributes('aria-expanded')).toBe('true')
      w.unmount()
    }
  })

  it('marks no plain text as a separator', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ password: true, password_admin_only: false, oidc: { enabled: true, label: '' } })
    const w = mountBlock()
    await flushPromises()
    expect(w.text()).toContain('or')
    expect(w.find('[role="separator"]').exists()).toBe(false)
  })

  it('hides the button while the password form asks for the code', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ password: true, password_admin_only: false, oidc: { enabled: true, label: '' } })
    const w = mountBlock({ hideOidc: true })
    await flushPromises()
    expect(w.find('[data-action="oidc"]').exists()).toBe(false)
    expect(w.find('[data-testid="password"]').exists()).toBe(true)
  })

  it('explains a callback error', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ password: true, password_admin_only: false, oidc: { enabled: true, label: '' } })
    const w = mountBlock({ oidcError: 'not_authorized' })
    await flushPromises()
    expect(w.find('[role="alert"]').text()).toContain('No account is linked to this identity')
  })

  it('explains the refusals the hub redirects to the login page', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ password: true, password_admin_only: false, oidc: { enabled: false, label: '' } })
    const limited = mountBlock({ oidcError: 'rate_limited' })
    await flushPromises()
    expect(limited.find('[role="alert"]').text()).toContain('Too many single sign-on attempts')
    const off = mountBlock({ oidcError: 'oidc_disabled' })
    await flushPromises()
    expect(off.find('[role="alert"]').text()).toContain('Single sign-on is turned off')
  })

  it('falls back to the password form when the providers cannot be loaded', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new Error('offline'))
    const w = mountBlock()
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledTimes(1)
    expect(w.find('[data-action="oidc"]').exists()).toBe(false)
    expect(w.find('[data-testid="password"]').exists()).toBe(true)
  })
})
