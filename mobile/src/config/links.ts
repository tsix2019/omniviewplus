import type { Language } from '@/i18n';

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

export type SiteLanguage = Language;

export const SITE_PAGES = {
  mobileApp: 'guide/mobile-app',
  privacy: 'privacy',
} as const;

/** Where each language's pages live on the documentation site; English is at the root. */
const SITE_PREFIX: Record<SiteLanguage, string> = { 'zh-CN': 'zh/', 'zh-TW': 'zh-TW/', ja: 'ja/', en: '' };

/** The only pages the site has in Japanese (p5-03 Task 26); others open in English. */
const JA_PAGES: ReadonlySet<string> = new Set([
  '',
  'guide/quick-start',
  'guide/install-docker',
  'guide/install-script',
  'guide/faq',
  'contact',
]);

/**
 * A page of the documentation site in the given language. Simplified Chinese
 * pages live under /zh/, the Traditional ones generated from them under
 * /zh-TW/, and the few Japanese ones under /ja/.
 */
export function sitePage(path: string, language: SiteLanguage): string {
  const prefix = language === 'ja' && !JA_PAGES.has(path) ? '' : SITE_PREFIX[language];
  return `${meta.siteUrl}${prefix}${path}`;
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
