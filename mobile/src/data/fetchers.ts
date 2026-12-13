import type { ApiClient } from '@/api/client';
import type {
  Alert,
  AlertList,
  AttentionList,
  DeviceDetail,
  Inventory,
  Me,
  MetricsResponse,
  Overview,
  ProbeHistory,
  ProbeList,
  SnapshotKind,
  SnapshotResponse,
  StatusPageList,
} from '@/api/types';

// The app only talks to v0.6.0+ hubs (user decision 1), which have every route
// below, so there is no fallback for hubs that lack one (p4-03 preflight A1).

export type AlertState = 'firing' | 'resolved' | 'all';

export interface MetricsRequest {
  metrics: readonly string[];
  from: number;
  to: number;
  /** '' asks for the unlabeled series only; undefined asks for every label. */
  label?: string;
}

export interface AlertsRequest {
  state: AlertState;
  limit?: number;
  cursor?: string | null;
  device?: number;
}

export const fetchOverview = (api: ApiClient) => api.get<Overview>('/api/v1/overview');

export const fetchDevice = (api: ApiClient, id: number) => api.get<DeviceDetail>(`/api/v1/devices/${id}`);

export const fetchDeviceProbes = (api: ApiClient, id: number) => api.get<ProbeList>(`/api/v1/devices/${id}/probes`);

export const fetchInventory = (api: ApiClient, id: number) => api.get<Inventory>(`/api/v1/devices/${id}/inventory`);

export const fetchSnapshot = (api: ApiClient, id: number, kind: SnapshotKind) =>
  api.get<SnapshotResponse>(`/api/v1/devices/${id}/snapshots/${kind}`);

export const fetchMetrics = (api: ApiClient, id: number, request: MetricsRequest) =>
  api.get<MetricsResponse>(`/api/v1/devices/${id}/metrics`, {
    query: { metric: request.metrics, label: request.label, from: request.from, to: request.to },
  });

export const fetchAlerts = (api: ApiClient, request: AlertsRequest) =>
  api.get<AlertList>('/api/v1/alerts', {
    query: {
      state: request.state,
      limit: request.limit,
      cursor: request.cursor ? request.cursor : undefined,
      device: request.device,
    },
  });

export const fetchDeviceAlerts = (api: ApiClient, id: number, limit = 5) =>
  fetchAlerts(api, { state: 'all', device: id, limit });

/** One alert (P4-f): alert detail and push-open read it directly; 404 not_found when it is gone. */
export const fetchAlert = (api: ApiClient, id: number) => api.get<Alert>(`/api/v1/alerts/${id}`);

export const ackAlert = (api: ApiClient, id: number) => api.post<Alert>(`/api/v1/alerts/${id}/ack`);

export const fetchAttention = (api: ApiClient) => api.get<AttentionList>('/api/v1/attention');

export const fetchAllProbes = (api: ApiClient) => api.get<ProbeList>('/api/v1/probes', { query: { runner: 'all' } });

export const fetchProbeHistory = (api: ApiClient, id: number, from: number, to: number) =>
  api.get<ProbeHistory>(`/api/v1/probes/${id}/history`, { query: { from, to } });

export const fetchMe = (api: ApiClient) => api.get<Me>('/api/v1/me');

export const fetchStatusPages = (api: ApiClient) => api.get<StatusPageList>('/api/v1/status-pages');

/** The last page has next_cursor null; an empty string is read the same way. */
export function nextCursor(raw: string | null | undefined): string | null {
  return raw ? raw : null;
}
