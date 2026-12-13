import {
  DONATE_LINKS,
  donateLinksFor,
  LICENSE_URL,
  RELEASES_URL,
  releasesUrlFor,
  SITE_PAGES,
  sitePage,
  STORE_URLS,
} from '../links';

describe('links', () => {
  it('builds site pages per language', () => {
    expect(sitePage(SITE_PAGES.privacy, 'en')).toBe('https://tsix2019.github.io/omniviewplus/privacy');
    expect(sitePage(SITE_PAGES.mobileApp, 'zh-CN')).toBe('https://tsix2019.github.io/omniviewplus/zh/guide/mobile-app');
  });

  it('points at the repository', () => {
    expect(RELEASES_URL).toBe('https://github.com/tsix2019/omniviewplus/releases');
    expect(LICENSE_URL).toBe('https://github.com/tsix2019/omniviewplus/blob/main/LICENSE');
  });

  it('has no store listing and only https donation links', () => {
    expect(STORE_URLS).toEqual({ ios: '', android: '' });
    for (const link of DONATE_LINKS) expect(link.url).toMatch(/^https:\/\//);
  });

  describe('channel features', () => {
    const direct = { inAppUpdate: true, donateLinks: true };
    const store = { inAppUpdate: false, donateLinks: false };
    const sample = [{ label: 'GitHub Sponsors', url: 'https://github.com/sponsors/x' }];

    it('hides donation links where features.donateLinks is false', () => {
      expect(donateLinksFor(direct, sample)).toEqual(sample);
      expect(donateLinksFor(store, sample)).toEqual([]);
    });

    it('hides the releases link where features.inAppUpdate is false', () => {
      expect(releasesUrlFor(direct)).toBe(RELEASES_URL);
      expect(releasesUrlFor(store)).toBe('');
    });
  });
});
