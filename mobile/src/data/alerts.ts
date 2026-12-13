import {
  hashKey,
  useInfiniteQuery,
  useMutation,
  useQueryClient,
  type InfiniteData,
  type QueryClient,
} from '@tanstack/react-query';
import { useCallback } from 'react';

import { hubQueryKey } from '@/api/query';
import { apiForHub } from '@/api/session';
import type { StreamEvent, StreamState } from '@/api/stream';
import type { Alert, AlertList } from '@/api/types';
import { useActiveHub, useHubs } from '@/stores/hubs';

import {
  ackedCopy,
  findAlert,
  isAlertGone,
  mergeResolvedIntoHistory,
  patchAckAnswer,
  patchListedAlert,
  revertAck,
  unackedCopy,
  withAck,
  withPatchedAlert,
} from './alertsModel';
import { ackAlert, fetchAlert, fetchAlerts, nextCursor } from './fetchers';
import { keys } from './keys';
import { applyFiringEvent, parseAlert } from './live';
import { invalidateLive, mergeLive } from './liveCache';
import { cacheMetaFor, cacheOwner, currentOwner, stampOwner } from './owner';
import { useActiveHubId, useHubQuery } from './useHubQuery';
import { useLiveTopics } from './useLiveTopics';

export const ALERT_TOPICS: readonly string[] = ['alerts'];

/** The largest page the hub serves (components.parameters.Limit). More firing alerts show a note (preflight A13). */
export const FIRING_LIMIT = 200;
export const HISTORY_PAGE = 50;

type History = InfiniteData<AlertList, string | null>;

export function useFiringAlerts() {
  return useHubQuery(keys.alertsFiring(), (api) => fetchAlerts(api, { state: 'firing', limit: FIRING_LIMIT }));
}

/**
 * Resolved alerts, newest first, HISTORY_PAGE at a time. Like useHubQuery,
 * the query's meta names the hub user the pages were fetched for, stamped when
 * a page arrives, so the history is cached on disk and patched live only for
 * that user (./owner.ts).
 */
export function useAlertHistory(enabled: boolean) {
  const hub = useActiveHub();
  const usable = hub && !hub.signedOut ? hub : null;
  const queryKey = hubQueryKey(usable?.id ?? 'none', ...keys.alertsHistory());
  return useInfiniteQuery<AlertList, Error, History, readonly unknown[], string | null>({
    queryKey,
    queryFn: async ({ pageParam, queryKey: key }) => {
      if (!usable) throw new Error('no usable hub');
      const owner = cacheOwner(usable);
      const page = await fetchAlerts(apiForHub(usable), { state: 'resolved', limit: HISTORY_PAGE, cursor: pageParam });
      const still = currentOwner(useHubs.getState().hubs, usable.id) === owner;
      stampOwner(hashKey(key), usable.id, still ? owner : null);
      return page;
    },
    meta: usable ? cacheMetaFor(hashKey(queryKey), usable.id) : undefined,
    initialPageParam: null,
    getNextPageParam: (last) => nextCursor(last.next_cursor),
    enabled: enabled && usable !== null,
  });
}

function cachedAlert(client: QueryClient, hubId: string, id: number): Alert | null {
  const firing = client.getQueryData<AlertList>(hubQueryKey(hubId, ...keys.alertsFiring()));
  const history = client.getQueryData<History>(hubQueryKey(hubId, ...keys.alertsHistory()));
  return findAlert([firing, ...(history?.pages ?? [])], id);
}

/**
 * One alert, firing or resolved, from GET /api/v1/alerts/{id} (P4-f). A copy
 * from a cached list is shown while it loads. 404 not_found: it does not exist.
 */
export function useAlert(id: number | null) {
  const client = useQueryClient();
  const hubId = useActiveHubId();
  return useHubQuery(keys.alert(id ?? 0), (api) => fetchAlert(api, id ?? 0), {
    enabled: id !== null,
    placeholderData: () => (hubId && id !== null ? (cachedAlert(client, hubId, id) ?? undefined) : undefined),
  });
}

function mapPages(history: History, update: (page: AlertList) => AlertList): History {
  let changed = false;
  const pages = history.pages.map((page) => {
    const next = update(page);
    if (next !== page) changed = true;
    return next;
  });
  return changed ? { ...history, pages } : history;
}

/**
 * Applies `list` to the cached firing list and history pages and `one` to the
 * cached alert `id`, through mergeLive: only the active hub's queries fetched
 * for its current user, never creating one, keeping their fetch time.
 */
function updateAlertCaches(
  client: QueryClient,
  hubId: string,
  id: number,
  list: (list: AlertList, firing: boolean) => AlertList,
  one: (alert: Alert) => Alert,
): void {
  mergeLive<AlertList>(client, hubId, keys.alertsFiring(), (old) => list(old, true));
  mergeLive<History>(client, hubId, keys.alertsHistory(), (old) => mapPages(old, (page) => list(page, false)));
  mergeLive<Alert>(client, hubId, keys.alert(id), (old) => (old.id === id ? one(old) : old));
}

/**
 * Puts the hub's copy of an alert (for example the answer to an
 * acknowledgement) into every cached place of the active hub that lists it.
 * A firing list drops it once it is resolved, and a copy the stream already
 * showed resolved stays resolved (patchAckAnswer): the answer can arrive after
 * the resolve event.
 */
export function patchAlertCaches(client: QueryClient, hubId: string, alert: Alert): void {
  updateAlertCaches(
    client,
    hubId,
    alert.id,
    (list, firing) => withPatchedAlert(list, alert, { firing }),
    (old) => patchAckAnswer(old, alert),
  );
  if (alert.device_id > 0) {
    mergeLive<AlertList>(client, hubId, keys.deviceAlerts(alert.device_id), (old) =>
      withPatchedAlert(old, alert, { firing: false }),
    );
  }
}

interface AckContext {
  hubId: string;
  by: string;
  at: number;
  /** Queries whose refetch was cancelled for the optimistic update; refetched when the acknowledgement settles. */
  cancelled: (readonly unknown[])[];
}

/**
 * Acknowledges an alert (operator or above; screens check canAck first, the
 * hub still decides). Optimistic: every cached copy shows the signed-in user's
 * acknowledgement at once, and the hub's answer replaces it. When the hub
 * refuses, only that optimistic acknowledgement is undone:
 * - 403 forbidden: the stored role was out of date; apiForHub refreshes it
 *   (refreshHubUser), which hides acknowledging for a viewer;
 * - 404 not_found (isAlertGone): the alert no longer exists (its device was
 *   deleted, or retention pruned it); the alert lists and the alert are
 *   refetched. Acknowledging a resolved or already acknowledged alert is not
 *   an error: the hub answers 200. It never answers 409.
 */
export function useAckAlert() {
  const client = useQueryClient();
  const hub = useActiveHub();
  const usable = hub && !hub.signedOut ? hub : null;
  return useMutation<Alert, Error, number, AckContext | undefined>({
    mutationFn: (id) => {
      if (!usable) throw new Error('no usable hub');
      return ackAlert(apiForHub(usable), id);
    },
    onMutate: async (id) => {
      if (!usable) return undefined;
      const hubId = usable.id;
      // A refetch already on its way could answer with the alert unacknowledged
      // after the hub's answer is in: cancel it, and refetch once settled.
      const cancelled: (readonly unknown[])[] = [];
      for (const parts of [keys.alertsFiring(), keys.alertsHistory(), keys.alert(id)]) {
        const queryKey = hubQueryKey(hubId, ...parts);
        const state = client.getQueryState(queryKey);
        if (state?.fetchStatus !== 'fetching' || state.data === undefined) continue;
        await client.cancelQueries({ queryKey, exact: true });
        cancelled.push(parts);
      }
      const context: AckContext = { hubId, by: usable.user.username, at: Date.now(), cancelled };
      updateAlertCaches(
        client,
        hubId,
        id,
        (list) => withAck(list, id, context.by, context.at),
        (a) => ackedCopy(a, context.by, context.at),
      );
      return context;
    },
    onSuccess: (alert, _id, context) => {
      if (context) patchAlertCaches(client, context.hubId, alert);
    },
    onError: (err, id, context) => {
      if (!context) return;
      const { hubId, by, at } = context;
      updateAlertCaches(
        client,
        hubId,
        id,
        (list) => revertAck(list, id, by, at),
        (a) => unackedCopy(a, by, at),
      );
      if (isAlertGone(err)) {
        invalidateLive(client, hubId, ['alerts']);
        invalidateLive(client, hubId, keys.alert(id));
      }
    },
    onSettled: (_alert, _err, _id, context) => {
      for (const parts of context?.cancelled ?? []) invalidateLive(client, context!.hubId, parts);
    },
  });
}

/**
 * Keeps the alert screens live while one of them is focused: alert.fired and
 * alert.resolved update the firing list (a fired alert appears without a
 * refresh) and the open alert, and a resolve is merged into the loaded history
 * pages where the hub would list it (mergeResolvedIntoHistory), without a
 * request: invalidating the history would refetch every loaded page on every
 * resolve. The hub sends no event for an acknowledgement, so getting the focus
 * back refetches (useLiveTopics): the alert lists, or only alert `alertId` on
 * its own screen.
 *
 * Fired alerts are added to the firing list without a cap, and its next_cursor
 * (the "more are firing" note) stays as fetched until the next refetch. Both
 * are deliberate: slicing to FIRING_LIMIT would hide alerts that are firing.
 */
export function useAlertsLive(alertId: number | null = null): StreamState {
  const client = useQueryClient();
  const hubId = useActiveHubId();

  const onEvent = useCallback(
    (event: StreamEvent) => {
      if (event.event !== 'alert.fired' && event.event !== 'alert.resolved') return;
      const alert = parseAlert(event.data);
      if (!alert) return;
      // The stream's copy can lack escalated_at; the firing list's copy has it.
      const firing = hubId ? client.getQueryData<AlertList>(hubQueryKey(hubId, ...keys.alertsFiring())) : undefined;
      const listed = firing?.items.find((a) => a.id === alert.id);
      const next = listed ? patchListedAlert(listed, alert) : alert;
      mergeLive<AlertList>(client, hubId, keys.alertsFiring(), (old) => applyFiringEvent(old, event.event, next));
      mergeLive<Alert>(client, hubId, keys.alert(alert.id), (old) => patchListedAlert(old, next));
      if (event.event === 'alert.resolved') {
        mergeLive<History>(client, hubId, keys.alertsHistory(), (old) => {
          const pages = mergeResolvedIntoHistory(old.pages, next);
          return pages === old.pages ? old : { ...old, pages: [...pages] };
        });
      }
    },
    [client, hubId],
  );

  const onResync = useCallback(() => {
    if (alertId === null) invalidateLive(client, hubId, ['alerts']);
    else invalidateLive(client, hubId, keys.alert(alertId));
  }, [alertId, client, hubId]);

  return useLiveTopics(ALERT_TOPICS, onEvent, onResync);
}
