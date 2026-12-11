import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { ApiError, apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import LoginView from './LoginView.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)
const Blank = { render: () => null }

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
  const w = mount(LoginView, { global: { ...opts.global, plugins: [...opts.global.plugins, router] }, attachTo: document.body })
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
})
