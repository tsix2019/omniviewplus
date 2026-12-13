import { useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Switch } from 'react-native';

import { usePrefs } from '@/stores/prefs';
import { useTheme } from '@/theme/ThemeProvider';
import { ListRow } from '@/ui';

import { LOCK_AFTER_MINUTES } from './appLock';
import { type BiometricAvailability, biometricAvailability, outcomeMessageKey, verifyOwner } from './biometrics';
import { useLock } from './lockStore';

/**
 * The settings switch for the app lock. Turning it on needs enrolled
 * biometrics and one successful check; turning it off needs one successful
 * check (the device passcode counts, so removed biometrics never trap the
 * owner).
 */
export function BiometricRow() {
  const { t } = useTranslation();
  const { colors } = useTheme();
  const enabled = usePrefs((state) => state.biometricLock);
  const [problem, setProblem] = useState<string | null>(null);
  const [availability, setAvailability] = useState<BiometricAvailability | null>(null);
  const [pending, setPending] = useState(false);
  const busy = useRef(false);

  // With the lock on, say so when the biometrics have since been removed.
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    void biometricAvailability().then((result) => {
      if (live) setAvailability(result);
    });
    return () => {
      live = false;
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
          setProblem(available === 'noHardware' ? 'lock.noHardware' : 'lock.notEnrolled');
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
      // Turning the lock on counts as unlocking this run: the owner just proved it.
      if (next) useLock.getState().unlock();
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
