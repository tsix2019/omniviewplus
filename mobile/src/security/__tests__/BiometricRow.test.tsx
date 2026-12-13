import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';
import * as LocalAuthentication from 'expo-local-authentication';
import * as SecureStore from 'expo-secure-store';
import { AppState, type AppStateStatus, Platform } from 'react-native';

import { LOCK_MIRROR_KEY, useLockMirror } from '@/stores/lockMirror';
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

afterEach(() => {
  jest.restoreAllMocks();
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
    jest.replaceProperty(Platform, 'OS', 'android');
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', true);
    expect(await screen.findByText('This device has no biometric sensor.')).toBeOnTheScreen();
    expect(usePrefs.getState().biometricLock).toBe(false);
    expect(LA.authenticateAsync).not.toHaveBeenCalled();
  });

  it('on iOS, says Face ID may be turned off for the app rather than missing (review M6)', async () => {
    // iOS reports no hardware when the user denied the app Face ID.
    LA.hasHardwareAsync.mockResolvedValue(false);
    await renderWithProviders(<BiometricRow />);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', true);
    expect(
      await screen.findByText(
        'Face ID or Touch ID is not available to OmniViewPlus. If you turned it off for the app, turn it back on in Settings → OmniViewPlus.',
      ),
    ).toBeOnTheScreen();
    expect(usePrefs.getState().biometricLock).toBe(false);
  });

  it('treats a failing availability check as unavailable', async () => {
    LA.hasHardwareAsync.mockRejectedValue(new Error('no module'));
    await renderWithProviders(<BiometricRow />);
    // The Android switch has another host component; switch the platform after rendering.
    jest.replaceProperty(Platform, 'OS', 'android');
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

describe('BiometricRow after a return to the app (review M7)', () => {
  let listener: ((next: AppStateStatus) => void) | null;

  beforeEach(() => {
    listener = null;
    jest.spyOn(AppState, 'addEventListener').mockImplementation((_type, handler) => {
      listener = handler as (next: AppStateStatus) => void;
      return { remove: jest.fn() } as never;
    });
  });

  afterEach(() => {
    jest.restoreAllMocks();
  });

  it('checks the biometrics again, so re-enrolling clears the passcode note', async () => {
    usePrefs.getState().setBiometricLock(true);
    LA.isEnrolledAsync.mockResolvedValue(false);
    await renderWithProviders(<BiometricRow />);
    await screen.findByText('No Face ID, Touch ID or fingerprint is set up now, so the device passcode unlocks the app.');
    await waitFor(() => expect(listener).not.toBeNull());

    LA.isEnrolledAsync.mockResolvedValue(true);
    await act(async () => listener?.('active'));
    expect(await screen.findByText(SUBTITLE)).toBeOnTheScreen();
  });
});

describe('BiometricRow and the secure-storage mirror (P4-q)', () => {
  const store = SecureStore as unknown as Record<'setItemAsync' | 'deleteItemAsync', jest.Mock>;

  it('turning the lock on writes both the preference and the mirror', async () => {
    await renderWithProviders(<BiometricRow />);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', true);
    await waitFor(() => expect(usePrefs.getState().biometricLock).toBe(true));
    expect(await SecureStore.getItemAsync(LOCK_MIRROR_KEY)).toBe('1');
    expect(useLockMirror.getState().enabled).toBe(true);
  });

  it('turning the lock off clears both, only after a successful check', async () => {
    usePrefs.getState().setBiometricLock(true);
    await SecureStore.setItemAsync(LOCK_MIRROR_KEY, '1');
    useLockMirror.setState({ loaded: true, enabled: true });

    LA.authenticateAsync.mockResolvedValueOnce({ success: false, error: 'user_cancel' });
    await renderWithProviders(<BiometricRow />);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', false);
    await screen.findByText('Authentication failed. Try again.');
    expect(await SecureStore.getItemAsync(LOCK_MIRROR_KEY)).toBe('1');
    expect(usePrefs.getState().biometricLock).toBe(true);

    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', false);
    await waitFor(() => expect(usePrefs.getState().biometricLock).toBe(false));
    expect(await SecureStore.getItemAsync(LOCK_MIRROR_KEY)).toBeNull();
    expect(useLockMirror.getState().enabled).toBe(false);
  });

  it('shows the lock as on when only the mirror says so, and can turn it off', async () => {
    useLockMirror.setState({ loaded: true, enabled: true });
    await renderWithProviders(<BiometricRow />);
    expect(screen.getByRole('switch', SWITCH)).toHaveProp('value', true);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', false);
    await waitFor(() => expect(useLockMirror.getState().enabled).toBe(false));
    expect(screen.getByRole('switch', SWITCH)).toHaveProp('value', false);
  });

  it('keeps the lock on when the mirror cannot be cleared', async () => {
    usePrefs.getState().setBiometricLock(true);
    useLockMirror.setState({ loaded: true, enabled: true });
    store.deleteItemAsync.mockRejectedValueOnce(new Error('keystore'));
    await renderWithProviders(<BiometricRow />);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', false);
    expect(await screen.findByText('Could not save the setting. Try again.')).toBeOnTheScreen();
    expect(usePrefs.getState().biometricLock).toBe(true);
    expect(useLockMirror.getState().enabled).toBe(true);
  });

  it('does not turn the lock on when the mirror cannot be written', async () => {
    store.setItemAsync.mockRejectedValueOnce(new Error('keystore'));
    await renderWithProviders(<BiometricRow />);
    await fireEvent(screen.getByRole('switch', SWITCH), 'valueChange', true);
    expect(await screen.findByText('Could not save the setting. Try again.')).toBeOnTheScreen();
    expect(usePrefs.getState().biometricLock).toBe(false);
    expect(useLockMirror.getState().enabled).toBe(false);
  });
});
