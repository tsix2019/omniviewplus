import { useTranslation } from 'react-i18next';

import { EmptyState, Screen } from '@/ui';

export default function AlertsPlaceholder() {
  const { t } = useTranslation();
  return (
    <Screen bottomInset={false}>
      <EmptyState title={t('alerts.placeholderTitle')} message={t('alerts.placeholderMessage')} />
    </Screen>
  );
}
