import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';
import { AccessibilityInfo } from 'react-native';

import type { Alert, Role } from '@/api/types';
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
