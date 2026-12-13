import { apiForHub } from '@/api/session';
import { queryParams, resetTestState, seedHub } from '@/test/fakeHub';

import {
  ackAlert,
  fetchAlert,
  fetchAlerts,
  fetchAllProbes,
  fetchDeviceAlerts,
  fetchMetrics,
  fetchProbeHistory,
  fetchSnapshot,
  nextCursor,
} from '../fetchers';

beforeEach(async () => {
  await resetTestState();
});

describe('fetchers', () => {
  it('repeats metric names, keeps an empty label and sends the window', async () => {
    const fake = await seedHub({ 'GET /api/v1/devices/7/metrics': { body: { from: 1, to: 2, series: [] } } });
    await fetchMetrics(apiForHub(fake.hub), 7, {
      metrics: ['net.rx_bps', 'net.tx_bps'],
      from: 1000,
      to: 2000,
      label: '',
    });
    const { query } = fake.requests[0];
    expect(queryParams(query, 'metric')).toEqual(['net.rx_bps', 'net.tx_bps']);
    expect(queryParams(query, 'label')).toEqual(['']);
    expect(queryParams(query, 'from')).toEqual(['1000']);
    expect(queryParams(query, 'to')).toEqual(['2000']);
  });

  it('omits the label when every label is wanted', async () => {
    const fake = await seedHub({ 'GET /api/v1/devices/7/metrics': { body: { from: 1, to: 2, series: [] } } });
    await fetchMetrics(apiForHub(fake.hub), 7, { metrics: ['disk.usage'], from: 1, to: 2 });
    expect(queryParams(fake.requests[0].query, 'label')).toEqual([]);
  });

  it('pages alerts with a cursor only when there is one', async () => {
    const fake = await seedHub({ 'GET /api/v1/alerts': { body: { items: [], next_cursor: null } } });
    const api = apiForHub(fake.hub);
    await fetchAlerts(api, { state: 'resolved', limit: 50, cursor: null });
    await fetchAlerts(api, { state: 'resolved', limit: 50, cursor: 'abc' });
    expect(queryParams(fake.requests[0].query, 'cursor')).toEqual([]);
    expect(queryParams(fake.requests[1].query, 'cursor')).toEqual(['abc']);
    expect(queryParams(fake.requests[1].query, 'state')).toEqual(['resolved']);
  });

  it('asks for the recent alerts of one device', async () => {
    const fake = await seedHub({ 'GET /api/v1/alerts': { body: { items: [], next_cursor: null } } });
    await fetchDeviceAlerts(apiForHub(fake.hub), 12);
    const { query } = fake.requests[0];
    expect(queryParams(query, 'device')).toEqual(['12']);
    expect(queryParams(query, 'state')).toEqual(['all']);
    expect(queryParams(query, 'limit')).toEqual(['5']);
  });

  // P4-f: alert detail and push-open read one alert, they do not scan lists.
  it('reads a single alert by id', async () => {
    const fake = await seedHub({ 'GET /api/v1/alerts/42': { body: { id: 42 } } });
    await expect(fetchAlert(apiForHub(fake.hub), 42)).resolves.toEqual({ id: 42 });
    expect(fake.requests).toHaveLength(1);
    expect(fake.requests[0]).toMatchObject({ method: 'GET', path: '/api/v1/alerts/42', query: '' });
  });

  it('acknowledges with a POST', async () => {
    const fake = await seedHub({ 'POST /api/v1/alerts/9/ack': { body: { id: 9 } } });
    await expect(ackAlert(apiForHub(fake.hub), 9)).resolves.toEqual({ id: 9 });
    expect(fake.requests[0].method).toBe('POST');
  });

  it('uses the probe, history and snapshot paths', async () => {
    const fake = await seedHub({
      'GET /api/v1/probes': { body: { items: [], next_cursor: null } },
      'GET /api/v1/probes/3/history': { body: { probe_id: 3, from: 1, to: 2, resolution: '1h', points: [] } },
      'GET /api/v1/devices/7/snapshots/smart': { body: { kind: 'smart', updated_at: 1, data: { disks: [] } } },
    });
    const api = apiForHub(fake.hub);
    await fetchAllProbes(api);
    await fetchProbeHistory(api, 3, 10, 20);
    await fetchSnapshot(api, 7, 'smart');
    expect(queryParams(fake.requests[0].query, 'runner')).toEqual(['all']);
    expect(queryParams(fake.requests[1].query, 'from')).toEqual(['10']);
    expect(fake.requests[2].path).toBe('/api/v1/devices/7/snapshots/smart');
  });
});

describe('nextCursor', () => {
  it('treats an empty string and null as the last page', () => {
    expect(nextCursor('')).toBeNull();
    expect(nextCursor(null)).toBeNull();
    expect(nextCursor(undefined)).toBeNull();
    expect(nextCursor('c2')).toBe('c2');
  });
});
