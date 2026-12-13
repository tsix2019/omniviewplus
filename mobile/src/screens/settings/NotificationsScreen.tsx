import * as Notifications from 'expo-notifications';
import { router } from 'expo-router';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AppState, Linking, Platform, Switch } from 'react-native';

import type { Severity } from '@/api/types';
import { Section } from '@/components/Section';
import { features } from '@/config/features';
import { SITE_PAGES, sitePage } from '@/config/links';
import { resolveLanguage } from '@/i18n';
import { screenRoutes } from '@/navigation/links';
import { detectPushEnvironment, type PushEnvironment } from '@/push/capability';
import { requestPushAvailability } from '@/push/refreshThrottle';
import { changePushPreferences, disablePush, enablePush, pushOffered, type EnableOutcome } from '@/push/register';
import { usePushStatus, type HubPushState } from '@/push/store';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { usePrefs, type PushPrivacy } from '@/stores/prefs';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Banner, Button, Card, ListRow, Screen, SegmentedControl } from '@/ui';

const ignore = () => undefined;

/**
 * What a hub said about push, as a language-pack key (and the key of the
 * failure). A hub without a relay says so whether or not it holds the token:
 * before any registration its answer at pairing already tells (p4-04 amend).
 */
export function hubPushStatus(hub: HubRecord, state: HubPushState | undefined): { key: string; reason?: string } {
  if (hub.signedOut) return { key: 'notifications.hubSignedOut' };
  if (!state) return { key: 'notifications.hubPending' };
  if (state.error) return { key: 'notifications.hubFailed', reason: state.error };
  if (!state.pushAvailable) return { key: 'notifications.hubNoRelay' };
  if (state.registered) return { key: 'notifications.hubRegistered' };
  return { key: 'notifications.hubAvailable' };
}

/** The banners an enable can end with; 'enabled' and 'cancelled' (a later choice won) show nothing. */
type Problem = 'failed' | 'unavailable' | null;

function problemOf(outcome: EnableOutcome): Problem {
  if (outcome === 'failed' || outcome === 'unsupported') return 'failed';
  if (outcome === 'unavailable') return 'unavailable';
  return null;
}

/**
 * Settings → Notifications (phase 4 plan 4 Task 11, replacing plan 3's
 * placeholder). The push switch shows only where this build can receive
 * native pushes and a signed-in hub has a push relay (decision 3, P4-c), or
 * while push is on, so it can always be turned off. The hub's own channels
 * (ntfy, Bark, Telegram) are always pointed to: without a relay they are how
 * alerts reach the phone. No push token is ever shown or held here.
 */
export default function NotificationsScreen() {
  const { t } = useTranslation();
  const { colors } = useTheme();
  const language = resolveLanguage(usePrefs((s) => s.language));
  const enabled = usePrefs((s) => s.pushEnabled);
  const minSeverity = usePrefs((s) => s.pushMinSeverity);
  const privacy = usePrefs((s) => s.pushPrivacy);
  const ongoing = usePrefs((s) => s.pushOngoing);
  const statuses = usePushStatus((s) => s.hubs);
  const hubs = useHubs((s) => s.hubs);
  const [env, setEnv] = useState<PushEnvironment | null>(null);
  const [permissionDenied, setPermissionDenied] = useState(false);
  const [problem, setProblem] = useState<Problem>(null);
  const [busy, setBusy] = useState(false);
  const busyRef = useRef(false);
  const alive = useRef(true);

  const capable = env?.capability === 'ok';

  const readPermission = useCallback(() => {
    Notifications.getPermissionsAsync().then((p) => {
      if (alive.current) setPermissionDenied(!p.granted && !p.canAskAgain);
    }, ignore);
  }, []);

  useEffect(() => {
    alive.current = true;
    void detectPushEnvironment().then((e) => {
      if (!alive.current) return;
      setEnv(e);
      // Nothing is asked of the hubs or the system where pushes cannot arrive.
      if (e.capability !== 'ok') return;
      // Once per visit, at most once a minute: every PUT is audited on the hub.
      requestPushAvailability().catch(ignore);
      readPermission();
    });
    return () => {
      alive.current = false;
    };
  }, [readPermission]);

  // The user may come back from the system settings with notifications allowed.
  useEffect(() => {
    if (!capable) return;
    const subscription = AppState.addEventListener('change', (next) => {
      if (next === 'active') readPermission();
    });
    return () => subscription.remove();
  }, [capable, readPermission]);

  const learnMore = () => void Linking.openURL(sitePage(SITE_PAGES.mobileApp, language)).catch(ignore);

  const toggle = async (value: boolean) => {
    if (busyRef.current) return;
    busyRef.current = true;
    setBusy(true);
    setProblem(null);
    try {
      if (value) {
        let outcome: EnableOutcome;
        try {
          outcome = await enablePush();
        } catch {
          outcome = 'failed';
        }
        if (!alive.current) return;
        if (outcome === 'denied') setPermissionDenied(true);
        else if (outcome === 'enabled') setPermissionDenied(false);
        setProblem(problemOf(outcome));
      } else {
        // The switch reads off at once; a failed unregistration is retried at launch.
        await disablePush().catch(ignore);
      }
    } finally {
      busyRef.current = false;
      if (alive.current) setBusy(false);
    }
  };

  const offered = pushOffered(hubs, statuses);
  const showSwitch = capable && (offered || enabled);
  const noRelay = capable && (!showSwitch || problem === 'unavailable');

  const severities: { value: Severity; label: string }[] = [
    { value: 'info', label: t('severity.info') },
    { value: 'warning', label: t('severity.warning') },
    { value: 'critical', label: t('severity.critical') },
  ];
  const privacies: { value: PushPrivacy; label: string }[] = [
    { value: 'full', label: t('notifications.privacyFull') },
    { value: 'generic', label: t('notifications.privacyGeneric') },
  ];
  const ongoingLabel = Platform.OS === 'ios' ? t('notifications.ongoingIos') : t('notifications.ongoingAndroid');
  const trackColor = { true: colors.tint, false: colors.surfaceMuted };

  return (
    <Screen testID={env ? 'notifications-ready' : undefined}>
      {env?.capability === 'noFcm' ? (
        <Banner tone="warning" title={t('notifications.noFcmTitle')} message={t('notifications.noFcm')} />
      ) : null}
      {env?.capability === 'noApns' ? (
        <Banner tone="warning" title={t('notifications.noApnsTitle')} message={t('notifications.noApns')} />
      ) : null}
      {noRelay ? (
        <Banner tone="info" title={t('notifications.noRelayTitle')} message={t('notifications.noRelay')} />
      ) : null}

      {showSwitch ? (
        <Card padded={false}>
          <ListRow
            title={t('notifications.enable')}
            subtitle={t('notifications.enableHint')}
            trailing={
              <Switch
                testID="push-enable"
                accessibilityLabel={t('notifications.enable')}
                value={enabled}
                disabled={busy}
                onValueChange={(value) => void toggle(value)}
                trackColor={trackColor}
              />
            }
          />
        </Card>
      ) : null}
      {showSwitch && permissionDenied ? (
        <Banner
          tone="danger"
          title={t('notifications.permissionDenied')}
          actionLabel={t('notifications.openSettings')}
          onAction={() => void Linking.openSettings().catch(ignore)}
        />
      ) : null}
      {problem === 'failed' ? <Banner tone="danger" title={t('notifications.enableFailed')} /> : null}

      {showSwitch && enabled ? (
        <>
          <Section title={t('notifications.minSeverity')}>
            <SegmentedControl
              options={severities}
              value={minSeverity}
              onChange={(value) => void changePushPreferences({ minSeverity: value }).catch(ignore)}
              accessibilityLabel={t('notifications.minSeverity')}
            />
          </Section>
          <Section title={t('notifications.privacy')}>
            <SegmentedControl
              options={privacies}
              value={privacy}
              onChange={(value) => void changePushPreferences({ privacy: value }).catch(ignore)}
              accessibilityLabel={t('notifications.privacy')}
            />
            <AppText variant="footnote" tone="secondary">
              {privacy === 'full' ? t('notifications.privacyFullHint') : t('notifications.privacyGenericHint')}
            </AppText>
          </Section>
          {features.widgets ? (
            <Card padded={false}>
              <ListRow
                title={ongoingLabel}
                subtitle={t('notifications.ongoingHint')}
                trailing={
                  <Switch
                    testID="push-ongoing"
                    accessibilityLabel={ongoingLabel}
                    value={ongoing}
                    // The widget watcher redraws, or ends, the ongoing alert on this change.
                    onValueChange={(value) => usePrefs.getState().setPushOngoing(value)}
                    trackColor={trackColor}
                  />
                }
              />
            </Card>
          ) : null}
        </>
      ) : null}

      {capable && hubs.length > 0 ? (
        <Section title={t('notifications.hubsHeader')}>
          <Card padded={false}>
            {hubs.map((hub) => {
              const status = hubPushStatus(hub, statuses[hub.id]);
              return (
                <ListRow
                  key={hub.id}
                  title={hub.name}
                  subtitle={status.reason ? t(status.key, { reason: t(status.reason) }) : t(status.key)}
                />
              );
            })}
          </Card>
        </Section>
      ) : null}

      <Section title={t('settings.notificationsInfoTitle')}>
        <AppText variant="body" tone="secondary">
          {t('settings.notificationsInfoMessage')}
        </AppText>
        <Button variant="plain" label={t('notifications.learnMore')} onPress={learnMore} />
      </Section>

      {features.widgets ? (
        <Card padded={false}>
          <ListRow
            title={t('notifications.widgets')}
            subtitle={t('notifications.widgetsHint')}
            onPress={() => router.push(screenRoutes.widgets)}
          />
        </Card>
      ) : null}
    </Screen>
  );
}
