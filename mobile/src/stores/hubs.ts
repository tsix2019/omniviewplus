import { create } from 'zustand';
import { persist } from 'zustand/middleware';

import type { Role } from '@/api/types';

import { loadFailureGuard, safeJSONStorage } from './persistSafety';
import { deleteTokens, loadTokens, saveTokens, type HubTokens } from './secureTokens';

export interface HubUser {
  id: number;
  username: string;
  role: Role;
}

export interface HubRecord {
  /** Local id (letters and digits). Used in query keys and the secure-store key. */
  id: string;
  /** Normalized base URL without a trailing slash. */
  baseUrl: string;
  name: string;
  /** The hub's own instance id; push payloads carry it as data.hub. */
  instanceId: string | null;
  version: string | null;
  user: HubUser;
  addedAt: number;
  /** True after the hub answered 401: the tokens are gone and the user must add it again. */
  signedOut: boolean;
}

export interface NewHub {
  baseUrl: string;
  name: string | null;
  instanceId: string | null;
  version: string | null;
  user: HubUser;
  tokens: HubTokens;
}

export interface HubsState {
  hubs: HubRecord[];
  activeHubId: string | null;
  /** Same baseUrl replaces the record (id and addedAt kept); the hub becomes active. */
  addHub(input: NewHub): Promise<HubRecord>;
  /**
   * Deletes the record and its tokens locally; picks another active hub. It does
   * not revoke the phone on the hub: screens use forgetHub (@/api/session).
   */
  removeHub(id: string): Promise<void>;
  /**
   * Marks the hub signed out, then deletes its tokens. With failedToken (the
   * token a 401 answered) nothing happens unless that is still the hub's
   * current token, so a late 401 for an earlier session cannot end a newer
   * one (preflight C1). Resolves to true when this call signed the hub out;
   * never rejects (a secure-storage failure still signs the hub out).
   */
  signOutHub(id: string, failedToken?: string): Promise<boolean>;
  /** Ignored for unknown ids. */
  setActiveHub(id: string): void;
  updateHub(id: string, patch: Partial<Pick<HubRecord, 'name' | 'instanceId' | 'version' | 'user'>>): void;
}

// Tokens live in secure storage; this is only a per-process cache. Every change
// to a hub's tokens bumps its epoch, so a secure-storage read that started
// before the change cannot put stale tokens back into the cache.
const tokenCache = new Map<string, HubTokens>();
const tokenEpochs = new Map<string, number>();

function setCachedTokens(hubId: string, tokens: HubTokens | null): number {
  if (tokens) tokenCache.set(hubId, tokens);
  else tokenCache.delete(hubId);
  const epoch = (tokenEpochs.get(hubId) ?? 0) + 1;
  tokenEpochs.set(hubId, epoch);
  return epoch;
}

async function dropTokens(hubId: string): Promise<void> {
  const epoch = setCachedTokens(hubId, null);
  await deleteTokens(hubId);
  // A read that overlapped the delete may have cached the old tokens again.
  if (tokenEpochs.get(hubId) === epoch) setCachedTokens(hubId, null);
}

function newId(): string {
  return `h${Date.now().toString(36)}${Math.floor(Math.random() * 0xffffff).toString(36)}`;
}

function hostOf(baseUrl: string): string {
  return baseUrl.replace(/^https?:\/\//, '').replace(/\/.*$/, '');
}

const ROLES: readonly Role[] = ['viewer', 'operator', 'admin'];

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function isNullableString(value: unknown): value is string | null {
  return value === null || typeof value === 'string';
}

function isHubRecord(value: unknown): value is HubRecord {
  if (!isObject(value) || !isObject(value.user)) return false;
  const { user } = value;
  return (
    typeof value.id === 'string' &&
    /^[A-Za-z0-9]+$/.test(value.id) &&
    typeof value.baseUrl === 'string' &&
    typeof value.name === 'string' &&
    isNullableString(value.instanceId) &&
    isNullableString(value.version) &&
    typeof user.id === 'number' &&
    typeof user.username === 'string' &&
    ROLES.includes(user.role as Role) &&
    typeof value.addedAt === 'number' &&
    typeof value.signedOut === 'boolean'
  );
}

/**
 * The persisted hub list, keeping only well-formed records (a damaged value
 * must not crash the app). Nothing stored keeps the current list.
 */
export function restoreHubs(
  persisted: unknown,
  current: Pick<HubsState, 'hubs' | 'activeHubId'>,
): Pick<HubsState, 'hubs' | 'activeHubId'> {
  if (persisted === undefined || persisted === null) return { hubs: current.hubs, activeHubId: current.activeHubId };
  const value = isObject(persisted) ? persisted : {};
  const hubs = Array.isArray(value.hubs) ? value.hubs.filter(isHubRecord) : [];
  const activeHubId = typeof value.activeHubId === 'string' ? value.activeHubId : null;
  return { hubs, activeHubId };
}

function isSignedIn(hubs: readonly HubRecord[], id: string): boolean {
  return hubs.some((h) => h.id === id && !h.signedOut);
}

export const useHubs = create<HubsState>()(
  persist(
    (set, get) => ({
      hubs: [],
      activeHubId: null,

      async addHub(input) {
        const existing = get().hubs.find((h) => h.baseUrl === input.baseUrl);
        const record: HubRecord = {
          id: existing?.id ?? newId(),
          baseUrl: input.baseUrl,
          name: input.name ?? hostOf(input.baseUrl),
          instanceId: input.instanceId,
          version: input.version,
          user: input.user,
          addedAt: existing?.addedAt ?? Date.now(),
          signedOut: false,
        };
        // The new tokens count as current from here on, so a 401 for the old
        // token that arrives while they are being saved is ignored (C1).
        const epoch = setCachedTokens(record.id, input.tokens);
        try {
          await saveTokens(record.id, input.tokens);
        } catch (error) {
          // Secure storage decides what is current; read it again next time.
          if (tokenEpochs.get(record.id) === epoch) setCachedTokens(record.id, null);
          throw error;
        }
        set((state) => ({
          hubs: state.hubs.some((h) => h.id === record.id)
            ? state.hubs.map((h) => (h.id === record.id ? record : h))
            : [...state.hubs, record],
          activeHubId: record.id,
        }));
        return record;
      },

      async removeHub(id) {
        set((state) => {
          const hubs = state.hubs.filter((h) => h.id !== id);
          const next = hubs.find((h) => !h.signedOut) ?? hubs[0] ?? null;
          return { hubs, activeHubId: state.activeHubId === id ? (next?.id ?? null) : state.activeHubId };
        });
        await dropTokens(id);
      },

      async signOutHub(id, failedToken) {
        if (!isSignedIn(get().hubs, id)) return false;
        if (failedToken !== undefined) {
          // The cache first, without awaiting, so the flag flips at once.
          let current = tokenCache.get(id) ?? null;
          if (!current) {
            try {
              current = await getHubTokens(id);
            } catch {
              // Unreadable: a newer session would be in the cache, so this
              // 401 is for the current one.
            }
          }
          // No stored tokens at all: nothing newer to protect, so sign out.
          if (current && current.token !== failedToken) return false;
          if (!isSignedIn(get().hubs, id)) return false;
        }
        set((state) => ({ hubs: state.hubs.map((h) => (h.id === id ? { ...h, signedOut: true } : h)) }));
        try {
          await dropTokens(id);
        } catch {
          // The record is signed out either way; addHub overwrites the entry.
        }
        return true;
      },

      setActiveHub(id) {
        if (get().hubs.some((h) => h.id === id)) set({ activeHubId: id });
      },

      updateHub(id, patch) {
        set((state) => ({ hubs: state.hubs.map((h) => (h.id === id ? { ...h, ...patch } : h)) }));
      },
    }),
    {
      name: 'ovp.hubs.v1',
      version: 1,
      storage: safeJSONStorage<Pick<HubsState, 'hubs' | 'activeHubId'>>(),
      partialize: (state) => ({ hubs: state.hubs, activeHubId: state.activeHubId }),
      merge: (persisted, current) => ({ ...current, ...restoreHubs(persisted, current) }),
      onRehydrateStorage: loadFailureGuard<HubsState>('ovp.hubs.v1'),
    },
  ),
);

export function selectActiveHub(state: Pick<HubsState, 'hubs' | 'activeHubId'>): HubRecord | null {
  return state.hubs.find((h) => h.id === state.activeHubId) ?? null;
}

export function useActiveHub(): HubRecord | null {
  return useHubs(selectActiveHub);
}

/** Memory cache first, then secure storage. */
export async function getHubTokens(hubId: string): Promise<HubTokens | null> {
  const cached = tokenCache.get(hubId);
  if (cached) return cached;
  const epoch = tokenEpochs.get(hubId) ?? 0;
  const loaded = await loadTokens(hubId);
  // The tokens changed while reading: the cache has the newer answer.
  if ((tokenEpochs.get(hubId) ?? 0) !== epoch) return tokenCache.get(hubId) ?? null;
  if (loaded) tokenCache.set(hubId, loaded);
  return loaded;
}

/** The ovp_mob_ token of a hub. */
export async function getHubToken(hubId: string): Promise<string | null> {
  return (await getHubTokens(hubId))?.token ?? null;
}

/**
 * The token to send for a hub. A signed-in record without tokens (secure
 * storage lost or not restored with the rest of the app data, review I1)
 * can never get a 401 for a token it sent, so it is signed out here instead.
 */
export async function getSessionToken(hubId: string): Promise<string | null> {
  const token = await getHubToken(hubId);
  if (token === null && isSignedIn(useHubs.getState().hubs, hubId)) {
    await useHubs.getState().signOutHub(hubId);
  }
  return token;
}

export function __resetHubsForTests(): void {
  tokenCache.clear();
  tokenEpochs.clear();
  useHubs.setState({ hubs: [], activeHubId: null });
}
