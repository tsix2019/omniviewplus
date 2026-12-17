import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { ApiError, apiFetch } from '@/api/client'
import type { Channel, Role } from '@/api/types'
import { useAuthStore } from '@/stores/auth'
import { mountOptions } from '@/test/mount'
import ChannelDialog from './ChannelDialog.vue'

afterEach(() => vi.mocked(apiFetch).mockReset())

function asRole(role: Role) {
  useAuthStore().replaceUser({ id: 7, username: 'me', role, locale: '', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 })
}

function appChannel(config: Record<string, unknown>): Channel {
  return { id: 5, name: 'Phones', type: 'app', config, enabled: true, min_severity: 'warning', digest_sec: 0, created_at: 1, updated_at: 1 } as Channel
}

describe('ChannelDialog', () => {
  it('drops typed secrets and error state when it closes', async () => {
    const w = mount(ChannelDialog, { ...mountOptions(), props: { open: true, channel: null } })
    await flushPromises()
    await w.get('input[type="password"]').setValue('super-secret-bot-token')
    const vm = w.vm as unknown as { config: Record<string, string>; error: string; busy: boolean }
    expect(JSON.stringify(vm.config)).toContain('super-secret-bot-token')
    await w.setProps({ open: false })
    await flushPromises()
    expect(JSON.stringify(vm.config)).not.toContain('super-secret-bot-token')
    expect(vm.error).toBe('')
    expect(vm.busy).toBe(false)
    expect(w.html()).not.toContain('super-secret-bot-token')
  })

  it('offers the phone app type', async () => {
    const w = mount(ChannelDialog, { ...mountOptions(), props: { open: true, channel: null } })
    await flushPromises()
    const options = w.findAll('select')[0]!.findAll('option').map((o) => [o.attributes('value'), o.text()])
    expect(options).toContainEqual(['app', 'Phone app'])
  })

  it('creates an app channel for chosen users and a relay, as an administrator', async () => {
    const opts = mountOptions()
    asRole('admin')
    vi.mocked(apiFetch).mockImplementation(async (method: string, path: string, body?: unknown) => {
      if (method === 'GET' && path === '/api/v1/users') return { items: [{ id: 1, username: 'admin' }, { id: 2, username: 'eve' }], next_cursor: null }
      if (method === 'POST' && path === '/api/v1/channels') return { id: 9, ...(body as object) }
      throw new Error(`unexpected ${method} ${path}`)
    })
    const w = mount(ChannelDialog, { ...opts, props: { open: true, channel: null } })
    await flushPromises()
    await w.findAll('select')[0]!.setValue('app')
    await flushPromises()
    expect(w.text()).toContain('Each phone picks its own minimum severity')
    expect(w.text()).toContain('push relay is not configured')
    await w.get('input.input').setValue('Phones')
    await w.get('input[type="radio"][value="some"]').setValue(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('Choose at least one user, or send to every user.')
    expect(apiFetch).not.toHaveBeenCalledWith('POST', '/api/v1/channels', expect.anything())

    await w.get('input[type="checkbox"][value="2"]').setValue(true)
    const relay = w.get('input[placeholder="https://relay.example.com"]')
    expect(relay.attributes('disabled')).toBeUndefined()
    await relay.setValue(' https://relay.example.com ')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/channels', {
      name: 'Phones', type: 'app', config: { user_ids: [2], relay: 'https://relay.example.com' }, enabled: true, min_severity: 'info', digest_sec: 0,
    })
  })

  it('keeps the relay read-only for an operator and shows why a save fails', async () => {
    const opts = mountOptions()
    asRole('operator')
    vi.mocked(apiFetch).mockImplementation(async (method: string, path: string) => {
      if (method === 'PUT' && path === '/api/v1/channels/5') {
        throw new ApiError(400, 'bad_request', 'push relay is not configured: this hub has no built-in relay, so set relay to the address of a push relay, or use ntfy or Bark instead')
      }
      throw new Error(`unexpected ${method} ${path}`)
    })
    const w = mount(ChannelDialog, { ...opts, props: { open: true, channel: appChannel({ user_ids: [3, 4], relay: '' }) } })
    await flushPromises()
    expect(apiFetch).not.toHaveBeenCalledWith('GET', '/api/v1/users', undefined, expect.anything())
    expect((w.get('input[type="radio"][value="some"]').element as HTMLInputElement).checked).toBe(true)
    // The teleport stub re-renders the dialog body on each change: query afresh.
    const ids = () => w.get('input[id$="-ids"]')
    expect((ids().element as HTMLInputElement).value).toBe('3, 4')
    const relay = w.get('input[placeholder="https://relay.example.com"]')
    expect(relay.attributes('disabled')).toBeDefined()
    expect(w.text()).toContain('Only an administrator can set this.')

    await ids().setValue('3, x')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(w.text()).toContain('Enter user IDs as numbers separated by commas.')
    expect(apiFetch).not.toHaveBeenCalledWith('PUT', expect.anything(), expect.anything())

    await ids().setValue('3')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/channels/5', {
      name: 'Phones', type: 'app', config: { user_ids: [3] }, enabled: true, min_severity: 'warning', digest_sec: 0,
    })
    expect(w.get('.notice--crit').text()).toContain('push relay is not configured')
  })

  it('sends to every user by default and keeps a relay an administrator set', async () => {
    const opts = mountOptions()
    asRole('operator')
    vi.mocked(apiFetch).mockImplementation(async (method: string, _path: string, body?: unknown) => {
      if (method === 'PUT') return { id: 5, ...(body as object) }
      throw new Error(`unexpected ${method}`)
    })
    const w = mount(ChannelDialog, { ...opts, props: { open: true, channel: appChannel({ user_ids: [], relay: 'https://relay.example.com' }) } })
    await flushPromises()
    expect((w.get('input[type="radio"][value="all"]').element as HTMLInputElement).checked).toBe(true)
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/channels/5', {
      name: 'Phones', type: 'app', config: { user_ids: [], relay: 'https://relay.example.com' }, enabled: true, min_severity: 'warning', digest_sec: 0,
    })
  })
})

describe('ChannelDialog merge period', () => {
  it('offers the merge periods and says critical alerts are not merged', async () => {
    vi.mocked(apiFetch).mockImplementation(async (method: string, _path: string, body?: unknown) => {
      if (method === 'POST') return { id: 9, ...(body as object) }
      throw new Error(`unexpected ${method}`)
    })
    const w = mount(ChannelDialog, { ...mountOptions(), props: { open: true, channel: null } })
    await flushPromises()
    const digest = () => w.get('select[data-test="channel-digest"]')
    expect(digest().findAll('option').map((o) => o.text())).toEqual(['Off', '1 minute', '5 minutes', '15 minutes', '30 minutes'])
    expect((digest().element as HTMLSelectElement).value).toBe('0')
    expect(w.text()).toContain('Critical alerts are still sent at once, on their own.')

    await w.get('input.input').setValue('Ops')
    await w.get('input[placeholder^="https://open.feishu.cn"]').setValue('https://open.feishu.cn/open-apis/bot/v2/hook/abc')
    await digest().setValue('300')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/channels', expect.objectContaining({ name: 'Ops', type: 'feishu', digest_sec: 300 }))
  })

  it('shows and keeps the saved period when editing', async () => {
    vi.mocked(apiFetch).mockImplementation(async (method: string, _path: string, body?: unknown) => {
      if (method === 'PUT') return { id: 4, ...(body as object) }
      throw new Error(`unexpected ${method}`)
    })
    const channel = {
      id: 4, name: 'Ops', type: 'wecom', config: { webhook: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc' },
      enabled: true, min_severity: 'info', digest_sec: 900, created_at: 1,
    } as Channel
    const w = mount(ChannelDialog, { ...mountOptions(), props: { open: true, channel } })
    await flushPromises()
    expect((w.get('select[data-test="channel-digest"]').element as HTMLSelectElement).value).toBe('900')
    await w.get('form').trigger('submit')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('PUT', '/api/v1/channels/4', expect.objectContaining({ digest_sec: 900 }))
  })
})
