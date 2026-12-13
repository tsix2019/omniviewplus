import { router, type Href } from 'expo-router';
import { Alert as NativeAlert } from 'react-native';

import { apiErrorKey } from '@/api/errorKey';
import { queryClient } from '@/api/query';
import { apiForHub } from '@/api/session';
import { patchAlertCaches } from '@/data/alerts';
import { canAck } from '@/data/alertsModel';
import { ackAlert } from '@/data/fetchers';
import i18n from '@/i18n';
import { hubForInstance, openAlertFromPush } from '@/navigation/links';
import { routes } from '@/navigation/routes';
import { whenUnobscured } from '@/security/lockState';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { whenHydrated } from '@/stores/whenHydrated';

import { ACTION_ACK, type Translate } from './constants';
import { extractPushData, type PushLike } from './payload';

// Nothing in this module logs: not the payload, not the hub's answer and not
// the error (it may carry the hub's address); a token never comes near it.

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
  /** For pushes without an alert id (test, security). */
  openAlertList(hub: HubRecord): void;
  /** POST /api/v1/alerts/{id}/ack with the hub's phone token. */
  ack(hub: HubRecord, alertId: number): Promise<void>;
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
  openAlertList: (hub) => {
    useHubs.getState().setActiveHub(hub.id);
    router.push(routes.alerts as Href);
  },
  ack: async (hub, alertId) => {
    const alert = await ackAlert(apiForHub(hub), alertId);
    patchAlertCaches(queryClient, hub.id, alert);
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
 * A tap on a notification, or its "Acknowledge" button.
 *
 * - The payload is parsed defensively (extractPushData); without a valid hub
 *   id there is nothing to route and nothing happens.
 * - "Acknowledge" posts the acknowledgement at once, also while the app lock
 *   is closed (it needs no screen, E4), and only when the user's role on that
 *   hub may acknowledge (canAck; the hub still decides).
 * - Everything the user sees (the outcome, the alert, the alert list) waits
 *   until the lock no longer covers the app: a tap while locked opens its
 *   target after unlock. The messages never repeat the alert's text.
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

  let outcome: string | null = null;
  const hub = deps.findHub(instanceId);
  if (hub && response.actionIdentifier === ACTION_ACK && data.alertId !== null && canAck(hub.user.role)) {
    try {
      await deps.ack(hub, data.alertId);
      outcome = deps.t('push.ackDone');
    } catch (e) {
      outcome = deps.t('push.ackFailed', { reason: deps.t(apiErrorKey(e)) });
    }
  }

  await deps.unobscured();
  if (outcome !== null) deps.report(outcome);
  if (ticket !== latestTicket) return;

  // Read again: the hub may have been removed or signed out while locked.
  const current = deps.findHub(instanceId);
  if (!current) {
    deps.report(missingMessage(deps, instanceId));
    return;
  }
  if (data.alertId !== null) {
    if (!deps.openAlert(instanceId, data.alertId)) deps.report(missingMessage(deps, instanceId));
  } else {
    deps.openAlertList(current);
  }
}
