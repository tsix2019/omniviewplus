import type { UseQueryResult } from '@tanstack/react-query';
import { useMemo, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { Inventory } from '@/api/types';
import { Section } from '@/components/Section';
import { parseHardware, parseNetInfo, type HardwareInfo, type NetInfo } from '@/data/hardware';
import { formatBytes } from '@/format/units';
import { AppText, Card, ErrorState, ListRow, SkeletonList } from '@/ui';

type Translate = ReturnType<typeof useTranslation>['t'];

interface Row {
  key: string;
  title: string;
  value?: string;
  subtitle?: string;
}

function join(parts: (string | null)[], separator = ' '): string {
  return parts.filter((p): p is string => p !== null && p !== '').join(separator);
}

function hardwareRows(t: Translate, hw: HardwareInfo | null, net: NetInfo | null): Row[] {
  const rows: Row[] = [];
  if (hw?.cpuModel) {
    rows.push({
      key: 'cpu',
      title: t('device.hwCpu'),
      value: hw.cpuModel,
      subtitle: hw.cores !== null ? t('device.coresThreads', { cores: hw.cores, threads: hw.threads ?? hw.cores }) : undefined,
    });
  }
  if (hw && hw.memoryTotal !== null) {
    rows.push({
      key: 'mem',
      title: t('device.hwMemory'),
      value: formatBytes(hw.memoryTotal),
      subtitle: hw.swapTotal ? t('device.swapTotal', { size: formatBytes(hw.swapTotal) }) : undefined,
    });
  }
  const system = join([hw?.platform ?? null, hw?.platformVersion ?? null]);
  if (system !== '') {
    rows.push({
      key: 'os',
      title: t('device.hwSystem'),
      value: system,
      subtitle: hw?.kernel ? t('device.kernel', { kernel: hw.kernel }) : undefined,
    });
  }
  if (hw?.virtualization) rows.push({ key: 'virt', title: t('device.hwVirtualization'), value: hw.virtualization });
  const board = join([hw?.boardVendor ?? null, hw?.boardProduct ?? null]);
  if (board !== '') {
    rows.push({
      key: 'board',
      title: t('device.hwBoard'),
      value: board,
      subtitle: hw?.biosVersion ? t('device.bios', { version: hw.biosVersion }) : undefined,
    });
  }
  (hw?.disks ?? []).forEach((disk, i) => {
    const kind = disk.rotational === null ? null : disk.rotational ? t('device.hdd') : t('device.ssd');
    rows.push({
      key: `disk-${i}`,
      title: t('device.hwDisk', { name: disk.name ?? String(i + 1) }),
      value: disk.size === null ? undefined : formatBytes(disk.size),
      subtitle: join([disk.model, kind], ' · ') || undefined,
    });
  });
  (hw?.nics ?? []).forEach((nic, i) => {
    rows.push({
      key: `nic-${i}`,
      title: t('device.hwNic', { name: nic.name ?? String(i + 1) }),
      value: nic.speedMbps ? t('device.mbps', { n: nic.speedMbps }) : undefined,
      subtitle: nic.addrs.length > 0 ? nic.addrs.join(', ') : undefined,
    });
  });
  if (net && net.privateIps.length > 0) rows.push({ key: 'private', title: t('device.privateIps'), value: net.privateIps.join(', ') });
  if (net?.publicIp) rows.push({ key: 'public', title: t('device.publicIp'), value: net.publicIp });
  return rows;
}

/**
 * The agent's hardware and network inventory. It is never written to the disk
 * cache (C3), so offline before the first fetch it shows its loading or error state.
 */
export function HardwareSection({ query }: { query: UseQueryResult<Inventory, Error> }) {
  const { t } = useTranslation();
  const rows = useMemo(
    () => hardwareRows(t, parseHardware(query.data?.hardware), parseNetInfo(query.data?.netinfo)),
    [query.data, t],
  );
  let body: ReactNode;
  if (query.data) {
    body =
      rows.length === 0 ? (
        <AppText variant="footnote" tone="secondary">
          {t('device.noHardware')}
        </AppText>
      ) : (
        <Card padded={false}>
          {rows.map((row) => (
            <ListRow key={row.key} title={row.title} value={row.value} subtitle={row.subtitle} />
          ))}
        </Card>
      );
  } else if (query.isError) {
    body = <ErrorState error={query.error} onRetry={() => void query.refetch()} />;
  } else {
    body = <SkeletonList rows={3} />;
  }
  return <Section title={t('device.hardware')}>{body}</Section>;
}
