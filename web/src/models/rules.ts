import type { Rule, RuleInput, Severity } from '@/api/types'
import { formatDuration, formatValue, type ValueUnit } from '@/utils/format'
import { intInRange, maxLength, numberValue, required, type FieldError, type FormErrors } from './validation'
import { anomalyMetricAllowed, directionOf, usesMetric } from './anomalyRule'

export type RuleKind = Rule['kind']
export type ScopeType = Rule['scope_type']

// 'anomaly' (phase 5) uses metric and label like 'metric'; its own fields live in AnomalyRuleFields.
export const RULE_KINDS: readonly RuleKind[] = ['metric', 'offline', 'probe', 'anomaly']
export const SCOPE_TYPES: readonly ScopeType[] = ['global', 'group', 'device']
export const SEVERITY_LIST: readonly Severity[] = ['info', 'warning', 'critical']

export interface RuleMetric {
  metric: string
  unit: ValueUnit
}

export const RULE_METRICS: readonly RuleMetric[] = [
  { metric: 'cpu.usage', unit: 'percent' },
  { metric: 'cpu.core.usage', unit: 'percent' },
  { metric: 'mem.usage', unit: 'percent' },
  { metric: 'disk.usage', unit: 'percent' },
  { metric: 'load.1', unit: 'number' },
  { metric: 'load.5', unit: 'number' },
  { metric: 'load.15', unit: 'number' },
  { metric: 'net.rx_bps', unit: 'bps' },
  { metric: 'net.tx_bps', unit: 'bps' },
  { metric: 'diskio.read_bps', unit: 'bps' },
  { metric: 'diskio.write_bps', unit: 'bps' },
  { metric: 'diskio.busy', unit: 'percent' },
  // The metrics of the container default rules (phase 6), so the rules list
  // and the dialog name them.
  { metric: 'container.crashed', unit: 'number' },
  { metric: 'container.restarts_recent', unit: 'number' },
  { metric: 'container.health', unit: 'number' },
]

export function metricLabelKey(metric: string): string {
  return `metricName.${metric.replace(/\./g, '_')}`
}

export function metricUnit(metric: string): ValueUnit {
  return RULE_METRICS.find((m) => m.metric === metric)?.unit ?? 'number'
}

export interface RuleForm {
  name: string
  scope_type: ScopeType
  scope_value: string
  kind: RuleKind
  metric: string
  label: string
  op: '>' | '<'
  threshold: string
  recover: string
  duration_sec: string
  severity: Severity
  repeat_sec: string
  channel_ids: number[]
  enabled: boolean
  // Phase 2 escalation; 0 means never escalate.
  escalate_after_sec: number
  escalate_channel_ids: number[]
  // escalation_edited is set once the user changes the escalation. Until
  // then the input omits it: a PUT keeps the stored escalation (D18) and a
  // POST stores none.
  escalation_edited: boolean
}

export function emptyRuleForm(): RuleForm {
  return {
    name: '', scope_type: 'global', scope_value: '', kind: 'metric', metric: 'cpu.usage', label: '', op: '>', threshold: '90', recover: '',
    duration_sec: '300', severity: 'warning', repeat_sec: '1800', channel_ids: [], enabled: true,
    escalate_after_sec: 0, escalate_channel_ids: [], escalation_edited: false,
  }
}

export function ruleToForm(r: Rule): RuleForm {
  return {
    name: r.name,
    scope_type: r.scope_type,
    scope_value: r.scope_value,
    kind: r.kind,
    metric: usesMetric(r.kind) ? r.metric : 'cpu.usage',
    label: r.label,
    op: r.op,
    threshold: String(r.threshold),
    recover: r.recover_threshold === null ? '' : String(r.recover_threshold),
    duration_sec: String(r.duration_sec),
    severity: r.severity,
    repeat_sec: String(r.repeat_sec),
    channel_ids: [...r.channel_ids],
    enabled: r.enabled,
    escalate_after_sec: r.escalate_after_sec,
    escalate_channel_ids: [...r.escalate_channel_ids],
    escalation_edited: false,
  }
}

export function formToRuleInput(f: RuleForm): RuleInput {
  const metric = usesMetric(f.kind)
  const input: RuleInput = {
    name: f.name.trim(),
    scope_type: f.scope_type,
    scope_value: f.scope_type === 'global' ? '' : f.scope_value.trim(),
    kind: f.kind,
    metric: metric ? f.metric : '',
    label: metric ? f.label.trim() : '',
    op: metric ? f.op : '>',
    threshold: Number(f.threshold),
    recover_threshold: f.kind === 'metric' && f.recover.trim() !== '' ? Number(f.recover) : null,
    duration_sec: Number(f.duration_sec),
    // RuleDialog overrides threshold, duration_sec, op and direction_both for anomaly rules.
    direction_both: false,
    severity: f.severity,
    repeat_sec: Number(f.repeat_sec),
    channel_ids: [...f.channel_ids],
    enabled: f.enabled,
  }
  if (f.escalation_edited) {
    input.escalate_after_sec = f.escalate_after_sec
    input.escalate_channel_ids = f.escalate_after_sec > 0 ? [...f.escalate_channel_ids] : []
  }
  return input
}

function thresholdError(f: RuleForm): FieldError | null {
  if (f.kind === 'probe') return intInRange(f.threshold, 1, 100)
  if (f.kind === 'offline') return intInRange(f.threshold, 10, 86400)
  return numberValue(f.threshold)
}

export function validateRuleForm(f: RuleForm): FormErrors<keyof RuleForm> {
  const e: FormErrors<keyof RuleForm> = {}
  const name = required(f.name) ?? maxLength(f.name.trim(), 100)
  if (name) e.name = name
  if (f.scope_type !== 'global') {
    const scope = required(f.scope_value)
    if (scope) e.scope_value = scope
  }
  if (usesMetric(f.kind)) {
    const metric = required(f.metric) ?? (f.kind === 'anomaly' && !anomalyMetricAllowed(f.metric) ? { key: 'anomaly.metricRefused' } : null)
    if (metric) e.metric = metric
    const label = maxLength(f.label.trim(), 128)
    if (label) e.label = label
  }
  if (f.kind === 'metric' && f.recover.trim() !== '') {
    const recover = numberValue(f.recover)
    if (recover) e.recover = recover
  }
  // An anomaly rule's sensitivity and duration are checked by validateAnomaly;
  // the form's threshold and duration_sec are hidden for it.
  if (f.kind !== 'anomaly') {
    const threshold = thresholdError(f)
    if (threshold) e.threshold = threshold
    const duration = intInRange(f.duration_sec, 0, 86400)
    if (duration) e.duration_sec = duration
  }
  const repeat = intInRange(f.repeat_sec, 0, 604800)
  if (repeat) e.repeat_sec = repeat
  return e
}

export function ruleCondition(r: Rule): { key: string; params: Record<string, string> } {
  const duration = formatDuration(r.duration_sec)
  if (r.kind === 'offline') return { key: 'rules.cond.offline', params: { threshold: formatDuration(r.threshold), duration } }
  if (r.kind === 'probe') return { key: 'rules.cond.probe', params: { threshold: String(r.threshold), duration } }
  if (r.kind === 'anomaly') {
    return {
      key: `anomaly.cond.${directionOf(r)}`,
      params: { metric: metricLabelKey(r.metric), label: r.label, sensitivity: String(r.threshold), duration },
    }
  }
  return {
    key: 'rules.cond.metric',
    params: { metric: metricLabelKey(r.metric), label: r.label, op: r.op, threshold: formatValue(metricUnit(r.metric), r.threshold), duration },
  }
}
