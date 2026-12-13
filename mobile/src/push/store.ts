import { create } from 'zustand';
import { persist } from 'zustand/middleware';

import { loadFailureGuard, safeJSONStorage } from '@/stores/persistSafety';

export interface HubPushState {
  /** The hub holds this phone's push token. */
  registered: boolean;
  /** The hub has an enabled "app" channel, i.e. a push relay (MobilePushStatus.push_available). */
  pushAvailable: boolean;
  /** Language-pack key of the last failure; null after a successful answer. */
  error: string | null;
  at: number;
}

/**
 * What each hub answered to the last push registration, by local hub id. The
 * preferences live in usePrefs. Never holds a push token: the native token is
 * read from the system each time it is needed.
 */
export interface PushStatusState {
  hubs: Record<string, HubPushState>;
  setHubState(hubId: string, state: HubPushState): void;
  forgetHub(hubId: string): void;
}

type StoredPushStatus = Pick<PushStatusState, 'hubs'>;

const NAME = 'ovp.pushStatus.v1';

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

function restoreHubState(value: unknown): HubPushState | null {
  if (!isRecord(value)) return null;
  const { registered, pushAvailable, error, at } = value;
  if (typeof registered !== 'boolean' || typeof pushAvailable !== 'boolean') return null;
  if (error !== null && typeof error !== 'string') return null;
  if (typeof at !== 'number' || !Number.isFinite(at)) return null;
  return { registered, pushAvailable, error, at };
}

/** The persisted answers; damaged entries are dropped and unknown fields never kept. */
export function restorePushStatus(persisted: unknown): StoredPushStatus {
  const hubs: Record<string, HubPushState> = {};
  const stored = isRecord(persisted) ? persisted.hubs : undefined;
  if (isRecord(stored) && !Array.isArray(stored)) {
    for (const [id, value] of Object.entries(stored)) {
      const state = restoreHubState(value);
      if (state) hubs[id] = state;
    }
  }
  return { hubs };
}

export const usePushStatus = create<PushStatusState>()(
  persist(
    (set) => ({
      hubs: {},
      setHubState: (hubId, state) => set((s) => ({ hubs: { ...s.hubs, [hubId]: state } })),
      forgetHub: (hubId) =>
        set((s) => {
          const hubs = { ...s.hubs };
          delete hubs[hubId];
          return { hubs };
        }),
    }),
    {
      name: NAME,
      version: 1,
      storage: safeJSONStorage<StoredPushStatus>(),
      partialize: (s) => ({ hubs: s.hubs }),
      merge: (persisted, current) => ({ ...current, ...restorePushStatus(persisted) }),
      onRehydrateStorage: loadFailureGuard<PushStatusState>(NAME),
    },
  ),
);
