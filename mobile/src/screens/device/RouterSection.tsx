import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

import type { LatestValue } from '@/api/types';
import { Section } from '@/components/Section';
import { routerInfo, splitLabel } from '@/data/router';
import { formatLatency, formatNumber, formatPercent } from '@/format/units';
import { useAgo } from '@/format/useNow';
import { AppText, Card, ListRow } from '@/ui';

/**
 * A router value this much older than the device's last report has stopped
 * coming. The hub keeps a series' last value for ever (hub/store/batch.go), and
 * a WAN that was disabled, or a radio that was switched off, stops sending
 * (P3-q), so its row would otherwise show its last state as if it were current.
 * Measured against the device's last_seen, which only the agent's reports move
 * (not against the clock, nor the newest value: the hub writes traffic.* values
 * every minute even while the router is away, review M1), so an offline device,
 * whose header already says when it was last seen, marks nothing.
 */
export const ROUTER_STALE_MS = 5 * 60_000;

/** When the matching value was reported, if that is more than ROUTER_STALE_MS before `lastReport`; else null. */
export function staleSince(
  latest: readonly LatestValue[],
  match: (v: LatestValue) => boolean,
  lastReport: number,
): number | null {
  const value = latest.find(match);
  if (!value) return null;
  return lastReport - value.ts > ROUTER_STALE_MS ? value.ts : null;
}

function byLabel(metric: string, first: string, rest: string) {
  return (v: LatestValue) => {
    if (v.metric !== metric) return false;
    const [a, b] = splitLabel(v.label);
    return a === first && b === rest;
  };
}

interface Row {
  key: string;
  title: string;
  subtitle?: string;
  value: string;
  since: number | null;
}

function RouterRow({ row }: { row: Row }) {
  const { t } = useTranslation();
  const ago = useAgo(row.since);
  const hint = row.since === null ? null : t('device.routerLastReported', { ago });
  const subtitle = [row.subtitle, hint].filter((s): s is string => !!s).join(' · ');
  return <ListRow title={row.title} subtitle={subtitle || undefined} value={row.value} />;
}

/**
 * The read-only Router section (P4-g): WAN up, latency and loss per ping target,
 * tracked connections and Wi-Fi clients. Shown only when the device reports
 * router metrics; the traffic ledger stays in the web panel ("Open in the web panel").
 */
export function RouterSection({ latest, lastSeen }: { latest: readonly LatestValue[]; lastSeen: number }) {
  const { t } = useTranslation();
  const info = useMemo(() => routerInfo(latest), [latest]);
  const rows = useMemo(() => {
    if (!info) return [];
    const out: Row[] = [];
    const stale = (match: (v: LatestValue) => boolean) => staleSince(latest, match, lastSeen);
    for (const wan of info.wans) {
      out.push({
        key: `wan-${wan.iface}`,
        title: t('device.routerWan', { name: wan.iface }),
        // Up on the link but taken out of the balancing by mwan3, as the panel's pill says (review M2).
        subtitle: wan.mwan3Online === false ? t('device.routerMwan3Offline') : undefined,
        value: wan.up ? t('device.routerUp') : t('device.routerDown'),
        since: stale((v) => v.metric === 'wan.up' && v.label === wan.iface),
      });
      for (const target of wan.targets) {
        const where = [wan.iface, target.target].filter((s) => s !== '').join(' · ');
        out.push({
          key: `lat-${wan.iface}-${target.target}`,
          title: t('device.routerLatency'),
          subtitle: where,
          value: formatLatency(target.latencyMs),
          since: stale(byLabel('wan.latency_ms', wan.iface, target.target)),
        });
        out.push({
          key: `loss-${wan.iface}-${target.target}`,
          title: t('device.routerLoss'),
          subtitle: where,
          value: formatPercent(target.lossPct),
          since: stale(byLabel('wan.loss_pct', wan.iface, target.target)),
        });
      }
    }
    if (info.connections) {
      const { count, max } = info.connections;
      out.push({
        key: 'conntrack',
        title: t('device.routerConnections'),
        value:
          max !== null && max > 0
            ? t('device.usedOfTotal', { used: formatNumber(count), total: formatNumber(max) })
            : formatNumber(count),
        since: stale((v) => v.metric === 'conntrack.count' && v.label === ''),
      });
    }
    if (info.wifiClients !== null) {
      out.push({ key: 'wifi', title: t('device.routerWifiClients'), value: formatNumber(info.wifiClients), since: null });
      for (const net of info.wifi) {
        out.push({
          key: `wifi-${net.radio}-${net.ssid}`,
          title: net.ssid || net.radio,
          subtitle: net.ssid ? net.radio : undefined,
          value: formatNumber(net.clients),
          since: stale(byLabel('wifi.clients', net.radio, net.ssid)),
        });
      }
    }
    if (info.dhcpLeases !== null) {
      out.push({
        key: 'dhcp',
        title: t('device.routerDhcpLeases'),
        value: formatNumber(info.dhcpLeases),
        since: stale((v) => v.metric === 'dhcp.leases' && v.label === ''),
      });
    }
    return out;
  }, [info, latest, lastSeen, t]);

  if (!info) return null;
  return (
    <Section title={t('device.router')}>
      {info.wans.length === 0 ? (
        <AppText variant="footnote" tone="secondary">
          {t('device.routerNoWan')}
        </AppText>
      ) : null}
      {rows.length > 0 ? (
        <Card padded={false}>
          {rows.map((row) => (
            <RouterRow key={row.key} row={row} />
          ))}
        </Card>
      ) : null}
    </Section>
  );
}
