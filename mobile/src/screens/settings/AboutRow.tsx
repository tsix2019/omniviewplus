import { router } from 'expo-router';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';

import { Section } from '@/components/Section';
import { screenRoutes } from '@/navigation/links';
import { Card, ListRow } from '@/ui';

/**
 * Extension point for phase 4 plan 4 (filled by Task 12): the "About"
 * section with a row that opens /settings/about. The about screen's update
 * and donate links read features.inAppUpdate / features.donateLinks (the
 * store channel hides them).
 */
export function AboutRow(): ReactElement | null {
  const { t } = useTranslation();
  return (
    <Section title={t('about.title')} testID="about-row">
      <Card padded={false}>
        <ListRow title={t('about.title')} chevron onPress={() => router.push(screenRoutes.about)} />
      </Card>
    </Section>
  );
}
