import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useEffect, useRef } from 'react';

import type { StreamEvent, StreamState } from '@/api/stream';
import type { Overview } from '@/api/types';

import { fetchOverview } from './fetchers';
import { keys } from './keys';
import { applyDeviceStatus, applyDeviceSummary, parseDeviceStatus, parseDeviceSummary } from './live';
import { invalidateLive, mergeLive } from './liveCache';
import { useActiveHubId, useHubQuery } from './useHubQuery';
import { useLiveTopics } from './useLiveTopics';

export const OVERVIEW_TOPICS: readonly string[] = ['overview', 'alerts'];

/**
 * How often a focused overview refetches. Failing probes and other counts
 * have no overview event, so the panel reloads every minute too
 * (web/src/stores/overview.ts, REFRESH_MS).
 */
export const OVERVIEW_REFRESH_MS = 60_000;

/** Alert events come in bursts; one reload this long after the first covers the burst (the panel waits as long). */
export const OVERVIEW_RELOAD_DELAY_MS = 1_000;

export interface OverviewOptions {
  /** Refetch every OVERVIEW_REFRESH_MS while the app is in the foreground. */
  poll?: boolean;
}

export function useOverview(options: OverviewOptions = {}) {
  return useHubQuery(keys.overview(), fetchOverview, {
    refetchInterval: options.poll ? OVERVIEW_REFRESH_MS : false,
  });
}

/**
 * Keeps the cached overview live while the overview screen is focused:
 * device states and numbers are merged from the stream; alert events, and
 * events about a device the cached list lacks (it was just added), reload
 * the overview once after a short delay, because per-device alert counts and
 * the device list come from the hub only.
 */
export function useOverviewLive(): StreamState {
  const client = useQueryClient();
  const hubId = useActiveHubId();
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const cancelReload = useCallback(() => {
    if (timer.current !== null) clearTimeout(timer.current);
    timer.current = null;
  }, []);
  useEffect(() => cancelReload, [cancelReload]);

  const scheduleReload = useCallback(() => {
    if (timer.current !== null) return;
    timer.current = setTimeout(() => {
      timer.current = null;
      invalidateLive(client, hubId, keys.overview());
    }, OVERVIEW_RELOAD_DELAY_MS);
  }, [client, hubId]);

  const mergeDevice = useCallback(
    (id: number, update: (old: Overview) => Overview) => {
      let unknown = false;
      mergeLive<Overview>(client, hubId, keys.overview(), (old) => {
        if (!old.devices.some((d) => d.id === id)) {
          unknown = true;
          return old;
        }
        return update(old);
      });
      if (unknown) scheduleReload();
    },
    [client, hubId, scheduleReload],
  );

  const onEvent = useCallback(
    (event: StreamEvent) => {
      switch (event.event) {
        case 'device.status': {
          const status = parseDeviceStatus(event.data);
          if (status) mergeDevice(status.id, (old) => applyDeviceStatus(old, status));
          break;
        }
        case 'device.summary': {
          const summary = parseDeviceSummary(event.data);
          if (summary) mergeDevice(summary.id, (old) => applyDeviceSummary(old, summary));
          break;
        }
        case 'alert.fired':
        case 'alert.resolved':
          scheduleReload();
          break;
        default:
          break;
      }
    },
    [mergeDevice, scheduleReload],
  );

  // A resync refetches anyway, so a pending reload would be a second request.
  const onResync = useCallback(() => {
    cancelReload();
    invalidateLive(client, hubId, keys.overview());
  }, [cancelReload, client, hubId]);

  return useLiveTopics(OVERVIEW_TOPICS, onEvent, onResync);
}
