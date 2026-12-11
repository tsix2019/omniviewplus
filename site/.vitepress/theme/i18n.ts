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

// lang is the page language from useData(), e.g. "en-US" or "zh-CN".
export function themeStrings(lang: string): ThemeStrings {
  return lang.toLowerCase().startsWith('zh') ? zh : en
}
