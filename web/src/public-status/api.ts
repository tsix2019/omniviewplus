import type { Schemas } from '@/api/types'

export type PublicStatus = Schemas['PublicStatus']
export type PublicItem = Schemas['PublicStatusItem']
export type PublicIncident = Schemas['PublicStatusIncident']

// The hub's rate limit window is one minute; a longer wait is not believed.
const MAX_RETRY_AFTER_S = 300
// RFC 9110 IMF-fixdate, the only HTTP-date form senders may generate.
const HTTP_DATE_RE = /^[A-Z][a-z]{2}, \d{2} [A-Z][a-z]{2} \d{4} \d{2}:\d{2}:\d{2} GMT$/

export class PublicStatusError extends Error {
  // retryAfter is the Retry-After of a 429 in whole seconds, or null.
  constructor(
    public readonly status: number,
    public readonly retryAfter: number | null = null,
  ) {
    super(`public status request failed with HTTP ${status}`)
    this.name = 'PublicStatusError'
  }
}

export function publicStatusUrl(slug: string): string {
  return `/api/v1/public/status/${encodeURIComponent(slug)}`
}

// parseRetryAfter reads a Retry-After value in whole seconds, capped at
// MAX_RETRY_AFTER_S. The hub sends delay-seconds (public.go); an HTTP date is
// counted from now. Anything else gives null.
export function parseRetryAfter(value: string | null, now: number = Date.now()): number | null {
  const v = value?.trim() ?? ''
  if (/^\d+$/.test(v)) return Math.min(Number(v), MAX_RETRY_AFTER_S)
  if (!HTTP_DATE_RE.test(v)) return null
  const at = Date.parse(v)
  if (Number.isNaN(at)) return null
  return Math.min(Math.max(0, Math.ceil((at - now) / 1000)), MAX_RETRY_AFTER_S)
}

// fetchPublicStatus is the only request the public page makes. It sends no
// cookies: the page must work the same for visitors and signed-in users.
export async function fetchPublicStatus(slug: string, fetchFn: typeof fetch = fetch): Promise<PublicStatus> {
  const res = await fetchFn(publicStatusUrl(slug), { credentials: 'omit', headers: { Accept: 'application/json' } })
  if (!res.ok) throw new PublicStatusError(res.status, res.status === 429 ? parseRetryAfter(res.headers.get('Retry-After')) : null)
  return (await res.json()) as PublicStatus
}
