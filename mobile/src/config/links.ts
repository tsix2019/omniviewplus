import type { Features } from './features';
import { meta } from './meta';

/** Store listings. Empty until the app is published there; the about page then hides the button. */
export const STORE_URLS: { ios: string; android: string } = { ios: '', android: '' };

export interface DonateLink {
  /** A proper name shown as is, e.g. "GitHub Sponsors". */
  label: string;
  url: string;
}

/** Sponsor links, shown only where features.donateLinks is true. The maintainer fills this in. */
export const DONATE_LINKS: readonly DonateLink[] = [];

export type SiteLanguage = 'zh-CN' | 'en';

export const SITE_PAGES = {
  mobileApp: 'guide/mobile-app',
  privacy: 'privacy',
} as const;

/** A page of the documentation site in the given language (Chinese pages live under /zh/). */
export function sitePage(path: string, language: SiteLanguage): string {
  return `${meta.siteUrl}${language === 'zh-CN' ? 'zh/' : ''}${path}`;
}

export const RELEASES_URL = `${meta.repoUrl}/releases`;
export const LICENSE_URL = `${meta.repoUrl}/blob/main/LICENSE`;

/** The donation links this channel may show: none where features.donateLinks is false (store). */
export function donateLinksFor(
  f: Pick<Features, 'donateLinks'>,
  links: readonly DonateLink[] = DONATE_LINKS,
): readonly DonateLink[] {
  return f.donateLinks ? links : [];
}

/** The releases page, or '' where features.inAppUpdate is false (store): store builds update through the store. */
export function releasesUrlFor(f: Pick<Features, 'inAppUpdate'>): string {
  return f.inAppUpdate ? RELEASES_URL : '';
}
