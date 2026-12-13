import { act, renderHook, waitFor } from '@testing-library/react-native';
import * as ScreenCapture from 'expo-screen-capture';
import { AppState, type AppStateStatus, Platform } from 'react-native';

import { useLockMirror } from '@/stores/lockMirror';
import { usePrefs } from '@/stores/prefs';
import { resetStores } from '@/test/fixtures';

import { CAPTURE_KEY, useCaptureProtection } from '../screenCapture';

const SC = ScreenCapture as unknown as Record<
  | 'preventScreenCaptureAsync'
  | 'allowScreenCaptureAsync'
  | 'enableAppSwitcherProtectionAsync'
  | 'disableAppSwitcherProtectionAsync',
  jest.Mock
>;

beforeEach(async () => {
  await resetStores();
  for (const name of [
    'preventScreenCaptureAsync',
    'allowScreenCaptureAsync',
    'enableAppSwitcherProtectionAsync',
    'disableAppSwitcherProtectionAsync',
  ] as const) {
    SC[name].mockReset().mockResolvedValue(undefined);
  }
});

afterEach(() => {
  jest.restoreAllMocks();
});

describe('screen capture protection (P4-p)', () => {
  it('leaves screenshots alone while the app lock is off', async () => {
    await renderHook(() => useCaptureProtection());
    await waitFor(() => expect(SC.allowScreenCaptureAsync).toHaveBeenCalledWith(CAPTURE_KEY));
    expect(SC.preventScreenCaptureAsync).not.toHaveBeenCalled();
    expect(SC.enableAppSwitcherProtectionAsync).not.toHaveBeenCalled();
  });

  it('blocks screenshots and blurs the iOS app switcher while the lock is on, and stops when it is turned off', async () => {
    usePrefs.getState().setBiometricLock(true);
    await renderHook(() => useCaptureProtection());
    await waitFor(() => expect(SC.preventScreenCaptureAsync).toHaveBeenCalledWith(CAPTURE_KEY));
    expect(SC.enableAppSwitcherProtectionAsync).toHaveBeenCalledWith(1);

    await act(async () => usePrefs.getState().setBiometricLock(false));
    await waitFor(() => expect(SC.allowScreenCaptureAsync).toHaveBeenCalledWith(CAPTURE_KEY));
    expect(SC.disableAppSwitcherProtectionAsync).toHaveBeenCalled();
  });

  it('relies on FLAG_SECURE alone on Android', async () => {
    jest.replaceProperty(Platform, 'OS', 'android');
    usePrefs.getState().setBiometricLock(true);
    await renderHook(() => useCaptureProtection());
    await waitFor(() => expect(SC.preventScreenCaptureAsync).toHaveBeenCalledWith(CAPTURE_KEY));
    expect(SC.enableAppSwitcherProtectionAsync).not.toHaveBeenCalled();
  });

  it('protects when only the secure-storage mirror says the lock is on (P4-q)', async () => {
    useLockMirror.setState({ loaded: true, enabled: true });
    await renderHook(() => useCaptureProtection());
    await waitFor(() => expect(SC.preventScreenCaptureAsync).toHaveBeenCalledWith(CAPTURE_KEY));
  });

  it('survives a module that is not available', async () => {
    SC.preventScreenCaptureAsync.mockRejectedValue(new Error('unavailable'));
    SC.enableAppSwitcherProtectionAsync.mockRejectedValue(new Error('unavailable'));
    usePrefs.getState().setBiometricLock(true);
    const { result } = await renderHook(() => useCaptureProtection());
    await waitFor(() => expect(SC.preventScreenCaptureAsync).toHaveBeenCalled());
    expect(result.current).toBeUndefined();
  });
});

describe('re-applying FLAG_SECURE (re-review M-a)', () => {
  let listener: ((next: AppStateStatus) => void) | null;

  beforeEach(() => {
    listener = null;
    jest.spyOn(AppState, 'addEventListener').mockImplementation((_type, handler) => {
      listener = handler as (next: AppStateStatus) => void;
      return { remove: jest.fn() } as never;
    });
  });

  it('sets the flag again on every return on Android, where a recreated activity loses it', async () => {
    jest.replaceProperty(Platform, 'OS', 'android');
    usePrefs.getState().setBiometricLock(true);
    await renderHook(() => useCaptureProtection());
    await waitFor(() => expect(SC.preventScreenCaptureAsync).toHaveBeenCalledTimes(1));
    SC.allowScreenCaptureAsync.mockClear();

    await act(async () => listener?.('active'));
    await waitFor(() => expect(SC.preventScreenCaptureAsync).toHaveBeenCalledTimes(2));
    // allow first: the module skips prevent for a key it already holds.
    expect(SC.allowScreenCaptureAsync).toHaveBeenCalledWith(CAPTURE_KEY);
    const allowOrder = SC.allowScreenCaptureAsync.mock.invocationCallOrder[0];
    expect(allowOrder).toBeLessThan(SC.preventScreenCaptureAsync.mock.invocationCallOrder[1]);
  });

  it('does nothing on return while the lock is off, or on iOS', async () => {
    await renderHook(() => useCaptureProtection());
    await act(async () => listener?.('active'));
    expect(SC.preventScreenCaptureAsync).not.toHaveBeenCalled();

    usePrefs.getState().setBiometricLock(true);
    await waitFor(() => expect(SC.preventScreenCaptureAsync).toHaveBeenCalledTimes(1));
    await act(async () => listener?.('active'));
    expect(SC.preventScreenCaptureAsync).toHaveBeenCalledTimes(1);
  });
});
