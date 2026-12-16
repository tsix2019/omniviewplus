import { fireEvent, screen, within } from '@testing-library/react-native';

import { usePrefs } from '@/stores/prefs';
import { resetTestState, seedHub } from '@/test/fakeHub';
import { renderWithProviders } from '@/test/render';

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

  it('offers the four app languages by their own names, Japanese marked as a machine draft', async () => {
    await seedHub();
    await renderWithProviders(<SettingsScreen />);
    const group = screen.getByLabelText('Language');
    const names = within(group)
      .getAllByRole('radio')
      .map((r) => r.props.accessibilityLabel);
    expect(names).toEqual([
      'System',
      '简体中文',
      '繁體中文',
      '日本語, Machine-translated draft, improvements welcome',
      'English',
    ]);
    await fireEvent.press(within(group).getByRole('radio', { name: '繁體中文' }));
    expect(usePrefs.getState().language).toBe('zh-TW');
    expect(within(group).getByRole('radio', { name: '繁體中文' })).toHaveProp('accessibilityState', { checked: true });
    await fireEvent.press(within(group).getByRole('radio', { name: /^日本語/ }));
    expect(usePrefs.getState().language).toBe('ja');
    await fireEvent.press(within(group).getByRole('radio', { name: 'System' }));
    expect(usePrefs.getState().language).toBe('system');
  });

  it('shows the machine-draft note in the reader language', async () => {
    await seedHub();
    await renderWithProviders(<SettingsScreen />, { language: 'zh-CN' });
    const group = screen.getByLabelText('语言');
    expect(within(group).getByRole('radio', { name: '日本語, 机器翻译草稿，欢迎改进' })).toBeOnTheScreen();
    expect(within(group).getByRole('radio', { name: '跟随系统' })).toBeOnTheScreen();
    // Language names stay in their own script whatever the reader language.
    expect(within(group).getByRole('radio', { name: 'English' })).toBeOnTheScreen();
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

describe('AboutRow (extension point filled by p4-04 Task 12)', () => {
  it('ends the settings page with the about section', async () => {
    await renderWithProviders(<SettingsScreen />);
    expect(screen.getByTestId('about-row')).toBeOnTheScreen();
    await fireEvent.press(screen.getAllByText('About').at(-1)!);
    expect(router.push).toHaveBeenLastCalledWith('/settings/about');
  });
});
