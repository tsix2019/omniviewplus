import { router, type Href } from 'expo-router';
import { Alert as NativeAlert } from 'react-native';

import i18n from '@/i18n';
import { hubForInstance, openAlertFromPush, openAlertReviewFromPush } from '@/navigation/links';
import { routes } from '@/navigation/routes';
import { whenUnobscured } from '@/security/lockState';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { whenHydrated } from '@/stores/whenHydrated';

import { ACTION_ACK, type Translate } from './constants';
import { extractPushData, type PushLike } from './payload';

// Nothing in this module logs, and it makes no request: a push token never
// comes near it, and the payload is only parsed for routing.

/** Deep link used by Live Activities; handled by app/open-alert.tsx. */
export function openAlertUrl(instanceId: string, alertId: number): string {
  return `ovp://open-alert?hub=${encodeURIComponent(instanceId)}&alert=${alertId}`;
}

export interface ResponseLike {
  actionIdentifier: string;
  notification: PushLike;
}

export interface ResponseDeps {
  /** Resolves once the stored hubs are read: a cold start may begin with a notification response. */
  ready(): Promise<void>;
  /** Resolves once the app lock no longer covers the app (P4-h, P4-o). */
  unobscured(): Promise<void>;
  /** The signed-in hub with this instance id (push data.hub). */
  findHub(instanceId: string): HubRecord | null;
  /** A hub with this instance id is in the app, but the user is signed out of it. */
  hubSignedOut(instanceId: string): boolean;
  /** Plan 3's openAlertFromPush: activates the hub and opens /alert/<id>; false when the hub is gone. */
  openAlert(instanceId: string, alertId: number): boolean;
  /** The same, asking on the alert screen before acknowledging (P4-s); false when the hub is gone. */
  openAlertReview(instanceId: string, alertId: number): boolean;
  /** For pushes without an alert id (test, security). */
  openAlertList(hub: HubRecord): void;
  /** A short plain-text message; never the alert's title or body. */
  report(message: string): void;
  t: Translate;
}

export const defaultResponseDeps: ResponseDeps = {
  ready: () => whenHydrated(useHubs),
  unobscured: whenUnobscured,
  findHub: (instanceId) => hubForInstance(useHubs.getState(), instanceId),
  hubSignedOut: (instanceId) => useHubs.getState().hubs.some((h) => h.instanceId === instanceId && h.signedOut),
  openAlert: (instanceId, alertId) => openAlertFromPush(instanceId, alertId),
  openAlertReview: (instanceId, alertId) => openAlertReviewFromPush(instanceId, alertId),
  openAlertList: (hub) => {
    useHubs.getState().setActiveHub(hub.id);
    router.push(routes.alerts as Href);
  },
  report: (message) => NativeAlert.alert(i18n.t('common.appName'), message),
  t: (key, options) => (options ? i18n.t(key, options) : i18n.t(key)),
};

// Each response takes a ticket; only the newest one still waiting for the
// unlock navigates, so taps queued behind the lock do not stack screens.
let latestTicket = 0;

function missingMessage(deps: ResponseDeps, instanceId: string): string {
  return deps.t(deps.hubSignedOut(instanceId) ? 'push.hubSignedOut' : 'push.hubMissing');
}

/**
 * A tap on a notification, or its "Review & acknowledge" button.
 *
 * - The payload is parsed defensively (extractPushData); without a valid hub
 *   id there is nothing to route and nothing happens.
 * - Nothing is acknowledged from here (P4-s, tightening E4). The relay is not
 *   authenticated (P4-d): whoever holds this phone's push token can send a
 *   push naming any hub in the app and any alert id, with text of their
 *   choosing. Acknowledging from the push would act on a real alert of that
 *   hub while the user only saw the forged text. So the button opens the
 *   alert screen with review=ack: it loads the hub's own copy of the alert
 *   (GET /api/v1/alerts/{id}, P4-f), shows its localized text, says whether
 *   it is already acknowledged or resolved or the user may not acknowledge,
 *   and posts the acknowledgement only when the user confirms there.
 * - Everything waits until the lock no longer covers the app: a tap while
 *   locked opens its target after unlock, and only the newest one does.
 * - A hub that is not in the app, or that the user is signed out of, only
 *   gets a message saying so.
 */
export async function handleNotificationResponse(
  response: ResponseLike,
  deps: ResponseDeps = defaultResponseDeps,
): Promise<void> {
  const data = extractPushData(response.notification);
  const instanceId = data.hub;
  if (instanceId === null) return;
  const ticket = ++latestTicket;
  await deps.ready();
  await deps.unobscured();
  if (ticket !== latestTicket) return;

  const hub = deps.findHub(instanceId);
  if (!hub) {
    deps.report(missingMessage(deps, instanceId));
    return;
  }
  if (data.alertId === null) {
    deps.openAlertList(hub);
    return;
  }
  const opened =
    response.actionIdentifier === ACTION_ACK
      ? deps.openAlertReview(instanceId, data.alertId)
      : deps.openAlert(instanceId, data.alertId);
  if (!opened) deps.report(missingMessage(deps, instanceId));
}
