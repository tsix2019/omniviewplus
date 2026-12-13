import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { StreamEvent, StreamState } from '@/api/stream';
import { useHubStream } from '@/api/useHubStream';
import { useActiveHub } from '@/stores/hubs';
import { Card, EmptyState, ListRow, Screen, StatusDot, type DeviceStatus } from '@/ui';

// alerts as well: of these two topics only alert events carry text (titles
// with rule and device names; overview events have ids and numbers), so the
// latest title shows whether non-ASCII text arrives intact.
const TOPICS = ['overview', 'alerts'] as const;

const LIVE_KEYS: Record<StreamState, string> = {
  connecting: 'overview.liveConnecting',
  open: 'overview.liveOpen',
  reconnecting: 'overview.liveReconnecting',
  closed: 'overview.liveClosed',
};

const LIVE_DOTS: Record<StreamState, DeviceStatus> = {
  connecting: 'unknown',
  open: 'online',
  reconnecting: 'unknown',
  closed: 'offline',
};

function alertTitle(event: StreamEvent): string | null {
  const { data } = event;
  if (typeof data !== 'object' || data === null) return null;
  const title = (data as { title?: unknown }).title;
  return typeof title === 'string' && title !== '' ? title : null;
}

/** Stand-in until phase 4 plan 3 builds the overview. Also proves SSE works on a device. */
export default function OverviewPlaceholder() {
  const { t } = useTranslation();
  const hub = useActiveHub();
  const [events, setEvents] = useState(0);
  const [lastAlert, setLastAlert] = useState<string | null>(null);
  const state = useHubStream(TOPICS, (event) => {
    setEvents((n) => n + 1);
    const title = alertTitle(event);
    if (title !== null) setLastAlert(title);
  });

  if (!hub) return null;

  return (
    <Screen bottomInset={false}>
      <Card>
        <ListRow
          title={t('overview.liveLabel')}
          value={t(LIVE_KEYS[state])}
          leading={<StatusDot status={LIVE_DOTS[state]} />}
        />
        <ListRow title={t('overview.liveEvents', { n: events })} />
        {lastAlert !== null ? <ListRow title={t('overview.liveLastAlert')} subtitle={lastAlert} /> : null}
      </Card>
      <EmptyState
        title={t('overview.placeholderTitle', { hub: hub.name })}
        message={t('overview.placeholderMessage', { user: hub.user.username })}
      />
    </Screen>
  );
}
