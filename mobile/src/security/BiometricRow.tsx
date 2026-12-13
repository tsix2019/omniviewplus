import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AppState, Platform, Switch } from 'react-native';

import { setLockMirror } from '@/stores/lockMirror';
import { usePrefs } from '@/stores/prefs';
import { useTheme } from '@/theme/ThemeProvider';
import { ListRow } from '@/ui';

import { LOCK_AFTER_MINUTES } from './appLock';
import { type BiometricAvailability, biometricAvailability, outcomeMessageKey, verifyOwner } from './biometrics';
import { useLock } from './lockStore';
import { useLockEnabled } from './lockState';

/**
 * iOS reports no hardware when the user denied the app Face ID, and every
 * current iPhone has Face ID or Touch ID, so there the likelier cause is the
 * permission (review M6).
 */
function noHardwareKey(): string {
  return Platform.OS === 'ios' ? 'lock.biometryOff' : 'lock.noHardware';
}

/**
 * The settings switch for the app lock. Turning it on needs enrolled
 * biometrics and one successful check; turning it off needs one successful
 * check (the device passcode counts, so removed biometrics never trap the
 * owner).
 */
export function BiometricRow() {
  const { t } = useTranslation();
  const { colors } = useTheme();
  // The preference or its secure-storage mirror (P4-q).
  const enabled = useLockEnabled();
  const [problem, setProblem] = useState<string | null>(null);
  const [availability, setAvailability] = useState<BiometricAvailability | null>(null);
  const [pending, setPending] = useState(false);
  const busy = useRef(false);

  // With the lock on, say so when the biometrics have since been removed. Check
  // again on every return to the app: the user may have changed them in the
  // system settings meanwhile (review M7).
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    const check = () => {
      void biometricAvailability().then((result) => {
        if (live) setAvailability(result);
      });
    };
    check();
    const subscription = AppState.addEventListener('change', (next) => {
      if (next === 'active') check();
    });
    return () => {
      live = false;
      subscription.remove();
    };
  }, [enabled]);

  const toggle = async (next: boolean) => {
    if (busy.current) return;
    busy.current = true;
    setPending(true);
    setProblem(null);
    try {
      if (next) {
        const available = await biometricAvailability();
        if (available !== 'available') {
          setProblem(available === 'noHardware' ? noHardwareKey() : 'lock.notEnrolled');
          return;
        }
      }
      const outcome = await verifyOwner({
        message: next ? t('lock.confirmEnable') : t('lock.confirmDisable'),
        cancel: t('common.cancel'),
      });
      if (outcome !== 'success') {
        setProblem(outcomeMessageKey(outcome));
        return;
      }
      // Turning the lock on counts as unlocking this run: the owner just proved
      // it. Done first, so the gate does not flash when the lock turns on.
      if (next) useLock.getState().unlock();
      // The secure-storage mirror before the preference (P4-q): if it cannot be
      // written, the setting does not change, so the records never disagree towards "off".
      if (!(await setLockMirror(next))) {
        setProblem('lock.saveFailed');
        return;
      }
      usePrefs.getState().setBiometricLock(next);
    } finally {
      busy.current = false;
      setPending(false);
    }
  };

  let subtitle = t('lock.rowSubtitle', { minutes: LOCK_AFTER_MINUTES });
  if (problem) subtitle = t(problem);
  else if (enabled && availability !== null && availability !== 'available') subtitle = t('lock.passcodeOnly');

  return (
    <ListRow
      title={t('lock.rowTitle')}
      subtitle={subtitle}
      trailing={
        <Switch
          value={enabled}
          disabled={pending}
          onValueChange={(value) => void toggle(value)}
          accessibilityLabel={t('lock.rowTitle')}
          trackColor={{ true: colors.tint, false: colors.surfaceMuted }}
        />
      }
    />
  );
}
