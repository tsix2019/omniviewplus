// The Japanese pages of the site (phase 5 decision 3: a machine-translated
// draft). Used by check-docs.mjs, check-dist.mjs and the dynamic route
// site/ja/[page].paths.mjs.
//
// - The core pages in JA_REQUIRED must exist under site/ja/; every other
//   English page may lack a Japanese page.
// - Every Japanese page says that it is a machine-translated draft and links
//   to the translation guide (noticeProblems).
// - VitePress's language menu links every page to the same path in every
//   other language. So that 日本語 never leads to a 404, each English page
//   without a Japanese page gets a stub at /ja/<page> (stubRoutes) that says
//   the page is not translated yet and links to the English page. The stubs
//   are generated at build time and never committed.
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { codeBlocks, localePairing } from './platform-pages.mjs'

export const JA_REQUIRED = [
  'index.md',
  'guide/quick-start.md',
  'guide/install-docker.md',
  'guide/install-script.md',
  'guide/faq.md',
  'contact.md',
]

export const TRANSLATION_GUIDE = 'https://github.com/tsix2019/omniviewplus/blob/main/CONTRIBUTING.md#translations'

// The first line after the title of every translated page except the home
// page, which carries the notice in its hero (ovp.hero.notice).
export const JA_NOTICE = '::: info 機械翻訳'

// listSitePages returns the Markdown pages under siteDir, relative with
// forward slashes. Dynamic route templates such as ja/[page].md are not
// pages, and zh-TW/ is not a source: it is generated from zh/ before every
// dev and build run (gen-zh-tw.mjs) and never committed.
export function listSitePages(siteDir, dir = siteDir) {
  const out = []
  for (const name of readdirSync(dir)) {
    if (name === 'node_modules' || name === '.vitepress' || name === 'scripts' || name === 'public') continue
    if (dir === siteDir && name === 'zh-TW') continue
    const p = join(dir, name)
    if (statSync(p).isDirectory()) out.push(...listSitePages(siteDir, p))
    else if (name.endsWith('.md') && !name.includes('[')) out.push(relative(siteDir, p).replaceAll('\\', '/'))
  }
  return out.sort()
}

// noticeProblems returns what is wrong with the draft notice of the Japanese
// page ja/<page>; an empty list when nothing is.
export function noticeProblems(text, page) {
  const lines = text.replace(/\r\n/g, '\n').split('\n')
  if (page === 'index.md') {
    const ok = /^ {4}notice:\s*$/m.test(text) && text.includes(TRANSLATION_GUIDE)
    return ok ? [] : [`the hero has no machine-translation notice (ovp.hero.notice) linking to ${TRANSLATION_GUIDE}`]
  }
  const title = lines.findIndex((l) => l.startsWith('# '))
  if (title < 0) return ['has no level-1 title']
  const start = lines.findIndex((l, i) => i > title && l.trim() !== '')
  if (start < 0 || lines[start].trim() !== JA_NOTICE) {
    return [`the first line after the title must be "${JA_NOTICE}" (the machine-translation notice)`]
  }
  const end = lines.findIndex((l, i) => i > start && l.trim() === ':::')
  const block = lines.slice(start, end < 0 ? undefined : end).join('\n')
  return block.includes(TRANSLATION_GUIDE) ? [] : [`the machine-translation notice does not link to ${TRANSLATION_GUIDE}`]
}

// codeBlockProblems compares the fenced code blocks of a Japanese page with
// its English page: commands, configuration and output stay untranslated.
export function codeBlockProblems(enText, jaText) {
  const en = codeBlocks(enText)
  const ja = codeBlocks(jaText)
  if (en.length !== ja.length) return [`has ${ja.length} code blocks, the English page has ${en.length}`]
  return en.flatMap((b, i) => (ja[i] === b ? [] : [`code block ${i + 1} differs from the English page`]))
}

// englishLink is the site link of an English page: guide/alerts.md ->
// /guide/alerts, api/index.md -> /api/.
export function englishLink(page) {
  return '/' + page.replace(/\.md$/, '').replace(/(^|\/)index$/, '$1')
}

// pageTitle returns the level-1 title of a Markdown page without a custom
// anchor, or the frontmatter title, or the page path.
export function pageTitle(text, page) {
  const h1 = /^# (.+?)\s*(\{#[^}]*\})?\s*$/m.exec(text)
  if (h1) return h1[1]
  const fm = /^title:\s*(.+)$/m.exec(text)
  return fm ? fm[1].trim() : page
}

// stubContent is the body of the stub for an untranslated English page.
export function stubContent(enText, page) {
  return [
    `# ${pageTitle(enText, page)}`,
    '',
    '::: info 未翻訳',
    `このページはまだ翻訳されていません。[英語版を読む](${englishLink(page)})`,
    '',
    `日本語版のドキュメントは機械翻訳の下書きで、翻訳済みのページはまだ一部だけです。翻訳への協力については[翻訳ガイド](${TRANSLATION_GUIDE})をご覧ください。`,
    ':::',
    '',
  ].join('\n')
}

// stubRoutes returns the dynamic routes of site/ja/[page].md: one per English
// page without a Japanese page, with page = the path without .md.
export function stubRoutes(siteDir) {
  const { missingJa } = localePairing(listSitePages(siteDir))
  return missingJa.map((page) => ({
    params: { page: page.replace(/\.md$/, '') },
    content: stubContent(readFileSync(join(siteDir, page), 'utf8'), page),
  }))
}

// localeRouteProblems compares the HTML pages of a build (paths relative to
// the output directory) across the languages. The language menu links every
// page to the same path in every other language, so each page must exist in
// all of them.
export const BUILD_LOCALES = ['', 'zh/', 'zh-TW/', 'ja/']

export function localeRouteProblems(htmlPaths, locales = BUILD_LOCALES) {
  const prefixes = locales.filter(Boolean).sort((a, b) => b.length - a.length)
  const byLocale = new Map(locales.map((l) => [l, new Set()]))
  for (const p of htmlPaths) {
    if (p === '404.html') continue
    const l = prefixes.find((x) => p.startsWith(x)) ?? ''
    byLocale.get(l).add(p.slice(l.length))
  }
  const all = [...new Set([...byLocale.values()].flatMap((s) => [...s]))].sort()
  const problems = []
  for (const l of locales) {
    for (const p of all) {
      if (!byLocale.get(l).has(p)) problems.push(`${l}${p}: missing, but the language menu links to it from the other languages`)
    }
  }
  return problems
}

// headingIds returns the ids of the h1-h6 headings of a built page, in order.
export function headingIds(html) {
  return [...html.matchAll(/<h[1-6][^>]*\sid="([^"]+)"/g)].map((m) => m[1])
}
