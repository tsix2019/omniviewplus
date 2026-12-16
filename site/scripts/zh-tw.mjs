// Simplified -> Traditional Chinese (Taiwan standard, with phrase
// conversion) through OpenCC. ASCII text, code and placeholders pass
// through unchanged because OpenCC only maps Chinese characters and words.
import * as OpenCCModule from 'opencc-js'

const OpenCC = OpenCCModule.default ?? OpenCCModule
const converter = OpenCC.Converter({ from: 'cn', to: 'twp' })

export function toTW(text) {
  return converter(text)
}

export function convertTree(value) {
  if (typeof value === 'string') return toTW(value)
  if (Array.isArray(value)) return value.map(convertTree)
  if (value !== null && typeof value === 'object') {
    return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, convertTree(v)]))
  }
  return value
}

export function applyOverrides(tree, overrides) {
  const out = { ...tree }
  for (const [k, v] of Object.entries(overrides ?? {})) {
    out[k] = v !== null && typeof v === 'object' && !Array.isArray(v) && typeof out[k] === 'object'
      ? applyOverrides(out[k], v)
      : v
  }
  return out
}

const NOTICE =
  '::: info 自動轉換\n本頁由簡體中文版以 OpenCC 自動轉換為繁體中文，尚未經人工校對。歡迎在 GitHub 上協助修正。\n:::\n'

// convertPage turns a site/zh page into its site/zh-TW counterpart.
export function convertPage(markdown) {
  // Markdown links, quoted paths and unquoted YAML `link:` values (home page).
  const text = toTW(markdown)
    .replace(/\]\(\/zh\//g, '](/zh-TW/')
    .replace(/(["'])\/zh\//g, '$1/zh-TW/')
    .replace(/^(\s*(?:-\s+)?link:\s*)\/zh\//gm, '$1/zh-TW/')
  const fm = text.match(/^---\n[\s\S]*?\n---\n/)
  const head = fm ? fm[0] : ''
  if (/^layout:\s*home\s*$/m.test(head)) return text
  const body = text.slice(head.length).replace(/^\n+/, '')
  return `${head}${head ? '\n' : ''}${NOTICE}\n${body}`
}
