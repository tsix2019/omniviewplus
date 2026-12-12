import type { Schemas } from '@/api/types'
import { safeRedirect } from './guard'

export type AuthProviders = Schemas['AuthProviders']
export type MyOIDCLink = Schemas['MyOIDCLink']
export type OIDCSettings = Schemas['OIDCSettings']
export type OIDCSettingsUpdate = Schemas['OIDCSettingsUpdate']
// OidcRole is a role_map value; admin is granted only through role_map.
export type OidcRole = Schemas['OIDCRole']
// OidcDefaultRole is the role when no mapping matches (D23: never admin).
export type OidcDefaultRole = Schemas['OIDCDefaultRole']

export const OIDC_START_URL = '/api/v1/auth/oidc/start'
export const PASSWORD_LOGIN_DISABLED = 'password_login_disabled'
export const MASK = '********'
// Codes the hub appends as ?oidc_error= to /login and /account. The last two
// are the start and callback refusals the hub turns into redirects (D29).
export const OIDC_ERROR_CODES = [
  'flow_expired',
  'state_mismatch',
  'provider_error',
  'invalid_token',
  'nonce_mismatch',
  'not_authorized',
  'account_disabled',
  'subject_in_use',
  'rate_limited',
  'oidc_disabled',
] as const

export const OIDC_ROLES: readonly OidcRole[] = ['viewer', 'operator', 'admin']
export const OIDC_DEFAULT_ROLES: readonly OidcDefaultRole[] = ['viewer', 'operator', 'none']

// Limits of hub/sso/settings.go, counted in characters (runes) after cleaning.
const MAX_BUTTON_LABEL = 64
const MAX_ROLE_CLAIM = 128
const MAX_ROLE_MAP_KEY = 128
const MAX_ROLE_MAP = 50
const MAX_ISSUER_BYTES = 2048

export const SETTINGS_ERRORS = [
  'issuer',
  'clientId',
  'clientSecret',
  'secretReenter',
  'secretMask',
  'scopes',
  'buttonLabel',
  'roleClaim',
  'noneNeedsClaim',
  'roleMap',
  'roleMapDuplicate',
  'disablePassword',
] as const
export type SettingsError = (typeof SETTINGS_ERRORS)[number]

function settingsError(name: SettingsError): string {
  return `sso.settings.errors.${name}`
}

// cleanText mirrors the hub's cleaning of the button text, the role claim
// and role_map keys (display.Clean, then TrimSpace): control characters
// (C0, DEL, C1) and the bidi controls U+202A-U+202E and U+2066-U+2069 are
// removed before lengths and duplicates are judged.
export function cleanText(s: string): string {
  return s.replace(/[\u0000-\u001F\u007F-\u009F\u202A-\u202E\u2066-\u2069]/g, '').trim()
}

function chars(s: string): number {
  return [...s].length
}

// oidcErrorKey picks the message for an ?oidc_error= code. On the account
// page not_authorized means the link callback came back without the session
// of the user who started it.
export function oidcErrorKey(code: string, page: 'login' | 'account' = 'login'): string {
  if (!(OIDC_ERROR_CODES as readonly string[]).includes(code)) return 'sso.errors.unknown'
  if (page === 'account' && code === 'not_authorized') return 'sso.errors.link_not_authorized'
  return `sso.errors.${code}`
}

function first(v: unknown): string | null {
  const x = Array.isArray(v) ? v[0] : v
  return typeof x === 'string' && x !== '' ? x : null
}

// readOidcQuery reads what the OIDC callback appends to /login and /account.
export function readOidcQuery(query: Record<string, unknown>): { error: string | null; linked: boolean } {
  return { error: first(query.oidc_error), linked: first(query.oidc_linked) === '1' }
}

// oidcStartUrl is the same-origin URL that begins the sign-in. Only a local
// path is passed on as ?redirect=; the hub checks it again and falls back to
// the dashboard for anything it does not accept.
export function oidcStartUrl(target: string): string {
  const path = safeRedirect(target)
  return path === '/' ? OIDC_START_URL : `${OIDC_START_URL}?redirect=${encodeURIComponent(path)}`
}

// isNavigableUrl guards the link redirect: only an absolute http(s) URL is
// followed, never javascript: or data:.
export function isNavigableUrl(raw: string): boolean {
  try {
    const u = new URL(raw)
    return u.protocol === 'https:' || u.protocol === 'http:'
  } catch {
    return false
  }
}

export interface OidcForm extends Omit<OIDCSettingsUpdate, 'role_map'> {
  roleRows: Array<{ k: string; v: string }>
}

export function settingsToForm(s: OIDCSettings): OidcForm {
  return {
    enabled: s.enabled,
    issuer: s.issuer,
    client_id: s.client_id,
    client_secret: s.client_secret,
    scopes: s.scopes,
    button_label: s.button_label,
    auto_create: s.auto_create,
    default_role: s.default_role,
    role_claim: s.role_claim,
    roleRows: Object.entries(s.role_map ?? {}).map(([k, v]) => ({ k, v: String(v) })),
    disable_password_login: s.disable_password_login,
  }
}

// formToUpdate builds the PUT body: all eleven fields, never redirect_url.
// Rows without a claim value are blank rows and are left out; duplicates
// are refused by validateOidcForm before this runs.
export function formToUpdate(f: OidcForm): OIDCSettingsUpdate {
  const roleMap: Record<string, OidcRole> = {}
  for (const row of f.roleRows) {
    const k = cleanText(row.k)
    if (k !== '') roleMap[k] = row.v as OidcRole
  }
  return {
    enabled: f.enabled,
    issuer: f.issuer.trim(),
    client_id: f.client_id.trim(),
    client_secret: f.client_secret,
    scopes: f.scopes.trim(),
    button_label: cleanText(f.button_label),
    auto_create: f.auto_create,
    default_role: f.default_role,
    role_claim: cleanText(f.role_claim),
    role_map: roleMap,
    disable_password_login: f.disable_password_login,
  }
}

function isLoopbackHost(host: string): boolean {
  return host === 'localhost' || host === '[::1]' || /^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/.test(host)
}

// issuerOk mirrors the hub's checkIssuer (D22): an absolute https URL with
// no user info, query, fragment or spaces; http only for loopback hosts.
function issuerOk(raw: string): boolean {
  if (raw === '' || new TextEncoder().encode(raw).length > MAX_ISSUER_BYTES) return false
  if (/[\s?#]/.test(raw)) return false
  let u: URL
  try {
    u = new URL(raw)
  } catch {
    return false
  }
  if (u.hostname === '' || u.username !== '' || u.password !== '') return false
  if (u.protocol === 'https:') return true
  return u.protocol === 'http:' && isLoopbackHost(u.hostname)
}

// StoredSecret is what the last GET said: the issuer the stored secret
// belongs to, and whether one is stored at all.
export interface StoredSecret {
  issuer: string
  secretStored: boolean
}

// validateOidcForm returns the message keys of every problem the hub would
// refuse with 400. With `stored`, it also applies the mask rule: the mask
// keeps the secret only while one is stored and the issuer is unchanged.
export function validateOidcForm(f: OidcForm, stored?: StoredSecret): string[] {
  const errors: string[] = []
  const issuer = f.issuer.trim()
  if (f.enabled || issuer !== '') {
    if (!issuerOk(issuer)) errors.push(settingsError('issuer'))
  }
  if (f.enabled && f.client_id.trim() === '') errors.push(settingsError('clientId'))
  if (f.enabled && f.client_secret === '') errors.push(settingsError('clientSecret'))
  if (f.client_secret !== MASK && f.client_secret.includes(MASK)) errors.push(settingsError('secretMask'))
  else if (f.client_secret === MASK && stored) {
    if (!stored.secretStored) errors.push(settingsError('secretMask'))
    else if (issuer !== stored.issuer) errors.push(settingsError('secretReenter'))
  }
  const scopes = f.scopes.trim()
  if (scopes !== '' && !scopes.split(/\s+/).includes('openid')) errors.push(settingsError('scopes'))
  if (chars(cleanText(f.button_label)) > MAX_BUTTON_LABEL) errors.push(settingsError('buttonLabel'))
  const roleClaim = cleanText(f.role_claim)
  if (chars(roleClaim) > MAX_ROLE_CLAIM) errors.push(settingsError('roleClaim'))
  if (f.default_role === 'none' && roleClaim === '') errors.push(settingsError('noneNeedsClaim'))
  const rows = f.roleRows.map((r) => ({ k: cleanText(r.k), v: r.v })).filter((r) => r.k !== '')
  if (
    rows.length > MAX_ROLE_MAP ||
    rows.some((r) => chars(r.k) > MAX_ROLE_MAP_KEY || !(OIDC_ROLES as readonly string[]).includes(r.v))
  ) {
    errors.push(settingsError('roleMap'))
  }
  if (new Set(rows.map((r) => r.k)).size !== rows.length) errors.push(settingsError('roleMapDuplicate'))
  if (f.disable_password_login && !f.enabled) errors.push(settingsError('disablePassword'))
  return errors
}
