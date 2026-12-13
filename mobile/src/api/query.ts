import { QueryClient } from '@tanstack/react-query';

import { isApiError } from './errors';

/** How long cached data is kept, in memory and on disk (src/data/persist.ts): 7 days. */
export const CACHE_MAX_AGE_MS = 7 * 24 * 60 * 60 * 1000;

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 10_000,
      // Must not be shorter than the persisted cache's maxAge, otherwise data
      // restored from disk is garbage-collected before it can be shown offline.
      gcTime: CACHE_MAX_AGE_MS,
      // A 4xx answer will not change by asking again.
      retry: (failureCount, error) => {
        if (isApiError(error) && error.kind === 'http' && error.status < 500) return false;
        // Nor will a redirect, which the client refuses.
        if (isApiError(error) && error.code === 'redirected') return false;
        return failureCount < 2;
      },
    },
  },
});

/** Every query key starts with the hub it belongs to, so hubs never share cached data. */
export function hubQueryKey(hubId: string, ...parts: readonly unknown[]): readonly unknown[] {
  return ['hub', hubId, ...parts];
}
