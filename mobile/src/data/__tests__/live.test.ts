import type { Alert, AlertList, DeviceDetail, DeviceSummary, Overview, ProbeList } from '@/api/types';

import {
  applyDeviceStatus,
  applyDeviceSummary,
  applyFiringEvent,
  applyMetrics,
  applyProbeResult,
  parseAlert,
  parseDeviceStatus,
  parseDeviceSummary,
  parseMetrics,
  parseProbe,
  parseSnapshotNotice,
  recount,
  replaceAlert,
} from '../live';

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
    last_ip: '10.0.0.1',
    last_seen: 1,
    online: true,
    status: 'online',
    cpu: 10,
    mem: 20,
    disk_max: 30,
    rx_bps: 100,
    tx_bps: 200,
    uptime: 1000,
    probes_total: 0,
    probes_failing: 0,
    alerts_firing: 0,
    ...patch,
  };
}

function overview(devices: DeviceSummary[]): Overview {
  return {
    summary: { total: devices.length, online: 2, offline: 0, never_connected: 0, firing_alerts: 3, failing_probes: 1 },
    groups: [],
    devices,
  };
}

function alert(id: number, patch: Partial<Alert> = {}): Alert {
  return {
    id,
    rule_id: 1,
    device_id: 1,
    device_name: 'dev1',
    key: `k${id}`,
    kind: 'metric',
    severity: 'warning',
    title: `alert ${id}`,
    detail: '',
    value: 91,
    fired_at: 1000 + id,
    resolved_at: null,
    last_notified_at: 0,
    acked_by: '',
    acked_at: null,
    facts: null,
    ...patch,
  };
}

const SUMMARY = { id: 2, cpu: 1.5, mem: null, disk_max: 3, rx_bps: 4, tx_bps: 5 };

describe('parseDeviceStatus', () => {
  it('accepts a well-formed payload', () => {
    expect(parseDeviceStatus({ id: 1, online: false, last_seen: 5 })).toEqual({ id: 1, online: false, last_seen: 5 });
  });

  it.each([
    ['a string id', { id: '1', online: false, last_seen: 5 }],
    ['a missing last_seen', { id: 1, online: false }],
    ['a non-boolean online', { id: 1, online: 'yes', last_seen: 5 }],
    ['a fractional id', { id: 1.5, online: true, last_seen: 5 }],
    ['a negative last_seen', { id: 1, online: true, last_seen: -1 }],
    ['an array', [1, true, 5]],
    ['null', null],
    ['a raw string', 'device.status'],
  ])('rejects %s', (_name, data) => {
    expect(parseDeviceStatus(data)).toBeNull();
  });
});

describe('parseDeviceSummary', () => {
  it('accepts numbers and nulls', () => {
    expect(parseDeviceSummary(SUMMARY)).toEqual(SUMMARY);
  });

  it('keeps an anomaly alert with its facts', () => {
    const anomaly = alert(7, {
      kind: 'anomaly',
      value: 95,
      facts: { metric: 'cpu.usage', op: '>', sensitivity: 3, mean: 40, lo: 20, hi: 60, direction_both: true },
    });
    expect(parseAlert(anomaly)).toEqual(anomaly);
    expect(parseAlert({ ...anomaly, facts: { lo: '1' } })).toEqual({ ...anomaly, facts: null });
    expect(applyFiringEvent({ items: [], next_cursor: null }, 'alert.fired', anomaly).items).toEqual([anomaly]);
  });

  it('keeps only the known fields', () => {
    expect(parseDeviceSummary({ ...SUMMARY, extra: 'x' })).toEqual(SUMMARY);
  });

  it.each([
    ['a missing field (it would blank a live number)', { id: 2, cpu: 1.5, mem: null }],
    ['a string number', { ...SUMMARY, cpu: '1.5' }],
    ['a missing id', { ...SUMMARY, id: undefined }],
    ['a non-object', 42],
  ])('rejects %s', (_name, data) => {
    expect(parseDeviceSummary(data)).toBeNull();
  });
});

describe('parseMetrics', () => {
  it('keeps the well-formed samples and drops the rest', () => {
    expect(
      parseMetrics({
        ts: 9,
        samples: [
          { metric: 'cpu.usage', label: '', value: 3 },
          { metric: 1 },
          { metric: 'disk.usage', value: 4 },
          { metric: 'mem.usage', label: '', value: '5' },
          null,
        ],
      }),
    ).toEqual({ ts: 9, samples: [{ metric: 'cpu.usage', label: '', value: 3 }] });
  });

  it.each([
    ['a raw string', 'nope'],
    ['a missing ts', { samples: [] }],
    ['samples that are not an array', { ts: 9, samples: {} }],
  ])('rejects %s', (_name, data) => {
    expect(parseMetrics(data)).toBeNull();
  });
});

describe('parseProbe', () => {
  it('accepts a well-formed payload', () => {
    expect(parseProbe({ id: 3, ok: true, latency_ms: 12, checked_at: 7 })).toEqual({
      id: 3,
      ok: true,
      latency_ms: 12,
      checked_at: 7,
    });
  });

  it.each([
    ['only an id', { id: 3 }],
    ['a missing checked_at (it would reset the last check)', { id: 3, ok: true, latency_ms: 12 }],
    ['a string ok', { id: 3, ok: 'true', latency_ms: 12, checked_at: 7 }],
  ])('rejects %s', (_name, data) => {
    expect(parseProbe(data)).toBeNull();
  });
});

describe('parseAlert', () => {
  it('accepts a full alert, with or without facts and escalation', () => {
    expect(parseAlert(alert(4))).toEqual(alert(4));
    const rich = alert(5, {
      rule_id: null,
      device_id: 0,
      kind: 'probe',
      value: null,
      escalated_at: 99,
      facts: { probe_kind: 'http', probe_target: 'https://x.example', failures: 3 },
    });
    expect(parseAlert(rich)).toEqual(rich);
  });

  it('keeps only the known fields of the alert and its facts', () => {
    const parsed = parseAlert({ ...alert(6, { facts: { metric: 'cpu.usage', op: '>' } }), extra: 1 });
    expect(parsed).toEqual(alert(6, { facts: { metric: 'cpu.usage', op: '>' } }));
    expect(parseAlert({ ...alert(6), facts: { metric: 'cpu.usage', junk: true } })?.facts).toEqual({
      metric: 'cpu.usage',
    });
  });

  // Review M4: facts are only used to phrase the text; without them the app
  // shows the hub's detail. A bad facts value must not drop a resolve.
  it.each([
    ['a missing facts field', { ...alert(4), facts: undefined }],
    ['facts of the wrong type', { ...alert(4), facts: 'cpu' }],
    ['a fact of the wrong type', { ...alert(4), facts: { metric: 'cpu.usage', threshold: '90' } }],
    ['an unknown comparison', { ...alert(4), facts: { op: '>=' } }],
    ['facts that are an array', { ...alert(4), facts: [1] }],
  ])('keeps the alert with facts null for %s', (_name, data) => {
    expect(parseAlert(data)).toEqual(alert(4));
  });

  it.each([
    ['an unknown severity', { ...alert(4), severity: 'loud' }],
    ['an unknown kind', { ...alert(4), kind: 'weather' }],
    ['a missing device_name', { ...alert(4), device_name: undefined }],
    ['a string fired_at', { ...alert(4), fired_at: '1004' }],
    ['a non-integer escalated_at', { ...alert(4), escalated_at: 'soon' }],
    ['only the fields the brief checked', { id: 4, title: 'x', severity: 'warning', fired_at: 1 }],
  ])('rejects %s', (_name, data) => {
    expect(parseAlert(data)).toBeNull();
  });
});

describe('parseSnapshotNotice', () => {
  it('accepts the four snapshot kinds', () => {
    for (const kind of ['containers', 'smart', 'pools', 'services']) {
      expect(parseSnapshotNotice({ kind, updated_at: 5 })).toEqual({ kind, updated_at: 5 });
    }
  });

  it.each([
    ['a numeric kind', { kind: 3, updated_at: 5 }],
    ['an unknown kind', { kind: 'logs', updated_at: 5 }],
    ['a missing updated_at', { kind: 'smart' }],
  ])('rejects %s', (_name, data) => {
    expect(parseSnapshotNotice(data)).toBeNull();
  });
});

describe('recount', () => {
  it('counts never-connected devices as neither online nor offline', () => {
    const devices = [device(1), device(2, { status: 'offline', online: false }), device(3, { status: 'never', online: false })];
    expect(recount(overview([]).summary, devices)).toEqual({
      total: 3,
      online: 1,
      offline: 1,
      never_connected: 1,
      firing_alerts: 3,
      failing_probes: 1,
    });
  });
});

describe('overview reducers', () => {
  it('marks a device offline, clears its live numbers and recounts', () => {
    const before = overview([device(1), device(2)]);
    const after = applyDeviceStatus(before, { id: 1, online: false, last_seen: 50 });
    expect(after.devices[0]).toMatchObject({
      online: false,
      status: 'offline',
      last_seen: 50,
      cpu: null,
      mem: null,
      disk_max: null,
      rx_bps: null,
      tx_bps: null,
      uptime: null,
    });
    expect(after.summary).toMatchObject({ total: 2, online: 1, offline: 1, never_connected: 0, firing_alerts: 3 });
    expect(after.devices[1]).toBe(before.devices[1]);
  });

  it('brings a never-connected device online', () => {
    const after = applyDeviceStatus(overview([device(1, { status: 'never', online: false })]), {
      id: 1,
      online: true,
      last_seen: 9,
    });
    expect(after.devices[0].status).toBe('online');
    expect(after.summary).toMatchObject({ online: 1, never_connected: 0 });
  });

  it('returns the same overview when nothing changes', () => {
    const before = overview([device(1, { last_seen: 9 })]);
    expect(applyDeviceStatus(before, { id: 1, online: true, last_seen: 9 })).toBe(before);
    expect(applyDeviceSummary(before, { id: 1, cpu: 10, mem: 20, disk_max: 30, rx_bps: 100, tx_bps: 200 })).toBe(before);
  });

  it('ignores unknown devices', () => {
    const before = overview([device(1)]);
    expect(applyDeviceStatus(before, { id: 99, online: false, last_seen: 1 })).toBe(before);
    expect(applyDeviceSummary(before, { id: 99, cpu: 1, mem: 1, disk_max: 1, rx_bps: 1, tx_bps: 1 })).toBe(before);
  });

  it('updates the key numbers of a device', () => {
    const after = applyDeviceSummary(overview([device(1)]), {
      id: 1,
      cpu: 55,
      mem: 66,
      disk_max: 77,
      rx_bps: 1,
      tx_bps: 2,
    });
    expect(after.devices[0]).toMatchObject({ cpu: 55, mem: 66, disk_max: 77, rx_bps: 1, tx_bps: 2 });
  });

  it('does not put live numbers on a device that is not online (the hub never shows them)', () => {
    const before = overview([device(1, { status: 'offline', online: false, cpu: null })]);
    expect(applyDeviceSummary(before, { id: 1, cpu: 5, mem: 5, disk_max: 5, rx_bps: 5, tx_bps: 5 })).toBe(before);
  });
});

describe('applyMetrics', () => {
  const detail = {
    device: { id: 1 },
    latest: [
      { metric: 'cpu.usage', label: '', ts: 1, value: 5 },
      { metric: 'disk.usage', label: '/', ts: 1, value: 40 },
    ],
  } as unknown as DeviceDetail;

  it('replaces and adds latest values', () => {
    const after = applyMetrics(detail, {
      ts: 2,
      samples: [
        { metric: 'cpu.usage', label: '', value: 9 },
        { metric: 'disk.usage', label: '/data', value: 70 },
      ],
    });
    expect(after.latest).toEqual([
      { metric: 'cpu.usage', label: '', ts: 2, value: 9 },
      { metric: 'disk.usage', label: '/', ts: 1, value: 40 },
      { metric: 'disk.usage', label: '/data', ts: 2, value: 70 },
    ]);
    expect(after.device).toBe(detail.device);
  });

  it('returns the same detail without samples, with older samples or with the same values', () => {
    expect(applyMetrics(detail, { ts: 3, samples: [] })).toBe(detail);
    expect(applyMetrics(detail, { ts: 0, samples: [{ metric: 'cpu.usage', label: '', value: 99 }] })).toBe(detail);
    expect(applyMetrics(detail, { ts: 1, samples: [{ metric: 'cpu.usage', label: '', value: 5 }] })).toBe(detail);
  });
});

describe('applyProbeResult', () => {
  const list = {
    items: [
      { id: 3, last_ok: null, last_checked_at: 0 },
      { id: 4, last_ok: true, last_checked_at: 10 },
    ],
    next_cursor: null,
  } as unknown as ProbeList;

  it('stores the last result of the probe', () => {
    const after = applyProbeResult(list, { id: 3, ok: false, latency_ms: 0, checked_at: 77 });
    expect(after.items[0]).toMatchObject({ id: 3, last_ok: false, last_checked_at: 77 });
    expect(after.items[1]).toBe(list.items[1]);
  });

  it('ignores unknown probes, older results and repeats', () => {
    expect(applyProbeResult(list, { id: 9, ok: true, latency_ms: 1, checked_at: 1 })).toBe(list);
    expect(applyProbeResult(list, { id: 4, ok: false, latency_ms: 1, checked_at: 5 })).toBe(list);
    expect(applyProbeResult(list, { id: 4, ok: true, latency_ms: 1, checked_at: 10 })).toBe(list);
  });
});

describe('alert list reducers', () => {
  const list: AlertList = { items: [alert(2), alert(1)], next_cursor: null };

  it('puts a newly fired alert on top and replaces a known one', () => {
    expect(applyFiringEvent(list, 'alert.fired', alert(3)).items.map((a) => a.id)).toEqual([3, 2, 1]);
    const again = applyFiringEvent(list, 'alert.fired', alert(1, { title: 'changed' }));
    expect(again.items.map((a) => a.title)).toEqual(['alert 2', 'changed']);
  });

  it('does not add a fired event for an alert that is already resolved', () => {
    expect(applyFiringEvent(list, 'alert.fired', alert(3, { resolved_at: 5 }))).toBe(list);
  });

  it('removes a resolved alert', () => {
    expect(applyFiringEvent(list, 'alert.resolved', alert(2, { resolved_at: 9 })).items.map((a) => a.id)).toEqual([1]);
    expect(applyFiringEvent(list, 'alert.resolved', alert(7))).toBe(list);
  });

  it('ignores other events', () => {
    expect(applyFiringEvent(list, 'alert.acked', alert(3))).toBe(list);
  });

  it('replaces an acknowledged alert in place', () => {
    const acked = replaceAlert(list, alert(1, { acked_by: 'ops' }));
    expect(acked.items[1].acked_by).toBe('ops');
    expect(acked.items[0]).toBe(list.items[0]);
    expect(replaceAlert(list, alert(42))).toBe(list);
  });

  it('returns the same list when the alert did not change', () => {
    expect(replaceAlert(list, alert(1))).toBe(list);
    expect(applyFiringEvent(list, 'alert.fired', alert(2))).toBe(list);
  });
});
