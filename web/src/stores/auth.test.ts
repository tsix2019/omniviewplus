import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError, apiFetch } from '@/api/client'
import type { User } from '@/api/types'
import { useAuthStore } from './auth'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)

const user: User = { id: 1, username: 'admin', role: 'admin', locale: '', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 }

beforeEach(() => {
  setActivePinia(createPinia())
  api.mockReset()
})

describe('auth store', () => {
  it('loads the current user once', async () => {
    api.mockResolvedValue({ user, via_token: false, read_only: false })
    const auth = useAuthStore()
    await auth.ensureLoaded()
    await auth.ensureLoaded()
    expect(api).toHaveBeenCalledTimes(1)
    expect(api).toHaveBeenCalledWith('GET', '/api/v1/me', undefined, { silent: true })
    expect(auth.role).toBe('admin')
    expect(auth.atLeast('operator')).toBe(true)
  })

  it('recognises signed-out and not-set-up hubs', async () => {
    api.mockRejectedValueOnce(new ApiError(401, 'unauthorized', ''))
    const auth = useAuthStore()
    await auth.ensureLoaded()
    expect(auth.user).toBeNull()
    expect(auth.loaded).toBe(true)

    setActivePinia(createPinia())
    api.mockRejectedValueOnce(new ApiError(409, 'setup_required', ''))
    const fresh = useAuthStore()
    await fresh.ensureLoaded()
    expect(fresh.setupRequired).toBe(true)
  })

  it('reports the TOTP step and signs in with the code', async () => {
    const auth = useAuthStore()
    api.mockRejectedValueOnce(new ApiError(401, 'totp_required', ''))
    await expect(auth.login('admin', 'pw')).resolves.toBe('totp_required')
    expect(api).toHaveBeenLastCalledWith('POST', '/api/v1/auth/login', { username: 'admin', password: 'pw' }, { silent: true })
    api.mockResolvedValueOnce(user)
    await expect(auth.login('admin', 'pw', '123456')).resolves.toBe('ok')
    expect(api).toHaveBeenLastCalledWith('POST', '/api/v1/auth/login', { username: 'admin', password: 'pw', totp: '123456' }, { silent: true })
    expect(auth.user).toEqual(user)
    api.mockRejectedValueOnce(new ApiError(401, 'invalid_credentials', 'no'))
    await expect(auth.login('admin', 'bad')).rejects.toMatchObject({ code: 'invalid_credentials' })
  })

  it('creates the first administrator and signs out', async () => {
    const auth = useAuthStore()
    auth.markSetupRequired()
    api.mockResolvedValueOnce(user)
    await auth.setup({ username: 'admin', password: 'long-enough-pw', locale: 'en', setup_code: 'K7QM-2XRD-VB4N' })
    expect(auth.setupRequired).toBe(false)
    expect(auth.user?.username).toBe('admin')
    api.mockResolvedValueOnce(undefined)
    await auth.logout()
    expect(api).toHaveBeenLastCalledWith('POST', '/api/v1/auth/logout', undefined, { silent: true })
    expect(auth.user).toBeNull()
  })

  it('treats a 401 on logout as signed out, and keeps the session when logout fails', async () => {
    const auth = useAuthStore()
    auth.replaceUser(user)
    api.mockRejectedValueOnce(new ApiError(401, 'unauthorized', ''))
    await auth.logout()
    expect(auth.user).toBeNull()

    auth.replaceUser(user)
    api.mockRejectedValueOnce(new ApiError(0, 'network', 'down'))
    await expect(auth.logout()).rejects.toMatchObject({ code: 'network' })
    // The hub did not end the session, so the panel must not pretend it did.
    expect(auth.user?.id).toBe(1)
  })
})
