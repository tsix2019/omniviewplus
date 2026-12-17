import { defineConfig } from 'vitepress'
import { fileURLToPath } from 'node:url'
import meta from '../meta.json'
import { hreflangHead, translatedJaPages, withoutJaStubs } from '../scripts/hreflang.mjs'
import { en } from './locales/en'
import { zh, zhSearch } from './locales/zh'
import { ja, jaSearch } from './locales/ja'
import { zhTW, zhTWSearch } from './locales/zh-tw'

// '/omniviewplus/' — derived from the site URL so it cannot drift from proto/meta.
const base = new URL(meta.siteUrl).pathname

// The English pages that have a real Japanese translation: only they get a
// Japanese alternate, and only the stubs of the others leave the sitemap.
const translatedJa = translatedJaPages(fileURLToPath(new URL('..', import.meta.url)))

// Tokenizer for the local search index and for search queries. The default
// tokenizer splits on spaces and punctuation only, so a Chinese sentence would
// become one long token and searching for a word inside it would find nothing.
// Intl.Segmenter splits Chinese into words and leaves Latin words intact.
// VitePress serializes this function into the page, so it must not reference
// anything outside its own body.
function tokenize(text: string): string[] {
  const segmenter = new Intl.Segmenter('zh-CN', { granularity: 'word' })
  const tokens: string[] = []
  for (const part of segmenter.segment(text)) {
    if (!part.isWordLike) continue
    tokens.push(part.segment)
    // Make OVP_PUBLIC_URL findable by "public" as well.
    if (part.segment.includes('_')) tokens.push(...part.segment.split('_').filter(Boolean))
  }
  return tokens
}

export default defineConfig({
  title: meta.name,
  base,
  lastUpdated: true,
  sitemap: { hostname: meta.siteUrl, transformItems: (items) => withoutJaStubs(items, translatedJa) },
  // hreflang alternates for search engines (phase 6 item 10).
  transformHead: ({ pageData }) => (pageData.isNotFound ? [] : hreflangHead(pageData.relativePath, meta.siteUrl, translatedJa)),
  head: [
    ['link', { rel: 'icon', type: 'image/svg+xml', href: `${base}logo.svg` }],
    ['meta', { name: 'theme-color', content: '#2f6feb' }],
  ],
  themeConfig: {
    logo: '/logo.svg',
    socialLinks: [{ icon: 'github', link: meta.repoUrl }],
    search: {
      provider: 'local',
      options: {
        miniSearch: {
          options: { tokenize },
        },
        locales: {
          zh: zhSearch,
          'zh-TW': zhTWSearch,
          ja: jaSearch,
        },
      },
    },
  },
  locales: {
    root: { label: 'English', lang: 'en-US', ...en },
    zh: { label: '简体中文', lang: 'zh-CN', link: '/zh/', ...zh },
    'zh-TW': { label: '繁體中文', lang: 'zh-TW', link: '/zh-TW/', ...zhTW },
    // The language menu marks Japanese as a machine-translated draft (phase 5 decision 3).
    ja: { label: '日本語（機械翻訳の下書き）', lang: 'ja-JP', link: '/ja/', ...ja },
  },
})
