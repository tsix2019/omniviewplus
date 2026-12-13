import type { DeviceSummary } from '@/api/types';

import { DEVICE_STATUS_KEYS, deviceDotStatus, deviceRank, filterDevices, matchesQuery } from '../overviewModel';

function device(id: number, patch: Partial<DeviceSummary> = {}): DeviceSummary {
  return {
    id,
    name: `dev${id}`,
    group: '',
    note: '',
    hostname: `host${id}`,
    os: 'linux',
    arch: 'amd64',
    platform: 'debian',
    agent_version: '0.6.0',
    last_ip: `10.0.0.${id}`,
    last_seen: 1,
    online: true,
    status: 'online',
    cpu: 10,
    mem: 20,
    disk_max: 30,
    rx_bps: 1,
    tx_bps: 1,
    uptime: 1,
    probes_total: 0,
    probes_failing: 0,
    alerts_firing: 0,
    ...patch,
  };
}

const ALERTING = device(1, { name: 'web', alerts_firing: 2 });
const OFFLINE = device(2, { name: 'pi', status: 'offline', online: false, cpu: null, mem: null });
const PROBING = device(3, { name: 'db', probes_failing: 1, cpu: 80 });
const HEALTHY = device(4, { name: 'Nas', group: 'home', cpu: 5, mem: 90, note: 'basement' });
const NEVER = device(5, { name: 'new', status: 'never', online: false, last_seen: 0, cpu: null, mem: null });
const ALL = [HEALTHY, NEVER, PROBING, OFFLINE, ALERTING];

describe('deviceRank', () => {
  it('puts problems first', () => {
    expect([ALERTING, OFFLINE, PROBING, HEALTHY, NEVER].map(deviceRank)).toEqual([0, 1, 2, 3, 4]);
  });
});

describe('matchesQuery', () => {
  it('searches name, host, group, address and note without case', () => {
    expect(matchesQuery(HEALTHY, 'nas')).toBe(true);
    expect(matchesQuery(HEALTHY, 'HOME')).toBe(true);
    expect(matchesQuery(HEALTHY, 'host4')).toBe(true);
    expect(matchesQuery(HEALTHY, '10.0.0.4')).toBe(true);
    expect(matchesQuery(HEALTHY, 'base')).toBe(true);
    expect(matchesQuery(HEALTHY, 'web')).toBe(false);
    expect(matchesQuery(HEALTHY, '  ')).toBe(true);
  });

  it('needs every word, each in any field, like the panel', () => {
    expect(matchesQuery(HEALTHY, 'nas home')).toBe(true);
    expect(matchesQuery(HEALTHY, '  home   10.0.0.4 ')).toBe(true);
    expect(matchesQuery(HEALTHY, 'nas web')).toBe(false);
  });
});

describe('filterDevices', () => {
  const names = (list: DeviceSummary[]) => list.map((d) => d.name);

  it('sorts by problem, then name', () => {
    expect(names(filterDevices(ALL, { query: '', group: null, sort: 'status' }))).toEqual([
      'web',
      'pi',
      'db',
      'Nas',
      'new',
    ]);
  });

  it('sorts by name, CPU and memory with unknown values last', () => {
    expect(names(filterDevices(ALL, { query: '', group: null, sort: 'name' }))).toEqual(['db', 'Nas', 'new', 'pi', 'web']);
    expect(names(filterDevices(ALL, { query: '', group: null, sort: 'cpu' }))).toEqual(['db', 'web', 'Nas', 'new', 'pi']);
    expect(names(filterDevices(ALL, { query: '', group: null, sort: 'mem' }))).toEqual(['Nas', 'db', 'web', 'new', 'pi']);
  });

  it('orders numbers inside names the way the panel does', () => {
    const list = [device(1, { name: 'node10' }), device(2, { name: 'node9' }), device(3, { name: 'Node1' })];
    expect(names(filterDevices(list, { query: '', group: null, sort: 'name' }))).toEqual(['Node1', 'node9', 'node10']);
  });

  it('filters by group and query', () => {
    expect(names(filterDevices(ALL, { query: '', group: 'home', sort: 'name' }))).toEqual(['Nas']);
    expect(names(filterDevices(ALL, { query: 'p', group: null, sort: 'name' }))).toEqual(['pi']);
  });

  it('leaves the input list alone', () => {
    const list = [HEALTHY, ALERTING];
    filterDevices(list, { query: '', group: null, sort: 'status' });
    expect(list).toEqual([HEALTHY, ALERTING]);
  });
});

describe('deviceDotStatus', () => {
  it('maps never-connected to unknown', () => {
    expect(deviceDotStatus('online')).toBe('online');
    expect(deviceDotStatus('offline')).toBe('offline');
    expect(deviceDotStatus('never')).toBe('unknown');
  });

  it('names never-connected devices with their own text', () => {
    expect(DEVICE_STATUS_KEYS).toEqual({
      online: 'status.online',
      offline: 'status.offline',
      never: 'overview.neverConnected',
    });
  });
});
