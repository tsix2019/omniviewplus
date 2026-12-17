import { createAppI18n, type Locale } from '@/i18n'
import ja from '@/i18n/ja.json'
import zhCN from '@/i18n/zh-CN.json'
import zhTW from '@/i18n/zh-TW.json'

// testI18n is the panel's i18n with every message pack loaded up front, as
// component tests expect; the panel itself loads non-English packs on demand.
export function testI18n(locale: Locale = 'en') {
  return createAppI18n(locale, { 'zh-CN': zhCN, 'zh-TW': zhTW, ja })
}
