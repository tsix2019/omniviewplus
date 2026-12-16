#!/usr/bin/env node
// Generates the Traditional Chinese locale from the Simplified one.
//   node scripts/gen-zh-tw.mjs json    web/ and mobile/ zh-TW.json (committed)
//   node scripts/gen-zh-tw.mjs pages   site/zh-TW/ from site/zh/, and the API reference labels
//                                      in .vitepress/generated/ (both ignored by git)
//   node scripts/gen-zh-tw.mjs check   exit 1 when a committed zh-TW.json is out of date
// json and check also exit 1 when a locale dir has no zh-CN.json or an
// override in zh-TW.overrides.json no longer matches its zh-CN source.
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { dirname, join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { applyOverrides, convertPage, convertTree, resolveOverrides } from './zh-tw.mjs'

const siteDir = fileURLToPath(new URL('..', import.meta.url))
const repo = join(siteDir, '..')
export const LOCALE_DIRS = [join(repo, 'web', 'src', 'i18n'), join(repo, 'mobile', 'src', 'i18n')]

// Repository-relative path with forward slashes, for messages and CI annotations.
const rel = (p) => relative(repo, p).split('\\').join('/')

// generatedJSON returns the zh-TW.json text for a locale dir and the errors
// that stop it from being written.
export function generatedJSON(dir) {
  const source = join(dir, 'zh-CN.json')
  if (!existsSync(source)) return { errors: [{ file: rel(source), message: 'missing; zh-TW.json is generated from it' }] }
  const zh = JSON.parse(readFileSync(source, 'utf8'))
  const overridesPath = join(dir, 'zh-TW.overrides.json')
  const overrides = existsSync(overridesPath) ? JSON.parse(readFileSync(overridesPath, 'utf8')) : {}
  const { plain, errors } = resolveOverrides(zh, overrides)
  if (errors.length > 0) return { errors: errors.map((message) => ({ file: rel(overridesPath), message })) }
  return { text: JSON.stringify(applyOverrides(convertTree(zh), plain), null, 2) + '\n', errors: [] }
}

// json writes (or, with checkOnly, compares) zh-TW.json in every dir.
export function json(dirs, checkOnly, log = console.log) {
  let failed = 0
  for (const dir of dirs) {
    const { text, errors } = generatedJSON(dir)
    for (const e of errors) log(`::error file=${e.file}::${e.message}`)
    if (errors.length > 0) {
      failed++
      continue
    }
    const target = join(dir, 'zh-TW.json')
    const have = existsSync(target) ? readFileSync(target, 'utf8') : ''
    if (have === text) continue
    if (checkOnly) {
      log(`::error file=${rel(target)}::out of date; run pnpm --dir site run zh-tw:json`)
      failed++
    } else {
      writeFileSync(target, text)
      log(`wrote ${rel(target)}`)
    }
  }
  return failed === 0 ? 0 : 1
}

export function walk(dir, out = []) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p, out)
    else if (name.endsWith('.md')) out.push(p)
  }
  return out
}

export function pages(src = join(siteDir, 'zh'), dst = join(siteDir, 'zh-TW'), log = console.log) {
  rmSync(dst, { recursive: true, force: true })
  const files = walk(src)
  for (const file of files) {
    const target = join(dst, relative(src, file))
    mkdirSync(dirname(target), { recursive: true })
    writeFileSync(target, convertPage(readFileSync(file, 'utf8')))
  }
  log(`zh-TW: ${files.length} page(s) generated`)
  return 0
}

// openapiMessages writes the labels of the API reference in Traditional
// Chinese (vitepress-openapi ships Simplified ones only), for
// .vitepress/theme/components/ApiReference.vue. Like site/zh-TW/ it is
// generated before every dev, build and check run and never committed.
export async function openapiMessages(dst = join(siteDir, '.vitepress', 'generated', 'openapi-zh-tw.json'), log = console.log) {
  const { locales } = await import('vitepress-openapi/client')
  mkdirSync(dirname(dst), { recursive: true })
  writeFileSync(dst, JSON.stringify(convertTree(locales.zh), null, 2) + '\n')
  log(`zh-TW: ${Object.keys(locales.zh).length} API reference label(s) generated`)
  return 0
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const cmd = process.argv[2]
  const code =
    cmd === 'json' ? json(LOCALE_DIRS, false)
    : cmd === 'check' ? json(LOCALE_DIRS, true)
    : cmd === 'pages' ? pages() || (await openapiMessages())
    : (console.error('usage: gen-zh-tw.mjs json|pages|check'), 2)
  process.exit(code)
}
