import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { ApiError, apiFetch } from '@/api/client'
import type { Me, Role, Schemas, User } from '@/api/types'
import { roleAtLeast } from '@/models/roles'

export const useAuthStore = defineStore('auth', () => {
  const user = ref<User | null>(null)
  const setupRequired = ref(false)
  const loaded = ref(false)
  const role = computed<Role | null>(() => user.value?.role ?? null)

  function atLeast(min: Role): boolean {
    return roleAtLeast(role.value, min)
  }

  async function reload(): Promise<void> {
    try {
      const me = await apiFetch<Me>('GET', '/api/v1/me', undefined, { silent: true })
      user.value = me.user
      setupRequired.value = false
    } catch (e) {
      if (e instanceof ApiError && e.code === 'setup_required') {
        setupRequired.value = true
        user.value = null
      } else if (e instanceof ApiError && e.status === 401) {
        user.value = null
      } else {
        throw e
      }
    }
    loaded.value = true
  }

  async function ensureLoaded(): Promise<void> {
    if (!loaded.value) await reload()
  }

  async function login(username: string, password: string, totp?: string): Promise<'ok' | 'totp_required'> {
    const body = totp ? { username, password, totp } : { username, password }
    try {
      user.value = await apiFetch<User>('POST', '/api/v1/auth/login', body, { silent: true })
      loaded.value = true
      return 'ok'
    } catch (e) {
      if (e instanceof ApiError && e.code === 'totp_required') return 'totp_required'
      throw e
    }
  }

  async function setup(req: Schemas['SetupRequest']): Promise<void> {
    user.value = await apiFetch<User>('POST', '/api/v1/setup', req, { silent: true })
    setupRequired.value = false
    loaded.value = true
  }

  function clear(): void {
    user.value = null
    loaded.value = true
  }

  // logout ends the session on the hub. A 401 means it had already ended.
  // Any other failure keeps the user: the session is still valid, and the
  // caller says so instead of pretending the sign-out worked.
  async function logout(): Promise<void> {
    try {
      await apiFetch<void>('POST', '/api/v1/auth/logout', undefined, { silent: true })
    } catch (e) {
      if (!(e instanceof ApiError && e.status === 401)) throw e
    }
    clear()
  }

  function markSetupRequired(): void {
    setupRequired.value = true
    user.value = null
    loaded.value = true
  }

  function replaceUser(u: User): void {
    user.value = u
  }

  return { user, setupRequired, loaded, role, atLeast, reload, ensureLoaded, login, setup, logout, clear, markSetupRequired, replaceUser }
})
