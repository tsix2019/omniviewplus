import { usePushStatus } from '@/push/store';
import type { HubRecord } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';

/**
 * True when the ongoing alert (a Live Activity on iOS, a sticky notification
 * on Android) may show for `hub`: push and the ongoing switch are on, and the
 * hub has this phone registered with a working relay.
 */
export function ongoingAllowed(hub: Pick<HubRecord, 'id'>): boolean {
  const prefs = usePrefs.getState();
  const state = usePushStatus.getState().hubs[hub.id];
  return prefs.pushEnabled && prefs.pushOngoing && state?.registered === true && state.pushAvailable;
}
