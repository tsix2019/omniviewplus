import * as BackgroundTask from 'expo-background-task';
import * as TaskManager from 'expo-task-manager';

import { features } from '@/config/features';
import { initI18n } from '@/i18n';
import { usePushStatus } from '@/push/store';
import { useHubs } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { whenHydrated } from '@/stores/whenHydrated';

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

/** WorkManager on Android, BGTaskScheduler on iOS; the system decides the real interval (minimum 15 minutes). */
export async function registerWidgetRefreshTask(): Promise<void> {
  if (!features.widgets) return;
  try {
    await BackgroundTask.registerTaskAsync(WIDGET_REFRESH_TASK, { minimumInterval: 15 });
  } catch {
    // Not available (iOS simulator, restricted by the user): foreground refresh still works.
  }
}
