import type { QueryClient } from '@tanstack/react-query';

import { hubQueryKey } from '@/api/query';
import { keys } from '@/data/keys';

/**
 * How long pushes for one hub are gathered before the app asks the hub again.
 * The overview's own stream debounce is 1 s (data/overview.ts); a push burst
 * (an alert storm, a flapping device) waits a little longer.
 */
export const PUSH_REFRESH_WINDOW_MS = 2_000;

export interface PushRefresher {
  /** A push about `hubId` (and alert `alertId`, when it names one) arrived in the foreground. */
  note(hubId: string, alertId: number | null): void;
  /** Drops pending windows and their timers. */
  dispose(): void;
}

/**
 * Coalesces pushes received in the foreground (final review I1). The first
 * push for a hub opens a window of PUSH_REFRESH_WINDOW_MS; pushes inside it
 * only add their alert. When it closes, the queries a push concerns are
 * invalidated once: the firing list, each alert named, the overview and the
 * attention list. The loaded alert-history pages, `me` and the device screens
 * are left alone (the stream and the focus resync keep them current), and a
 * request already under way is never restarted (cancelRefetch: false).
 * `onFlush` runs once per window, for work that should follow the same pace
 * (the widgets).
 */
export function createPushRefresher(client: QueryClient, onFlush: (hubId: string) => void): PushRefresher {
  const pending = new Map<string, { timer: ReturnType<typeof setTimeout>; alertIds: Set<number> }>();

  const invalidate = (hubId: string, parts: readonly unknown[]) => {
    client.invalidateQueries({ queryKey: hubQueryKey(hubId, ...parts) }, { cancelRefetch: false }).catch(() => undefined);
  };

  const flush = (hubId: string) => {
    const entry = pending.get(hubId);
    if (!entry) return;
    pending.delete(hubId);
    invalidate(hubId, keys.alertsFiring());
    for (const id of entry.alertIds) invalidate(hubId, keys.alert(id));
    invalidate(hubId, keys.overview());
    invalidate(hubId, keys.attention());
    try {
      onFlush(hubId);
    } catch {
      // The next push tries again.
    }
  };

  return {
    note(hubId, alertId) {
      let entry = pending.get(hubId);
      if (!entry) {
        entry = { timer: setTimeout(() => flush(hubId), PUSH_REFRESH_WINDOW_MS), alertIds: new Set() };
        pending.set(hubId, entry);
      }
      if (alertId !== null) entry.alertIds.add(alertId);
    },
    dispose() {
      for (const { timer } of pending.values()) clearTimeout(timer);
      pending.clear();
    },
  };
}
