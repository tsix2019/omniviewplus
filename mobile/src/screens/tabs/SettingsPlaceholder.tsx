import { router } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { routes } from '@/navigation/routes';
import { EmptyState, Screen } from '@/ui';

export default function SettingsPlaceholder() {
  const { t } = useTranslation();
  return (
    <Screen bottomInset={false}>
      <EmptyState
        title={t('settings.placeholderTitle')}
        message={t('settings.placeholderMessage')}
        actionLabel={t('settings.addHub')}
        onAction={() => router.push(routes.connect)}
      />
    </Screen>
  );
}
