import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, apiFetch } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { mountOptions } from '@/test/mount'
import { hardNavigate } from '@/utils/navigation'
import TopBar from './TopBar.vue'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/utils/navigation', () => ({ hardNavigate: vi.fn() }))
const api = vi.mocked(apiFetch)
const leave = vi.mocked(hardNavigate)

function render() {
  const w = mount(TopBar, mountOptions())
  useAuthStore().replaceUser({ id: 1, username: 'admin', role: 'admin', locale: '', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 })
  return w
}

beforeEach(() => {
  api.mockReset()
  leave.mockReset()
})

describe('TopBar logout', () => {
  it('signs out and reloads the login page, so no store keeps the old session', async () => {
    const w = render()
    api.mockResolvedValueOnce(undefined)
    await w.findAll('button').find((b) => b.text() === 'Sign out')!.trigger('click')
    await flushPromises()
    expect(api).toHaveBeenCalledWith('POST', '/api/v1/auth/logout', undefined, { silent: true })
    expect(leave).toHaveBeenCalledWith('/login')
  })

  it('stays and says why when the hub cannot be reached', async () => {
    const w = render()
    api.mockRejectedValueOnce(new ApiError(0, 'network', 'down'))
    await w.findAll('button').find((b) => b.text() === 'Sign out')!.trigger('click')
    await flushPromises()
    expect(leave).not.toHaveBeenCalled()
    expect(useAuthStore().user?.id).toBe(1)
  })
})
