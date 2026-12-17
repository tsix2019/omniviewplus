import { createRouter, createWebHistory, type LocationQueryValue, type RouteMeta, type RouteRecordRaw, type Router, type RouterHistory } from 'vue-router'
import type { Role } from '@/api/types'
import { pushToast } from '@/components/toast'
import { errorText } from '@/composables/useErrorText'
import { translate } from '@/i18n'
import { decideRoute } from '@/models/guard'
import { useAuthStore } from '@/stores/auth'
import { hardNavigate } from '@/utils/navigation'

declare module 'vue-router' {
  interface RouteMeta {
    public?: boolean
    bare?: boolean
    minRole?: Role
    titleKey?: string
  }
}

// periodParam reads ?period=<period_start> of a report history link: a
// non-negative integer in Unix ms, anything else is no choice.
export function periodParam(v: LocationQueryValue | LocationQueryValue[] | undefined): number | null {
  return typeof v === 'string' && /^\d{1,16}$/.test(v) ? Number(v) : null
}

export const routes: RouteRecordRaw[] = [
  { path: '/setup', name: 'setup', component: () => import('./views/SetupView.vue'), meta: { public: true, bare: true, titleKey: 'setup.welcomeTitle' } },
  { path: '/login', name: 'login', component: () => import('./views/LoginView.vue'), meta: { public: true, bare: true, titleKey: 'login.title' } },
  { path: '/', name: 'overview', component: () => import('./views/OverviewView.vue'), meta: { minRole: 'viewer', titleKey: 'nav.overview' } },
  { path: '/attention', name: 'attention', component: () => import('./views/AttentionView.vue'), meta: { minRole: 'viewer', titleKey: 'attention.nav' } },
  { path: '/dashboards', name: 'dashboards', component: () => import('./views/DashboardsView.vue'), meta: { minRole: 'viewer', titleKey: 'dashboards.nav' } },
  // Only canonical ids: the hub answers 404 for forms such as 007.
  {
    path: '/dashboards/:id([1-9]\\d*)',
    name: 'dashboard',
    component: () => import('./views/DashboardEditorView.vue'),
    props: (route) => ({ id: Number(route.params.id), startEditing: route.query.edit === '1' }),
    meta: { minRole: 'viewer', titleKey: 'dashboards.nav' },
  },
  { path: '/devices/:id(\\d+)', name: 'device', component: () => import('./views/DeviceDetailView.vue'), meta: { minRole: 'viewer', titleKey: 'device.title' } },
  { path: '/devices/:id(\\d+)/containers/:name', name: 'container-detail', component: () => import('./views/ContainerDetailView.vue'), meta: { minRole: 'viewer', titleKey: 'deep.tabs.containers' } },
  { path: '/board', name: 'board', component: () => import('./views/BoardView.vue'), meta: { minRole: 'viewer', titleKey: 'nav.board' } },
  { path: '/alerts', name: 'alerts', component: () => import('./views/AlertsView.vue'), meta: { minRole: 'viewer', titleKey: 'nav.alerts' } },
  { path: '/probes', name: 'probes', component: () => import('./views/ProbesView.vue'), meta: { minRole: 'viewer', titleKey: 'probeHub.nav' } },
  {
    path: '/settings',
    name: 'settings',
    component: () => import('./views/SettingsLayout.vue'),
    redirect: { name: 'settings-devices' },
    meta: { minRole: 'operator', titleKey: 'nav.settings' },
    children: [
      { path: 'devices', name: 'settings-devices', component: () => import('./views/SettingsDevicesView.vue'), meta: { minRole: 'operator', titleKey: 'settings.nav.devices' } },
      { path: 'rules', name: 'settings-rules', component: () => import('./views/SettingsRulesView.vue'), meta: { minRole: 'operator', titleKey: 'settings.nav.rules' } },
      { path: 'reports', name: 'settings-reports', component: () => import('./views/SettingsReportsView.vue'), meta: { minRole: 'operator', titleKey: 'reports.nav' } },
      // The panel link of a report notification (hub/report/service.go):
      // /settings/reports/<id>/history?period=<period_start>. Canonical ids
      // only, as the hub's api.ParseID accepts.
      {
        path: 'reports/:id([1-9]\\d*)/history',
        name: 'settings-report-history',
        component: () => import('./views/ReportHistoryView.vue'),
        props: (route) => ({ id: Number(route.params.id), period: periodParam(route.query.period) }),
        meta: { minRole: 'operator', titleKey: 'reports.historyTitle' },
      },
      { path: 'channels', name: 'settings-channels', component: () => import('./views/SettingsChannelsView.vue'), meta: { minRole: 'operator', titleKey: 'settings.nav.channels' } },
      { path: 'silences', name: 'settings-silences', component: () => import('./views/SettingsSilencesView.vue'), meta: { minRole: 'operator', titleKey: 'settings.nav.silences' } },
      { path: 'status-pages', name: 'settings-status-pages', component: () => import('./views/StatusPagesView.vue'), meta: { minRole: 'operator', titleKey: 'statusPages.nav' } },
      { path: 'users', name: 'settings-users', component: () => import('./views/SettingsUsersView.vue'), meta: { minRole: 'admin', titleKey: 'settings.nav.users' } },
      { path: 'audit', name: 'settings-audit', component: () => import('./views/SettingsAuditView.vue'), meta: { minRole: 'admin', titleKey: 'settings.nav.audit' } },
      { path: 'system', name: 'settings-system', component: () => import('./views/SettingsSystemView.vue'), meta: { minRole: 'admin', titleKey: 'settings.nav.system' } },
    ],
  },
  { path: '/account', name: 'account', component: () => import('./views/AccountView.vue'), meta: { minRole: 'viewer', titleKey: 'nav.account' } },
  { path: '/about', name: 'about', component: () => import('./views/AboutView.vue'), meta: { minRole: 'viewer', titleKey: 'nav.about' } },
  {
    // The public status page is a separate entry (see main.ts). If the panel
    // router ever navigates here, load the page from the hub instead. The slug
    // pattern equals the one of public-status/detect.ts, so a full load always
    // ends in the public entry and never loops back into the panel (hence
    // case-sensitive, as the hub's slugs are lower case). Not marked
    // public: decideRoute would send signed-in users to the overview.
    path: '/status/:slug([a-z0-9-]{1,40})',
    sensitive: true,
    name: 'public-status',
    component: { render: () => null },
    meta: { minRole: 'viewer' },
    beforeEnter: (to) => {
      hardNavigate(to.fullPath)
      return false
    },
  },
  { path: '/:pathMatch(.*)*', name: 'not-found', component: () => import('./views/NotFoundView.vue'), meta: { minRole: 'viewer', titleKey: 'notFound.title' } },
]

// applyTitle names the page after the route's titleKey in the current
// language. installGuards calls it after every navigation and App.vue again
// whenever the language changes: a pack that loads on demand (phase 6 item
// 11) may arrive after the navigation that named the page.
export function applyTitle(to: { meta: RouteMeta }): void {
  const key = to.meta.titleKey
  document.title = key ? `${translate(key)} · OmniViewPlus` : 'OmniViewPlus'
}

export function installGuards(router: Router): void {
  // signedIn records that this document has held a session. Once it has, the
  // way to the login page is a full page load, which drops the stores of the
  // ended session; anonymous visitors stay inside the app.
  let signedIn = false
  router.beforeEach(async (to) => {
    const auth = useAuthStore()
    try {
      await auth.ensureLoaded()
    } catch (e) {
      pushToast({ kind: 'error', message: errorText(e) })
      return to.meta.public ? true : { name: 'login' }
    }
    if (auth.user) signedIn = true
    const result = decideRoute({ name: to.name, fullPath: to.fullPath, meta: to.meta }, { setupRequired: auth.setupRequired, user: auth.user })
    if (result === true) return true
    if (result.reason === 'login' && signedIn) {
      hardNavigate(router.resolve(result.to).fullPath)
      return false
    }
    if (result.reason === 'forbidden') pushToast({ kind: 'error', message: translate('errors.forbidden') })
    return result.to
  })
  router.afterEach((to) => applyTitle(to))
}

// A lazy view that fails to load with one of these messages (Chromium,
// Firefox, Safari, Vite's CSS preload) is most likely a chunk of the build
// before a hub upgrade: the new build has new hashed names.
const STALE_CHUNK = /dynamically imported module|Importing a module script failed|Unable to preload CSS/i
const CHUNK_RELOAD_KEY = 'ovp.chunkReload'

function reloadedPath(): unknown {
  try {
    return (JSON.parse(sessionStorage.getItem(CHUNK_RELOAD_KEY) ?? 'null') as { path?: unknown } | null)?.path
  } catch {
    return undefined
  }
}

// installChunkReload loads the target page as a new document when its view
// chunk is gone, so a long-lived tab picks up the new build instead of
// silently not navigating. A marker in sessionStorage allows one such reload
// per page until a navigation works, however long the reload takes; if the
// page fails again after its reload, the cause is something else, so it stops
// and says so.
export function installChunkReload(router: Router): void {
  router.onError((err: unknown, to) => {
    const text = err instanceof Error ? err.message : String(err)
    if (!STALE_CHUNK.test(text)) return
    if (reloadedPath() === to.fullPath) {
      pushToast({ kind: 'error', message: translate('errors.page_load') })
      return
    }
    try {
      sessionStorage.setItem(CHUNK_RELOAD_KEY, JSON.stringify({ path: to.fullPath }))
    } catch {
      // Storage disabled: no marker means no reload either, or it could loop.
      pushToast({ kind: 'error', message: translate('errors.page_load') })
      return
    }
    hardNavigate(to.fullPath)
  })
  router.afterEach((_to, _from, failure) => {
    if (failure) return
    try {
      sessionStorage.removeItem(CHUNK_RELOAD_KEY)
    } catch {
      // storage disabled
    }
  })
}

export function createAppRouter(history: RouterHistory = createWebHistory()): Router {
  const router = createRouter({ history, routes, scrollBehavior: () => ({ top: 0 }) })
  installGuards(router)
  installChunkReload(router)
  return router
}
