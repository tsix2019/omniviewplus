import { CAP } from '@/models/capabilities'
import type { Schemas } from '@/api/types'

export type Probe = Schemas['Probe']
export type ProbeInput = Schemas['ProbeInput']
export type ProbeCreated = Schemas['ProbeCreated']
export type ProbeKind = Probe['kind']
export type Runner = Probe['runner']
export type TargetKind = 'url' | 'hostport' | 'host' | 'domain' | 'process' | 'container' | 'none'

type ProbeParams = Schemas['ProbeParams']
type ProbeStep = Schemas['ProbeStep']

export interface Pair {
  k: string
  v: string
}

export interface KindMeta {
  kind: ProbeKind
  runners: Runner[]
  target: TargetKind
  capability: string | null
}

// Why an agent cannot run a kind: an agent older than phase 2 announces no
// probe capability at all, while a phase 2 agent always announces probe.dns
// and leaves out probe.icmp and probe.container only when it lacks the
// permission (ping group range, --enable-docker).
export type KindReason = 'needsUpgrade' | 'notAvailable'

export const MAX_STEPS = 8
export const DOMAIN_INTERVAL_SEC = 43200
// PROBE_MASK replaces multistep header values and bodies for viewers and
// read-scope tokens (D10). Sent back unchanged it keeps the stored value.
export const PROBE_MASK = '********'

const NAME_MAX = 64

// Which kind runs where, what its target is and which agent capability it needs.
export const KINDS: KindMeta[] = [
  { kind: 'http', runners: ['agent', 'hub'], target: 'url', capability: null },
  { kind: 'tcp', runners: ['agent', 'hub'], target: 'hostport', capability: null },
  { kind: 'icmp', runners: ['agent', 'hub'], target: 'host', capability: CAP.probeIcmp },
  { kind: 'dns', runners: ['agent', 'hub'], target: 'domain', capability: CAP.probeDns },
  { kind: 'tls', runners: ['agent', 'hub'], target: 'hostport', capability: CAP.probeTls },
  { kind: 'multistep', runners: ['agent', 'hub'], target: 'none', capability: CAP.probeMultistep },
  { kind: 'process', runners: ['agent'], target: 'process', capability: null },
  { kind: 'container', runners: ['agent'], target: 'container', capability: CAP.probeContainer },
  { kind: 'domain', runners: ['hub'], target: 'domain', capability: null },
  { kind: 'push', runners: ['hub'], target: 'none', capability: null },
]

export function kindMeta(kind: ProbeKind): KindMeta {
  return KINDS.find((k) => k.kind === kind) ?? KINDS[0]
}

// missingReason says why an agent announcing caps cannot run what needs
// cap, or null when it can.
export function missingReason(cap: string | null, caps: string[]): KindReason | null {
  if (cap === null || caps.includes(cap)) return null
  return caps.includes(CAP.probeDns) ? 'notAvailable' : 'needsUpgrade'
}

// kindsFor lists the kinds a runner can execute. For an agent, supported says
// whether the device announced the capability the kind needs, and reason why
// not.
export function kindsFor(runner: Runner, caps: string[]): Array<KindMeta & { supported: boolean; reason: KindReason | null }> {
  return KINDS.filter((k) => k.runners.includes(runner)).map((k) => {
    const reason = runner === 'hub' ? null : missingReason(k.capability, caps)
    return { ...k, supported: reason === null, reason }
  })
}

export interface StepForm {
  method: 'GET' | 'POST' | 'PUT' | 'DELETE' | 'HEAD'
  url: string
  headers: Pair[]
  body: string
  expectStatus: number
  expect: string
  jsonPath: string
  jsonExpect: string
  extract: Pair[]
}

export interface ProbeForm {
  runner: Runner
  deviceId: number | null
  name: string
  kind: ProbeKind
  target: string
  intervalSec: number
  timeoutSec: number
  expect: string
  expectStatus: number
  severity: 'info' | 'warning' | 'critical'
  enabled: boolean
  jsonPath: string
  jsonExpect: string
  steps: StepForm[]
  minDays: number
  count: number
  dnsType: 'A' | 'AAAA' | 'CNAME' | 'MX' | 'TXT' | 'NS'
  dnsServer: string
  graceSec: number
}

export function emptyStep(): StepForm {
  return { method: 'GET', url: '', headers: [], body: '', expectStatus: 0, expect: '', jsonPath: '', jsonExpect: '', extract: [] }
}

export function emptyForm(runner: Runner = 'hub'): ProbeForm {
  return {
    runner, deviceId: null, name: '', kind: 'http', target: '', intervalSec: 60, timeoutSec: 10, expect: '', expectStatus: 0,
    severity: 'warning', enabled: true, jsonPath: '', jsonExpect: '', steps: [emptyStep()], minDays: 14, count: 4,
    dnsType: 'A', dnsServer: '', graceSec: 60,
  }
}

function toPairs(map: Record<string, string> | undefined): Pair[] {
  return Object.entries(map ?? {}).map(([k, v]) => ({ k, v }))
}

function toMap(pairs: Pair[]): Record<string, string> | undefined {
  const entries = pairs.filter((p) => p.k.trim() !== '').map((p) => [p.k.trim(), p.v] as const)
  return entries.length === 0 ? undefined : Object.fromEntries(entries)
}

export function formFromProbe(p: Probe): ProbeForm {
  const base = emptyForm(p.runner)
  const params = p.params
  return {
    ...base,
    deviceId: p.device_id,
    name: p.name,
    kind: p.kind,
    target: p.target,
    intervalSec: p.interval_sec,
    timeoutSec: p.timeout_sec,
    expect: p.expect,
    expectStatus: p.expect_status,
    severity: p.severity,
    enabled: p.enabled,
    jsonPath: params.json_path ?? '',
    jsonExpect: params.json_expect ?? '',
    steps: (params.steps ?? []).map((s) => ({
      method: s.method ?? 'GET',
      url: s.url,
      headers: toPairs(s.headers),
      body: s.body ?? '',
      expectStatus: s.expect_status ?? 0,
      expect: s.expect ?? '',
      jsonPath: s.json_path ?? '',
      jsonExpect: s.json_expect ?? '',
      extract: toPairs(s.extract),
    })),
    minDays: params.min_days ?? base.minDays,
    count: params.count ?? base.count,
    dnsType: params.dns_type ?? 'A',
    dnsServer: params.dns_server ?? '',
    graceSec: params.grace_sec ?? base.graceSec,
  }
}

// writesBody: only these methods send a body. The editor hides the body of a
// GET or HEAD step but keeps its text, so it must not be sent.
export function writesBody(method: StepForm['method']): boolean {
  return method !== 'GET' && method !== 'HEAD'
}

function sentBody(s: StepForm): string {
  return writesBody(s.method) ? s.body : ''
}

const hasVar = (s: string): boolean => s.includes('{{')

// stepNeedsWrite reports whether a step only runs where probe_write is on
// (the agent's or the hub's opt-in, D7/D11): a method other than GET or
// HEAD, a body, extracted variables or variables used anywhere.
export function stepNeedsWrite(s: StepForm): boolean {
  if (writesBody(s.method)) return true
  if (s.extract.some((p) => p.k.trim() !== '')) return true
  return hasVar(s.url) || s.headers.some((p) => hasVar(p.v))
}

function toStep(s: StepForm): ProbeStep {
  const step: ProbeStep = { method: s.method, url: s.url.trim() }
  const headers = toMap(s.headers)
  if (headers) step.headers = headers
  const body = sentBody(s)
  if (body !== '') step.body = body
  if (s.expectStatus !== 0) step.expect_status = s.expectStatus
  if (s.expect !== '') step.expect = s.expect
  if (s.jsonPath.trim() !== '') {
    step.json_path = s.jsonPath.trim()
    if (s.jsonExpect.trim() !== '') step.json_expect = s.jsonExpect.trim()
  }
  const extract = toMap(s.extract)
  if (extract) step.extract = extract
  return step
}

function toParams(f: ProbeForm): ProbeParams {
  switch (f.kind) {
    case 'http':
      return f.jsonPath.trim() === '' ? {} : { json_path: f.jsonPath.trim(), json_expect: f.jsonExpect.trim() }
    case 'multistep':
      return { steps: f.steps.map(toStep) }
    case 'tls':
    case 'domain':
      return { min_days: f.minDays }
    case 'icmp':
      return { count: f.count }
    case 'dns':
      return f.dnsServer.trim() === '' ? { dns_type: f.dnsType } : { dns_type: f.dnsType, dns_server: f.dnsServer.trim() }
    case 'push':
      return { grace_sec: f.graceSec }
    default:
      return {}
  }
}

// toInput builds the request body. Fields that do not apply to the kind are
// sent as their zero value; params holds only the keys of the kind.
export function toInput(f: ProbeForm): ProbeInput {
  const meta = kindMeta(f.kind)
  return {
    name: f.name.trim(),
    kind: f.kind,
    target: meta.target === 'none' ? '' : f.target.trim(),
    interval_sec: f.kind === 'domain' ? DOMAIN_INTERVAL_SEC : f.intervalSec,
    timeout_sec: f.timeoutSec,
    expect: f.kind === 'http' || f.kind === 'dns' ? f.expect : '',
    expect_status: f.kind === 'http' ? f.expectStatus : 0,
    severity: f.severity,
    enabled: f.enabled,
    params: toParams(f),
  }
}

function inRange(v: number, min: number, max: number): boolean {
  return Number.isInteger(v) && v >= min && v <= max
}

function isHttpUrl(s: string): boolean {
  return /^https?:\/\/\S+$/.test(s.trim())
}

// stepUrlError mirrors the hub's check of a step URL as written
// (proto/validate StepURL): no variable in the scheme or host (D13), an
// http:// or https:// URL, and no credentials before the host.
function stepUrlError(raw: string): string | null {
  const s = raw.trim()
  const sep = s.indexOf('://')
  let authority = s
  if (sep >= 0) {
    const rest = s.slice(sep + 3)
    const end = rest.search(/[/?#]/)
    authority = s.slice(0, sep + 3 + (end < 0 ? rest.length : end))
  }
  if (hasVar(authority)) return 'probeHub.errors.stepUrlVariableHost'
  if (!isHttpUrl(s) || authority.length === sep + 3) return 'probeHub.errors.stepUrlInvalid'
  if (authority.slice(sep + 3).includes('@')) return 'probeHub.errors.stepUrlCredentials'
  return null
}

function storedHeader(headers: Record<string, string> | undefined, name: string): string {
  if (!headers) return ''
  if (name in headers) return headers[name]
  const lower = name.toLowerCase()
  return Object.entries(headers).find(([k]) => k.toLowerCase() === lower)?.[1] ?? ''
}

// maskErrors applies the hub's unmask rule (D10) before sending: a value
// that is exactly the mask keeps the stored value only while the same step
// still has a stored value and the same method and URL; anything else that
// holds the mask is refused.
function maskErrors(steps: StepForm[], original: Probe | null): Set<string> {
  const out = new Set<string>()
  const stored = original?.kind === 'multistep' ? (original.params.steps ?? []) : []
  steps.forEach((s, i) => {
    const prev = stored[i]
    const same = prev !== undefined && (prev.method ?? 'GET').toUpperCase() === s.method && prev.url.trim() === s.url.trim()
    const check = (value: string, have: string): void => {
      if (!value.includes(PROBE_MASK)) return
      if (value !== PROBE_MASK) out.add('probeHub.errors.maskPartial')
      else if (!same || have === '') out.add('probeHub.errors.maskReenter')
    }
    for (const [k, v] of Object.entries(toMap(s.headers) ?? {})) check(v, storedHeader(prev?.headers, k))
    check(sentBody(s), prev?.body ?? '')
  })
  return out
}

// validateForm returns message keys (probeHub.errors.*) for every problem.
// caps: capabilities of the chosen device, or null to skip the capability
// check (editing an existing probe; the hub reports agent_supported itself).
// original: the probe being edited, for masked multistep secrets.
export function validateForm(f: ProbeForm, caps: string[] | null, original: Probe | null = null): string[] {
  const errors: string[] = []
  const meta = kindMeta(f.kind)
  const target = f.target.trim()
  const name = f.name.trim()

  if (name === '') errors.push('probeHub.errors.nameRequired')
  else if ([...name].length > NAME_MAX) errors.push('probeHub.errors.nameTooLong')

  if (f.runner === 'agent' && f.deviceId === null) errors.push('probeHub.errors.deviceRequired')
  if (!meta.runners.includes(f.runner)) errors.push('probeHub.errors.kindNotAllowed')

  if (meta.target !== 'none') {
    if (target === '') errors.push('probeHub.errors.targetRequired')
    else if (meta.target === 'url' && !isHttpUrl(target)) errors.push('probeHub.errors.urlInvalid')
    else if (meta.target === 'hostport' && !/^\S+:\d{1,5}$/.test(target)) errors.push('probeHub.errors.hostPortInvalid')
  }

  if (f.kind === 'push') {
    if (!inRange(f.intervalSec, 10, 2_678_400)) errors.push('probeHub.errors.pushIntervalRange')
    if (!inRange(f.graceSec, 0, 604_800)) errors.push('probeHub.errors.graceRange')
  } else if (f.kind !== 'domain' && !inRange(f.intervalSec, 10, 3600)) {
    errors.push('probeHub.errors.intervalRange')
  }
  if (!inRange(f.timeoutSec, 1, 30)) errors.push('probeHub.errors.timeoutRange')

  if (f.kind === 'http' && f.expectStatus !== 0 && !inRange(f.expectStatus, 100, 599)) errors.push('probeHub.errors.statusRange')
  if ((f.kind === 'tls' || f.kind === 'domain') && !inRange(f.minDays, 0, 3650)) errors.push('probeHub.errors.minDaysRange')
  if (f.kind === 'icmp' && !inRange(f.count, 0, 10)) errors.push('probeHub.errors.countRange')

  if (f.kind === 'multistep') {
    if (f.steps.length < 1 || f.steps.length > MAX_STEPS) {
      errors.push('probeHub.errors.stepsCount')
    } else {
      const urls = new Set(f.steps.map((s) => stepUrlError(s.url)).filter((e): e is string => e !== null))
      errors.push(...urls, ...maskErrors(f.steps, original))
    }
  }

  if (f.runner === 'agent' && caps !== null && errors.length === 0) {
    const needsJson = f.kind === 'http' && f.jsonPath.trim() !== ''
    const reason = missingReason(meta.capability, caps)
    // Every phase 2 agent announces probe.http_json, so its absence means an old agent.
    if (reason === 'needsUpgrade' || (needsJson && !caps.includes(CAP.probeHttpJson))) errors.push('probeHub.errors.needsUpgrade')
    else if (reason === 'notAvailable') errors.push('probeHub.errors.notAvailable')
  }
  return errors
}

// PROBE_STATUSES: what a probe row shows, as probeHub.status.* keys.
export const PROBE_STATUSES = ['up', 'down', 'pending', 'needsUpgrade', 'notAvailable', 'disabled'] as const
export type ProbeStatus = (typeof PROBE_STATUSES)[number]

// probeCapability is the agent capability a probe needs: its kind's, or
// probe.http_json for an http probe with a JSON condition.
function probeCapability(p: Probe): string | null {
  if (p.kind === 'http' && p.params?.json_path) return CAP.probeHttpJson
  return kindMeta(p.kind).capability
}

// probeStatus: a disabled probe first; then a probe the agent does not run
// (agent_supported false); then the last result. With the device's
// capabilities (caps) the reason comes from them. Without, it is guessed
// from the kind: ICMP and containers usually lack a permission on a phase 2
// agent, every other kind needs a newer agent.
export function probeStatus(p: Probe, caps: string[] | null = null): ProbeStatus {
  if (!p.enabled) return 'disabled'
  if (!p.agent_supported) {
    const known = caps === null ? null : missingReason(probeCapability(p), caps)
    return known ?? (p.kind === 'icmp' || p.kind === 'container' ? 'notAvailable' : 'needsUpgrade')
  }
  if (p.last_ok === null) return 'pending'
  return p.last_ok ? 'up' : 'down'
}
