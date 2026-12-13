import * as Notifications from 'expo-notifications';
import { useRootNavigationState } from 'expo-router';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { AppState } from 'react-native';

import { queryClient } from '@/api/query';
import { canAck } from '@/data/alertsModel';
import { hubForInstance } from '@/navigation/links';
import { setupNotificationChannels } from '@/push/channels';
import type { Translate } from '@/push/constants';
import { createPushRefresher } from '@/push/foregroundRefresh';
import { extractPushData } from '@/push/payload';
import { notePushToken, requestPushRegistration, retryPushRotation } from '@/push/refreshThrottle';
import { handleNotificationResponse } from '@/push/response';
import { setupNotificationCategories } from '@/push/setup';
import { usePushStatus } from '@/push/store';
import { useHubs } from '@/stores/hubs';
import { useStoresHydrated } from '@/stores/hydration';
import { usePrefs } from '@/stores/prefs';
import { whenHydrated } from '@/stores/whenHydrated';
import { autoCheckForUpdate } from '@/update/check';
import { watchWidgetRefreshTask } from '@/widgets/backgroundTask';
import { refreshWidgets } from '@/widgets/refresh';
import { watchWidgets } from '@/widgets/watch';

import { createResponseGate, type TapLike } from './responses';

// Every call below is fire-and-forget: a failure only means the next trigger
// tries again, and nothing here may end as an unhandled rejection.
const ignore = () => undefined;

/**
 * A tap, once the app can navigate. The last-response record is cleared so a
 * later read cannot hand the same tap over again. handleNotificationResponse
 * waits for the stored hubs and for the app lock itself, so nothing opens
 * and no message shows while the lock covers the app.
 */
function openResponse(response: TapLike): void {
  try {
    Notifications.clearLastNotificationResponse();
  } catch {
    // Not available on this platform: the gate still drops the repeat.
  }
  handleNotificationResponse(response).catch(ignore);
}

/** The hub is gone: drop what the app kept about its push registration and widget devices. */
function forgetRemovedHub(hubId: string): void {
  // watchWidgets forgets the devices as well; this idempotent duplicate is
  // what the brief asks for and also covers a removal before it has started.
  usePrefs.getState().forgetWidgetHub(hubId);
  // Forgetting before the push status is read would be undone when it loads.
  whenHydrated(usePushStatus)
    .then(() => {
      if (!useHubs.getState().hubs.some((h) => h.id === hubId)) usePushStatus.getState().forgetHub(hubId);
    })
    .catch(ignore);
}

/**
 * Wires push, widgets and the update check into the app's lifecycle. Renders
 * nothing. Mounted by the root layout inside its hydration gate, and waits
 * for the stores itself as well: nothing starts before they are read.
 */
export function AppServices(): null {
  const hydrated = useStoresHydrated();
  const navigationReady = Boolean(useRootNavigationState()?.key);
  const { t, i18n } = useTranslation();
  const language = i18n.language;
  // Roles are kept current by useHubUserSync (plan 3); the button follows them.
  const withAck = useHubs((s) => s.hubs.some((h) => !h.signedOut && canAck(h.user.role)));
  const [gate] = useState(() => createResponseGate(openResponse));

  // The category's button and the Android channel names follow the language;
  // the button exists only while a signed-in hub lets the user acknowledge.
  useEffect(() => {
    if (!hydrated) return;
    const translate: Translate = (key, options) => (options ? t(key, options) : t(key));
    setupNotificationCategories(translate, withAck).catch(ignore);
    setupNotificationChannels(translate).catch(ignore);
  }, [hydrated, t, language, withAck]);

  // Launch. A hub added later registers through notePushSession
  // (connect/actions), with that hub only.
  useEffect(() => {
    if (!hydrated) return;
    requestPushRegistration().catch(ignore);
    // Registered only while a widget or the ongoing alert needs it (review M4).
    const stopTask = watchWidgetRefreshTask();
    refreshWidgets().catch(ignore);
    // Also removes an APK left by an earlier run.
    autoCheckForUpdate().catch(ignore);
    const stopWatching = watchWidgets();
    return () => {
      stopWatching();
      stopTask();
    };
  }, [hydrated]);

  // Back in the foreground. TanStack's focusManager (data/network) refetches
  // the screens' queries; this refreshes the widgets, and sends a new push
  // token again if it did not reach every hub (review M2; spaced out, see
  // PUSH_ROTATION_RETRY_MIN_MS).
  useEffect(() => {
    if (!hydrated) return;
    const subscription = AppState.addEventListener('change', (state) => {
      if (state !== 'active') return;
      refreshWidgets().catch(ignore);
      retryPushRotation().catch(ignore);
    });
    return () => subscription.remove();
  }, [hydrated]);

  useEffect(() => {
    if (!hydrated) return;
    const subscription = Notifications.addPushTokenListener((token) => {
      notePushToken(typeof token.data === 'string' ? token.data : JSON.stringify(token.data)).catch(ignore);
    });
    return () => subscription.remove();
  }, [hydrated]);

  // A push in the foreground: the alert lists, that alert, the overview and
  // the attention list are asked again, and the widgets redrawn, once per
  // hub per window however many pushes arrive (final review I1; see
  // createPushRefresher). The stream and the focus resync cover the rest.
  useEffect(() => {
    if (!hydrated) return;
    const refresher = createPushRefresher(queryClient, () => {
      refreshWidgets().catch(ignore);
    });
    const subscription = Notifications.addNotificationReceivedListener((notification) => {
      const data = extractPushData(notification);
      // The app's own ongoing notification: the refresh would redraw it and
      // bring it back here.
      if (data.event === 'ongoing' || data.hub === null) return;
      const hub = hubForInstance(useHubs.getState(), data.hub);
      if (!hub) return;
      refresher.note(hub.id, data.alertId);
    });
    return () => {
      subscription.remove();
      refresher.dispose();
    };
  }, [hydrated]);

  // Taps: through the listener, and the one that launched the app through
  // the last-response record. The listener comes first so no tap falls
  // between the two; the gate drops the repeat.
  useEffect(() => {
    if (!hydrated) return;
    const subscription = Notifications.addNotificationResponseReceivedListener((response) =>
      gate.receive(response, 'listener'),
    );
    let last: Notifications.NotificationResponse | null = null;
    try {
      last = Notifications.getLastNotificationResponse();
    } catch {
      // Not available on this platform.
    }
    if (last) gate.receive(last, 'last');
    return () => subscription.remove();
  }, [hydrated, gate]);

  // Taps are handed over only once the root navigation state has a key. In
  // expo-router 58 the container is seeded with its state before it renders,
  // so this is normally already true on the first render; it is a cheap guard,
  // not what carries a cold-start tap. That rests on handleNotificationResponse
  // being asynchronous (it waits for the stores and the lock) and on Expo
  // Router's routing queue (review M7; device row 28.4).
  useEffect(() => {
    gate.setReady(hydrated && navigationReady);
  }, [gate, hydrated, navigationReady]);

  useEffect(() => {
    if (!hydrated) return;
    return useHubs.subscribe((state, previous) => {
      for (const old of previous.hubs) {
        if (!state.hubs.some((h) => h.id === old.id)) forgetRemovedHub(old.id);
      }
    });
  }, [hydrated]);

  return null;
}
