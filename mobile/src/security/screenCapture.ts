import * as ScreenCapture from 'expo-screen-capture';
import { useEffect } from 'react';
import { Platform } from 'react-native';

import { useLockEnabled } from './lockState';

/** The key this app's protection is held under (expo-screen-capture counts keys). */
export const CAPTURE_KEY = 'ovp.appLock';

/**
 * P4-p: while the app lock is on, block screenshots and screen recording
 * (Android FLAG_SECURE, which also blanks the Recents thumbnail) and blur the
 * iOS app switcher snapshot natively, so the snapshot no longer depends on
 * the JS cover being drawn in time (C5). Off when the lock is off, so users
 * without the lock can take screenshots. Failures are ignored: the JS cover
 * still applies.
 */
async function applyCaptureProtection(enabled: boolean): Promise<void> {
  try {
    if (enabled) await ScreenCapture.preventScreenCaptureAsync(CAPTURE_KEY);
    else await ScreenCapture.allowScreenCaptureAsync(CAPTURE_KEY);
  } catch {
    // Not available on this device or build.
  }
  if (Platform.OS !== 'ios') return;
  try {
    if (enabled) await ScreenCapture.enableAppSwitcherProtectionAsync(1);
    else await ScreenCapture.disableAppSwitcherProtectionAsync();
  } catch {
    // Not available on this device or build.
  }
}

/** Mounted once, by LockGate in the root layout. */
export function useCaptureProtection(): void {
  const enabled = useLockEnabled();
  useEffect(() => {
    void applyCaptureProtection(enabled);
  }, [enabled]);
}
