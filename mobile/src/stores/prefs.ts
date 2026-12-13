import { create } from 'zustand';
import { persist } from 'zustand/middleware';

import { loadFailureGuard, safeJSONStorage } from './persistSafety';

export type ThemeMode = 'system' | 'light' | 'dark';
export type LanguagePref = 'system' | 'zh-CN' | 'en';

export interface PrefsState {
  themeMode: ThemeMode;
  language: LanguagePref;
  setThemeMode(mode: ThemeMode): void;
  setLanguage(language: LanguagePref): void;
}

const THEME_MODES: readonly ThemeMode[] = ['system', 'light', 'dark'];
const LANGUAGES: readonly LanguagePref[] = ['system', 'zh-CN', 'en'];

type StoredPrefs = Pick<PrefsState, 'themeMode' | 'language'>;

/** The persisted preferences; unknown or damaged values keep the current (default) ones. */
export function restorePrefs(persisted: unknown, current: StoredPrefs): StoredPrefs {
  const value = (typeof persisted === 'object' && persisted !== null ? persisted : {}) as Record<string, unknown>;
  return {
    themeMode: THEME_MODES.includes(value.themeMode as ThemeMode) ? (value.themeMode as ThemeMode) : current.themeMode,
    language: LANGUAGES.includes(value.language as LanguagePref) ? (value.language as LanguagePref) : current.language,
  };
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
      storage: safeJSONStorage<StoredPrefs>(),
      partialize: (state) => ({ themeMode: state.themeMode, language: state.language }),
      merge: (persisted, current) => ({ ...current, ...restorePrefs(persisted, current) }),
      onRehydrateStorage: loadFailureGuard<PrefsState>('ovp.prefs.v1'),
    },
  ),
);

export function __resetPrefsForTests(): void {
  usePrefs.setState({ themeMode: 'system', language: 'system' });
}
