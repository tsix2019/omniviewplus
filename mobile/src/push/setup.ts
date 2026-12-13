import { setNotificationCategoryAsync, setNotificationHandler } from 'expo-notifications';

import { ACTION_ACK, CATEGORY_ALERT_FIRED, type Translate } from './constants';
import { extractPushData, type PushData } from './payload';

export function notificationBehavior(data: PushData): {
  shouldShowBanner: boolean;
  shouldShowList: boolean;
  shouldPlaySound: boolean;
  shouldSetBadge: boolean;
} {
  return {
    shouldShowBanner: true,
    shouldShowList: true,
    shouldPlaySound: data.severity !== 'info',
    shouldSetBadge: false,
  };
}

/**
 * Pushes that arrive while the app is in the foreground are shown like any
 * other (the system draws title and body as plain text, P4-d). Called once at
 * module scope (Task 10, src/services/register.ts).
 */
export function installNotificationHandler(): void {
  setNotificationHandler({
    handleNotification: async (notification) => notificationBehavior(extractPushData(notification)),
  });
}

/**
 * The relay sets aps.category = OVP_ALERT_FIRED on fired alerts; iOS then
 * shows the "Acknowledge" button. withAck: at least one signed-in hub gives
 * this user a role that may acknowledge (canAck); otherwise no button.
 * handleNotificationResponse checks the role of the push's own hub again.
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
