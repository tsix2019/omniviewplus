import { createContext, useContext, useEffect, type ReactNode } from 'react';
import { Appearance, useColorScheme } from 'react-native';

import { usePrefs, type ThemeMode } from '@/stores/prefs';

import { makeTheme, type ColorScheme, type Theme } from './tokens';

export function resolveScheme(mode: ThemeMode, system: string | null | undefined): ColorScheme {
  if (mode === 'light' || mode === 'dark') return mode;
  return system === 'dark' ? 'dark' : 'light';
}

/** Indirection so tests can observe the native call. */
export const nativeScheme = {
  set(value: 'light' | 'dark' | 'auto'): void {
    Appearance.setColorScheme(value);
  },
};

/** Makes native UI (headers, the tab bar, alerts) follow the in-app choice. */
export function syncNativeColorScheme(mode: ThemeMode): void {
  try {
    nativeScheme.set(mode === 'system' ? 'auto' : mode);
  } catch {
    // No native Appearance module (unit tests); nothing to sync.
  }
}

const ThemeContext = createContext<Theme>(makeTheme('light'));

export interface ThemeProviderProps {
  children: ReactNode;
  /** Overrides the stored preference (tests, previews). */
  mode?: ThemeMode;
}

export function ThemeProvider({ children, mode }: ThemeProviderProps) {
  const preferred = usePrefs((state) => state.themeMode);
  const effective = mode ?? preferred;
  const system = useColorScheme();
  const theme = makeTheme(resolveScheme(effective, system));

  useEffect(() => {
    syncNativeColorScheme(effective);
  }, [effective]);

  return <ThemeContext.Provider value={theme}>{children}</ThemeContext.Provider>;
}

export function useTheme(): Theme {
  return useContext(ThemeContext);
}
