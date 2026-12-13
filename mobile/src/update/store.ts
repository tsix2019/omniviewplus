import { create } from 'zustand';
import { persist } from 'zustand/middleware';

import { loadFailureGuard, safeJSONStorage } from '@/stores/persistSafety';

import { parseHttpUrl } from './hosts';
import { valid } from './semver';

export const AUTO_CHECK_INTERVAL_MS = 24 * 60 * 60 * 1000;

/** Result of the last successful check; the preferences live in usePrefs. */
export interface UpdateStatusState {
  /** Epoch milliseconds of the last successful check; 0 when there was none. */
  lastCheckAt: number;
  /** The newest published version the last check saw. */
  latestVersion: string | null;
  recordCheck(at: number, latestVersion: string | null): void;
}

type StoredStatus = Pick<UpdateStatusState, 'lastCheckAt' | 'latestVersion'>;

const INITIAL: StoredStatus = { lastCheckAt: 0, latestVersion: null };

/** The persisted status; a damaged field keeps the current value. */
export function restoreUpdateStatus(persisted: unknown, current: StoredStatus): StoredStatus {
  const value = (typeof persisted === 'object' && persisted !== null ? persisted : {}) as Record<string, unknown>;
  const { lastCheckAt, latestVersion } = value;
  return {
    lastCheckAt:
      typeof lastCheckAt === 'number' && Number.isFinite(lastCheckAt) && lastCheckAt >= 0
        ? lastCheckAt
        : current.lastCheckAt,
    latestVersion:
      latestVersion === null || (typeof latestVersion === 'string' && valid(latestVersion) && !/^v/i.test(latestVersion))
        ? (latestVersion as string | null)
        : current.latestVersion,
  };
}

const NAME = 'ovp.update.v1';

export const useUpdateStatus = create<UpdateStatusState>()(
  persist(
    (set) => ({
      ...INITIAL,
      recordCheck: (lastCheckAt, latestVersion) => set({ lastCheckAt, latestVersion }),
    }),
    {
      name: NAME,
      version: 1,
      storage: safeJSONStorage<StoredStatus>(),
      partialize: (s) => ({ lastCheckAt: s.lastCheckAt, latestVersion: s.latestVersion }),
      merge: (persisted, current) => ({ ...current, ...restoreUpdateStatus(persisted, current) }),
      onRehydrateStorage: loadFailureGuard<UpdateStatusState>(NAME),
    },
  ),
);

export function __resetUpdateStatusForTests(): void {
  useUpdateStatus.setState({ ...INITIAL });
}

/**
 * A download mirror prefix: empty, or an absolute http(s) URL with a host and
 * no user information, query or fragment (preflight B8: no credentials in a
 * value that is stored in plain text and shown on screen).
 */
export function isValidMirror(value: string): boolean {
  const v = value.trim();
  if (v === '') return true;
  const url = parseHttpUrl(v);
  return url !== null && !url.rest.includes('?') && !url.rest.includes('#');
}

/**
 * Whether the launch-time check should run: switched on, and never checked,
 * checked at least AUTO_CHECK_INTERVAL_MS ago, or "checked in the future"
 * (the clock was moved back), so a wrong clock cannot stop the checks.
 */
export function autoCheckDue(autoCheck: boolean, lastCheckAt: number, now: number): boolean {
  if (!autoCheck) return false;
  return lastCheckAt <= 0 || now < lastCheckAt || now - lastCheckAt >= AUTO_CHECK_INTERVAL_MS;
}
