import { Stack } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { useStackScreenOptions } from '@/navigation/stackColors';

export default function ConnectLayout() {
  const { t } = useTranslation();
  const screenOptions = useStackScreenOptions();
  return (
    <Stack screenOptions={screenOptions}>
      <Stack.Screen name="index" options={{ title: t('common.appName'), headerLargeTitleEnabled: true }} />
      <Stack.Screen name="scan" options={{ title: t('connect.scanTitle') }} />
      <Stack.Screen name="manual" options={{ title: t('connect.manualTitle') }} />
      <Stack.Screen name="pair" options={{ title: t('connect.pairTitle') }} />
    </Stack>
  );
}
