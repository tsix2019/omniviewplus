import { describe, expect, it } from 'vitest'
import { MAIN_NAV, SETTINGS_NAV, TAB_NAV, visibleNav } from './nav'

describe('navigation', () => {
  it('filters entries by role', () => {
    expect(visibleNav(MAIN_NAV, 'viewer').map((i) => i.name)).toEqual(['overview', 'attention', 'dashboards', 'board', 'alerts', 'probes', 'account', 'about'])
    expect(visibleNav(MAIN_NAV, 'operator').map((i) => i.name)).toContain('settings')
    expect(visibleNav(SETTINGS_NAV, 'operator').map((i) => i.name)).toEqual(['settings-devices', 'settings-rules', 'settings-reports', 'settings-channels', 'settings-silences', 'settings-status-pages'])
    expect(visibleNav(SETTINGS_NAV, 'admin')).toHaveLength(9)
    expect(visibleNav(TAB_NAV, null)).toEqual([])
    expect(visibleNav(TAB_NAV, 'viewer').map((i) => i.name)).toEqual(['overview', 'board', 'alerts', 'account'])
  })
})
