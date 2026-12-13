import type { FetchLike } from '@/api/client';
import { mobileToken, widgetToken } from '@/test/fixtures';

import { fetchSummary, parseSummary } from '../summary';

function fetchReturning(status: number, body: unknown): jest.MockedFunction<FetchLike> {
  return jest.fn<ReturnType<FetchLike>, Parameters<FetchLike>>(async () => ({
    status,
    headers: { get: () => null },
    text: async () => (typeof body === 'string' ? body : JSON.stringify(body)),
  }));
}

const WGT = widgetToken('x');

const BODY = {
  at: 1,
  hub_name: 'home',
  counts: { online: 1, offline: 0, firing: 0, probes_down: 0 },
  devices: [],
  top_alert: null,
};

describe('fetchSummary', () => {
  it('uses the widget token and asks for at most four devices', async () => {
    const f = fetchReturning(200, BODY);
    const result = await fetchSummary('https://hub.example.com/', WGT, [1, 2, 3, 4, 5], f);
    expect(result).toEqual({ kind: 'ok', summary: BODY });
    expect(f).toHaveBeenCalledTimes(1);
    const [url, init] = f.mock.calls[0];
    expect(url).toBe('https://hub.example.com/api/v1/mobile/summary?devices=1%2C2%2C3%2C4');
    expect(init.method).toBe('GET');
    // A redirect fails instead of carrying the widget token anywhere else (review M3).
    expect(init.redirect).toBe('error');
    expect(init.headers.Authorization).toBe(`Bearer ${WGT}`);
  });

  it('omits the query without devices', async () => {
    const f = fetchReturning(200, BODY);
    await fetchSummary('https://hub.example.com', WGT, [], f);
    expect(f.mock.calls[0][0]).toBe('https://hub.example.com/api/v1/mobile/summary');
  });

  it('sends only valid, distinct device ids', async () => {
    const f = fetchReturning(200, BODY);
    await fetchSummary('https://hub.example.com', WGT, [3, 3, -1, 1.5, 0, 7], f);
    expect(f.mock.calls[0][0]).toBe('https://hub.example.com/api/v1/mobile/summary?devices=3%2C7');
  });

  it('separates a revoked token from other failures', async () => {
    const unauthorized = { error: { code: 'unauthorized', message: 'no' } };
    await expect(fetchSummary('https://h', WGT, [], fetchReturning(401, unauthorized))).resolves.toEqual({
      kind: 'unauthorized',
    });
    await expect(fetchSummary('https://h', WGT, [], fetchReturning(500, {}))).resolves.toEqual({ kind: 'error' });
    const offline: FetchLike = async () => {
      throw new Error('offline');
    };
    await expect(fetchSummary('https://h', WGT, [], offline)).resolves.toEqual({ kind: 'error' });
  });

  it('never sends anything but a widget token', async () => {
    for (const token of [mobileToken(), '', 'ovp_wgt_short', `${WGT}x`]) {
      const f = fetchReturning(200, BODY);
      await expect(fetchSummary('https://h', token, [], f)).resolves.toEqual({ kind: 'unauthorized' });
      expect(f).not.toHaveBeenCalled();
    }
  });

  it('treats a body that is not a summary as an error', async () => {
    await expect(fetchSummary('https://h', WGT, [], fetchReturning(200, '<html>login</html>'))).resolves.toEqual({
      kind: 'error',
    });
    await expect(fetchSummary('https://h', WGT, [], fetchReturning(200, { ...BODY, counts: null }))).resolves.toEqual({
      kind: 'error',
    });
  });
});

describe('parseSummary', () => {
  const FULL = {
    at: 1_790_000_000_000,
    hub_name: 'home',
    counts: { online: 12, offline: 1, firing: 2, probes_down: 0 },
    devices: [{ id: 1, name: 'nas', online: true, status: 'online', cpu: 12.5, mem: 48.1, disk_max: 71 }],
    top_alert: { id: 9, severity: 'critical', title: 'nas offline', fired_at: 1_789_999_000_000 },
  };

  it('accepts the documented shape', () => {
    expect(parseSummary(FULL)).toEqual(FULL);
  });

  it('keeps only the documented fields', () => {
    const extra = {
      ...FULL,
      last_ip: '203.0.113.7',
      devices: [{ ...FULL.devices[0], last_ip: '203.0.113.7', params: { headers: { Authorization: 'x' } } }],
      top_alert: { ...FULL.top_alert, message: 'details', device_ip: '203.0.113.7' },
      counts: { ...FULL.counts, extra: 1 },
    };
    const parsed = parseSummary(extra);
    expect(parsed).toEqual(FULL);
    expect(JSON.stringify(parsed)).not.toMatch(/203\.0\.113|Authorization|details|extra/);
  });

  it('rejects damaged values', () => {
    const bad: unknown[] = [
      null,
      'x',
      [],
      { ...FULL, at: 'now' },
      { ...FULL, hub_name: 3 },
      { ...FULL, counts: { ...FULL.counts, online: -1 } },
      { ...FULL, counts: { ...FULL.counts, firing: 1.5 } },
      { ...FULL, devices: 'nas' },
      { ...FULL, devices: [{ ...FULL.devices[0], online: 'yes' }] },
      { ...FULL, devices: [{ ...FULL.devices[0], cpu: '12' }] },
      { ...FULL, devices: [{ ...FULL.devices[0], id: 0 }] },
      { ...FULL, devices: [{ ...FULL.devices[0], status: 'unknown' }] },
      // status and online must agree.
      { ...FULL, devices: [{ ...FULL.devices[0], status: 'never' }] },
      { ...FULL, devices: [{ ...FULL.devices[0], online: false }] },
      { ...FULL, top_alert: { ...FULL.top_alert, severity: 'fatal' } },
      { ...FULL, top_alert: { ...FULL.top_alert, title: null } },
      { ...FULL, top_alert: undefined },
    ];
    for (const value of bad) expect(parseSummary(value)).toBeNull();
  });

  it('reads the three-way device status and falls back to online without it', () => {
    const never = { ...FULL.devices[0], id: 2, online: false, status: 'never', cpu: null, mem: null, disk_max: null };
    expect(parseSummary({ ...FULL, devices: [never] })?.devices[0].status).toBe('never');
    const { status: _status, ...old } = never;
    expect(parseSummary({ ...FULL, devices: [old] })?.devices[0].status).toBe('offline');
    const { status: _s, ...oldOnline } = FULL.devices[0];
    expect(parseSummary({ ...FULL, devices: [oldOnline] })?.devices[0].status).toBe('online');
  });

  it('keeps at most four devices and shortens long texts', () => {
    const many = {
      ...FULL,
      hub_name: 'h'.repeat(500),
      devices: [1, 2, 3, 4, 5, 6].map((id) => ({ ...FULL.devices[0], id, name: 'n'.repeat(500) })),
      top_alert: { ...FULL.top_alert, title: 't'.repeat(500) },
    };
    const parsed = parseSummary(many);
    expect(parsed?.devices).toHaveLength(4);
    expect(parsed?.devices[0].name.length).toBeLessThanOrEqual(64);
    expect(parsed?.hub_name.length).toBeLessThanOrEqual(64);
    expect(parsed?.top_alert?.title.length).toBeLessThanOrEqual(80);
  });

  it('drops control characters from texts', () => {
    const parsed = parseSummary({ ...FULL, top_alert: { ...FULL.top_alert, title: 'a\u0000b\u202ec\nd' } });
    expect(parsed?.top_alert?.title).toBe('abc d');
    const invisible = parseSummary({ ...FULL, hub_name: 'h\u200bo\u200d\u2060\ufeffm\u061ce' });
    expect(invisible?.hub_name).toBe('home');
  });
});
