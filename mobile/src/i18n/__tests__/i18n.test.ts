import { getLocales } from 'expo-localization';

import { API_ERROR_KEYS } from '@/api/errorKey';

import enPack from '../en.json';
import zhPack from '../zh-CN.json';
import i18n, { applyLanguage, detectLanguage, initI18n, LANGUAGES, resolveLanguage } from '../index';

describe('language selection', () => {
  it('maps the first system locale', () => {
    expect(detectLanguage([{ languageCode: 'zh' }, { languageCode: 'en' }])).toBe('zh-CN');
    expect(detectLanguage([{ languageCode: 'en' }, { languageCode: 'zh' }])).toBe('en');
    expect(detectLanguage([{ languageCode: 'fr' }])).toBe('en');
    expect(detectLanguage([{ languageCode: null }])).toBe('en');
  });

  it('resolves the preference', () => {
    expect(LANGUAGES).toEqual(['zh-CN', 'en']);
    expect(resolveLanguage('zh-CN')).toBe('zh-CN');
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

    await applyLanguage('en');
    expect(i18n.t('tabs.overview')).toBe('Overview');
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
