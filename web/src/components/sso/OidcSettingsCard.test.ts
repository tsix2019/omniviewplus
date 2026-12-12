import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { ApiError, apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import OidcSettingsCard from './OidcSettingsCard.vue'

const stored = {
  enabled: true, issuer: 'https://id.example.com/realms/main', client_id: 'ovp', client_secret: '********', scopes: '',
  button_label: '', auto_create: false, default_role: 'viewer', role_claim: '', role_map: {}, disable_password_login: false,
  redirect_url: 'https://ovp.example.com/api/v1/auth/oidc/callback',
}

function putBody(): Record<string, unknown> | undefined {
  return vi.mocked(apiFetch).mock.calls.find((c) => c[0] === 'PUT')?.[2] as Record<string, unknown> | undefined
}

function serve(settings: Record<string, unknown>) {
  vi.mocked(apiFetch).mockImplementation(async (method, _path, body) => (method === 'PUT' ? { ...settings, ...(body as object) } : settings))
}

type W = ReturnType<typeof mount>
const field = (w: W, name: string) => w.get(`[data-field="${name}"]`)
const value = (w: W, name: string) => (field(w, name).element as HTMLInputElement).value
async function save(w: W): Promise<void> {
  await w.get('[data-action="save"]').trigger('click')
  await flushPromises()
}

describe('OidcSettingsCard', () => {
  // Braces: a function returned from beforeEach would run as the teardown.
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
    serve(stored)
  })

  it('shows the redirect URL and that a secret is stored', async () => {
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/system/oidc')
    const readonly = w.findAll('input[readonly]').map((i) => (i.element as HTMLInputElement).value)
    expect(readonly).toContain(stored.redirect_url)
    expect(w.text()).toContain('A secret is stored.')
    expect(field(w, 'clientSecret').attributes('type')).toBe('password')
    expect(field(w, 'clientSecret').attributes('autocomplete')).toBe('new-password')
  })

  it('sends all eleven fields and keeps the stored secret', async () => {
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    await field(w, 'clientId').setValue('ovp-panel')
    await save(w)
    expect(putBody()).toEqual({
      enabled: true, issuer: 'https://id.example.com/realms/main', client_id: 'ovp-panel', client_secret: '********', scopes: '',
      button_label: '', auto_create: false, default_role: 'viewer', role_claim: '', role_map: {}, disable_password_login: false,
    })
    expect(w.text()).not.toContain('Enter the')
  })

  it('removes the stored secret on request', async () => {
    serve({ ...stored, enabled: false })
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    await w.get('[data-action="clear-secret"]').trigger('click')
    expect(w.text()).toContain('The stored secret is removed when you save.')
    await save(w)
    expect(putBody()?.client_secret).toBe('')
  })

  it('never prefills a secret when none is stored', async () => {
    serve({ ...stored, enabled: false, client_secret: '' })
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    expect(value(w, 'clientSecret')).toBe('')
    expect(w.text()).not.toContain('A secret is stored.')
    expect(w.find('[data-action="clear-secret"]').exists()).toBe(false)
  })

  it('replaces the mask when the field is focused and keeps it when nothing was typed', async () => {
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    await field(w, 'clientSecret').trigger('focus')
    expect(value(w, 'clientSecret')).toBe('')
    await field(w, 'clientSecret').trigger('blur')
    expect(value(w, 'clientSecret')).toBe('********')
    await field(w, 'clientSecret').trigger('focus')
    await field(w, 'clientSecret').setValue('s3cret')
    await field(w, 'clientSecret').trigger('blur')
    await save(w)
    expect(putBody()?.client_secret).toBe('s3cret')
  })

  it('asks for the secret again when the issuer changes', async () => {
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    await field(w, 'issuer').setValue('https://login.example.org/realms/main')
    expect(value(w, 'clientSecret')).toBe('')
    expect(w.text()).toContain('The issuer changed: enter the client secret again.')
    await save(w)
    expect(putBody()).toBeUndefined()
    expect(w.get('[role="alert"]').text()).toContain('Enter the client secret.')
    // Back to the stored issuer: the stored secret applies again.
    await field(w, 'issuer').setValue('https://id.example.com/realms/main')
    expect(value(w, 'clientSecret')).toBe('********')
    await field(w, 'issuer').setValue('https://login.example.org/realms/main')
    await field(w, 'clientSecret').setValue('new-secret')
    await save(w)
    expect(putBody()).toMatchObject({ issuer: 'https://login.example.org/realms/main', client_secret: 'new-secret' })
  })

  it('explains that a public URL is required', async () => {
    vi.mocked(apiFetch).mockImplementation(async (method) => {
      if (method === 'PUT') throw new ApiError(400, 'public_url_required', 'public_url is not set')
      return { ...stored, enabled: false, redirect_url: '' }
    })
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('Set the hub\'s public URL (OVP_PUBLIC_URL) first')
    await field(w, 'enabled').setValue(true)
    await save(w)
    expect(w.get('[role="alert"]').text()).toContain('needs the hub\'s public URL')
  })

  it('shows the reason of a refused value', async () => {
    vi.mocked(apiFetch).mockImplementation(async (method) => {
      if (method === 'PUT') throw new ApiError(400, 'bad_request', 'scopes are longer than 2048 bytes')
      return stored
    })
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    await save(w)
    expect(w.get('[role="alert"]').text()).toContain('scopes are longer than 2048 bytes')
  })

  it('validates before sending', async () => {
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    await field(w, 'issuer').setValue('http://idp.lan')
    await field(w, 'clientSecret').setValue('x')
    await save(w)
    expect(w.text()).toContain('Enter the issuer URL')
    expect(putBody()).toBeUndefined()
  })

  it('offers viewer, operator and refuse as the default role, never admin', async () => {
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    const options = field(w, 'defaultRole').findAll('option').map((o) => o.attributes('value'))
    expect(options).toEqual(['viewer', 'operator', 'none'])
    await field(w, 'defaultRole').setValue('none')
    await save(w)
    expect(w.text()).toContain('Refuse sign-in needs a role claim.')
    expect(putBody()).toBeUndefined()
  })

  it('edits the role mapping with a role select per claim value', async () => {
    serve({ ...stored, role_claim: 'groups', role_map: { 'ovp-admins': 'admin' } })
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('must match exactly')
    const rows = () => w.findAll('[data-role-row]')
    expect(rows()).toHaveLength(1)
    expect(rows()[0]!.findAll('option').map((o) => o.attributes('value'))).toEqual(['viewer', 'operator', 'admin'])
    await w.get('[data-action="add-role"]').trigger('click')
    await rows()[1]!.get('input').setValue('Ops Team')
    await rows()[1]!.get('select').setValue('operator')
    await save(w)
    expect(putBody()?.role_map).toEqual({ 'ovp-admins': 'admin', 'Ops Team': 'operator' })
  })

  it('keeps each role row on its own element when a row above is removed', async () => {
    serve({ ...stored, role_claim: 'groups', role_map: { first: 'viewer', second: 'admin' } })
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    const second = w.findAll('[data-role-row]')[1]!.get('input').element
    await w.findAll('[data-role-row]')[0]!.get('button').trigger('click')
    const rows = w.findAll('[data-role-row]')
    expect(rows).toHaveLength(1)
    expect(rows[0]!.get('input').element).toBe(second)
    expect((rows[0]!.get('input').element as HTMLInputElement).value).toBe('second')
  })

  it('refuses a claim value mapped twice', async () => {
    serve({ ...stored, role_claim: 'groups', role_map: { ops: 'viewer' } })
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    await w.get('[data-action="add-role"]').trigger('click')
    await w.findAll('[data-role-row]')[1]!.get('input').setValue(' ops ')
    await save(w)
    expect(w.text()).toContain('Each claim value can be mapped only once.')
    expect(putBody()).toBeUndefined()
  })

  it('lifts the password limit when single sign-on is turned off (the way back from a broken provider)', async () => {
    serve({ ...stored, disable_password_login: true })
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    expect((field(w, 'disablePassword').element as HTMLInputElement).checked).toBe(true)
    await field(w, 'enabled').setValue(false)
    expect((field(w, 'disablePassword').element as HTMLInputElement).checked).toBe(false)
    await save(w)
    expect(putBody()).toMatchObject({ enabled: false, disable_password_login: false })
  })

  it('limits password sign-in only while enabled and warns about lock-outs', async () => {
    serve({ ...stored, enabled: false })
    const w = mount(OidcSettingsCard, mountOptions())
    await flushPromises()
    expect(field(w, 'disablePassword').attributes('disabled')).toBeDefined()
    await field(w, 'enabled').setValue(true)
    expect(field(w, 'disablePassword').attributes('disabled')).toBeUndefined()
    const warn = w.get('[data-testid="password-limit-warning"]').text()
    expect(warn).toContain('OVP_PUBLIC_URL')
    expect(warn).toContain('does not check that the provider can be reached')
    expect(warn).toContain('used up the two-step code')
    expect(warn).toContain('until an administrator lifts this limit')
  })
})
