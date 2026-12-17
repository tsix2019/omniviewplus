import { describe, expect, it } from 'vitest'
import { ALL_USERS, CHANNEL_FIELDS, CHANNEL_TYPES, configToForm, DIGEST_PERIODS, digestLabelKey, emptyChannelForm, formToConfig, isMasked, MASK, validateChannelForm } from './channels'

describe('channel forms', () => {
  it('lists the merge periods the hub accepts', () => {
    expect(DIGEST_PERIODS).toEqual([0, 60, 300, 900, 1800])
    expect(DIGEST_PERIODS.map(digestLabelKey)).toEqual([
      'channels.digestOff', 'channels.digestPeriod.m1', 'channels.digestPeriod.m5', 'channels.digestPeriod.m15', 'channels.digestPeriod.m30',
    ])
  })

  it('covers the fourteen channel types', () => {
    expect(CHANNEL_TYPES).toEqual(['feishu', 'wecom', 'dingtalk', 'bark', 'telegram', 'ntfy', 'webhook', 'email', 'discord', 'slack', 'gotify', 'serverchan', 'pushplus', 'app'])
    expect(CHANNEL_FIELDS.gotify.map((f) => f.key)).toEqual(['server', 'token', 'priority'])
    expect(CHANNEL_FIELDS.email.map((f) => f.key)).toEqual(['host', 'port', 'tls', 'username', 'password', 'from', 'to'])
  })

  it('converts email settings both ways', () => {
    const form = configToForm('email', { host: 'smtp.example.com', port: 587, tls: 'starttls', username: 'u', password: MASK, from: 'a@example.com', to: ['b@example.com', 'c@example.com'] })
    expect(form.to).toBe('b@example.com\nc@example.com')
    expect(form.port).toBe('587')
    expect(formToConfig('email', { ...form, username: '', to: 'b@example.com, c@example.com\n' })).toEqual({
      host: 'smtp.example.com', port: 587, tls: 'starttls', password: MASK, from: 'a@example.com', to: ['b@example.com', 'c@example.com'],
    })
  })

  it('keeps masked values and drops empty optional fields', () => {
    const form = configToForm('feishu', { webhook: `https://open.feishu.cn/open-apis/bot/v2/hook/${MASK}`, secret: '' })
    expect(isMasked(form.webhook!)).toBe(true)
    expect(formToConfig('feishu', form)).toEqual({ webhook: `https://open.feishu.cn/open-apis/bot/v2/hook/${MASK}` })
  })

  it('validates required fields, urls, ports and addresses', () => {
    expect(validateChannelForm('telegram', '', emptyChannelForm('telegram'))).toMatchObject({
      name: { key: 'validation.required' },
      bot_token: { key: 'validation.required' },
      chat_id: { key: 'validation.required' },
    })
    expect(validateChannelForm('webhook', 'w', { url: 'ftp://x', secret: '' }).url).toEqual({ key: 'validation.url' })
    expect(validateChannelForm('email', 'm', { ...emptyChannelForm('email'), host: 'h', port: '0', from: 'a@b', to: 'nobody' })).toMatchObject({
      port: { key: 'validation.intRange', params: { min: 1, max: 65535 } },
      to: { key: 'validation.email' },
    })
    expect(validateChannelForm('ntfy', 'n', { ...emptyChannelForm('ntfy'), topic: 'alerts' })).toEqual({})
  })

  it('bounds the gotify priority to 0-10 and leaves it optional', () => {
    const form = { server: 'https://gotify.example.com', token: 'A1', priority: '' }
    expect(validateChannelForm('gotify', 'g', form)).toEqual({})
    expect(formToConfig('gotify', form)).toEqual({ server: 'https://gotify.example.com', token: 'A1' })
    expect(validateChannelForm('gotify', 'g', { ...form, priority: '0' })).toEqual({})
    expect(formToConfig('gotify', { ...form, priority: '10' })).toEqual({ server: 'https://gotify.example.com', token: 'A1', priority: 10 })
    expect(validateChannelForm('gotify', 'g', { ...form, priority: '11' }).priority).toEqual({ key: 'validation.intRange', params: { min: 0, max: 10 } })
    expect(validateChannelForm('serverchan', 's', emptyChannelForm('serverchan')).sendkey).toEqual({ key: 'validation.required' })
  })

  it('limits the pushplus topic to 64 characters, counted like the server', () => {
    const form = { token: 't', topic: '群'.repeat(64) }
    expect(validateChannelForm('pushplus', 'p', form)).toEqual({})
    expect(validateChannelForm('pushplus', 'p', { ...form, topic: '😀'.repeat(64) })).toEqual({})
    expect(validateChannelForm('pushplus', 'p', { ...form, topic: 'a'.repeat(65) }).topic).toEqual({ key: 'validation.maxLength', params: { max: 64 } })
  })

  it('describes the app channel: recipients, then a relay only an administrator sets', () => {
    expect(CHANNEL_FIELDS.app).toEqual([
      { key: 'user_ids', kind: 'userIds', required: false },
      { key: 'relay', kind: 'url', required: false, placeholder: 'https://relay.example.com', adminOnly: true, hintKey: 'appChannel.relayHint' },
    ])
  })

  it('converts app settings both ways', () => {
    expect(emptyChannelForm('app')).toEqual({ user_ids: ALL_USERS, relay: '' })
    expect(configToForm('app', { user_ids: [], relay: '' })).toEqual({ user_ids: ALL_USERS, relay: '' })
    expect(configToForm('app', { relay: 'https://relay.example.com' })).toEqual({ user_ids: ALL_USERS, relay: 'https://relay.example.com' })
    expect(configToForm('app', { user_ids: [4, 2, 2, -1, 'x'], relay: '' })).toEqual({ user_ids: '2, 4', relay: '' })
    expect(formToConfig('app', { user_ids: ALL_USERS, relay: '' })).toEqual({ user_ids: [] })
    expect(formToConfig('app', { user_ids: ' 4, 2 ', relay: ' https://relay.example.com ' })).toEqual({ user_ids: [2, 4], relay: 'https://relay.example.com' })
  })

  it('never turns bad recipients into every user', () => {
    // Validation refuses these first; formToConfig refuses them too.
    for (const user_ids of ['', ' ', '1, x', ',']) expect(() => formToConfig('app', { user_ids, relay: '' })).toThrow(/user_ids/)
    expect(() => formToConfig('app', { relay: '' })).toThrow(/user_ids/)
  })

  it('validates the app recipients', () => {
    expect(validateChannelForm('app', 'Phones', emptyChannelForm('app'))).toEqual({})
    expect(validateChannelForm('app', 'Phones', { user_ids: '1, 3', relay: '' })).toEqual({})
    expect(validateChannelForm('app', 'Phones', { user_ids: '', relay: '' }).user_ids).toEqual({ key: 'appChannel.userIdsRequired' })
    expect(validateChannelForm('app', 'Phones', { user_ids: '1, x', relay: '' }).user_ids).toEqual({ key: 'appChannel.userIdsInvalid' })
    const many = Array.from({ length: 101 }, (_, i) => i + 1).join(',')
    expect(validateChannelForm('app', 'Phones', { user_ids: many, relay: '' }).user_ids).toEqual({ key: 'appChannel.userIdsTooMany', params: { max: 100 } })
    expect(validateChannelForm('app', 'Phones', { user_ids: ALL_USERS, relay: 'relay.example.com' }).relay).toEqual({ key: 'validation.url' })
  })
})
