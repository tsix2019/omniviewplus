import { features } from '@/config/features';
import i18n from '@/i18n';
import { openAlertUrl } from '@/push/deepLink';
import { usePushStatus } from '@/push/store';
import { getHubTokens, useHubs, type HubRecord } from '@/stores/hubs';
import { isStoreLoaded } from '@/stores/persistSafety';
import { usePrefs } from '@/stores/prefs';
import type { HubTokens } from '@/stores/secureTokens';
import { whenHydrated } from '@/stores/whenHydrated';

import { widgetLabels, type WidgetLabels } from './labels';
import { buildWidgetProps, type WidgetPropsInput } from './props';
import { ongoingAlert, widgetSet } from './registry';
import { fetchSummary, type MobileSummary, type SummaryResult } from './summary';
import { createRefreshThrottle, type RefreshOutcome, type RefreshThrottle } from './throttle';
import type { OngoingAlert, WidgetSet } from './types';

export type { RefreshOutcome, RefreshThrottle };

/** The last summary drawn, kept in memory only, so a settings change can redraw without the network. */
export interface SnapshotMemory {
  last: { identity: string; summary: MobileSummary } | null;
}

export function createSnapshotMemory(): SnapshotMemory {
  return { last: null };
}

export interface RefreshDeps {
  widgets: WidgetSet | null;
  ongoing: OngoingAlert | null;
  hubState(): { hubs: readonly HubRecord[]; activeHubId: string | null };
  /** Devices chosen for the devices widget (usePrefs.widgetDevices). */
  deviceIds(hubId: string): readonly number[];
  tokens(hubId: string): Promise<HubTokens | null>;
  summary(baseUrl: string, widgetToken: string, deviceIds: readonly number[]): Promise<SummaryResult>;
  labels(): WidgetLabels;
  /** Live Activity / ongoing notification only where push via the relay works (spec 9). */
  ongoingAllowed(hub: HubRecord): boolean;
  /** The user hides notification details (pushPrivacy "generic"); default false. Read when drawing. */
  hideDetails?(): boolean;
  /** Resolves once the hubs, preferences and push status are loaded; awaited before anything is read (review I2). */
  ready?(): Promise<void>;
  /** Without one every call refreshes (tests); the app's default deps carry the shared throttle. */
  throttle?: RefreshThrottle | null;
  memory?: SnapshotMemory;
}

export interface RefreshOptions {
  /** Ignore the throttle (the shown hub changed). */
  force?: boolean;
}

/**
 * Every trigger (start, each return to the foreground, each push received in
 * the foreground, the background task) asks for a refresh; the hub caches the
 * summary for 10 s, and biometric prompts or a burst of pushes would
 * otherwise fetch it several times in a row.
 */
export const REFRESH_MIN_INTERVAL_MS = 30_000;

/** The widgets follow the hub selected in the app, else the first signed-in hub. */
export function widgetHub(state: { hubs: readonly HubRecord[]; activeHubId: string | null }): HubRecord | null {
  return state.hubs.find((h) => h.id === state.activeHubId) ?? state.hubs.find((h) => !h.signedOut) ?? null;
}

/** Which session's data the widgets show: another value means the old data must go. */
export function widgetHubIdentity(hub: HubRecord | null): string | null {
  return hub ? `${hub.id}|${hub.user.id}|${hub.instanceId ?? ''}|${hub.signedOut ? 'out' : 'in'}` : null;
}

/** Everything the drawing depends on besides the session and the summary. */
export function widgetViewKey(deps: RefreshDeps): string {
  const hub = widgetHub(deps.hubState());
  return JSON.stringify([
    hub?.name ?? null,
    hub ? deps.deviceIds(hub.id) : [],
    hub ? deps.ongoingAllowed(hub) : false,
    deps.hideDetails?.() ?? false,
    // The label strings (the language); JSON leaves out the functions.
    deps.labels(),
  ]);
}

const sharedThrottle = createRefreshThrottle({ minIntervalMs: REFRESH_MIN_INTERVAL_MS });
const sharedMemory = createSnapshotMemory();

export function defaultRefreshDeps(): RefreshDeps {
  return {
    widgets: features.widgets ? widgetSet : null,
    ongoing: ongoingAlert,
    hubState: () => useHubs.getState(),
    deviceIds: (hubId) => usePrefs.getState().widgetDevices[hubId] ?? [],
    tokens: (hubId) => getHubTokens(hubId),
    summary: (baseUrl, token, ids) => fetchSummary(baseUrl, token, ids),
    labels: () => widgetLabels((key, options) => (options ? i18n.t(key, options) : i18n.t(key))),
    ongoingAllowed: (hub) => {
      const prefs = usePrefs.getState();
      const state = usePushStatus.getState().hubs[hub.id];
      return prefs.pushEnabled && prefs.pushOngoing && state?.registered === true && state.pushAvailable;
    },
    // Until the user's choice is known, details count as hidden (review I2).
    hideDetails: () => !isStoreLoaded(usePrefs) || usePrefs.getState().pushPrivacy === 'generic',
    ready: async () => {
      await Promise.all([whenHydrated(useHubs), whenHydrated(usePrefs), whenHydrated(usePushStatus)]);
    },
    throttle: sharedThrottle,
    memory: sharedMemory,
  };
}

/** Draws all three widgets; the privacy setting and the labels are read now, not when a request started. */
function draw(
  deps: RefreshDeps,
  widgets: WidgetSet,
  state: WidgetPropsInput['state'],
  hub: HubRecord | null,
  summary: MobileSummary | null,
  deviceIdsChosen: boolean,
): void {
  const props = buildWidgetProps({
    state,
    hubName: hub?.name ?? '',
    summary,
    labels: deps.labels(),
    deviceIdsChosen,
    hideDetails: deps.hideDetails?.() ?? false,
  });
  widgets.status.updateSnapshot(props.status);
  widgets.devices.updateSnapshot(props.devices);
  widgets.alert.updateSnapshot(props.alert);
}

function remember(deps: RefreshDeps, last: SnapshotMemory['last']): void {
  if (deps.memory) deps.memory.last = last;
}

async function endOngoing(deps: RefreshDeps): Promise<void> {
  try {
    await deps.ongoing?.endAll();
  } catch {
    // A failed dismissal must not break the widget refresh.
  }
}

async function syncOngoing(
  deps: RefreshDeps,
  hub: HubRecord,
  summary: MobileSummary,
  stillShown: () => boolean,
): Promise<void> {
  const top = summary.top_alert;
  if (!deps.ongoing) return;
  if (!top || top.severity !== 'critical' || !hub.instanceId || !deps.ongoingAllowed(hub)) {
    await endOngoing(deps);
    return;
  }
  const labels = deps.labels();
  const hideDetails = deps.hideDetails?.() ?? false;
  // Like a "generic" push: no alert title and no hub name on the lock screen.
  const title = hideDetails ? labels.criticalFiring : top.title;
  try {
    await deps.ongoing.show({
      key: `${hub.id}:${top.id}`,
      hubInstanceId: hub.instanceId,
      alertId: top.id,
      url: openAlertUrl(hub.instanceId, top.id),
      title,
      body: hideDetails ? labels.detailsHidden : labels.ongoingBody(hub.name),
      props: {
        hubName: hideDetails ? '' : hub.name,
        title,
        severityLabel: labels.severity('critical'),
        firedAt: top.fired_at,
      },
    });
  } catch {
    // Live Activities may be switched off by the user; the widgets still count.
  }
  // The shown hub changed while the activity was starting: end it again (review M8).
  if (!stillShown()) await endOngoing(deps);
}

/** The summary's devices in the order of the current choice (a redraw after the choice changed). */
function chosenDevices(summary: MobileSummary, ids: readonly number[]): MobileSummary['devices'] {
  return ids.flatMap((id) => summary.devices.filter((d) => d.id === id));
}

async function runRefresh(deps: RefreshDeps, widgets: WidgetSet): Promise<RefreshOutcome> {
  const hub = widgetHub(deps.hubState());
  const identity = widgetHubIdentity(hub);
  const stillShown = () => widgetHubIdentity(widgetHub(deps.hubState())) === identity;
  const deviceIds = hub ? deps.deviceIds(hub.id) : [];
  const chosen = deviceIds.length > 0;

  if (!hub) {
    draw(deps, widgets, 'noHub', null, null, chosen);
    remember(deps, null);
    await endOngoing(deps);
    return 'noHub';
  }
  let tokens: HubTokens | null = null;
  if (!hub.signedOut) {
    try {
      tokens = await deps.tokens(hub.id);
    } catch {
      return 'error';
    }
    if (!stillShown()) return 'superseded';
  }
  if (!tokens) {
    draw(deps, widgets, 'signedOut', hub, null, chosen);
    remember(deps, null);
    await endOngoing(deps);
    return 'signedOut';
  }
  // Only the widget token is used here; the phone token never leaves this function.
  const result = await deps.summary(hub.baseUrl, tokens.widgetToken, deviceIds);
  // Another hub, user or session now: this answer must not reach the widgets.
  if (!stillShown()) return 'superseded';
  if (result.kind === 'unauthorized') {
    draw(deps, widgets, 'signedOut', hub, null, chosen);
    remember(deps, null);
    await endOngoing(deps);
    return 'signedOut';
  }
  // A failure keeps the last snapshot.
  if (result.kind === 'error') return 'error';
  draw(deps, widgets, 'ok', hub, result.summary, chosen);
  remember(deps, { identity: identity ?? '', summary: result.summary });
  await syncOngoing(deps, hub, result.summary, stillShown);
  return 'ok';
}

export async function refreshWidgets(
  deps: RefreshDeps = defaultRefreshDeps(),
  options: RefreshOptions = {},
): Promise<RefreshOutcome> {
  const widgets = deps.widgets;
  if (!widgets) return 'skipped';
  try {
    await deps.ready?.();
  } catch {
    return 'error';
  }
  const task = async (): Promise<RefreshOutcome> => {
    try {
      return await runRefresh(deps, widgets);
    } catch {
      return 'error';
    }
  };
  if (!deps.throttle) return task();
  const key = JSON.stringify([widgetHubIdentity(widgetHub(deps.hubState())), widgetViewKey(deps)]);
  return deps.throttle.run(key, options.force === true, task, () => {
    void refreshWidgets(deps);
  });
}

/**
 * Redraws the widgets and the ongoing alert for changed settings (hide
 * details, the ongoing-alert switch, the language, the device choice) from
 * the summary in memory, without the network (review I3). Without a summary
 * of the current session in memory, hidden details still take effect: the
 * widgets get a placeholder and the ongoing alert ends. Never rejects.
 */
export async function rerenderWidgets(deps: RefreshDeps = defaultRefreshDeps()): Promise<void> {
  const widgets = deps.widgets;
  if (!widgets) return;
  try {
    await deps.ready?.();
    const hub = widgetHub(deps.hubState());
    const identity = widgetHubIdentity(hub);
    const stillShown = () => widgetHubIdentity(widgetHub(deps.hubState())) === identity;
    if (!hub || hub.signedOut) {
      draw(deps, widgets, hub ? 'signedOut' : 'noHub', hub, null, true);
      remember(deps, null);
      await endOngoing(deps);
      return;
    }
    const last = deps.memory?.last ?? null;
    if (last && last.identity === identity) {
      const ids = deps.deviceIds(hub.id);
      const summary = { ...last.summary, devices: chosenDevices(last.summary, ids) };
      draw(deps, widgets, 'ok', hub, summary, ids.length > 0);
      await syncOngoing(deps, hub, last.summary, stillShown);
      return;
    }
    if (deps.hideDetails?.() ?? false) {
      // What the widgets show now may hold a title from before: replace it.
      draw(deps, widgets, 'loading', hub, null, true);
      await endOngoing(deps);
      return;
    }
    if (!deps.ongoingAllowed(hub)) await endOngoing(deps);
  } catch {
    // The next refresh draws again.
  }
}

/** Overwrites the widgets with a placeholder that carries no hub data and ends the ongoing alert. */
export function clearWidgetData(deps: RefreshDeps, hub: HubRecord | null): void {
  remember(deps, null);
  const widgets = deps.widgets;
  if (!widgets) return;
  const state: WidgetPropsInput['state'] = !hub ? 'noHub' : hub.signedOut ? 'signedOut' : 'loading';
  try {
    draw(deps, widgets, state, hub, null, true);
  } catch {
    // The refresh that follows writes again.
  }
  void endOngoing(deps);
}
