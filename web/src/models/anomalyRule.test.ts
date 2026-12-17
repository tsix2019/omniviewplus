import { describe, expect, it } from 'vitest'
import {
  ANOMALY_DEFAULTS,
  ANOMALY_DIRECTIONS,
  anomalyMetricAllowed,
  anomalyMetrics,
  directionOf,
  fieldsFromRule,
  usesMetric,
  validateAnomaly,
  withDirection,
} from './anomalyRule'
import { RULE_METRICS } from './rules'

describe('anomaly rule fields', () => {
  it('has the defaults of the spec', () => {
    expect(ANOMALY_DEFAULTS).toEqual({ threshold: 3, duration_sec: 900, op: '>', direction_both: false })
  })

  it('maps op and direction_both to a direction and back', () => {
    expect(ANOMALY_DIRECTIONS).toEqual(['high', 'low', 'both'])
    expect(directionOf({ ...ANOMALY_DEFAULTS })).toBe('high')
    expect(directionOf({ ...ANOMALY_DEFAULTS, op: '<' })).toBe('low')
    expect(directionOf({ ...ANOMALY_DEFAULTS, op: '<', direction_both: true })).toBe('both')

    expect(withDirection(ANOMALY_DEFAULTS, 'low')).toEqual({ ...ANOMALY_DEFAULTS, op: '<', direction_both: false })
    expect(withDirection(ANOMALY_DEFAULTS, 'both')).toEqual({ ...ANOMALY_DEFAULTS, op: '>', direction_both: true })
    expect(withDirection({ ...ANOMALY_DEFAULTS, op: '<', direction_both: true }, 'high')).toEqual(ANOMALY_DEFAULTS)
    // withDirection never mutates its argument.
    expect(ANOMALY_DEFAULTS.direction_both).toBe(false)
  })

  it('reads the fields of an existing rule', () => {
    expect(fieldsFromRule({ threshold: 2.5, duration_sec: 600, op: '<', direction_both: true })).toEqual({
      threshold: 2.5,
      duration_sec: 600,
      op: '<',
      direction_both: true,
    })
    // A rule of another kind that is being switched to anomaly gets the defaults.
    expect(fieldsFromRule({ threshold: 90, duration_sec: 0, op: '>' })).toEqual(ANOMALY_DEFAULTS)
  })

  it('validates sensitivity and duration', () => {
    expect(validateAnomaly(ANOMALY_DEFAULTS)).toEqual([])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, threshold: 1, duration_sec: 60 })).toEqual([])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, threshold: 10, duration_sec: 86400 })).toEqual([])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, threshold: 0.9 })).toEqual(['threshold'])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, threshold: 10.1 })).toEqual(['threshold'])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, threshold: Number.NaN })).toEqual(['threshold'])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, duration_sec: 59 })).toEqual(['duration'])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, duration_sec: 86401 })).toEqual(['duration'])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, duration_sec: 90.5 })).toEqual(['duration'])
    expect(validateAnomaly({ ...ANOMALY_DEFAULTS, threshold: 0, duration_sec: 0 })).toEqual(['threshold', 'duration'])
  })

  it('knows which kinds need a metric and a label', () => {
    expect(usesMetric('metric')).toBe(true)
    expect(usesMetric('anomaly')).toBe(true)
    expect(usesMetric('offline')).toBe(false)
    expect(usesMetric('probe')).toBe(false)
  })
})

describe('anomaly metrics (P5-m)', () => {
  it('refuses states and one-way metrics as the hub does', () => {
    for (const m of ['smart.health', 'pool.health', 'container.state', 'wan.up', 'wan.mwan3_online']) expect(anomalyMetricAllowed(m), m).toBe(false)
    // phase 6: the container alert metrics are two states and a count of recent events
    for (const m of ['container.crashed', 'container.health', 'container.restarts_recent']) expect(anomalyMetricAllowed(m), m).toBe(false)
    for (const m of [
      'uptime', 'net.rx_total', 'net.tx_total', 'smart.power_on_hours', 'smart.reallocated', 'smart.media_errors', 'smart.wear_pct',
      'container.restarts', 'traffic.used', 'traffic.days_left',
    ]) expect(anomalyMetricAllowed(m), m).toBe(false)
    for (const m of ['client.rx_bps', 'client.tx_bps', 'client.rx_total', 'client.tx_total']) expect(anomalyMetricAllowed(m), m).toBe(false)
    for (const m of ['cpu.usage', 'mem.usage', 'net.rx_bps', 'load.1', 'gpu.temp']) expect(anomalyMetricAllowed(m), m).toBe(true)
  })

  it('offers only the rule metrics the hub accepts', () => {
    const offered = anomalyMetrics(RULE_METRICS)
    expect(offered.length).toBeGreaterThan(0)
    expect(offered.every((m) => anomalyMetricAllowed(m.metric))).toBe(true)
    expect(anomalyMetrics([...RULE_METRICS, { metric: 'wan.up', unit: 'number' }])).toEqual(offered)
  })
})
