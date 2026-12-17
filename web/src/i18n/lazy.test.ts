import { describe, expect, it, vi } from 'vitest'
import { createAppI18n, i18n, setLocale, switchLocale } from './index'
import ja from './ja.json'
import zhCN from './zh-CN.json'
import zhTW from './zh-TW.json'

// The panel bundles English only; the other packs load when a user switches
// to them (phase 6 item 11).
describe('locale packs load on demand', () => {
  it('starts with English only', () => {
    expect(createAppI18n('en').global.availableLocales).toEqual(['en'])
    expect(i18n.global.availableLocales).toEqual(['en'])
  })

  it('loads a pack when switching to it', async () => {
    const c = createAppI18n('en').global
    await switchLocale(c, 'ja')
    expect(c.locale.value).toBe('ja')
    expect(c.availableLocales).toContain('ja')
    expect(c.t('nav.overview')).toBe(ja.nav.overview)
    expect(document.documentElement.lang).toBe('ja')
  })

  it('lets the last of overlapping switches win', async () => {
    // The ja pack is held back until the later switches have finished, so
    // the earlier switch completes last and must not take over.
    vi.resetModules()
    let release!: () => void
    const gate = new Promise<void>((resolve) => {
      release = resolve
    })
    vi.doMock('./ja.json', async () => {
      await gate
      return { default: ja }
    })
    try {
      const fresh = await import('./index')
      const toZh = fresh.createAppI18n('en').global
      const toEn = fresh.createAppI18n('zh-CN', { 'zh-CN': zhCN }).global
      const slowZh = fresh.switchLocale(toZh, 'ja')
      const slowEn = fresh.switchLocale(toEn, 'ja')
      await fresh.switchLocale(toZh, 'zh-CN')
      await fresh.switchLocale(toEn, 'en')
      expect(toZh.locale.value).toBe('zh-CN')
      expect(toEn.locale.value).toBe('en')
      release()
      await Promise.all([slowZh, slowEn])
      expect(toZh.availableLocales).toContain('ja')
      expect(toZh.locale.value).toBe('zh-CN')
      expect(toZh.t('nav.overview')).toBe(zhCN.nav.overview)
      expect(toEn.locale.value).toBe('en')
      expect(document.documentElement.lang).toBe('en')
    } finally {
      vi.doUnmock('./ja.json')
    }
  })

  it('switches the panel through setLocale', async () => {
    await setLocale('zh-TW')
    expect(i18n.global.locale.value).toBe('zh-TW')
    expect(i18n.global.t('nav.overview')).toBe(zhTW.nav.overview)
    await setLocale('en')
    expect(i18n.global.locale.value).toBe('en')
  })

  it('keeps the language when a pack fails to load', async () => {
    vi.resetModules()
    vi.doMock('./ja.json', () => {
      throw new Error('offline')
    })
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    try {
      const fresh = await import('./index')
      const c = fresh.createAppI18n('en').global
      await fresh.switchLocale(c, 'zh-CN')
      await fresh.switchLocale(c, 'ja')
      expect(c.locale.value).toBe('zh-CN')
      expect(c.availableLocales).not.toContain('ja')
      expect(document.documentElement.lang).toBe('zh-CN')
      expect(warn).toHaveBeenCalledOnce()
    } finally {
      warn.mockRestore()
      vi.doUnmock('./ja.json')
    }
  })
})
