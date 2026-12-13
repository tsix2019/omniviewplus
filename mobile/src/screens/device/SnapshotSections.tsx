import { memo, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import { isApiError } from '@/api/errors';
import type {
  ContainersSnapshot,
  PoolsSnapshot,
  ServicesSnapshot,
  SmartSnapshot,
  SnapshotKind,
  SnapshotResponse,
} from '@/api/types';
import { Section } from '@/components/Section';
import { useSnapshot } from '@/data/device';
import { snapshotKinds } from '@/data/deviceModel';
import { formatBytes } from '@/format/units';
import { AppText, Card, ErrorState, ListRow, SkeletonList } from '@/ui';

const TITLES = {
  containers: 'device.containers',
  smart: 'device.smart',
  pools: 'device.pools',
  services: 'device.services',
} as const satisfies Record<SnapshotKind, string>;

const POOL_HEALTH = {
  ok: 'device.poolOk',
  degraded: 'device.poolDegraded',
  failed: 'device.poolFailed',
} as const;

/** The language-pack key of a pool health, or null for one this app does not know (own keys only, review M6). */
function poolHealthKey(health: string): string | null {
  return Object.prototype.hasOwnProperty.call(POOL_HEALTH, health) ? POOL_HEALTH[health as keyof typeof POOL_HEALTH] : null;
}

// The hub stores the agent's document as sent: a Go nil list arrives as null,
// and an older or newer agent may leave a field out. Read lists defensively so
// one odd snapshot cannot take the device screen down.
function list<T>(value: unknown): T[] {
  return Array.isArray(value) ? (value as T[]) : [];
}

function Containers({ data }: { data: Partial<ContainersSnapshot> }) {
  const { t } = useTranslation();
  const containers = list<ContainersSnapshot['containers'][number]>(data.containers);
  const total = typeof data.total === 'number' ? data.total : containers.length;
  const stateText = (state: string, health: string) => {
    const base =
      state === 'running' ? t('device.containerRunning') : state === 'exited' ? t('device.containerExited') : state;
    return health === 'unhealthy' ? t('device.containerUnhealthy', { state: base }) : base;
  };
  return (
    <>
      <AppText variant="caption" tone="secondary">
        {data.truncated ? t('device.containersTruncated', { count: total }) : t('device.containersTotal', { count: total })}
      </AppText>
      {containers.length > 0 ? (
        <Card padded={false}>
          {containers.map((c, i) => (
            <ListRow key={c.id || String(i)} title={c.name} subtitle={c.image} value={stateText(c.state, c.health)} />
          ))}
        </Card>
      ) : null}
    </>
  );
}

function Smart({ data }: { data: Partial<SmartSnapshot> }) {
  const { t } = useTranslation();
  return (
    <Card padded={false}>
      {list<SmartSnapshot['disks'][number]>(data.disks).map((disk, i) => (
        <ListRow
          key={disk.name || String(i)}
          title={disk.name}
          subtitle={[disk.model, formatBytes(disk.capacity)].filter((s) => typeof s === 'string' && s !== '').join(' · ')}
          value={!disk.supported ? t('device.smartUnsupported') : disk.passed ? t('device.smartPassed') : t('device.smartFailed')}
        />
      ))}
    </Card>
  );
}

function Pools({ data }: { data: Partial<PoolsSnapshot> }) {
  const { t } = useTranslation();
  return (
    <Card padded={false}>
      {list<PoolsSnapshot['pools'][number]>(data.pools).map((pool, i) => {
        const health = poolHealthKey(pool.health);
        return (
          <ListRow
            key={`${pool.type}:${pool.name}:${i}`}
            title={pool.name}
            subtitle={
              pool.total > 0
                ? `${pool.type} · ${t('device.usedOfTotal', { used: formatBytes(pool.used), total: formatBytes(pool.total) })}`
                : pool.type
            }
            value={health ? t(health) : pool.health}
          />
        );
      })}
    </Card>
  );
}

function Services({ data }: { data: Partial<ServicesSnapshot> }) {
  const { t } = useTranslation();
  const failed = list<ServicesSnapshot['failed_units'][number]>(data.failed_units);
  return (
    <Card padded={false}>
      {failed.length === 0 ? (
        <ListRow title={t('device.noFailedUnits')} />
      ) : (
        failed.map((unit, i) => (
          <ListRow key={unit.unit || String(i)} title={unit.unit} subtitle={unit.description} value={t('device.unitFailed')} />
        ))
      )}
      {data.pkg_manager ? (
        <ListRow
          title={t('device.pkgUpdates', { manager: data.pkg_manager })}
          value={typeof data.pkg_updates !== 'number' || data.pkg_updates < 0 ? t('device.unknownCount') : String(data.pkg_updates)}
        />
      ) : null}
    </Card>
  );
}

function SnapshotBody({ kind, snapshot }: { kind: SnapshotKind; snapshot: SnapshotResponse }) {
  // The section's own kind picks the shape; `data` is the agent's document for it.
  const data = (typeof snapshot.data === 'object' && snapshot.data !== null ? snapshot.data : {}) as object;
  switch (kind) {
    case 'containers':
      return <Containers data={data as Partial<ContainersSnapshot>} />;
    case 'smart':
      return <Smart data={data as Partial<SmartSnapshot>} />;
    case 'pools':
      return <Pools data={data as Partial<PoolsSnapshot>} />;
    default:
      return <Services data={data as Partial<ServicesSnapshot>} />;
  }
}

function SnapshotSection({ deviceId, kind }: { deviceId: number; kind: SnapshotKind }) {
  const { t } = useTranslation();
  const query = useSnapshot(deviceId, kind, true);
  let body: ReactNode;
  if (query.data) {
    body = <SnapshotBody kind={kind} snapshot={query.data} />;
  } else if (isApiError(query.error) && query.error.code === 'snapshot_not_found') {
    body = (
      <AppText variant="footnote" tone="secondary">
        {t('device.snapshotPending')}
      </AppText>
    );
  } else if (query.isError) {
    body = <ErrorState error={query.error} onRetry={() => void query.refetch()} />;
  } else {
    body = <SkeletonList rows={2} />;
  }
  return <Section title={t(TITLES[kind])}>{body}</Section>;
}

/**
 * Phase 2 sections, shown only for the snapshot kinds the agent announced
 * (Device.capabilities, preflight A6). Memoised: a live report keeps the
 * capabilities array, so up to 200 container rows do not render again every
 * second (review I1).
 */
export const SnapshotSections = memo(function SnapshotSections({
  deviceId,
  capabilities,
}: {
  deviceId: number;
  capabilities: readonly string[];
}) {
  return (
    <>
      {snapshotKinds(capabilities).map((kind) => (
        <SnapshotSection key={kind} deviceId={deviceId} kind={kind} />
      ))}
    </>
  );
});
