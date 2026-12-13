import { QueryClient } from '@tanstack/react-query';

import { isApiError } from './errors';

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 10_000,
      // A 4xx answer will not change by asking again.
      retry: (failureCount, error) => {
        if (isApiError(error) && error.kind === 'http' && error.status < 500) return false;
        return failureCount < 2;
      },
    },
  },
});

/** Every query key starts with the hub it belongs to, so hubs never share cached data. */
export function hubQueryKey(hubId: string, ...parts: readonly unknown[]): readonly unknown[] {
  return ['hub', hubId, ...parts];
}
