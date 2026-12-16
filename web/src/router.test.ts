import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createMemoryHistory, createRouter } from 'vue-router'
import { ApiError, apiFetch } from '@/api/client'
import type { Role } from '@/api/types'
import { dismissToast, toasts } from '@/components/toast'
import { handleApiError } from './apiErrorRouting'
import { createAppRouter, installChunkReload, periodParam } from './router'
import { useAuthStore } from './stores/auth'
import { hardNavigate } from './utils/navigation'

vi.mock('@/utils/navigation', () => ({ hardNavigate: vi.fn() }))
// These tests check the guards and the error routing, not the pages. The
// real views are lazy imports that the first navigation of a test resolves,
// and BoardView pulls in ECharts: on a loaded machine the first guard test
// spent more than the 5 s test timeout importing them. Every route gets an
// empty page instead.
const page = vi.hoisted(() => () => ({ default: { render: () => null } }))
vi.mock('./views/AboutView.vue', page)
vi.mock('./views/AccountView.vue', page)
vi.mock('./views/AlertsView.vue', page)
vi.mock('./views/AttentionView.vue', page)
vi.mock('./views/BoardView.vue', page)
vi.mock('./views/ContainerDetailView.vue', page)
vi.mock('./views/DashboardEditorView.vue', page)
vi.mock('./views/DashboardsView.vue', page)
vi.mock('./views/DeviceDetailView.vue', page)
vi.mock('./views/LoginView.vue', page)
vi.mock('./views/NotFoundView.vue', page)
vi.mock('./views/OverviewView.vue', page)
vi.mock('./views/ProbesView.vue', page)
vi.mock('./views/ReportHistoryView.vue', page)
vi.mock('./views/SettingsAuditView.vue', page)
vi.mock('./views/SettingsChannelsView.vue', page)
vi.mock('./views/SettingsDevicesView.vue', page)
vi.mock('./views/SettingsLayout.vue', page)
vi.mock('./views/SettingsReportsView.vue', page)
vi.mock('./views/SettingsRulesView.vue', page)
vi.mock('./views/SettingsSilencesView.vue', page)
vi.mock('./views/SettingsSystemView.vue', page)
vi.mock('./views/SettingsUsersView.vue', page)
vi.mock('./views/SetupView.vue', page)
vi.mock('./views/StatusPagesView.vue', page)
vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)
const leave = vi.mocked(hardNavigate)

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
  leave.mockReset()
  // jsdom does not implement scrolling; the router calls it after each navigation.
  vi.spyOn(window, 'scrollTo').mockImplementation(() => {})
})

describe('role-based route guards', () => {
  it('keeps viewers out of every settings page', async () => {
    signedIn('viewer')
    expect((await go('/board')).name).toBe('board')
    expect((await go('/settings/devices')).name).toBe('overview')
    expect((await go('/settings/status-pages')).name).toBe('overview')
    expect((await go('/settings/users')).name).toBe('overview')
    expect((await go('/settings/reports')).name).toBe('overview')
    expect((await go('/settings/reports/7/history?period=1803254400000')).name).toBe('overview')
    expect((await go('/account')).name).toBe('account')
    expect((await go('/about')).name).toBe('about')
  })

  it('gives operators the operator pages only', async () => {
    signedIn('operator')
    expect((await go('/settings')).name).toBe('settings-devices')
    expect((await go('/settings/silences')).name).toBe('settings-silences')
    expect((await go('/settings/status-pages')).name).toBe('settings-status-pages')
    expect((await go('/settings/reports')).name).toBe('settings-reports')
    expect((await go('/settings/reports/7/history')).name).toBe('settings-report-history')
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
    expect((await go('/devices/12/containers/web')).name).toBe('container-detail')
    expect((await go('/devices/x/containers/web')).name).toBe('not-found')
  })

  it('opens dashboards by their canonical id only, as the hub does', async () => {
    signedIn('viewer')
    expect((await go('/dashboards')).name).toBe('dashboards')
    expect((await go('/dashboards/7')).name).toBe('dashboard')
    expect((await go('/dashboards/120?edit=1')).name).toBe('dashboard')
    for (const p of ['/dashboards/0', '/dashboards/007', '/dashboards/+7', '/dashboards/7.0', '/dashboards/x']) expect((await go(p)).name, p).toBe('not-found')
  })

  it('hands the dashboard id and the edit flag to the editor', () => {
    const router = createAppRouter(createMemoryHistory())
    const route = router.resolve('/dashboards/12?edit=1')
    const props = route.matched[0]!.props.default as (r: typeof route) => unknown
    expect(props(route)).toEqual({ id: 12, startEditing: true })
    const plain = router.resolve('/dashboards/12')
    expect(props(plain)).toEqual({ id: 12, startEditing: false })
  })
})

describe('report history links', () => {
  it('open by canonical report id only, as the hub does', async () => {
    signedIn('operator')
    expect((await go('/settings/reports/12/history?period=1803254400000')).name).toBe('settings-report-history')
    for (const p of ['/settings/reports/0/history', '/settings/reports/007/history', '/settings/reports/x/history']) expect((await go(p)).name, p).toBe('not-found')
  })

  it('hand the report id and the period of the notification link to the page', () => {
    const router = createAppRouter(createMemoryHistory())
    const route = router.resolve('/settings/reports/12/history?period=1803254400000')
    const record = route.matched[route.matched.length - 1]!
    const props = record.props.default as (r: typeof route) => unknown
    expect(props(route)).toEqual({ id: 12, period: 1803254400000 })
    expect(props(router.resolve('/settings/reports/12/history'))).toEqual({ id: 12, period: null })
  })

  it('ignore a period that is not a plain number', () => {
    expect(periodParam('1803254400000')).toBe(1803254400000)
    for (const v of ['', '-1', '1e3', '0x10', ' 1', '12345678901234567', null, undefined, ['1']]) expect(periodParam(v as never), String(v)).toBeNull()
  })
})

describe('public status pages', () => {
  it('are loaded from the hub as a new document, never inside the panel', async () => {
    signedIn('viewer')
    await go('/status/main')
    expect(leave).toHaveBeenCalledWith('/status/main')
    leave.mockReset()
    // Only the slugs the public entry accepts leave the panel, so a full load
    // can never come back here and loop. vue-router matches paths without
    // regard to case unless a route is sensitive: true. Without it /Status/main
    // or /status/Bad would leave the panel, the hub (or the Vite dev server)
    // would answer with the panel shell or a 404, the public entry would refuse
    // the path (detect.ts is case-sensitive, like the hub's slugs) and the panel
    // would boot and leave again.
    for (const p of ['/status/Bad', '/Status/main', '/STATUS/main', '/status/a/b', '/status/']) expect((await go(p)).name, p).toBe('not-found')
    expect(leave).not.toHaveBeenCalled()
  })
})

describe('view stubs of this file', () => {
  // The vi.mock list at the top must name every view router.ts loads lazily;
  // a view left out would be imported for real and could time out again.
  it('cover every lazily imported view of the router', async () => {
    const router = createAppRouter(createMemoryHistory())
    const real: string[] = []
    let lazy = 0
    for (const r of router.getRoutes()) {
      const load = r.components?.default
      if (typeof load !== 'function') continue
      lazy++
      const mod = (await (load as () => Promise<{ default: object }>)()).default
      if (Object.keys(mod).join() !== 'render') real.push(String(r.name ?? r.path))
    }
    expect(lazy).toBeGreaterThan(10)
    expect(real).toEqual([])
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
    const all = ['setup', 'login', 'overview', 'device', 'container-detail', 'board', 'alerts', 'settings', 'settings-devices', 'settings-rules', 'settings-reports', 'settings-report-history', 'settings-channels', 'settings-silences', 'settings-status-pages', 'settings-users', 'settings-audit', 'settings-system', 'account', 'about', 'public-status', 'not-found']
    expect(all.filter((n) => !router.hasRoute(n))).toEqual([])
  })
})

describe('global error routing', () => {
  it('clears the user and reloads the login page on a mid-session 401, so no store keeps the old session', async () => {
    signedIn('admin')
    const router = createAppRouter(createMemoryHistory())
    await router.push('/alerts')
    expect(router.currentRoute.value.name).toBe('alerts')
    const auth = useAuthStore()
    expect(auth.user).not.toBeNull()

    // The session has expired: /me now answers 401 too.
    api.mockRejectedValue(new ApiError(401, 'unauthorized', ''))
    handleApiError({ status: 401, code: 'unauthorized' }, router, auth)

    expect(auth.user).toBeNull()
    // A full document load discards every store; the redirect is kept.
    expect(leave).toHaveBeenCalledTimes(1)
    expect(leave).toHaveBeenCalledWith('/login?redirect=/alerts')
    // No in-app navigation competes with the reload.
    await Promise.resolve()
    expect(router.currentRoute.value.name).toBe('alerts')
  })

  it('reloads the login page when a signed-in tab finds its session gone', async () => {
    signedIn('admin')
    const router = createAppRouter(createMemoryHistory())
    await router.push('/settings/users')
    // A silent /me reload answered 401 (for example after a password change).
    useAuthStore().clear()
    const ok = await router.push('/board').then(() => true, () => false)
    expect(ok).toBe(true)
    expect(leave).toHaveBeenCalledWith('/login?redirect=/board')
    expect(router.currentRoute.value.name).toBe('settings-users')
  })

  it('stays in the app for anonymous visitors who never signed in', async () => {
    api.mockRejectedValue(new ApiError(401, 'unauthorized', ''))
    expect((await go('/alerts')).name).toBe('login')
    expect(leave).not.toHaveBeenCalled()
  })

  it('does nothing for a 401 on a public page', async () => {
    api.mockRejectedValue(new ApiError(401, 'unauthorized', ''))
    const router = createAppRouter(createMemoryHistory())
    await router.push('/login')
    handleApiError({ status: 401, code: 'invalid_credentials' }, router, useAuthStore())
    await Promise.resolve()
    expect(router.currentRoute.value.name).toBe('login')
    expect(leave).not.toHaveBeenCalled()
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

describe('stale chunks after a hub upgrade', () => {
  const stale = () => Promise.reject(new TypeError('Failed to fetch dynamically imported module: /assets/BoardView-old.js'))
  function makeRouter() {
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [
        { path: '/', name: 'overview', component: { render: () => null } },
        { path: '/board', name: 'board', component: stale },
        { path: '/broken', name: 'broken', component: () => Promise.reject(new Error('boom')) },
      ],
    })
    installChunkReload(router)
    return router
  }

  beforeEach(() => {
    sessionStorage.clear()
    for (const t of [...toasts]) dismissToast(t.id)
  })

  it('reloads a page at most once, however slow the reload, until a navigation works', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(1_790_000_000_000)
    try {
      const router = makeRouter()
      await router.push('/').catch(() => {})
      await router.push('/board?x=1').catch(() => {})
      expect(leave).toHaveBeenCalledWith('/board?x=1')

      // The reload took a minute and the same page fails again: no second
      // reload, however much time passed.
      leave.mockClear()
      vi.setSystemTime(1_790_000_000_000 + 60_000)
      await makeRouter().push('/board?x=1').catch(() => {})
      expect(leave).not.toHaveBeenCalled()
      expect(toasts.map((t) => t.message)).toEqual(['This page could not be loaded. Check your connection and reload the panel.'])
      vi.setSystemTime(1_790_000_000_000 + 3_600_000)
      await makeRouter().push('/board?x=1').catch(() => {})
      expect(leave).not.toHaveBeenCalled()

      // A navigation that works clears the marker; the next upgrade may reload again.
      const fresh = makeRouter()
      await fresh.push('/')
      await fresh.push('/board?x=1').catch(() => {})
      expect(leave).toHaveBeenCalledWith('/board?x=1')
    } finally {
      vi.useRealTimers()
    }
  })

  it('leaves other navigation errors alone', async () => {
    const router = makeRouter()
    await router.push('/broken').catch(() => {})
    expect(leave).not.toHaveBeenCalled()
    expect(toasts).toHaveLength(0)
  })
})
