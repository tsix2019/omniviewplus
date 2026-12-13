import { Stack } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { useStackScreenOptions } from '@/navigation/stackColors';

// The overview's hub card opens /settings/hubs from another tab: keep the
// settings index below it so Back leads there (expo-router's anchor).
export const unstable_settings = { anchor: 'index' };

/**
 * The settings tab's stack (p4-02 convention: a tab with sub-screens uses its
 * own Stack instead of TabStack). Plan 4 Task 12 added <Stack.Screen name="about">,
 * Task 11 <Stack.Screen name="widgets">.
 */
export default function SettingsLayout() {
  const { t } = useTranslation();
  const screenOptions = useStackScreenOptions();
  return (
    <Stack screenOptions={screenOptions}>
      <Stack.Screen name="index" options={{ title: t('tabs.settings'), headerLargeTitleEnabled: true }} />
      <Stack.Screen name="hubs" options={{ title: t('hubs.title') }} />
      <Stack.Screen name="notifications" options={{ title: t('settings.notificationsSection') }} />
      <Stack.Screen name="status-pages" options={{ title: t('statusPages.title') }} />
      <Stack.Screen name="about" options={{ title: t('about.title') }} />
      <Stack.Screen name="widgets" options={{ title: t('widgets.title') }} />
    </Stack>
  );
}
