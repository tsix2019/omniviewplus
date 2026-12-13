import type { Schemas } from '@/api/types'

/** A pairing code lives five minutes on the hub. */
export const PAIR_TTL_MS = 300_000
/** How often the panel looks for the new phone while the QR code is shown. */
export const PAIR_POLL_MS = 3000

export type MobileDevice = Schemas['MobileDevice']
export type PairStart = Schemas['MobilePairStart']
export type AppChannelConfig = Required<Schemas['ChannelConfigApp']>

/** The platforms a phone reports; each has a mobileDevices.platform.* label. */
export const MOBILE_PLATFORMS: readonly MobileDevice['platform'][] = ['ios', 'android']

export function formatPairCode(code: string): string {
  return code.length === 8 ? `${code.slice(0, 4)} ${code.slice(4)}` : code
}

export function secondsLeft(deadline: number, now: number): number {
  return Math.max(0, Math.ceil((deadline - now) / 1000))
}

/**
 * The hub's clock now, from a pairing response the panel received at local
 * time `receivedAt`: the hub time of that response (`serverNow` when the hub
 * gives one, else the moment the code was issued, expires_at - PAIR_TTL_MS)
 * plus the local time elapsed since. The browser clock's offset from the hub
 * never matters, and a browser clock that steps back does not add time.
 */
export function hubNow(start: Pick<PairStart, 'expires_at'>, receivedAt: number, localNow: number, serverNow?: number): number {
  return (serverNow ?? start.expires_at - PAIR_TTL_MS) + Math.max(0, localNow - receivedAt)
}

export function formatCountdown(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

/**
 * The phone that was not in `before` and was created at or after `since`
 * (hub time: expires_at minus PAIR_TTL_MS), or null.
 */
export function newDeviceSince(
  before: readonly MobileDevice[],
  after: readonly MobileDevice[],
  since: number,
): MobileDevice | null {
  const known = new Set(before.map((d) => d.id))
  return after.find((d) => !known.has(d.id) && d.created_at >= since) ?? null
}

const isUserId = (v: unknown): v is number => Number.isSafeInteger(v) && (v as number) > 0

const sortedIds = (ids: Iterable<number>): number[] => [...new Set(ids)].sort((a, b) => a - b)

/** The valid ids of a stored user_ids value, once each and sorted. */
export function userIdsOf(raw: unknown): number[] {
  return Array.isArray(raw) ? sortedIds(raw.filter(isUserId)) : []
}

/** A stored app channel config, with unknown fields and bad ids dropped. */
export function parseAppConfig(raw: unknown): AppChannelConfig {
  const o = typeof raw === 'object' && raw !== null && !Array.isArray(raw) ? (raw as Record<string, unknown>) : {}
  return { user_ids: userIdsOf(o.user_ids), relay: typeof o.relay === 'string' ? o.relay : '' }
}

/** "3, 1" -> [1, 3] (full-width commas too); null when any part is not a positive safe integer. */
export function parseUserIds(text: string): number[] | null {
  const parts = text.split(/[,\uFF0C]/).map((p) => p.trim()).filter((p) => p !== '')
  const ids: number[] = []
  for (const p of parts) {
    const n = Number(p)
    if (!/^[0-9]+$/.test(p) || !isUserId(n)) return null
    ids.push(n)
  }
  return sortedIds(ids)
}

export function formatUserIds(ids: readonly number[]): string {
  return ids.join(', ')
}
