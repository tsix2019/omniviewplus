// Ported from web/src/models/router.test.ts (P4-g): the same metrics give the
// same rows on the phone and in the panel.
import type { LatestValue } from '@/api/types';

import { conntrackUsage, hasRouterMetrics, routerInfo, splitLabel, wanRows, wifiRows, wifiTotal } from '../router';

const v = (metric: string, label: string, value: number): LatestValue => ({ metric, label, ts: 1, value });

const latest: LatestValue[] = [
  v('cpu.usage', '', 12),
  v('wan.up', 'wanb', 0),
  v('wan.up', 'wan', 1),
  v('wan.up', 'wan6', 1),
  v('wan.mwan3_online', 'wan', 1),
  v('wan.mwan3_online', 'wanb', 0),
  v('wan.latency_ms', 'wan:223.5.5.5', 8.4),
  v('wan.loss_pct', 'wan:223.5.5.5', 0),
  v('wan.loss_pct', 'wan:1.1.1.1', 100),
  v('wan.latency_ms', 'wan6:2400:3200::1', 21),
  v('wan.loss_pct', 'wan6:2400:3200::1', 33.3),
  v('wan.loss_pct', 'ghost:9.9.9.9', 5),
  v('conntrack.count', '', 345),
  v('conntrack.max', '', 16384),
  v('wifi.clients', 'radio1:Guest', 0),
  v('wifi.clients', 'radio0:OpenWrt', 2),
  v('wifi.clients', 'radio1:OpenWrt_5G', 1),
  v('dhcp.leases', '', 3),
];

describe('router model', () => {
  it('detects router metrics', () => {
    expect(hasRouterMetrics(latest)).toBe(true);
    expect(hasRouterMetrics([v('cpu.usage', '', 1), v('net.rx_bps', 'eth0', 1)])).toBe(false);
    expect(hasRouterMetrics([v('dhcp.leases', '', 0)])).toBe(true);
    expect(hasRouterMetrics([])).toBe(false);
  });

  it('splits labels at the first colon only', () => {
    expect(splitLabel('wan6:2400:3200::1')).toEqual(['wan6', '2400:3200::1']);
    expect(splitLabel('radio0:My:SSID')).toEqual(['radio0', 'My:SSID']);
    expect(splitLabel('plain')).toEqual(['plain', '']);
  });

  it('groups WAN state, mwan3 and ping results per interface', () => {
    expect(wanRows(latest)).toEqual([
      {
        iface: 'wan',
        up: true,
        mwan3Online: true,
        targets: [
          { target: '1.1.1.1', latencyMs: null, lossPct: 100 },
          { target: '223.5.5.5', latencyMs: 8.4, lossPct: 0 },
        ],
      },
      {
        iface: 'wan6',
        up: true,
        mwan3Online: null,
        targets: [{ target: '2400:3200::1', latencyMs: 21, lossPct: 33.3 }],
      },
      { iface: 'wanb', up: false, mwan3Online: false, targets: [] },
    ]);
  });

  it('lists Wi-Fi networks and the total', () => {
    const rows = wifiRows(latest);
    expect(rows).toEqual([
      { radio: 'radio0', ssid: 'OpenWrt', clients: 2 },
      { radio: 'radio1', ssid: 'Guest', clients: 0 },
      { radio: 'radio1', ssid: 'OpenWrt_5G', clients: 1 },
    ]);
    expect(wifiTotal(rows)).toBe(3);
  });

  it('computes conntrack usage', () => {
    const c = conntrackUsage(latest);
    expect(c?.count).toBe(345);
    expect(c?.max).toBe(16384);
    expect(c?.pct).toBeCloseTo(2.1057, 3);
    expect(conntrackUsage([v('conntrack.count', '', 5)])).toEqual({ count: 5, max: null, pct: null });
    expect(conntrackUsage([v('conntrack.count', '', 5), v('conntrack.max', '', 0)])).toEqual({
      count: 5,
      max: 0,
      pct: null,
    });
    expect(conntrackUsage([])).toBeNull();
  });
});

describe('routerInfo', () => {
  it('collects what the read-only Router section shows', () => {
    expect(routerInfo(latest)).toEqual({
      wans: wanRows(latest),
      connections: conntrackUsage(latest),
      wifi: wifiRows(latest),
      wifiClients: 3,
      dhcpLeases: 3,
    });
  });

  it('is null without router metrics, so the section stays hidden', () => {
    expect(routerInfo([v('cpu.usage', '', 1)])).toBeNull();
  });

  it('leaves out what the router did not report', () => {
    expect(routerInfo([v('wan.up', 'wan', 1)])).toEqual({
      wans: [{ iface: 'wan', up: true, mwan3Online: null, targets: [] }],
      connections: null,
      wifi: [],
      wifiClients: null,
      dhcpLeases: null,
    });
  });
});
