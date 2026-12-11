import type { Role } from '@/api/types'

export const ROLES: readonly Role[] = ['viewer', 'operator', 'admin']

const ORDER: Record<Role, number> = { viewer: 0, operator: 1, admin: 2 }

// roleAtLeast reports whether role is min or higher; signed out is never enough.
export function roleAtLeast(role: Role | null | undefined, min: Role): boolean {
  return role !== null && role !== undefined && ORDER[role] >= ORDER[min]
}
