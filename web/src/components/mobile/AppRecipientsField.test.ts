import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { ApiError, apiFetch } from '@/api/client'
import type { Role } from '@/api/types'
import { ALL_USERS } from '@/models/channels'
import { useAuthStore } from '@/stores/auth'
import { mountOptions } from '@/test/mount'
import AppRecipientsField from './AppRecipientsField.vue'

afterEach(() => vi.mocked(apiFetch).mockReset())

function render(role: Role, modelValue: string, error = '') {
  const opts = mountOptions()
  useAuthStore().replaceUser({ id: 7, username: 'me', role, locale: '', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 })
  return mount(AppRecipientsField, { ...opts, props: { modelValue, label: 'Send to', error } })
}

function emitted(w: ReturnType<typeof render>): string[] {
  return (w.emitted('update:modelValue') ?? []).map((e) => e[0] as string)
}

describe('AppRecipientsField', () => {
  it('lets an administrator tick users', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ items: [{ id: 1, username: 'admin' }, { id: 2, username: 'eve' }], next_cursor: null })
    const w = render('admin', ALL_USERS)
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/users', undefined, { silent: true })
    expect(w.get('legend').text()).toBe('Send to')
    expect((w.get('input[type="radio"][value="all"]').element as HTMLInputElement).checked).toBe(true)
    expect(w.find('input[type="checkbox"]').exists()).toBe(false)

    await w.get('input[type="radio"][value="some"]').setValue(true)
    expect(emitted(w).at(-1)).toBe('') // "these users" with none ticked yet
    await w.setProps({ modelValue: '' })
    expect(w.findAll('input[type="checkbox"]').map((c) => c.element.parentElement!.textContent!.trim())).toEqual(['admin', 'eve'])
    await w.get('input[type="checkbox"][value="2"]').setValue(true)
    expect(emitted(w).at(-1)).toBe('2')
    await w.setProps({ modelValue: '2' })
    await w.get('input[type="checkbox"][value="1"]').setValue(true)
    expect(emitted(w).at(-1)).toBe('1, 2')
    await w.setProps({ modelValue: '1, 2' })
    await w.get('input[type="checkbox"][value="2"]').setValue(false)
    expect(emitted(w).at(-1)).toBe('1')

    await w.get('input[type="radio"][value="all"]').setValue(true)
    expect(emitted(w).at(-1)).toBe(ALL_USERS)
  })

  it('shows the chosen users of a saved channel', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ items: [{ id: 1, username: 'admin' }, { id: 2, username: 'eve' }], next_cursor: null })
    const w = render('admin', '2')
    await flushPromises()
    expect((w.get('input[type="radio"][value="some"]').element as HTMLInputElement).checked).toBe(true)
    expect((w.get('input[type="checkbox"][value="1"]').element as HTMLInputElement).checked).toBe(false)
    expect((w.get('input[type="checkbox"][value="2"]').element as HTMLInputElement).checked).toBe(true)
  })

  it('has an operator type user ids without asking for the user list', async () => {
    const w = render('operator', '4')
    await flushPromises()
    expect(apiFetch).not.toHaveBeenCalled()
    const input = w.get('input[type="text"]')
    expect((input.element as HTMLInputElement).value).toBe('4')
    expect(w.text()).toContain('Only an administrator can list users. Your own user ID is 7.')
    await input.setValue('3, 4')
    expect(emitted(w).at(-1)).toBe('3, 4')
    await w.get('input[type="radio"][value="all"]').setValue(true)
    expect(emitted(w).at(-1)).toBe(ALL_USERS)
  })

  it('falls back to typing ids when the user list cannot be loaded', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(503, 'unavailable', 'down'))
    const w = render('admin', '3')
    await flushPromises()
    expect(w.find('input[type="checkbox"]').exists()).toBe(false)
    expect((w.get('input[type="text"]').element as HTMLInputElement).value).toBe('3')
    expect(w.text()).toContain('Could not load the user list. Your own user ID is 7.')
    expect(w.text()).not.toContain('Only an administrator can list users.')
  })

  it('shows the error the form found', async () => {
    const w = render('operator', '3, x', 'Enter user IDs as numbers separated by commas.')
    await flushPromises()
    const err = w.get('[role="alert"]')
    expect(err.text()).toBe('Enter user IDs as numbers separated by commas.')
    const input = w.get('input[type="text"]')
    expect(input.attributes('aria-invalid')).toBe('true')
    expect(input.attributes('aria-describedby')).toContain(err.attributes('id'))
  })

  it('follows a value set to every user from outside', async () => {
    const w = render('operator', '3')
    await flushPromises()
    await w.setProps({ modelValue: ALL_USERS })
    expect((w.get('input[type="radio"][value="all"]').element as HTMLInputElement).checked).toBe(true)
    expect(w.find('input[type="text"]').exists()).toBe(false)
  })

  it('follows any value set from outside', async () => {
    const w = render('operator', ALL_USERS)
    await flushPromises()
    await w.setProps({ modelValue: '5, 6' })
    expect((w.get('input[type="radio"][value="some"]').element as HTMLInputElement).checked).toBe(true)
    expect((w.get('input[type="text"]').element as HTMLInputElement).value).toBe('5, 6')
  })
})
