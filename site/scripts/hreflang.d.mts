export interface HreflangLocale {
  prefix: string
  hreflang: string
}
export const HREFLANG: HreflangLocale[]
export function basePage(relativePath: string): { prefix: string; page: string }
export function pageURL(page: string): string
export function hreflangHead(relativePath: string, siteUrl: string, translatedJa: Set<string>): ['link', Record<string, string>][]
export function withoutJaStubs<T extends { url: string; links?: { url: string }[] }>(items: T[], translatedJa: Set<string>): T[]
export function translatedJaPages(siteDir: string): Set<string>
