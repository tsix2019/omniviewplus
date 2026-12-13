import { getLocales } from 'expo-localization';

import { API_ERROR_KEYS } from '@/api/errorKey';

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

  it('has a non-empty message for every API error key in both languages', () => {
    initI18n('en');
    for (const key of API_ERROR_KEYS) {
      for (const lng of LANGUAGES) {
        expect([key, lng, i18n.exists(key, { lng })]).toEqual([key, lng, true]);
        const text = i18n.t(key, { lng, minutes: 7 });
        expect([key, lng, text.trim() !== '' && text !== key]).toEqual([key, lng, true]);
      }
    }
  });

  it('fills the minutes of errors.locked in both languages', () => {
    initI18n('en');
    expect(i18n.t('errors.locked', { lng: 'en', minutes: 15 })).toContain('15 minutes');
    expect(i18n.t('errors.locked', { lng: 'zh-CN', minutes: 15 })).toContain('15');
  });

  it('words password_login_disabled for the app, not the hub single sign-on text', () => {
    initI18n('en');
    expect(i18n.t('errors.password_login_disabled', { lng: 'en' })).toMatch(/administrators.*QR/);
    expect(i18n.t('errors.password_login_disabled', { lng: 'en' })).not.toMatch(/single sign-on/i);
    expect(i18n.t('errors.password_login_disabled', { lng: 'zh-CN' })).toContain('管理员');
  });
});
