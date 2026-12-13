import { QueryClientProvider } from '@tanstack/react-query';
import { Stack } from 'expo-router';
import { StatusBar } from 'expo-status-bar';
import { useEffect } from 'react';

import { queryClient } from '@/api/query';
// Importing @/api/session also registers its store listener: forget clients and
// cached data of removed or signed-out hubs.
import { useHubUserSync } from '@/api/session';
import { applyLanguage, initI18n } from '@/i18n';
import { useStoresHydrated } from '@/stores/hydration';
import { usePrefs } from '@/stores/prefs';
import { ThemeProvider, useTheme } from '@/theme/ThemeProvider';

// Synchronous, so the first frame is already translated.
initI18n(usePrefs.getState().language);
// Switch to the stored language the moment the preferences are read, before
// the gated tree below renders for the first time.
usePrefs.persist.onFinishHydration(() => {
  void applyLanguage(usePrefs.getState().language);
});

function RootStack() {
  const { colors, scheme } = useTheme();
  return (
    <>
      <StatusBar style={scheme === 'dark' ? 'light' : 'dark'} />
      <Stack
        screenOptions={{
          headerShown: false,
          animation: 'fade',
          contentStyle: { backgroundColor: colors.background },
        }}
      />
    </>
  );
}

export default function RootLayout() {
  const hydrated = useStoresHydrated();
  const language = usePrefs((state) => state.language);

  // The one place that keeps the active hub's user and role current.
  useHubUserSync();

  useEffect(() => {
    if (hydrated) void applyLanguage(language);
  }, [hydrated, language]);

  // Until the stored preferences are read the chosen theme is unknown; drawing
  // now would flash the default theme (and tell the native side 'auto') before
  // switching to the user's choice. AsyncStorage answers within milliseconds.
  if (!hydrated) return null;

  return (
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <RootStack />
      </ThemeProvider>
    </QueryClientProvider>
  );
}
