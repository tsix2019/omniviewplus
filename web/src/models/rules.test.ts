import { describe, expect, it } from 'vitest'
import type { Rule } from '@/api/types'
import { emptyRuleForm, formToRuleInput, metricLabelKey, metricUnit, RULE_METRICS, ruleCondition, ruleToForm, validateRuleForm } from './rules'

const rule: Rule = {
  id: 1, name: 'disk', scope_type: 'group', scope_value: 'home', kind: 'metric', metric: 'disk.usage', label: '*', op: '>', threshold: 90,
  recover_threshold: 85, duration_sec: 300, direction_both: false, severity: 'critical', repeat_sec: 3600, channel_ids: [2], enabled: true, created_at: 1,
  escalate_after_sec: 600, escalate_channel_ids: [2],
}

describe('rule form', () => {
  // Until the user edits the escalation, the input omits it: a PUT without
  // it keeps the rule's stored escalation (D18), a POST stores none.
  it('round-trips a metric rule', () => {
    expect(formToRuleInput(ruleToForm(rule))).toEqual({
      name: 'disk', scope_type: 'group', scope_value: 'home', kind: 'metric', metric: 'disk.usage', label: '*', op: '>', threshold: 90,
      recover_threshold: 85, duration_sec: 300, direction_both: false, severity: 'critical', repeat_sec: 3600, channel_ids: [2], enabled: true,
    })
    expect(formToRuleInput(emptyRuleForm())).not.toHaveProperty('escalate_after_sec')
    expect(formToRuleInput(emptyRuleForm())).not.toHaveProperty('escalate_channel_ids')
  })

  it('reads the escalation and sends it once edited', () => {
    expect(ruleToForm(rule)).toMatchObject({ escalate_after_sec: 600, escalate_channel_ids: [2], escalation_edited: false })
    expect(emptyRuleForm()).toMatchObject({ escalate_after_sec: 0, escalate_channel_ids: [], escalation_edited: false })
    const edited = { ...ruleToForm(rule), escalation_edited: true }
    expect(formToRuleInput(edited)).toMatchObject({ escalate_after_sec: 600, escalate_channel_ids: [2] })
    expect(formToRuleInput({ ...edited, escalate_after_sec: 0 })).toMatchObject({ escalate_after_sec: 0, escalate_channel_ids: [] })
  })

  it('clears fields that do not apply', () => {
    const f = { ...emptyRuleForm(), name: 'down', kind: 'offline' as const, threshold: '120', scope_type: 'global' as const, scope_value: 'x', recover: '' }
    expect(formToRuleInput(f)).toMatchObject({ kind: 'offline', metric: '', label: '', op: '>', scope_value: '', recover_threshold: null, threshold: 120 })
  })

  it('validates by kind and scope', () => {
    expect(validateRuleForm({ ...emptyRuleForm(), name: '', scope_type: 'device', scope_value: '' })).toMatchObject({
      name: { key: 'validation.required' },
      scope_value: { key: 'validation.required' },
    })
    expect(validateRuleForm({ ...emptyRuleForm(), name: 'p', kind: 'probe', threshold: '0' }).threshold).toEqual({ key: 'validation.intRange', params: { min: 1, max: 100 } })
    expect(validateRuleForm({ ...emptyRuleForm(), name: 'm', threshold: 'abc', recover: 'x' })).toMatchObject({
      threshold: { key: 'validation.number' },
      recover: { key: 'validation.number' },
    })
    expect(validateRuleForm({ ...emptyRuleForm(), name: 'ok' })).toEqual({})
  })

  // An anomaly rule names a metric and a label like a metric rule; its
  // sensitivity, duration and direction come from AnomalyRuleFields.
  const anomaly: Rule = { ...rule, kind: 'anomaly', metric: 'net.rx_bps', label: 'eth0', op: '<', threshold: 2.5, recover_threshold: null, duration_sec: 600, direction_both: true }

  it('keeps the metric and label of an anomaly rule', () => {
    expect(ruleToForm(anomaly)).toMatchObject({ kind: 'anomaly', metric: 'net.rx_bps', label: 'eth0', op: '<' })
    expect(formToRuleInput(ruleToForm(anomaly))).toMatchObject({ kind: 'anomaly', metric: 'net.rx_bps', label: 'eth0', op: '<', recover_threshold: null })
    // A metric outside the form's list (a rule made through the API) is kept too.
    expect(formToRuleInput(ruleToForm({ ...anomaly, metric: 'gpu.temp' }))).toMatchObject({ metric: 'gpu.temp' })
    // The recovery threshold belongs to metric rules only.
    expect(formToRuleInput({ ...ruleToForm(anomaly), recover: '5' }).recover_threshold).toBeNull()
  })

  it('validates the metric of an anomaly rule and leaves its own fields to AnomalyRuleFields', () => {
    const f = { ...ruleToForm(anomaly), name: 'a' }
    expect(validateRuleForm(f)).toEqual({})
    expect(validateRuleForm({ ...f, metric: '' })).toEqual({ metric: { key: 'validation.required' } })
    expect(validateRuleForm({ ...f, metric: 'wan.up' })).toEqual({ metric: { key: 'anomaly.metricRefused' } })
    expect(validateRuleForm({ ...f, label: 'x'.repeat(129) })).toMatchObject({ label: { key: 'validation.maxLength' } })
    // The hidden threshold, recovery and duration of another kind do not block it.
    expect(validateRuleForm({ ...f, threshold: '', recover: 'x', duration_sec: '' })).toEqual({})
    // A metric rule may still watch a state.
    expect(validateRuleForm({ ...f, kind: 'metric', metric: 'wan.up', threshold: '1', duration_sec: '0' })).toEqual({})
  })
})

describe('ruleCondition', () => {
  it('describes each kind', () => {
    expect(ruleCondition(rule)).toEqual({ key: 'rules.cond.metric', params: { metric: 'metricName.disk_usage', label: '*', op: '>', threshold: '90.0%', duration: '5m' } })
    expect(ruleCondition({ ...rule, kind: 'offline', threshold: 120 })).toEqual({ key: 'rules.cond.offline', params: { threshold: '2m', duration: '5m' } })
    expect(ruleCondition({ ...rule, kind: 'probe', threshold: 3 })).toEqual({ key: 'rules.cond.probe', params: { threshold: '3', duration: '5m' } })
    expect(metricLabelKey('net.rx_bps')).toBe('metricName.net_rx_bps')
  })

  it('names the metrics of the container default rules (phase 6)', () => {
    for (const m of ['container.crashed', 'container.restarts_recent', 'container.health']) {
      expect(RULE_METRICS.some((r) => r.metric === m), m).toBe(true)
      expect(metricUnit(m), m).toBe('number')
    }
    const crashed: Rule = { ...rule, metric: 'container.crashed', label: '*', op: '>', threshold: 0, duration_sec: 60 }
    expect(ruleCondition(crashed).params.metric).toBe('metricName.container_crashed')
  })

  it('describes an anomaly rule by its direction', () => {
    const a: Rule = { ...rule, kind: 'anomaly', metric: 'cpu.usage', op: '>', threshold: 2.5, duration_sec: 900, direction_both: false }
    expect(ruleCondition(a)).toEqual({ key: 'anomaly.cond.high', params: { metric: 'metricName.cpu_usage', label: '*', sensitivity: '2.5', duration: '15m' } })
    expect(ruleCondition({ ...a, op: '<' }).key).toBe('anomaly.cond.low')
    expect(ruleCondition({ ...a, direction_both: true }).key).toBe('anomaly.cond.both')
  })
})
