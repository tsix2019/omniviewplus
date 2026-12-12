// Name of the meta tag the hub injects into index.html for a status page
// (hub/statuspage/public.go, servePage). On a custom domain it is the only
// source of the slug.
export const STATUS_META = 'ovp-status-slug'

// The hub's slug rule (hub/statuspage/model.go, slugRe).
const SLUG_RE = /^[a-z0-9-]{1,40}$/
const PATH_RE = /^\/status\/([a-z0-9-]{1,40})\/?$/

export function detectStatusSlug(doc: Pick<Document, 'querySelector'>, pathname: string): string | null {
  const meta = doc.querySelector(`meta[name="${STATUS_META}"]`)?.getAttribute('content') ?? ''
  if (SLUG_RE.test(meta)) return meta
  const m = PATH_RE.exec(pathname)
  return m ? m[1]! : null
}
