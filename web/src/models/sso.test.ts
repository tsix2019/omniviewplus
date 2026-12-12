import { describe, expect, it } from 'vitest'
import {
  cleanText,
  formToUpdate,
  isNavigableUrl,
  MASK,
  OIDC_ERROR_CODES,
  oidcErrorKey,
  oidcStartUrl,
  readOidcQuery,
  settingsToForm,
  validateOidcForm,
  type OIDCSettings,
} from './sso'

const settings: OIDCSettings = {
  enabled: true, issuer: 'https://id.example.com/realms/main', client_id: 'ovp', client_secret: MASK, scopes: '',
  button_label: 'Company SSO', auto_create: true, default_role: 'viewer', role_claim: 'realm_access.roles',
  role_map: { 'ovp-admins': 'admin', 'ovp-ops': 'operator' }, disable_password_login: false,
  redirect_url: 'https://ovp.example.com/api/v1/auth/oidc/callback',
}

describe('sso helpers', () => {
  it('maps error codes to messages', () => {
    expect(oidcErrorKey('state_mismatch')).toBe('sso.errors.state_mismatch')
    expect(oidcErrorKey('weird')).toBe('sso.errors.unknown')
  })

  it('knows the two refusals the hub redirects to the login page (D29)', () => {
    expect(OIDC_ERROR_CODES).toContain('rate_limited')
    expect(OIDC_ERROR_CODES).toContain('oidc_disabled')
    expect(oidcErrorKey('rate_limited')).toBe('sso.errors.rate_limited')
    expect(oidcErrorKey('oidc_disabled')).toBe('sso.errors.oidc_disabled')
  })

  it('explains not_authorized differently on the account page', () => {
    expect(oidcErrorKey('not_authorized', 'login')).toBe('sso.errors.not_authorized')
    expect(oidcErrorKey('not_authorized', 'account')).toBe('sso.errors.link_not_authorized')
    expect(oidcErrorKey('subject_in_use', 'account')).toBe('sso.errors.subject_in_use')
  })

  it('reads the query parameters the callback sets', () => {
    expect(readOidcQuery({ oidc_error: 'not_authorized' })).toEqual({ error: 'not_authorized', linked: false })
    expect(readOidcQuery({ oidc_linked: '1' })).toEqual({ error: null, linked: true })
    expect(readOidcQuery({ oidc_error: ['flow_expired', 'x'] })).toEqual({ error: 'flow_expired', linked: false })
    expect(readOidcQuery({})).toEqual({ error: null, linked: false })
  })

  it('builds the start URL with a local return path only', () => {
    expect(oidcStartUrl('/')).toBe('/api/v1/auth/oidc/start')
    expect(oidcStartUrl('/devices/3')).toBe('/api/v1/auth/oidc/start?redirect=%2Fdevices%2F3')
    expect(oidcStartUrl('/alerts?state=firing')).toBe('/api/v1/auth/oidc/start?redirect=%2Falerts%3Fstate%3Dfiring')
    expect(oidcStartUrl('https://evil.example/')).toBe('/api/v1/auth/oidc/start')
    expect(oidcStartUrl('//evil.example/x')).toBe('/api/v1/auth/oidc/start')
    expect(oidcStartUrl('/\\evil.example')).toBe('/api/v1/auth/oidc/start')
  })

  it('only follows http(s) redirect URLs', () => {
    expect(isNavigableUrl('https://id.example.com/auth?x=1')).toBe(true)
    expect(isNavigableUrl('http://localhost:8080/auth')).toBe(true)
    expect(isNavigableUrl('javascript:alert(1)')).toBe(false)
    expect(isNavigableUrl('data:text/html,x')).toBe(false)
    expect(isNavigableUrl('')).toBe(false)
  })

  it('converts settings to a form and back without redirect_url', () => {
    const f = settingsToForm(settings)
    expect(f.roleRows).toEqual([{ k: 'ovp-admins', v: 'admin' }, { k: 'ovp-ops', v: 'operator' }])
    const update = formToUpdate({ ...f, issuer: ' https://id.example.com/realms/main ', roleRows: [...f.roleRows, { k: ' ', v: 'viewer' }] })
    expect(update).toEqual({
      enabled: true, issuer: 'https://id.example.com/realms/main', client_id: 'ovp', client_secret: MASK, scopes: '',
      button_label: 'Company SSO', auto_create: true, default_role: 'viewer', role_claim: 'realm_access.roles',
      role_map: { 'ovp-admins': 'admin', 'ovp-ops': 'operator' }, disable_password_login: false,
    })
    expect(Object.keys(update)).toHaveLength(11)
  })

  it('validates the settings form', () => {
    const ok = settingsToForm(settings)
    expect(validateOidcForm(ok)).toEqual([])
    expect(validateOidcForm({ ...ok, issuer: 'id.example.com' })).toEqual(['sso.settings.errors.issuer'])
    expect(validateOidcForm({ ...ok, client_id: '' })).toEqual(['sso.settings.errors.clientId'])
    expect(validateOidcForm({ ...ok, scopes: 'profile email' })).toEqual(['sso.settings.errors.scopes'])
    expect(validateOidcForm({ ...ok, roleRows: [{ k: 'x', v: 'root' }] })).toEqual(['sso.settings.errors.roleMap'])
    expect(validateOidcForm({ ...ok, enabled: false, disable_password_login: true })).toEqual(['sso.settings.errors.disablePassword'])
    expect(validateOidcForm({ ...ok, enabled: false, issuer: '', client_id: '', client_secret: '' })).toEqual([])
  })

  it('accepts http issuers only on loopback hosts (D22)', () => {
    const ok = settingsToForm(settings)
    expect(validateOidcForm({ ...ok, issuer: 'http://idp.lan/realms/main' })).toEqual(['sso.settings.errors.issuer'])
    expect(validateOidcForm({ ...ok, issuer: 'http://localhost:8080/realms/main' })).toEqual([])
    expect(validateOidcForm({ ...ok, issuer: 'http://127.0.0.1:8080' })).toEqual([])
    expect(validateOidcForm({ ...ok, issuer: 'http://[::1]:8080' })).toEqual([])
    expect(validateOidcForm({ ...ok, issuer: 'https://id.example.com/realms/main?x=1' })).toEqual(['sso.settings.errors.issuer'])
    expect(validateOidcForm({ ...ok, issuer: 'https://id.example.com/#frag' })).toEqual(['sso.settings.errors.issuer'])
    expect(validateOidcForm({ ...ok, issuer: 'https://user:pw@id.example.com' })).toEqual(['sso.settings.errors.issuer'])
    expect(validateOidcForm({ ...ok, issuer: 'ftp://id.example.com' })).toEqual(['sso.settings.errors.issuer'])
    // A stored issuer is checked even while single sign-on is off.
    expect(validateOidcForm({ ...ok, enabled: false, issuer: 'http://idp.lan' })).toEqual(['sso.settings.errors.issuer'])
  })

  it('needs a client secret while enabled', () => {
    const ok = settingsToForm(settings)
    expect(validateOidcForm({ ...ok, client_secret: '' })).toEqual(['sso.settings.errors.clientSecret'])
    expect(validateOidcForm({ ...ok, client_secret: 'new-secret' })).toEqual([])
  })

  it('needs a role claim for the role none (D23)', () => {
    const ok = settingsToForm(settings)
    expect(validateOidcForm({ ...ok, default_role: 'none', role_claim: '' })).toEqual(['sso.settings.errors.noneNeedsClaim'])
    expect(validateOidcForm({ ...ok, default_role: 'none' })).toEqual([])
  })

  it('counts lengths in characters, not UTF-16 units', () => {
    const ok = settingsToForm(settings)
    expect(validateOidcForm({ ...ok, button_label: '\u{1F600}'.repeat(64) })).toEqual([])
    expect(validateOidcForm({ ...ok, button_label: 'x'.repeat(65) })).toEqual(['sso.settings.errors.buttonLabel'])
    expect(validateOidcForm({ ...ok, role_claim: 'x'.repeat(129) })).toEqual(['sso.settings.errors.roleClaim'])
    expect(validateOidcForm({ ...ok, roleRows: [{ k: '\u{1F600}'.repeat(128), v: 'admin' }] })).toEqual([])
    expect(validateOidcForm({ ...ok, roleRows: [{ k: 'x'.repeat(129), v: 'admin' }] })).toEqual(['sso.settings.errors.roleMap'])
  })

  it('refuses more than 50 mappings and duplicate claim values', () => {
    const ok = settingsToForm(settings)
    const many = Array.from({ length: 51 }, (_, i) => ({ k: `g${i}`, v: 'viewer' }))
    expect(validateOidcForm({ ...ok, roleRows: many })).toEqual(['sso.settings.errors.roleMap'])
    expect(validateOidcForm({ ...ok, roleRows: many.slice(0, 50) })).toEqual([])
    expect(validateOidcForm({ ...ok, roleRows: [{ k: 'ops', v: 'viewer' }, { k: ' ops ', v: 'admin' }] })).toEqual(['sso.settings.errors.roleMapDuplicate'])
  })

  it('cleans text like the hub: control and bidi characters go, then spaces are trimmed', () => {
    expect(cleanText(' a\u0007b\u202Ec\u2066d\u0085 ')).toBe('abcd')
    expect(cleanText('\u200Bzero-width stays')).toBe('\u200Bzero-width stays')
  })

  it('checks role_map keys and the button text after cleaning', () => {
    const ok = settingsToForm(settings)
    expect(validateOidcForm({ ...ok, roleRows: [{ k: 'ops', v: 'viewer' }, { k: 'o\u202Eps', v: 'admin' }] })).toEqual(['sso.settings.errors.roleMapDuplicate'])
    expect(validateOidcForm({ ...ok, roleRows: [{ k: 'x'.repeat(128) + '\u0007\u2066', v: 'admin' }] })).toEqual([])
    expect(validateOidcForm({ ...ok, button_label: 'x'.repeat(64) + '\u202E\u0001' })).toEqual([])
    const update = formToUpdate({ ...ok, button_label: 'SSO\u202E', roleRows: [{ k: 'o\u0007ps', v: 'operator' }, { k: '\u202E', v: 'admin' }] })
    expect(update.button_label).toBe('SSO')
    expect(update.role_map).toEqual({ ops: 'operator' })
  })

  it('keeps the masked secret only for the stored issuer (D10 mask rule)', () => {
    const ok = settingsToForm(settings)
    const stored = { issuer: settings.issuer, secretStored: true }
    expect(validateOidcForm(ok, stored)).toEqual([])
    expect(validateOidcForm({ ...ok, issuer: ' https://id.example.com/realms/main ' }, stored)).toEqual([])
    expect(validateOidcForm({ ...ok, issuer: 'https://id.example.com/realms/main/' }, stored)).toEqual(['sso.settings.errors.secretReenter'])
    expect(validateOidcForm(ok, { issuer: settings.issuer, secretStored: false })).toEqual(['sso.settings.errors.secretMask'])
    expect(validateOidcForm({ ...ok, client_secret: `${MASK}abc` }, stored)).toEqual(['sso.settings.errors.secretMask'])
  })
})
