import { describe, expect, it } from 'vitest'
import { countBySeverity, detailKey, groupBySeverity, itemRoute, severityTone, showsHubDetail, sortItems, type AttentionItem } from './attention'

function item(part: Partial<AttentionItem>): AttentionItem {
  return { kind: 'agent_offline', severity: 'warning', device_id: 1, title: 'web-1', detail: '', value: null, link: '/devices/1', ...part }
}

describe('attention model', () => {
  it('sorts by severity, kind order and title', () => {
    const items = [
      item({ severity: 'info', kind: 'pkg_updates', title: 'a' }),
      item({ severity: 'warning', kind: 'traffic_high', title: 'b' }),
      item({ severity: 'critical', kind: 'agent_offline', title: 'z' }),
      item({ severity: 'warning', kind: 'disk_forecast', title: 'c' }),
      item({ severity: 'critical', kind: 'agent_offline', title: 'y' }),
    ]
    expect(sortItems(items).map((i) => i.title)).toEqual(['y', 'z', 'c', 'b', 'a'])
  })

  it('groups and counts by severity', () => {
    const items = [item({ severity: 'critical' }), item({ severity: 'info' }), item({ severity: 'critical' })]
    expect(groupBySeverity(items).map((g) => [g.severity, g.items.length])).toEqual([['critical', 2], ['info', 1]])
    expect(countBySeverity(items)).toEqual({ critical: 2, warning: 0, info: 1 })
  })

  it('builds localised details from kind and value', () => {
    expect(detailKey(item({ kind: 'disk_forecast', value: 9.6 }))).toEqual({ key: 'attention.detail.disk_forecast', params: { n: 9 } })
    expect(detailKey(item({ kind: 'pool_degraded', value: 2 }))).toEqual({ key: 'attention.detail.pool_faulted', params: {} })
    expect(detailKey(item({ kind: 'pool_degraded', value: 1 }))).toEqual({ key: 'attention.detail.pool_degraded', params: {} })
    expect(detailKey(item({ kind: 'traffic_high', value: 91.26 }))).toEqual({ key: 'attention.detail.traffic_high', params: { n: '91.3' } })
    expect(detailKey(item({ kind: 'agent_offline', value: 125 }))).toEqual({ key: 'attention.detail.agent_offline', params: { n: 125 } })
    expect(detailKey(item({ kind: 'firing_alert', value: null }))).toEqual({ key: 'attention.detail.firing_alert', params: {} })
    expect(detailKey(item({ kind: 'cert_expiring', value: -1 }))).toEqual({ key: 'attention.detail.expired', params: {} })
  })

  // The hub rounds the disk forecast to 0.1 day and sends probe expiry as a
  // fraction too; flooring that would print "in 0 days".
  it('says less than a day instead of zero days', () => {
    expect(detailKey(item({ kind: 'disk_forecast', value: 0.4 }))).toEqual({ key: 'attention.detail.lessThanDay', params: {} })
    expect(detailKey(item({ kind: 'cert_expiring', value: 0 }))).toEqual({ key: 'attention.detail.lessThanDay', params: {} })
    expect(detailKey(item({ kind: 'domain_expiring', value: null }))).toEqual({ key: 'attention.detail.lessThanDay', params: {} })
  })

  it('uses the singular text when the count is one', () => {
    expect(detailKey(item({ kind: 'disk_forecast', value: 1.7 }))).toEqual({ key: 'attention.detail.disk_forecastOne', params: { n: 1 } })
    expect(detailKey(item({ kind: 'cert_expiring', value: 1 }))).toEqual({ key: 'attention.detail.cert_expiringOne', params: { n: 1 } })
    expect(detailKey(item({ kind: 'domain_expiring', value: 1 }))).toEqual({ key: 'attention.detail.domain_expiringOne', params: { n: 1 } })
    expect(detailKey(item({ kind: 'agent_offline', value: 1.2 }))).toEqual({ key: 'attention.detail.agent_offlineOne', params: { n: 1 } })
    expect(detailKey(item({ kind: 'pkg_updates', value: 1 }))).toEqual({ key: 'attention.detail.pkg_updatesOne', params: { n: 1 } })
    expect(detailKey(item({ kind: 'domain_expiring', value: 2 }))).toEqual({ key: 'attention.detail.domain_expiring', params: { n: 2 } })
  })

  it('keeps the hub detail only where the localised text drops it', () => {
    expect(showsHubDetail(item({ kind: 'firing_alert', detail: 'cpu 97%' }))).toBe(true)
    expect(showsHubDetail(item({ kind: 'smart_warning', detail: 'reallocated 12' }))).toBe(true)
    expect(showsHubDetail(item({ kind: 'firing_alert', detail: '' }))).toBe(false)
    expect(showsHubDetail(item({ kind: 'agent_offline', detail: 'offline for 6 minutes' }))).toBe(false)
  })

  // Links come from the kind and the device id only, never from the hub's
  // link or any text of the item.
  it('links alerts to the alerts page, devices by the named route and hub items to their page', () => {
    expect(itemRoute(item({ device_id: 7, link: '//evil.example' }))).toEqual({ name: 'device', params: { id: 7 } })
    // Alerts are acknowledged on the alerts page, so they always link there.
    expect(itemRoute(item({ kind: 'firing_alert', device_id: 3, link: '/devices/3' }))).toEqual({ name: 'alerts' })
    expect(itemRoute(item({ kind: 'cert_expiring', device_id: null, link: 'javascript:alert(1)' }))).toEqual({ name: 'probes' })
    expect(itemRoute(item({ kind: 'domain_expiring', device_id: null }))).toEqual({ name: 'probes' })
    expect(itemRoute(item({ kind: 'firing_alert', device_id: null }))).toEqual({ name: 'alerts' })
    expect(itemRoute(item({ kind: 'agent_offline', device_id: null }))).toBeNull()
  })

  it('maps severities to tones', () => {
    expect(severityTone('critical')).toBe('crit')
    expect(severityTone('warning')).toBe('warn')
    expect(severityTone('info')).toBe('info')
  })
})
