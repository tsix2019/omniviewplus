import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { ApiError, apiFetch } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { mountOptions } from '@/test/mount'
import AccountView from './AccountView.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)
const Blank = { render: () => null }
const SECRET = 'JBSWY3DPEHPK3PXP'
const URI = `otpauth://totp/OmniViewPlus:u?secret=${SECRET}&issuer=OmniViewPlus`
const QR = 'svg[aria-label="QR code for setting up two-step verification"]'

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
    const w = mount(AccountView, { global: { ...opts.global, plugins: [...opts.global.plugins, router] } })
    await flushPromises()
    expect(w.find(QR).exists()).toBe(false)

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
    const w = mount(AccountView, { global: { ...opts.global, plugins: [...opts.global.plugins, router] } })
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

