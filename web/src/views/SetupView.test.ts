import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { ApiError, apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import SetupView from './SetupView.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)

async function mountSetup() {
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
  return { w, router }
}

const admin = { id: 1, username: 'admin', role: 'admin', locale: 'en', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 }

describe('SetupView', () => {
  beforeEach(() => {
    api.mockReset()
  })

  it('validates the form and creates the administrator', async () => {
    const { w, router } = await mountSetup()
    const [pw, confirm] = w.findAll('input[type="password"]')
    await pw!.setValue('short')
    await confirm!.setValue('different')
    await w.find('form').trigger('submit')
    expect(w.text()).toContain('At least 10 characters.')
    expect(w.text()).toContain('The passwords do not match.')
    expect(w.text()).toContain('Enter the setup code.')
    expect(api).not.toHaveBeenCalled()

    await w.find('input[name="setup_code"]').setValue('  k7qm-2xrd-vb4n ')
    await pw!.setValue('long-enough-password')
    await confirm!.setValue('long-enough-password')
    api.mockResolvedValueOnce(admin)
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(api).toHaveBeenCalledWith(
      'POST',
      '/api/v1/setup',
      { username: 'admin', password: 'long-enough-password', locale: 'en', setup_code: 'k7qm-2xrd-vb4n' },
      { silent: true },
    )
    expect(router.currentRoute.value.name).toBe('overview')
  })

  it('says where the setup code is and keeps browsers from filling it in', async () => {
    const { w } = await mountSetup()
    const input = w.find('input[name="setup_code"]')
    expect(input.attributes('autocomplete')).toBe('off')
    expect(input.attributes('spellcheck')).toBe('false')
    const hint = w.find(`#${input.attributes('aria-describedby')}`)
    expect(hint.text()).toContain('setup_code=')
    expect(hint.text()).toContain('docker logs ovp-hub')
    expect(hint.text()).toContain('docker exec ovp-hub cat /data/setup-code')
    expect(hint.text()).toContain('journalctl -u ovp-hub')
    expect(hint.text()).toContain('sudo cat /var/lib/ovp-hub/setup-code')
  })

  it('explains a wrong setup code', async () => {
    const { w, router } = await mountSetup()
    await w.find('input[name="setup_code"]').setValue('AAAA-AAAA-AAAA')
    const [pw, confirm] = w.findAll('input[type="password"]')
    await pw!.setValue('long-enough-password')
    await confirm!.setValue('long-enough-password')
    api.mockRejectedValueOnce(new ApiError(400, 'invalid_setup_code', 'wrong setup code'))
    await w.find('form').trigger('submit')
    await flushPromises()
    expect(w.find('[role="alert"]').text()).toContain('The setup code is wrong.')
    expect(router.currentRoute.value.name).toBe('setup')
  })
})
