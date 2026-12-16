#!/usr/bin/env node
// Checks the locale files of one directory against en.json.
//
//   node scripts/i18n-check.mjs web/src/i18n --placeholders vue
//   node scripts/i18n-check.mjs mobile/src/i18n --placeholders i18next
//
// Required locales (en, zh-CN) must have exactly the keys of en.json.
// Optional locales (zh-TW, ja) may lack keys: those fall back to English at
// runtime and are reported as warnings. Extra keys, empty required strings,
// non-string values and placeholders that differ from English are errors
// in every locale.
//
// Division of labour: web/src/i18n/i18n.test.ts and
// mobile/src/i18n/__tests__/parity.test.ts additionally check key naming and
// source usage; the key, placeholder and emptiness rules live here and in
// those tests, and both must agree.
import { existsSync, readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { pathToFileURL } from 'node:url'

export const REQUIRED = ['en', 'zh-CN']
export const OPTIONAL = ['zh-TW', 'ja']

export function flatten(tree, prefix = '', out = {}) {
  for (const [k, v] of Object.entries(tree)) {
    const key = prefix ? `${prefix}.${k}` : k
    if (v !== null && typeof v === 'object' && !Array.isArray(v)) flatten(v, key, out)
    else out[key] = v
  }
  return out
}

const PATTERNS = {
  vue: /\{\s*([A-Za-z0-9_]+)\s*\}/g,
  i18next: /\{\{\s*([A-Za-z0-9_]+)\s*\}\}/g,
}

export function placeholders(text, style) {
  const re = new RegExp(PATTERNS[style].source, 'g')
  return [...new Set([...String(text).matchAll(re)].map((m) => m[1]))].sort()
}

const PLURAL_SUFFIX = /_(zero|one|two|few|many)$/

// i18next picks a plural key per language: ja and zh only use "_other", so
// a locale that is not required may omit the forms its rules never select.
function unusedPlural(key, locale) {
  const m = PLURAL_SUFFIX.exec(key)
  if (!m || !locale) return false
  try {
    return !new Intl.PluralRules(locale).resolvedOptions().pluralCategories.includes(m[1])
  } catch {
    return false
  }
}

const isBlank = (v) => v === undefined || (typeof v === 'string' && v.trim() === '')

// Returns errors and warnings as { file, message } objects.
export function compare(base, other, { required, style, file }) {
  const errors = []
  const warnings = []
  const locale = file.replace(/\.json$/, '')
  for (const [key, text] of Object.entries(base)) {
    const v = Object.hasOwn(other, key) ? other[key] : undefined
    if (isBlank(v)) {
      if (required) errors.push({ file, message: `${file}: missing "${key}"` })
      else if (!(style === 'i18next' && unusedPlural(key, locale))) {
        warnings.push({ file, message: `${file}: missing "${key}" (falls back to English)` })
      }
      continue
    }
    if (typeof v !== 'string') {
      errors.push({ file, message: `${file}: "${key}" is not a string` })
      continue
    }
    const want = placeholders(text, style).join(',')
    const got = placeholders(v, style).join(',')
    if (want !== got) {
      errors.push({ file, message: `${file}: "${key}" has placeholders [${got}], English has [${want}]` })
    }
  }
  for (const key of Object.keys(other)) {
    if (!Object.hasOwn(base, key)) errors.push({ file, message: `${file}: "${key}" does not exist in en.json` })
  }
  return { errors, warnings }
}

function load(path) {
  return flatten(JSON.parse(readFileSync(path, 'utf8')))
}

export function checkDir(dir, style) {
  const errors = []
  const warnings = []
  const enPath = join(dir, 'en.json')
  if (!existsSync(enPath)) return { errors: [{ file: 'en.json', message: `en.json: missing` }], warnings }
  let base
  try {
    base = load(enPath)
  } catch (e) {
    return { errors: [{ file: 'en.json', message: `en.json: invalid JSON (${e.message})` }], warnings }
  }
  for (const [key, v] of Object.entries(base)) {
    if (typeof v !== 'string' || v.trim() === '') {
      errors.push({ file: 'en.json', message: `en.json: "${key}" must be a non-empty string` })
    }
  }
  const known = new Set(['en.json'])
  for (const locale of [...REQUIRED.filter((l) => l !== 'en'), ...OPTIONAL]) {
    const file = `${locale}.json`
    known.add(file)
    const path = join(dir, file)
    const required = REQUIRED.includes(locale)
    if (!existsSync(path)) {
      const item = { file, message: `${file}: missing${required ? '' : ' (the whole locale falls back to English)'}` }
      if (required) errors.push(item)
      else warnings.push(item)
      continue
    }
    let other
    try {
      other = load(path)
    } catch (e) {
      errors.push({ file, message: `${file}: invalid JSON (${e.message})` })
      continue
    }
    const r = compare(base, other, { required, style, file })
    errors.push(...r.errors)
    warnings.push(...r.warnings)
  }
  for (const f of readdirSync(dir)) {
    if (f.endsWith('.json') && !f.endsWith('.overrides.json') && !known.has(f)) {
      warnings.push({ file: f, message: `${f}: unknown locale file (typo, or add it to scripts/i18n-check.mjs)` })
    }
  }
  return { errors, warnings }
}

export function main(argv) {
  const dir = argv[0]
  const i = argv.indexOf('--placeholders')
  const style = i >= 0 ? argv[i + 1] : 'vue'
  if (!dir || !Object.hasOwn(PATTERNS, style)) {
    console.error('usage: i18n-check.mjs <dir> --placeholders vue|i18next')
    return 2
  }
  const { errors, warnings } = checkDir(dir, style)
  for (const w of warnings) console.log(`::warning file=${dir}/${w.file}::${w.message}`)
  for (const e of errors) console.log(`::error file=${dir}/${e.file}::${e.message}`)
  console.log(`i18n-check ${dir}: ${errors.length} error(s), ${warnings.length} warning(s)`)
  return errors.length > 0 ? 1 : 0
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  process.exit(main(process.argv.slice(2)))
}
