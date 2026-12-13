import { hashKey, useQuery, type UseQueryOptions, type UseQueryResult } from '@tanstack/react-query';

import type { ApiClient } from '@/api/client';
import { hubQueryKey } from '@/api/query';
import { apiForHub } from '@/api/session';
import { useActiveHub, useHubs } from '@/stores/hubs';

import { cacheMetaFor, cacheOwner, currentOwner, stampOwner } from './owner';

export interface HubQueryOptions<T> {
  enabled?: boolean;
  refetchInterval?: number | false;
  /** How long fetched data counts as fresh; the client default (10 s, src/api/query.ts) when unset. */
  staleTime?: number;
  /**
   * false: no refetch when the app returns to the foreground. For screens that
   * stay mounted behind other tabs and catch up through their stream's resync.
   */
  refetchOnWindowFocus?: boolean;
  /** Shown while the real data loads (for example an item found in a cached list). */
  placeholderData?: () => T | undefined;
}

/** The id of the active hub, or null when there is none or it is signed out. */
export function useActiveHubId(): string | null {
  const hub = useActiveHub();
  return hub && !hub.signedOut ? hub.id : null;
}

/**
 * useQuery against the active hub, keyed by hubQueryKey(hubId, ...parts). The
 * query's meta names the hub user its data was fetched for (./owner.ts). It is
 * stamped when the answer arrives, never from render options (review I1), and
 * the persisted cache and live patches check it.
 */
export function useHubQuery<T>(
  parts: readonly unknown[],
  fetcher: (api: ApiClient) => Promise<T>,
  options: HubQueryOptions<T> = {},
): UseQueryResult<T, Error> {
  const hub = useActiveHub();
  const usable = hub && !hub.signedOut ? hub : null;
  const queryKey = hubQueryKey(usable?.id ?? 'none', ...parts);
  return useQuery<T, Error, T, readonly unknown[]>({
    queryKey,
    queryFn: async ({ queryKey: key }) => {
      if (!usable) throw new Error('no usable hub');
      const owner = cacheOwner(usable);
      const data = await fetcher(apiForHub(usable));
      // The answer belongs to `owner` only if the hub still has that owner.
      const still = currentOwner(useHubs.getState().hubs, usable.id) === owner;
      stampOwner(hashKey(key), usable.id, still ? owner : null);
      return data;
    },
    // The same object on every render: rendering never changes the owner.
    meta: usable ? cacheMetaFor(hashKey(queryKey), usable.id) : undefined,
    enabled: usable !== null && (options.enabled ?? true),
    refetchInterval: options.refetchInterval,
    // Only when set: an explicit undefined would override the client's default
    // (TanStack spreads these options over it), and a staleTime of undefined
    // made every hub query stale at once instead of fresh for 10 s.
    ...(options.staleTime === undefined ? {} : { staleTime: options.staleTime }),
    ...(options.refetchOnWindowFocus === undefined ? {} : { refetchOnWindowFocus: options.refetchOnWindowFocus }),
    // TanStack guards against data that is a function, which a generic T cannot
    // be checked against; query data is always JSON here.
    placeholderData: options.placeholderData as UseQueryOptions<T, Error, T, readonly unknown[]>['placeholderData'],
  });
}
