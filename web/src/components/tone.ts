import type { DeviceStatus, Severity } from '@/api/types'

export type Tone = 'ok' | 'warn' | 'crit' | 'info' | 'muted' | 'accent'

export function statusTone(s: DeviceStatus): Tone {
  return s === 'online' ? 'ok' : s === 'offline' ? 'crit' : 'muted'
}

export function severityTone(s: Severity): Tone {
  return s === 'critical' ? 'crit' : s === 'warning' ? 'warn' : 'info'
}

export function usageTone(v: number | null, warn = 80, crit = 90): Tone {
  if (v === null || !Number.isFinite(v)) return 'muted'
  return v >= crit ? 'crit' : v >= warn ? 'warn' : 'ok'
}
