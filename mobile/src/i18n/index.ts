import { getLocales } from 'expo-localization';
import { createInstance } from 'i18next';
import { initReactI18next } from 'react-i18next';

import type { LanguagePref } from '@/stores/prefs';

import en from './en.json';
import zhCN from './zh-CN.json';

export type Language = 'zh-CN' | 'en';

export const LANGUAGES: readonly Language[] = ['zh-CN', 'en'];

// A dedicated instance (not the package default) so tests and the app share one explicit object.
const i18n = createInstance();

const resources = {
  en: { translation: en },
  'zh-CN': { translation: zhCN },
};

/** The first system locale decides: any Chinese locale gets zh-CN, everything else English. */
export function detectLanguage(locales: readonly { languageCode: string | null }[]): Language {
  return locales[0]?.languageCode === 'zh' ? 'zh-CN' : 'en';
}

export function resolveLanguage(pref: LanguagePref): Language {
  return pref === 'system' ? detectLanguage(getLocales()) : pref;
}

/** Initializes i18next once, synchronously. Later calls do nothing; use applyLanguage to switch. */
export function initI18n(pref: LanguagePref): typeof i18n {
  if (i18n.isInitialized) return i18n;
  void i18n.use(initReactI18next).init({
    resources,
    lng: resolveLanguage(pref),
    fallbackLng: 'en',
    initAsync: false,
    interpolation: { escapeValue: false },
    react: { useSuspense: false },
  });
  return i18n;
}

export async function applyLanguage(pref: LanguagePref): Promise<void> {
  if (!i18n.isInitialized) {
    initI18n(pref);
    return;
  }
  const language = resolveLanguage(pref);
  if (i18n.language !== language) await i18n.changeLanguage(language);
}

export default i18n;
