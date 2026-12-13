import type { LatestValue } from '@/api/types';

import {
  chartSupported,
  DEVICE_CHARTS,
  diskIo,
  gpus,
  indexLatest,
  isUnsupported,
  labelsOf,
  latestValue,
  mounts,
  nics,
  readings,
  snapshotKinds,
} from '../deviceModel';

function v(metric: string, label: string, value: number): LatestValue {
  return { metric, label, ts: 1, value };
}

const INDEX = indexLatest([
  v('cpu.usage', '', 12.5),
  v('disk.usage', '/data', 80),
  v('disk.used', '/data', 800),
  v('disk.total', '/data', 1000),
  v('disk.usage', '/', 40),
  v('disk.total', '/', 100),
  v('diskio.read_bps', 'sda', 10),
  v('diskio.write_bps', 'sda', 20),
  v('net.rx_bps', '', 300),
  v('net.rx_bps', 'eth0', 200),
  v('net.tx_bps', 'eth0', 100),
  v('net.rx_bps', 'wlan0', 100),
  v('temp.celsius', 'cpu', 55),
  v('temp.celsius', 'nvme', 41),
  v('gpu.usage', '0:RTX 4060', 30),
  v('gpu.temp', '0:RTX 4060', 60),
]);

describe('latest values', () => {
  it('looks values up by metric and label', () => {
    expect(latestValue(INDEX, 'cpu.usage')).toBe(12.5);
    expect(latestValue(INDEX, 'disk.usage', '/')).toBe(40);
    expect(latestValue(INDEX, 'mem.usage')).toBeNull();
    expect(labelsOf(INDEX, 'net.rx_bps', 'net.tx_bps')).toEqual(['eth0', 'wlan0']);
  });

  it('knows what the agent cannot report', () => {
    expect(isUnsupported({ unsupported: ['load.1'] }, 'load.1')).toBe(true);
    expect(isUnsupported({ unsupported: ['load.1'] }, 'cpu.usage')).toBe(false);
  });
});

describe('sections', () => {
  it('lists mounts with the root first', () => {
    expect(mounts(INDEX)).toEqual([
      { mount: '/', usage: 40, used: null, total: 100 },
      { mount: '/data', usage: 80, used: 800, total: 1000 },
    ]);
  });

  it('lists disk throughput, interfaces, sensors and GPUs', () => {
    expect(diskIo(INDEX)).toEqual([{ name: 'sda', read: 10, write: 20, busy: null }]);
    expect(nics(INDEX)).toEqual([
      { name: 'eth0', rx: 200, tx: 100 },
      { name: 'wlan0', rx: 100, tx: null },
    ]);
    expect(readings(INDEX, 'temp.celsius')).toEqual([
      { label: 'cpu', value: 55 },
      { label: 'nvme', value: 41 },
    ]);
    expect(gpus(INDEX)).toEqual([
      { label: '0:RTX 4060', usage: 30, memUsed: null, memTotal: null, temp: 60, power: null },
    ]);
  });
});

describe('snapshotKinds', () => {
  it('follows the capabilities in a fixed order', () => {
    expect(snapshotKinds(['logs.container', 'snapshot.services', 'snapshot.containers', 'snapshot.bogus'])).toEqual([
      'containers',
      'services',
    ]);
    // Device.capabilities is a required array (preflight A6): an agent without snapshots sends [].
    expect(snapshotKinds([])).toEqual([]);
  });
});

describe('charts', () => {
  it('defines the four device charts', () => {
    expect(DEVICE_CHARTS.map((c) => c.id)).toEqual(['cpu', 'mem', 'disk', 'net']);
    expect(DEVICE_CHARTS.find((c) => c.id === 'disk')?.label).toBeUndefined();
  });

  it('hides a chart only when none of its metrics is supported', () => {
    const net = DEVICE_CHARTS.find((c) => c.id === 'net')!;
    expect(chartSupported({ unsupported: ['net.rx_bps'] }, net)).toBe(true);
    expect(chartSupported({ unsupported: ['net.rx_bps', 'net.tx_bps'] }, net)).toBe(false);
  });

  it('draws one metric family per chart, so its series share report times', () => {
    // MetricChart does not connect across gaps (connectMissingData=false): a
    // chart must not mix metrics of different collectors or cadences.
    const families = DEVICE_CHARTS.map((c) => new Set(c.metrics.map((m) => m.split('.')[0])).size);
    expect(families).toEqual([1, 1, 1, 1]);
  });
});
