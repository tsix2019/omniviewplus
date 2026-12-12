import { describe, expect, it } from 'vitest'
import {
  emptyForm, emptyStep, formFromProbe, kindMeta, kindsFor, PROBE_MASK, probeStatus, stepNeedsWrite, toInput, validateForm, type Probe,
} from './probeWizard'

describe('kindsFor', () => {
  it('offers hub kinds without process and container', () => {
    const kinds = kindsFor('hub', []).map((k) => k.kind)
    expect(kinds).toEqual(['http', 'tcp', 'icmp', 'dns', 'tls', 'multistep', 'domain', 'push'])
    expect(kindsFor('hub', []).every((k) => k.supported)).toBe(true)
  })
  it('marks agent kinds the device cannot run', () => {
    const kinds = kindsFor('agent', ['probe.tls'])
    expect(kinds.map((k) => k.kind)).toEqual(['http', 'tcp', 'icmp', 'dns', 'tls', 'multistep', 'process', 'container'])
    expect(kinds.filter((k) => !k.supported).map((k) => k.kind)).toEqual(['icmp', 'dns', 'multistep', 'container'])
  })
  it('tells an old agent from a phase 2 agent without the permission', () => {
    // Without probe.dns the agent predates phase 2: every missing kind needs an upgrade.
    expect(kindsFor('agent', []).filter((k) => !k.supported).map((k) => k.reason)).toEqual(['needsUpgrade', 'needsUpgrade', 'needsUpgrade', 'needsUpgrade', 'needsUpgrade'])
    // A phase 2 agent leaves out icmp and container only for missing permissions.
    const modern = kindsFor('agent', ['probe.dns', 'probe.tls', 'probe.multistep', 'probe.http_json'])
    expect(modern.filter((k) => !k.supported).map((k) => [k.kind, k.reason])).toEqual([['icmp', 'notAvailable'], ['container', 'notAvailable']])
    expect(modern.find((k) => k.kind === 'http')?.reason).toBeNull()
  })
  it('knows the target of every kind', () => {
    expect(kindMeta('tls').target).toBe('hostport')
    expect(kindMeta('push').target).toBe('none')
  })
})

describe('toInput', () => {
  it('sends only the params of the kind', () => {
    const f = { ...emptyForm(), name: ' cert ', kind: 'tls' as const, target: ' example.com:443 ', minDays: 30, jsonPath: 'a.b', count: 9 }
    expect(toInput(f)).toEqual({
      name: 'cert', kind: 'tls', target: 'example.com:443', interval_sec: 60, timeout_sec: 10,
      expect: '', expect_status: 0, severity: 'warning', enabled: true, params: { min_days: 30 },
    })
  })
  it('adds the JSON condition of an http probe only when a path is set', () => {
    const f = { ...emptyForm(), name: 'api', kind: 'http' as const, target: 'https://x/health', expect: 'ok', expectStatus: 200 }
    expect(toInput(f).params).toEqual({})
    expect(toInput(f)).toMatchObject({ expect: 'ok', expect_status: 200 })
    expect(toInput({ ...f, jsonPath: 'status', jsonExpect: '== "up"' }).params).toEqual({ json_path: 'status', json_expect: '== "up"' })
  })
  it('builds multistep steps and drops empty parts', () => {
    const step = {
      ...emptyStep(), method: 'POST' as const, url: 'https://x/login', body: '{"u":1}', expectStatus: 200,
      headers: [{ k: 'Content-Type', v: 'application/json' }, { k: '', v: 'ignored' }],
      extract: [{ k: 'token', v: 'data.token' }],
    }
    const f = { ...emptyForm(), name: 'flow', kind: 'multistep' as const, target: 'ignored', steps: [step, { ...emptyStep(), url: 'https://x/me' }] }
    const input = toInput(f)
    expect(input.target).toBe('')
    expect(input.params).toEqual({
      steps: [
        { method: 'POST', url: 'https://x/login', headers: { 'Content-Type': 'application/json' }, body: '{"u":1}', expect_status: 200, extract: { token: 'data.token' } },
        { method: 'GET', url: 'https://x/me' },
      ],
    })
  })
  it('sends a body only with a method that writes', () => {
    // The textarea is hidden for GET and HEAD but keeps its text; a body there
    // would be refused where probe_write is off.
    const steps = [
      { ...emptyStep(), method: 'GET' as const, url: 'https://x/a', body: 'left over' },
      { ...emptyStep(), method: 'HEAD' as const, url: 'https://x/b', body: 'left over' },
      { ...emptyStep(), method: 'PUT' as const, url: 'https://x/c', body: 'kept' },
    ]
    expect(toInput({ ...emptyForm(), name: 'w', kind: 'multistep', steps }).params).toEqual({
      steps: [{ method: 'GET', url: 'https://x/a' }, { method: 'HEAD', url: 'https://x/b' }, { method: 'PUT', url: 'https://x/c', body: 'kept' }],
    })
  })
  it('fixes the interval of a domain probe and sends grace for push', () => {
    expect(toInput({ ...emptyForm(), name: 'd', kind: 'domain', target: 'example.com', intervalSec: 60, minDays: 20 })).toMatchObject({
      interval_sec: 43200, params: { min_days: 20 },
    })
    expect(toInput({ ...emptyForm(), name: 'p', kind: 'push', intervalSec: 86400, graceSec: 600 })).toMatchObject({
      target: '', interval_sec: 86400, params: { grace_sec: 600 },
    })
  })
  it('sends dns and icmp params', () => {
    expect(toInput({ ...emptyForm(), name: 'n', kind: 'dns', target: 'example.com', dnsType: 'MX', dnsServer: '1.1.1.1', expect: 'mx1' })).toMatchObject({
      expect: 'mx1', params: { dns_type: 'MX', dns_server: '1.1.1.1' },
    })
    expect(toInput({ ...emptyForm(), name: 'n', kind: 'icmp', target: '10.0.0.1', count: 3 }).params).toEqual({ count: 3 })
  })
})

describe('formFromProbe', () => {
  it('round-trips a multistep probe', () => {
    const probe = {
      id: 3, device_id: 5, runner: 'agent', name: 'flow', kind: 'multistep', target: '', interval_sec: 120, timeout_sec: 20,
      expect: '', expect_status: 0, severity: 'critical', enabled: false,
      params: { steps: [{ method: 'POST', url: 'https://x', headers: { A: 'b' }, extract: { t: 'a.b' }, json_path: 'ok', json_expect: '== true' }] },
      last_ok: null, last_checked_at: 0, last_value: null, agent_supported: true, created_at: 1,
    } as unknown as Probe
    const f = formFromProbe(probe)
    expect(f).toMatchObject({ runner: 'agent', deviceId: 5, kind: 'multistep', intervalSec: 120, severity: 'critical', enabled: false })
    expect(f.steps[0]).toMatchObject({ method: 'POST', headers: [{ k: 'A', v: 'b' }], extract: [{ k: 't', v: 'a.b' }], jsonPath: 'ok' })
    expect(toInput(f).params).toEqual(probe.params)
  })
  it('keeps the params of a tls probe', () => {
    const probe = {
      id: 4, device_id: 5, runner: 'agent', name: 'cert', kind: 'tls', target: 'a:443', interval_sec: 300, timeout_sec: 10,
      expect: '', expect_status: 0, severity: 'warning', enabled: true, params: { min_days: 21 },
      last_ok: true, last_checked_at: 1, last_value: 40, agent_supported: true, created_at: 1,
    } as unknown as Probe
    expect(toInput(formFromProbe(probe)).params).toEqual({ min_days: 21 })
  })
})

describe('stepNeedsWrite', () => {
  it('flags methods, bodies, extracts and variables that need probe_write', () => {
    expect(stepNeedsWrite({ ...emptyStep(), url: 'https://x' })).toBe(false)
    expect(stepNeedsWrite({ ...emptyStep(), url: 'https://x', body: 'only a hidden leftover' })).toBe(false)
    expect(stepNeedsWrite({ ...emptyStep(), method: 'DELETE', url: 'https://x' })).toBe(true)
    expect(stepNeedsWrite({ ...emptyStep(), url: 'https://x', extract: [{ k: 'id', v: 'a' }] })).toBe(true)
    expect(stepNeedsWrite({ ...emptyStep(), url: 'https://x/{{id}}' })).toBe(true)
    expect(stepNeedsWrite({ ...emptyStep(), url: 'https://x', headers: [{ k: 'Authorization', v: 'Bearer {{t}}' }] })).toBe(true)
  })
})

describe('validateForm', () => {
  const ok = { ...emptyForm(), name: 'x', kind: 'http' as const, target: 'https://example.com' }
  it('accepts a valid form', () => {
    expect(validateForm(ok, null)).toEqual([])
  })
  it('reports each problem with a message key', () => {
    expect(validateForm({ ...ok, name: ' ' }, null)).toEqual(['probeHub.errors.nameRequired'])
    expect(validateForm({ ...ok, name: 'n'.repeat(65) }, null)).toEqual(['probeHub.errors.nameTooLong'])
    expect(validateForm({ ...ok, target: 'example.com' }, null)).toEqual(['probeHub.errors.urlInvalid'])
    expect(validateForm({ ...ok, kind: 'tcp', target: 'example.com' }, null)).toEqual(['probeHub.errors.hostPortInvalid'])
    expect(validateForm({ ...ok, kind: 'icmp', target: '' }, null)).toEqual(['probeHub.errors.targetRequired'])
    expect(validateForm({ ...ok, intervalSec: 5 }, null)).toEqual(['probeHub.errors.intervalRange'])
    expect(validateForm({ ...ok, timeoutSec: 31 }, null)).toEqual(['probeHub.errors.timeoutRange'])
    expect(validateForm({ ...ok, expectStatus: 42 }, null)).toEqual(['probeHub.errors.statusRange'])
    expect(validateForm({ ...ok, kind: 'tls', target: 'a:443', minDays: 4000 }, null)).toEqual(['probeHub.errors.minDaysRange'])
    expect(validateForm({ ...ok, kind: 'icmp', target: 'a', count: 11 }, null)).toEqual(['probeHub.errors.countRange'])
  })
  it('counts the name in characters, not UTF-16 units', () => {
    // 64 emoji are 128 UTF-16 units; the hub counts runes.
    expect(validateForm({ ...ok, name: '\u{1F600}'.repeat(64) }, null)).toEqual([])
    expect(validateForm({ ...ok, name: '\u{1F600}'.repeat(65) }, null)).toEqual(['probeHub.errors.nameTooLong'])
  })
  it('allows long intervals only for push', () => {
    expect(validateForm({ ...ok, kind: 'push', target: '', intervalSec: 86400 }, null)).toEqual([])
    expect(validateForm({ ...ok, kind: 'push', target: '', intervalSec: 3_000_000 }, null)).toEqual(['probeHub.errors.pushIntervalRange'])
    expect(validateForm({ ...ok, kind: 'push', target: '', graceSec: 700_000 }, null)).toEqual(['probeHub.errors.graceRange'])
  })
  it('checks multistep steps', () => {
    const base = { ...ok, kind: 'multistep' as const, target: '' }
    expect(validateForm({ ...base, steps: [] }, null)).toEqual(['probeHub.errors.stepsCount'])
    expect(validateForm({ ...base, steps: [{ ...emptyStep(), url: 'ftp://x' }] }, null)).toEqual(['probeHub.errors.stepUrlInvalid'])
    expect(validateForm({ ...base, steps: [{ ...emptyStep(), url: 'https://x' }] }, null)).toEqual([])
  })
  it('keeps variables out of the scheme and host of a step URL (D13)', () => {
    const base = { ...ok, kind: 'multistep' as const, target: '' }
    const at = (url: string) => validateForm({ ...base, steps: [{ ...emptyStep(), url }] }, null)
    expect(at('https://{{host}}/x')).toEqual(['probeHub.errors.stepUrlVariableHost'])
    expect(at('https://api.{{env}}.example.com/x')).toEqual(['probeHub.errors.stepUrlVariableHost'])
    expect(at('{{scheme}}://example.com/x')).toEqual(['probeHub.errors.stepUrlVariableHost'])
    expect(at('https://example.com:{{port}}/x')).toEqual(['probeHub.errors.stepUrlVariableHost'])
    expect(at('https://example.com/items/{{id}}?q={{q}}')).toEqual([])
  })
  it('refuses credentials in a step URL', () => {
    const base = { ...ok, kind: 'multistep' as const, target: '' }
    expect(validateForm({ ...base, steps: [{ ...emptyStep(), url: 'https://user:pw@example.com/' }] }, null)).toEqual(['probeHub.errors.stepUrlCredentials'])
    expect(validateForm({ ...base, steps: [{ ...emptyStep(), url: 'https://user@example.com/' }] }, null)).toEqual(['probeHub.errors.stepUrlCredentials'])
    expect(validateForm({ ...base, steps: [{ ...emptyStep(), url: 'https://example.com/a@b' }] }, null)).toEqual([])
  })
  it('checks runner rules and agent capabilities', () => {
    expect(validateForm({ ...ok, runner: 'agent', deviceId: null }, [])).toEqual(['probeHub.errors.deviceRequired'])
    expect(validateForm({ ...ok, runner: 'hub', kind: 'process', target: 'nginx' }, null)).toEqual(['probeHub.errors.kindNotAllowed'])
    expect(validateForm({ ...ok, runner: 'agent', deviceId: 5, kind: 'icmp', target: 'a' }, [])).toEqual(['probeHub.errors.needsUpgrade'])
    expect(validateForm({ ...ok, runner: 'agent', deviceId: 5, kind: 'icmp', target: 'a' }, ['probe.dns'])).toEqual(['probeHub.errors.notAvailable'])
    expect(validateForm({ ...ok, runner: 'agent', deviceId: 5, jsonPath: 'a' }, [])).toEqual(['probeHub.errors.needsUpgrade'])
    expect(validateForm({ ...ok, runner: 'agent', deviceId: 5, jsonPath: 'a' }, ['probe.http_json'])).toEqual([])
    expect(validateForm({ ...ok, runner: 'agent', deviceId: 5, kind: 'icmp', target: 'a' }, null)).toEqual([])
  })
})

describe('validateForm and masked secrets (D10)', () => {
  const stored = {
    id: 7, device_id: null, runner: 'hub', name: 'flow', kind: 'multistep', target: '', interval_sec: 60, timeout_sec: 10,
    expect: '', expect_status: 0, severity: 'warning', enabled: true,
    params: { steps: [{ method: 'POST', url: 'https://api.example.com/login', headers: { Authorization: PROBE_MASK }, body: PROBE_MASK }] },
    last_ok: null, last_checked_at: 0, last_value: null, agent_supported: true, created_at: 1,
  } as unknown as Probe

  it('accepts a mask sent back for the same method and URL', () => {
    expect(validateForm(formFromProbe(stored), null, stored)).toEqual([])
  })
  it('refuses a mask once the URL or the method changed', () => {
    const moved = formFromProbe(stored)
    moved.steps[0].url = 'https://evil.example.net/login'
    expect(validateForm(moved, null, stored)).toEqual(['probeHub.errors.maskReenter'])
    const method = formFromProbe(stored)
    method.steps[0].method = 'PUT'
    expect(validateForm(method, null, stored)).toEqual(['probeHub.errors.maskReenter'])
  })
  it('refuses a mask for a new probe, a new step or an unknown header', () => {
    const f = formFromProbe(stored)
    expect(validateForm(f, null, null)).toEqual(['probeHub.errors.maskReenter'])
    const extra = formFromProbe(stored)
    extra.steps.push({ ...emptyStep(), url: 'https://api.example.com/me', headers: [{ k: 'X-Key', v: PROBE_MASK }] })
    expect(validateForm(extra, null, stored)).toEqual(['probeHub.errors.maskReenter'])
    const header = formFromProbe(stored)
    header.steps[0].headers.push({ k: 'X-Other', v: PROBE_MASK })
    expect(validateForm(header, null, stored)).toEqual(['probeHub.errors.maskReenter'])
  })
  it('refuses a value that holds the mask among other text', () => {
    const f = formFromProbe(stored)
    f.steps[0].headers[0].v = `Bearer ${PROBE_MASK}`
    expect(validateForm(f, null, stored)).toEqual(['probeHub.errors.maskPartial'])
  })
  it('ignores a masked body that is not sent', () => {
    const f = formFromProbe(stored)
    f.steps[0].method = 'GET'
    f.steps[0].headers = []
    expect(validateForm(f, null, stored)).toEqual([])
  })
})

describe('probeStatus', () => {
  const p = (part: Record<string, unknown>) =>
    ({ kind: 'http', enabled: true, agent_supported: true, last_ok: null, ...part }) as unknown as Probe
  it('puts disabled first, then what the agent cannot run, then the last result', () => {
    expect(probeStatus(p({ enabled: false, agent_supported: false }))).toBe('disabled')
    expect(probeStatus(p({ kind: 'dns', agent_supported: false, last_ok: true }))).toBe('needsUpgrade')
    expect(probeStatus(p({ kind: 'icmp', agent_supported: false }))).toBe('notAvailable')
    expect(probeStatus(p({ kind: 'container', agent_supported: false }))).toBe('notAvailable')
    expect(probeStatus(p({}))).toBe('pending')
    expect(probeStatus(p({ last_ok: true }))).toBe('up')
    expect(probeStatus(p({ last_ok: false }))).toBe('down')
  })
  it('uses the device capabilities when they are known', () => {
    // An icmp probe on an agent older than phase 2 needs an upgrade, not a permission.
    expect(probeStatus(p({ kind: 'icmp', agent_supported: false }), [])).toBe('needsUpgrade')
    expect(probeStatus(p({ kind: 'icmp', agent_supported: false }), ['probe.dns'])).toBe('notAvailable')
    expect(probeStatus(p({ kind: 'dns', agent_supported: false }), ['probe.dns', 'probe.icmp'])).toBe('needsUpgrade')
    expect(probeStatus(p({ kind: 'http', agent_supported: false, params: { json_path: 'a' } }), [])).toBe('needsUpgrade')
    expect(probeStatus(p({ kind: 'icmp', agent_supported: false }), null)).toBe('notAvailable')
  })
})
