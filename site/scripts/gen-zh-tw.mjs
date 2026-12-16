#!/usr/bin/env node
// Generates the Traditional Chinese locale from the Simplified one.
//   node scripts/gen-zh-tw.mjs json    web/ and mobile/ zh-TW.json (committed)
//   node scripts/gen-zh-tw.mjs pages   site/zh-TW/ from site/zh/ (ignored by git)
//   node scripts/gen-zh-tw.mjs check   exit 1 when a committed zh-TW.json is out of date
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { dirname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'
import { applyOverrides, convertPage, convertTree } from './zh-tw.mjs'

const siteDir = fileURLToPath(new URL('..', import.meta.url))
const repo = join(siteDir, '..')
const LOCALE_DIRS = [join(repo, 'web', 'src', 'i18n'), join(repo, 'mobile', 'src', 'i18n')]

// Repository-relative path with forward slashes, for messages and CI annotations.
const rel = (p) => relative(repo, p).split('\\').join('/')

function generatedJSON(dir) {
  const zh = JSON.parse(readFileSync(join(dir, 'zh-CN.json'), 'utf8'))
  const overridesPath = join(dir, 'zh-TW.overrides.json')
  const overrides = existsSync(overridesPath) ? JSON.parse(readFileSync(overridesPath, 'utf8')) : {}
  return JSON.stringify(applyOverrides(convertTree(zh), overrides), null, 2) + '\n'
}

function json(checkOnly) {
  let stale = 0
  for (const dir of LOCALE_DIRS) {
    if (!existsSync(join(dir, 'zh-CN.json'))) continue
    const want = generatedJSON(dir)
    const target = join(dir, 'zh-TW.json')
    const have = existsSync(target) ? readFileSync(target, 'utf8') : ''
    if (have === want) continue
    if (checkOnly) {
      console.log(`::error file=${rel(target)}::out of date; run pnpm --dir site run zh-tw:json`)
      stale++
    } else {
      writeFileSync(target, want)
      console.log(`wrote ${rel(target)}`)
    }
  }
  return stale === 0 ? 0 : 1
}

function walk(dir, out = []) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p, out)
    else if (name.endsWith('.md')) out.push(p)
  }
  return out
}

function pages() {
  const src = join(siteDir, 'zh')
  const dst = join(siteDir, 'zh-TW')
  rmSync(dst, { recursive: true, force: true })
  const files = walk(src)
  for (const file of files) {
    const target = join(dst, relative(src, file))
    mkdirSync(dirname(target), { recursive: true })
    writeFileSync(target, convertPage(readFileSync(file, 'utf8')))
  }
  console.log(`zh-TW: ${files.length} page(s) generated`)
  return 0
}

const cmd = process.argv[2]
const code = cmd === 'json' ? json(false) : cmd === 'check' ? json(true) : cmd === 'pages' ? pages() : (console.error('usage: gen-zh-tw.mjs json|pages|check'), 2)
process.exit(code)
