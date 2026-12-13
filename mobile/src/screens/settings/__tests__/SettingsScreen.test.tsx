import { fireEvent, screen } from '@testing-library/react-native';

import { usePrefs } from '@/stores/prefs';
import { resetTestState, seedHub } from '@/test/fakeHub';
import { renderWithProviders } from '@/test/render';

import NotificationsScreen from '../NotificationsScreen';
import SettingsScreen, { ROLE_KEYS } from '../SettingsScreen';

jest.mock('expo-router', () => ({ router: { push: jest.fn() } }));

const { router } = jest.requireMock('expo-router') as { router: Record<'push', jest.Mock> };

beforeEach(async () => {
  await resetTestState();
});

describe('SettingsScreen', () => {
  it('shows the current hub with its role and opens hub management', async () => {
    await seedHub();
    await renderWithProviders(<SettingsScreen />);
    await fireEvent.press(screen.getByLabelText('Home, https://mon.example.com, Administrator'));
    expect(router.push).toHaveBeenLastCalledWith('/settings/hubs');
    router.push.mockClear();
    await fireEvent.press(screen.getByText('Manage servers'));
    expect(router.push).toHaveBeenLastCalledWith('/settings/hubs');
  });

  it('names every role', () => {
    expect(ROLE_KEYS).toEqual({ viewer: 'role.viewer', operator: 'role.operator', admin: 'role.admin' });
  });

  it('offers no push switch while no relay is set up (decision 3), only where alerts can come from', async () => {
    await seedHub();
    await renderWithProviders(<SettingsScreen />);
    expect(screen.getByRole('header', { name: 'Notifications' })).toBeOnTheScreen();
    expect(screen.queryByText(/push/i)).toBeNull();
    expect(screen.queryAllByRole('switch').map((s) => s.props.accessibilityLabel)).toEqual(['Unlock with biometrics']);
    await fireEvent.press(screen.getByText('Alerts on this phone'));
    expect(router.push).toHaveBeenLastCalledWith('/settings/notifications');
  });

  it('changes appearance and language and shows the stored choice', async () => {
    await seedHub();
    await renderWithProviders(<SettingsScreen />);
    expect(screen.getAllByRole('radio', { name: 'System' }).map((r) => r.props.accessibilityState.checked)).toEqual([
      true,
      true,
    ]);
    await fireEvent.press(screen.getByRole('radio', { name: 'Dark' }));
    expect(usePrefs.getState().themeMode).toBe('dark');
    expect(screen.getByRole('radio', { name: 'Dark' })).toHaveProp('accessibilityState', { checked: true });
    await fireEvent.press(screen.getByRole('radio', { name: 'Light' }));
    expect(usePrefs.getState().themeMode).toBe('light');
    await fireEvent.press(screen.getByRole('radio', { name: '简体中文' }));
    expect(usePrefs.getState().language).toBe('zh-CN');
    await fireEvent.press(screen.getByRole('radio', { name: 'English' }));
    expect(usePrefs.getState().language).toBe('en');
    expect(screen.getByLabelText('Appearance')).toHaveProp('accessibilityRole', 'radiogroup');
    expect(screen.getByLabelText('Language')).toHaveProp('accessibilityRole', 'radiogroup');
  });

  it('lists status pages for operators and admins only', async () => {
    await seedHub({}, { role: 'viewer' });
    await renderWithProviders(<SettingsScreen />);
    expect(screen.getByLabelText('Home, https://mon.example.com, Viewer')).toBeOnTheScreen();
    expect(screen.queryByText('Status pages')).toBeNull();
    await screen.unmount();

    await resetTestState();
    await seedHub({}, { role: 'operator' });
    await renderWithProviders(<SettingsScreen />);
    await fireEvent.press(screen.getByText('Status pages'));
    expect(router.push).toHaveBeenLastCalledWith('/settings/status-pages');
  });

  it('has the biometric lock switch', async () => {
    await seedHub();
    await renderWithProviders(<SettingsScreen />);
    expect(screen.getByRole('switch', { name: 'Unlock with biometrics' })).toBeOnTheScreen();
  });

  it('is translated', async () => {
    await seedHub();
    await renderWithProviders(<SettingsScreen />, { language: 'zh-CN' });
    expect(screen.getByRole('header', { name: '服务端' })).toBeOnTheScreen();
    expect(screen.getByLabelText('Home, https://mon.example.com, 管理员')).toBeOnTheScreen();
    expect(screen.getByText('管理服务端')).toBeOnTheScreen();
    expect(screen.getByRole('radio', { name: '深色' })).toBeOnTheScreen();
    expect(screen.getByRole('switch', { name: '使用生物识别解锁' })).toBeOnTheScreen();
  });
});

describe('NotificationsScreen (placeholder until p4-04)', () => {
  it('points to the channels set up in the web panel and offers no push switch', async () => {
    await seedHub();
    await renderWithProviders(<NotificationsScreen />);
    expect(screen.getByText('Get alerts through the server channels')).toBeOnTheScreen();
    // Channels are managed by operators and admins (POST /api/v1/channels), not by every reader.
    expect(
      screen.getByText(
        'The server sends alerts through the notification channels set up in the web panel. An operator or administrator can add an ntfy, Bark or Telegram channel there to send alerts to this phone.',
      ),
    ).toBeOnTheScreen();
    expect(screen.queryByText(/push/i)).toBeNull();
    expect(screen.queryAllByRole('switch')).toEqual([]);
  });
});

describe('AboutRow (extension point filled by p4-04 Task 12)', () => {
  it('ends the settings page with the about section', async () => {
    await renderWithProviders(<SettingsScreen />);
    expect(screen.getByTestId('about-row')).toBeOnTheScreen();
    await fireEvent.press(screen.getAllByText('About').at(-1)!);
    expect(router.push).toHaveBeenLastCalledWith('/settings/about');
  });
});
