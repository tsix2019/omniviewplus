import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { ApiError, apiFetch } from '@/api/client'
import { toasts } from '@/components/toast'
import type { About } from '@/api/types'
import { useAuthStore } from '@/stores/auth'
import { mountOptions } from '@/test/mount'
import AboutView from './AboutView.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)

const about: About = {
  name: 'OmniViewPlus', version: '0.1.0', commit: 'abc1234', built: '2027-01-15',
  repo_url: 'https://github.com/tsix2019/omniviewplus', issues_url: 'https://github.com/tsix2019/omniviewplus/issues',
  site_url: 'https://tsix2019.github.io/omniviewplus/', contact_email: 'tsix2019@gmail.com', license: 'Apache-2.0', install_type: 'binary',
  update: { enabled: true, checked_at: 1_790_000_000_000, latest: '0.2.0', available: true, notes_url: 'https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0' },
}

async function render(role: 'viewer' | 'admin') {
  const opts = mountOptions()
  useAuthStore().replaceUser({ id: 1, username: 'u', role, locale: '', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 })
  api.mockResolvedValueOnce(about)
  const w = mount(AboutView, opts)
  await flushPromises()
  return w
}

describe('AboutView', () => {
  it('shows version, update, contact and links', async () => {
    const w = await render('viewer')
    expect(w.text()).toContain('0.1.0')
    expect(w.text()).toContain('0.2.0')
    const mail = w.find('a[href^="mailto:"]')
    expect(mail.attributes('href')).toBe('mailto:tsix2019@gmail.com')
    const links = w.findAll('a[target="_blank"]').map((a) => [a.attributes('href'), a.attributes('rel')])
    expect(links).toContainEqual(['https://github.com/tsix2019/omniviewplus/issues', 'noopener noreferrer'])
    expect(links).toContainEqual(['https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0', 'noopener noreferrer'])
    expect(w.text()).toContain('ovp-hub update')
    expect(w.find('button.about__check').exists()).toBe(false)
  })

  it('lets administrators check now', async () => {
    const w = await render('admin')
    api.mockResolvedValueOnce({ enabled: true, checked_at: 1_790_000_100_000, latest: '0.2.1', available: true, notes_url: 'https://x/n' })
    await w.find('button.about__check').trigger('click')
    await flushPromises()
    expect(api).toHaveBeenLastCalledWith('POST', '/api/v1/system/update-check', undefined, { timeoutMs: 300_000 })
    expect(w.text()).toContain('0.2.1')
  })

  it('shows an error toast when the update check fails', async () => {
    const w = await render('admin')
    toasts.splice(0)
    api.mockRejectedValueOnce(new ApiError(502, 'update_check_failed', 'upstream'))
    await w.find('button.about__check').trigger('click')
    await flushPromises()
    expect(toasts.some((t) => t.kind === 'error')).toBe(true)
  })
})
