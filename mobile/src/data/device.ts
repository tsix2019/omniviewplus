import { useQueryClient } from '@tanstack/react-query';
import { useCallback, useMemo } from 'react';

import type { StreamEvent, StreamState } from '@/api/stream';
import type { DeviceDetail, ProbeList, SnapshotKind, StreamDeviceStatus, StreamMetrics } from '@/api/types';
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
import {
  applyMetrics,
  applyProbeResult,
  parseAlert,
  parseDeviceStatus,
  parseMetrics,
  parseProbe,
  parseSnapshotNotice,
} from './live';
import { invalidateLive, mergeLive } from './liveCache';
import { useActiveHubId, useHubQuery } from './useHubQuery';
import { useLiveTopics } from './useLiveTopics';

// The data of the device detail screen. Every hook takes `id: number | null`
// and asks nothing while it is null.
//
// The device, its probes, its alerts and its snapshots do not refetch when the
// app returns to the foreground: useDeviceLive's resync refetches exactly
// these when the stream reopens, and a focus refetch as well would be a second
// request that the resync cancels (Task 10 review). A screen that is covered
// catches up when it gets the focus back (useLiveTopics).
const RESYNCED = { refetchOnWindowFocus: false } as const;

export interface DeviceOptions {
  /**
   * true: refetch when the app returns to the foreground. For a caller with
   * no device stream to resync it (the probe detail opened from the list of
   * every probe). TanStack decides per observer, so the device screen's own
   * observer keeps its resync-only rule.
   */
  refetchOnWindowFocus?: boolean;
}

export function useDevice(id: number | null, options: DeviceOptions = {}) {
  return useHubQuery(keys.device(id ?? 0), (api) => fetchDevice(api, id ?? 0), {
    enabled: id !== null,
    ...RESYNCED,
    ...(options.refetchOnWindowFocus === undefined ? {} : { refetchOnWindowFocus: options.refetchOnWindowFocus }),
  });
}

export function useDeviceProbes(id: number | null) {
  return useHubQuery(keys.deviceProbes(id ?? 0), (api) => fetchDeviceProbes(api, id ?? 0), {
    enabled: id !== null,
    ...RESYNCED,
  });
}

export function useDeviceAlerts(id: number | null) {
  return useHubQuery(keys.deviceAlerts(id ?? 0), (api) => fetchDeviceAlerts(api, id ?? 0), {
    enabled: id !== null,
    ...RESYNCED,
  });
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
    ...RESYNCED,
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

/**
 * The device topic, plus overview for the device's connect and disconnect
 * events (the hub publishes device.status only there), as the web device page
 * does (web/src/stores/device.ts). Overview also brings every device's
 * device.summary every 5 s; those are ignored.
 */
export function deviceTopics(id: number): string[] {
  return [`device:${id}`, 'overview', 'alerts'];
}

/**
 * The device connected or disconnected (device.status on overview). The
 * status follows the hub's rule (hub/api/handlers_devices_read.go
 * DeviceStatus): online while connected, never before the first connection,
 * offline otherwise. The latest values stay, as the hub keeps them. last_seen
 * never moves back. Same object for another device or when nothing changes.
 */
export function applyDetailStatus(detail: DeviceDetail, event: StreamDeviceStatus): DeviceDetail {
  const { device } = detail;
  if (event.id !== device.id) return detail;
  const lastSeen = Math.max(device.last_seen, event.last_seen);
  const status = event.online ? 'online' : lastSeen > 0 ? 'offline' : 'never';
  if (device.online === event.online && device.status === status && device.last_seen === lastSeen) return detail;
  return { ...detail, device: { ...device, online: event.online, status, last_seen: lastSeen } };
}

/**
 * A report of the device: its latest values, and the device is online (only a
 * connected agent reports, and the hub publishes a report before it marks the
 * agent offline, on the same stream). This also covers a reconnect whose
 * device.status was missed. last_seen never moves back. Same object when
 * nothing changes.
 *
 * Known gap (review minor 3): a report published just before the agent
 * disconnected can arrive after a refetch that already said offline; the
 * device then shows online until the device.status event that follows it on
 * the stream, or the next refetch.
 */
export function applyDeviceMetrics(detail: DeviceDetail, event: StreamMetrics): DeviceDetail {
  const next = applyMetrics(detail, event);
  const { device } = next;
  const lastSeen = Math.max(device.last_seen, event.ts);
  if (device.online && device.status === 'online' && device.last_seen === lastSeen) return next;
  return { ...next, device: { ...device, online: true, status: 'online', last_seen: lastSeen } };
}

/**
 * Live metrics, connection status, probe results, snapshot notices and alerts
 * of one device while its screen is focused. Events are merged into the active hub's cached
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
        case 'device.status': {
          const status = parseDeviceStatus(event.data);
          if (status && status.id === id) {
            mergeLive<DeviceDetail>(client, hubId, keys.device(id), (old) => applyDetailStatus(old, status));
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
          // A backstop for a missed device.status: the offline alert means
          // the device went away or came back.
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
