// Strings used by theme components (not by Markdown pages).
export interface ThemeStrings {
  footerLicense: string
  footerSource: string
  footerContact: string
  copy: string
  copied: string
}

const en: ThemeStrings = {
  footerLicense: 'License',
  footerSource: 'Source code on GitHub',
  footerContact: 'Contact',
  copy: 'Copy',
  copied: 'Copied',
}

const zh: ThemeStrings = {
  footerLicense: '许可证',
  footerSource: 'GitHub 源代码',
  footerContact: '联系',
  copy: '复制',
  copied: '已复制',
}

const zhTW: ThemeStrings = {
  footerLicense: '授權條款',
  footerSource: 'GitHub 原始碼',
  footerContact: '聯絡',
  copy: '複製',
  copied: '已複製',
}

const ja: ThemeStrings = {
  footerLicense: 'ライセンス',
  footerSource: 'GitHub のソースコード',
  footerContact: '連絡先',
  copy: 'コピー',
  copied: 'コピーしました',
}

// lang is the page language from useData(), e.g. "en-US", "zh-CN", "zh-TW" or "ja-JP".
export function themeStrings(lang: string): ThemeStrings {
  const l = lang.toLowerCase()
  if (l.startsWith('zh-tw') || l.startsWith('zh-hk') || l.startsWith('zh-hant')) return zhTW
  if (l.startsWith('zh')) return zh
  if (l.startsWith('ja')) return ja
  return en
}
