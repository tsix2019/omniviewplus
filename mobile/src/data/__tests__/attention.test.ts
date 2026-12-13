import type { AttentionItem } from '@/api/types';
import i18n, { initI18n } from '@/i18n';

import {
  ATTENTION_KINDS,
  attentionMessage,
  attentionTarget,
  groupBySeverity,
  showsHubDetail,
  sortItems,
} from '../attention';

jest.mock('expo-router', () => ({ useIsFocused: () => true }));

function item(kind: AttentionItem['kind'], patch: Partial<AttentionItem> = {}): AttentionItem {
  return { kind, severity: 'warning', device_id: 4, title: 'nas', detail: 'English detail', value: 12, link: '/devices/4', ...patch };
}

describe('attentionMessage', () => {
  it('has a message in both languages for every kind the hub sends', () => {
    initI18n('en');
    for (const kind of ATTENTION_KINDS) {
      const message = attentionMessage(item(kind, { value: kind === 'pool_degraded' ? 1 : 12 }));
      expect(message).not.toBeNull();
      expect([kind, i18n.exists(message!.key, { lng: 'en', ...message!.params })]).toEqual([kind, true]);
      expect([kind, i18n.exists(message!.key, { lng: 'zh-CN', ...message!.params })]).toEqual([kind, true]);
    }
  });

  it('floors deadline days, as the panel does', () => {
    expect(attentionMessage(item('disk_forecast', { value: 6.6 }))).toEqual({ key: 'attention.diskForecast', params: { count: 6 } });
    expect(attentionMessage(item('cert_expiring', { value: 9.9 }))).toEqual({ key: 'attention.certExpiring', params: { count: 9 } });
    expect(attentionMessage(item('domain_expiring', { value: 1.2 }))).toEqual({ key: 'attention.domainExpiring', params: { count: 1 } });
  });

  it('says expired for negative values and less than a day below one', () => {
    for (const kind of ['disk_forecast', 'cert_expiring', 'domain_expiring'] as const) {
      expect(attentionMessage(item(kind, { value: -3 }))).toEqual({ key: 'attention.expired', params: {} });
      expect(attentionMessage(item(kind, { value: 0.4 }))).toEqual({ key: 'attention.lessThanDay', params: {} });
      expect(attentionMessage(item(kind, { value: 0 }))).toEqual({ key: 'attention.lessThanDay', params: {} });
      expect(attentionMessage(item(kind, { value: null }))).toEqual({ key: 'attention.lessThanDay', params: {} });
    }
  });

  it('rounds minutes and counts, and tells degraded from faulted pools', () => {
    expect(attentionMessage(item('agent_offline', { value: 4.6 }))).toEqual({ key: 'attention.agentOffline', params: { count: 5 } });
    expect(attentionMessage(item('pkg_updates', { value: 3 }))).toEqual({ key: 'attention.pkgUpdates', params: { count: 3 } });
    expect(attentionMessage(item('pool_degraded', { value: 2 }))?.key).toBe('attention.poolFaulted');
    expect(attentionMessage(item('pool_degraded', { value: 1 }))?.key).toBe('attention.poolDegraded');
    expect(attentionMessage(item('traffic_high', { value: 87.25 }))).toEqual({ key: 'attention.trafficHigh', params: { pct: '87.3' } });
  });

  it('falls back to the hub text for a kind it does not know', () => {
    expect(attentionMessage({ kind: 'brand_new' as AttentionItem['kind'], value: 1 })).toBeNull();
  });
});

describe('edge cases', () => {
  it('treats exactly one day as singular and a missing offline value as zero', () => {
    expect(attentionMessage(item('cert_expiring', { value: 1 }))).toEqual({ key: 'attention.certExpiring', params: { count: 1 } });
    expect(attentionMessage(item('agent_offline', { value: null }))).toEqual({ key: 'attention.agentOffline', params: { count: 0 } });
    expect(attentionMessage(item('traffic_high', { value: null }))).toBeNull();
  });

  it('picks singular and plural text in both languages', async () => {
    initI18n('en');
    await i18n.changeLanguage('en');
    expect(i18n.t('attention.certExpiring', { count: 1 })).toBe('Certificate expires in 1 day');
    expect(i18n.t('attention.certExpiring', { count: 2 })).toBe('Certificate expires in 2 days');
    await i18n.changeLanguage('zh-CN');
    expect(i18n.t('attention.certExpiring', { count: 1 })).toBe('证书 1 天后到期');
    expect(i18n.t('attention.pkgUpdates', { count: 3 })).toBe('3 个软件包可更新');
    await i18n.changeLanguage('en');
  });
});

describe('attentionTarget', () => {
  it('opens the device, the alerts tab or the probe list', () => {
    expect(attentionTarget(item('smart_warning'))).toEqual({ kind: 'device', id: 4 });
    expect(attentionTarget(item('firing_alert'))).toEqual({ kind: 'alerts' });
    expect(attentionTarget(item('cert_expiring', { device_id: null }))).toEqual({ kind: 'probes' });
    expect(attentionTarget(item('domain_expiring', { device_id: null }))).toEqual({ kind: 'probes' });
    expect(attentionTarget(item('agent_outdated', { device_id: null }))).toEqual({ kind: 'none' });
  });
});

describe('ordering', () => {
  it('sorts by severity, then the panel kind order, then title', () => {
    const items = [
      item('pkg_updates', { severity: 'info', title: 'a' }),
      item('cert_expiring', { title: 'b' }),
      item('firing_alert', { title: 'z' }),
      item('firing_alert', { title: 'y' }),
      item('pool_degraded', { severity: 'critical', title: 'c' }),
      item('agent_offline', { title: 'd' }),
    ];
    expect(sortItems(items).map((i) => `${i.kind}:${i.title}`)).toEqual([
      'pool_degraded:c',
      'firing_alert:y',
      'firing_alert:z',
      'agent_offline:d',
      'cert_expiring:b',
      'pkg_updates:a',
    ]);
  });

  it('sorts unknown kinds last and shows unknown severities as info', () => {
    const odd = item('brand_new' as AttentionItem['kind'], { title: 'a' });
    const sorted = sortItems([odd, item('pkg_updates', { title: 'b' })]);
    expect(sorted.map((i) => i.kind)).toEqual(['pkg_updates', 'brand_new']);
    const groups = groupBySeverity([item('firing_alert', { severity: 'urgent' as AttentionItem['severity'] })]);
    expect(groups.map((g) => [g.severity, g.items.length])).toEqual([['info', 1]]);
  });

  it('groups by severity and drops empty groups', () => {
    const groups = groupBySeverity([item('pkg_updates', { severity: 'info' }), item('firing_alert', { severity: 'critical' })]);
    expect(groups.map((g) => [g.severity, g.items.length])).toEqual([
      ['critical', 1],
      ['info', 1],
    ]);
  });

  it('shows the hub detail next to alerts and disk health only', () => {
    expect(showsHubDetail(item('firing_alert'))).toBe(true);
    expect(showsHubDetail(item('smart_warning'))).toBe(true);
    expect(showsHubDetail(item('smart_warning', { detail: '' }))).toBe(false);
    expect(showsHubDetail(item('cert_expiring'))).toBe(false);
  });
});
