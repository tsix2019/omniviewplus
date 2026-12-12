import { defineStore } from 'pinia'
import { ref, type Ref } from 'vue'
import { apiFetch } from '@/api/client'
import { withQuery } from '@/api/query'
import type {
  AuditEntry, Backup, Channel, ChannelInput, Device, EnrollToken, Page, Rule, RuleInput, Schemas, Silence, SilenceInput, User,
} from '@/api/types'

function upsert<T extends { id: number }>(list: Ref<T[]>, item: T, prepend = false): void {
  const i = list.value.findIndex((x) => x.id === item.id)
  if (i >= 0) list.value = list.value.map((x) => (x.id === item.id ? item : x))
  else list.value = prepend ? [item, ...list.value] : [...list.value, item]
}

function drop<T extends { id: number }>(list: Ref<T[]>, id: number): void {
  list.value = list.value.filter((x) => x.id !== id)
}

export const useSettingsStore = defineStore('settings', () => {
  const enrollTokens = ref<EnrollToken[]>([])
  const rules = ref<Rule[]>([])
  const channels = ref<Channel[]>([])
  const silences = ref<Silence[]>([])
  const silencesLoading = ref(false)
  const silencesFailed = ref(false)
  // silencesLoadedAt is when the list last arrived (0: never), for the stale notice.
  const silencesLoadedAt = ref(0)
  const users = ref<User[]>([])
  const audit = ref<AuditEntry[]>([])
  const auditCursor = ref('')
  const backups = ref<Backup[]>([])

  // Devices (the list itself comes from the overview store)
  const createDevice = (req: Schemas['CreateDeviceRequest']) => apiFetch<Schemas['DeviceCreated']>('POST', '/api/v1/devices', req)
  const patchDevice = (id: number, req: Schemas['PatchDeviceRequest']) => apiFetch<Device>('PATCH', `/api/v1/devices/${id}`, req)
  // The hub deletes every sample of the device before it answers.
  const deleteDevice = (id: number) => apiFetch<void>('DELETE', `/api/v1/devices/${id}`, undefined, { timeoutMs: 5 * 60_000 })
  const rotateDeviceToken = (id: number) => apiFetch<Schemas['DeviceToken']>('POST', `/api/v1/devices/${id}/rotate-token`)

  // Enrollment tokens
  async function loadEnrollTokens(): Promise<void> {
    enrollTokens.value = (await apiFetch<Page<EnrollToken>>('GET', '/api/v1/enroll-tokens')).items
  }
  async function createEnrollToken(req: Schemas['CreateEnrollTokenRequest']): Promise<Schemas['EnrollTokenCreated']> {
    const created = await apiFetch<Schemas['EnrollTokenCreated']>('POST', '/api/v1/enroll-tokens', req)
    upsert(enrollTokens, created.enroll_token, true)
    return created
  }
  async function deleteEnrollToken(id: number): Promise<void> {
    await apiFetch<void>('DELETE', `/api/v1/enroll-tokens/${id}`)
    drop(enrollTokens, id)
  }

  // Rules
  async function loadRules(): Promise<void> {
    rules.value = (await apiFetch<Page<Rule>>('GET', '/api/v1/rules')).items
  }
  async function saveRule(input: RuleInput, id?: number): Promise<Rule> {
    const saved = id ? await apiFetch<Rule>('PUT', `/api/v1/rules/${id}`, input) : await apiFetch<Rule>('POST', '/api/v1/rules', input)
    upsert(rules, saved)
    return saved
  }
  async function deleteRule(id: number): Promise<void> {
    await apiFetch<void>('DELETE', `/api/v1/rules/${id}`)
    drop(rules, id)
  }

  // Channels
  async function loadChannels(): Promise<void> {
    channels.value = (await apiFetch<Page<Channel>>('GET', '/api/v1/channels')).items
  }
  async function saveChannel(input: ChannelInput, id?: number): Promise<Channel> {
    const saved = id ? await apiFetch<Channel>('PUT', `/api/v1/channels/${id}`, input) : await apiFetch<Channel>('POST', '/api/v1/channels', input)
    upsert(channels, saved)
    return saved
  }
  async function deleteChannel(id: number): Promise<void> {
    await apiFetch<void>('DELETE', `/api/v1/channels/${id}`)
    drop(channels, id)
  }
  const testChannel = (id: number) => apiFetch<Schemas['ChannelTestResult']>('POST', `/api/v1/channels/${id}/test`)

  // Silences. The silences page reloads the list on a timer, so a list
  // that was in flight when the user created or deleted one is stale: every
  // load and every change takes a new silencesSeq, and only the latest
  // load writes.
  let silencesSeq = 0
  function changedSilences(): void {
    silencesSeq++
    silencesLoading.value = false
  }
  async function loadSilences(): Promise<void> {
    const mine = ++silencesSeq
    silencesLoading.value = true
    try {
      const items = (await apiFetch<Page<Silence>>('GET', '/api/v1/silences')).items
      if (mine !== silencesSeq) return
      silences.value = items
      silencesLoadedAt.value = Date.now()
      silencesFailed.value = false
    } catch (err) {
      // A stale load's failure is nobody's business: a newer load or change
      // owns the list, so the caller (the page's toast) is not told.
      if (mine !== silencesSeq) return
      silencesFailed.value = true
      throw err
    } finally {
      if (mine === silencesSeq) silencesLoading.value = false
    }
  }
  async function createSilence(input: SilenceInput): Promise<Silence> {
    const created = await apiFetch<Silence>('POST', '/api/v1/silences', input)
    changedSilences()
    upsert(silences, created, true)
    return created
  }
  async function deleteSilence(id: number): Promise<void> {
    await apiFetch<void>('DELETE', `/api/v1/silences/${id}`)
    changedSilences()
    drop(silences, id)
  }

  // Users
  async function loadUsers(): Promise<void> {
    users.value = (await apiFetch<Page<User>>('GET', '/api/v1/users')).items
  }
  async function createUser(req: Schemas['CreateUserRequest']): Promise<User> {
    const created = await apiFetch<User>('POST', '/api/v1/users', req)
    upsert(users, created)
    return created
  }
  async function patchUser(id: number, req: Schemas['PatchUserRequest']): Promise<User> {
    const updated = await apiFetch<User>('PATCH', `/api/v1/users/${id}`, req)
    upsert(users, updated)
    return updated
  }
  async function deleteUser(id: number): Promise<void> {
    await apiFetch<void>('DELETE', `/api/v1/users/${id}`)
    drop(users, id)
  }

  // Audit log
  async function loadAudit(more = false): Promise<void> {
    const cursor = more ? auditCursor.value : ''
    const page = await apiFetch<Page<AuditEntry>>('GET', withQuery('/api/v1/audit', { limit: 50, cursor: cursor || undefined }))
    audit.value = more ? [...audit.value, ...page.items] : page.items
    auditCursor.value = page.next_cursor ?? ''
  }

  // Backups
  async function loadBackups(): Promise<void> {
    backups.value = (await apiFetch<Page<Backup>>('GET', '/api/v1/system/backups')).items
  }
  async function createBackup(): Promise<Backup> {
    // The hub answers after VACUUM INTO, which can take minutes on a large database.
    const b = await apiFetch<Backup>('POST', '/api/v1/system/backups', undefined, { timeoutMs: 10 * 60_000 })
    backups.value = [b, ...backups.value.filter((x) => x.name !== b.name)]
    return b
  }

  return {
    enrollTokens, rules, channels, silences, silencesLoading, silencesFailed, silencesLoadedAt, users, audit, auditCursor, backups,
    createDevice, patchDevice, deleteDevice, rotateDeviceToken,
    loadEnrollTokens, createEnrollToken, deleteEnrollToken,
    loadRules, saveRule, deleteRule,
    loadChannels, saveChannel, deleteChannel, testChannel,
    loadSilences, createSilence, deleteSilence,
    loadUsers, createUser, patchUser, deleteUser,
    loadAudit, loadBackups, createBackup,
  }
})
