import type { Alert, ProbeKind } from '@/api/types';
import i18n, { initI18n, type Language } from '@/i18n';

import { alertDetail, type Translate } from '../alertText';
import { PROBE_KIND_KEYS } from '../probeModel';

function alert(over: Partial<Alert>): Alert {
  return {
    id: 1,
    rule_id: 1,
    device_id: 2,
    device_name: 'nas',
    key: 'k',
    kind: 'metric',
    severity: 'warning',
    title: 'T',
    detail: 'hub text',
    value: 95.456,
    fired_at: 1,
    resolved_at: null,
    last_notified_at: 0,
    acked_by: '',
    acked_at: null,
    facts: null,
    ...over,
  };
}

function tFor(language: Language): Translate {
  initI18n('en');
  return i18n.getFixedT(language);
}

function render(a: Alert, language: Language): string {
  return alertDetail(a, tFor(language), language);
}

const metric = alert({
  kind: 'metric',
  value: 95.456,
  facts: { metric: 'disk.usage', label: '/data', op: '>', threshold: 90, duration_sec: 60 },
});
const offline = alert({ kind: 'offline', value: null, facts: { threshold: 90, gap_sec: 320 } });
const probe = alert({
  kind: 'probe',
  rule_id: null,
  value: null,
  facts: { probe_kind: 'http', probe_target: 'https://example.com/', failures: 3 },
});

describe('alertDetail (ported from web/src/models/alertText.ts, preflight B1)', () => {
  it('phrases a metric alert in both languages', () => {
    expect(render(metric, 'en')).toBe('disk.usage{/data} = 95.46 (threshold > 90 for 60 s)');
    expect(render(metric, 'zh-CN')).toBe('disk.usage{/data} 当前为 95.46（阈值 > 90，持续 60 秒）');
  });

  it('leaves out the label and a zero duration', () => {
    const a = alert({ value: 12, facts: { metric: 'cpu.usage', op: '<', threshold: 0.5 } });
    expect(render(a, 'en')).toBe('cpu.usage = 12 (threshold < 0.5)');
  });

  it('falls back to the hub text for a metric alert without a value', () => {
    const noValue = alert({ value: null, facts: { metric: 'cpu.usage', op: '>', threshold: 1 } });
    expect(render(noValue, 'en')).toBe('hub text');
  });

  it('phrases the alerts of the container default rules (phase 6)', () => {
    const crashed = alert({
      value: 1,
      facts: { metric: 'container.crashed', label: 'web', op: '>', threshold: 0, duration_sec: 60 },
    });
    expect(render(crashed, 'en')).toBe(
      'Container web exited abnormally (out of memory, or an exit code other than 0, 137 or 143)',
    );
    expect(render(crashed, 'zh-CN')).toBe('容器 web 异常退出（内存不足被终止，或退出码不是 0、137、143）');
    const restarts = alert({
      value: 3,
      facts: { metric: 'container.restarts_recent', label: 'web', op: '>', threshold: 2 },
    });
    expect(render(restarts, 'en')).toBe('Container web restarted 3 times in the last 10 minutes');
    expect(render(restarts, 'zh-CN')).toBe('容器 web 最近 10 分钟内重启了 3 次');
    const sick = alert({
      value: 0,
      facts: { metric: 'container.health', label: 'web', op: '<', threshold: 1, duration_sec: 60 },
    });
    expect(render(sick, 'en')).toBe('Container web fails its health check');
    expect(render(sick, 'zh-CN')).toBe('容器 web 健康检查失败');
  });

  it('uses the generic text where the container sentence does not fit', () => {
    const edited = alert({ value: 1, facts: { metric: 'container.health', label: 'web', op: '>', threshold: 0 } });
    expect(render(edited, 'en')).toBe('container.health{web} = 1 (threshold > 0)');
    const noLabel = alert({ value: 1, facts: { metric: 'container.crashed', op: '>', threshold: 0 } });
    expect(render(noLabel, 'en')).toBe('container.crashed = 1 (threshold > 0)');
  });

  it('phrases an offline alert', () => {
    expect(render(offline, 'en')).toBe('No report for 320 s (threshold 90 s)');
    expect(render(offline, 'zh-CN')).toBe('320 秒没有上报（阈值 90 秒）');
  });

  it('phrases an anomaly alert against its usual range', () => {
    const a = alert({
      kind: 'anomaly',
      value: 95.456,
      facts: { metric: 'cpu.usage', label: 'core0', sensitivity: 3, mean: 40, lo: 20.5, hi: 60, duration_sec: 120 },
    });
    expect(render(a, 'en')).toBe('cpu.usage{core0} = 95.46, outside its usual range 20.5 to 60 for 120 s');
    expect(render(a, 'zh-CN')).toBe('cpu.usage{core0} 当前为 95.46，超出常规范围 20.5 至 60，持续 120 秒');
  });

  it('falls back to the hub text for an anomaly alert without facts or range', () => {
    const none = alert({ kind: 'anomaly', facts: null });
    const partial = alert({ kind: 'anomaly', facts: { metric: 'cpu.usage', sensitivity: 3 } });
    const noValue = alert({ kind: 'anomaly', value: null, facts: { metric: 'cpu.usage', lo: 1, hi: 2 } });
    for (const a of [none, partial, noValue]) {
      expect(render(a, 'en')).toBe('hub text');
      expect(render(a, 'zh-CN')).toBe('hub text');
    }
  });

  it('phrases a probe alert with the kind name, the target and a plural count', () => {
    expect(render(probe, 'en')).toBe('HTTP https://example.com/ failed 3 times in a row');
    expect(render(probe, 'zh-CN')).toBe('HTTP https://example.com/ 连续失败 3 次');
    const once = alert({ kind: 'probe', value: null, facts: { probe_kind: 'push', failures: 1 } });
    expect(render(once, 'en')).toBe('Heartbeat (push) failed 1 time in a row');
  });

  it('adds the days left of a tls or domain probe and the loss of an icmp probe', () => {
    const tls = alert({
      kind: 'probe',
      value: 5,
      facts: { probe_kind: 'tls', probe_target: 'example.com:443', failures: 3 },
    });
    expect(render(tls, 'en')).toBe('TLS certificate example.com:443 failed 3 times in a row (days left: 5)');
    expect(render(tls, 'zh-CN')).toBe('TLS 证书 example.com:443 连续失败 3 次（剩余 5 天）');
    const icmp = alert({
      kind: 'probe',
      value: 12.5,
      facts: { probe_kind: 'icmp', probe_target: '10.0.0.1', failures: 2 },
    });
    expect(render(icmp, 'en')).toBe('Ping (ICMP) 10.0.0.1 failed 2 times in a row (packet loss: 12.5%)');
    const http = alert({ kind: 'probe', value: 120, facts: { probe_kind: 'http', probe_target: 'x', failures: 2 } });
    expect(render(http, 'en')).toBe('HTTP x failed 2 times in a row');
  });

  it('shows an unknown probe kind as it is, not as a key path', () => {
    const odd = alert({ kind: 'probe', value: null, facts: { probe_kind: 'smtp', probe_target: 'mx', failures: 2 } });
    expect(render(odd, 'en')).toBe('smtp mx failed 2 times in a row');
  });

  it('names every probe kind of the schema from the language packs', () => {
    const kinds: ProbeKind[] = [
      'http',
      'tcp',
      'process',
      'icmp',
      'dns',
      'tls',
      'container',
      'multistep',
      'domain',
      'push',
    ];
    for (const language of ['en', 'zh-CN'] as const) {
      const t = tFor(language);
      for (const kind of kinds) {
        const key = PROBE_KIND_KEYS[kind];
        expect(i18n.exists(key, { lng: language })).toBe(true);
        expect(t(key)).not.toBe(key);
      }
    }
  });

  it('falls back to the hub text without facts or for an unknown kind', () => {
    expect(render(alert({ facts: null }), 'zh-CN')).toBe('hub text');
    expect(render(alert({ kind: 'other' as Alert['kind'], facts: { threshold: 1 } }), 'zh-CN')).toBe('hub text');
  });

  it('keeps names as plain text and strips direction controls', () => {
    const a = alert({ value: 1, facts: { metric: 'm', label: '<b>x</b>\u202egnp.exe', op: '>', threshold: 0 } });
    expect(render(a, 'en')).toBe('m{<b>x</b>gnp.exe} = 1 (threshold > 0)');
    const target = '\u2066evil\u2069:1';
    const p = alert({ kind: 'probe', value: null, facts: { probe_kind: 'tcp', probe_target: target, failures: 2 } });
    expect(render(p, 'en')).toBe('TCP port evil:1 failed 2 times in a row');
  });

  it('ignores fact fields of the wrong type instead of printing them', () => {
    const odd = alert({
      value: 3,
      facts: { metric: 7, label: null, op: '>', threshold: 'x', duration_sec: 'y' } as unknown as Alert['facts'],
    });
    expect(render(odd, 'en')).toBe(' = 3 (threshold > )');
  });
});
