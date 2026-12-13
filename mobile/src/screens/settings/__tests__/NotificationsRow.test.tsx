import { fireEvent, screen } from '@testing-library/react-native';

import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';
import { renderWithProviders } from '@/test/render';

import { NotificationsRow } from '../NotificationsRow';

jest.mock('expo-router', () => ({ router: { push: jest.fn() } }));

const { router } = jest.requireMock('expo-router') as { router: Record<'push', jest.Mock> };

beforeEach(() => {
  __resetPrefsForTests();
  router.push.mockClear();
});

describe('NotificationsRow', () => {
  it('points to the server channels while push is off and opens the notification settings', async () => {
    await renderWithProviders(<NotificationsRow />, { language: 'en' });
    expect(screen.getByText('Alerts on this phone')).toBeOnTheScreen();
    expect(screen.getByText('Through ntfy, Bark or Telegram, set up in the web panel')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('Alerts on this phone'));
    expect(router.push).toHaveBeenCalledWith('/settings/notifications');
  });

  it('summarises the preferences when push is on', async () => {
    usePrefs.setState({ pushEnabled: true, pushMinSeverity: 'critical', pushPrivacy: 'generic' });
    await renderWithProviders(<NotificationsRow />, { language: 'en' });
    expect(screen.getByText('On · Critical and above · Generic')).toBeOnTheScreen();
  });

  it('is translated', async () => {
    usePrefs.setState({ pushEnabled: true, pushMinSeverity: 'warning', pushPrivacy: 'full' });
    await renderWithProviders(<NotificationsRow />, { language: 'zh-CN' });
    expect(screen.getByText('在这台手机上接收告警')).toBeOnTheScreen();
    expect(screen.getByText('已开启 · 警告及以上 · 完整')).toBeOnTheScreen();
  });
});
