import { router } from 'expo-router';

import { buildUrl } from '@/api/client';
import { useHubs, type HubRecord, type HubsState } from '@/stores/hubs';

/** Screens added by phase 4 plan 3 (and /settings/about, created by plan 4). */
export const screenRoutes = {
  probes: '/overview/probes',
  hubs: '/settings/hubs',
  notifications: '/settings/notifications',
  statusPages: '/settings/status-pages',
  about: '/settings/about',
  /** Widget settings (plan 4 Task 11), opened from the notification settings. */
  widgets: '/settings/widgets',
} as const;

export function deviceHref(id: number): string {
  return `/device/${id}`;
}

export function alertHref(id: number): string {
  return `/alert/${id}`;
}

/**
 * The alert screen asking the user to acknowledge (P4-s): what a
 * notification's "Review & acknowledge" opens. Nothing is posted until the
 * user confirms there, against the hub's own copy of the alert.
 */
export function alertReviewHref(id: number): string {
  return `/alert/${id}?review=ack`;
}

/** The device id lets the probe screen load the probe from its device and follow it live. */
export function probeHref(id: number, deviceId?: number | null): string {
  return deviceId ? `/probe/${id}?device=${deviceId}` : `/probe/${id}`;
}

export { parseIdParam } from './ids';

export function panelDeviceUrl(baseUrl: string, id: number): string {
  return buildUrl(baseUrl, `/devices/${id}`);
}

export function statusPageUrl(baseUrl: string, slug: string): string {
  return buildUrl(baseUrl, `/status/${encodeURIComponent(slug)}`);
}

/** The signed-in hub whose instance id a push payload carries as data.hub. */
export function hubForInstance(state: Pick<HubsState, 'hubs'>, instanceId: string): HubRecord | null {
  return state.hubs.find((h) => h.instanceId === instanceId && !h.signedOut) ?? null;
}

function openFromPush(instanceId: string, href: string): boolean {
  const hub = hubForInstance(useHubs.getState(), instanceId);
  if (!hub) return false;
  useHubs.getState().setActiveHub(hub.id);
  router.push(href);
  return true;
}

/** For phase 4 plan 4: a tapped notification opens its alert on the right hub. */
export function openAlertFromPush(instanceId: string, alertId: number): boolean {
  return openFromPush(instanceId, alertHref(alertId));
}

export function openDeviceFromPush(instanceId: string, deviceId: number): boolean {
  return openFromPush(instanceId, deviceHref(deviceId));
}

/** A notification's "Review & acknowledge" (P4-s): the alert on the right hub, asking before acknowledging. */
export function openAlertReviewFromPush(instanceId: string, alertId: number): boolean {
  return openFromPush(instanceId, alertReviewHref(alertId));
}
