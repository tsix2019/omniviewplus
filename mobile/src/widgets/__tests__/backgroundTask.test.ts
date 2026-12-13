import * as BackgroundTask from 'expo-background-task';
import * as TaskManager from 'expo-task-manager';

import { defineWidgetRefreshTask, registerWidgetRefreshTask, WIDGET_REFRESH_TASK } from '../backgroundTask';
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
