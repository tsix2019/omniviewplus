// Alternate-language links (hreflang) for every page, and the sitemap
// without the Japanese stub pages (phase 6 spec, section 5, item 10).
// Every page exists in English, Simplified and Traditional Chinese
// (check-docs pairs en and zh; zh-TW is generated from zh). Japanese counts
// only where site/ja/<page>.md is a real translation: the stubs that stand in
// for the other pages (ja-pages.mjs) are noindex and are no alternates.
import { listSitePages } from './ja-pages.mjs'

export const HREFLANG = [
  { prefix: '', hreflang: 'en' },
  { prefix: 'zh/', hreflang: 'zh-CN' },
  { prefix: 'zh-TW/', hreflang: 'zh-TW' },
  { prefix: 'ja/', hreflang: 'ja' },
]

// basePage splits a page path relative to the site (zh/guide/alerts.md)
// into its locale prefix and the English page path (guide/alerts.md).
export function basePage(relativePath) {
  for (const { prefix } of HREFLANG) {
    if (prefix && relativePath.startsWith(prefix)) return { prefix, page: relativePath.slice(prefix.length) }
  }
  return { prefix: '', page: relativePath }
}

// pageURL is the URL of a page relative to the site root, as VitePress
// builds it without cleanUrls: index.md -> '', guide/x.md -> guide/x.html,
// api/index.md -> api/.
export function pageURL(page) {
  return page.replace(/(^|\/)index\.md$/, '$1').replace(/\.md$/, '.html')
}

// hreflangHead returns the <link rel="alternate" hreflang> head entries of a
// page: one per language the page exists in, and x-default (English). A
// Japanese stub (noindex) and the 404 page get none.
export function hreflangHead(relativePath, siteUrl, translatedJa) {
  if (!relativePath || relativePath === '404.md') return []
  const { prefix, page } = basePage(relativePath)
  if (prefix === 'ja/' && !translatedJa.has(page)) return []
  const base = siteUrl.endsWith('/') ? siteUrl : `${siteUrl}/`
  const head = HREFLANG.filter((l) => l.prefix !== 'ja/' || translatedJa.has(page)).map((l) => [
    'link',
    { rel: 'alternate', hreflang: l.hreflang, href: base + l.prefix + pageURL(page) },
  ])
  head.push(['link', { rel: 'alternate', hreflang: 'x-default', href: base + pageURL(page) }])
  return head
}

// jaStubURL tells a sitemap URL (relative, as VitePress writes it) of a
// generated Japanese stub page.
function jaStubURL(url, translatedJa) {
  if (!url.startsWith('ja/')) return false
  const rest = url.slice('ja/'.length)
  const page = rest === '' || rest.endsWith('/') ? `${rest}index.md` : rest.replace(/\.html$/, '.md')
  return !translatedJa.has(page)
}

// withoutJaStubs drops the Japanese stub pages from the sitemap items and
// from the alternates (links) of the other items.
export function withoutJaStubs(items, translatedJa) {
  return items
    .filter((item) => !jaStubURL(item.url, translatedJa))
    .map((item) => (item.links ? { ...item, links: item.links.filter((l) => !jaStubURL(l.url, translatedJa)) } : item))
}

// translatedJaPages returns the English page paths that have a real Japanese
// page under siteDir/ja/.
export function translatedJaPages(siteDir) {
  return new Set(
    listSitePages(siteDir)
      .filter((p) => p.startsWith('ja/'))
      .map((p) => p.slice('ja/'.length)),
  )
}
