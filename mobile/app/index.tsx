import { Redirect } from 'expo-router';
import { View } from 'react-native';

import { startRoute } from '@/navigation/routes';
import { useHubs } from '@/stores/hubs';
import { useStoresHydrated } from '@/stores/hydration';
import { useTheme } from '@/theme/ThemeProvider';

/** Start screen: waits for the stored hubs, then opens the tabs or the add-hub flow. */
export default function Index() {
  const hydrated = useStoresHydrated();
  const target = useHubs(startRoute);
  const { colors } = useTheme();

  // The root layout already waits for the stores; kept so this screen stays
  // correct on its own (and in tests).
  if (!hydrated) return <View style={{ flex: 1, backgroundColor: colors.background }} />;
  return <Redirect href={target} />;
}
