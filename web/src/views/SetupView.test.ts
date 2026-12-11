import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import SetupView from './SetupView.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)

describe('SetupView', () => {
  it('validates the form and creates the administrator', async () => {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/setup', name: 'setup', component: SetupView },
        { path: '/', name: 'overview', component: { render: () => null } },
      ],
    })
    await router.push('/setup')
    const opts = mountOptions()
    const w = mount(SetupView, { global: { ...opts.global, plugins: [...opts.global.plugins, router] } })
    await w.find('button.btn--primary').trigger('click')
    const [pw, confirm] = w.findAll('input[type="password"]')
    await pw!.setValue('short')
    await confirm!.setValue('different')
    await w.find('form').trigger('submit')
    expect(w.text()).toContain('At least 10 characters.')
    expect(w.text()).toContain('The passwords do not match.')
    expect(api).not.toHaveBeenCalled()

    await pw!.setValue('long-enough-password')
    await confirm!.setValue('long-enough-password')
    api.mockResolvedValueOnce({ id: 1, username: 'admin', role: 'admin', locale: 'en', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 })
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(api).toHaveBeenCalledWith('POST', '/api/v1/setup', { username: 'admin', password: 'long-enough-password', locale: 'en' }, { silent: true })
    expect(router.currentRoute.value.name).toBe('overview')
  })
})
