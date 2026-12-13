import * as Notifications from 'expo-notifications';

import { CHANNEL_ONGOING } from '@/push/constants';

import AlertWidget from './android/AlertWidget';
import DevicesWidget from './android/DevicesWidget';
import StatusWidget from './android/StatusWidget';
import { createSerial } from './serial';
import type { OngoingAlert, WidgetSet } from './types';

export const widgetSet: WidgetSet | null = { status: StatusWidget, devices: DevicesWidget, alert: AlertWidget };

export const ONGOING_NOTIFICATION_ID = 'ovp-ongoing-alert';

const serial = createSerial();

/**
 * Android stand-in for a Live Activity: one sticky local notification on the
 * low-importance "ongoing" channel. Every show() posts under the same
 * identifier, so the same alert (or the next one) replaces it in place.
 * Calls run one after another, so endAll() never misses a notification that
 * show() is still posting. Title and body are what the push privacy setting
 * allows (Task 8). The data are the routing keys a relayed push carries, so a
 * tap opens the alert through the same handler (src/push/response.ts); the
 * app's own alert key stays in memory.
 */
export const ongoingAlert: OngoingAlert | null = {
  show: (info) =>
    serial(async () => {
      await Notifications.scheduleNotificationAsync({
        identifier: ONGOING_NOTIFICATION_ID,
        content: {
          title: info.title,
          body: info.body,
          sticky: true,
          autoDismiss: false,
          data: { hub: info.hubInstanceId, alert_id: String(info.alertId), event: 'ongoing' },
        },
        trigger: { channelId: CHANNEL_ONGOING },
      });
    }),
  endAll: () =>
    serial(async () => {
      await Notifications.dismissNotificationAsync(ONGOING_NOTIFICATION_ID);
    }),
};
