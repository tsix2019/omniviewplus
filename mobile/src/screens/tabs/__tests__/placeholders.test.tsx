import { act, fireEvent, screen } from '@testing-library/react-native';

import { useHubs, type HubRecord } from '@/stores/hubs';
import { hubRecord, resetStores } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';

import AlertsPlaceholder from '../AlertsPlaceholder';
import AttentionPlaceholder from '../AttentionPlaceholder';
import OverviewPlaceholder from '../OverviewPlaceholder';
import SettingsPlaceholder from '../SettingsPlaceholder';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
}));
jest.mock('@/api/useHubStream', () => ({
  useHubStream: jest.fn(() => 'open'),
}));

const { router } = jest.requireMock('expo-router') as { router: Record<'push', jest.Mock> };
const { useHubStream } = jest.requireMock('@/api/useHubStream') as { useHubStream: jest.Mock };

const HOME: HubRecord = { ...hubRecord('h1'), baseUrl: 'https://home.example.com', name: 'Home' };

beforeEach(async () => {
  await resetStores();
  useHubs.setState({ hubs: [HOME], activeHubId: 'h1' });
  useHubStream.mockImplementation(() => 'open');
});

describe('OverviewPlaceholder', () => {
  it('names the hub and the user', async () => {
    await renderWithProviders(<OverviewPlaceholder />);
    expect(screen.getByRole('header', { name: 'Connected to Home' })).toBeOnTheScreen();
    expect(screen.getByText('Signed in as admin. Devices will be listed here.')).toBeOnTheScreen();
  });

  it('shows the live connection and counts events', async () => {
    await renderWithProviders(<OverviewPlaceholder />);
    expect(useHubStream).toHaveBeenCalledWith(['overview', 'alerts'], expect.any(Function));
    expect(screen.getByText('Connected')).toBeOnTheScreen();
    expect(screen.getByText('0 live events received')).toBeOnTheScreen();

    const onEvent = useHubStream.mock.calls[useHubStream.mock.calls.length - 1][1] as (e: unknown) => void;
    await act(async () => {
      onEvent({ event: 'device.summary', data: { id: 1 } });
      onEvent({ event: 'device.status', data: { id: 1, online: true } });
    });
    expect(screen.getByText('2 live events received')).toBeOnTheScreen();
  });

  it('counts one event in the singular and in Chinese', async () => {
    await renderWithProviders(<OverviewPlaceholder />, { language: 'zh-CN' });
    expect(screen.getByText('已连接')).toBeOnTheScreen();
    const onEvent = useHubStream.mock.calls[useHubStream.mock.calls.length - 1][1] as (e: unknown) => void;
    await act(async () => {
      onEvent({ event: 'device.summary', data: { id: 1, name: '客厅路由器 \u{1F680}' } });
    });
    expect(screen.getByText('已收到 1 条实时事件')).toBeOnTheScreen();
    await screen.unmount();

    await renderWithProviders(<OverviewPlaceholder />);
    const next = useHubStream.mock.calls[useHubStream.mock.calls.length - 1][1] as (e: unknown) => void;
    await act(async () => {
      next({ event: 'device.status', data: { id: 1, online: false } });
    });
    expect(screen.getByText('1 live event received')).toBeOnTheScreen();
  });

  it('shows the latest alert title as sent, so decoding can be checked on a device', async () => {
    const TITLE = '中文规则 \u{1F680}: 客厅电脑 \u{1F5A5}\u{FE0F}';
    await renderWithProviders(<OverviewPlaceholder />);
    expect(screen.queryByText('Latest alert')).toBeNull();
    const onEvent = useHubStream.mock.calls[useHubStream.mock.calls.length - 1][1] as (e: unknown) => void;
    await act(async () => {
      onEvent({ event: 'alert.fired', data: { id: 7, title: TITLE } });
      // Events without a string title leave the row as it is.
      onEvent({ event: 'device.summary', data: { id: 1, cpu: 3 } });
      onEvent({ event: 'alert.resolved', data: 'not json' });
    });
    expect(screen.getByText('Latest alert')).toBeOnTheScreen();
    expect(screen.getByText(TITLE)).toBeOnTheScreen();
    expect(screen.getByText('3 live events received')).toBeOnTheScreen();
  });

  it('reports a reconnecting stream', async () => {
    useHubStream.mockImplementation(() => 'reconnecting');
    await renderWithProviders(<OverviewPlaceholder />);
    expect(screen.getByText('Reconnecting…')).toBeOnTheScreen();
  });

  it('reports a connecting and a closed stream', async () => {
    useHubStream.mockImplementation(() => 'connecting');
    await renderWithProviders(<OverviewPlaceholder />);
    expect(screen.getByText('Connecting…')).toBeOnTheScreen();
    await screen.unmount();

    useHubStream.mockImplementation(() => 'closed');
    await renderWithProviders(<OverviewPlaceholder />);
    expect(screen.getByText('Not connected')).toBeOnTheScreen();
  });

  it('renders nothing without an active hub (the tab layout redirects)', async () => {
    useHubs.setState({ hubs: [], activeHubId: null });
    await renderWithProviders(<OverviewPlaceholder />);
    expect(screen.queryByText('Live updates')).toBeNull();
  });
});

describe('other placeholders', () => {
  it('render real empty states', async () => {
    await renderWithProviders(<AlertsPlaceholder />);
    expect(screen.getByRole('header', { name: 'Alerts' })).toBeOnTheScreen();
    await screen.unmount();

    await renderWithProviders(<AttentionPlaceholder />, { language: 'zh-CN' });
    expect(screen.getByRole('header', { name: '需要关注' })).toBeOnTheScreen();
  });

  it('lets the user add another hub from settings', async () => {
    await renderWithProviders(<SettingsPlaceholder />);
    await fireEvent.press(screen.getByRole('button', { name: 'Add a server' }));
    expect(router.push).toHaveBeenCalledWith('/connect');
  });
});
