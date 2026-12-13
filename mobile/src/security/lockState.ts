import { AccessibilityInfo } from 'react-native';

import { useStoresHydrated } from '@/stores/hydration';
import { useLockMirror } from '@/stores/lockMirror';
import { isStoreLoaded, onStoreLoaded } from '@/stores/persistSafety';
import { usePrefs } from '@/stores/prefs';

import { type GateView, gateView, lockObscures } from './appLock';
import { useLock } from './lockStore';

/**
 * Whether the app lock is on: the preference or its secure-storage mirror
 * says so (P4-q). A damaged preference reads as off, so it never turns the
 * lock off on its own.
 */
export function useLockEnabled(): boolean {
  const pref = usePrefs((state) => state.biometricLock);
  const mirror = useLockMirror((state) => state.enabled);
  return pref || mirror;
}

/** The same as useLockEnabled, read once outside React. */
export function lockEnabledNow(): boolean {
  return usePrefs.getState().biometricLock || useLockMirror.getState().enabled;
}

/** What the gate draws right now. */
export function useGateView(): GateView {
  const hydrated = useStoresHydrated();
  const enabled = useLockEnabled();
  const phase = useLock((state) => state.phase);
  const away = useLock((state) => state.away);
  return gateView({ hydrated, enabled, phase, away });
}

/**
 * True while the lock screen or the cover hides the app. Screens behind it
 * keep fetching (nothing is shown), but must not use the camera, ask for
 * permissions or speak (review M3).
 */
export function useAppObscured(): boolean {
  const enabled = useLockEnabled();
  const phase = useLock((state) => state.phase);
  const away = useLock((state) => state.away);
  return lockObscures({ enabled, phase, away });
}

/**
 * Whether the lock preference and its secure-storage mirror have been read.
 * Before that both read as "off", which says nothing (the gate draws its
 * cover until the stores are hydrated).
 */
function lockStateKnown(): boolean {
  return isStoreLoaded(usePrefs) && useLockMirror.getState().loaded;
}

/**
 * The same as useAppObscured, read once outside React (callbacks, promise
 * handlers). Also true while the lock state is not known yet (cold start,
 * fail closed): code outside React can run before the stores are hydrated.
 */
export function isAppObscured(): boolean {
  if (!lockStateKnown()) return true;
  const { phase, away } = useLock.getState();
  return lockObscures({ enabled: lockEnabledNow(), phase, away });
}

/**
 * Resolves once nothing covers the app (isAppObscured is false). A system
 * dialog such as the notification permission prompt stays above the lock
 * overlay, so code outside React waits on this before opening one.
 */
export function whenUnobscured(): Promise<void> {
  if (!isAppObscured()) return Promise.resolve();
  return new Promise((resolve) => {
    const offs: (() => void)[] = [];
    const check = () => {
      if (isAppObscured()) return;
      for (const off of offs) off();
      resolve();
    };
    offs.push(
      useLock.subscribe(check),
      usePrefs.subscribe(check),
      onStoreLoaded(usePrefs, check),
      useLockMirror.subscribe(check),
    );
  });
}

/**
 * Screen-reader announcement from a screen, dropped while the app is
 * obscured: a screen behind the lock must not read out what it shows.
 */
export function announceUnlessLocked(
  message: string,
  options?: Parameters<typeof AccessibilityInfo.announceForAccessibilityWithOptions>[1],
): void {
  if (isAppObscured()) return;
  if (options) AccessibilityInfo.announceForAccessibilityWithOptions(message, options);
  else AccessibilityInfo.announceForAccessibility(message);
}
