export const DASH = '—'

export type ValueUnit = 'percent' | 'bytes' | 'bps' | 'number' | 'seconds' | 'ms'

const UNITS = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB']

function missing(n: number | null | undefined): n is null | undefined {
  return n === null || n === undefined || !Number.isFinite(n)
}

export function formatBytes(n: number | null | undefined, digits = 1): string {
  if (missing(n)) return DASH
  let v = Math.abs(n)
  let i = 0
  while (v >= 1024 && i < UNITS.length - 1) {
    v /= 1024
    i++
  }
  const text = i === 0 ? String(Math.round(v)) : v.toFixed(digits)
  return `${n < 0 ? '-' : ''}${text} ${UNITS[i]}`
}

export function formatRate(n: number | null | undefined): string {
  return missing(n) ? DASH : `${formatBytes(n)}/s`
}

export function formatPercent(n: number | null | undefined, digits = 1): string {
  return missing(n) ? DASH : `${n.toFixed(digits)}%`
}

export function formatNumber(n: number | null | undefined, digits = 0): string {
  return missing(n) ? DASH : n.toFixed(digits)
}

// formatDuration shows the two largest non-zero units: 90 -> "1m 30s".
export function formatDuration(sec: number | null | undefined): string {
  if (missing(sec)) return DASH
  let rest = Math.max(0, Math.round(sec))
  const parts: string[] = []
  for (const [unit, size] of [['d', 86400], ['h', 3600], ['m', 60], ['s', 1]] as const) {
    const count = Math.floor(rest / size)
    rest -= count * size
    if (count > 0) parts.push(`${count}${unit}`)
  }
  return parts.length === 0 ? '0s' : parts.slice(0, 2).join(' ')
}

export function formatValue(unit: ValueUnit, n: number | null | undefined): string {
  switch (unit) {
    case 'percent':
      return formatPercent(n)
    case 'bytes':
      return formatBytes(n)
    case 'bps':
      return formatRate(n)
    case 'seconds':
      return formatDuration(n)
    case 'ms':
      return missing(n) ? DASH : `${Math.round(n)} ms`
    case 'number':
      return formatNumber(n, 2)
  }
}

export function formatDateTime(ms: number | null | undefined, locale?: string): string {
  if (missing(ms) || ms <= 0) return DASH
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium', timeStyle: 'short' }).format(new Date(ms))
}

export function formatClock(ms: number | null | undefined, locale?: string, withDate = false): string {
  if (missing(ms) || ms <= 0) return DASH
  const opts: Intl.DateTimeFormatOptions = withDate
    ? { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }
    : { hour: '2-digit', minute: '2-digit' }
  return new Intl.DateTimeFormat(locale, opts).format(new Date(ms))
}

export function formatRelative(ms: number | null | undefined, now: number, locale?: string): string {
  if (missing(ms) || ms <= 0) return DASH
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: 'always' })
  const sec = Math.round((ms - now) / 1000)
  const abs = Math.abs(sec)
  if (abs < 60) return rtf.format(sec, 'second')
  if (abs < 3600) return rtf.format(Math.round(sec / 60), 'minute')
  if (abs < 86400) return rtf.format(Math.round(sec / 3600), 'hour')
  return rtf.format(Math.round(sec / 86400), 'day')
}

export function formatDate(ms: number | null | undefined, locale?: string): string {
  if (missing(ms) || ms <= 0) return DASH
  return new Intl.DateTimeFormat(locale, { dateStyle: 'medium' }).format(new Date(ms))
}
