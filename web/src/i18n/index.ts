import { createI18n } from 'vue-i18n'
import en from './en.json'
import zhCN from './zh-CN.json'

export const LOCALES = ['en', 'zh-CN'] as const
export type Locale = (typeof LOCALES)[number]

// Each language is named in its own language, in both message files.
export const LOCALE_LABEL_KEYS: Record<Locale, string> = { en: 'lang.en', 'zh-CN': 'lang.zhCN' }

// pickLocale: the user's setting first, then the browser languages, then English.
export function pickLocale(user: string | null | undefined, browser: readonly string[]): Locale {
  if (user === 'en' || user === 'zh-CN') return user
  for (const tag of browser) {
    const l = tag.toLowerCase()
    if (l.startsWith('zh')) return 'zh-CN'
    if (l.startsWith('en')) return 'en'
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
    messages: { en, 'zh-CN': zhCN },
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
