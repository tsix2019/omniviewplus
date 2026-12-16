import { getLocales } from 'expo-localization';

import { API_ERROR_KEYS } from '@/api/errorKey';

import enPack from '../en.json';
import zhPack from '../zh-CN.json';
import i18n, { applyLanguage, detectLanguage, initI18n, LANGUAGE_NAMES, LANGUAGES, resolveLanguage } from '../index';

describe('language selection', () => {
  it('maps the first system locale', () => {
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-Hans-CN' }])).toBe('zh-CN');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-Hant-HK' }])).toBe('zh-TW');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-TW' }])).toBe('zh-TW');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-CN', languageScriptCode: 'Hant' }])).toBe('zh-TW');
    expect(detectLanguage([{ languageCode: 'zh' }, { languageCode: 'en' }])).toBe('zh-CN');
    expect(detectLanguage([{ languageCode: 'ja', languageTag: 'ja-JP' }])).toBe('ja');
    expect(detectLanguage([{ languageCode: 'en' }, { languageCode: 'zh' }])).toBe('en');
    expect(detectLanguage([{ languageCode: 'fr' }])).toBe('en');
    expect(detectLanguage([{ languageCode: null }])).toBe('en');
    expect(detectLanguage([])).toBe('en');
  });

  it('tells Traditional from Simplified Chinese by script first, then by the region in the language tag', () => {
    // Script beats region: Simplified Chinese used in Hong Kong or Taiwan stays Simplified.
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-Hans-HK' }])).toBe('zh-CN');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-Hans-TW' }])).toBe('zh-CN');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-TW', languageScriptCode: 'Hans' }])).toBe('zh-CN');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-Hant-TW' }])).toBe('zh-TW');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-Hant' }])).toBe('zh-TW');
    // Android may give no script code (expo-localization docs): the tag's region decides.
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-HK', languageScriptCode: null }])).toBe('zh-TW');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-MO' }])).toBe('zh-TW');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-SG' }])).toBe('zh-CN');
    // Unicode extensions after the region do not hide it.
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-TW-u-nu-hanidec' }])).toBe('zh-TW');
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-CN-u-ca-chinese' }])).toBe('zh-CN');
    // The device region setting (regionCode) is not used.
    expect(detectLanguage([{ languageCode: 'zh', languageTag: 'zh-Hans', regionCode: 'TW' } as never])).toBe('zh-CN');
    expect(detectLanguage([{ languageCode: 'ja', languageTag: 'ja' }])).toBe('ja');
  });

  it('resolves the preference', () => {
    expect(LANGUAGES).toEqual(['zh-CN', 'zh-TW', 'ja', 'en']);
    expect(Object.keys(LANGUAGE_NAMES).sort()).toEqual([...LANGUAGES].sort());
    expect(LANGUAGE_NAMES).toEqual({ 'zh-CN': '简体中文', 'zh-TW': '繁體中文', ja: '日本語', en: 'English' });
    expect(resolveLanguage('zh-CN')).toBe('zh-CN');
    expect(resolveLanguage('zh-TW')).toBe('zh-TW');
    expect(resolveLanguage('ja')).toBe('ja');
    expect(resolveLanguage('en')).toBe('en');
    (getLocales as jest.Mock).mockReturnValueOnce([{ languageTag: 'zh-Hans-CN', languageCode: 'zh' }]);
    expect(resolveLanguage('system')).toBe('zh-CN');
    expect(resolveLanguage('system')).toBe('en');
  });
});

describe('i18n instance', () => {
  it('initializes once and switches language', async () => {
    initI18n('en');
    expect(i18n.isInitialized).toBe(true);
    expect(i18n.t('tabs.overview')).toBe('Overview');

    initI18n('zh-CN');
    expect(i18n.language).toBe('en');

    await applyLanguage('zh-CN');
    expect(i18n.t('tabs.overview')).toBe('总览');
    expect(i18n.t('connect.reauthMessage', { name: 'Home' })).toContain('Home');

    await applyLanguage('zh-TW');
    expect(i18n.t('tabs.overview')).toBe('總覽');

    await applyLanguage('ja');
    expect(i18n.language).toBe('ja');
    expect(i18n.t('tabs.overview')).not.toBe('Overview');

    await applyLanguage('en');
    expect(i18n.t('tabs.overview')).toBe('Overview');
  });

  it('falls back to English for keys a language lacks', async () => {
    initI18n('en');
    // A namespace of its own, so the shipped packs stay untouched.
    i18n.addResourceBundle('en', 'fallbackTest', { onlyEnglish: 'Only in English' });
    try {
      for (const language of ['zh-TW', 'ja'] as const) {
        await applyLanguage(language);
        expect([language, i18n.t('onlyEnglish', { ns: 'fallbackTest' })]).toEqual([language, 'Only in English']);
      }
    } finally {
      i18n.removeResourceBundle('en', 'fallbackTest');
      await applyLanguage('en');
    }
  });

  it('uses the only plural form Japanese and Chinese have', () => {
    initI18n('en');
    for (const language of ['zh-CN', 'zh-TW', 'ja'] as const) {
      const one = i18n.t('lock.rowSubtitle', { lng: language, minutes: 1 });
      expect([language, one]).toEqual([language, expect.stringContaining('1')]);
      expect([language, one.includes('{{') || one.includes('$t(')]).toEqual([language, false]);
    }
    expect(i18n.t('overview.alertsFiring', { lng: 'ja', count: 1 })).toContain('1');
    expect(i18n.t('overview.alertsFiring', { lng: 'ja', count: 3 })).toContain('3');
  });

  it('has a distinct non-empty message for every API error key in both packs', () => {
    // Read the packs directly: with fallbackLng en, i18n.exists() is true for a key only en has.
    const get = (pack: unknown, key: string): unknown =>
      key.split('.').reduce<unknown>((node, part) => (node as Record<string, unknown> | undefined)?.[part], pack);
    for (const key of API_ERROR_KEYS) {
      const en = get(enPack, key);
      const zh = get(zhPack, key);
      expect([key, 'en', typeof en === 'string' && en.trim() !== '']).toEqual([key, 'en', true]);
      expect([key, 'zh-CN', typeof zh === 'string' && zh.trim() !== '']).toEqual([key, 'zh-CN', true]);
      expect([key, zh !== en]).toEqual([key, true]);
    }
  });

  it('fills the minutes of errors.locked in both languages', () => {
    initI18n('en');
    expect(i18n.t('errors.locked', { lng: 'en', minutes: 15 })).toContain('15 minutes');
    expect(i18n.t('errors.locked', { lng: 'zh-CN', minutes: 15 })).toContain('15 分钟');
  });

  it('uses English plural forms for counts', () => {
    initI18n('en');
    expect(i18n.t('errors.locked', { lng: 'en', minutes: 1 })).toContain('in 1 minute.');
    expect(i18n.t('errors.locked', { lng: 'en', minutes: 2 })).toContain('in 2 minutes.');
    // A plural nested with $t() in another key.
    expect(i18n.t('lock.rowSubtitle', { lng: 'en', minutes: 1 })).toContain('after 1 minute away.');
    expect(i18n.t('lock.rowSubtitle', { lng: 'en', minutes: 5 })).toContain('after 5 minutes away.');
    expect(i18n.t('lock.rowSubtitle', { lng: 'zh-CN', minutes: 5 })).toContain('离开超过 5 分钟后');
  });

  it('applyLanguage before init initializes instead of failing', async () => {
    let fresh!: typeof import('../index');
    jest.isolateModules(() => {
      fresh = require('../index');
    });
    expect(fresh.default.isInitialized).toBeFalsy();
    await fresh.applyLanguage('zh-CN');
    expect(fresh.default.isInitialized).toBe(true);
    expect(fresh.default.t('tabs.overview')).toBe('总览');
  });

  it('words password_login_disabled for the app, not the hub single sign-on text', () => {
    initI18n('en');
    expect(i18n.t('errors.password_login_disabled', { lng: 'en' })).toMatch(/administrators.*QR/);
    expect(i18n.t('errors.password_login_disabled', { lng: 'en' })).not.toMatch(/single sign-on/i);
    expect(i18n.t('errors.password_login_disabled', { lng: 'zh-CN' })).toContain('管理员');
  });
});
