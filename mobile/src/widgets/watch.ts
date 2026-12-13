import i18n from '@/i18n';
import { usePushStatus } from '@/push/store';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';

import {
  clearWidgetData,
  defaultRefreshDeps,
  refreshWidgets,
  rerenderWidgets,
  widgetHub,
  widgetHubIdentity,
  widgetViewKey,
  type RefreshDeps,
} from './refresh';

export interface WatchDeps {
  refresh: RefreshDeps;
  /** usePrefs.forgetWidgetHub */
  forgetDevices(hubId: string): void;
  /** Resolves once the stores are loaded; nothing is compared before (review I1). */
  ready(): Promise<void>;
  /** Calls `listener` after any change to the hub list. Returns the unsubscribe function. */
  subscribeHubs(listener: () => void): () => void;
  /** Calls `listener` after a change to the preferences, the push status or the language. */
  subscribeView(listener: () => void): () => void;
}

export function defaultWatchDeps(): WatchDeps {
  const refresh = defaultRefreshDeps();
  return {
    refresh,
    forgetDevices: (hubId) => usePrefs.getState().forgetWidgetHub(hubId),
    ready: () => refresh.ready?.() ?? Promise.resolve(),
    subscribeHubs: (listener) => useHubs.subscribe(() => listener()),
    subscribeView: (listener) => {
      const offPrefs = usePrefs.subscribe(() => listener());
      const offPush = usePushStatus.subscribe(() => listener());
      // The labels follow i18n, which switches after the language preference.
      const onLanguage = () => listener();
      i18n.on('languageChanged', onLanguage);
      return () => {
        offPrefs();
        offPush();
        i18n.off('languageChanged', onLanguage);
      };
    },
  };
}

interface HubOwner {
  userId: number;
  instanceId: string | null;
}

function owners(hubs: readonly HubRecord[]): Map<string, HubOwner> {
  return new Map(hubs.map((h) => [h.id, { userId: h.user.id, instanceId: h.instanceId }]));
}

/**
 * Keeps what the widgets show (stored outside the app lock) in step with the
 * app. Starts comparing only once the stores are loaded, so loading the saved
 * hubs at app start is not a change.
 * - The shown hub is removed, signed out, signed in as another user or
 *   reinstalled at the same address: its data is overwritten at once, before
 *   any request, and a forced refresh follows.
 * - A hub is removed, or gets another user or instance: its widget devices
 *   are forgotten.
 * - Hide details, the ongoing-alert switch, the language, the device choice
 *   or the hub name change: the widgets and the ongoing alert are redrawn from
 *   the last summary at once (offline too), then refreshed.
 * Returns the stop function; the app services (Task 10) start it once.
 */
export function watchWidgets(deps: WatchDeps = defaultWatchDeps()): () => void {
  const { refresh } = deps;
  let stopped = false;
  const stops: (() => void)[] = [];
  let shown: string | null = null;
  let view = '';
  let known = new Map<string, HubOwner>();

  const onView = () => {
    const next = widgetViewKey(refresh);
    if (next === view) return;
    view = next;
    // rerenderWidgets never rejects; refreshWidgets can (a throw outside its
    // own try, for example in the throttle), so the chain is caught.
    rerenderWidgets(refresh)
      .then(() => refreshWidgets(refresh))
      .catch(() => undefined);
  };

  const onHubs = () => {
    const state = refresh.hubState();
    for (const [id, old] of known) {
      const now = state.hubs.find((h) => h.id === id);
      const reinstalled = old.instanceId !== null && now?.instanceId !== old.instanceId;
      if (!now || now.user.id !== old.userId || reinstalled) deps.forgetDevices(id);
    }
    known = owners(state.hubs);
    const hub = widgetHub(state);
    const identity = widgetHubIdentity(hub);
    if (identity !== shown) {
      shown = identity;
      view = widgetViewKey(refresh);
      clearWidgetData(refresh, hub);
      refreshWidgets(refresh, { force: true }).catch(() => undefined);
      return;
    }
    onView();
  };

  void deps
    .ready()
    .then(() => {
      if (stopped) return;
      const state = refresh.hubState();
      known = owners(state.hubs);
      shown = widgetHubIdentity(widgetHub(state));
      view = widgetViewKey(refresh);
      stops.push(deps.subscribeHubs(onHubs), deps.subscribeView(onView));
    })
    .catch(() => undefined);

  return () => {
    stopped = true;
    for (const stop of stops.splice(0)) stop();
  };
}
