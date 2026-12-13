// First: the notification handler and the background task must be registered
// before anything else runs (also imported by the entry file, index.ts).
import '@/services/register';

import { PersistQueryClientProvider } from '@tanstack/react-query-persist-client';
import { Stack } from 'expo-router';
import { StatusBar } from 'expo-status-bar';
import { useEffect } from 'react';
import { GestureHandlerRootView } from 'react-native-gesture-handler';

import { queryClient } from '@/api/query';
// Importing @/api/session also registers its store listener: forget clients and
// cached data of removed or signed-out hubs.
import { useHubUserSync } from '@/api/session';
import { installNetworkManagers } from '@/data/network';
// Importing @/data/persist also registers its store listener: drop a hub's
// data from disk when it is signed out, removed or signed in as another user.
import { persistOptions } from '@/data/persist';
import { applyLanguage, initI18n } from '@/i18n';
import { LockGate, LockGuard } from '@/security/LockGate';
import { AppServices } from '@/services/AppServices';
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
// Offline pauses queries; returning to the foreground refetches stale ones.
installNetworkManagers();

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

  // The persisted cache is restored only now, after the hub list is read:
  // each cached query is checked against the user signed in to its hub.
  // The app lock (P4-h) is an overlay drawn in the same frame as the screens,
  // so with the lock on not one frame of data shows on a cold start; links
  // such as ovp://pair open behind it and wait until the owner unlocks.
  return (
    <GestureHandlerRootView style={{ flex: 1 }}>
      <PersistQueryClientProvider client={queryClient} persistOptions={persistOptions}>
        {/* Draws nothing; push, widgets and the update check (p4-04 Task 10). */}
        <AppServices />
        <ThemeProvider>
          <LockGuard>
            <RootStack />
          </LockGuard>
          <LockGate />
        </ThemeProvider>
      </PersistQueryClientProvider>
    </GestureHandlerRootView>
  );
}
