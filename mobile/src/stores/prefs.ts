import { create } from 'zustand';
import { persist } from 'zustand/middleware';

import { loadFailureGuard, safeJSONStorage } from './persistSafety';

export type ThemeMode = 'system' | 'light' | 'dark';
export type LanguagePref = 'system' | 'zh-CN' | 'en';

export interface PrefsState {
  themeMode: ThemeMode;
  language: LanguagePref;
  /**
   * The app lock (P4-h): ask for Face ID, Touch ID, a fingerprint or the device
   * passcode on a cold start and after 5 minutes away. An overlay drawn by the
   * app; the tokens themselves carry no OS authentication.
   */
  biometricLock: boolean;
  setThemeMode(mode: ThemeMode): void;
  setLanguage(language: LanguagePref): void;
  setBiometricLock(enabled: boolean): void;
}

const THEME_MODES: readonly ThemeMode[] = ['system', 'light', 'dark'];
const LANGUAGES: readonly LanguagePref[] = ['system', 'zh-CN', 'en'];

type StoredPrefs = Pick<PrefsState, 'themeMode' | 'language' | 'biometricLock'>;

/** The persisted preferences; unknown or damaged values keep the current (default) ones. */
export function restorePrefs(persisted: unknown, current: StoredPrefs): StoredPrefs {
  const value = (typeof persisted === 'object' && persisted !== null ? persisted : {}) as Record<string, unknown>;
  return {
    themeMode: THEME_MODES.includes(value.themeMode as ThemeMode) ? (value.themeMode as ThemeMode) : current.themeMode,
    language: LANGUAGES.includes(value.language as LanguagePref) ? (value.language as LanguagePref) : current.language,
    biometricLock: typeof value.biometricLock === 'boolean' ? value.biometricLock : current.biometricLock,
  };
}

// Non-secret preferences. Later plans add fields here; zustand merges the
// persisted object over the defaults, so new fields need no migration.
export const usePrefs = create<PrefsState>()(
  persist(
    (set) => ({
      themeMode: 'system',
      language: 'system',
      biometricLock: false,
      setThemeMode: (themeMode) => set({ themeMode }),
      setLanguage: (language) => set({ language }),
      setBiometricLock: (biometricLock) => set({ biometricLock }),
    }),
    {
      name: 'ovp.prefs.v1',
      version: 1,
      storage: safeJSONStorage<StoredPrefs>(),
      partialize: (state) => ({
        themeMode: state.themeMode,
        language: state.language,
        biometricLock: state.biometricLock,
      }),
      merge: (persisted, current) => ({ ...current, ...restorePrefs(persisted, current) }),
      onRehydrateStorage: loadFailureGuard<PrefsState>('ovp.prefs.v1'),
    },
  ),
);

export function __resetPrefsForTests(): void {
  usePrefs.setState({ themeMode: 'system', language: 'system', biometricLock: false });
}
