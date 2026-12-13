import { act, fireEvent, screen, waitFor } from '@testing-library/react-native';
import AsyncStorage from '@react-native-async-storage/async-storage';
import * as LocalAuthentication from 'expo-local-authentication';
import * as SecureStore from 'expo-secure-store';
import { AccessibilityInfo, AppState, type AppStateStatus, BackHandler, Platform, Text } from 'react-native';

import { LOCK_MIRROR_KEY, loadLockMirror, useLockMirror } from '@/stores/lockMirror';
import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';
import { renderWithProviders } from '@/test/render';

import { LOCK_AFTER_MS } from '../appLock';
import { LockGate, LockGuard } from '../LockGate';
import { __resetLockForTests, useLock } from '../lockStore';

const authenticateAsync = LocalAuthentication.authenticateAsync as jest.Mock;
let appStateListener: ((next: AppStateStatus) => void) | null = null;
const appState = AppState as unknown as { currentState: AppStateStatus | undefined };
const initialAppState = appState.currentState;
let dateNow: jest.SpyInstance<number, []>;
let perfNow: jest.SpyInstance<number, []>;

function setClock(wall: number, elapsed: number = wall): void {
  dateNow.mockReturnValue(wall);
  perfNow.mockReturnValue(elapsed);
}

async function moveTo(next: AppStateStatus): Promise<void> {
  await act(async () => appStateListener?.(next));
}

/** A pending system prompt the test settles by hand. */
function holdPrompt(): (result: LocalAuthentication.LocalAuthenticationResult) => Promise<void> {
  let settle: (result: LocalAuthentication.LocalAuthenticationResult) => void = () => {};
  authenticateAsync.mockImplementationOnce(() => new Promise((resolve) => (settle = resolve)));
  return async (result) => {
    await act(async () => settle(result));
  };
}

async function renderApp(): Promise<void> {
  await renderWithProviders(
    <>
      <LockGuard>
        <Text>Server data</Text>
      </LockGuard>
      <LockGate />
    </>,
  );
}

beforeEach(async () => {
  await resetStores();
  __resetLockForTests();
  authenticateAsync.mockReset();
  authenticateAsync.mockResolvedValue({ success: true });
  appStateListener = null;
  jest.spyOn(AppState, 'addEventListener').mockImplementation((_type, listener) => {
    appStateListener = listener as (next: AppStateStatus) => void;
    return { remove: jest.fn() } as never;
  });
  dateNow = jest.spyOn(Date, 'now');
  perfNow = jest.spyOn(performance, 'now');
  setClock(1_000_000, 5_000);
});

afterEach(() => {
  jest.restoreAllMocks();
  appState.currentState = initialAppState;
});

describe('LockGate', () => {
  it('stays out of the way when the lock is off', async () => {
    await renderApp();
    await waitFor(() => expect(screen.queryByTestId('lock-gate')).toBeNull());
    expect(screen.getByText('Server data')).toBeOnTheScreen();
    expect(authenticateAsync).not.toHaveBeenCalled();
  });

  it('does not cover the app in the background when the lock is off', async () => {
    await renderApp();
    await waitFor(() => expect(appStateListener).not.toBeNull());
    await moveTo('background');
    expect(screen.queryByTestId('lock-gate')).toBeNull();
    setClock(1_000_000 + 10 * LOCK_AFTER_MS);
    await moveTo('active');
    expect(screen.queryByTestId('lock-gate')).toBeNull();
    expect(authenticateAsync).not.toHaveBeenCalled();
  });

  it('hides the app on a cold start until the owner is verified', async () => {
    usePrefs.getState().setBiometricLock(true);
    const settle = holdPrompt();
    await renderApp();
    await waitFor(() => expect(authenticateAsync).toHaveBeenCalledTimes(1));
    expect(screen.getByTestId('lock-gate')).toBeOnTheScreen();
    expect(screen.getByText('OmniViewPlus is locked')).toBeOnTheScreen();
    // The content behind the gate is hidden from screen readers and touch.
    expect(screen.queryByText('Server data')).toBeNull();

    await settle({ success: true });
    await waitFor(() => expect(screen.queryByTestId('lock-gate')).toBeNull());
    expect(useLock.getState().phase).toBe('unlocked');
    expect(screen.getByText('Server data')).toBeOnTheScreen();
  });

  it('allows the device passcode as a fallback', async () => {
    usePrefs.getState().setBiometricLock(true);
    await renderApp();
    await waitFor(() => expect(authenticateAsync).toHaveBeenCalledTimes(1));
    expect(authenticateAsync).toHaveBeenCalledWith(
      expect.objectContaining({ promptMessage: 'Unlock OmniViewPlus', disableDeviceFallback: false }),
    );
  });

  it('offers to try again after a failed attempt', async () => {
    usePrefs.getState().setBiometricLock(true);
    authenticateAsync.mockResolvedValueOnce({ success: false, error: 'user_cancel' });
    await renderApp();
    expect(await screen.findByText('Authentication failed. Try again.')).toBeOnTheScreen();
    expect(useLock.getState().phase).toBe('cold');
    await fireEvent.press(screen.getByRole('button', { name: 'Unlock' }));
    await waitFor(() => expect(screen.queryByTestId('lock-gate')).toBeNull());
  });

  it('stays locked through repeated failures and never asks again by itself', async () => {
    usePrefs.getState().setBiometricLock(true);
    authenticateAsync.mockResolvedValue({ success: false, error: 'authentication_failed' });
    await renderApp();
    expect(await screen.findByText('Authentication failed. Try again.')).toBeOnTheScreen();

    for (let attempt = 2; attempt <= 4; attempt += 1) {
      await fireEvent.press(screen.getByRole('button', { name: 'Unlock' }));
      await waitFor(() => expect(authenticateAsync).toHaveBeenCalledTimes(attempt));
      expect(await screen.findByText('Authentication failed. Try again.')).toBeOnTheScreen();
    }
    expect(screen.getByTestId('lock-gate')).toBeOnTheScreen();
    expect(screen.queryByText('Server data')).toBeNull();
    expect(authenticateAsync).toHaveBeenCalledTimes(4);

    authenticateAsync.mockResolvedValue({ success: true });
    await fireEvent.press(screen.getByRole('button', { name: 'Unlock' }));
    await waitFor(() => expect(screen.queryByTestId('lock-gate')).toBeNull());
  });

  it('treats a prompt that throws as a failure', async () => {
    usePrefs.getState().setBiometricLock(true);
    authenticateAsync.mockRejectedValueOnce(new Error('no activity'));
    await renderApp();
    expect(await screen.findByText('Authentication failed. Try again.')).toBeOnTheScreen();
    expect(screen.getByTestId('lock-gate')).toBeOnTheScreen();
  });

  it('starts one prompt at a time', async () => {
    usePrefs.getState().setBiometricLock(true);
    authenticateAsync.mockResolvedValueOnce({ success: false, error: 'user_cancel' });
    await renderApp();
    await screen.findByText('Authentication failed. Try again.');
    const settle = holdPrompt();
    const unlock = screen.getByRole('button', { name: 'Unlock' });
    await fireEvent.press(unlock);
    await fireEvent.press(unlock);
    expect(authenticateAsync).toHaveBeenCalledTimes(2);
    await settle({ success: true });
    await waitFor(() => expect(screen.queryByTestId('lock-gate')).toBeNull());
  });

  it('explains a lockout after too many attempts', async () => {
    usePrefs.getState().setBiometricLock(true);
    authenticateAsync.mockResolvedValueOnce({ success: false, error: 'lockout' });
    await renderApp();
    expect(
      await screen.findByText('Too many failed attempts. Unlock with the device passcode or try again later.'),
    ).toBeOnTheScreen();
    expect(screen.getByTestId('lock-gate')).toBeOnTheScreen();
  });

  it.each(['not_enrolled', 'passcode_not_set', 'not_available'] as const)(
    'stays locked and explains what to set up when the device cannot verify anyone (%s)',
    async (error) => {
      usePrefs.getState().setBiometricLock(true);
      authenticateAsync.mockResolvedValueOnce({ success: false, error });
      await renderApp();
      expect(
        await screen.findByText(
          'This device has no Face ID, fingerprint or passcode the app can use. Set one up in the system settings, then tap Unlock.',
        ),
      ).toBeOnTheScreen();
      expect(useLock.getState().phase).not.toBe('unlocked');
      expect(screen.queryByText('Server data')).toBeNull();

      // Once a passcode or biometric is set up, the same button unlocks.
      await fireEvent.press(screen.getByRole('button', { name: 'Unlock' }));
      await waitFor(() => expect(screen.queryByTestId('lock-gate')).toBeNull());
    },
  );

  it('covers the app the moment it leaves the foreground and uncovers it on a quick return (C5)', async () => {
    usePrefs.getState().setBiometricLock(true);
    useLock.getState().unlock();
    await renderApp();
    await waitFor(() => expect(appStateListener).not.toBeNull());
    expect(screen.queryByTestId('lock-gate')).toBeNull();

    await moveTo('inactive');
    expect(screen.getByTestId('lock-gate')).toBeOnTheScreen();
    expect(screen.queryByText('Server data')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Unlock' })).toBeNull();

    await moveTo('background');
    expect(screen.getByTestId('lock-gate')).toBeOnTheScreen();

    setClock(1_000_000 + 60_000, 5_000 + 60_000);
    await moveTo('active');
    expect(screen.queryByTestId('lock-gate')).toBeNull();
    expect(screen.getByText('Server data')).toBeOnTheScreen();
    expect(authenticateAsync).not.toHaveBeenCalled();
  });

  it('locks again after five minutes in the background', async () => {
    usePrefs.getState().setBiometricLock(true);
    useLock.getState().unlock();
    await renderApp();
    await waitFor(() => expect(appStateListener).not.toBeNull());

    authenticateAsync.mockResolvedValue({ success: false, error: 'user_cancel' });
    await moveTo('inactive');
    setClock(1_000_000 + 2_000, 5_000 + 2_000);
    await moveTo('background');
    // Measured from the moment the app first left the foreground.
    setClock(1_000_000 + LOCK_AFTER_MS, 5_000 + LOCK_AFTER_MS);
    await moveTo('active');
    expect(await screen.findByTestId('lock-gate')).toBeOnTheScreen();
    expect(useLock.getState().phase).toBe('locked');
    await waitFor(() => expect(authenticateAsync).toHaveBeenCalledTimes(1));
    expect(await screen.findByRole('button', { name: 'Unlock' })).toBeOnTheScreen();
  });

  it('locks when the device clock was turned back while away (C6)', async () => {
    usePrefs.getState().setBiometricLock(true);
    useLock.getState().unlock();
    await renderApp();
    await waitFor(() => expect(appStateListener).not.toBeNull());

    authenticateAsync.mockResolvedValue({ success: false, error: 'user_cancel' });
    await moveTo('background');
    // Ten minutes really passed, but the clock now reads one minute later.
    setClock(1_000_000 + 60_000, 5_000 + 10 * 60_000);
    await moveTo('active');
    expect(useLock.getState().phase).toBe('locked');
    expect(await screen.findByTestId('lock-gate')).toBeOnTheScreen();
  });

  it('does not ask again when the system prompt itself makes the app inactive', async () => {
    usePrefs.getState().setBiometricLock(true);
    const settle = holdPrompt();
    await renderApp();
    await waitFor(() => expect(authenticateAsync).toHaveBeenCalledTimes(1));

    // iOS: the Face ID sheet makes the app inactive; cancelling returns it to active.
    await moveTo('inactive');
    expect(screen.getByText('OmniViewPlus is locked')).toBeOnTheScreen();
    await settle({ success: false, error: 'user_cancel' });
    await moveTo('active');
    expect(await screen.findByText('Authentication failed. Try again.')).toBeOnTheScreen();
    expect(authenticateAsync).toHaveBeenCalledTimes(1);
  });

  it('waits for the foreground before asking on a cold start in the background', async () => {
    usePrefs.getState().setBiometricLock(true);
    // A start without UI (for example from a notification action).
    appState.currentState = 'background';
    await renderApp();
    await waitFor(() => expect(appStateListener).not.toBeNull());
    expect(screen.getByTestId('lock-gate')).toBeOnTheScreen();
    expect(authenticateAsync).not.toHaveBeenCalled();

    await moveTo('active');
    await waitFor(() => expect(authenticateAsync).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(screen.queryByTestId('lock-gate')).toBeNull());
  });
});

describe('LockGate hardening (review M4, M5)', () => {
  let backHandlers: Parameters<typeof BackHandler.addEventListener>[1][];

  beforeEach(() => {
    backHandlers = [];
    jest.spyOn(BackHandler, 'addEventListener').mockImplementation((_event, handler) => {
      backHandlers.push(handler);
      return {
        remove: () => {
          backHandlers = backHandlers.filter((h) => h !== handler);
        },
      };
    });
  });

  it('swallows the Android back button while the gate is up, and lets it through after unlock', async () => {
    usePrefs.getState().setBiometricLock(true);
    const settle = holdPrompt();
    await renderApp();
    await waitFor(() => expect(backHandlers).toHaveLength(1));
    expect(backHandlers[0]({} as never)).toBe(true);

    await settle({ success: true });
    await waitFor(() => expect(screen.queryByTestId('lock-gate')).toBeNull());
    expect(backHandlers).toHaveLength(0);
  });

  it('swallows the back button under the cover too', async () => {
    usePrefs.getState().setBiometricLock(true);
    useLock.getState().unlock();
    await renderApp();
    await waitFor(() => expect(appStateListener).not.toBeNull());
    expect(backHandlers).toHaveLength(0);
    await moveTo('inactive');
    expect(backHandlers).toHaveLength(1);
    expect(backHandlers[0]({} as never)).toBe(true);
  });

  it('keeps the lock screen scrollable so Unlock stays reachable at large text sizes', async () => {
    usePrefs.getState().setBiometricLock(true);
    authenticateAsync.mockResolvedValueOnce({ success: false, error: 'not_enrolled' });
    await renderApp();
    await screen.findByRole('button', { name: 'Unlock' });
    expect(screen.getByTestId('lock-gate-scroll').type).toBe('RCTScrollView');
  });

  it('announces a failure on iOS, where the live region is not read', async () => {
    const announce = jest.spyOn(AccessibilityInfo, 'announceForAccessibility').mockImplementation(() => {});
    usePrefs.getState().setBiometricLock(true);
    authenticateAsync.mockResolvedValueOnce({ success: false, error: 'lockout' });
    await renderApp();
    await screen.findByText('Too many failed attempts. Unlock with the device passcode or try again later.');
    expect(announce).toHaveBeenCalledWith(
      'Too many failed attempts. Unlock with the device passcode or try again later.',
    );
  });

  it('leaves the announcement to the live region on Android', async () => {
    jest.replaceProperty(Platform, 'OS', 'android');
    const announce = jest.spyOn(AccessibilityInfo, 'announceForAccessibility').mockImplementation(() => {});
    usePrefs.getState().setBiometricLock(true);
    authenticateAsync.mockResolvedValueOnce({ success: false, error: 'user_cancel' });
    await renderApp();
    await screen.findByText('Authentication failed. Try again.');
    expect(announce).not.toHaveBeenCalled();
  });
});

describe('LockGate with the secure-storage mirror (P4-q)', () => {
  const getItem = SecureStore.getItemAsync as jest.Mock;

  it('stays locked when the stored preferences are damaged but the mirror says the lock is on', async () => {
    await SecureStore.setItemAsync(LOCK_MIRROR_KEY, '1');
    await loadLockMirror();
    await AsyncStorage.setItem('ovp.prefs.v1', '{not json');
    await usePrefs.persist.rehydrate();
    expect(usePrefs.getState().biometricLock).toBe(false);

    const settle = holdPrompt();
    await renderApp();
    await waitFor(() => expect(authenticateAsync).toHaveBeenCalledTimes(1));
    expect(screen.getByTestId('lock-gate')).toBeOnTheScreen();
    expect(screen.queryByText('Server data')).toBeNull();
    await settle({ success: true });
    await waitFor(() => expect(screen.queryByTestId('lock-gate')).toBeNull());
  });

  it('stays locked when the mirror cannot be read and the preferences say the lock is on', async () => {
    getItem.mockRejectedValueOnce(new Error('keystore'));
    await loadLockMirror();
    expect(useLockMirror.getState()).toMatchObject({ loaded: true, readFailed: true });
    usePrefs.getState().setBiometricLock(true);
    const settle = holdPrompt();
    await renderApp();
    await waitFor(() => expect(authenticateAsync).toHaveBeenCalledTimes(1));
    expect(screen.getByTestId('lock-gate')).toBeOnTheScreen();
    await settle({ success: false, error: 'user_cancel' });
    expect(screen.getByTestId('lock-gate')).toBeOnTheScreen();
  });

  it('locks at once when a late mirror answer says the lock is on (re-review I-B)', async () => {
    // The read timed out: the preference (off) decided and the app is in use.
    useLockMirror.setState({ loaded: true, enabled: false, readFailed: true });
    const settle = holdPrompt();
    await renderApp();
    await waitFor(() => expect(appStateListener).not.toBeNull());
    expect(screen.queryByTestId('lock-gate')).toBeNull();

    await act(async () => useLockMirror.setState({ enabled: true, readFailed: false }));
    expect(screen.getByTestId('lock-gate')).toBeOnTheScreen();
    expect(screen.queryByText('Server data')).toBeNull();
    await waitFor(() => expect(authenticateAsync).toHaveBeenCalledTimes(1));
    await settle({ success: true });
    await waitFor(() => expect(screen.queryByTestId('lock-gate')).toBeNull());
  });

  it('reads a failed mirror again on return to the app (re-review M-c)', async () => {
    getItem.mockRejectedValueOnce(new Error('before first unlock'));
    await loadLockMirror();
    await renderApp();
    await waitFor(() => expect(appStateListener).not.toBeNull());
    expect(screen.queryByTestId('lock-gate')).toBeNull();

    await SecureStore.setItemAsync(LOCK_MIRROR_KEY, '1');
    authenticateAsync.mockResolvedValue({ success: false, error: 'user_cancel' });
    await moveTo('background');
    await moveTo('active');
    await waitFor(() => expect(useLockMirror.getState()).toMatchObject({ enabled: true, readFailed: false }));
    expect(screen.getByTestId('lock-gate')).toBeOnTheScreen();
  });

  it('writes the mirror for a lock that was turned on before the mirror existed', async () => {
    usePrefs.getState().setBiometricLock(true);
    await renderApp();
    await waitFor(async () => expect(await SecureStore.getItemAsync(LOCK_MIRROR_KEY)).toBe('1'));
    expect(useLockMirror.getState().enabled).toBe(true);
  });
});
