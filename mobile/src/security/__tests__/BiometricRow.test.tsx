import { fireEvent, screen, waitFor } from '@testing-library/react-native';
import * as LocalAuthentication from 'expo-local-authentication';

import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';

import { BiometricRow } from '../BiometricRow';
import { __resetLockForTests, useLock } from '../lockStore';

const LA = LocalAuthentication as unknown as Record<
  'hasHardwareAsync' | 'isEnrolledAsync' | 'authenticateAsync',
  jest.Mock
>;

const SWITCH = { name: 'Unlock with biometrics' };
const SUBTITLE =
  'Ask for Face ID, Touch ID or a fingerprint when the app opens and after 5 minutes away.';

beforeEach(async () => {
  await resetStores();
  __resetLockForTests();
  LA.hasHardwareAsync.mockReset().mockResolvedValue(true);
  LA.isEnrolledAsync.mockReset().mockResolvedValue(true);
  LA.authenticateAsync.mockReset().mockResolvedValue({ success: true });
});

describe('BiometricRow', () => {
  it('describes the lock with its five-minute grace period', async () => {
    await renderWithProviders(<BiometricRow />);
    expect(await screen.findByText(SUBTITLE)).toBeOnTheScreen();
    expect(screen.getByRole('switch', SWITCH)).toHaveProp('value', false);
  });

  it('describes it in Chinese too', async () => {
    await renderWithProviders(<BiometricRow />, { language: 'zh-CN' });
    expect(await screen.findByText('打开 App 及离开超过 5 分钟后，需要验证面容或指纹。')).toBeOnTheScreen();
    expect(screen.getByRole('switch', { name: '使用生物识别解锁' })).toBeOnTheScreen();
  });

  it('turns the lock on after a successful check and counts this session as unlocked', async () => {
    await renderWithProviders(<BiometricRow />);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', true);
    await waitFor(() => expect(usePrefs.getState().biometricLock).toBe(true));
    expect(LA.authenticateAsync).toHaveBeenCalledWith(
      expect.objectContaining({ promptMessage: 'Confirm to turn on the app lock' }),
    );
    expect(useLock.getState().phase).toBe('unlocked');
  });

  it('leaves the lock off when the check fails', async () => {
    LA.authenticateAsync.mockResolvedValue({ success: false, error: 'user_cancel' });
    await renderWithProviders(<BiometricRow />);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', true);
    expect(await screen.findByText('Authentication failed. Try again.')).toBeOnTheScreen();
    expect(usePrefs.getState().biometricLock).toBe(false);
    expect(useLock.getState().phase).toBe('cold');
  });

  it('explains when nothing is enrolled and does not turn the lock on', async () => {
    LA.isEnrolledAsync.mockResolvedValue(false);
    await renderWithProviders(<BiometricRow />);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', true);
    expect(
      await screen.findByText('Set up Face ID, Touch ID or a fingerprint in the system settings first.'),
    ).toBeOnTheScreen();
    expect(usePrefs.getState().biometricLock).toBe(false);
    expect(LA.authenticateAsync).not.toHaveBeenCalled();
  });

  it('explains when there is no sensor and does not turn the lock on', async () => {
    LA.hasHardwareAsync.mockResolvedValue(false);
    await renderWithProviders(<BiometricRow />);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', true);
    expect(await screen.findByText('This device has no biometric sensor.')).toBeOnTheScreen();
    expect(usePrefs.getState().biometricLock).toBe(false);
    expect(LA.authenticateAsync).not.toHaveBeenCalled();
  });

  it('treats a failing availability check as unavailable', async () => {
    LA.hasHardwareAsync.mockRejectedValue(new Error('no module'));
    await renderWithProviders(<BiometricRow />);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', true);
    expect(await screen.findByText('This device has no biometric sensor.')).toBeOnTheScreen();
    expect(usePrefs.getState().biometricLock).toBe(false);
  });

  it('needs a check to turn the lock off', async () => {
    usePrefs.getState().setBiometricLock(true);
    LA.authenticateAsync.mockResolvedValue({ success: false, error: 'user_cancel' });
    await renderWithProviders(<BiometricRow />);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', false);
    await waitFor(() => expect(LA.authenticateAsync).toHaveBeenCalled());
    expect(LA.authenticateAsync).toHaveBeenCalledWith(
      expect.objectContaining({ promptMessage: 'Confirm to turn off the app lock' }),
    );
    expect(usePrefs.getState().biometricLock).toBe(true);
  });

  it('turns the lock off after a check, with the passcode allowed when biometrics were removed', async () => {
    usePrefs.getState().setBiometricLock(true);
    LA.isEnrolledAsync.mockResolvedValue(false);
    await renderWithProviders(<BiometricRow />);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', false);
    await waitFor(() => expect(usePrefs.getState().biometricLock).toBe(false));
    expect(LA.authenticateAsync).toHaveBeenCalledWith(expect.objectContaining({ disableDeviceFallback: false }));
  });

  it('says the passcode is used when biometrics were removed after the lock was turned on', async () => {
    usePrefs.getState().setBiometricLock(true);
    LA.isEnrolledAsync.mockResolvedValue(false);
    await renderWithProviders(<BiometricRow />);
    expect(
      await screen.findByText('No Face ID, Touch ID or fingerprint is set up now, so the device passcode unlocks the app.'),
    ).toBeOnTheScreen();
  });

  it('ignores a second toggle while a check is running', async () => {
    let settle: (value: { success: true }) => void = () => {};
    LA.authenticateAsync.mockImplementationOnce(() => new Promise((resolve) => (settle = resolve)));
    await renderWithProviders(<BiometricRow />);
    const toggle = screen.getByRole('switch', SWITCH);
    await fireEvent(toggle, 'valueChange', true);
    await waitFor(() => expect(LA.authenticateAsync).toHaveBeenCalledTimes(1));
    await fireEvent(toggle, 'valueChange', true);
    expect(LA.authenticateAsync).toHaveBeenCalledTimes(1);
    settle({ success: true });
    await waitFor(() => expect(usePrefs.getState().biometricLock).toBe(true));
  });
});
