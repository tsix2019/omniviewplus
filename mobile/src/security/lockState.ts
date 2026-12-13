import { AccessibilityInfo } from 'react-native';

import { useStoresHydrated } from '@/stores/hydration';
import { usePrefs } from '@/stores/prefs';

import { type GateView, gateView, lockObscures } from './appLock';
import { useLock } from './lockStore';

/** What the gate draws right now. */
export function useGateView(): GateView {
  const hydrated = useStoresHydrated();
  const enabled = usePrefs((state) => state.biometricLock);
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
  const enabled = usePrefs((state) => state.biometricLock);
  const phase = useLock((state) => state.phase);
  const away = useLock((state) => state.away);
  return lockObscures({ enabled, phase, away });
}

/** The same as useAppObscured, read once outside React (callbacks, promise handlers). */
export function isAppObscured(): boolean {
  const { phase, away } = useLock.getState();
  return lockObscures({ enabled: usePrefs.getState().biometricLock, phase, away });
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
