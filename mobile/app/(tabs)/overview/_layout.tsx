import { Stack } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { useStackScreenOptions } from '@/navigation/stackColors';

/**
 * The overview tab's stack (p4-02 convention: a tab with sub-screens uses its
 * own Stack instead of TabStack). The index keeps TabStack's large title;
 * /overview/probes opens the probe list inside the tab.
 */
export default function OverviewLayout() {
  const { t } = useTranslation();
  const screenOptions = useStackScreenOptions();
  return (
    <Stack screenOptions={screenOptions}>
      <Stack.Screen name="index" options={{ title: t('tabs.overview'), headerLargeTitleEnabled: true }} />
      <Stack.Screen name="probes" options={{ title: t('probe.listTitle') }} />
    </Stack>
  );
}
