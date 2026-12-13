import type { SnapshotKind } from '@/api/types';

/**
 * The parts of every query key after the hub id. Always combine them with
 * hubQueryKey(hubId, ...keys.x()) so cached data stays per hub. The first
 * part names the kind of query; src/data/persist.ts decides by it which
 * kinds are written to disk.
 */
export const keys = {
  overview: () => ['overview'] as const,
  device: (id: number) => ['device', id] as const,
  deviceProbes: (id: number) => ['deviceProbes', id] as const,
  deviceAlerts: (id: number) => ['deviceAlerts', id] as const,
  inventory: (id: number) => ['inventory', id] as const,
  snapshot: (id: number, kind: SnapshotKind) => ['snapshot', id, kind] as const,
  metrics: (id: number, chartId: string, range: string) => ['metrics', id, chartId, range] as const,
  alertsFiring: () => ['alerts', 'firing'] as const,
  alertsHistory: () => ['alerts', 'history'] as const,
  alert: (id: number) => ['alert', id] as const,
  attention: () => ['attention'] as const,
  probes: () => ['probes', 'all'] as const,
  probeHistory: (id: number) => ['probeHistory', id] as const,
  me: () => ['me'] as const,
  statusPages: () => ['statusPages'] as const,
};
