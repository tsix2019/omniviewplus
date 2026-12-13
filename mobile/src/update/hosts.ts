// URL and host rules for the update downloads. React Native's URL class does
// not parse hosts reliably, so the few URLs the updater handles are parsed
// here with one strict pattern instead.

export interface HttpUrl {
  scheme: 'http' | 'https';
  /** Lowercase host name, or a bracketed IPv6 literal. */
  host: string;
  /** "" when the URL has no explicit port. */
  port: string;
  /** scheme://host[:port], lowercase. */
  origin: string;
  /** Path, query and fragment as written ("" when absent). */
  rest: string;
}

const URL_PATTERN = /^(https?):\/\/([^/?#]*)(.*)$/i;
const AUTHORITY = /^(\[[0-9A-Fa-f:.]+\]|[A-Za-z0-9](?:[A-Za-z0-9.-]*[A-Za-z0-9])?)(?::([0-9]{1,5}))?$/;
// No whitespace, control characters or backslashes anywhere in the URL.
const UNSAFE = /[\s\u0000-\u001f\u007f\\]/;

/**
 * Parses an absolute http(s) URL without user information ("user@" is
 * refused, like the hub's P3-r rule and preflight B8). Returns null for
 * anything else.
 */
export function parseHttpUrl(url: string): HttpUrl | null {
  if (UNSAFE.test(url)) return null;
  const m = URL_PATTERN.exec(url);
  if (m === null) return null;
  const authority = AUTHORITY.exec(m[2]);
  if (authority === null) return null;
  const port = authority[2] ?? '';
  if (port !== '' && Number(port) > 65535) return null;
  const scheme = m[1].toLowerCase() as HttpUrl['scheme'];
  const host = authority[1].toLowerCase();
  return { scheme, host, port, origin: `${scheme}://${host}${port === '' ? '' : `:${port}`}`, rest: m[3] };
}

const RELEASE_HOSTS = new Set(['github.com', 'objects.githubusercontent.com', 'release-assets.githubusercontent.com']);

/**
 * Hosts GitHub serves release files from: the download link itself
 * (github.com) and the storage it redirects to. Other *.githubusercontent.com
 * hosts (raw, gist, user-images) serve user content and are not included.
 * This only keeps requests away from third parties; it is not a trust check:
 * a download is trusted only once its signature and checksum verify.
 */
export function isGitHubDownloadHost(host: string): boolean {
  return RELEASE_HOSTS.has(host.toLowerCase());
}

/** An https URL on a GitHub download host, as the releases API reports asset links. */
export function isGitHubDownloadUrl(url: string): boolean {
  const u = parseHttpUrl(url);
  return u !== null && u.scheme === 'https' && isGitHubDownloadHost(u.host);
}

/**
 * Whether a download that started at `start` may follow a redirect to `next`:
 * only to an https GitHub download host, or within the origin it started on
 * (the GitHub link itself, or the user's mirror). Any other host is refused,
 * so a mirror cannot hand the download to a third party.
 */
export function mayFollowRedirect(start: string, next: string): boolean {
  const from = parseHttpUrl(start);
  const to = parseHttpUrl(next);
  if (from === null || to === null) return false;
  if (to.origin === from.origin) return true;
  return to.scheme === 'https' && isGitHubDownloadHost(to.host);
}

/**
 * The absolute URL a Location header points to, resolved against the URL that
 * answered: absolute http(s) URLs and absolute paths ("/x") only. Anything else
 * (relative paths, scheme-relative "//host", other schemes) is null.
 */
export function resolveLocation(base: string, location: string | null | undefined): string | null {
  if (location === null || location === undefined) return null;
  const value = location.trim();
  if (parseHttpUrl(value) !== null) return value;
  if (!value.startsWith('/') || value.startsWith('//')) return null;
  const b = parseHttpUrl(base);
  if (b === null) return null;
  const resolved = `${b.origin}${value}`;
  return parseHttpUrl(resolved) === null ? null : resolved;
}
