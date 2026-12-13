import { router } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { features } from '@/config/features';
import { screenRoutes } from '@/navigation/links';
import { usePrefs } from '@/stores/prefs';
import { ListRow } from '@/ui';

/**
 * The settings entry for notifications (filled by phase 4 plan 4 Task 11).
 * While push is on it sums up the minimum severity and the notification
 * content. While it is off it names the hub's own channels (ntfy, Bark,
 * Telegram): no push relay is set up by default (user decision 3, P4-c), so
 * those are how most phones get alerts.
 */
export function NotificationsRow() {
  const { t } = useTranslation();
  const enabled = usePrefs((s) => s.pushEnabled);
  const minSeverity = usePrefs((s) => s.pushMinSeverity);
  const privacy = usePrefs((s) => s.pushPrivacy);
  const subtitle =
    features.push && enabled
      ? t('notifications.summaryOn', {
          severity: t(`severity.${minSeverity}`),
          privacy: privacy === 'full' ? t('notifications.privacyFull') : t('notifications.privacyGeneric'),
        })
      : t('settings.notificationsHint');
  return (
    <ListRow
      title={t('settings.notifications')}
      subtitle={subtitle}
      chevron
      onPress={() => router.push(screenRoutes.notifications)}
    />
  );
}
