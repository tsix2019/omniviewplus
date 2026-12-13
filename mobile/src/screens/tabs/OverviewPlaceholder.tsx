import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { StreamState } from '@/api/stream';
import { useHubStream } from '@/api/useHubStream';
import { useActiveHub } from '@/stores/hubs';
import { Card, EmptyState, ListRow, Screen, StatusDot, type DeviceStatus } from '@/ui';

const TOPICS = ['overview'] as const;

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

/** Stand-in until phase 4 plan 3 builds the overview. Also proves SSE works on a device. */
export default function OverviewPlaceholder() {
  const { t } = useTranslation();
  const hub = useActiveHub();
  const [events, setEvents] = useState(0);
  const state = useHubStream(TOPICS, () => setEvents((n) => n + 1));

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
      </Card>
      <EmptyState
        title={t('overview.placeholderTitle', { hub: hub.name })}
        message={t('overview.placeholderMessage', { user: hub.user.username })}
      />
    </Screen>
  );
}
