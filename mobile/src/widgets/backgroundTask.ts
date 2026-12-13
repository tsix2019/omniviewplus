import * as BackgroundTask from 'expo-background-task';
import * as TaskManager from 'expo-task-manager';

import { features } from '@/config/features';
import { initI18n } from '@/i18n';
import { usePushStatus } from '@/push/store';
import { useHubs } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { whenHydrated } from '@/stores/whenHydrated';

import { ongoingAllowed } from './ongoingAllowed';
import { refreshWidgets } from './refresh';

export const WIDGET_REFRESH_TASK = 'ovp-widget-refresh';

/** Must run at module scope on every start, including headless background starts. */
export function defineWidgetRefreshTask(): void {
  if (TaskManager.isTaskDefined(WIDGET_REFRESH_TASK)) return;
  TaskManager.defineTask(WIDGET_REFRESH_TASK, async () => {
    try {
      // Tokens have no requireAuthentication (the biometric lock is app-level), so this works locked.
      // Only the widget token is read for the request (see refresh.ts).
      await Promise.all([whenHydrated(useHubs), whenHydrated(usePushStatus), whenHydrated(usePrefs)]);
      initI18n(usePrefs.getState().language);
      const outcome = await refreshWidgets();
      return outcome === 'error' ? BackgroundTask.BackgroundTaskResult.Failed : BackgroundTask.BackgroundTaskResult.Success;
    } catch {
      return BackgroundTask.BackgroundTaskResult.Failed;
    }
  });
}

/**
 * True while something the background refresh keeps current is in use: the
 * user turned on background widget updates (widgetBackgroundRefresh, on the
 * widget settings page), or the ongoing alert can show for a signed-in hub,
 * since the refresh is what starts and ends it (review M4). expo-widgets 58
 * cannot tell whether a widget is placed (no WidgetCenter configurations on
 * iOS, no AppWidgetManager ids on Android), hence the preference.
 */
export function widgetRefreshWanted(): boolean {
  if (!features.widgets) return false;
  if (usePrefs.getState().widgetBackgroundRefresh) return true;
  return useHubs.getState().hubs.some((hub) => !hub.signedOut && ongoingAllowed(hub));
}

/** WorkManager on Android, BGTaskScheduler on iOS; the system decides the real interval (minimum 15 minutes). */
export async function registerWidgetRefreshTask(): Promise<void> {
  if (!features.widgets) return;
  try {
    await BackgroundTask.registerTaskAsync(WIDGET_REFRESH_TASK, { minimumInterval: 15 });
  } catch {
    // Not available (iOS simulator, restricted by the user): foreground refresh still works.
  }
}

/** Removes the registration, if there is one; nothing then wakes the app to call its hub. */
export async function unregisterWidgetRefreshTask(): Promise<void> {
  try {
    if (await TaskManager.isTaskRegisteredAsync(WIDGET_REFRESH_TASK)) {
      await BackgroundTask.unregisterTaskAsync(WIDGET_REFRESH_TASK);
    }
  } catch {
    // Not available: there is nothing registered to remove.
  }
}

/**
 * Keeps the task registered exactly while widgetRefreshWanted() holds: checks
 * now (which also removes a registration an earlier version left for every
 * install), then after every change to the preferences, the push status or
 * the hub list. Calls run one after another. Start it once the stores are
 * loaded. Returns the stop function.
 */
export function watchWidgetRefreshTask(): () => void {
  let applied: boolean | null = null;
  let chain: Promise<void> = Promise.resolve();
  const check = () => {
    const wanted = widgetRefreshWanted();
    if (wanted === applied) return;
    applied = wanted;
    chain = chain.then(() => (wanted ? registerWidgetRefreshTask() : unregisterWidgetRefreshTask()));
  };
  check();
  const stops = [usePrefs.subscribe(check), usePushStatus.subscribe(check), useHubs.subscribe(check)];
  return () => {
    for (const stop of stops) stop();
  };
}
