import type { Device, LatestValue, SnapshotKind } from '@/api/types';
import type { ChartUnit } from '@/charts/series';

// What the device detail screen shows from a device's latest values (one
// value per metric and label, kept live by ./device.ts). Metric names and
// labels: proto/metrics/names.go and names_p2.go.

export type LatestIndex = ReadonlyMap<string, LatestValue>;

function keyOf(metric: string, label: string): string {
  return `${metric}\u0000${label}`;
}

export function indexLatest(latest: readonly LatestValue[]): LatestIndex {
  return new Map(latest.map((v) => [keyOf(v.metric, v.label), v]));
}

export function latestValue(index: LatestIndex, metric: string, label = ''): number | null {
  return index.get(keyOf(metric, label))?.value ?? null;
}

/** Non-empty labels that appear for any of `metrics`, sorted. */
export function labelsOf(index: LatestIndex, ...metrics: string[]): string[] {
  const labels = new Set<string>();
  for (const value of index.values()) {
    if (value.label !== '' && metrics.includes(value.metric)) labels.add(value.label);
  }
  return [...labels].sort((a, b) => a.localeCompare(b));
}

export function isUnsupported(device: Pick<Device, 'unsupported'>, metric: string): boolean {
  return device.unsupported.includes(metric);
}

export interface MountUsage {
  mount: string;
  usage: number | null;
  used: number | null;
  total: number | null;
}

export function mounts(index: LatestIndex): MountUsage[] {
  return labelsOf(index, 'disk.usage', 'disk.used', 'disk.total')
    .sort((a, b) => (a === '/' ? -1 : b === '/' ? 1 : a.localeCompare(b)))
    .map((mount) => ({
      mount,
      usage: latestValue(index, 'disk.usage', mount),
      used: latestValue(index, 'disk.used', mount),
      total: latestValue(index, 'disk.total', mount),
    }));
}

export interface DiskIo {
  name: string;
  read: number | null;
  write: number | null;
  busy: number | null;
}

export function diskIo(index: LatestIndex): DiskIo[] {
  return labelsOf(index, 'diskio.read_bps', 'diskio.write_bps', 'diskio.busy').map((name) => ({
    name,
    read: latestValue(index, 'diskio.read_bps', name),
    write: latestValue(index, 'diskio.write_bps', name),
    busy: latestValue(index, 'diskio.busy', name),
  }));
}

export interface NicRate {
  name: string;
  rx: number | null;
  tx: number | null;
}

/** Per interface; the unlabeled total is left out. */
export function nics(index: LatestIndex): NicRate[] {
  return labelsOf(index, 'net.rx_bps', 'net.tx_bps').map((name) => ({
    name,
    rx: latestValue(index, 'net.rx_bps', name),
    tx: latestValue(index, 'net.tx_bps', name),
  }));
}

export interface Reading {
  label: string;
  value: number;
}

export function readings(index: LatestIndex, metric: string): Reading[] {
  return labelsOf(index, metric).flatMap((label) => {
    const value = latestValue(index, metric, label);
    return value === null ? [] : [{ label, value }];
  });
}

export interface GpuInfo {
  label: string;
  usage: number | null;
  memUsed: number | null;
  memTotal: number | null;
  temp: number | null;
  power: number | null;
}

export function gpus(index: LatestIndex): GpuInfo[] {
  return labelsOf(index, 'gpu.usage', 'gpu.mem_used', 'gpu.mem_total', 'gpu.temp', 'gpu.power').map((label) => ({
    label,
    usage: latestValue(index, 'gpu.usage', label),
    memUsed: latestValue(index, 'gpu.mem_used', label),
    memTotal: latestValue(index, 'gpu.mem_total', label),
    temp: latestValue(index, 'gpu.temp', label),
    power: latestValue(index, 'gpu.power', label),
  }));
}

export const SNAPSHOT_KINDS: readonly SnapshotKind[] = ['containers', 'smart', 'pools', 'services'];

/**
 * Snapshot sections to show: the agent announced "snapshot.<kind>"
 * (proto/capability/capability.go). Device.capabilities is always present
 * (preflight A6); an agent without snapshots sends an empty list.
 */
export function snapshotKinds(capabilities: readonly string[]): SnapshotKind[] {
  const announced = new Set(capabilities);
  return SNAPSHOT_KINDS.filter((kind) => announced.has(`snapshot.${kind}`));
}

export type ChartId = 'cpu' | 'mem' | 'disk' | 'net';

export interface ChartDef {
  id: ChartId;
  metrics: readonly string[];
  /** '' for the unlabeled series only; undefined for every label (one line per mount). */
  label: string | undefined;
  unit: ChartUnit;
}

/**
 * The device charts. MetricChart does not connect lines across gaps
 * (connectMissingData=false), so every chart draws metrics of one collector,
 * fetched in one request: the agent stamps all samples of a report with one
 * time and the hub aligns aggregated buckets, so the series share x positions.
 */
export const DEVICE_CHARTS: readonly ChartDef[] = [
  { id: 'cpu', metrics: ['cpu.usage'], label: '', unit: 'percent' },
  { id: 'mem', metrics: ['mem.usage'], label: '', unit: 'percent' },
  { id: 'disk', metrics: ['disk.usage'], label: undefined, unit: 'percent' },
  { id: 'net', metrics: ['net.rx_bps', 'net.tx_bps'], label: '', unit: 'rate' },
];

export function chartSupported(device: Pick<Device, 'unsupported'>, chart: ChartDef): boolean {
  return chart.metrics.some((metric) => !isUnsupported(device, metric));
}
