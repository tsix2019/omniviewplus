import type { Probe } from '@/api/types';

import {
  latencySeries,
  PROBE_KIND_KEYS,
  probeKindName,
  probeState,
  probeSubtitle,
  sortProbes,
  uptimePercent,
} from '../probeModel';

function probe(id: number, patch: Partial<Probe>): Probe {
  return {
    id,
    device_id: 1,
    runner: 'agent',
    name: `p${id}`,
    kind: 'http',
    target: 'https://example.com',
    interval_sec: 60,
    timeout_sec: 10,
    expect: '',
    expect_status: 0,
    severity: 'warning',
    enabled: true,
    params: {},
    last_ok: true,
    last_checked_at: 1,
    last_value: null,
    agent_supported: true,
    created_at: 1,
    ...patch,
  };
}

// Stands in for i18next's t: the key comes back in brackets.
const t = (key: string) => `[${key}]`;

describe('probe state', () => {
  it('derives the state from the last result', () => {
    expect(probeState(probe(1, { last_ok: true }))).toBe('ok');
    expect(probeState(probe(1, { last_ok: false }))).toBe('failing');
    expect(probeState(probe(1, { last_ok: null }))).toBe('unknown');
    expect(probeState(probe(1, { enabled: false, last_ok: false }))).toBe('disabled');
  });

  it('lists failures first', () => {
    const list = [
      probe(1, { name: 'b', last_ok: true }),
      probe(2, { name: 'z', enabled: false }),
      probe(3, { name: 'c', last_ok: false }),
      probe(4, { name: 'a', last_ok: null }),
      probe(5, { name: 'a', last_ok: true }),
    ];
    expect(sortProbes(list).map((p) => p.id)).toEqual([3, 4, 5, 1, 2]);
  });

  // Preflight A12: the kind is named in the reader's language.
  it('describes kind and target', () => {
    expect(probeSubtitle(probe(1, {}), t)).toBe('[probe.kindHttp] · https://example.com');
    expect(probeSubtitle(probe(1, { kind: 'push', target: '' }), t)).toBe('[probe.kindPush]');
  });

  it('names every kind of the API and passes an unknown one through', () => {
    expect(Object.keys(PROBE_KIND_KEYS).sort()).toEqual(
      ['container', 'dns', 'domain', 'http', 'icmp', 'multistep', 'process', 'push', 'tcp', 'tls'],
    );
    expect(probeKindName('icmp', t)).toBe('[probe.kindIcmp]');
    expect(probeKindName('gopher', t)).toBe('gopher');
    expect(probeKindName('toString', t)).toBe('toString');
  });
});

// web/src/models/probeWizard.ts probeStatus: a probe its agent does not run
// says why, from the device's capabilities when known, otherwise guessed from
// the kind (ICMP and containers usually lack a permission, the rest an upgrade).
describe('probes the agent does not run', () => {
  it('guesses the reason from the kind without the device capabilities', () => {
    expect(probeState(probe(1, { agent_supported: false, last_ok: null }))).toBe('needsUpgrade');
    expect(probeState(probe(1, { agent_supported: false, kind: 'tls', last_ok: true }))).toBe('needsUpgrade');
    expect(probeState(probe(1, { agent_supported: false, kind: 'icmp' }))).toBe('notAvailable');
    expect(probeState(probe(1, { agent_supported: false, kind: 'container' }))).toBe('notAvailable');
    // Paused comes first, as on the web.
    expect(probeState(probe(1, { agent_supported: false, enabled: false }))).toBe('disabled');
  });

  it('takes the reason from the device capabilities when they are known', () => {
    // An agent that announces probe.dns is a phase 2 agent: what it lacks, it cannot do here.
    expect(probeState(probe(1, { agent_supported: false, kind: 'tls' }), ['probe.dns'])).toBe('notAvailable');
    // An agent that announces nothing is older: it needs an upgrade, even for ICMP.
    expect(probeState(probe(1, { agent_supported: false, kind: 'icmp' }), [])).toBe('needsUpgrade');
    expect(
      probeState(probe(1, { agent_supported: false, params: { json_path: 'a.b' } }), ['probe.dns', 'probe.icmp']),
    ).toBe('notAvailable');
    // A capability that is there says nothing: fall back to the kind.
    expect(probeState(probe(1, { agent_supported: false, kind: 'icmp' }), ['probe.dns', 'probe.icmp'])).toBe(
      'notAvailable',
    );
    expect(probeState(probe(1, { agent_supported: false, kind: 'process' }), ['probe.dns'])).toBe('needsUpgrade');
  });

  it('lists them after the failures and before probes without a result', () => {
    const list = [
      probe(1, { name: 'a', last_ok: null }),
      probe(2, { name: 'b', agent_supported: false, kind: 'icmp' }),
      probe(3, { name: 'c', last_ok: false }),
      probe(4, { name: 'a', agent_supported: false }),
    ];
    expect(sortProbes(list).map((p) => p.id)).toEqual([3, 4, 2, 1]);
  });

  it('reads a missing last result as no result, not as a failure', () => {
    expect(probeState({ ...probe(1, {}), last_ok: undefined as unknown as null })).toBe('unknown');
  });

  it('shows the target without hidden characters', () => {
    expect(probeSubtitle(probe(1, { target: '\u202Eevil.example\u200B' }), t)).toBe('[probe.kindHttp] · evil.example');
  });
});

describe('probe history', () => {
  const points = [
    { ts: 1, ok_count: 59, total: 60, latency_ms: 20, detail: '' },
    { ts: 2, ok_count: 0, total: 0, latency_ms: 0, detail: '' },
    { ts: 3, ok_count: 60, total: 60, latency_ms: 30, detail: '' },
  ];

  it('computes availability over all checks', () => {
    expect(uptimePercent(points)).toBeCloseTo((119 / 120) * 100);
    expect(uptimePercent([])).toBeNull();
  });

  it('draws latency only where checks ran', () => {
    expect(latencySeries(points, 'Latency')).toEqual({
      id: 'latency',
      name: 'Latency',
      points: [
        { ts: 1, value: 20 },
        { ts: 3, value: 30 },
      ],
    });
  });
});
