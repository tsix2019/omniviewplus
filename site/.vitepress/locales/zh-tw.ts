import type { DefaultTheme, LocaleSpecificConfig } from 'vitepress'
import { toTW } from '../../scripts/zh-tw.mjs'
import { zh, zhSearch } from './zh'

// zh-TW is zh with every string converted by OpenCC and every /zh/ link
// moved to /zh-TW/ (the pages themselves are generated the same way).
function convert<T>(value: T): T {
  if (typeof value === 'string') {
    if (value.startsWith('/zh/')) return ('/zh-TW/' + value.slice(4)) as T
    if (value.startsWith('^/zh/')) return ('^/zh-TW/' + value.slice(5)) as T
    return toTW(value) as T
  }
  if (Array.isArray(value)) return value.map(convert) as T
  if (value !== null && typeof value === 'object') {
    return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, convert(v)])) as T
  }
  return value
}

export const zhTW: LocaleSpecificConfig<DefaultTheme.Config> = convert(zh)
export const zhTWSearch: Partial<Omit<DefaultTheme.LocalSearchOptions, 'locales'>> = convert(zhSearch)
