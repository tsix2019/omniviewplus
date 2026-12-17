// Field model of anomaly alert rules (phase 5 spec, section 4).
import type { RuleMetric } from './rules'

export type Direction = 'high' | 'low' | 'both'

export const ANOMALY_DIRECTIONS: readonly Direction[] = ['high', 'low', 'both']

export interface AnomalyFields {
  /** Sensitivity in standard deviations, 1-10. */
  threshold: number
  /** How long the value must stay outside the band, 60-86400 seconds. */
  duration_sec: number
  op: '>' | '<'
  direction_both: boolean
}

export const ANOMALY_DEFAULTS: Readonly<AnomalyFields> = Object.freeze({
  threshold: 3,
  duration_sec: 900,
  op: '>',
  direction_both: false,
})

/** Kinds whose rules name a metric and a label. */
export function usesMetric(kind: string): boolean {
  return kind === 'metric' || kind === 'anomaly'
}

// P5-m: the hub refuses anomaly rules on states (hub/alert/anomaly_floor.go,
// unitState in metricUnits), on metrics that only move one way over the
// weeks a baseline spans (anomalyMonotonic) and on counts of recent events
// (anomalyWindowCounts, phase 6). Keep the lists in step with it.
const ANOMALY_REFUSED = new Set([
  // states
  'smart.health', 'pool.health', 'container.state', 'container.crashed', 'container.health', 'wan.up', 'wan.mwan3_online',
  // cumulative counters and countdowns
  'uptime', 'net.rx_total', 'net.tx_total', 'smart.power_on_hours', 'smart.reallocated', 'smart.media_errors', 'smart.wear_pct',
  'container.restarts', 'traffic.used', 'traffic.days_left',
  // counts of recent events
  'container.restarts_recent',
])

/** Whether the hub accepts an anomaly rule on metric. */
export function anomalyMetricAllowed(metric: string): boolean {
  // per-client metrics (client.*) identify LAN devices and never feed a baseline
  return !ANOMALY_REFUSED.has(metric) && !metric.startsWith('client.')
}

/** The metrics an anomaly rule may be created on, out of the form's list. */
export function anomalyMetrics(list: readonly RuleMetric[]): RuleMetric[] {
  return list.filter((m) => anomalyMetricAllowed(m.metric))
}

export function directionOf(f: Pick<AnomalyFields, 'op' | 'direction_both'>): Direction {
  if (f.direction_both) return 'both'
  return f.op === '<' ? 'low' : 'high'
}

export function withDirection(f: AnomalyFields, d: Direction): AnomalyFields {
  return { ...f, op: d === 'low' ? '<' : '>', direction_both: d === 'both' }
}

/**
 * Reads the anomaly fields of a rule. Values outside the anomaly ranges (a
 * rule of another kind that is being switched over) fall back to the defaults.
 */
export function fieldsFromRule(rule: {
  threshold: number
  duration_sec: number
  op: string
  direction_both?: boolean
}): AnomalyFields {
  const f: AnomalyFields = {
    threshold: rule.threshold,
    duration_sec: rule.duration_sec,
    op: rule.op === '<' ? '<' : '>',
    direction_both: rule.direction_both === true,
  }
  const errors = validateAnomaly(f)
  if (errors.includes('threshold')) f.threshold = ANOMALY_DEFAULTS.threshold
  if (errors.includes('duration')) f.duration_sec = ANOMALY_DEFAULTS.duration_sec
  return f
}

export type AnomalyError = 'threshold' | 'duration'

export function validateAnomaly(f: AnomalyFields): AnomalyError[] {
  const errors: AnomalyError[] = []
  if (!(f.threshold >= 1 && f.threshold <= 10)) errors.push('threshold')
  if (!Number.isInteger(f.duration_sec) || f.duration_sec < 60 || f.duration_sec > 86400) errors.push('duration')
  return errors
}
