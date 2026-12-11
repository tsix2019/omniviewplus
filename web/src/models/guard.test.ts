import { describe, expect, it } from 'vitest'
import { decideRoute, routeForError, safeRedirect, type GuardState, type GuardTarget } from './guard'

const page = (name: string, meta: GuardTarget['meta'] = {}, fullPath = `/${name}`): GuardTarget => ({ name, fullPath, meta })
const viewer: GuardState = { setupRequired: false, user: { role: 'viewer', must_change_password: false } }
const operator: GuardState = { setupRequired: false, user: { role: 'operator', must_change_password: false } }
const admin: GuardState = { setupRequired: false, user: { role: 'admin', must_change_password: false } }
const anonymous: GuardState = { setupRequired: false, user: null }

describe('decideRoute', () => {
  it('sends everything to the wizard before setup', () => {
    const s: GuardState = { setupRequired: true, user: null }
    expect(decideRoute(page('overview', { minRole: 'viewer' }, '/'), s)).toEqual({ to: { name: 'setup' }, reason: 'setup' })
    expect(decideRoute(page('setup', { public: true }), s)).toBe(true)
  })

  it('closes the wizard after setup', () => {
    expect(decideRoute(page('setup', { public: true }), anonymous)).toEqual({ to: { name: 'login' }, reason: 'home' })
    expect(decideRoute(page('setup', { public: true }), viewer)).toEqual({ to: { name: 'overview' }, reason: 'home' })
  })

  it('requires a session and remembers where the user was going', () => {
    expect(decideRoute(page('device', { minRole: 'viewer' }, '/devices/3'), anonymous)).toEqual({
      to: { name: 'login', query: { redirect: '/devices/3' } },
      reason: 'login',
    })
    expect(decideRoute(page('overview', { minRole: 'viewer' }, '/'), anonymous)).toEqual({ to: { name: 'login', query: {} }, reason: 'login' })
    expect(decideRoute(page('login', { public: true }), anonymous)).toBe(true)
    expect(decideRoute(page('login', { public: true }), viewer)).toEqual({ to: { name: 'overview' }, reason: 'home' })
  })

  it('enforces the minimum role of each page', () => {
    const settingsDevices = page('settings-devices', { minRole: 'operator' })
    const users = page('settings-users', { minRole: 'admin' })
    expect(decideRoute(settingsDevices, viewer)).toEqual({ to: { name: 'overview' }, reason: 'forbidden' })
    expect(decideRoute(settingsDevices, operator)).toBe(true)
    expect(decideRoute(users, operator)).toEqual({ to: { name: 'overview' }, reason: 'forbidden' })
    expect(decideRoute(users, admin)).toBe(true)
    expect(decideRoute(page('account', { minRole: 'viewer' }), viewer)).toBe(true)
  })

  it('forces a password change before anything else', () => {
    const s: GuardState = { setupRequired: false, user: { role: 'admin', must_change_password: true } }
    expect(decideRoute(page('overview', { minRole: 'viewer' }, '/'), s)).toEqual({ to: { name: 'account', query: { force: '1' } }, reason: 'password' })
    expect(decideRoute(page('account', { minRole: 'viewer' }), s)).toBe(true)
  })
})

describe('routeForError', () => {
  const here = page('device', { minRole: 'viewer' }, '/devices/3')
  it('maps the global error codes', () => {
    expect(routeForError({ status: 409, code: 'setup_required' }, here)).toEqual({ name: 'setup' })
    expect(routeForError({ status: 403, code: 'password_change_required' }, here)).toEqual({ name: 'account', query: { force: '1' } })
    expect(routeForError({ status: 401, code: 'unauthorized' }, here)).toEqual({ name: 'login', query: { redirect: '/devices/3' } })
    expect(routeForError({ status: 401, code: 'unauthorized' }, page('login', { public: true }))).toBeNull()
    expect(routeForError({ status: 404, code: 'not_found' }, here)).toBeNull()
  })
})

describe('safeRedirect', () => {
  it('only accepts local paths', () => {
    expect(safeRedirect('/devices/3?x=1')).toBe('/devices/3?x=1')
    expect(safeRedirect('//evil.example')).toBe('/')
    expect(safeRedirect('/\\evil.example')).toBe('/')
    expect(safeRedirect('https://evil.example')).toBe('/')
    expect(safeRedirect(['/a'])).toBe('/')
  })
})
