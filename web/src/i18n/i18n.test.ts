// @vitest-environment node
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it, vi } from 'vitest'
import en from './en.json'
import { createAppI18n, isLocale, LOCALE_LABEL_KEYS, LOCALES, pickLocale } from './index'
import ja from './ja.json'
import zh from './zh-CN.json'
import zhTW from './zh-TW.json'

type Tree = { [k: string]: string | Tree }

function flatten(tree: Tree, prefix = '', out = new Map<string, string>()): Map<string, string> {
  for (const [k, v] of Object.entries(tree)) {
    const key = prefix ? `${prefix}.${k}` : k
    if (typeof v === 'string') out.set(key, v)
    else flatten(v, key, out)
  }
  return out
}

const EN = flatten(en as Tree)
const ZH = flatten(zh as Tree)
// zh-TW (OpenCC) and ja (machine draft) may lack keys: they fall back to
// English and scripts/i18n-check.mjs only warns.
const OPTIONAL: Array<[string, Map<string, string>]> = [
  ['zh-TW', flatten(zhTW as Tree)],
  ['ja', flatten(ja as Tree)],
]
const ALL = [EN, ZH, ...OPTIONAL.map(([, m]) => m)]
const placeholders = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]).sort()

const SRC = fileURLToPath(new URL('..', import.meta.url))
function sources(dir = SRC): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = join(dir, e.name)
    if (e.isDirectory()) return sources(p)
    return /\.(ts|vue)$/.test(e.name) && !e.name.endsWith('.test.ts') ? [p] : []
  })
}

describe('message files', () => {
  it('en and zh-CN have exactly the same keys', () => {
    expect([...ZH.keys()].filter((k) => !EN.has(k)), 'only in zh-CN.json').toEqual([])
    expect([...EN.keys()].filter((k) => !ZH.has(k)), 'only in en.json').toEqual([])
  })

  it('zh-TW and ja have no keys that English lacks', () => {
    for (const [name, m] of OPTIONAL) expect([...m.keys()].filter((k) => !EN.has(k)), name).toEqual([])
  })

  it('have no empty messages', () => {
    for (const m of ALL) for (const [k, v] of m) expect(v.trim(), k).not.toBe('')
  })

  it('use the same placeholders in every language', () => {
    for (const [k, v] of EN) expect(placeholders(ZH.get(k) ?? ''), k).toEqual(placeholders(v))
    for (const [name, m] of OPTIONAL) {
      for (const [k, v] of m) expect(placeholders(v), `${name}: ${k}`).toEqual(placeholders(EN.get(k) ?? ''))
    }
  })

  it('avoid vue-i18n syntax characters outside {placeholders}', () => {
    for (const m of ALL) {
      for (const [k, v] of m) {
        expect(/[@|]/.test(v), `${k}: "@" and "|" are message syntax`).toBe(false)
        expect(/[{}]/.test(v.replace(/\{\w+\}/g, '')), `${k}: stray brace`).toBe(false)
      }
    }
  })

  it('name every language in every file', () => {
    for (const key of Object.values(LOCALE_LABEL_KEYS)) {
      expect(EN.has(key), key).toBe(true)
      expect(ZH.has(key), key).toBe(true)
      for (const [name, m] of OPTIONAL) {
        expect(m.has(key), `${name}: ${key}`).toBe(true)
        expect(m.get(key), `${name}: ${key}`).toBe(EN.get(key))
      }
    }
  })
})

describe('keys used by the code', () => {
  it('exist for every literal key in the sources', () => {
    const patterns = [
      /\b(?:t|translate)\(\s*'([A-Za-z0-9_.]+)'/g,
      /\b(?:key|labelKey|titleKey):\s*'([A-Za-z]+\.[A-Za-z0-9_.]+)'/g,
      /:\s*'((?:range|lang)\.[A-Za-z0-9]+)'/g,
    ]
    const missing: string[] = []
    for (const file of sources()) {
      const text = readFileSync(file, 'utf8')
      for (const re of patterns) {
        for (const m of text.matchAll(re)) if (!EN.has(m[1]!)) missing.push(`${file.slice(SRC.length)}: ${m[1]}`)
      }
    }
    expect(missing).toEqual([])
  })

})

describe('locales', () => {
  it('registers four locales', () => {
    expect(LOCALES).toEqual(['en', 'zh-CN', 'zh-TW', 'ja'])
    expect(isLocale('ja')).toBe(true)
    expect(isLocale('zh-TW')).toBe(true)
    expect(isLocale('fr')).toBe(false)
    expect(isLocale('')).toBe(false)
    expect(isLocale(null)).toBe(false)
  })

  it('prefers the user setting, then the browser, then English', () => {
    expect(pickLocale('zh-CN', ['en-US'])).toBe('zh-CN')
    expect(pickLocale('ja', ['zh-CN'])).toBe('ja')
    expect(pickLocale('zh-TW', [])).toBe('zh-TW')
    expect(pickLocale('', ['zh-TW', 'en'])).toBe('zh-TW')
    expect(pickLocale(null, ['fr-FR', 'en-GB'])).toBe('en')
    expect(pickLocale(undefined, ['fr-FR'])).toBe('en')
    expect(pickLocale('de', [])).toBe('en')
    expect(pickLocale('fr', ['ja'])).toBe('ja')
  })

  it('falls back to English for keys an optional locale lacks, without warnings', () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    try {
      for (const [locale, tree] of [['ja', ja], ['zh-TW', zhTW]] as const) {
        const i18n = createAppI18n(locale)
        // A copy of the pack without nav.about: that key exists only in English.
        const nav = { ...(tree as Tree).nav as Tree }
        delete nav.about
        i18n.global.setLocaleMessage(locale, { ...(tree as Tree), nav } as unknown as typeof en)
        expect(i18n.global.t('nav.about'), locale).toBe(EN.get('nav.about'))
        expect(i18n.global.t('nav.overview'), locale).toBe(nav.overview)
        expect(i18n.global.t('nav.overview'), locale).not.toBe(EN.get('nav.overview'))
      }
      expect(warn).not.toHaveBeenCalled()
    } finally {
      warn.mockRestore()
    }
  })

  it('splits Chinese by script first, then by region', () => {
    expect(pickLocale(null, ['zh-HK'])).toBe('zh-TW')
    expect(pickLocale(null, ['zh-MO'])).toBe('zh-TW')
    expect(pickLocale(null, ['zh-Hant'])).toBe('zh-TW')
    expect(pickLocale(null, ['zh-Hant-TW'])).toBe('zh-TW')
    expect(pickLocale(null, ['zh-Hans-HK'])).toBe('zh-CN')
    expect(pickLocale(null, ['zh-Hans-SG'])).toBe('zh-CN')
    expect(pickLocale(null, ['zh-CN'])).toBe('zh-CN')
    expect(pickLocale(null, ['zh'])).toBe('zh-CN')
    expect(pickLocale(null, ['ja-JP'])).toBe('ja')
    expect(pickLocale(null, ['fr-FR', 'ja'])).toBe('ja')
  })
})
