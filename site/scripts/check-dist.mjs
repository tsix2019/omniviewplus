// Checks the build output (.vitepress/dist) after `vitepress build`:
// 1. every page exists in every language, because the language menu links
//    each page to the same path in the other languages (ja-pages.mjs);
// 2. a translated Japanese page has the heading anchors of its English page,
//    so links to /ja/<page>#<anchor> work like links to the English page.
// Usage: node scripts/check-dist.mjs   (run from /site; exits 1 on problems)
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { headingIds, listSitePages, localeRouteProblems } from './ja-pages.mjs'

const siteDir = resolve(fileURLToPath(new URL('..', import.meta.url)))
const dist = join(siteDir, '.vitepress', 'dist')

function listHTML(dir) {
  const out = []
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) out.push(...listHTML(p))
    else if (name.endsWith('.html')) out.push(relative(dist, p).replaceAll('\\', '/'))
  }
  return out
}

if (!existsSync(dist)) {
  console.error('check-dist: .vitepress/dist does not exist; run vitepress build first')
  process.exit(1)
}
const html = listHTML(dist)
const problems = localeRouteProblems(html)

const translated = listSitePages(siteDir).filter((p) => p.startsWith('ja/') && p !== 'ja/index.md')
for (const page of translated) {
  const out = page.replace(/\.md$/, '.html')
  const en = join(dist, out.slice('ja/'.length))
  const ja = join(dist, out)
  if (!existsSync(en) || !existsSync(ja)) continue // reported above
  const want = headingIds(readFileSync(en, 'utf8')).join(' ')
  const got = headingIds(readFileSync(ja, 'utf8')).join(' ')
  if (got !== want) problems.push(`${out}: heading anchors differ from the English page (give each heading its English {#id})`)
}

if (problems.length > 0) {
  for (const p of problems) console.error(`check-dist: ${p}`)
  console.error(`check-dist: ${problems.length} problem(s)`)
  process.exit(1)
}
console.log(`check-dist: OK (${html.length} HTML files, every page in every language)`)
