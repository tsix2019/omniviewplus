import { createI18n } from 'vue-i18n'
import en from './en.json'

// English is the source language. zh-TW is generated from zh-CN with OpenCC
// and ja is machine-drafted; both may lack keys, which fall back to English.
export const LOCALES = ['en', 'zh-CN', 'zh-TW', 'ja'] as const
export type Locale = (typeof LOCALES)[number]

/** The English message tree: every pack is read as this type. */
export type Messages = typeof en

// The other packs load on demand, each as a chunk of its own
// (locale-chunks-guard.ts checks the build): a user downloads English and
// their own language only.
const LOADERS: Record<Exclude<Locale, 'en'>, () => Promise<{ default: unknown }>> = {
  'zh-CN': () => import('./zh-CN.json'),
  'zh-TW': () => import('./zh-TW.json'),
  ja: () => import('./ja.json'),
}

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

// createAppI18n makes an i18n instance with the English messages and any
// packs given; the panel passes none and loads the others on demand
// (switchLocale), tests pass all of them (src/test/i18n.ts).
export function createAppI18n(locale: Locale, packs: Partial<Record<Locale, unknown>> = {}) {
  return createI18n({
    legacy: false,
    locale,
    fallbackLocale: 'en',
    messages: { ...packs, en } as Record<string, Messages>,
    // zh-TW and ja may lack keys on purpose: they fall back to English.
    missingWarn: false,
    fallbackWarn: false,
  })
}

// The panel starts in English; boot-app.ts switches to the browser's
// language before it mounts, App.vue to the account's after sign-in.
export const i18n = createAppI18n('en')

/** The part of a vue-i18n composer that switchLocale uses. */
export interface LocaleTarget {
  locale: { value: string }
  availableLocales: readonly string[]
  setLocaleMessage(locale: string, message: Messages): void
}

// loadLocaleMessages adds the messages of locale to target unless it has them.
export async function loadLocaleMessages(target: LocaleTarget, locale: Locale): Promise<void> {
  if (locale === 'en' || target.availableLocales.includes(locale)) return
  const mod = await LOADERS[locale]()
  target.setLocaleMessage(locale, mod.default as Messages)
}

const switches = new WeakMap<object, number>()

// switchLocale loads the messages of locale when target lacks them, then
// makes locale the language of target and of the page. When switches
// overlap, the last one wins; a pack that fails to load (offline, a deploy
// replaced the chunk) leaves the language as it was.
export async function switchLocale(target: LocaleTarget, locale: Locale): Promise<void> {
  const seq = (switches.get(target) ?? 0) + 1
  switches.set(target, seq)
  try {
    await loadLocaleMessages(target, locale)
  } catch (err) {
    console.warn(`could not load the ${locale} messages; keeping the current language`, err)
    return
  }
  if (switches.get(target) !== seq) return
  target.locale.value = locale
  document.documentElement.lang = locale
}

// setLocale switches the panel's language (see switchLocale).
export function setLocale(locale: Locale): Promise<void> {
  return switchLocale(i18n.global, locale)
}

export function currentLocale(): Locale {
  // The messages are keyed by string (packs load at run time), so the
  // composer types its locale as string; switchLocale sets only a Locale.
  const l = i18n.global.locale.value
  return isLocale(l) ? l : 'en'
}

// translate is for code outside components (stores, router guards).
export function translate(key: string, params: Record<string, unknown> = {}): string {
  return i18n.global.t(key, params)
}

export function hasMessage(key: string): boolean {
  return i18n.global.te(key, 'en')
}
