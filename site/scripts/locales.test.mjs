// The navigation and sidebars of all four languages, as VitePress resolves
// them from .vitepress/config.ts: every internal link must reach a page, and
// the derived zh-TW and ja menus must stay in their language where they can.
import assert from 'node:assert/strict'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { test } from 'node:test'
import { fileURLToPath } from 'node:url'
import { resolveConfig } from 'vitepress'
import { JA_NOTICE, JA_REQUIRED, TRANSLATION_GUIDE, englishLink, headingIds, listSitePages, localeRouteProblems, noticeProblems, stubContent, stubRoutes } from './ja-pages.mjs'

const siteDir = fileURLToPath(new URL('..', import.meta.url))
const config = await resolveConfig(siteDir, 'build', 'production')
const { locales } = config.site

// links returns the link of every nav and sidebar item of a locale.
function links(value, out = []) {
  if (Array.isArray(value)) value.forEach((v) => links(v, out))
  else if (value !== null && typeof value === 'object') {
    for (const [k, v] of Object.entries(value)) {
      if (k === 'link' && typeof v === 'string') out.push(v)
      else links(v, out)
    }
  }
  return out
}

function menuLinks(locale) {
  const { nav, sidebar } = locales[locale].themeConfig
  return links([nav, sidebar]).filter((l) => l.startsWith('/'))
}

// page returns the Markdown file of an internal link: /guide/x -> guide/x.md,
// /api/ -> api/index.md, / -> index.md.
function page(link) {
  const path = link.replace(/#.*$/, '').replace(/^\//, '')
  return path === '' || path.endsWith('/') ? `${path}index.md` : `${path}.md`
}

// zh-TW pages are generated from zh/ at build time: zh-TW/x.md exists when zh/x.md does.
function exists(file) {
  const source = file.startsWith('zh-TW/') ? `zh/${file.slice('zh-TW/'.length)}` : file
  return existsSync(join(siteDir, source))
}

test('every language has nav and sidebar links', () => {
  assert.deepEqual(Object.keys(locales).sort(), ['ja', 'root', 'zh', 'zh-TW'])
  for (const l of Object.keys(locales)) assert.ok(menuLinks(l).length > 10, l)
})

test('every internal nav and sidebar link reaches a page', () => {
  for (const l of Object.keys(locales)) {
    for (const link of menuLinks(l)) assert.ok(exists(page(link)), `${l}: ${link} has no page ${page(link)}`)
  }
})

test('zh-TW links stay in zh-TW and mirror the zh links', () => {
  const zh = menuLinks('zh')
  const tw = menuLinks('zh-TW')
  assert.deepEqual(tw, zh.map((link) => (link.startsWith('/zh/') ? `/zh-TW/${link.slice(4)}` : link)))
  for (const link of tw) assert.ok(link.startsWith('/zh-TW/'), `zh-TW: ${link} leaves the language`)
})

test('ja links go to the Japanese page where one exists, else to English', () => {
  const en = menuLinks('root')
  const ja = menuLinks('ja')
  assert.equal(ja.length, en.length)
  en.forEach((link, i) => {
    const translated = existsSync(join(siteDir, 'ja', page(link)))
    assert.equal(ja[i], translated ? `/ja${link}` : link, `ja link for ${link}`)
  })
  // The core pages that the menus link to are among the translated ones.
  for (const p of JA_REQUIRED) {
    const link = englishLink(p)
    if (en.includes(link)) assert.ok(ja.includes(`/ja${link}`), `ja menu does not link /ja${link}`)
  }
})

test('the language menu marks Japanese as a machine-translated draft', () => {
  assert.match(locales.ja.label, /機械翻訳/)
})

test('notice: a translated page opens with the notice that links the guide', () => {
  const good = `# タイトル {#title}\n\n${JA_NOTICE}\n下書きです（[翻訳ガイド](${TRANSLATION_GUIDE})）。\n:::\n\n本文。\n`
  assert.deepEqual(noticeProblems(good, 'guide/x.md'), [])
  assert.equal(noticeProblems('# タイトル\n\n本文。\n', 'guide/x.md').length, 1)
  assert.equal(noticeProblems(`# タイトル\n\n${JA_NOTICE}\n下書きです。\n:::\n`, 'guide/x.md').length, 1)
  assert.deepEqual(noticeProblems(`---\novp:\n  hero:\n    notice:\n      link: ${TRANSLATION_GUIDE}\n---\n`, 'index.md'), [])
  assert.equal(noticeProblems('---\nlayout: home\n---\n', 'index.md').length, 1)
})

test('stubs: one per untranslated English page, linking to it', () => {
  assert.equal(stubContent('# Alerts {#alerts}\n\nText.', 'guide/alerts.md').split('\n')[0], '# Alerts')
  assert.match(stubContent('# REST API\n', 'api/index.md'), /\[英語版を読む\]\(\/api\/\)/)
  assert.match(stubContent('# X\n', 'guide/x.md'), /このページはまだ翻訳されていません/)

  const pages = listSitePages(siteDir)
  const en = pages.filter((p) => !/^(zh|zh-TW|ja)\//.test(p))
  const ja = new Set(pages.filter((p) => p.startsWith('ja/')).map((p) => p.slice(3)))
  const stubs = stubRoutes(siteDir).map((r) => `${r.params.page}.md`)
  assert.deepEqual(stubs, en.filter((p) => !ja.has(p)).sort())
  for (const r of stubRoutes(siteDir)) {
    const md = `${r.params.page}.md`
    assert.ok(r.content.includes(`](${englishLink(md)})`), md)
  }
  // VitePress knows the stubs as pages under ja/.
  for (const s of stubs) assert.ok(config.pages.includes(`ja/${s}`), `ja/${s} is not a page`)
})

test('localeRouteProblems: every page in every language', () => {
  assert.deepEqual(localeRouteProblems(['index.html', 'a.html', 'zh/index.html', 'zh/a.html', 'zh-TW/index.html', 'zh-TW/a.html', 'ja/index.html', 'ja/a.html', '404.html']), [])
  assert.deepEqual(localeRouteProblems(['index.html', 'a.html', 'zh/index.html', 'zh/a.html', 'zh-TW/index.html', 'zh-TW/a.html', 'ja/index.html']), [
    'ja/a.html: missing, but the language menu links to it from the other languages',
  ])
})

test('headingIds lists heading anchors in order', () => {
  assert.deepEqual(headingIds('<h1 id="a" tabindex="-1">A</h1><p id="x"></p><h2 id="b-c">B</h2>'), ['a', 'b-c'])
})

test('translated Japanese pages give each heading its English anchor', () => {
  // The build checks the rendered ids (check-dist.mjs); here the source:
  // every heading of a translated page carries an explicit {#id}.
  for (const p of listSitePages(siteDir).filter((p) => p.startsWith('ja/') && p !== 'ja/index.md')) {
    const text = readFileSync(join(siteDir, p), 'utf8')
    let fence = false
    for (const line of text.split('\n')) {
      if (/^\s*(```|~~~)/.test(line)) fence = !fence
      if (!fence && /^#{1,6} /.test(line)) assert.match(line, /\{#[^}]+\}\s*$/, `${p}: ${line}`)
    }
  }
})

test('listSitePages skips the generated zh-TW pages', () => {
  const dir = mkdtempSync(join(tmpdir(), 'ovp-site-'))
  for (const p of ['a.md', 'zh/a.md', 'zh-TW/a.md', 'ja/a.md']) {
    mkdirSync(join(dir, p, '..'), { recursive: true })
    writeFileSync(join(dir, p), '# A\n')
  }
  assert.deepEqual(listSitePages(dir), ['a.md', 'ja/a.md', 'zh/a.md'])
})

test('the config adds hreflang links and keeps Japanese stubs out of the sitemap', async () => {
  const uc = config.userConfig
  const head = await uc.transformHead({ pageData: { relativePath: 'guide/alerts.md' } })
  const langs = head.filter(([tag, a]) => tag === 'link' && a.rel === 'alternate').map(([, a]) => a.hreflang)
  assert.deepEqual(langs, ['en', 'zh-CN', 'zh-TW', 'x-default'])
  const items = await uc.sitemap.transformItems([{ url: 'ja/guide/alerts.html' }, { url: 'guide/alerts.html' }])
  assert.deepEqual(items.map((i) => i.url), ['guide/alerts.html'])
})
