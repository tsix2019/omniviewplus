import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { ApiError, apiFetch } from '@/api/client'
import { dismissToast, toasts } from '@/components/toast'
import { useAuthStore } from '@/stores/auth'
import { mountOptions } from '@/test/mount'
import AccountView from './AccountView.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)
const Blank = { render: () => null }
const SECRET = 'JBSWY3DPEHPK3PXP'
const URI = `otpauth://totp/OmniViewPlus:u?secret=${SECRET}&issuer=OmniViewPlus`
const QR = 'svg[aria-label="QR code for setting up two-step verification"]'

beforeEach(() => {
  for (const t of [...toasts]) dismissToast(t.id)
})
const toastTexts = () => toasts.map((t) => `${t.kind}: ${t.message}`)

describe('AccountView', () => {
  it('shows a QR code of the otpauth URI next to the copyable secret', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/account', name: 'account', component: AccountView },
        { path: '/about', name: 'about', component: Blank },
        { path: '/', name: 'overview', component: Blank },
      ],
    })
    await router.push('/account')
    const opts = mountOptions()
    useAuthStore().replaceUser({ id: 1, username: 'u', role: 'viewer', locale: '', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 })
    api.mockResolvedValueOnce({ items: [], next_cursor: null }) // GET /api/v1/me/tokens
    const w = mount(AccountView, { global: { ...opts.global, plugins: [...opts.global.plugins, router], stubs: { ...opts.global.stubs, OidcLinkCard: true, MobileDevicesCard: true } } })
    await flushPromises()
    expect(w.find(QR).exists()).toBe(false)
    expect(w.find('mobile-devices-card-stub').exists()).toBe(true)

    api.mockResolvedValueOnce({ secret: SECRET, otpauth_uri: URI })
    await w.findAll('button').find((b) => b.text() === 'Turn on')!.trigger('click')
    await flushPromises()
    expect(api).toHaveBeenLastCalledWith('POST', '/api/v1/me/totp/begin')
    const svg = w.get(QR)
    expect(svg.attributes('role')).toBe('img')
    expect(svg.get('path').attributes('d')).not.toBe('')
    expect(w.text()).toContain('Scan this QR code with your authenticator app')
    const values = w.findAll('input[readonly]').map((i) => (i.element as HTMLInputElement).value)
    expect(values).toContain(SECRET)
    expect(w.find(`a[href="${URI}"]`).exists()).toBe(true)
  })
})

describe('AccountView: turning off two-step verification', () => {
  const enabled = { id: 1, username: 'u', role: 'viewer' as const, locale: '', totp_enabled: true, must_change_password: false, disabled: false, created_at: 1 }

  async function render() {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/account', name: 'account', component: AccountView }, { path: '/about', name: 'about', component: Blank }, { path: '/', name: 'overview', component: Blank }] })
    await router.push('/account')
    const opts = mountOptions()
    useAuthStore().replaceUser(enabled)
    api.mockReset()
    api.mockImplementation(async (method: string, path: string) => {
      if (path === '/api/v1/me/tokens') return { items: [], next_cursor: null }
      if (path === '/api/v1/me' && method === 'GET') return { user: { ...enabled, totp_enabled: false } }
      return undefined
    })
    const w = mount(AccountView, { global: { ...opts.global, plugins: [...opts.global.plugins, router], stubs: { ...opts.global.stubs, OidcLinkCard: true, MobileDevicesCard: true } } })
    await flushPromises()
    await w.findAll('button').find((b) => b.text() === 'Turn off')!.trigger('click')
    await flushPromises()
    return w
  }

  it('posts the password and code to /me/totp/disable and reloads the user', async () => {
    const w = await render()
    expect(w.text()).toContain('Turn off two-step verification?')
    await w.get('#totp-disable-form input[autocomplete="current-password"]').setValue('hunter2hunter2')
    await w.get('#totp-disable-form input[autocomplete="one-time-code"]').setValue(' 123456 ')
    await w.get('#totp-disable-form').trigger('submit')
    await flushPromises()
    expect(api).toHaveBeenCalledWith('POST', '/api/v1/me/totp/disable', { current_password: 'hunter2hunter2', totp: '123456' })
    expect(api.mock.calls.some((c) => c[0] === 'DELETE' && String(c[1]).includes('/me/totp'))).toBe(false)
    expect(api).toHaveBeenLastCalledWith('GET', '/api/v1/me', undefined, { silent: true })
    expect(w.find('#totp-disable-form').exists()).toBe(false)
    expect(useAuthStore().user?.totp_enabled).toBe(false)
  })

  it('lets a phone type a recovery code: no numeric keypad, no capitals, no spellcheck', async () => {
    const w = await render()
    const code = w.get('#totp-disable-form input[autocomplete="one-time-code"]')
    expect(code.attributes('inputmode')).toBeUndefined()
    expect(code.attributes('autocapitalize')).toBe('off')
    expect(code.attributes('spellcheck')).toBe('false')
    await w.get('#totp-disable-form input[autocomplete="current-password"]').setValue('hunter2hunter2')
    await code.setValue('abcde-fghij')
    await w.get('#totp-disable-form').trigger('submit')
    await flushPromises()
    expect(api).toHaveBeenCalledWith('POST', '/api/v1/me/totp/disable', { current_password: 'hunter2hunter2', totp: 'abcde-fghij' })
  })

  it('shows the error inline, keeps the dialog open and clears fields when it is closed', async () => {
    const w = await render()
    api.mockRejectedValueOnce(new ApiError(400, 'invalid_totp', 'bad'))
    await w.get('#totp-disable-form input[autocomplete="current-password"]').setValue('hunter2hunter2')
    await w.get('#totp-disable-form input[autocomplete="one-time-code"]').setValue('000000')
    await w.get('#totp-disable-form').trigger('submit')
    await flushPromises()
    expect(w.get('#totp-disable-form [role="alert"]').text()).toBe('The verification code is not valid.')
    expect(useAuthStore().user?.totp_enabled).toBe(true)
    await w.findAll('button').find((b) => b.text() === 'Cancel')!.trigger('click')
    await flushPromises()
    await w.findAll('button').find((b) => b.text() === 'Turn off')!.trigger('click')
    await flushPromises()
    expect((w.get('#totp-disable-form input[autocomplete="current-password"]').element as HTMLInputElement).value).toBe('')
    expect((w.get('#totp-disable-form input[autocomplete="one-time-code"]').element as HTMLInputElement).value).toBe('')
    expect(w.find('#totp-disable-form [role="alert"]').exists()).toBe(false)
  })
})

describe('AccountView: a failed user reload after a change that worked', () => {
  const base = { id: 1, username: 'u', role: 'viewer' as const, locale: '', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 }

  async function render(user: typeof base, path = '/account') {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/account', name: 'account', component: AccountView }, { path: '/about', name: 'about', component: Blank }, { path: '/', name: 'overview', component: Blank }] })
    await router.push(path)
    const opts = mountOptions()
    useAuthStore().replaceUser(user)
    api.mockReset()
    api.mockImplementation(async (method: string, p: string) => {
      if (p === '/api/v1/me/tokens') return { items: [], next_cursor: null }
      if (p === '/api/v1/me' && method === 'GET') throw new ApiError(0, 'network', 'down')
      if (p === '/api/v1/me/totp/begin') return { secret: SECRET, otpauth_uri: URI }
      if (p === '/api/v1/me/totp/confirm') return { recovery_codes: ['aaaaa-bbbbb'] }
      return undefined
    })
    const w = mount(AccountView, { global: { ...opts.global, plugins: [...opts.global.plugins, router], stubs: { ...opts.global.stubs, OidcLinkCard: true, MobileDevicesCard: true } } })
    await flushPromises()
    return { w, router }
  }
  const button = (w: Awaited<ReturnType<typeof render>>['w'], text: string) => w.findAll('button').find((b) => b.text() === text)!

  it('disabling: reports success, closes the dialog, shows Off and toasts the reload error', async () => {
    const { w } = await render({ ...base, totp_enabled: true })
    await button(w, 'Turn off').trigger('click')
    await flushPromises()
    await w.get('#totp-disable-form input[autocomplete="current-password"]').setValue('hunter2hunter2')
    await w.get('#totp-disable-form input[autocomplete="one-time-code"]').setValue('123456')
    await w.get('#totp-disable-form').trigger('submit')
    await flushPromises()
    expect(w.find('#totp-disable-form').exists()).toBe(false)
    expect(useAuthStore().user?.totp_enabled).toBe(false)
    expect(toastTexts()).toEqual(['success: Two-step verification is off.', 'error: The hub cannot be reached. Check your connection.'])
  })

  it('confirming: shows the recovery codes and On, not an error under Enable', async () => {
    const { w } = await render(base)
    await button(w, 'Turn on').trigger('click')
    await flushPromises()
    await w.get('input[autocomplete="one-time-code"]').setValue('123456')
    await w.get('form.row').trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('aaaaa-bbbbb')
    expect(useAuthStore().user?.totp_enabled).toBe(true)
    expect(w.findAll('[role="alert"]').filter((a) => a.text().includes('cannot be reached'))).toHaveLength(0)
    expect(toastTexts()).toContain('error: The hub cannot be reached. Check your connection.')
  })

  it('changing the password: reports success, not a password error, and leaves the forced page', async () => {
    const { w, router } = await render({ ...base, must_change_password: true }, '/account?force=1')
    const inputs = w.findAll('input[type="password"]')
    await inputs[0]!.setValue('old-password-1')
    await inputs[1]!.setValue('new-password-123')
    await inputs[2]!.setValue('new-password-123')
    await w.get('form:has(input[autocomplete="new-password"])').trigger('submit')
    await flushPromises()
    expect(api).toHaveBeenCalledWith('POST', '/api/v1/me/password', { current_password: 'old-password-1', new_password: 'new-password-123' })
    expect(w.findAll('[role="alert"]')).toHaveLength(0)
    expect(toastTexts()[0]).toBe('success: Password changed. Your other sessions were signed out.')
    expect(toastTexts()).toContain('error: The hub cannot be reached. Check your connection.')
    expect(useAuthStore().user?.must_change_password).toBe(false)
    expect(router.currentRoute.value.name).toBe('overview')
  })
})

describe('AccountView: the result of linking a single sign-on identity', () => {
  it('passes the callback result to the card and removes only its parameters from the address', async () => {
    const router = createRouter({ history: createMemoryHistory(), routes: [{ path: '/account', name: 'account', component: AccountView }, { path: '/about', name: 'about', component: Blank }, { path: '/', name: 'overview', component: Blank }] })
    await router.push('/account?force=1&oidc_error=subject_in_use&oidc_linked=0')
    const opts = mountOptions()
    useAuthStore().replaceUser({ id: 1, username: 'u', role: 'viewer', locale: '', totp_enabled: false, must_change_password: true, disabled: false, created_at: 1 })
    api.mockReset()
    api.mockImplementation(async () => ({ items: [], next_cursor: null }))
    const Card = { name: 'OidcLinkCard', props: ['oidcError', 'linked'], render: () => null }
    const w = mount(AccountView, { global: { ...opts.global, plugins: [...opts.global.plugins, router], stubs: { ...opts.global.stubs, OidcLinkCard: Card, MobileDevicesCard: true } } })
    await flushPromises()
    const card = w.findComponent({ name: 'OidcLinkCard' })
    expect(card.props('oidcError')).toBe('subject_in_use')
    expect(card.props('linked')).toBe(false)
    expect(router.currentRoute.value.query).toEqual({ force: '1' })
  })
})
