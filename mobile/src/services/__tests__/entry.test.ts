import * as Notifications from 'expo-notifications';
import * as TaskManager from 'expo-task-manager';

import packageJson from '../../../package.json';

// What had been registered when Expo Router's entry started to load.
const mockAtRouterEntry: { handlers: number; tasks: string[] }[] = [];

jest.mock('expo-router/entry', () => {
  const notifications = jest.requireMock('expo-notifications') as { setNotificationHandler: jest.Mock };
  const taskManager = jest.requireMock('expo-task-manager') as { defineTask: jest.Mock };
  mockAtRouterEntry.push({
    handlers: notifications.setNotificationHandler.mock.calls.length,
    tasks: taskManager.defineTask.mock.calls.map((call) => call[0] as string),
  });
  return {};
});

describe('app entry (index.ts)', () => {
  // A start in the background with no UI loads the entry but renders no
  // route, so the registrations must come from the entry itself, before
  // Expo Router (review M5; checklist 28.1).
  it('is the package entry', () => {
    expect(packageJson.main).toBe('index.ts');
  });

  it('registers the notification handler and the widget task before Expo Router loads', () => {
    jest.mocked(TaskManager.isTaskDefined).mockReturnValueOnce(false);
    jest.isolateModules(() => {
      require('../../../index');
    });
    expect(mockAtRouterEntry).toEqual([{ handlers: 1, tasks: ['ovp-widget-refresh'] }]);
    expect(Notifications.setNotificationHandler).toHaveBeenCalledTimes(1);
  });
});
