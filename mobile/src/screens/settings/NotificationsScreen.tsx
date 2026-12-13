import { useTranslation } from 'react-i18next';

import { EmptyState, Screen } from '@/ui';

/**
 * Placeholder until phase 4 plan 4 adds push notifications (spec
 * clarification 17: must not ship before it is replaced). No push relay is
 * set up (user decision 3), so it shows no push control, only the hub's own
 * channels (ntfy, Bark, Telegram).
 */
export default function NotificationsScreen() {
  const { t } = useTranslation();
  return (
    <Screen bottomInset={false}>
      <EmptyState title={t('settings.notificationsInfoTitle')} message={t('settings.notificationsInfoMessage')} />
    </Screen>
  );
}
