import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { defineComponent, h } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { ApiError, apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import LoginView from './LoginView.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)
const Blank = { render: () => null }
const SsoStub = defineComponent({
  name: 'OidcLoginBlock',
  props: { oidcError: { type: String, default: null }, redirect: { type: String, default: '/' }, hideOidc: Boolean },
  setup: (_, { slots }) => () => h('div', slots.default?.()),
})

async function setup(path: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/login', name: 'login', component: LoginView },
      { path: '/', name: 'overview', component: Blank },
      { path: '/devices/:id', name: 'device', component: Blank },
    ],
  })
  await router.push(path)
  const opts = mountOptions()
  // The real block fetches /auth/providers; this stub only renders the form.
  const w = mount(LoginView, {
    global: { ...opts.global, plugins: [...opts.global.plugins, router], stubs: { ...opts.global.stubs, OidcLoginBlock: SsoStub } },
    attachTo: document.body,
  })
  return { w, router }
}

describe('LoginView', () => {
  it('asks for the TOTP code when required and then follows the redirect', async () => {
    const { w, router } = await setup('/login?redirect=/devices/3')
    await w.find('input[autocomplete="username"]').setValue('admin')
    await w.find('input[type="password"]').setValue('correct-horse-battery')
    api.mockRejectedValueOnce(new ApiError(401, 'totp_required', 'code needed'))
    await w.find('form').trigger('submit')
    await flushPromises()
    const code = w.find('input[autocomplete="one-time-code"]')
    expect(code.exists()).toBe(true)
    await code.setValue(' 123456 ')
    api.mockResolvedValueOnce({ id: 1, username: 'admin', role: 'admin', locale: '', totp_enabled: true, must_change_password: false, disabled: false, created_at: 1 })
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(api).toHaveBeenLastCalledWith('POST', '/api/v1/auth/login', { username: 'admin', password: 'correct-horse-battery', totp: '123456' }, { silent: true })
    expect(router.currentRoute.value.fullPath).toBe('/devices/3')
    w.unmount()
  })

  it('shows translated errors', async () => {
    const { w } = await setup('/login')
    await w.find('input[autocomplete="username"]').setValue('admin')
    await w.find('input[type="password"]').setValue('nope')
    api.mockRejectedValueOnce(new ApiError(401, 'invalid_credentials', 'bad'))
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.find('[role="alert"]').text()).toBe('Wrong username or password.')
    w.unmount()
  })

  it('passes the safe return path and the callback error to the single sign-on block', async () => {
    const { w } = await setup('/login?redirect=/devices/3&oidc_error=not_authorized')
    const block = w.findComponent({ name: 'OidcLoginBlock' })
    expect(block.props('redirect')).toBe('/devices/3')
    expect(block.props('oidcError')).toBe('not_authorized')
    expect(block.props('hideOidc')).toBe(false)
    w.unmount()
    const other = await setup('/login?redirect=//evil.example/x')
    expect(other.w.findComponent({ name: 'OidcLoginBlock' }).props('redirect')).toBe('/')
    other.w.unmount()
  })

  it('goes back to the first step when password sign-in is limited to admins', async () => {
    const { w } = await setup('/login')
    await w.find('input[autocomplete="username"]').setValue('viewer')
    await w.find('input[type="password"]').setValue('correct-horse-battery')
    api.mockRejectedValueOnce(new ApiError(401, 'totp_required', 'code needed'))
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.findComponent({ name: 'OidcLoginBlock' }).props('hideOidc')).toBe(true)
    await w.find('input[autocomplete="one-time-code"]').setValue('123456')
    api.mockRejectedValueOnce(new ApiError(403, 'password_login_disabled', 'use sso'))
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.find('[role="alert"]').text()).toBe('Password sign-in is limited to administrators. Sign in with single sign-on.')
    expect(w.find('input[autocomplete="one-time-code"]').exists()).toBe(false)
    expect((w.find('input[type="password"]').element as HTMLInputElement).value).toBe('')
    expect(w.findComponent({ name: 'OidcLoginBlock' }).props('hideOidc')).toBe(false)
    w.unmount()
  })

  it('drops the single sign-on error once a password attempt starts', async () => {
    const { w } = await setup('/login?oidc_error=not_authorized')
    expect(w.findComponent({ name: 'OidcLoginBlock' }).props('oidcError')).toBe('not_authorized')
    await w.find('input[autocomplete="username"]').setValue('admin')
    await w.find('input[type="password"]').setValue('nope')
    api.mockRejectedValueOnce(new ApiError(401, 'invalid_credentials', 'bad'))
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.findComponent({ name: 'OidcLoginBlock' }).props('oidcError')).toBeNull()
    expect(w.findAll('[role="alert"]')).toHaveLength(1)
    w.unmount()
  })
})
