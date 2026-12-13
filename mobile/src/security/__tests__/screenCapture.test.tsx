import { act, renderHook, waitFor } from '@testing-library/react-native';
import * as ScreenCapture from 'expo-screen-capture';
import { Platform } from 'react-native';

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
