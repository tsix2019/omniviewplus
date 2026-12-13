import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Switch } from 'react-native';

import { Section } from '@/components/Section';
import { useOverview } from '@/data/overview';
import { useHubs } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Banner, Button, Card, ListRow, Screen } from '@/ui';
import { formatClock } from '@/widgets/labels';
import { refreshWidgets, widgetHub, type RefreshOutcome } from '@/widgets/refresh';

const CHECK = '✓';
const NO_DEVICES: readonly number[] = [];

/** The note after "Refresh widgets now", as a language-pack key; null says nothing. */
function refreshNoteKey(outcome: RefreshOutcome): string | null {
  if (outcome === 'ok') return 'widgets.refreshed';
  if (outcome === 'error') return 'widgets.refreshFailed';
  if (outcome === 'signedOut') return 'widgets.signedOut';
  if (outcome === 'noHub') return 'widgets.noHub';
  return null;
}

/**
 * Settings → Notifications → Home screen widgets (phase 4 plan 4 Task 11).
 * The widgets follow the hub selected in the app; this page picks the devices
 * of the devices widget (at most 4, from that hub's overview) and refreshes
 * the widgets on request. The widget watcher (watchWidgets) redraws and
 * refreshes the widgets when the choice changes.
 */
export default function WidgetSettingsScreen() {
  const { t } = useTranslation();
  const hubs = useHubs((s) => s.hubs);
  const activeHubId = useHubs((s) => s.activeHubId);
  const hub = widgetHub({ hubs, activeHubId });
  const chosen = usePrefs((s) => (hub ? (s.widgetDevices[hub.id] ?? NO_DEVICES) : NO_DEVICES));
  // The overview is the active hub's: offer its devices only when the widgets show that hub.
  const pickable = hub !== null && !hub.signedOut && hub.id === activeHubId;
  const overview = useOverview({ enabled: pickable });
  const [limitHit, setLimitHit] = useState(false);
  const [note, setNote] = useState<string | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const background = usePrefs((s) => s.widgetBackgroundRefresh);
  const { colors } = useTheme();

  const toggle = (deviceId: number) => {
    if (!hub) return;
    setLimitHit(!usePrefs.getState().toggleWidgetDevice(hub.id, deviceId));
  };

  const refresh = async () => {
    setRefreshing(true);
    try {
      // The user asked: past the throttle that spaces the automatic refreshes.
      const outcome = await refreshWidgets(undefined, { force: true });
      const key = refreshNoteKey(outcome);
      setNote(key === 'widgets.refreshed' ? t(key, { time: formatClock(Date.now()) }) : key ? t(key) : null);
    } finally {
      setRefreshing(false);
    }
  };

  const devices = pickable ? (overview.data?.devices ?? []) : [];
  const listed = new Set(devices.map((d) => d.id));
  // Chosen devices the hub no longer lists still count towards the limit: list them so they can be removed.
  const missing = pickable && overview.data ? chosen.filter((id) => !listed.has(id)) : [];

  return (
    <Screen>
      <AppText variant="body" tone="secondary">
        {hub ? t('widgets.hubNote', { name: hub.name }) : t('widgets.noHub')}
      </AppText>

      {hub?.signedOut ? <Banner tone="warning" title={t('widgets.signedOut')} /> : null}

      {pickable ? (
        <Section title={t('widgets.devicesHeader')}>
          <AppText variant="footnote" tone="secondary">
            {t('widgets.devicesHint')}
          </AppText>
          {limitHit ? <Banner tone="warning" title={t('widgets.limit')} /> : null}
          {overview.isError ? <Banner tone="danger" title={t('widgets.loadFailed')} /> : null}
          {overview.data && devices.length === 0 ? (
            <AppText variant="footnote" tone="secondary">
              {t('widgets.noDevices')}
            </AppText>
          ) : null}
          {overview.isPending && !overview.isError ? (
            <AppText variant="footnote" tone="secondary">
              {t('common.loading')}
            </AppText>
          ) : null}
          {devices.length > 0 || missing.length > 0 ? (
            <Card padded={false}>
              {devices.map((d) => {
                const selected = chosen.includes(d.id);
                return (
                  <ListRow
                    key={d.id}
                    title={d.name}
                    subtitle={selected ? t('widgets.selected') : undefined}
                    value={selected ? CHECK : undefined}
                    chevron={false}
                    onPress={() => toggle(d.id)}
                  />
                );
              })}
              {missing.map((id) => (
                <ListRow
                  key={`missing-${id}`}
                  title={t('widgets.missingDevice', { id })}
                  subtitle={t('widgets.selected')}
                  value={CHECK}
                  chevron={false}
                  onPress={() => toggle(id)}
                />
              ))}
            </Card>
          ) : null}
          <AppText variant="footnote" tone="secondary">
            {t('widgets.privacyNote')}
          </AppText>
        </Section>
      ) : null}

      <Card padded={false}>
        <ListRow
          title={t('widgets.backgroundRefresh')}
          subtitle={t('widgets.backgroundRefreshHint')}
          chevron={false}
          trailing={
            <Switch
              testID="widget-background-refresh"
              accessibilityLabel={t('widgets.backgroundRefresh')}
              value={background}
              // watchWidgetRefreshTask registers or removes the background task on this change.
              onValueChange={(value) => usePrefs.getState().setWidgetBackgroundRefresh(value)}
              trackColor={{ true: colors.tint, false: colors.surfaceMuted }}
            />
          }
        />
      </Card>

      <Button label={t('widgets.refresh')} loading={refreshing} onPress={() => void refresh()} />
      {note ? (
        <AppText variant="footnote" tone="secondary" accessibilityLiveRegion="polite">
          {note}
        </AppText>
      ) : null}
      <AppText variant="footnote" tone="secondary">
        {t('widgets.howTo')}
      </AppText>
    </Screen>
  );
}
