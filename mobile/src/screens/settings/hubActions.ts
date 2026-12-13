import { forgetHub, type RevokeResult } from '@/api/session';
import { useLock } from '@/security/lockStore';
import type { HubRecord } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';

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
 * True while the app lock is on and this run is not unlocked. A system dialog
 * stays above the lock overlay, so a confirmation left open when the app
 * locked must not act (P4-h).
 */
export function appLocked(): boolean {
  return usePrefs.getState().biometricLock && useLock.getState().phase !== 'unlocked';
}
