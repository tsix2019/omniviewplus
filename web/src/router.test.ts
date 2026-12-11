import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory } from 'vue-router'
import { ApiError, apiFetch } from '@/api/client'
import type { Role } from '@/api/types'
import { handleApiError } from './apiErrorRouting'
import { createAppRouter } from './router'
import { useAuthStore } from './stores/auth'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)

function signedIn(role: Role, mustChange = false) {
  api.mockImplementation(async (_m, path) => {
    if (path === '/api/v1/me') {
      return { user: { id: 1, username: role, role, locale: '', totp_enabled: false, must_change_password: mustChange, disabled: false, created_at: 1 }, via_token: false, read_only: false } as never
    }
    throw new Error(`unexpected ${path}`)
  })
}

async function go(path: string): Promise<{ name: unknown; fullPath: string }> {
  const router = createAppRouter(createMemoryHistory())
  await router.push(path)
  return { name: router.currentRoute.value.name, fullPath: router.currentRoute.value.fullPath }
}

beforeEach(() => {
  setActivePinia(createPinia())
  api.mockReset()
  // jsdom does not implement scrolling; the router calls it after each navigation.
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
})

describe('role-based route guards', () => {
  it('keeps viewers out of every settings page', async () => {
    signedIn('viewer')
    expect((await go('/board')).name).toBe('board')
    expect((await go('/settings/devices')).name).toBe('overview')
    expect((await go('/settings/users')).name).toBe('overview')
    expect((await go('/account')).name).toBe('account')
    expect((await go('/about')).name).toBe('about')
  })

  it('gives operators the operator pages only', async () => {
    signedIn('operator')
    expect((await go('/settings')).name).toBe('settings-devices')
    expect((await go('/settings/silences')).name).toBe('settings-silences')
    expect((await go('/settings/audit')).name).toBe('overview')
    expect((await go('/settings/system')).name).toBe('overview')
  })

  it('gives administrators everything', async () => {
    signedIn('admin')
    for (const p of ['/settings/users', '/settings/audit', '/settings/system', '/devices/3']) {
      expect((await go(p)).fullPath).toBe(p)
    }
    expect((await go('/nope')).name).toBe('not-found')
  })

  it('sends anonymous users to login and remembers the target', async () => {
    api.mockRejectedValue(new ApiError(401, 'unauthorized', ''))
    expect(await go('/alerts')).toEqual({ name: 'login', fullPath: '/login?redirect=/alerts' })
  })

  it('sends everyone to the wizard before setup', async () => {
    api.mockRejectedValue(new ApiError(409, 'setup_required', ''))
    expect((await go('/')).name).toBe('setup')
    expect((await go('/login')).name).toBe('setup')
  })

  it('forces a password change first', async () => {
    signedIn('admin', true)
    expect(await go('/board')).toEqual({ name: 'account', fullPath: '/account?force=1' })
  })

  it('sends device ids that are not plain numbers to not-found', async () => {
    signedIn('admin')
    expect((await go('/devices/12')).name).toBe('device')
    expect((await go('/devices/12.5')).name).toBe('not-found')
    expect((await go('/devices/nas.local')).name).toBe('not-found')
  })
})

describe('route names used in the source', () => {
  const sources = import.meta.glob(['./**/*.vue', './**/*.ts', '!./**/*.test.ts', '!./test/**'], { eager: true, query: '?raw', import: 'default' }) as Record<string, string>

  it('are all defined', () => {
    const names = new Set<string>()
    for (const text of Object.values(sources)) {
      for (const m of text.matchAll(/\{\s*name:\s*'([a-z][a-z-]*)'/g)) names.add(m[1]!)
      for (const m of text.matchAll(/\bname:\s*'([a-z][a-z-]*)',\s*labelKey/g)) names.add(m[1]!)
    }
    // The pages earlier tasks reported linking to must be in the scan.
    for (const n of ['overview', 'board', 'alerts', 'device', 'settings-devices', 'account', 'about', 'login', 'setup']) expect(names).toContain(n)
    const router = createAppRouter(createMemoryHistory())
    expect([...names].filter((n) => !router.hasRoute(n))).toEqual([])
  })

  it('define every route the plan lists', () => {
    const router = createAppRouter(createMemoryHistory())
    const all = ['setup', 'login', 'overview', 'device', 'board', 'alerts', 'settings', 'settings-devices', 'settings-rules', 'settings-channels', 'settings-silences', 'settings-users', 'settings-audit', 'settings-system', 'account', 'about', 'not-found']
    expect(all.filter((n) => !router.hasRoute(n))).toEqual([])
  })
})

describe('global error routing', () => {
  it('clears the user before leaving for login on a mid-session 401, so there is no login/overview loop', async () => {
    signedIn('admin')
    const router = createAppRouter(createMemoryHistory())
    await router.push('/alerts')
    expect(router.currentRoute.value.name).toBe('alerts')
    const auth = useAuthStore()
    expect(auth.user).not.toBeNull()

    // The session has expired: /me now answers 401 too.
    api.mockRejectedValue(new ApiError(401, 'unauthorized', ''))
    handleApiError({ status: 401, code: 'unauthorized' }, router, auth)
    await vi.waitFor(() => expect(router.currentRoute.value.name).toBe('login'))

    expect(auth.user).toBeNull()
    expect(router.currentRoute.value.fullPath).toBe('/login?redirect=/alerts')
    // Staying put: nothing bounces back to the overview.
    await router.isReady()
    await new Promise((r) => setTimeout(r, 20))
    expect(router.currentRoute.value.name).toBe('login')
  })

  it('does nothing for a 401 on a public page', async () => {
    api.mockRejectedValue(new ApiError(401, 'unauthorized', ''))
    const router = createAppRouter(createMemoryHistory())
    await router.push('/login')
    handleApiError({ status: 401, code: 'invalid_credentials' }, router, useAuthStore())
    await new Promise((r) => setTimeout(r, 20))
    expect(router.currentRoute.value.name).toBe('login')
  })

  it('marks setup required and opens the wizard', async () => {
    signedIn('admin')
    const router = createAppRouter(createMemoryHistory())
    await router.push('/board')
    const auth = useAuthStore()
    handleApiError({ status: 409, code: 'setup_required' }, router, auth)
    await vi.waitFor(() => expect(router.currentRoute.value.name).toBe('setup'))
    expect(auth.setupRequired).toBe(true)
  })

  it('flags a forced password change and opens the account page', async () => {
    signedIn('admin')
    const router = createAppRouter(createMemoryHistory())
    await router.push('/board')
    const auth = useAuthStore()
    handleApiError({ status: 403, code: 'password_change_required' }, router, auth)
    await vi.waitFor(() => expect(router.currentRoute.value.fullPath).toBe('/account?force=1'))
    expect(auth.user?.must_change_password).toBe(true)
  })
})
