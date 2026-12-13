import { useEffect, useMemo } from 'react';
import { AppState } from 'react-native';

import { getHubToken, useActiveHub, useHubs, type HubRecord, type HubUser, type NewHub } from '@/stores/hubs';

import { createApiClient, type ApiClient, type RequestOptions } from './client';
import { ApiError, isApiError } from './errors';
import { mobileSignOut } from './mobileAuth';
import { queryClient } from './query';
import type { Me, Role } from './types';

type HubRef = Pick<HubRecord, 'id' | 'baseUrl'>;

const clients = new Map<string, { baseUrl: string; client: ApiClient }>();

// Calls onForbidden when the hub refuses a request with 403 forbidden: the
// stored role is probably out of date (preflight B5).
function withForbiddenHook(client: ApiClient, onForbidden: () => void): ApiClient {
  async function request<T>(method: string, path: string, options?: RequestOptions): Promise<T> {
    try {
      return await client.request<T>(method, path, options);
    } catch (error) {
      if (isApiError(error) && error.status === 403 && error.code === 'forbidden') onForbidden();
      throw error;
    }
  }
  return {
    baseUrl: client.baseUrl,
    url: client.url,
    request,
    get: (path, options) => request('GET', path, options),
    post: (path, body, options) => request('POST', path, { ...options, body }),
    put: (path, body, options) => request('PUT', path, { ...options, body }),
    patch: (path, body, options) => request('PATCH', path, { ...options, body }),
    delete: (path, options) => request('DELETE', path, options),
  };
}

/**
 * The API client of a hub: bearer token attached; a 401 signs the hub out
 * unless the token it answered is no longer the hub's token (preflight C1);
 * a 403 forbidden refreshes the stored role.
 */
export function apiForHub(hub: HubRef): ApiClient {
  const cached = clients.get(hub.id);
  if (cached && cached.baseUrl === hub.baseUrl) return cached.client;
  const target = { id: hub.id, baseUrl: hub.baseUrl };
  const client = withForbiddenHook(
    createApiClient({
      baseUrl: hub.baseUrl,
      getToken: () => getHubToken(hub.id),
      onUnauthorized: (sentToken) => {
        void useHubs.getState().signOutHub(hub.id, sentToken);
      },
    }),
    () => {
      void refreshHubUser(target);
    },
  );
  clients.set(hub.id, { baseUrl: hub.baseUrl, client });
  return client;
}

/** A client without a token, for pairing and login against a hub that is not added yet. */
export function publicApi(baseUrl: string): ApiClient {
  return createApiClient({ baseUrl });
}

/** The client of the active hub; null when there is none or it is signed out. */
export function useApi(): ApiClient | null {
  const hub = useActiveHub();
  return useMemo(() => (hub && !hub.signedOut ? apiForHub(hub) : null), [hub]);
}

// When a hub goes away (removed or signed out) forget its client and cached data.
useHubs.subscribe((state, previous) => {
  for (const old of previous.hubs) {
    const now = state.hubs.find((h) => h.id === old.id);
    if (!now || (now.signedOut && !old.signedOut)) {
      clients.delete(old.id);
      queryClient.removeQueries({ queryKey: ['hub', old.id] });
    }
  }
});

// ---------------------------------------------------------------------------
// Ending a session on the hub (preflight C2; p4-03 preflight C2)

/**
 * - `revoked`: the hub removed this phone, or had already (401).
 * - `no_session`: this phone holds no token for the hub; nothing to revoke.
 * - `failed`: the hub could not be told (offline, timeout, 5xx, 403 …). The
 *   phone's tokens stay valid on the hub until someone revokes the phone in the
 *   web panel, so the screen must tell the user to do that.
 */
export type RevokeOutcome = 'revoked' | 'no_session' | 'failed';

export interface RevokeResult {
  outcome: RevokeOutcome;
  /** Set when outcome is 'failed'. */
  error: ApiError | null;
}

const REVOKE_TIMEOUT_MS = 5000;

async function revokeSession(baseUrl: string, token: string | null): Promise<RevokeResult> {
  if (!token) return { outcome: 'no_session', error: null };
  // Pinned to this token: the store may hold a newer one by the time this runs.
  const client = createApiClient({ baseUrl, getToken: () => token, timeoutMs: REVOKE_TIMEOUT_MS });
  try {
    await mobileSignOut(client);
    return { outcome: 'revoked', error: null };
  } catch (error) {
    if (isApiError(error) && error.kind === 'http' && error.status === 401) return { outcome: 'revoked', error: null };
    const apiError = isApiError(error) ? error : new ApiError({ kind: 'network', message: String(error) });
    return { outcome: 'failed', error: apiError };
  }
}

/**
 * Removes a hub from this phone. It first revokes the phone on the hub (best
 * effort, 5 s), then deletes the record and tokens whatever the answer. The
 * settings screen must use this instead of useHubs.removeHub and must show the
 * user a 'failed' outcome.
 */
export async function forgetHub(id: string): Promise<RevokeResult> {
  const hub = useHubs.getState().hubs.find((h) => h.id === id);
  if (!hub) return { outcome: 'no_session', error: null };
  const result = await revokeSession(hub.baseUrl, hub.signedOut ? null : await getHubToken(id));
  await useHubs.getState().removeHub(id);
  return result;
}

/**
 * Saves a new session (useHubs.addHub). When it replaces a signed-in session
 * of the same address, the previous session is then revoked on the hub (best
 * effort) so it does not stay behind as an extra phone. The add flow must use
 * this instead of useHubs.addHub and must show the user a 'failed' outcome.
 *
 * The new session is saved first: from then on a 401 for the old token is
 * ignored (C1), so revoking it cannot sign the new session out, and a failed
 * save leaves the old session working.
 */
export async function addHubSession(input: NewHub): Promise<{ hub: HubRecord; revoke: RevokeResult }> {
  const existing = useHubs.getState().hubs.find((h) => h.baseUrl === input.baseUrl);
  const oldToken = existing && !existing.signedOut ? await getHubToken(existing.id) : null;
  const hub = await useHubs.getState().addHub(input);
  const revoke = await revokeSession(hub.baseUrl, oldToken === input.tokens.token ? null : oldToken);
  return { hub, revoke };
}

// ---------------------------------------------------------------------------
// Keeping the stored user and role current (preflight B5)

const ROLES: readonly Role[] = ['viewer', 'operator', 'admin'];

function parseUser(body: unknown): HubUser | null {
  const user = (body as Partial<Me> | null)?.user;
  if (typeof user !== 'object' || user === null) return null;
  const { id, username, role } = user as { id?: unknown; username?: unknown; role?: unknown };
  if (typeof id !== 'number' || typeof username !== 'string' || !ROLES.includes(role as Role)) return null;
  return { id, username, role: role as Role };
}

async function fetchHubUser(hub: HubRef): Promise<HubUser | null> {
  let user: HubUser | null;
  try {
    user = parseUser(await apiForHub(hub).get<unknown>('/api/v1/me'));
  } catch {
    // Offline, signed out (the client handled the 401) or refused: keep what we have.
    return null;
  }
  const current = useHubs.getState().hubs.find((h) => h.id === hub.id);
  // A token belongs to one user; another id means the record now holds a
  // different session than the one asked.
  if (!user || !current || current.signedOut || current.user.id !== user.id) return null;
  if (current.user.username !== user.username || current.user.role !== user.role) {
    useHubs.getState().updateHub(hub.id, { user });
  }
  return user;
}

const userRefreshes = new Map<string, Promise<HubUser | null>>();

/**
 * Reads GET /api/v1/me and stores the user's current name and role. Screens
 * use the role only to hide actions; the hub still decides. Resolves to null
 * when the hub could not be asked; never rejects.
 */
export function refreshHubUser(hub: HubRef): Promise<HubUser | null> {
  const running = userRefreshes.get(hub.id);
  if (running) return running;
  const task = fetchHubUser(hub).finally(() => userRefreshes.delete(hub.id));
  userRefreshes.set(hub.id, task);
  return task;
}

/**
 * Refreshes the active hub's user on start, when the active hub changes and
 * when the app returns from the background. Mount once, in the root layout.
 */
export function useHubUserSync(): void {
  const hub = useActiveHub();
  const hubId = hub && !hub.signedOut ? hub.id : null;
  const baseUrl = hub?.baseUrl ?? null;

  useEffect(() => {
    if (!hubId || !baseUrl) return;
    const target = { id: hubId, baseUrl };
    void refreshHubUser(target);
    let wasInBackground = false;
    const subscription = AppState.addEventListener('change', (next) => {
      if (next === 'background') wasInBackground = true;
      else if (next === 'active' && wasInBackground) {
        wasInBackground = false;
        void refreshHubUser(target);
      }
    });
    return () => subscription.remove();
  }, [hubId, baseUrl]);
}
