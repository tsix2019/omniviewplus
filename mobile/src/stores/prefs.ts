import AsyncStorage from '@react-native-async-storage/async-storage';
import { create } from 'zustand';
import { createJSONStorage, persist } from 'zustand/middleware';

export type ThemeMode = 'system' | 'light' | 'dark';
export type LanguagePref = 'system' | 'zh-CN' | 'en';

export interface PrefsState {
  themeMode: ThemeMode;
  language: LanguagePref;
  setThemeMode(mode: ThemeMode): void;
  setLanguage(language: LanguagePref): void;
}

// Non-secret preferences. Later plans add fields here; zustand merges the
// persisted object over the defaults, so new fields need no migration.
export const usePrefs = create<PrefsState>()(
  persist(
    (set) => ({
      themeMode: 'system',
      language: 'system',
      setThemeMode: (themeMode) => set({ themeMode }),
      setLanguage: (language) => set({ language }),
    }),
    {
      name: 'ovp.prefs.v1',
      version: 1,
      storage: createJSONStorage(() => AsyncStorage),
      partialize: (state) => ({ themeMode: state.themeMode, language: state.language }),
    },
  ),
);

export function __resetPrefsForTests(): void {
  usePrefs.setState({ themeMode: 'system', language: 'system' });
}
