import { useTranslation } from 'react-i18next';

import { TabStack } from '@/navigation/TabStack';

export default function OverviewLayout() {
  const { t } = useTranslation();
  return <TabStack title={t('tabs.overview')} />;
}
