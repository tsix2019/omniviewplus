import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useMemo } from 'react';

import type { StreamEvent, StreamState } from '@/api/stream';
import type { DeviceDetail, ProbeList, SnapshotKind, StreamMetrics } from '@/api/types';
import { RANGE_REFRESH_MS, rangeWindow, type RangeKey } from '@/charts/ranges';

import type { ChartDef } from './deviceModel';
import {
  fetchDevice,
  fetchDeviceAlerts,
  fetchDeviceProbes,
  fetchInventory,
  fetchMetrics,
  fetchSnapshot,
} from './fetchers';
import { keys } from './keys';
import { applyMetrics, applyProbeResult, parseAlert, parseMetrics, parseProbe, parseSnapshotNotice } from './live';
import { invalidateLive, mergeLive } from './liveCache';
import { useActiveHubId, useHubQuery } from './useHubQuery';
import { useLiveTopics } from './useLiveTopics';

// The data of the device detail screen. Every hook takes `id: number | null`
// and asks nothing while it is null.

export function useDevice(id: number | null) {
  return useHubQuery(keys.device(id ?? 0), (api) => fetchDevice(api, id ?? 0), { enabled: id !== null });
}

export function useDeviceProbes(id: number | null) {
  return useHubQuery(keys.deviceProbes(id ?? 0), (api) => fetchDeviceProbes(api, id ?? 0), { enabled: id !== null });
}

export function useDeviceAlerts(id: number | null) {
  return useHubQuery(keys.deviceAlerts(id ?? 0), (api) => fetchDeviceAlerts(api, id ?? 0), { enabled: id !== null });
}

/**
 * The hardware inventory. It holds MAC and public IP addresses, so it stays in
 * memory and is never written to the disk cache (preflight C3; 'inventory' is
 * not in PERSISTED_PARTS): offline, the screen has nothing to show for it.
 */
export function useInventory(id: number | null) {
  // Hardware rarely changes; the agent only resends it when it reconnects.
  return useHubQuery(keys.inventory(id ?? 0), (api) => fetchInventory(api, id ?? 0), {
    enabled: id !== null,
    staleTime: 5 * 60_000,
  });
}

export function useSnapshot(id: number | null, kind: SnapshotKind, enabled: boolean) {
  return useHubQuery(keys.snapshot(id ?? 0, kind), (api) => fetchSnapshot(api, id ?? 0, kind), {
    enabled: enabled && id !== null,
  });
}

/** One chart's history over `range`; the window ends when the request is made. */
export function useDeviceMetrics(id: number | null, chart: ChartDef, range: RangeKey) {
  return useHubQuery(
    keys.metrics(id ?? 0, chart.id, range),
    (api) => {
      const { from, to } = rangeWindow(range, Date.now());
      return fetchMetrics(api, id ?? 0, { metrics: chart.metrics, label: chart.label, from, to });
    },
    { enabled: id !== null, refetchInterval: RANGE_REFRESH_MS[range] },
  );
}

export function deviceTopics(id: number): string[] {
  return [`device:${id}`, 'alerts'];
}

/**
 * A report of the device: its latest values, and the device is online (only a
 * connected agent reports). The device topic carries no status event, so
 * without this an offline device that comes back would stay offline on
 * screen. last_seen never moves back. Same object when nothing changes.
 */
export function applyDeviceMetrics(detail: DeviceDetail, event: StreamMetrics): DeviceDetail {
  const next = applyMetrics(detail, event);
  const { device } = next;
  const lastSeen = Math.max(device.last_seen, event.ts);
  if (device.online && device.status === 'online' && device.last_seen === lastSeen) return next;
  return { ...next, device: { ...device, online: true, status: 'online', last_seen: lastSeen } };
}

/**
 * Live metrics, probe results, snapshot notices and alerts of one device while
 * its screen is focused. Events are merged into the active hub's cached
 * queries through ./liveCache.ts (owner-checked, never creating a query).
 */
export function useDeviceLive(id: number | null): StreamState {
  const client = useQueryClient();
  const hubId = useActiveHubId();
  const topics = useMemo(() => (id === null ? [] : deviceTopics(id)), [id]);

  const onEvent = useCallback(
    (event: StreamEvent) => {
      if (id === null) return;
      switch (event.event) {
        case 'metrics': {
          const metrics = parseMetrics(event.data);
          if (metrics) {
            mergeLive<DeviceDetail>(client, hubId, keys.device(id), (old) => applyDeviceMetrics(old, metrics));
          }
          break;
        }
        case 'probe': {
          const result = parseProbe(event.data);
          if (result) {
            mergeLive<ProbeList>(client, hubId, keys.deviceProbes(id), (old) => applyProbeResult(old, result));
          }
          break;
        }
        case 'snapshot': {
          // Only a notice: fetch the snapshot itself again.
          const notice = parseSnapshotNotice(event.data);
          if (notice) invalidateLive(client, hubId, keys.snapshot(id, notice.kind));
          break;
        }
        case 'alert.fired':
        case 'alert.resolved': {
          const alert = parseAlert(event.data);
          if (alert === null || alert.device_id !== id) break;
          invalidateLive(client, hubId, keys.deviceAlerts(id));
          // The hub has no status event on the device topic; its offline
          // alert is the live sign that the device went away or came back.
          if (alert.kind === 'offline') invalidateLive(client, hubId, keys.device(id));
          break;
        }
      }
    },
    [client, hubId, id],
  );

  const onResync = useCallback(() => {
    if (id === null) return;
    // ['snapshot', id] covers every snapshot kind of the device.
    for (const parts of [keys.device(id), keys.deviceProbes(id), keys.deviceAlerts(id), ['snapshot', id]]) {
      invalidateLive(client, hubId, parts);
    }
  }, [client, hubId, id]);

  return useLiveTopics(topics, onEvent, onResync);
}
