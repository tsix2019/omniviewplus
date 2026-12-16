import { createPinia, setActivePinia } from 'pinia'
import { describe, expect, it } from 'vitest'
import type { Role, User } from '@/api/types'
import type { Device } from '@/models/capabilities'
import { useAuthStore } from '@/stores/auth'
import { DEEP_TAB_COMPONENTS } from './tabs'

function device(caps: string[]): Device {
  return { id: 5, capabilities: caps, unsupported: [], agent_version: '0.5.0' } as unknown as Device
}

function user(role: Role): User {
  return { id: 1, username: 'u', role, locale: '', totp_enabled: false, must_change_password: false, disabled: false, created_at: 1 } as User
}

describe('the clients tab entry', () => {
  it('is listed only for operators on devices that report client data', () => {
    setActivePinia(createPinia())
    const visible = DEEP_TAB_COMPONENTS.find((entry) => entry.key === 'clients')?.visible
    expect(visible).toBeTypeOf('function')
    const auth = useAuthStore()
    auth.replaceUser(user('viewer'))
    expect(visible!([], device(['snapshot.clients']))).toBe(false)
    auth.replaceUser(user('operator'))
    expect(visible!([], device(['snapshot.clients']))).toBe(true)
    expect(visible!([], device(['snapshot.services']))).toBe(false)
    auth.replaceUser(user('admin'))
    expect(visible!([], device(['snapshot.clients']))).toBe(true)
  })
})
