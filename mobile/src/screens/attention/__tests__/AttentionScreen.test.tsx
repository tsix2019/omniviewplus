import { fireEvent, screen } from '@testing-library/react-native';

import type { AttentionList } from '@/api/types';
import { renderWithProviders } from '@/test/render';
import { resetTestState, seedHub, testQueryClient } from '@/test/fakeHub';

import AttentionScreen from '../AttentionScreen';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), navigate: jest.fn() },
  useIsFocused: () => true,
}));

const { router } = jest.requireMock('expo-router') as { router: Record<'push' | 'navigate', jest.Mock> };

const LIST: AttentionList = {
  generated_at: Date.now() - 120_000,
  items: [
    { kind: 'cert_expiring', severity: 'warning', device_id: null, title: 'shop TLS', detail: 'x', value: 9.9, link: '/probes' },
    { kind: 'firing_alert', severity: 'warning', device_id: 4, title: 'CPU high', detail: 'CPU is at 95%', value: 95, link: '/alerts' },
    { kind: 'pool_degraded', severity: 'critical', device_id: 4, title: 'nas: zfs:tank', detail: 'x', value: 1, link: '/devices/4' },
    { kind: 'cert_expiring', severity: 'warning', device_id: null, title: 'old TLS', detail: 'x', value: -2, link: '/probes' },
    { kind: 'cert_expiring', severity: 'warning', device_id: null, title: 'soon TLS', detail: 'x', value: 0.3, link: '/probes' },
    { kind: 'agent_outdated', severity: 'info', device_id: null, title: 'old agent', detail: 'x', value: null, link: '/devices' },
  ],
};

beforeEach(async () => {
  await resetTestState();
  jest.clearAllMocks();
});

describe('AttentionScreen', () => {
  it('lists localized items in panel order and opens their targets', async () => {
    await seedHub({ 'GET /api/v1/attention': { body: LIST } });
    await renderWithProviders(<AttentionScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('nas: zfs:tank')).toBeOnTheScreen();
    expect(screen.getByText('The pool is degraded')).toBeOnTheScreen();
    expect(screen.getByText('Certificate expires in 9 days')).toBeOnTheScreen();
    expect(screen.getByText('Already expired')).toBeOnTheScreen();
    expect(screen.getByText('Less than a day left')).toBeOnTheScreen();
    expect(screen.getByText('CPU is at 95%')).toBeOnTheScreen();
    expect(screen.getByText('Critical (1)')).toBeOnTheScreen();
    expect(screen.getByText('Warning (4)')).toBeOnTheScreen();
    expect(screen.getByText('Info (1)')).toBeOnTheScreen();
    expect(screen.getByText('Updated 2 min ago')).toBeOnTheScreen();

    const titles = screen.getAllByTestId('attention-title').map((el) => el.props.children);
    expect(titles).toEqual(['nas: zfs:tank', 'CPU high', 'old TLS', 'shop TLS', 'soon TLS', 'old agent']);

    await fireEvent.press(screen.getByText('nas: zfs:tank'));
    expect(router.push).toHaveBeenLastCalledWith('/device/4');
    await fireEvent.press(screen.getByText('CPU high'));
    expect(router.navigate).toHaveBeenLastCalledWith('/alerts');
    await fireEvent.press(screen.getByText('shop TLS'));
    expect(router.push).toHaveBeenLastCalledWith('/overview/probes');
    await fireEvent.press(screen.getByText('old agent'));
    expect(router.push).toHaveBeenCalledTimes(2);
  });

  it('shows the hub detail for a kind it does not know and names severity on the row', async () => {
    const list: AttentionList = {
      generated_at: Date.now(),
      items: [
        { kind: 'brand_new' as AttentionList['items'][number]['kind'], severity: 'critical', device_id: null, title: 'thing', detail: 'Hub says so', value: 1, link: '/x' },
        { kind: 'pkg_updates', severity: 'info', device_id: 4, title: 'nas', detail: 'x', value: 1, link: '/devices/4' },
      ],
    };
    await seedHub({ 'GET /api/v1/attention': { body: list } });
    await renderWithProviders(<AttentionScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByText('Hub says so')).toBeOnTheScreen();
    expect(screen.getByText('1 package update available')).toBeOnTheScreen();
    expect(screen.getByLabelText('Critical, thing, Hub says so')).toBeOnTheScreen();
    expect(screen.getByLabelText('Info, Updates, nas, 1 package update available')).toBeOnTheScreen();
  });

  it('says when nothing needs attention', async () => {
    await seedHub({ 'GET /api/v1/attention': { body: { generated_at: Date.now(), items: [] } } });
    await renderWithProviders(<AttentionScreen />, { queryClient: testQueryClient(), language: 'zh-CN' });
    expect(await screen.findByText('一切正常')).toBeOnTheScreen();
  });

  it('shows an error with a retry when the hub fails', async () => {
    await seedHub({ 'GET /api/v1/attention': { status: 500, body: { error: { code: 'internal', message: 'boom' } } } });
    await renderWithProviders(<AttentionScreen />, { queryClient: testQueryClient() });
    expect(await screen.findByRole('button', { name: /retry|try again/i })).toBeOnTheScreen();
  });
});
