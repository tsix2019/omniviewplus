import { router } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { screenRoutes } from '@/navigation/links';
import { ListRow } from '@/ui';

/**
 * Extension point for phase 4 plan 4: replace this file with the real
 * notification settings entry (switch state, minimum severity, privacy).
 *
 * Until then there is no push relay (user decision 3, P4-c), so the row offers
 * no push control: it points to the channels the hub already has. Spec
 * clarification 17: this placeholder must not ship before plan 4 replaces it.
 */
export function NotificationsRow() {
  const { t } = useTranslation();
  return (
    <ListRow
      title={t('settings.notifications')}
      subtitle={t('settings.notificationsHint')}
      onPress={() => router.push(screenRoutes.notifications)}
    />
  );
}
