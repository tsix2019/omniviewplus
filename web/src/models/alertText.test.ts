import { describe, expect, it, vi } from 'vitest'
import type { Alert } from '@/api/types'
import { createAppI18n } from '@/i18n'
import { alertDetail } from './alertText'

function alert(over: Partial<Alert>): Alert {
  return {
    id: 1, rule_id: 1, device_id: 2, device_name: 'nas', key: 'k', kind: 'metric', severity: 'warning', title: 'T', detail: 'hub text',
    value: 95.456, fired_at: 1, resolved_at: null, last_notified_at: 0, acked_by: '', acked_at: null, facts: null, ...over,
  }
}

function render(a: Alert, locale: 'en' | 'zh-CN'): string {
  const i18n = createAppI18n(locale)
  return alertDetail(a, i18n.global.t, locale)
}

const metric = alert({ kind: 'metric', value: 95.456, facts: { metric: 'disk.usage', label: '/data', op: '>', threshold: 90, duration_sec: 60 } })
const offline = alert({ kind: 'offline', value: null, facts: { threshold: 90, gap_sec: 320 } })
const probe = alert({ kind: 'probe', rule_id: null, value: null, facts: { probe_kind: 'http', probe_target: 'https://example.com/', failures: 3 } })

describe('alertDetail', () => {
  it('phrases a metric alert', () => {
    expect(render(metric, 'en')).toBe('disk.usage{/data} = 95.46 (threshold > 90 for 60s)')
    expect(render(metric, 'zh-CN')).toBe('disk.usage{/data} 当前为 95.46（阈值 > 90，持续 60 秒）')
  })

  it('leaves out the label and a zero duration', () => {
    const a = alert({ value: 12, facts: { metric: 'cpu.usage', op: '<', threshold: 0.5 } })
    expect(render(a, 'en')).toBe('cpu.usage = 12 (threshold < 0.5)')
    expect(render(a, 'zh-CN')).toBe('cpu.usage 当前为 12（阈值 < 0.5）')
  })

  it('phrases the alerts of the container default rules (phase 6)', () => {
    const crashed = alert({ value: 1, facts: { metric: 'container.crashed', label: 'web', op: '>', threshold: 0, duration_sec: 60 } })
    expect(render(crashed, 'en')).toBe('Container web exited abnormally (out of memory, or an exit code other than 0, 137 or 143)')
    expect(render(crashed, 'zh-CN')).toBe('容器 web 异常退出（内存不足被终止，或退出码不是 0、137、143）')
    const restarts = alert({ value: 3, facts: { metric: 'container.restarts_recent', label: 'web', op: '>', threshold: 2 } })
    expect(render(restarts, 'en')).toBe('Container web restarted 3 times in the last 10 minutes')
    expect(render(restarts, 'zh-CN')).toBe('容器 web 最近 10 分钟内重启了 3 次')
    const sick = alert({ value: 0, facts: { metric: 'container.health', label: 'web', op: '<', threshold: 1, duration_sec: 60 } })
    expect(render(sick, 'en')).toBe('Container web fails its health check')
    expect(render(sick, 'zh-CN')).toBe('容器 web 健康检查失败')
  })

  it('uses the generic text where the container sentence does not fit', () => {
    const edited = alert({ value: 1, facts: { metric: 'container.health', label: 'web', op: '>', threshold: 0 } })
    expect(render(edited, 'en')).toBe('container.health{web} = 1 (threshold > 0)')
    const noLabel = alert({ value: 1, facts: { metric: 'container.crashed', op: '>', threshold: 0 } })
    expect(render(noLabel, 'en')).toBe('container.crashed = 1 (threshold > 0)')
  })

  it('phrases an offline alert', () => {
    expect(render(offline, 'en')).toBe('No report for 320s (threshold 90s)')
    expect(render(offline, 'zh-CN')).toBe('320 秒没有上报（阈值 90 秒）')
  })

  it('phrases a probe alert with the kind name and target', () => {
    expect(render(probe, 'en')).toBe('HTTP https://example.com/ failed 3 times in a row')
    expect(render(probe, 'zh-CN')).toBe('HTTP https://example.com/ 连续失败 3 次')
  })

  it('adds the days left of a tls probe and the loss of an icmp probe', () => {
    const tls = alert({ kind: 'probe', value: 5, facts: { probe_kind: 'tls', probe_target: 'example.com:443', failures: 3 } })
    expect(render(tls, 'en')).toBe('TLS certificate example.com:443 failed 3 times in a row (days left: 5)')
    expect(render(tls, 'zh-CN')).toBe('TLS 证书 example.com:443 连续失败 3 次（剩余 5 天）')
    const icmp = alert({ kind: 'probe', value: 12.5, facts: { probe_kind: 'icmp', probe_target: '10.0.0.1', failures: 2 } })
    expect(render(icmp, 'en')).toBe('Ping (ICMP) 10.0.0.1 failed 2 times in a row (packet loss: 12.5%)')
    expect(render(icmp, 'zh-CN')).toBe('Ping（ICMP） 10.0.0.1 连续失败 2 次（丢包 12.5%）')
  })

  it('names a probe without a target by its kind only', () => {
    const push = alert({ kind: 'probe', value: null, facts: { probe_kind: 'push', failures: 1 } })
    expect(render(push, 'en')).toBe('Heartbeat (push) failed 1 times in a row')
  })

  it('shows an unknown probe kind as it is, not as a key path', () => {
    const odd = alert({ kind: 'probe', value: null, facts: { probe_kind: 'smtp', probe_target: 'mx', failures: 2 } })
    expect(render(odd, 'en')).toBe('smtp mx failed 2 times in a row')
  })

  it('phrases an anomaly alert with its usual range', () => {
    const a = alert({
      kind: 'anomaly', value: 91.237,
      facts: { metric: 'cpu.usage', label: '', op: '>', duration_sec: 900, sensitivity: 3, mean: 20.5, lo: 8.5, hi: 32.5 },
    })
    expect(render(a, 'en')).toBe('cpu.usage = 91.24, outside its usual range 8.5 to 32.5 for 900s (baseline mean 20.5, sensitivity 3)')
    expect(render(a, 'zh-CN')).toBe('cpu.usage 当前为 91.24，超出平时范围 8.5 至 32.5，持续 900 秒（基线均值 20.5，灵敏度 3）')
    // A label is shown like a metric alert's; lo may be negative and 0 is a value.
    const both = alert({
      kind: 'anomaly', value: 0,
      facts: { metric: 'net.rx_bps', label: 'eth0\u202e', op: '>', direction_both: true, sensitivity: 2.5, mean: 1000, lo: -250, hi: 2250 },
    })
    expect(render(both, 'en')).toBe('net.rx_bps{eth0} = 0, outside its usual range -250 to 2,250 (baseline mean 1,000, sensitivity 2.5)')
  })

  it('shows the hub text for an anomaly alert without its numbers', () => {
    const facts = { metric: 'cpu.usage', op: '>' as const, sensitivity: 3, mean: 20, lo: 8, hi: 32 }
    expect(render(alert({ kind: 'anomaly', value: null, facts }), 'zh-CN')).toBe('hub text')
    expect(render(alert({ kind: 'anomaly', value: 50, facts: { ...facts, hi: undefined } }), 'zh-CN')).toBe('hub text')
    expect(render(alert({ kind: 'anomaly', value: 50, facts: { ...facts, sensitivity: undefined } }), 'zh-CN')).toBe('hub text')
  })

  it('falls back to the hub text without facts or for an unknown kind', () => {
    expect(render(alert({ facts: null }), 'zh-CN')).toBe('hub text')
    expect(render(alert({ kind: 'other' as Alert['kind'], facts: { threshold: 1 } }), 'zh-CN')).toBe('hub text')
  })

  it('keeps names as plain text and strips direction controls', () => {
    const a = alert({ value: 1, facts: { metric: 'm', label: '<b>x</b>\u202egnp.exe', op: '>', threshold: 0 } })
    expect(render(a, 'en')).toBe('m{<b>x</b>gnp.exe} = 1 (threshold > 0)')
  })

  it('builds one number format per locale', () => {
    const spy = vi.spyOn(Intl, 'NumberFormat')
    try {
      const t = createAppI18n('en').global.t
      // fr is not used by the other tests, so its format is not cached yet.
      expect(alertDetail(offline, t, 'fr')).toBe('No report for 320s (threshold 90s)')
      expect(alertDetail(metric, t, 'fr')).toBe('disk.usage{/data} = 95,46 (threshold > 90 for 60s)')
      expect(spy.mock.calls.filter(([loc]) => loc === 'fr')).toHaveLength(1)
    } finally {
      spy.mockRestore()
    }
  })
})
