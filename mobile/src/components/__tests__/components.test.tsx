import { onlineManager } from '@tanstack/react-query';
import { act, screen } from '@testing-library/react-native';
import { Text } from 'react-native';

import { renderWithProviders } from '@/test/render';

import { FreshnessBanner } from '../FreshnessBanner';
import { LiveIndicator } from '../LiveIndicator';
import { Section } from '../Section';

afterEach(() => {
  onlineManager.setOnline(true);
});

describe('FreshnessBanner', () => {
  it('renders nothing for fresh data', async () => {
    await renderWithProviders(<FreshnessBanner updatedAt={Date.now()} isFetching={false} isError={false} />);
    expect(screen.queryByTestId('freshness-banner')).toBeNull();
  });

  it('renders nothing before there is any data', async () => {
    onlineManager.setOnline(false);
    await renderWithProviders(<FreshnessBanner updatedAt={0} isFetching={false} isError />);
    expect(screen.queryByTestId('freshness-banner')).toBeNull();
  });

  it('explains that cached data is shown while offline', async () => {
    onlineManager.setOnline(false);
    await renderWithProviders(
      <FreshnessBanner updatedAt={Date.now() - 3 * 60_000} isFetching={false} isError={false} />,
    );
    expect(screen.getByTestId('freshness-banner')).toBeOnTheScreen();
    expect(screen.getByText('You are offline')).toBeOnTheScreen();
    expect(screen.getByText('Showing data from 3 min ago.')).toBeOnTheScreen();
  });

  it('explains a failed refresh in Chinese', async () => {
    await renderWithProviders(
      <FreshnessBanner updatedAt={Date.now() - 2 * 3600_000} isFetching={false} isError />,
      { language: 'zh-CN' },
    );
    expect(screen.getByText('无法刷新')).toBeOnTheScreen();
    expect(screen.getByText('显示的是 2 小时前的数据。')).toBeOnTheScreen();
  });

  it('labels old data while it is refreshed (cold start, spec 7.3), under the given test id', async () => {
    await renderWithProviders(
      <FreshnessBanner testID="overview-freshness" updatedAt={Date.now() - 5 * 60_000} isFetching isError={false} />,
    );
    expect(screen.getByTestId('overview-freshness')).toBeOnTheScreen();
    expect(screen.getByText('Refreshing')).toBeOnTheScreen();
    expect(screen.getByText('Showing data from 5 min ago.')).toBeOnTheScreen();
  });

  it('follows the network state', async () => {
    await renderWithProviders(<FreshnessBanner updatedAt={Date.now() - 10_000} isFetching={false} isError={false} />);
    expect(screen.queryByTestId('freshness-banner')).toBeNull();
    await act(async () => onlineManager.setOnline(false));
    expect(screen.getByText('You are offline')).toBeOnTheScreen();
  });
});

describe('LiveIndicator', () => {
  it('names the connection state', async () => {
    await renderWithProviders(<LiveIndicator state="reconnecting" />);
    expect(screen.getByLabelText('Live updates: Reconnecting…')).toBeOnTheScreen();
    expect(screen.getByText('Reconnecting…')).toBeOnTheScreen();
  });

  it.each([
    ['connecting', 'Live updates: Connecting…'],
    ['open', 'Live updates: Connected'],
    ['closed', 'Live updates: Not connected'],
  ] as const)('labels %s', async (state, label) => {
    await renderWithProviders(<LiveIndicator state={state} />);
    expect(screen.getByLabelText(label)).toBeOnTheScreen();
  });

  it('speaks Chinese', async () => {
    await renderWithProviders(<LiveIndicator state="open" />, { language: 'zh-CN' });
    expect(screen.getByLabelText('实时更新：已连接')).toBeOnTheScreen();
  });
});

describe('Section', () => {
  it('has a header', async () => {
    await renderWithProviders(
      <Section title="Disks" testID="disks">
        <Text>body</Text>
      </Section>,
    );
    expect(screen.getByRole('header', { name: 'Disks' })).toBeOnTheScreen();
    expect(screen.getByText('body')).toBeOnTheScreen();
    expect(screen.getByTestId('disks')).toBeOnTheScreen();
  });
});
