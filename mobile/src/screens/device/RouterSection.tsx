import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';

import type { LatestValue } from '@/api/types';
import { Section } from '@/components/Section';
import { routerInfo, splitLabel } from '@/data/router';
import { formatLatency, formatNumber, formatPercent } from '@/format/units';
import { useAgo } from '@/format/useNow';
import { AppText, Card, ListRow } from '@/ui';

/**
 * A router value this much older than the device's newest report has stopped
 * coming. The hub keeps a series' last value for ever (hub/store/batch.go), and
 * a WAN that was disabled, or a radio that was switched off, stops sending
 * (P3-q), so its row would otherwise show its last state as if it were current.
 * Measured against the newest report rather than the clock, so an offline
 * device (its header already says when it was last seen) marks nothing.
 */
export const ROUTER_STALE_MS = 5 * 60_000;

/** When the matching value was reported, if that is more than ROUTER_STALE_MS before the newest report; else null. */
export function staleSince(latest: readonly LatestValue[], match: (v: LatestValue) => boolean): number | null {
  const value = latest.find(match);
  if (!value) return null;
  let newest = -Infinity;
  for (const v of latest) if (v.ts > newest) newest = v.ts;
  return newest - value.ts > ROUTER_STALE_MS ? value.ts : null;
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
export function RouterSection({ latest }: { latest: readonly LatestValue[] }) {
  const { t } = useTranslation();
  const info = useMemo(() => routerInfo(latest), [latest]);
  const rows = useMemo(() => {
    if (!info) return [];
    const out: Row[] = [];
    for (const wan of info.wans) {
      out.push({
        key: `wan-${wan.iface}`,
        title: t('device.routerWan', { name: wan.iface }),
        value: wan.up ? t('device.routerUp') : t('device.routerDown'),
        since: staleSince(latest, (v) => v.metric === 'wan.up' && v.label === wan.iface),
      });
      for (const target of wan.targets) {
        const where = [wan.iface, target.target].filter((s) => s !== '').join(' · ');
        out.push({
          key: `lat-${wan.iface}-${target.target}`,
          title: t('device.routerLatency'),
          subtitle: where,
          value: formatLatency(target.latencyMs),
          since: staleSince(latest, byLabel('wan.latency_ms', wan.iface, target.target)),
        });
        out.push({
          key: `loss-${wan.iface}-${target.target}`,
          title: t('device.routerLoss'),
          subtitle: where,
          value: formatPercent(target.lossPct),
          since: staleSince(latest, byLabel('wan.loss_pct', wan.iface, target.target)),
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
        since: staleSince(latest, (v) => v.metric === 'conntrack.count' && v.label === ''),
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
          since: staleSince(latest, byLabel('wifi.clients', net.radio, net.ssid)),
        });
      }
    }
    return out;
  }, [info, latest, t]);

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
