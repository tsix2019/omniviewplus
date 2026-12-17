import assert from 'node:assert/strict'
import { test } from 'node:test'
import { basePage, hreflangHead, pageURL, withoutJaStubs } from './hreflang.mjs'

const SITE = 'https://example.test/omniviewplus/'
const JA = new Set(['index.md', 'guide/faq.md'])
const hrefs = (head) => Object.fromEntries(head.map(([, a]) => [a.hreflang, a.href]))

test('pageURL follows VitePress without cleanUrls', () => {
  assert.equal(pageURL('index.md'), '')
  assert.equal(pageURL('guide/alerts.md'), 'guide/alerts.html')
  assert.equal(pageURL('api/index.md'), 'api/')
})

test('basePage strips the locale prefix', () => {
  assert.deepEqual(basePage('zh-TW/guide/faq.md'), { prefix: 'zh-TW/', page: 'guide/faq.md' })
  assert.deepEqual(basePage('zh/guide/faq.md'), { prefix: 'zh/', page: 'guide/faq.md' })
  assert.deepEqual(basePage('ja/index.md'), { prefix: 'ja/', page: 'index.md' })
  assert.deepEqual(basePage('guide/faq.md'), { prefix: '', page: 'guide/faq.md' })
})

test('a page links every language; Japanese only where it is translated', () => {
  assert.deepEqual(hrefs(hreflangHead('zh/guide/alerts.md', SITE, JA)), {
    en: `${SITE}guide/alerts.html`,
    'zh-CN': `${SITE}zh/guide/alerts.html`,
    'zh-TW': `${SITE}zh-TW/guide/alerts.html`,
    'x-default': `${SITE}guide/alerts.html`,
  })
  assert.equal(hrefs(hreflangHead('guide/faq.md', SITE, JA)).ja, `${SITE}ja/guide/faq.html`)
  assert.equal(hrefs(hreflangHead('ja/index.md', SITE, JA)).ja, `${SITE}ja/`)
  for (const [tag, attrs] of hreflangHead('guide/faq.md', SITE, JA)) {
    assert.equal(tag, 'link')
    assert.equal(attrs.rel, 'alternate')
  }
})

test('Japanese stubs and the 404 page have no alternates', () => {
  assert.deepEqual(hreflangHead('ja/guide/alerts.md', SITE, JA), [])
  assert.deepEqual(hreflangHead('404.md', SITE, JA), [])
  assert.deepEqual(hreflangHead('', SITE, JA), [])
})

test('the sitemap leaves out the Japanese stubs', () => {
  const links = [
    { url: 'guide/alerts.html', lang: 'en-US' },
    { url: 'ja/guide/alerts.html', lang: 'ja-JP' },
  ]
  const items = [
    { url: 'guide/alerts.html', links },
    { url: 'ja/guide/alerts.html', links },
    { url: 'ja/', links: [] },
    { url: 'ja/guide/faq.html' },
    { url: 'zh/guide/alerts.html' },
  ]
  const got = withoutJaStubs(items, JA)
  assert.deepEqual(got.map((i) => i.url), ['guide/alerts.html', 'ja/', 'ja/guide/faq.html', 'zh/guide/alerts.html'])
  assert.deepEqual(got[0].links, [{ url: 'guide/alerts.html', lang: 'en-US' }])
})
