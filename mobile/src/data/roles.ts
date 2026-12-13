import type { Role } from '@/api/types';
import { useActiveHub } from '@/stores/hubs';

// The role is only used to hide actions; the hub still decides (p4-03 A1:
// the app talks to v0.6.0+ hubs only, so there is no capability probing).
// The role itself is kept current by refreshHubUser / useHubUserSync in
// @/api/session.

const RANK: Record<Role, number> = { viewer: 0, operator: 1, admin: 2 };

export function hasRole(role: Role, minimum: Role): boolean {
  return RANK[role] >= RANK[minimum];
}

/**
 * Acknowledging needs operator or above (POST /api/v1/alerts/{id}/ack).
 * A read-only session (Me.read_only) never acknowledges (preflight B6).
 */
export function canAck(role: Role, readOnly = false): boolean {
  return !readOnly && hasRole(role, 'operator');
}

/** The status-page entry is for operators and admins. */
export function canUseStatusPages(role: Role): boolean {
  return hasRole(role, 'operator');
}

/** True when the active, signed-in hub's user may open the status pages. */
export function useStatusPagesAvailable(): boolean {
  const hub = useActiveHub();
  return !!hub && !hub.signedOut && canUseStatusPages(hub.user.role);
}
