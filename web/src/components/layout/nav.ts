import type { Role } from '@/api/types'
import { roleAtLeast } from '@/models/roles'

export type IconName = 'grid' | 'chart' | 'bell' | 'gear' | 'user' | 'info' | 'pulse' | 'flag' | 'layout'

export interface NavItem {
  name: string
  labelKey: string
  minRole: Role
  icon: IconName
}

export const MAIN_NAV: readonly NavItem[] = [
  { name: 'overview', labelKey: 'nav.overview', minRole: 'viewer', icon: 'grid' },
  { name: 'attention', labelKey: 'attention.nav', minRole: 'viewer', icon: 'flag' },
  { name: 'dashboards', labelKey: 'dashboards.nav', minRole: 'viewer', icon: 'layout' },
  { name: 'board', labelKey: 'nav.board', minRole: 'viewer', icon: 'chart' },
  { name: 'alerts', labelKey: 'nav.alerts', minRole: 'viewer', icon: 'bell' },
  { name: 'probes', labelKey: 'probeHub.nav', minRole: 'viewer', icon: 'pulse' },
  { name: 'settings', labelKey: 'nav.settings', minRole: 'operator', icon: 'gear' },
  { name: 'account', labelKey: 'nav.account', minRole: 'viewer', icon: 'user' },
  { name: 'about', labelKey: 'nav.about', minRole: 'viewer', icon: 'info' },
]

// Bottom tab bar under 720px: room for five entries only. "about" is reached
// from the account page, and phase 2 pages through links inside the pages.
const TAB_NAMES: readonly string[] = ['overview', 'board', 'alerts', 'settings', 'account']
export const TAB_NAV: readonly NavItem[] = MAIN_NAV.filter((i) => TAB_NAMES.includes(i.name))

export const SETTINGS_NAV: readonly NavItem[] = [
  { name: 'settings-devices', labelKey: 'settings.nav.devices', minRole: 'operator', icon: 'gear' },
  { name: 'settings-rules', labelKey: 'settings.nav.rules', minRole: 'operator', icon: 'gear' },
  { name: 'settings-reports', labelKey: 'reports.nav', minRole: 'operator', icon: 'gear' },
  { name: 'settings-channels', labelKey: 'settings.nav.channels', minRole: 'operator', icon: 'gear' },
  { name: 'settings-silences', labelKey: 'settings.nav.silences', minRole: 'operator', icon: 'gear' },
  { name: 'settings-status-pages', labelKey: 'statusPages.nav', minRole: 'operator', icon: 'gear' },
  { name: 'settings-users', labelKey: 'settings.nav.users', minRole: 'admin', icon: 'gear' },
  { name: 'settings-audit', labelKey: 'settings.nav.audit', minRole: 'admin', icon: 'gear' },
  { name: 'settings-system', labelKey: 'settings.nav.system', minRole: 'admin', icon: 'gear' },
]

export function visibleNav(items: readonly NavItem[], role: Role | null): NavItem[] {
  return items.filter((i) => roleAtLeast(role, i.minRole))
}
