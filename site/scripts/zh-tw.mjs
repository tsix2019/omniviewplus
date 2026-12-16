// Simplified -> Traditional Chinese (Taiwan standard, with phrase
// conversion) through OpenCC. ASCII text, code and placeholders pass
// through unchanged because OpenCC only maps Chinese characters and words.
import * as OpenCCModule from 'opencc-js'

const OpenCC = OpenCCModule.default ?? OpenCCModule
const converter = OpenCC.Converter({ from: 'cn', to: 'twp' })

// Phrase corrections where OpenCC's Taiwan phrases change the meaning.
// They apply to every string (web and mobile packs, site pages and site
// navigation), so they never go stale the way whole-string overrides would.
// The longest match wins, so a longer entry mapped to itself is an exception.
//
// BEFORE maps Simplified -> Simplified and runs before the conversion.
export const BEFORE = [
  ['网卡', '网路卡'], // OpenCC: 網絡卡
  ['分区', '分割区'], // OpenCC: 分割槽
  ['进程', '处理程序'], // OpenCC: 程序 (procedure)
  ['守护进程', '守护程序'], // daemon -> 守護程式
  // In this product a 窗口 is a time window (maintenance, statistics, grace);
  // OpenCC makes it 視窗 (a GUI window). GUI windows are listed as exceptions:
  // add any new GUI-window compound here.
  ['窗口', '时段'],
  ['窗口时间', '时段'], // 在窗口时间内 -> 在時段內
  ['管理员窗口', '管理员窗口'],
  ['PowerShell 窗口', 'PowerShell 窗口'],
  ['滑动窗口', '滑动窗口'], // sliding window: 滑動視窗 is the Taiwan term
]
// AFTER maps Traditional -> Traditional and runs after the conversion, for
// OpenCC phrases that a Simplified input cannot avoid.
export const AFTER = [
  ['映象', '鏡像'], // 镜像: a download mirror or a container image; 映象 is neither in Taiwan usage
  ['型別', '類型'], // 类型: 型別 is the programming-language term only
  ['周曆史', '週歷史'], // 周历史 (weeks of history): OpenCC reads 周历 as a weekly calendar
]

const before = OpenCC.CustomConverter(BEFORE)
const after = OpenCC.CustomConverter(AFTER)

export function toTW(text) {
  return after(converter(before(text)))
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

const isObject = (v) => v !== null && typeof v === 'object' && !Array.isArray(v)

// resolveOverrides checks whole-string overrides against the zh-CN source.
// Every override leaf is { "$src": <zh-CN text>, "$tw": <zh-TW text> }; it
// is an error when the key is gone from zh-CN or its text changed, so an
// override is re-reviewed instead of silently replacing new text. Returns the
// plain tree for applyOverrides and the errors.
export function resolveOverrides(source, overrides, path = '') {
  const plain = {}
  const errors = []
  for (const [k, v] of Object.entries(overrides ?? {})) {
    const key = path ? `${path}.${k}` : k
    const src = isObject(source) && Object.hasOwn(source, k) ? source[k] : undefined
    if (isObject(v) && ('$src' in v || '$tw' in v)) {
      if (typeof v.$src !== 'string' || typeof v.$tw !== 'string' || Object.keys(v).length !== 2) {
        errors.push(`${key}: an override is {"$src": <zh-CN text>, "$tw": <zh-TW text>}`)
      } else if (src === undefined) {
        errors.push(`${key}: the key no longer exists in zh-CN.json; remove the override`)
      } else if (src !== v.$src) {
        errors.push(`${key}: the zh-CN text changed; re-review the override and update "$src"`)
      } else {
        plain[k] = v.$tw
      }
    } else if (isObject(v)) {
      if (!isObject(src)) {
        errors.push(`${key}: the key no longer exists in zh-CN.json; remove the override`)
        continue
      }
      const sub = resolveOverrides(src, v, key)
      plain[k] = sub.plain
      errors.push(...sub.errors)
    } else {
      errors.push(`${key}: an override is {"$src": <zh-CN text>, "$tw": <zh-TW text>}`)
    }
  }
  return { plain, errors }
}

// Product literals quoted in inline code on the zh pages. The hub stores them
// in Simplified Chinese (hub/alert/locale.go), so the zh-TW pages keep them
// unconverted: a reader searching the panel for them must find them.
export const KEEP_CODE = ['CPU 使用率过高']

const NOTICE =
  '::: info 自動轉換\n本頁由簡體中文版以 OpenCC 自動轉換為繁體中文，尚未經人工校對。歡迎在 GitHub 上協助修正。\n:::\n'

// convertPage turns a site/zh page into its site/zh-TW counterpart.
export function convertPage(markdown) {
  // Kept literals become private-use tokens, which OpenCC leaves alone.
  const kept = []
  let src = markdown
  for (const literal of KEEP_CODE) {
    src = src.split('`' + literal + '`').join(`\uE000${kept.length}\uE001`)
    kept.push('`' + literal + '`')
  }
  // Markdown links, quoted paths and unquoted YAML `link:` values (home page).
  const text = toTW(src)
    .replace(/\]\(\/zh\//g, '](/zh-TW/')
    .replace(/(["'])\/zh\//g, '$1/zh-TW/')
    .replace(/^(\s*(?:-\s+)?link:\s*)\/zh\//gm, '$1/zh-TW/')
    .replace(/\uE000(\d+)\uE001/g, (_, i) => kept[Number(i)])
  const fm = text.match(/^---\n[\s\S]*?\n---\n/)
  const head = fm ? fm[0] : ''
  if (/^layout:\s*home\s*$/m.test(head)) return text
  const body = text.slice(head.length).replace(/^\n+/, '')
  return `${head}${head ? '\n' : ''}${NOTICE}\n${body}`
}
