import { AndroidImportance, setNotificationChannelAsync } from 'expo-notifications';
import { Platform } from 'react-native';

import { CHANNEL_ALERTS, CHANNEL_CRITICAL, CHANNEL_ONGOING, type Translate } from './constants';

/**
 * Android notification channels. They must exist before the permission prompt
 * (Android 13+) and before the first push. Calling again only renames them,
 * which keeps the names in the current language.
 */
export async function setupNotificationChannels(t: Translate, os: string = Platform.OS): Promise<void> {
  if (os !== 'android') return;
  await setNotificationChannelAsync(CHANNEL_ALERTS, {
    name: t('push.channelAlerts'),
    importance: AndroidImportance.HIGH,
  });
  await setNotificationChannelAsync(CHANNEL_CRITICAL, {
    name: t('push.channelCritical'),
    importance: AndroidImportance.MAX,
  });
  await setNotificationChannelAsync(CHANNEL_ONGOING, {
    name: t('push.channelOngoing'),
    importance: AndroidImportance.LOW,
  });
}
