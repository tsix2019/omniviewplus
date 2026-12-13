import { features } from '@/config/features';
import i18n from '@/i18n';
import { openAlertUrl } from '@/push/response';
import { usePushStatus } from '@/push/store';
import { getHubTokens, useHubs, type HubRecord, type HubsState } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import type { HubTokens } from '@/stores/secureTokens';

import { widgetLabels, type WidgetLabels } from './labels';
import { buildWidgetProps, type WidgetPropsInput, type WidgetPropsSet } from './props';
import { ongoingAlert, widgetSet } from './registry';
import { fetchSummary, type MobileSummary, type SummaryResult } from './summary';
import type { OngoingAlert, WidgetSet } from './types';

/**
 * "throttled": the same refresh ran less than REFRESH_MIN_INTERVAL_MS ago (a
 * catch-up refresh is scheduled). "superseded": the hub the widgets show
 * changed while the summary was loading, so the answer was dropped.
 */
export type RefreshOutcome = 'skipped' | 'ok' | 'signedOut' | 'noHub' | 'error' | 'throttled' | 'superseded';

type HubState = Pick<HubsState, 'hubs' | 'activeHubId'>;

export interface RefreshThrottle {
  /**
   * Runs `task` unless a refresh with the same key started less than the
   * interval ago; then it calls `retry` once the interval is over. A running
   * refresh with the same key is shared; different ones run one at a time.
   * Never rejects (a failed task counts as "error").
   */
  run(key: string, force: boolean, task: () => Promise<RefreshOutcome>, retry: () => void): Promise<RefreshOutcome>;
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
  /** The user hides notification details (pushPrivacy "generic"); default false. */
  hideDetails?(): boolean;
  /** Without one every call refreshes (tests); the app's default deps carry the shared throttle. */
  throttle?: RefreshThrottle | null;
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
function hubIdentity(hub: HubRecord | null): string | null {
  return hub ? `${hub.id}|${hub.user.id}|${hub.instanceId ?? ''}|${hub.signedOut ? 'out' : 'in'}` : null;
}

export function createRefreshThrottle(options: {
  minIntervalMs: number;
  now?: () => number;
  schedule?: (fn: () => void, ms: number) => void;
}): RefreshThrottle {
  const now = options.now ?? Date.now;
  const schedule = options.schedule ?? ((fn: () => void, ms: number) => void setTimeout(fn, ms));
  let last: { key: string; at: number } | null = null;
  let running: { key: string; promise: Promise<RefreshOutcome> } | null = null;
  let tail: Promise<unknown> = Promise.resolve();
  let retryPending = false;

  return {
    run(key, force, task, retry) {
      if (running && running.key === key) return running.promise;
      const at = now();
      const elapsed = last && last.key === key ? at - last.at : Infinity;
      // A clock set back counts as "long ago".
      if (!force && elapsed >= 0 && elapsed < options.minIntervalMs) {
        if (!retryPending) {
          retryPending = true;
          schedule(() => {
            retryPending = false;
            retry();
          }, options.minIntervalMs - elapsed);
        }
        return Promise.resolve('throttled');
      }
      last = { key, at };
      const promise = tail.then(task).then(
        (outcome) => outcome,
        (): RefreshOutcome => 'error',
      );
      const entry = { key, promise };
      running = entry;
      tail = promise;
      void promise.then(() => {
        if (running === entry) running = null;
      });
      return promise;
    },
  };
}

const sharedThrottle = createRefreshThrottle({ minIntervalMs: REFRESH_MIN_INTERVAL_MS });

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
    hideDetails: () => usePrefs.getState().pushPrivacy === 'generic',
    throttle: sharedThrottle,
  };
}

function render(widgets: WidgetSet, props: WidgetPropsSet): void {
  widgets.status.updateSnapshot(props.status);
  widgets.devices.updateSnapshot(props.devices);
  widgets.alert.updateSnapshot(props.alert);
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
  labels: WidgetLabels,
  hideDetails: boolean,
): Promise<void> {
  const top = summary.top_alert;
  if (!deps.ongoing) return;
  if (!top || top.severity !== 'critical' || !hub.instanceId || !deps.ongoingAllowed(hub)) {
    await endOngoing(deps);
    return;
  }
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
}

async function runRefresh(deps: RefreshDeps, widgets: WidgetSet): Promise<RefreshOutcome> {
  const labels = deps.labels();
  const hideDetails = deps.hideDetails?.() ?? false;
  const hub = widgetHub(deps.hubState());
  const identity = hubIdentity(hub);
  const stillShown = () => hubIdentity(widgetHub(deps.hubState())) === identity;
  const deviceIds = hub ? deps.deviceIds(hub.id) : [];
  const show = (state: WidgetPropsInput['state'], summary: MobileSummary | null) =>
    render(
      widgets,
      buildWidgetProps({
        state,
        hubName: hub?.name ?? '',
        summary,
        labels,
        deviceIdsChosen: deviceIds.length > 0,
        hideDetails,
      }),
    );

  if (!hub) {
    show('noHub', null);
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
    show('signedOut', null);
    await endOngoing(deps);
    return 'signedOut';
  }
  // Only the widget token is used here; the phone token never leaves this function.
  const result = await deps.summary(hub.baseUrl, tokens.widgetToken, deviceIds);
  // Another hub, user or session now: this answer must not reach the widgets.
  if (!stillShown()) return 'superseded';
  if (result.kind === 'unauthorized') {
    show('signedOut', null);
    await endOngoing(deps);
    return 'signedOut';
  }
  if (result.kind === 'error') return 'error';
  show('ok', result.summary);
  await syncOngoing(deps, hub, result.summary, labels, hideDetails);
  return 'ok';
}

/** Everything the output depends on except the summary itself; a change skips the throttle. */
function refreshKey(deps: RefreshDeps): string {
  const hub = widgetHub(deps.hubState());
  return JSON.stringify([
    hubIdentity(hub),
    hub?.name ?? null,
    hub ? deps.deviceIds(hub.id) : [],
    hub ? deps.ongoingAllowed(hub) : false,
    deps.hideDetails?.() ?? false,
    // The label strings (the language); JSON leaves out the functions.
    deps.labels(),
  ]);
}

export async function refreshWidgets(
  deps: RefreshDeps = defaultRefreshDeps(),
  options: RefreshOptions = {},
): Promise<RefreshOutcome> {
  const widgets = deps.widgets;
  if (!widgets) return 'skipped';
  const task = async (): Promise<RefreshOutcome> => {
    try {
      return await runRefresh(deps, widgets);
    } catch {
      return 'error';
    }
  };
  if (!deps.throttle) return task();
  return deps.throttle.run(refreshKey(deps), options.force === true, task, () => {
    void refreshWidgets(deps);
  });
}

/** Overwrites the widgets with a placeholder that carries no hub data and ends the ongoing alert. */
function clearWidgets(deps: RefreshDeps, hub: HubRecord | null): void {
  const widgets = deps.widgets;
  if (!widgets) return;
  const state: WidgetPropsInput['state'] = !hub ? 'noHub' : hub.signedOut ? 'signedOut' : 'loading';
  try {
    render(
      widgets,
      buildWidgetProps({ state, hubName: hub?.name ?? '', summary: null, labels: deps.labels(), deviceIdsChosen: true }),
    );
  } catch {
    // The refresh below writes again.
  }
  void endOngoing(deps);
}

export interface WatchDeps {
  refresh: RefreshDeps;
  /** usePrefs.forgetWidgetHub */
  forgetDevices(hubId: string): void;
  /** useHubs.subscribe */
  subscribe(listener: (state: HubState, previous: HubState) => void): () => void;
}

export function defaultWatchDeps(): WatchDeps {
  return {
    refresh: defaultRefreshDeps(),
    forgetDevices: (hubId) => usePrefs.getState().forgetWidgetHub(hubId),
    subscribe: (listener) => useHubs.subscribe(listener),
  };
}

/**
 * Keeps the widgets (stored outside the app lock) from showing a session
 * that is gone. When the hub they show is removed, signed out, signed in as
 * another user or reinstalled at the same address, its data is overwritten
 * at once, before any network request, and a refresh follows. Removing a hub
 * or a change of its user or instance also forgets its widget devices.
 * Returns the unsubscribe function; the app services (Task 10) start it once.
 */
export function watchWidgetHub(deps: WatchDeps = defaultWatchDeps()): () => void {
  return deps.subscribe((state, previous) => {
    for (const old of previous.hubs) {
      const now = state.hubs.find((h) => h.id === old.id);
      const reinstalled = old.instanceId !== null && now?.instanceId !== old.instanceId;
      if (!now || now.user.id !== old.user.id || reinstalled) deps.forgetDevices(old.id);
    }
    const shown = widgetHub(state);
    if (hubIdentity(shown) === hubIdentity(widgetHub(previous))) return;
    clearWidgets(deps.refresh, shown);
    void refreshWidgets(deps.refresh, { force: true });
  });
}
