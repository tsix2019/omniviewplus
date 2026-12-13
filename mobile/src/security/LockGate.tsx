import { type ReactNode, useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AccessibilityInfo, AppState, BackHandler, Keyboard, Platform, ScrollView, StyleSheet, View } from 'react-native';

import { loadLockMirror, setLockMirror, useLockMirror } from '@/stores/lockMirror';
import { usePrefs } from '@/stores/prefs';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Button } from '@/ui';

import { readClock, shouldLockOnResume } from './appLock';
import { type AuthOutcome, outcomeMessageKey, verifyOwner } from './biometrics';
import { useLock } from './lockStore';
import { lockEnabledNow, useGateView } from './lockState';
import { useCaptureProtection } from './screenCapture';

/**
 * Records when the app leaves the foreground and decides on its return:
 * leaving (inactive or background) covers the app at once (C5); coming back
 * after 5 minutes or more, by either clock (C6), locks it.
 */
function useAppLockLifecycle(): void {
  useEffect(() => {
    // A start in the background (no UI yet) counts as away until the app comes forward.
    if (AppState.currentState === 'background') useLock.getState().markBackground(readClock());
    const subscription = AppState.addEventListener('change', (next) => {
      const lock = useLock.getState();
      if (next === 'active') {
        lock.markForeground(shouldLockOnResume(lockEnabledNow(), lock.backgroundAt, readClock()));
        // A mirror that could not be read (for example before the first unlock
        // after a reboot) is read again; an "on" answer locks at once (re-review M-c).
        if (useLockMirror.getState().readFailed) void loadLockMirror();
      } else if (next === 'inactive' || next === 'background') {
        lock.markBackground(readClock());
      }
    });
    return () => subscription.remove();
  }, []);
}

/**
 * Wraps the app's screens. While the gate is drawn they are hidden from screen
 * readers and take no touches, so nothing behind the lock, such as a pairing
 * confirmation opened by an ovp://pair link, can be read or pressed until the
 * owner unlocks.
 */
export function LockGuard({ children }: { children: ReactNode }) {
  const hidden = useGateView() !== 'none';
  return (
    <View
      style={styles.fill}
      pointerEvents={hidden ? 'none' : 'auto'}
      accessibilityElementsHidden={hidden}
      importantForAccessibility={hidden ? 'no-hide-descendants' : 'auto'}
    >
      {children}
    </View>
  );
}

/**
 * A lock turned on before the secure-storage mirror existed (or whose mirror
 * write was lost) gets its mirror written, so a later damaged preference
 * cannot turn it off (P4-q). Never clears the mirror: only the settings
 * switch does, after a successful check.
 */
function useMirrorRepair(): void {
  const loaded = useLockMirror((state) => state.loaded);
  const checked = useRef(false);
  // Once, at start-up: later changes go through the settings switch, which
  // writes the mirror before the preference.
  useEffect(() => {
    if (!loaded || checked.current) return;
    checked.current = true;
    if (usePrefs.getState().biometricLock && !useLockMirror.getState().enabled) void setLockMirror(true);
  }, [loaded]);
}

/** Drawn over the whole app by the root layout, after the screens. */
export function LockGate() {
  useAppLockLifecycle();
  useMirrorRepair();
  useCaptureProtection();
  const { t } = useTranslation();
  const { colors, spacing } = useTheme();
  const view = useGateView();
  const locks = useLock((state) => state.locks);
  const away = useLock((state) => state.away);
  const [problem, setProblem] = useState<Exclude<AuthOutcome, 'success'> | null>(null);
  const [pending, setPending] = useState(false);
  const busy = useRef(false);
  const askedFor = useRef<number | null>(null);

  const unlock = useCallback(async () => {
    if (busy.current) return;
    busy.current = true;
    setPending(true);
    setProblem(null);
    const outcome = await verifyOwner({ message: t('lock.prompt'), cancel: t('common.cancel') });
    busy.current = false;
    setPending(false);
    if (outcome === 'success') {
      useLock.getState().unlock();
      return;
    }
    setProblem(outcome);
    // The message's live region is read on Android only; iOS needs an announcement.
    if (Platform.OS === 'ios') AccessibilityInfo.announceForAccessibility(t(outcomeMessageKey(outcome)));
  }, [t]);

  // Ask once by itself each time the app locks (and on a cold start), and only
  // in the foreground. Never again after a failure: on iOS the system prompt
  // makes the app inactive, so re-asking on every return would loop.
  useEffect(() => {
    // Read the store, not the render: the lifecycle effect above may have just marked a start in the background.
    if (view !== 'lock' || away || useLock.getState().away || askedFor.current === locks) return;
    askedFor.current = locks;
    void unlock();
  }, [view, away, locks, unlock]);

  // A keyboard left open by a screen would sit above the gate.
  useEffect(() => {
    if (view !== 'none') Keyboard.dismiss();
  }, [view]);

  // Android back must not change the navigation behind the gate (review M4).
  const gated = view !== 'none';
  useEffect(() => {
    if (!gated) return;
    const subscription = BackHandler.addEventListener('hardwareBackPress', () => true);
    return () => subscription.remove();
  }, [gated]);

  if (view === 'none') return null;
  return (
    <View
      testID="lock-gate"
      accessibilityViewIsModal
      style={[StyleSheet.absoluteFill, styles.gate, { backgroundColor: colors.background }]}
    >
      {view === 'lock' ? (
        // Scrolls so Unlock stays reachable at the largest text sizes (review M5).
        <ScrollView
          testID="lock-gate-scroll"
          contentContainerStyle={{ flexGrow: 1, justifyContent: 'center', padding: spacing.xl, gap: spacing.lg }}
        >
          <AppText variant="title" align="center" accessibilityRole="header">
            {t('lock.title')}
          </AppText>
          <AppText variant="body" tone="secondary" align="center">
            {t('lock.message')}
          </AppText>
          {problem ? (
            <AppText variant="body" tone="danger" align="center" accessibilityLiveRegion="polite">
              {t(outcomeMessageKey(problem))}
            </AppText>
          ) : null}
          <Button label={t('lock.unlock')} loading={pending} onPress={() => void unlock()} />
        </ScrollView>
      ) : null}
    </View>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1 },
  // elevation: on Android a native view with elevation (the tab bar) would otherwise draw above the gate.
  gate: { zIndex: 1000, elevation: 1000 },
});
