import { createPinia, setActivePinia } from 'pinia'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { apiFetch } from '@/api/client'
import type { Rule, Silence } from '@/api/types'
import { useSettingsStore } from './settings'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
const api = vi.mocked(apiFetch)

const rule: Rule = {
  id: 1, name: 'cpu', scope_type: 'global', scope_value: '', kind: 'metric', metric: 'cpu.usage', label: '', op: '>', threshold: 90,
  recover_threshold: null, duration_sec: 300, direction_both: false, severity: 'warning', repeat_sec: 1800, channel_ids: [], enabled: true, created_at: 1,
  escalate_after_sec: 0, escalate_channel_ids: [],
}
const { id: _id, created_at: _c, ...input } = rule

beforeEach(() => {
  setActivePinia(createPinia())
  api.mockReset()
})

describe('settings store', () => {
  it('creates and updates rules in place', async () => {
    const s = useSettingsStore()
    api.mockResolvedValueOnce(rule)
    await s.saveRule(input)
    expect(api).toHaveBeenLastCalledWith('POST', '/api/v1/rules', input)
    api.mockResolvedValueOnce({ ...rule, threshold: 95 })
    await s.saveRule({ ...input, threshold: 95 }, 1)
    expect(api).toHaveBeenLastCalledWith('PUT', '/api/v1/rules/1', { ...input, threshold: 95 })
    expect(s.rules).toEqual([{ ...rule, threshold: 95 }])
    api.mockResolvedValueOnce(undefined)
    await s.deleteRule(1)
    expect(api).toHaveBeenLastCalledWith('DELETE', '/api/v1/rules/1')
    expect(s.rules).toEqual([])
  })

  it('calls the device, token and channel endpoints', async () => {
    const s = useSettingsStore()
    api.mockResolvedValue({})
    await s.createDevice({ name: 'nas' })
    expect(api).toHaveBeenLastCalledWith('POST', '/api/v1/devices', { name: 'nas' })
    await s.rotateDeviceToken(3)
    expect(api).toHaveBeenLastCalledWith('POST', '/api/v1/devices/3/rotate-token')
    await s.patchDevice(3, { group: 'home' })
    expect(api).toHaveBeenLastCalledWith('PATCH', '/api/v1/devices/3', { group: 'home' })
    await s.testChannel(4)
    expect(api).toHaveBeenLastCalledWith('POST', '/api/v1/channels/4/test')
  })

  it('pages the audit log until next_cursor is null', async () => {
    const s = useSettingsStore()
    const entry = (id: number) => ({ id, at: id, user_id: 1, username: 'admin', ip: '::1', action: 'login', target: '', detail: {} })
    api.mockResolvedValueOnce({ items: [entry(2)], next_cursor: 'x' }).mockResolvedValueOnce({ items: [entry(1)], next_cursor: null })
    await s.loadAudit()
    await s.loadAudit(true)
    expect(api).toHaveBeenLastCalledWith('GET', '/api/v1/audit?limit=50&cursor=x')
    expect(s.audit.map((e) => e.id)).toEqual([2, 1])
    expect(s.auditCursor).toBe('')
  })

  it('gives a device deletion time to remove a year of samples', async () => {
    const s = useSettingsStore()
    api.mockResolvedValueOnce(undefined)
    await s.deleteDevice(4)
    expect(api).toHaveBeenLastCalledWith('DELETE', '/api/v1/devices/4', undefined, { timeoutMs: 300_000 })
  })

  it('keeps lists of tokens, users and backups in sync', async () => {
    const s = useSettingsStore()
    api.mockResolvedValueOnce({ enroll_token: { id: 5, name: 'a', group: '', expires_at: null, max_uses: 0, uses: 0, created_at: 1 }, token: 't', install: { sh: '', ps1: '' } })
    await s.createEnrollToken({ name: 'a' })
    expect(s.enrollTokens.map((e) => e.id)).toEqual([5])
    api.mockResolvedValueOnce({ name: 'ovp-20270115-030000.db', size: 1, created_at: 2 })
    await s.createBackup()
    // VACUUM INTO on a large database can run for minutes.
    expect(api).toHaveBeenLastCalledWith('POST', '/api/v1/system/backups', undefined, { timeoutMs: 600_000 })
    expect(s.backups).toHaveLength(1)
    api.mockResolvedValueOnce({ id: 2, username: 'bob', role: 'viewer', locale: '', totp_enabled: false, must_change_password: true, disabled: false, created_at: 1 })
    await s.createUser({ username: 'bob', password: 'long-enough-pw', role: 'viewer' })
    api.mockResolvedValueOnce({ id: 2, username: 'bob', role: 'operator', locale: '', totp_enabled: false, must_change_password: true, disabled: false, created_at: 1 })
    await s.patchUser(2, { role: 'operator' })
    expect(s.users[0]!.role).toBe('operator')
  })

  describe('silences', () => {
    const silence = (id: number): Silence => ({
      id, scope_type: 'global', scope_value: '', starts_at: 1, ends_at: 9e12, reason: '', created_by: 'a', created_at: 1,
      recur: '', weekdays: 0, start_minute: 0, duration_min: 0, tz: 'UTC', active: true,
    })

    function deferred<T>() {
      let resolve!: (v: T) => void
      let reject!: (e: unknown) => void
      const promise = new Promise<T>((res, rej) => {
        resolve = res
        reject = rej
      })
      return { promise, resolve, reject }
    }

    it('reports loading and failure', async () => {
      const s = useSettingsStore()
      const get = deferred<unknown>()
      api.mockReturnValueOnce(get.promise as never)
      const load = s.loadSilences()
      expect(s.silencesLoading).toBe(true)
      get.reject(new Error('down'))
      await expect(load).rejects.toThrow('down')
      expect(s.silencesLoading).toBe(false)
      expect(s.silencesFailed).toBe(true)
      api.mockResolvedValueOnce({ items: [silence(1)], next_cursor: null })
      await s.loadSilences()
      expect(s.silencesFailed).toBe(false)
      expect(s.silences.map((x) => x.id)).toEqual([1])
    })

    it('drops a list that was in flight when a silence was created', async () => {
      const s = useSettingsStore()
      const get = deferred<unknown>()
      api.mockReturnValueOnce(get.promise as never)
      const load = s.loadSilences()
      api.mockResolvedValueOnce(silence(2))
      await s.createSilence({ scope_type: 'global', scope_value: '', starts_at: 0, ends_at: 9e12, reason: '', recur: '', weekdays: 0, start_minute: 0, duration_min: 0, tz: 'UTC' })
      expect(s.silencesLoading).toBe(false)
      get.resolve({ items: [silence(1)], next_cursor: null })
      await load
      expect(s.silences.map((x) => x.id)).toEqual([2])
      expect(s.silencesLoading).toBe(false)
    })

    it('does not report the failure of a load that a change made stale', async () => {
      const s = useSettingsStore()
      const get = deferred<unknown>()
      api.mockReturnValueOnce(get.promise as never)
      const load = s.loadSilences()
      api.mockResolvedValueOnce(silence(2))
      await s.createSilence({ scope_type: 'global', scope_value: '', starts_at: 0, ends_at: 9e12, reason: '', recur: '', weekdays: 0, start_minute: 0, duration_min: 0, tz: 'UTC' })
      get.reject(new Error('down'))
      await expect(load).resolves.toBeUndefined()
      expect(s.silencesFailed).toBe(false)
      expect(s.silences.map((x) => x.id)).toEqual([2])
    })

    it('drops a list that was in flight when a silence was deleted', async () => {
      const s = useSettingsStore()
      api.mockResolvedValueOnce({ items: [silence(1), silence(2)], next_cursor: null })
      await s.loadSilences()
      const get = deferred<unknown>()
      api.mockReturnValueOnce(get.promise as never)
      const load = s.loadSilences()
      api.mockResolvedValueOnce(undefined)
      await s.deleteSilence(1)
      get.resolve({ items: [silence(1), silence(2)], next_cursor: null })
      await load
      expect(s.silences.map((x) => x.id)).toEqual([2])
    })
  })
})
