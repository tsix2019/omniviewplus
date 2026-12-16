import { getLocales } from 'expo-localization';
import { createInstance } from 'i18next';
import { initReactI18next } from 'react-i18next';

import type { LanguagePref } from '@/stores/prefs';

import en from './en.json';
import ja from './ja.json';
import zhCN from './zh-CN.json';
import zhTW from './zh-TW.json';

export type Language = 'zh-CN' | 'zh-TW' | 'ja' | 'en';

export const LANGUAGES: readonly Language[] = ['zh-CN', 'zh-TW', 'ja', 'en'];

/** Shown in the language menu in each language's own script. */
export const LANGUAGE_NAMES: Record<Language, string> = {
  'zh-CN': '简体中文',
  'zh-TW': '繁體中文',
  ja: '日本語',
  en: 'English',
};

/** Languages drafted by machine and not yet reviewed by a native speaker (p5 decision 3). */
export const MACHINE_DRAFT_LANGUAGES: readonly Language[] = ['ja'];

// A dedicated instance (not the package default) so tests and the app share one explicit object.
const i18n = createInstance();

const resources = {
  en: { translation: en },
  'zh-CN': { translation: zhCN },
  'zh-TW': { translation: zhTW },
  ja: { translation: ja },
};

/** The fields of expo-localization's Locale this module reads. */
export interface LocaleInfo {
  languageCode: string | null;
  languageTag?: string | null;
  languageScriptCode?: string | null;
}

/**
 * Traditional or Simplified Chinese: the script decides (languageScriptCode,
 * or a Hant/Hans subtag of the language tag), then the region in the language
 * tag (TW, HK and MO mean Traditional). The device region setting
 * (regionCode) is not used, so Simplified Chinese read in Taiwan stays
 * Simplified.
 */
function isTraditional(l: LocaleInfo): boolean {
  const script = (l.languageScriptCode ?? '').toLowerCase();
  // Subtags up to the first singleton (-u-, -x-, …), which starts extensions.
  const subtags: string[] = [];
  for (const part of (l.languageTag ?? '').toLowerCase().split(/[-_]/).slice(1)) {
    if (part.length === 1) break;
    subtags.push(part);
  }
  if (script === 'hant' || subtags.includes('hant')) return true;
  if (script === 'hans' || subtags.includes('hans')) return false;
  return subtags.some((s) => s === 'tw' || s === 'hk' || s === 'mo');
}

/** The first system locale decides; Chinese is split by script, then by the region in the language tag. */
export function detectLanguage(locales: readonly LocaleInfo[]): Language {
  const l = locales[0];
  if (!l) return 'en';
  if (l.languageCode === 'zh') return isTraditional(l) ? 'zh-TW' : 'zh-CN';
  if (l.languageCode === 'ja') return 'ja';
  return 'en';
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
    fallbackLng: 'en', // zh-TW and ja may lack keys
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
