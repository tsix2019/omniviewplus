import type { RouteLocationRaw } from 'vue-router'
import type { Role, User } from '@/api/types'
import { roleAtLeast } from './roles'

export interface GuardTarget {
  name?: string | symbol | null
  fullPath: string
  meta: { public?: boolean; minRole?: Role }
}

export interface GuardState {
  setupRequired: boolean
  user: Pick<User, 'role' | 'must_change_password'> | null
}

export type GuardReason = 'setup' | 'login' | 'password' | 'forbidden' | 'home'
export type GuardResult = true | { to: RouteLocationRaw; reason: GuardReason }

export function redirectQuery(fullPath: string): Record<string, string> {
  return fullPath === '/' ? {} : { redirect: fullPath }
}

// safeRedirect only follows local paths, so ?redirect= cannot leave the hub.
export function safeRedirect(value: unknown): string {
  if (typeof value !== 'string') return '/'
  if (!value.startsWith('/') || value.startsWith('//') || value.startsWith('/\\')) return '/'
  return value
}

export function decideRoute(to: GuardTarget, s: GuardState): GuardResult {
  if (s.setupRequired) return to.name === 'setup' ? true : { to: { name: 'setup' }, reason: 'setup' }
  if (to.name === 'setup') return { to: { name: s.user ? 'overview' : 'login' }, reason: 'home' }
  if (to.meta.public) return s.user ? { to: { name: 'overview' }, reason: 'home' } : true
  if (!s.user) return { to: { name: 'login', query: redirectQuery(to.fullPath) }, reason: 'login' }
  if (s.user.must_change_password && to.name !== 'account') {
    return { to: { name: 'account', query: { force: '1' } }, reason: 'password' }
  }
  if (to.meta.minRole && !roleAtLeast(s.user.role, to.meta.minRole)) return { to: { name: 'overview' }, reason: 'forbidden' }
  return true
}

// routeForError maps errors that any API call may return to a navigation.
export function routeForError(err: { status: number; code: string }, current: GuardTarget): RouteLocationRaw | null {
  if (err.code === 'setup_required') return current.name === 'setup' ? null : { name: 'setup' }
  if (err.code === 'password_change_required') return current.name === 'account' ? null : { name: 'account', query: { force: '1' } }
  if (err.status === 401 && !current.meta.public) return { name: 'login', query: redirectQuery(current.fullPath) }
  return null
}
