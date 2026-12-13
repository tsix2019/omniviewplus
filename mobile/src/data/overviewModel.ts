import type { DeviceStatus, DeviceSummary } from '@/api/types';

export type DeviceSort = 'status' | 'name' | 'cpu' | 'mem';

export interface DeviceFilter {
  query: string;
  group: string | null;
  sort: DeviceSort;
}

/** Lower is more urgent: firing alerts, offline, failing probes, healthy, never connected. */
export function deviceRank(device: DeviceSummary): number {
  if (device.alerts_firing > 0) return 0;
  if (device.status === 'offline') return 1;
  if (device.probes_failing > 0) return 2;
  if (device.status === 'online') return 3;
  return 4;
}

/**
 * Every word of the query must appear, without case, in the device's name,
 * host name, group, address or note (the panel matches word by word too,
 * web/src/models/overview.ts).
 */
export function matchesQuery(device: DeviceSummary, query: string): boolean {
  const words = query.toLowerCase().split(/\s+/).filter((w) => w !== '');
  if (words.length === 0) return true;
  const fields = [device.name, device.hostname, device.group, device.last_ip, device.note].map((f) => f.toLowerCase());
  return words.every((word) => fields.some((field) => field.includes(word)));
}

// The panel's collator: "node9" before "node10", case ignored.
const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

function byName(a: DeviceSummary, b: DeviceSummary): number {
  return collator.compare(a.name, b.name);
}

/** Descending, unknown values last, then by name. */
function byValue(pick: (d: DeviceSummary) => number | null) {
  return (a: DeviceSummary, b: DeviceSummary): number => {
    const x = pick(a);
    const y = pick(b);
    if (x === null && y === null) return byName(a, b);
    if (x === null) return 1;
    if (y === null) return -1;
    return y - x || byName(a, b);
  };
}

const SORTERS: Record<DeviceSort, (a: DeviceSummary, b: DeviceSummary) => number> = {
  status: (a, b) => deviceRank(a) - deviceRank(b) || byName(a, b),
  name: byName,
  cpu: byValue((d) => d.cpu),
  mem: byValue((d) => d.mem),
};

/** The devices in `filter`'s group that match its query, in its order. Returns a new array. */
export function filterDevices(devices: readonly DeviceSummary[], filter: DeviceFilter): DeviceSummary[] {
  return devices
    .filter((d) => (filter.group === null || d.group === filter.group) && matchesQuery(d, filter.query))
    .sort(SORTERS[filter.sort]);
}

export function deviceDotStatus(status: DeviceStatus): 'online' | 'offline' | 'unknown' {
  if (status === 'online') return 'online';
  if (status === 'offline') return 'offline';
  return 'unknown';
}

/** Language-pack keys of the device states. A never-connected device is neither online nor offline. */
export const DEVICE_STATUS_KEYS = {
  online: 'status.online',
  offline: 'status.offline',
  never: 'overview.neverConnected',
} as const satisfies Record<DeviceStatus, string>;
