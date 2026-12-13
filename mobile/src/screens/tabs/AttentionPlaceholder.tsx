import { useTranslation } from 'react-i18next';

import { EmptyState, Screen } from '@/ui';

export default function AttentionPlaceholder() {
  const { t } = useTranslation();
  return (
    <Screen bottomInset={false}>
      <EmptyState title={t('attention.placeholderTitle')} message={t('attention.placeholderMessage')} />
    </Screen>
  );
}
