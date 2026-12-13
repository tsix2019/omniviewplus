import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';
import { AccessibilityInfo } from 'react-native';

import type { Alert, Role } from '@/api/types';
import { useHubs } from '@/stores/hubs';
import { renderWithProviders } from '@/test/render';
import { fakeResponse } from '@/test/fixtures';
import { queryParams, resetTestState, seedHub, testQueryClient, type FakeRequest } from '@/test/fakeHub';

import AlertsScreen from '../AlertsScreen';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), navigate: jest.fn(), back: jest.fn() },
  useIsFocused: () => true,
}));
jest.mock('@/api/useHubStream', () => ({ useHubStream: jest.fn(() => 'open') }));

const { router } = jest.requireMock('expo-router') as { router: Record<'push', jest.Mock> };
const { useHubStream } = jest.requireMock('@/api/useHubStream') as { useHubStream: jest.Mock };

const NOW = Date.now();

function alert(id: number, patch: Partial<Alert> = {}): Alert {
  return {
    id,
    rule_id: 1,
    device_id: 4,
    device_name: 'nas',
    key: `k${id}`,
    kind: 'metric',
    severity: 'critical',
    title: `Alert ${id}`,
    detail: 'hub english text',
    value: 97,
    fired_at: NOW - 60_000,
    resolved_at: null,
    last_notified_at: 0,
    acked_by: '',
    acked_at: null,
    facts: { metric: 'disk.usage', label: '/', op: '>', threshold: 90 },
    ...patch,
  };
}

function alertsRoute(request: FakeRequest) {
  const state = queryParams(request.query, 'state')[0];
  const cursor = queryParams(request.query, 'cursor')[0];
  if (state === 'firing') return { body: { items: [alert(9)], next_cursor: null } };
  if (cursor === 'c2') return { body: { items: [alert(2, { resolved_at: NOW - 5_000 })], next_cursor: null } };
  return { body: { items: [alert(3, { resolved_at: NOW - 1_000, severity: 'info' })], next_cursor: 'c2' } };
}

const ME_VIEWER = { user: { id: 1, username: 'admin', role: 'viewer' }, via_token: true, read_only: false };

async function open(role: Role = 'operator', language: 'en' | 'zh-CN' = 'en') {
  const fake = await seedHub(
    {
      'GET /api/v1/alerts': alertsRoute,
      'POST /api/v1/alerts/9/ack': { body: alert(9, { acked_by: 'admin', acked_at: NOW }) },
      'GET /api/v1/me': { body: ME_VIEWER },
    },
    { role },
  );
  await renderWithProviders(<AlertsScreen />, { queryClient: testQueryClient(), language });
  await screen.findByText('Alert 9');
  return fake;
}

function streamHandler(): (e: unknown) => void {
  return useHubStream.mock.calls[useHubStream.mock.calls.length - 1][1] as (e: unknown) => void;
}

let announce: jest.SpyInstance;

beforeEach(async () => {
  await resetTestState();
  useHubStream.mockClear();
  announce = jest.spyOn(AccessibilityInfo, 'announceForAccessibilityWithOptions').mockImplementation(() => {});
});

afterEach(() => {
  announce.mockRestore();
});

function rowLabel(id: number): string {
  return String(screen.getByTestId(`alert-row-${id}`).props.accessibilityLabel);
}

describe('AlertsScreen', () => {
  it('lists firing alerts with their severity and localized text, and opens one', async () => {
    const fake = await open();
    expect(screen.getByText('Critical')).toBeOnTheScreen();
    expect(screen.getByText('disk.usage{/} = 97 (threshold > 90)')).toBeOnTheScreen();
    expect(screen.queryByText('hub english text')).toBeNull();
    expect(useHubStream).toHaveBeenCalledWith(['alerts'], expect.any(Function));
    expect(queryParams(fake.requests[0].query, 'limit')).toEqual(['200']);
    await fireEvent.press(screen.getByTestId('alert-row-9'));
    expect(router.push).toHaveBeenCalledWith('/alert/9');
  });

  it('phrases alert text in Chinese', async () => {
    await open('operator', 'zh-CN');
    expect(screen.getByText('disk.usage{/} 当前为 97（阈值 > 90）')).toBeOnTheScreen();
  });

  it('acknowledges by swiping for operators, showing it at once', async () => {
    const fake = await open('operator');
    await fireEvent.press(screen.getByRole('button', { name: 'Acknowledge' }));
    expect(await screen.findByText('Acknowledged by admin')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: 'Acknowledge' })).toBeNull();
    expect(fake.requests.some((r) => r.method === 'POST' && r.path === '/api/v1/alerts/9/ack')).toBe(true);
  });

  it('reads the acknowledgement as part of the row and announces it once the hub confirms', async () => {
    await open('operator');
    expect(rowLabel(9)).not.toContain('Acknowledged');
    const before = screen.getByTestId('alert-row-9');
    await fireEvent(before, 'accessibilityAction', { nativeEvent: { actionName: 'ack' } });
    await waitFor(() => expect(rowLabel(9)).toContain('Acknowledged by admin'));
    // The same row, not a new one: a screen reader's focus stays on it.
    expect(screen.getByTestId('alert-row-9')).toBe(before);
    await waitFor(() => expect(announce).toHaveBeenCalledWith('Acknowledged by admin', expect.objectContaining({ queue: true })));
  });

  it('joins the spoken row with the language pack separator', async () => {
    await open('operator', 'zh-CN');
    expect(rowLabel(9)).toContain('，disk.usage{/} 当前为 97（阈值 > 90）');
  });

  it('keeps the failure of an earlier acknowledgement when a later one succeeds', async () => {
    const fake = await seedHub({
      'GET /api/v1/alerts': { body: { items: [alert(9), alert(10)], next_cursor: null } },
      'POST /api/v1/alerts/10/ack': { body: alert(10, { acked_by: 'admin', acked_at: NOW }) },
    });
    await renderWithProviders(<AlertsScreen />, { queryClient: testQueryClient() });
    await screen.findByText('Alert 9');
    let release: () => void = () => {};
    const failed = { error: { code: 'internal', message: 'x' } };
    fake.fetch.mockImplementationOnce(
      () => new Promise((resolve) => (release = () => resolve(fakeResponse(500, failed)))),
    );
    const [first, second] = screen.getAllByRole('button', { name: 'Acknowledge' });
    await fireEvent.press(first);
    await fireEvent.press(second);
    await waitFor(() => expect(rowLabel(10)).toContain('Acknowledged by admin'));
    await act(async () => release());
    expect(await screen.findByText('Could not acknowledge the alert')).toBeOnTheScreen();
    // The rollback and the banner reach the screen on separate ticks.
    await waitFor(() => expect(rowLabel(9)).not.toContain('Acknowledged'));
  });

  it('offers acknowledging as an accessibility action', async () => {
    const fake = await open('admin');
    const row = screen.getByTestId('alert-row-9');
    expect(row.props.accessibilityActions).toEqual([{ name: 'ack', label: 'Acknowledge' }]);
    await fireEvent(row, 'accessibilityAction', { nativeEvent: { actionName: 'ack' } });
    await waitFor(() => expect(fake.requests.some((r) => r.path === '/api/v1/alerts/9/ack')).toBe(true));
  });

  it('does not offer acknowledging to viewers', async () => {
    await open('viewer');
    expect(screen.queryByRole('button', { name: 'Acknowledge' })).toBeNull();
    expect(screen.getByTestId('alert-row-9').props.accessibilityActions).toBeUndefined();
  });

  it('rolls back a refused acknowledgement, reports it and refreshes the role on 403', async () => {
    const fake = await open('operator');
    fake.setRoute('POST /api/v1/alerts/9/ack', { status: 403, body: { error: { code: 'forbidden', message: 'x' } } });
    await fireEvent.press(screen.getByRole('button', { name: 'Acknowledge' }));
    expect(await screen.findByText('Could not acknowledge the alert')).toBeOnTheScreen();
    expect(screen.getByText('Your account is not allowed to do this.')).toBeOnTheScreen();
    await waitFor(() => expect(screen.queryByText('Acknowledged by admin')).toBeNull());
    // The hub said viewer: acknowledging is hidden from now on.
    await waitFor(() => expect(useHubs.getState().hubs[0].user.role).toBe('viewer'));
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Acknowledge' })).toBeNull());
  });

  it('says the alert no longer exists on 404 and refetches the list', async () => {
    const fake = await open('operator');
    fake.setRoute('POST /api/v1/alerts/9/ack', { status: 404, body: { error: { code: 'not_found', message: 'x' } } });
    fake.setRoute('GET /api/v1/alerts', { body: { items: [], next_cursor: null } });
    await fireEvent.press(screen.getByRole('button', { name: 'Acknowledge' }));
    expect(await screen.findByText('This alert no longer exists on the server.')).toBeOnTheScreen();
    expect(announce).toHaveBeenCalledWith('This alert no longer exists on the server.', expect.objectContaining({ queue: true }));
    expect(screen.queryByText('Could not acknowledge the alert')).toBeNull();
    expect(await screen.findByText('Nothing is firing')).toBeOnTheScreen();
  });

  it('reports a 409 as an ordinary failure (the hub never sends one)', async () => {
    const fake = await open('operator');
    fake.setRoute('POST /api/v1/alerts/9/ack', { status: 409, body: { error: { code: 'conflict', message: 'x' } } });
    await fireEvent.press(screen.getByRole('button', { name: 'Acknowledge' }));
    expect(await screen.findByText('Could not acknowledge the alert')).toBeOnTheScreen();
    expect(announce).toHaveBeenCalledWith('Could not acknowledge the alert', expect.objectContaining({ queue: true }));
    expect(await screen.findByRole('button', { name: 'Acknowledge' })).toBeOnTheScreen();
  });

  it('notes that more alerts are firing than one page holds', async () => {
    const fake = await seedHub({ 'GET /api/v1/alerts': { body: { items: [alert(9)], next_cursor: '5' } } });
    await renderWithProviders(<AlertsScreen />, { queryClient: testQueryClient() });
    await screen.findByText('Alert 9');
    expect(
      screen.getByText('More alerts are firing than are listed here. Open the web panel to see all of them.'),
    ).toBeOnTheScreen();
    expect(fake.requests).toHaveLength(1);
  });

  it('pages through the history', async () => {
    await open();
    await fireEvent.press(screen.getByRole('radio', { name: 'History' }));
    expect(await screen.findByText('Alert 3')).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: 'Load more' }));
    expect(await screen.findByText('Alert 2')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: 'Load more' })).toBeNull();
  });

  it('adds and removes alerts from the stream', async () => {
    const fake = await open();
    const before = fake.requests.length;
    const fired = alert(11, { title: '中文规则 🚀: 客厅电脑 🖥️' });
    await act(async () => streamHandler()({ event: 'alert.fired', data: fired }));
    // The query cache tells its observers on the next tick.
    expect(await screen.findByText('中文规则 🚀: 客厅电脑 🖥️')).toBeOnTheScreen();
    await act(async () => streamHandler()({ event: 'alert.resolved', data: alert(9, { resolved_at: NOW }) }));
    await waitFor(() => expect(screen.queryByText('Alert 9')).toBeNull());
    // Merged from the events, without asking the hub.
    expect(fake.requests.length).toBe(before);
  });
});
