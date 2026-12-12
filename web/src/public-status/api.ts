import type { Schemas } from '@/api/types'

export type PublicStatus = Schemas['PublicStatus']
export type PublicItem = Schemas['PublicStatusItem']
export type PublicIncident = Schemas['PublicStatusIncident']

// The hub's rate limit window is one minute; a longer wait is not believed.
const MAX_RETRY_AFTER_S = 3600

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

// parseRetryAfter reads the delay-seconds form the hub sends (public.go).
export function parseRetryAfter(value: string | null): number | null {
  if (value === null || !/^\d{1,6}$/.test(value.trim())) return null
  return Math.min(Number(value.trim()), MAX_RETRY_AFTER_S)
}

// fetchPublicStatus is the only request the public page makes. It sends no
// cookies: the page must work the same for visitors and signed-in users.
export async function fetchPublicStatus(slug: string, fetchFn: typeof fetch = fetch): Promise<PublicStatus> {
  const res = await fetchFn(publicStatusUrl(slug), { credentials: 'omit', headers: { Accept: 'application/json' } })
  if (!res.ok) throw new PublicStatusError(res.status, res.status === 429 ? parseRetryAfter(res.headers.get('Retry-After')) : null)
  return (await res.json()) as PublicStatus
}
