import { forgetHub, type RevokeResult } from '@/api/session';
import { isAppObscured } from '@/security/lockState';
import type { HubRecord } from '@/stores/hubs';

/**
 * Removes a hub from this phone through forgetHub (p4-02 C2): the phone first
 * revokes itself on the hub (best effort, 5 s), then the record and tokens go
 * whatever the answer. A 'failed' outcome (error may be null) means the hub
 * still accepts this phone: the caller must tell the user to revoke it in the
 * web panel.
 */
export function removeHubEverywhere(hub: Pick<HubRecord, 'id'>): Promise<RevokeResult> {
  return forgetHub(hub.id);
}

/**
 * True while the lock screen or the privacy cover is up. A system dialog
 * stays above the lock overlay, so a confirmation left open when the app
 * locked must not act (P4-h). "Lock on" means the preference or its
 * secure-storage mirror (P4-q), so damaged preferences do not let it through
 * (Task 14 re-review I-A).
 */
export function appLocked(): boolean {
  return isAppObscured();
}
