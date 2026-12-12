import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))

import { ApiError, apiFetch } from '@/api/client'
import { useAuthStore } from '@/stores/auth'
import { mountOptions } from '@/test/mount'
import { signInAs } from '@/test/session'
import OidcLinkCard from './OidcLinkCard.vue'
import { confirmAction } from '@/composables/useConfirm'

function mountCard(props: Partial<{ oidcError: string | null; linked: boolean; navigate: (u: string) => void }> = {}, totp = false) {
  const opts = mountOptions()
  const user = signInAs('viewer')
  if (totp) useAuthStore().replaceUser({ ...user, totp_enabled: true })
  return mount(OidcLinkCard, { props: { oidcError: null, linked: false, navigate: vi.fn(), ...props }, ...opts })
}

function linkCalls() {
  return vi.mocked(apiFetch).mock.calls.filter((c) => c[0] === 'POST' && c[1] === '/api/v1/me/oidc/link')
}

// The stubbed Teleport re-creates the dialog's elements on every update, so
// these helpers look them up again each time instead of holding wrappers.
type W = ReturnType<typeof mountCard>
async function openLinkDialog(w: W): Promise<void> {
  await w.find('[data-action="link"]').trigger('click')
  await flushPromises()
}
const field = (w: W, sel: string) => w.get(`#oidc-link-form ${sel}`)
const submitDisabled = (w: W) => w.get('button[form="oidc-link-form"]').attributes('disabled') !== undefined
async function submit(w: W): Promise<void> {
  await w.get('#oidc-link-form').trigger('submit')
  await flushPromises()
}

describe('OidcLinkCard', () => {
  beforeEach(() => {
    vi.mocked(apiFetch).mockReset()
  })

  it('is hidden when OIDC is disabled', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ enabled: false, linked: false, can_unlink: false })
    const w = mountCard()
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/me/oidc')
    expect(w.html()).not.toContain('Single sign-on')
  })

  it('asks for the password, starts linking and follows the redirect', async () => {
    const navigate = vi.fn()
    vi.mocked(apiFetch).mockImplementation(async (method) =>
      method === 'POST' ? { redirect_url: 'https://id.example.com/auth?x=1' } : { enabled: true, linked: false, can_unlink: false },
    )
    const w = mountCard({ navigate })
    await flushPromises()
    expect(w.text()).toContain('Not linked')
    expect(w.text()).toContain('skips the two-step code')
    await openLinkDialog(w)
    expect(w.find('#oidc-link-form input[autocomplete="one-time-code"]').exists()).toBe(false)
    expect(submitDisabled(w)).toBe(true)
    await field(w, 'input[autocomplete="current-password"]').setValue('pw')
    expect(submitDisabled(w)).toBe(false)
    await submit(w)
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/me/oidc/link', { current_password: 'pw' })
    expect(navigate).toHaveBeenCalledWith('https://id.example.com/auth?x=1')
    expect(w.find('#oidc-link-form').exists()).toBe(false)
  })

  it('sends the two-step code (or a recovery code) when two-step verification is on', async () => {
    const navigate = vi.fn()
    vi.mocked(apiFetch).mockImplementation(async (method) =>
      method === 'POST' ? { redirect_url: 'https://id.example.com/auth' } : { enabled: true, linked: false, can_unlink: false },
    )
    const w = mountCard({ navigate }, true)
    await flushPromises()
    await openLinkDialog(w)
    expect(field(w, 'input[autocomplete="one-time-code"]').attributes('inputmode')).toBeUndefined()
    await field(w, 'input[autocomplete="current-password"]').setValue('pw')
    expect(submitDisabled(w)).toBe(true)
    await field(w, 'input[autocomplete="one-time-code"]').setValue(' abcde-fghij ')
    expect(submitDisabled(w)).toBe(false)
    await submit(w)
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/me/oidc/link', { current_password: 'pw', totp: 'abcde-fghij' })
    expect(navigate).toHaveBeenCalledWith('https://id.example.com/auth')
  })

  it('shows a wrong password in the dialog and clears the fields when it is closed', async () => {
    const navigate = vi.fn()
    vi.mocked(apiFetch).mockImplementation(async (method) => {
      if (method === 'POST') throw new ApiError(400, 'invalid_password', 'wrong password')
      return { enabled: true, linked: false, can_unlink: false }
    })
    const w = mountCard({ navigate })
    await flushPromises()
    await openLinkDialog(w)
    await field(w, 'input[autocomplete="current-password"]').setValue('nope')
    await submit(w)
    expect(linkCalls()).toHaveLength(1)
    expect(field(w, '[role="alert"]').text()).toBe('The current password is wrong.')
    expect(navigate).not.toHaveBeenCalled()
    await w.findAll('button').find((b) => b.text() === 'Cancel')!.trigger('click')
    await flushPromises()
    await openLinkDialog(w)
    expect((field(w, 'input[autocomplete="current-password"]').element as HTMLInputElement).value).toBe('')
    expect(w.find('#oidc-link-form [role="alert"]').exists()).toBe(false)
  })

  it('explains a provider that cannot be reached', async () => {
    vi.mocked(apiFetch).mockImplementation(async (method) => {
      if (method === 'POST') throw new ApiError(502, 'oidc_provider_unreachable', 'down')
      return { enabled: true, linked: false, can_unlink: false }
    })
    const w = mountCard()
    await flushPromises()
    await openLinkDialog(w)
    await field(w, 'input[autocomplete="current-password"]').setValue('pw')
    await submit(w)
    expect(field(w, '[role="alert"]').text()).toContain('cannot be reached')
  })

  it('asks to wait a minute when the OIDC routes are rate limited', async () => {
    vi.mocked(apiFetch).mockImplementation(async (method) => {
      if (method === 'POST') throw new ApiError(429, 'rate_limited', 'slow down')
      return { enabled: true, linked: false, can_unlink: false }
    })
    const w = mountCard()
    await flushPromises()
    await openLinkDialog(w)
    await field(w, 'input[autocomplete="current-password"]').setValue('pw')
    await submit(w)
    expect(field(w, '[role="alert"]').text()).toBe('Too many requests. Please wait a minute and try again.')
  })

  it('does not follow a redirect that is not an http(s) URL', async () => {
    const navigate = vi.fn()
    vi.mocked(apiFetch).mockImplementation(async (method) =>
      method === 'POST' ? { redirect_url: 'javascript:alert(1)' } : { enabled: true, linked: false, can_unlink: false },
    )
    const w = mountCard({ navigate })
    await flushPromises()
    await openLinkDialog(w)
    await field(w, 'input[autocomplete="current-password"]').setValue('pw')
    await submit(w)
    expect(navigate).not.toHaveBeenCalled()
    expect(field(w, '[role="alert"]').text()).toBe('Single sign-on failed.')
  })

  it('does not leave the page when the dialog was closed while the request ran', async () => {
    const navigate = vi.fn()
    let answer: (v: unknown) => void = () => {}
    vi.mocked(apiFetch).mockImplementation((method) =>
      method === 'POST' ? new Promise((resolve) => (answer = resolve)) : Promise.resolve({ enabled: true, linked: false, can_unlink: false }),
    )
    const w = mountCard({ navigate })
    await flushPromises()
    await openLinkDialog(w)
    await field(w, 'input[autocomplete="current-password"]').setValue('pw')
    await w.get('#oidc-link-form').trigger('submit')
    await w.findAll('button').find((b) => b.text() === 'Cancel')!.trigger('click')
    answer({ redirect_url: 'https://id.example.com/auth' })
    await flushPromises()
    expect(linkCalls()).toHaveLength(1)
    expect(navigate).not.toHaveBeenCalled()
  })

  it('asks for the code when the hub wants one, even if the stored user says two-step is off', async () => {
    const navigate = vi.fn()
    let calls = 0
    vi.mocked(apiFetch).mockImplementation(async (method) => {
      if (method !== 'POST') return { enabled: true, linked: false, can_unlink: false }
      calls++
      if (calls === 1) throw new ApiError(400, 'invalid_totp', 'code required')
      return { redirect_url: 'https://id.example.com/auth' }
    })
    const w = mountCard({ navigate })
    await flushPromises()
    await openLinkDialog(w)
    expect(w.find('#oidc-link-form input[autocomplete="one-time-code"]').exists()).toBe(false)
    await field(w, 'input[autocomplete="current-password"]').setValue('pw')
    await submit(w)
    expect(field(w, '[role="alert"]').text()).toBe('The verification code is not valid.')
    expect(submitDisabled(w)).toBe(true)
    await field(w, 'input[autocomplete="one-time-code"]').setValue('123456')
    await submit(w)
    expect(apiFetch).toHaveBeenLastCalledWith('POST', '/api/v1/me/oidc/link', { current_password: 'pw', totp: '123456' })
    expect(navigate).toHaveBeenCalledWith('https://id.example.com/auth')
  })

  it('unlinks after confirmation', async () => {
    vi.mocked(confirmAction).mockResolvedValue(true)
    vi.mocked(apiFetch).mockImplementation(async (method) =>
      method === 'DELETE' ? { enabled: true, linked: false, can_unlink: false } : { enabled: true, linked: true, can_unlink: true },
    )
    const w = mountCard({ linked: true })
    await flushPromises()
    expect(w.text()).toContain('Your account is now linked.')
    await w.find('[data-action="unlink"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/me/oidc')
    expect(w.text()).toContain('Not linked')
  })

  it('explains why unlinking is refused', async () => {
    vi.mocked(confirmAction).mockResolvedValue(true)
    vi.mocked(apiFetch).mockImplementation(async (method) => {
      if (method === 'DELETE') throw new ApiError(409, 'no_password', 'no password')
      return { enabled: true, linked: true, can_unlink: true }
    })
    const w = mountCard()
    await flushPromises()
    await w.find('[data-action="unlink"]').trigger('click')
    await flushPromises()
    expect(w.find('[role="alert"]').text()).toContain('has no password')
  })

  it('shows a callback error and the reason it cannot be unlinked', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ enabled: true, linked: true, can_unlink: false })
    const w = mountCard({ oidcError: 'subject_in_use' })
    await flushPromises()
    expect(w.find('[role="alert"]').text()).toContain('already linked to another user')
    expect(w.find('[data-action="unlink"]').exists()).toBe(false)
    expect(w.text()).toContain('cannot be unlinked')
  })

  it('explains not_authorized as a link that was not completed', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ enabled: true, linked: false, can_unlink: false })
    const w = mountCard({ oidcError: 'not_authorized' })
    await flushPromises()
    expect(w.find('[role="alert"]').text()).toContain('The link was not completed')
  })

  it('offers to remove a link made at an earlier issuer (D21)', async () => {
    vi.mocked(confirmAction).mockResolvedValue(true)
    vi.mocked(apiFetch).mockImplementation(async (method) =>
      method === 'DELETE' ? { enabled: true, linked: false, can_unlink: false } : { enabled: true, linked: false, can_unlink: true },
    )
    const w = mountCard()
    await flushPromises()
    expect(w.text()).toContain('Not linked')
    expect(w.text()).toContain('no longer signs in')
    expect(w.text()).not.toContain('cannot be unlinked')
    expect(w.find('[data-action="link"]').exists()).toBe(true)
    await w.find('[data-action="remove-old"]').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/me/oidc')
    expect(w.find('[data-action="remove-old"]').exists()).toBe(false)
    expect(w.text()).not.toContain('no longer signs in')
  })
})
