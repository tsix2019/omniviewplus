import { setNotificationCategoryAsync, setNotificationHandler } from 'expo-notifications';

import { hubForInstance } from '@/navigation/links';
import { useHubs } from '@/stores/hubs';
import { whenHydrated } from '@/stores/whenHydrated';

import { ACTION_ACK, CATEGORY_ALERT_FIRED, type Translate } from './constants';
import { extractPushData, type PushData } from './payload';

/**
 * hubKnown: the push names no hub, or a hub signed in in this app. A push from
 * a removed or signed-out hub (one that still has this phone's token, for
 * example after a failed revoke) is not shown while the app is in the
 * foreground; in the background the system shows it anyway.
 *
 * The app's own ongoing critical-alert notification (event "ongoing",
 * Android) is redrawn on every widget refresh: it stays in the list but never
 * pops up or plays a sound (p4-04 Task 9 report, concern 4).
 */
export function notificationBehavior(
  data: PushData,
  hubKnown = true,
): {
  shouldShowBanner: boolean;
  shouldShowList: boolean;
  shouldPlaySound: boolean;
  shouldSetBadge: boolean;
} {
  if (!hubKnown) return { shouldShowBanner: false, shouldShowList: false, shouldPlaySound: false, shouldSetBadge: false };
  if (data.event === 'ongoing') {
    return { shouldShowBanner: false, shouldShowList: true, shouldPlaySound: false, shouldSetBadge: false };
  }
  return {
    shouldShowBanner: true,
    shouldShowList: true,
    shouldPlaySound: data.severity !== 'info',
    shouldSetBadge: false,
  };
}

/**
 * Pushes that arrive while the app is in the foreground are shown like any
 * other (the system draws title and body as plain text, P4-d), also while the
 * app lock covers the app: what a notification shows is set by the push
 * privacy setting, not by the app lock, and the same text is on the system
 * lock screen whenever the app is in the background. Called once at module
 * scope (Task 10, src/services/register.ts, imported by the entry index.ts).
 */
export function installNotificationHandler(): void {
  setNotificationHandler({
    handleNotification: async (notification) => {
      const data = extractPushData(notification);
      if (data.hub === null) return notificationBehavior(data);
      // A push can arrive in the first moments of a cold start: judge the hub
      // only once the stored hub list is read (resolves at once afterwards,
      // and also when the stored list could not be read).
      await whenHydrated(useHubs);
      const known = hubForInstance(useHubs.getState(), data.hub) !== null;
      return notificationBehavior(data, known);
    },
  });
}

/**
 * The relay sets aps.category = OVP_ALERT_FIRED on fired alerts; iOS then
 * shows the "Review & acknowledge" button. withAck: at least one signed-in
 * hub gives this user a role that may acknowledge (canAck); otherwise no
 * button. The button only opens the app (P4-s): the alert screen shows the
 * hub's own copy of the alert and acknowledges when the user confirms there.
 */
export async function setupNotificationCategories(t: Translate, withAck: boolean): Promise<void> {
  await setNotificationCategoryAsync(
    CATEGORY_ALERT_FIRED,
    withAck
      ? [
          {
            identifier: ACTION_ACK,
            buttonTitle: t('push.ackAction'),
            options: { opensAppToForeground: true, isAuthenticationRequired: true, isDestructive: false },
          },
        ]
      : [],
  );
}
