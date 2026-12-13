import type { Schemas } from '@/api/types'

/** A pairing code lives five minutes on the hub. */
export const PAIR_TTL_MS = 300_000
/** How often the panel looks for the new phone while the QR code is shown. */
export const PAIR_POLL_MS = 3000

export type MobileDevice = Schemas['MobileDevice']
export type PairStart = Schemas['MobilePairStart']
export type AppChannelConfig = Required<Schemas['ChannelConfigApp']>

export function formatPairCode(code: string): string {
  return code.length === 8 ? `${code.slice(0, 4)} ${code.slice(4)}` : code
}

export function secondsLeft(deadline: number, now: number): number {
  return Math.max(0, Math.ceil((deadline - now) / 1000))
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

export function parseAppConfig(raw: unknown): AppChannelConfig {
  const o = typeof raw === 'object' && raw !== null ? (raw as Record<string, unknown>) : {}
  const ids = Array.isArray(o.user_ids) ? o.user_ids.filter((v): v is number => Number.isInteger(v) && (v as number) > 0) : []
  return { user_ids: ids, relay: typeof o.relay === 'string' ? o.relay : '' }
}

/** "3, 1" -> [1, 3]; null when any part is not a positive integer. */
export function parseUserIds(text: string): number[] | null {
  const parts = text.split(',').map((p) => p.trim()).filter((p) => p !== '')
  const ids = new Set<number>()
  for (const p of parts) {
    if (!/^[0-9]+$/.test(p) || Number(p) <= 0) return null
    ids.add(Number(p))
  }
  return [...ids].sort((a, b) => a - b)
}

export function formatUserIds(ids: readonly number[]): string {
  return ids.join(', ')
}
