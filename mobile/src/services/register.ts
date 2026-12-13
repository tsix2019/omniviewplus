// Registrations that must exist before any notification or background task is
// delivered, including a start in the background with no UI. A route module
// such as app/_layout.tsx is only loaded when the app renders, which a
// background start never does, and TaskManager drops (unregisters) a task it
// finds undefined; so the entry file (index.ts) imports this module before
// expo-router/entry. app/_layout.tsx imports it too. Both calls are
// idempotent and run synchronously while the bundle loads.
import { installNotificationHandler } from '@/push/setup';
import { defineWidgetRefreshTask } from '@/widgets/backgroundTask';

installNotificationHandler();
defineWidgetRefreshTask();
