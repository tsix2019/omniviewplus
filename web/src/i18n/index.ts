import { createI18n } from 'vue-i18n'
import en from './en.json'
import ja from './ja.json'
import zhCN from './zh-CN.json'
import zhTW from './zh-TW.json'

// English is the source language. zh-TW is generated from zh-CN with OpenCC
// and ja is machine-drafted; both may lack keys, which fall back to English.
export const LOCALES = ['en', 'zh-CN', 'zh-TW', 'ja'] as const
export type Locale = (typeof LOCALES)[number]

// Each language is named in its own language, in every message file.
export const LOCALE_LABEL_KEYS: Record<Locale, string> = {
  en: 'lang.en',
  'zh-CN': 'lang.zhCN',
  'zh-TW': 'lang.zhTW',
  ja: 'lang.ja',
}

// Languages drafted by machine translation. The panel labels them as drafts
// and links to the translation guide until native speakers have reviewed them.
export const DRAFT_LOCALES: readonly Locale[] = ['ja']

export function isDraftLocale(v: string | null | undefined): boolean {
  return (DRAFT_LOCALES as readonly string[]).includes(v ?? '')
}

// The Translations section of CONTRIBUTING.md, in the repository named by
// proto/meta.RepoURL. The pages before sign-in cannot ask the hub for it.
export const TRANSLATION_GUIDE_URL = 'https://github.com/tsix2019/omniviewplus/blob/main/CONTRIBUTING.md#translations'

// localeOptionLabel names a language in a picker, marking machine drafts.
export function localeOptionLabel(t: (key: string, named?: Record<string, unknown>) => string, l: Locale): string {
  const name = t(LOCALE_LABEL_KEYS[l])
  return isDraftLocale(l) ? t('lang.draftTag', { name }) : name
}

export function isLocale(v: string | null | undefined): v is Locale {
  return (LOCALES as readonly string[]).includes(v ?? '')
}

// browserLocale maps one BCP 47 tag. Chinese is split by script first
// (zh-Hans-HK is Simplified), then by region (zh-TW, zh-HK, zh-MO).
function browserLocale(tag: string): Locale | null {
  const parts = tag.toLowerCase().split('-')
  switch (parts[0]) {
    case 'zh':
      if (parts.includes('hant')) return 'zh-TW'
      if (parts.includes('hans')) return 'zh-CN'
      return parts.some((p) => p === 'tw' || p === 'hk' || p === 'mo') ? 'zh-TW' : 'zh-CN'
    case 'ja':
      return 'ja'
    case 'en':
      return 'en'
    default:
      return null
  }
}

// pickLocale: the user's setting first ("" follows the browser), then the
// browser languages in order, then English.
export function pickLocale(user: string | null | undefined, browser: readonly string[]): Locale {
  if (isLocale(user)) return user
  for (const tag of browser) {
    const l = browserLocale(tag)
    if (l) return l
  }
  return 'en'
}
export function browserLanguages(): readonly string[] {
  if (typeof navigator === 'undefined') return []
  return navigator.languages && navigator.languages.length > 0 ? navigator.languages : [navigator.language]
}

export function createAppI18n(locale: Locale) {
  return createI18n({
    legacy: false,
    locale,
    fallbackLocale: 'en',
    messages: { en, 'zh-CN': zhCN, 'zh-TW': zhTW, ja },
    // zh-TW and ja may lack keys on purpose: they fall back to English.
    missingWarn: false,
    fallbackWarn: false,
  })
}

export const i18n = createAppI18n(pickLocale(null, browserLanguages()))

export function setLocale(locale: Locale): void {
  i18n.global.locale.value = locale
  document.documentElement.lang = locale
}

export function currentLocale(): Locale {
  return i18n.global.locale.value
}

// translate is for code outside components (stores, router guards).
export function translate(key: string, params: Record<string, unknown> = {}): string {
  return i18n.global.t(key, params)
}

export function hasMessage(key: string): boolean {
  return i18n.global.te(key, 'en')
}
