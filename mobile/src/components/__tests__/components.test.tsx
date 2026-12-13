import { onlineManager } from '@tanstack/react-query';
import { act, screen } from '@testing-library/react-native';
import { AccessibilityInfo, Text } from 'react-native';

import { __resetLockForTests } from '@/security/lockStore';
import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';
import { renderWithProviders } from '@/test/render';

import { __resetAnnouncementsForTests, FreshnessBanner } from '../FreshnessBanner';
import { LiveIndicator } from '../LiveIndicator';
import { Section } from '../Section';

jest.mock('expo-router', () => ({ useIsFocused: jest.fn(() => true) }));

const { useIsFocused } = jest.requireMock('expo-router') as { useIsFocused: jest.Mock };

beforeEach(() => {
  useIsFocused.mockReturnValue(true);
  __resetAnnouncementsForTests();
});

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

// Review M2: the age in the message ticks every minute; a live region would
// make TalkBack read the whole banner again each time. Only a change of state
// is announced.
describe('FreshnessBanner announcements', () => {
  let announce: jest.SpyInstance;

  beforeEach(() => {
    jest.useFakeTimers();
    announce = jest.spyOn(AccessibilityInfo, 'announceForAccessibility').mockImplementation(() => undefined);
  });

  afterEach(() => {
    announce.mockRestore();
    jest.useRealTimers();
  });

  it('is not a live region, and announces a change of state once', async () => {
    const updatedAt = Date.now() - 3 * 60_000;
    await renderWithProviders(<FreshnessBanner updatedAt={updatedAt} isFetching={false} isError={false} />);
    expect(announce).not.toHaveBeenCalled();

    await act(async () => onlineManager.setOnline(false));
    const banner = screen.getByTestId('freshness-banner');
    expect(banner.props.accessibilityLiveRegion).toBe('none');
    expect(announce).toHaveBeenCalledTimes(1);
    expect(announce).toHaveBeenCalledWith('You are offline');

    await act(async () => {
      jest.advanceTimersByTime(2 * 60_000);
    });
    expect(screen.getByText('Showing data from 5 min ago.')).toBeOnTheScreen();
    expect(announce).toHaveBeenCalledTimes(1);
  });

  it('does not announce the state it mounts with, and announces the next one', async () => {
    const updatedAt = Date.now() - 3 * 60_000;
    const view = await renderWithProviders(<FreshnessBanner updatedAt={updatedAt} isFetching={false} isError />);
    expect(screen.getByText('Could not refresh')).toBeOnTheScreen();
    expect(announce).not.toHaveBeenCalled();

    await view.rerender(<FreshnessBanner updatedAt={updatedAt} isFetching={false} isError={false} />);
    expect(announce).not.toHaveBeenCalled();
    await view.rerender(<FreshnessBanner updatedAt={updatedAt} isFetching={false} isError />);
    expect(announce).toHaveBeenCalledWith('Could not refresh');
  });

  // Re-review I2: announceForAccessibility is global, and native tabs and
  // stacks keep screens mounted.
  it('announces one state change once, however many banners are mounted', async () => {
    const updatedAt = Date.now() - 3 * 60_000;
    await renderWithProviders(
      <>
        <FreshnessBanner testID="a" updatedAt={updatedAt} isFetching={false} isError={false} />
        <FreshnessBanner testID="b" updatedAt={updatedAt} isFetching={false} isError={false} />
      </>,
    );
    await act(async () => onlineManager.setOnline(false));
    expect(screen.getByTestId('a')).toBeOnTheScreen();
    expect(screen.getByTestId('b')).toBeOnTheScreen();
    expect(announce).toHaveBeenCalledTimes(1);
    expect(announce).toHaveBeenCalledWith('You are offline');
  });

  it('announces only from the focused screen', async () => {
    useIsFocused.mockReturnValue(false);
    const updatedAt = Date.now() - 3 * 60_000;
    await renderWithProviders(<FreshnessBanner updatedAt={updatedAt} isFetching={false} isError={false} />);
    await act(async () => onlineManager.setOnline(false));
    expect(screen.getByText('You are offline')).toBeOnTheScreen();
    expect(announce).not.toHaveBeenCalled();

    // Getting the focus later does not replay the change it saw unfocused.
    useIsFocused.mockReturnValue(true);
    await act(async () => onlineManager.setOnline(true));
    await act(async () => onlineManager.setOnline(false));
    expect(announce).toHaveBeenCalledTimes(1);
  });

  it('does not announce a refresh', async () => {
    const updatedAt = Date.now() - 3 * 60_000;
    const view = await renderWithProviders(<FreshnessBanner updatedAt={updatedAt} isFetching={false} isError={false} />);
    await view.rerender(<FreshnessBanner updatedAt={updatedAt} isFetching isError={false} />);
    expect(screen.getByText('Refreshing')).toBeOnTheScreen();
    expect(announce).not.toHaveBeenCalled();
  });

  it('stays silent behind the app lock (Task 14 review M3)', async () => {
    usePrefs.getState().setBiometricLock(true);
    try {
      await renderWithProviders(
        <FreshnessBanner updatedAt={Date.now() - 3 * 60_000} isFetching={false} isError={false} />,
      );
      await act(async () => onlineManager.setOnline(false));
      expect(screen.getByText('You are offline')).toBeOnTheScreen();
      expect(announce).not.toHaveBeenCalled();
    } finally {
      __resetPrefsForTests();
      __resetLockForTests();
    }
  });

  it('announces the same state again after it ended and came back later', async () => {
    const updatedAt = Date.now() - 3 * 60_000;
    await renderWithProviders(<FreshnessBanner updatedAt={updatedAt} isFetching={false} isError={false} />);
    await act(async () => onlineManager.setOnline(false));
    await act(async () => onlineManager.setOnline(true));
    await act(async () => {
      jest.advanceTimersByTime(60_000);
    });
    await act(async () => onlineManager.setOnline(false));
    expect(announce).toHaveBeenCalledTimes(2);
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
