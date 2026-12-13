import { dehydrate, hashKey, hydrate, QueryClient } from '@tanstack/react-query';
import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';
import { AccessibilityInfo } from 'react-native';

import { hubQueryKey } from '@/api/query';
import type { Alert, Role } from '@/api/types';
import { keys } from '@/data/keys';
import { mergeLive } from '@/data/liveCache';
import { cacheOwner, stampOwner } from '@/data/owner';
import { useHubs } from '@/stores/hubs';
import { fakeResponse, newHub } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';
import { resetTestState, seedHub, testQueryClient } from '@/test/fakeHub';

import AlertDetailScreen from '../AlertDetailScreen';

jest.mock('expo-router', () => ({
  Stack: { Screen: () => null },
  router: { push: jest.fn(), back: jest.fn(), replace: jest.fn(), canGoBack: jest.fn(() => true) },
  useLocalSearchParams: jest.fn(() => ({ id: '9' })),
  useIsFocused: () => true,
}));
jest.mock('@/api/useHubStream', () => ({ useHubStream: jest.fn(() => 'open') }));

const { router, useLocalSearchParams } = jest.requireMock('expo-router') as {
  router: Record<'push' | 'back' | 'replace' | 'canGoBack', jest.Mock>;
  useLocalSearchParams: jest.Mock;
};
const { useHubStream } = jest.requireMock('@/api/useHubStream') as { useHubStream: jest.Mock };

const NOW = Date.now();

const FIRING: Alert = {
  id: 9,
  rule_id: 1,
  device_id: 4,
  device_name: 'nas',
  key: 'k',
  kind: 'metric',
  severity: 'warning',
  title: 'Disk almost full',
  detail: 'hub english text',
  value: 97,
  fired_at: NOW - 3_600_000,
  resolved_at: null,
  last_notified_at: 0,
  acked_by: '',
  acked_at: null,
  facts: { metric: 'disk.usage', label: '/', op: '>', threshold: 90, duration_sec: 60 },
};

async function open(role: Role, language: 'en' | 'zh-CN' = 'en') {
  const fake = await seedHub(
    {
      'GET /api/v1/alerts/9': { body: FIRING },
      'POST /api/v1/alerts/9/ack': { body: { ...FIRING, acked_by: 'ops', acked_at: NOW } },
    },
    { role },
  );
  await renderWithProviders(<AlertDetailScreen />, { queryClient: testQueryClient(), language });
  return fake;
}

let announce: jest.SpyInstance;

afterEach(() => {
  announce.mockRestore();
});

beforeEach(async () => {
  await resetTestState();
  announce = jest.spyOn(AccessibilityInfo, 'announceForAccessibilityWithOptions').mockImplementation(() => {});
  router.canGoBack.mockReturnValue(true);
  useHubStream.mockClear();
  useLocalSearchParams.mockReturnValue({ id: '9' });
});

describe('AlertDetailScreen', () => {
  it('shows the alert from GET /api/v1/alerts/{id} and links to the device', async () => {
    const fake = await open('viewer');
    expect(await screen.findByText('Disk almost full')).toBeOnTheScreen();
    expect(screen.getByText('disk.usage{/} = 97 (threshold > 90 for 60 s)')).toBeOnTheScreen();
    expect(screen.queryByText('hub english text')).toBeNull();
    expect(screen.getByText('Firing')).toBeOnTheScreen();
    expect(screen.getByText('Only operators and administrators can acknowledge alerts.')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: 'Acknowledge' })).toBeNull();
    expect(fake.requests.map((r) => r.path)).toEqual(['/api/v1/alerts/9']);
    await fireEvent.press(screen.getByText('nas'));
    expect(router.push).toHaveBeenCalledWith('/device/4');
  });

  it('phrases the alert text in Chinese', async () => {
    await open('viewer', 'zh-CN');
    expect(await screen.findByText('disk.usage{/} 当前为 97（阈值 > 90，持续 60 秒）')).toBeOnTheScreen();
  });

  it('shows the hub text for an alert without facts', async () => {
    const fake = await open('viewer');
    await screen.findByText('Disk almost full');
    await screen.unmount();
    fake.setRoute('GET /api/v1/alerts/9', { body: { ...FIRING, facts: null } });
    await renderWithProviders(<AlertDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('hub english text')).toBeOnTheScreen();
  });

  it('acknowledges for operators', async () => {
    await open('operator');
    await fireEvent.press(await screen.findByRole('button', { name: 'Acknowledge' }));
    expect(await screen.findByText('ops')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: 'Acknowledge' })).toBeNull();
    await waitFor(() => expect(announce).toHaveBeenCalledWith('Acknowledged by ops', expect.objectContaining({ queue: true })));
  });

  it('leaves the screen when acknowledging finds the alert gone (404)', async () => {
    const fake = await open('operator');
    fake.setRoute('POST /api/v1/alerts/9/ack', { status: 404, body: { error: { code: 'not_found', message: 'x' } } });
    await fireEvent.press(await screen.findByRole('button', { name: 'Acknowledge' }));
    await waitFor(() => expect(announce).toHaveBeenCalledWith('This alert no longer exists on the server.', expect.objectContaining({ queue: true, priority: 'high' })));
    // Leaving first, then the announcement, so the screen change does not cut it off.
    expect(router.back).toHaveBeenCalled();
    expect(router.back.mock.invocationCallOrder[0]).toBeLessThan(announce.mock.invocationCallOrder[0]);
  });

  it('goes to the alert list instead when there is nothing to go back to', async () => {
    router.canGoBack.mockReturnValue(false);
    const fake = await open('operator');
    fake.setRoute('POST /api/v1/alerts/9/ack', { status: 404, body: { error: { code: 'not_found', message: 'x' } } });
    await fireEvent.press(await screen.findByRole('button', { name: 'Acknowledge' }));
    await waitFor(() => expect(router.replace).toHaveBeenCalledWith('/alerts'));
    expect(router.back).not.toHaveBeenCalled();
  });

  it('follows the alert live: a resolve from the stream shows at once', async () => {
    await open('viewer');
    await screen.findByText('Disk almost full');
    const onEvent = useHubStream.mock.calls[useHubStream.mock.calls.length - 1][1] as (e: unknown) => void;
    expect(useHubStream).toHaveBeenCalledWith(['alerts'], expect.any(Function));
    await act(async () => onEvent({ event: 'alert.resolved', data: { ...FIRING, resolved_at: NOW } }));
    expect(await screen.findByText('Resolved')).toBeOnTheScreen();
    expect(screen.queryByText('Only operators and administrators can acknowledge alerts.')).toBeNull();
  });

  it('says when the alert does not exist', async () => {
    useLocalSearchParams.mockReturnValue({ id: '77' });
    await open('viewer');
    expect(await screen.findByText('This alert does not exist on the server.')).toBeOnTheScreen();
  });

  it('says so for an id that is not a number', async () => {
    useLocalSearchParams.mockReturnValue({ id: 'abc' });
    const fake = await open('viewer');
    expect(await screen.findByText('This alert does not exist on the server.')).toBeOnTheScreen();
    expect(fake.requests).toHaveLength(0);
  });
});

// P4-s: the notification's "Review & acknowledge" opens this screen with
// review=ack. Nothing is posted until the user presses Acknowledge here, and
// the text shown is the hub's own alert, never the push's.
describe('AlertDetailScreen opened to review an acknowledgement (P4-s)', () => {
  beforeEach(() => {
    useLocalSearchParams.mockReturnValue({ id: '9', review: 'ack' });
  });

  it('shows the hub alert and asks before acknowledging', async () => {
    const fake = await open('operator');
    expect(await screen.findByText('Acknowledge this alert on Home?')).toBeOnTheScreen();
    expect(screen.getByText('Disk almost full')).toBeOnTheScreen();
    expect(screen.getByText('disk.usage{/} = 97 (threshold > 90 for 60 s)')).toBeOnTheScreen();
    expect(fake.requests.map((r) => `${r.method} ${r.path}`)).toEqual(['GET /api/v1/alerts/9']);
    await fireEvent.press(screen.getByRole('button', { name: 'Acknowledge' }));
    await waitFor(() => expect(fake.requests.map((r) => `${r.method} ${r.path}`)).toContain('POST /api/v1/alerts/9/ack'));
    expect(await screen.findByText('ops')).toBeOnTheScreen();
    expect(screen.queryByText('Acknowledge this alert on Home?')).toBeNull();
  });

  it('says so when the alert is already acknowledged', async () => {
    const fake = await open('operator');
    fake.setRoute('GET /api/v1/alerts/9', { body: { ...FIRING, acked_by: 'ops', acked_at: NOW } });
    await screen.unmount();
    await renderWithProviders(<AlertDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('This alert was already acknowledged by ops.')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: 'Acknowledge' })).toBeNull();
  });

  it('says so when the alert is already resolved', async () => {
    const fake = await open('operator');
    fake.setRoute('GET /api/v1/alerts/9', { body: { ...FIRING, resolved_at: NOW } });
    await screen.unmount();
    await renderWithProviders(<AlertDetailScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('This alert is already resolved. There is nothing to acknowledge.')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: 'Acknowledge' })).toBeNull();
  });

  it('tells a viewer that only operators can acknowledge', async () => {
    const fake = await open('viewer');
    await screen.findByText('Disk almost full');
    expect(screen.queryByText('Acknowledge this alert on Home?')).toBeNull();
    expect(screen.getAllByText('Only operators and administrators can acknowledge alerts.').length).toBeGreaterThan(0);
    expect(fake.requests.map((r) => r.method)).toEqual(['GET']);
  });

  it('asks in Chinese', async () => {
    await open('operator', 'zh-CN');
    expect(await screen.findByText('确认 Home 上的这条告警？')).toBeOnTheScreen();
  });

  it('asks only on a copy fetched now, not on a cached one the hub did not confirm', async () => {
    const fake = await seedHub(
      { 'GET /api/v1/alerts/9': { status: 500, body: { error: { code: 'internal', message: 'x' } } } },
      { role: 'operator' },
    );
    const client = testQueryClient();
    client.setQueryData(hubQueryKey(fake.hub.id, ...keys.alert(9)), FIRING);
    await renderWithProviders(<AlertDetailScreen />, { queryClient: client });
    expect(await screen.findByText('Disk almost full')).toBeOnTheScreen();
    await waitFor(() => expect(fake.requests.map((r) => r.path)).toContain('/api/v1/alerts/9'));
    await act(async () => {});
    expect(screen.queryByText('Acknowledge this alert on Home?')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Acknowledge' })).toBeNull();
  });

  // Held GETs are always let go, so a failing test cannot leave one hanging.
  const held: (() => void)[] = [];
  afterEach(() => {
    for (const release of held.splice(0)) release();
  });

  /** Holds GET /api/v1/alerts/9 until release() (the screen's own fetch). */
  function holdGet(fake: Awaited<ReturnType<typeof seedHub>>) {
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    held.push(release);
    const real = fake.fetch.getMockImplementation()!;
    fake.fetch.mockImplementation(async (url: string, init: { method: string; body?: string }) => {
      if (init.method === 'GET' && url.endsWith('/api/v1/alerts/9')) {
        await gate;
        return fakeResponse(200, FIRING);
      }
      return real(url, init);
    });
    return () => act(async () => release());
  }

  it('waits for its own GET when a cache restore lands after mount', async () => {
    const fake = await seedHub({ 'GET /api/v1/alerts/9': { body: FIRING } }, { role: 'operator' });
    const release = holdGet(fake);
    const client = testQueryClient();
    await renderWithProviders(<AlertDetailScreen />, { queryClient: client });
    // PersistQueryClientProvider restoring the disk copy after the screen mounted.
    const stored = new QueryClient();
    stored.setQueryData(hubQueryKey(fake.hub.id, ...keys.alert(9)), FIRING, { updatedAt: Date.now() - 60_000 });
    await act(async () => hydrate(client, dehydrate(stored)));
    // Its unobserved query would otherwise keep a 5-minute garbage-collection
    // timer alive after the test, and Jest's worker with it.
    stored.clear();
    expect(await screen.findByText('Disk almost full')).toBeOnTheScreen();
    expect(screen.queryByText('Acknowledge this alert on Home?')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Acknowledge' })).toBeNull();
    await release();
    expect(await screen.findByText('Acknowledge this alert on Home?')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: 'Acknowledge' })).toBeOnTheScreen();
  });

  it('waits for its own GET when a live update patches a cached copy first', async () => {
    const fake = await seedHub({ 'GET /api/v1/alerts/9': { body: FIRING } }, { role: 'operator' });
    const release = holdGet(fake);
    const client = testQueryClient();
    const key = hubQueryKey(fake.hub.id, ...keys.alert(9));
    // A copy restored from disk for this hub user (data/persist.ts stamps its owner).
    client.setQueryData(key, FIRING, { updatedAt: Date.now() - 60_000 });
    stampOwner(hashKey(key), fake.hub.id, cacheOwner(fake.hub));
    await renderWithProviders(<AlertDetailScreen />, { queryClient: client });
    expect(await screen.findByText('Disk almost full')).toBeOnTheScreen();
    let merged = false;
    await act(async () => {
      merged = mergeLive<Alert>(client, fake.hub.id, keys.alert(9), (old) => ({ ...old, value: 98 }));
    });
    expect(merged).toBe(true);
    expect(await screen.findByText('98')).toBeOnTheScreen();
    expect(screen.queryByText('Acknowledge this alert on Home?')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Acknowledge' })).toBeNull();
    await release();
    expect(await screen.findByText('Acknowledge this alert on Home?')).toBeOnTheScreen();
  });

  it('stays with the hub it was opened for', async () => {
    await open('operator');
    await fireEvent.press(await screen.findByRole('button', { name: 'Acknowledge' }));
    expect(await screen.findByText('ops')).toBeOnTheScreen();
    // A later notification switches to another hub while this screen stays in the stack.
    await act(async () => {
      await useHubs.getState().addHub({ ...newHub('https://other.example.com', 'b'), name: 'Other' });
    });
    await waitFor(() => expect(screen.queryByText('ops')).toBeNull());
    expect(await screen.findByText('Disk almost full')).toBeOnTheScreen();
    expect(screen.queryByText('Acknowledge this alert on Other?')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Acknowledge' })).toBeNull();
  });

  it('shows no review prompt without review=ack', async () => {
    useLocalSearchParams.mockReturnValue({ id: '9', review: 'yes' });
    await open('operator');
    await screen.findByText('Disk almost full');
    expect(screen.queryByText('Acknowledge this alert on Home?')).toBeNull();
  });
});
