// @vitest-environment node
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'
import en from './en.json'
import { pickLocale } from './index'
import zh from './zh-CN.json'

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
  it('have exactly the same keys', () => {
    expect([...ZH.keys()].filter((k) => !EN.has(k)), 'only in zh-CN.json').toEqual([])
    expect([...EN.keys()].filter((k) => !ZH.has(k)), 'only in en.json').toEqual([])
  })

  it('have no empty messages', () => {
    for (const [k, v] of [...EN, ...ZH]) expect(v.trim(), k).not.toBe('')
  })

  it('use the same placeholders in both languages', () => {
    for (const [k, v] of EN) expect(placeholders(ZH.get(k) ?? ''), k).toEqual(placeholders(v))
  })

  it('avoid vue-i18n syntax characters outside {placeholders}', () => {
    for (const [k, v] of [...EN, ...ZH]) {
      expect(/[@|]/.test(v), `${k}: "@" and "|" are message syntax`).toBe(false)
      expect(/[{}]/.test(v.replace(/\{\w+\}/g, '')), `${k}: stray brace`).toBe(false)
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

describe('pickLocale', () => {
  it('prefers the user setting, then the browser, then English', () => {
    expect(pickLocale('zh-CN', ['en-US'])).toBe('zh-CN')
    expect(pickLocale('', ['zh-TW', 'en'])).toBe('zh-CN')
    expect(pickLocale(null, ['fr-FR', 'en-GB'])).toBe('en')
    expect(pickLocale(undefined, ['fr-FR'])).toBe('en')
    expect(pickLocale('de', [])).toBe('en')
  })
})
