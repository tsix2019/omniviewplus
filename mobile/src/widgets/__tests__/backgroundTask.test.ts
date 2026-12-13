import * as BackgroundTask from 'expo-background-task';
import * as TaskManager from 'expo-task-manager';

import { usePushStatus } from '@/push/store';
import { __resetHubsForTests, useHubs } from '@/stores/hubs';
import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';
import { hubRecord } from '@/test/fixtures';

import {
  defineWidgetRefreshTask,
  registerWidgetRefreshTask,
  watchWidgetRefreshTask,
  WIDGET_REFRESH_TASK,
  widgetRefreshWanted,
} from '../backgroundTask';
import { refreshWidgets } from '../refresh';

jest.mock('../refresh', () => ({ refreshWidgets: jest.fn(async () => 'ok') }));

describe('widget refresh task', () => {
  it('registers every 15 minutes at most', async () => {
    await registerWidgetRefreshTask();
    expect(BackgroundTask.registerTaskAsync).toHaveBeenCalledWith('ovp-widget-refresh', { minimumInterval: 15 });
  });

  it('ignores a system that refuses background work', async () => {
    jest.mocked(BackgroundTask.registerTaskAsync).mockRejectedValueOnce(new Error('restricted'));
    await expect(registerWidgetRefreshTask()).resolves.toBeUndefined();
  });

  it('defines the task once and refreshes the widgets in it', async () => {
    jest.mocked(TaskManager.isTaskDefined).mockReturnValueOnce(false);
    defineWidgetRefreshTask();
    expect(TaskManager.defineTask).toHaveBeenCalledWith(WIDGET_REFRESH_TASK, expect.any(Function));
    const task = jest.mocked(TaskManager.defineTask).mock.calls[0][1] as () => Promise<number>;
    await expect(task()).resolves.toBe(BackgroundTask.BackgroundTaskResult.Success);
    expect(refreshWidgets).toHaveBeenCalled();

    jest.mocked(refreshWidgets).mockResolvedValueOnce('throttled');
    await expect(task()).resolves.toBe(BackgroundTask.BackgroundTaskResult.Success);

    jest.mocked(refreshWidgets).mockResolvedValueOnce('error');
    await expect(task()).resolves.toBe(BackgroundTask.BackgroundTaskResult.Failed);

    jest.mocked(refreshWidgets).mockRejectedValueOnce(new Error('boom'));
    await expect(task()).resolves.toBe(BackgroundTask.BackgroundTaskResult.Failed);
  });

  it('does not define the task twice', () => {
    jest.mocked(TaskManager.isTaskDefined).mockReturnValueOnce(true);
    defineWidgetRefreshTask();
    expect(TaskManager.defineTask).not.toHaveBeenCalled();
  });
});

describe('registering the task only while something uses it (review M4)', () => {
  const settle = () => new Promise((resolve) => setImmediate(resolve));

  beforeEach(() => {
    __resetHubsForTests();
    __resetPrefsForTests();
    usePushStatus.setState({ hubs: {} });
    useHubs.setState({ hubs: [hubRecord('h1')], activeHubId: 'h1' });
  });

  function pushWorks() {
    usePrefs.setState({ pushEnabled: true, pushOngoing: true });
    usePushStatus.getState().setHubState('h1', { registered: true, pushAvailable: true, error: null, at: 1 });
  }

  it('is not wanted by default: no widget update in the background, no ongoing alert', () => {
    expect(widgetRefreshWanted()).toBe(false);
  });

  it('is wanted while background widget updates are on', () => {
    usePrefs.setState({ widgetBackgroundRefresh: true });
    expect(widgetRefreshWanted()).toBe(true);
  });

  it('is wanted while the ongoing alert can show (push on, ongoing on, a hub with push)', () => {
    pushWorks();
    expect(widgetRefreshWanted()).toBe(true);
    usePrefs.setState({ pushOngoing: false });
    expect(widgetRefreshWanted()).toBe(false);
    usePrefs.setState({ pushOngoing: true, pushEnabled: false });
    expect(widgetRefreshWanted()).toBe(false);
    usePrefs.setState({ pushEnabled: true });
    useHubs.setState({ hubs: [{ ...hubRecord('h1'), signedOut: true }] });
    expect(widgetRefreshWanted()).toBe(false);
  });

  it('removes a registration left from an earlier version when nothing uses it', async () => {
    jest.mocked(TaskManager.isTaskRegisteredAsync).mockResolvedValueOnce(true);
    const stop = watchWidgetRefreshTask();
    await settle();
    expect(BackgroundTask.registerTaskAsync).not.toHaveBeenCalled();
    expect(BackgroundTask.unregisterTaskAsync).toHaveBeenCalledWith(WIDGET_REFRESH_TASK);
    stop();
  });

  it('registers when it becomes wanted and unregisters when it no longer is', async () => {
    const stop = watchWidgetRefreshTask();
    await settle();
    expect(BackgroundTask.registerTaskAsync).not.toHaveBeenCalled();
    expect(BackgroundTask.unregisterTaskAsync).not.toHaveBeenCalled();

    usePrefs.getState().setWidgetBackgroundRefresh(true);
    await settle();
    expect(BackgroundTask.registerTaskAsync).toHaveBeenCalledWith(WIDGET_REFRESH_TASK, { minimumInterval: 15 });

    // Unrelated changes do not register again.
    usePrefs.getState().setThemeMode('dark');
    pushWorks();
    await settle();
    expect(BackgroundTask.registerTaskAsync).toHaveBeenCalledTimes(1);

    usePrefs.getState().setWidgetBackgroundRefresh(false);
    usePrefs.setState({ pushEnabled: false });
    jest.mocked(TaskManager.isTaskRegisteredAsync).mockResolvedValueOnce(true);
    await settle();
    expect(BackgroundTask.unregisterTaskAsync).toHaveBeenCalledTimes(1);

    stop();
    usePrefs.getState().setWidgetBackgroundRefresh(true);
    await settle();
    expect(BackgroundTask.registerTaskAsync).toHaveBeenCalledTimes(1);
  });

  it('survives a system that refuses either call', async () => {
    jest.mocked(TaskManager.isTaskRegisteredAsync).mockRejectedValueOnce(new Error('unavailable'));
    const stop = watchWidgetRefreshTask();
    await settle();
    jest.mocked(BackgroundTask.registerTaskAsync).mockRejectedValueOnce(new Error('restricted'));
    usePrefs.getState().setWidgetBackgroundRefresh(true);
    await settle();
    expect(BackgroundTask.registerTaskAsync).toHaveBeenCalledTimes(1);
    stop();
  });
});
