import type { Probe, ProbeHistory, ProbeInput, Schemas, Severity } from '@/api/types'
import type { ChartSeries } from '@/charts/options'
import { intInRange, maxLength, required, type FieldError, type FormErrors } from './validation'

export type ProbeKind = Schemas['ProbeKind']
export const PROBE_KINDS: readonly ProbeKind[] = ['http', 'tcp', 'process']
export const SEVERITIES: readonly Severity[] = ['info', 'warning', 'critical']

export interface ProbeForm {
  name: string
  kind: ProbeKind
  target: string
  interval_sec: string
  timeout_sec: string
  expect: string
  expect_status: string
  severity: Severity
  enabled: boolean
}

export function emptyProbeForm(): ProbeForm {
  return { name: '', kind: 'http', target: '', interval_sec: '60', timeout_sec: '10', expect: '', expect_status: '0', severity: 'warning', enabled: true }
}

export function probeToForm(p: Probe): ProbeForm {
  return {
    name: p.name,
    kind: p.kind,
    target: p.target,
    interval_sec: String(p.interval_sec),
    timeout_sec: String(p.timeout_sec),
    expect: p.expect,
    expect_status: String(p.expect_status),
    severity: p.severity,
    enabled: p.enabled,
  }
}

const TCP_TARGET = /^(\[[0-9A-Fa-f:.]+\]|[^:\s[\]]+):(\d{1,5})$/

function targetError(f: ProbeForm): FieldError | null {
  const t = f.target.trim()
  if (t === '') return { key: 'validation.required' }
  if (t.length > 512) return { key: 'validation.maxLength', params: { max: 512 } }
  if (f.kind === 'http' && !/^https?:\/\/\S+$/.test(t)) return { key: 'probes.targetHttp' }
  if (f.kind === 'tcp') {
    const m = TCP_TARGET.exec(t)
    const port = m ? Number(m[2]) : 0
    if (!m || port < 1 || port > 65535) return { key: 'probes.targetTcp' }
  }
  return null
}

export function validateProbeForm(f: ProbeForm): FormErrors<keyof ProbeForm> {
  const e: FormErrors<keyof ProbeForm> = {}
  const name = required(f.name) ?? maxLength(f.name.trim(), 64)
  if (name) e.name = name
  const target = targetError(f)
  if (target) e.target = target
  const interval = intInRange(f.interval_sec, 10, 3600)
  if (interval) e.interval_sec = interval
  const timeout = intInRange(f.timeout_sec, 1, 30)
  if (timeout) e.timeout_sec = timeout
  if (f.kind === 'http') {
    const status = intInRange(f.expect_status, 0, 599)
    if (status) e.expect_status = status
    const expect = maxLength(f.expect, 256)
    if (expect) e.expect = expect
  }
  return e
}

export function formToProbeInput(f: ProbeForm): ProbeInput {
  const http = f.kind === 'http'
  return {
    name: f.name.trim(),
    kind: f.kind,
    target: f.target.trim(),
    interval_sec: Number(f.interval_sec),
    timeout_sec: Number(f.timeout_sec),
    expect: http ? f.expect : '',
    expect_status: http ? Number(f.expect_status) : 0,
    severity: f.severity,
    enabled: f.enabled,
  }
}

export function probeState(p: Probe): 'ok' | 'fail' | 'pending' | 'disabled' {
  if (!p.enabled) return 'disabled'
  if (p.last_ok === null) return 'pending'
  return p.last_ok ? 'ok' : 'fail'
}

export function probeSeries(h: ProbeHistory, names: { latency: string; success: string }): { latency: ChartSeries[]; success: ChartSeries[] } {
  return {
    latency: [{ name: names.latency, points: h.points.map((p) => [p.ts, p.total > 0 ? p.latency_ms : null]) }],
    success: [{ name: names.success, points: h.points.map((p) => [p.ts, p.total > 0 ? (100 * p.ok_count) / p.total : null]) }],
  }
}

export function availability(h: ProbeHistory): number | null {
  let ok = 0
  let total = 0
  for (const p of h.points) {
    ok += p.ok_count
    total += p.total
  }
  return total > 0 ? (100 * ok) / total : null
}
