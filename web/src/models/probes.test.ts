import { describe, expect, it } from 'vitest'
import type { Probe } from '@/api/types'
import { availability, emptyProbeForm, formToProbeInput, probeSeries, probeState, probeToForm, validateProbeForm } from './probes'

const probe: Probe = {
  id: 3, device_id: 1, name: 'site', kind: 'http', target: 'https://example.com', interval_sec: 60, timeout_sec: 10, expect: 'ok',
  expect_status: 200, severity: 'critical', enabled: true, last_ok: false, last_checked_at: 5,
  runner: 'agent', params: {}, last_value: null, agent_supported: true, created_at: 1,
}

describe('probe form', () => {
  it('round-trips a probe', () => {
    expect(formToProbeInput(probeToForm(probe))).toEqual({
      name: 'site', kind: 'http', target: 'https://example.com', interval_sec: 60, timeout_sec: 10, expect: 'ok', expect_status: 200, severity: 'critical', enabled: true,
    })
  })

  it('drops http-only fields for other kinds', () => {
    const f = { ...emptyProbeForm(), name: 'ssh', kind: 'tcp' as const, target: 'db:5432', expect: 'x', expect_status: '200' }
    expect(formToProbeInput(f)).toMatchObject({ expect: '', expect_status: 0 })
  })

  it('validates per kind', () => {
    expect(validateProbeForm({ ...emptyProbeForm(), name: '', target: 'ftp://x' })).toMatchObject({
      name: { key: 'validation.required' },
      target: { key: 'probes.targetHttp' },
    })
    expect(validateProbeForm({ ...emptyProbeForm(), name: 'a', kind: 'tcp', target: 'host' }).target).toEqual({ key: 'probes.targetTcp' })
    expect(validateProbeForm({ ...emptyProbeForm(), name: 'a', kind: 'tcp', target: '[::1]:22' })).toEqual({})
    expect(validateProbeForm({ ...emptyProbeForm(), name: 'a', target: 'https://x', interval_sec: '5' }).interval_sec).toEqual({
      key: 'validation.intRange', params: { min: 10, max: 3600 },
    })
  })
})

describe('probe state and history', () => {
  it('derives a state', () => {
    expect(probeState(probe)).toBe('fail')
    expect(probeState({ ...probe, last_ok: null })).toBe('pending')
    expect(probeState({ ...probe, enabled: false })).toBe('disabled')
    expect(probeState({ ...probe, last_ok: true })).toBe('ok')
  })

  it('turns history into chart series', () => {
    const h = { probe_id: 3, from: 0, to: 1, resolution: '1h' as const, points: [
      { ts: 1, ok_count: 3, total: 4, latency_ms: 20, detail: '' },
      { ts: 2, ok_count: 0, total: 0, latency_ms: 0, detail: '' },
    ] }
    const s = probeSeries(h, { latency: 'Latency', success: 'Success' })
    expect(s.latency[0]!.points).toEqual([[1, 20], [2, null]])
    expect(s.success[0]!.points).toEqual([[1, 75], [2, null]])
    expect(availability(h)).toBe(75)
  })
})
