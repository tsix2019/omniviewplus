import en from './messages.en.json'
import zhCN from './messages.zh-CN.json'

export type PublicLocale = 'en' | 'zh-CN'

// The texts live in JSON next to this file: source files must not contain CJK
// characters (i18n/no-cjk.test.ts), and the public page must not load the
// panel's message files.
export const MESSAGES: Record<PublicLocale, Record<string, string>> = { en, 'zh-CN': zhCN }

export function pickLocale(languages: readonly string[]): PublicLocale {
  for (const lang of languages) {
    const l = lang.toLowerCase()
    if (l.startsWith('zh')) return 'zh-CN'
    if (l.startsWith('en')) return 'en'
  }
  return 'en'
}

export function formatMessage(template: string, params: Record<string, string | number> = {}): string {
  return template.replace(/\{(\w+)\}/g, (whole, name: string) => (Object.hasOwn(params, name) ? String(params[name]) : whole))
}
