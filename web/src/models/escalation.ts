export const MAX_ESCALATION_MIN = 10080 // 604800 s, the hub's limit
export const MAX_ESCALATION_CHANNELS = 20
export const DEFAULT_ESCALATION_SEC = 1800

// validateEscalation mirrors the hub (plan 3, Task 10): 0 disables escalation,
// otherwise whole seconds up to 7 days; at most 20 channel ids.
export function validateEscalation(afterSec: number, channelIds: number[]): string[] {
  const errors: string[] = []
  if (!Number.isInteger(afterSec) || afterSec < 0 || afterSec > MAX_ESCALATION_MIN * 60) errors.push('escalation.errors.delay')
  if (channelIds.length > MAX_ESCALATION_CHANNELS) errors.push('escalation.errors.channels')
  return errors
}

// validMinutes tells whether the text of the delay input is a whole number
// of minutes from 1 to MAX_ESCALATION_MIN.
export function validMinutes(raw: string): boolean {
  const n = Number(raw.trim())
  return raw.trim() !== '' && Number.isInteger(n) && n >= 1 && n <= MAX_ESCALATION_MIN
}
