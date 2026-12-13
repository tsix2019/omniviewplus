import { useQuery, type UseQueryOptions, type UseQueryResult } from '@tanstack/react-query';

import type { ApiClient } from '@/api/client';
import { hubQueryKey } from '@/api/query';
import { apiForHub } from '@/api/session';
import { useActiveHub } from '@/stores/hubs';

import { cacheOwner } from './owner';

export interface HubQueryOptions<T> {
  enabled?: boolean;
  refetchInterval?: number | false;
  staleTime?: number;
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
 * query's meta names the hub user it was fetched for (./owner.ts), which the
 * persisted cache checks before it writes or restores the data.
 */
export function useHubQuery<T>(
  parts: readonly unknown[],
  fetcher: (api: ApiClient) => Promise<T>,
  options: HubQueryOptions<T> = {},
): UseQueryResult<T, Error> {
  const hub = useActiveHub();
  const usable = hub && !hub.signedOut ? hub : null;
  return useQuery<T, Error, T, readonly unknown[]>({
    queryKey: hubQueryKey(usable?.id ?? 'none', ...parts),
    queryFn: () => {
      if (!usable) throw new Error('no usable hub');
      return fetcher(apiForHub(usable));
    },
    meta: usable ? { owner: cacheOwner(usable) } : undefined,
    enabled: usable !== null && (options.enabled ?? true),
    refetchInterval: options.refetchInterval,
    staleTime: options.staleTime,
    // TanStack guards against data that is a function, which a generic T cannot
    // be checked against; query data is always JSON here.
    placeholderData: options.placeholderData as UseQueryOptions<T, Error, T, readonly unknown[]>['placeholderData'],
  });
}
