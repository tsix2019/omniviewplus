import type { ChannelType, Schemas } from '@/api/types'
import { formatUserIds, parseUserIds, userIdsOf } from './mobilePairing'
import { intInRange, maxLength, required, type FieldError, type FormErrors } from './validation'

export const MASK = '********'

// The form value of a userIds field that sends to every user (user_ids: []).
// An empty value instead means "these users" with none chosen yet, which the
// form refuses rather than silently sending to everyone.
export const ALL_USERS = '*'
// The hub accepts at most this many user_ids.
export const MAX_USER_IDS = 100

export const CHANNEL_TYPES: readonly ChannelType[] = ['feishu', 'wecom', 'dingtalk', 'bark', 'telegram', 'ntfy', 'webhook', 'email', 'discord', 'slack', 'gotify', 'serverchan', 'pushplus', 'app']

// A channel's merge period in seconds (hub/notify DigestPeriods); 0 is off.
export type DigestSec = Schemas['Channel']['digest_sec']
export const DIGEST_PERIODS: readonly DigestSec[] = [0, 60, 300, 900, 1800]

// The language key of a merge period's label.
export function digestLabelKey(sec: DigestSec): string {
  return sec === 0 ? 'channels.digestOff' : `channels.digestPeriod.m${sec / 60}`
}

interface ConfigMap {
  feishu: Schemas['ChannelConfigFeishu']
  wecom: Schemas['ChannelConfigWecom']
  dingtalk: Schemas['ChannelConfigDingtalk']
  bark: Schemas['ChannelConfigBark']
  telegram: Schemas['ChannelConfigTelegram']
  ntfy: Schemas['ChannelConfigNtfy']
  webhook: Schemas['ChannelConfigWebhook']
  email: Schemas['ChannelConfigEmail']
  discord: Schemas['ChannelConfigDiscord']
  slack: Schemas['ChannelConfigSlack']
  gotify: Schemas['ChannelConfigGotify']
  serverchan: Schemas['ChannelConfigServerchan']
  pushplus: Schemas['ChannelConfigPushplus']
  app: Schemas['ChannelConfigApp']
}

// userIds: comma-separated user ids, or ALL_USERS (AppRecipientsField).
export type FieldKind = 'text' | 'url' | 'secret' | 'number' | 'list' | 'select' | 'userIds'

export interface FieldSpec<C> {
  key: keyof C & string
  kind: FieldKind
  required: boolean
  options?: readonly string[]
  placeholder?: string
  // Bounds of a number field; 1-65535 (a port) when omitted.
  min?: number
  max?: number
  // Most characters (code points, as the hub counts them) of a text or
  // secret field; 1024 when omitted.
  maxChars?: number
  // Only an administrator may change the value (P4-d); others see it read-only.
  adminOnly?: boolean
  // i18n key of the hint shown under the field.
  hintKey?: string
}

// Field names and required flags follow the ChannelConfig* schemas of plan 5.
export const CHANNEL_FIELDS: { [T in ChannelType]: ReadonlyArray<FieldSpec<ConfigMap[T]>> } = {
  feishu: [
    { key: 'webhook', kind: 'url', required: true, placeholder: 'https://open.feishu.cn/open-apis/bot/v2/hook/…' },
    { key: 'secret', kind: 'secret', required: false },
  ],
  wecom: [{ key: 'webhook', kind: 'url', required: true, placeholder: 'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…' }],
  dingtalk: [
    { key: 'webhook', kind: 'url', required: true, placeholder: 'https://oapi.dingtalk.com/robot/send?access_token=…' },
    { key: 'secret', kind: 'secret', required: false, placeholder: 'SEC…' },
  ],
  bark: [
    { key: 'server', kind: 'url', required: false, placeholder: 'https://api.day.app' },
    { key: 'key', kind: 'secret', required: true },
  ],
  telegram: [
    { key: 'bot_token', kind: 'secret', required: true },
    { key: 'chat_id', kind: 'text', required: true, placeholder: '-1001234567890' },
    { key: 'api_base', kind: 'url', required: false, placeholder: 'https://api.telegram.org' },
  ],
  ntfy: [
    { key: 'server', kind: 'url', required: false, placeholder: 'https://ntfy.sh' },
    { key: 'topic', kind: 'text', required: true },
    { key: 'token', kind: 'secret', required: false },
  ],
  webhook: [
    { key: 'url', kind: 'url', required: true, placeholder: 'https://example.com/hook' },
    { key: 'secret', kind: 'secret', required: false },
  ],
  email: [
    { key: 'host', kind: 'text', required: true, placeholder: 'smtp.example.com' },
    { key: 'port', kind: 'number', required: true },
    { key: 'tls', kind: 'select', required: true, options: ['starttls', 'tls', 'none'] },
    { key: 'username', kind: 'text', required: false },
    { key: 'password', kind: 'secret', required: false },
    { key: 'from', kind: 'text', required: true, placeholder: 'ovp@example.com' },
    { key: 'to', kind: 'list', required: true },
  ],
  discord: [{ key: 'webhook', kind: 'url', required: true, placeholder: 'https://discord.com/api/webhooks/…' }],
  slack: [{ key: 'webhook', kind: 'url', required: true, placeholder: 'https://hooks.slack.com/services/…' }],
  gotify: [
    { key: 'server', kind: 'url', required: true, placeholder: 'https://gotify.example.com' },
    { key: 'token', kind: 'secret', required: true },
    { key: 'priority', kind: 'number', required: false, min: 0, max: 10 },
  ],
  serverchan: [{ key: 'sendkey', kind: 'secret', required: true, placeholder: 'SCT… / sctp…t…' }],
  pushplus: [
    { key: 'token', kind: 'secret', required: true },
    { key: 'topic', kind: 'text', required: false, maxChars: 64 },
  ],
  app: [
    { key: 'user_ids', kind: 'userIds', required: false },
    { key: 'relay', kind: 'url', required: false, placeholder: 'https://relay.example.com', adminOnly: true, hintKey: 'appChannel.relayHint' },
  ],
}

export type ChannelForm = Record<string, string>

function fields(type: ChannelType): ReadonlyArray<FieldSpec<Record<string, unknown>>> {
  return CHANNEL_FIELDS[type] as ReadonlyArray<FieldSpec<Record<string, unknown>>>
}

export function isMasked(v: string): boolean {
  return v.includes(MASK)
}

export function emptyChannelForm(type: ChannelType): ChannelForm {
  const form: ChannelForm = {}
  for (const f of fields(type)) form[f.key] = f.kind === 'userIds' ? ALL_USERS : ''
  if (type === 'email') {
    form.port = '587'
    form.tls = 'starttls'
  }
  return form
}

export function configToForm(type: ChannelType, config: Record<string, unknown>): ChannelForm {
  const form = emptyChannelForm(type)
  for (const f of fields(type)) {
    const v = config[f.key]
    if (v === undefined || v === null) continue
    if (f.kind === 'userIds') {
      const ids = userIdsOf(v)
      form[f.key] = ids.length > 0 ? formatUserIds(ids) : ALL_USERS
    } else form[f.key] = Array.isArray(v) ? v.map(String).join('\n') : String(v)
  }
  return form
}

function listItems(v: string): string[] {
  return v
    .split(/[\n,]/)
    .map((s) => s.trim())
    .filter((s) => s !== '')
}

// userIdsConfig is the user_ids of a userIds form value. An empty list means
// every user to the hub, so only ALL_USERS may become one: a value that
// validation would refuse throws instead of widening the recipients.
function userIdsConfig(key: string, raw: string): number[] {
  if (raw === ALL_USERS) return []
  const ids = parseUserIds(raw)
  if (ids === null || ids.length === 0) throw new Error(`${key}: choose at least one valid user id`)
  return ids
}

export function formToConfig(type: ChannelType, form: ChannelForm): Record<string, unknown> {
  const config: Record<string, unknown> = {}
  for (const f of fields(type)) {
    const raw = (form[f.key] ?? '').trim()
    if (f.kind === 'userIds') {
      config[f.key] = userIdsConfig(f.key, raw)
      continue
    }
    if (raw === '' && !f.required) continue
    if (f.kind === 'number') config[f.key] = Number(raw)
    else if (f.kind === 'list') config[f.key] = listItems(raw)
    else config[f.key] = raw
  }
  return config
}

function userIdsError(v: string): FieldError | null {
  if (v === ALL_USERS) return null
  if (v === '') return { key: 'appChannel.userIdsRequired' }
  const ids = parseUserIds(v)
  if (ids === null) return { key: 'appChannel.userIdsInvalid' }
  if (ids.length === 0) return { key: 'appChannel.userIdsRequired' }
  return ids.length > MAX_USER_IDS ? { key: 'appChannel.userIdsTooMany', params: { max: MAX_USER_IDS } } : null
}

function fieldError(f: FieldSpec<Record<string, unknown>>, value: string): FieldError | null {
  const v = value.trim()
  if (f.kind === 'userIds') return userIdsError(v)
  if (v === '') return f.required ? { key: 'validation.required' } : null
  switch (f.kind) {
    case 'url':
      return /^https?:\/\/\S+$/.test(v) ? null : { key: 'validation.url' }
    case 'number':
      return intInRange(v, f.min ?? 1, f.max ?? 65535)
    case 'list':
      return listItems(v).every((s) => /^[^@\s]+@[^@\s]+$/.test(s)) ? null : { key: 'validation.email' }
    default:
      if (f.maxChars !== undefined) return [...v].length > f.maxChars ? { key: 'validation.maxLength', params: { max: f.maxChars } } : null
      return maxLength(v, 1024)
  }
}

export function validateChannelForm(type: ChannelType, name: string, form: ChannelForm): FormErrors<string> {
  const e: FormErrors<string> = {}
  const n = required(name) ?? maxLength(name.trim(), 64)
  if (n) e.name = n
  for (const f of fields(type)) {
    const err = fieldError(f, form[f.key] ?? '')
    if (err) e[f.key] = err
  }
  return e
}
