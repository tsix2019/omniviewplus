import { router, useIsFocused } from 'expo-router';
import type { TFunction } from 'i18next';
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';

import type { Probe } from '@/api/types';
import { FreshnessBanner } from '@/components/FreshnessBanner';
import { useOverview } from '@/data/overview';
import { PROBE_STATE_KEYS, probeState, sortProbes } from '@/data/probeModel';
import { listedProbes, probeKindKey, probeTitle, useAllProbes } from '@/data/probes';
import { stripHidden } from '@/format/text';
import { probeHref } from '@/navigation/links';
import { Card, EmptyState, ErrorState, ListRow, Screen, SkeletonList } from '@/ui';

/** "Runs on · kind · target", for example "nas · HTTP · https://nas.lan" or "Server · Heartbeat (push)". */
function probeSubtitle(t: TFunction, probe: Probe, names: ReadonlyMap<number, string>): string {
  const owner =
    probe.device_id === null ? t('probe.hubRunner') : (names.get(probe.device_id) ?? `#${probe.device_id}`);
  const kindKey = probeKindKey(probe.kind);
  const kind = kindKey ? t(kindKey) : stripHidden(probe.kind);
  return [owner, kind, stripHidden(probe.target)].filter((part) => part !== '').join(' · ');
}

/**
 * Every probe of the hub, agent-run and hub-run, failures first. The
 * overview's "Failing probes" tile and the certificate and domain items of
 * Needs attention open it. Hub probes send no live events, so the list polls
 * while it is focused and catches up when it gets the focus back. A probe the
 * agent does not run says why, as the panel does (without the devices'
 * capabilities, the reason is guessed from the kind).
 */
export default function ProbesScreen() {
  const { t } = useTranslation();
  const focused = useIsFocused();
  // Covered by a probe's detail, the list stays mounted: it neither polls nor
  // refetches on a return to the foreground, and catches up when it is
  // focused again (review I1).
  const all = useAllProbes({ poll: focused, refetchOnWindowFocus: focused });
  // Device names for the "runs on" part; usually already cached by the overview.
  const overview = useOverview();
  const names = useMemo(
    () => new Map((overview.data?.devices ?? []).map((d) => [d.id, stripHidden(d.name)] as const)),
    [overview.data],
  );
  const probes = useMemo(() => sortProbes(listedProbes(all.data)), [all.data]);

  // Back from a probe's detail (or another tab): read the list again at once.
  const wasFocused = useRef(focused);
  const { refetch } = all;
  useEffect(() => {
    const before = wasFocused.current;
    wasFocused.current = focused;
    if (focused && !before) void refetch();
  }, [focused, refetch]);

  // Only a pull shows the refresh spinner; polls and retries do not.
  const [pulling, setPulling] = useState(false);
  const refresh = () => {
    setPulling(true);
    void Promise.all([all.refetch(), overview.refetch()]).finally(() => setPulling(false));
  };

  let body: ReactNode;
  if (all.data) {
    body =
      probes.length === 0 ? (
        <EmptyState title={t('probe.emptyTitle')} message={t('probe.emptyMessage')} />
      ) : (
        <Card>
          {probes.map((probe) => (
            <ListRow
              key={probe.id}
              testID="probe-row"
              title={probeTitle(probe)}
              subtitle={probeSubtitle(t, probe, names)}
              value={t(PROBE_STATE_KEYS[probeState(probe)])}
              onPress={() => router.push(probeHref(probe.id, probe.device_id))}
            />
          ))}
        </Card>
      );
  } else if (all.isError) {
    body = <ErrorState error={all.error} onRetry={() => void all.refetch()} />;
  } else {
    body = <SkeletonList rows={4} />;
  }

  return (
    <Screen testID="probes-screen" bottomInset={false} refreshing={pulling} onRefresh={refresh}>
      <FreshnessBanner updatedAt={all.dataUpdatedAt} isFetching={all.isFetching} isError={all.isError} />
      {body}
    </Screen>
  );
}
