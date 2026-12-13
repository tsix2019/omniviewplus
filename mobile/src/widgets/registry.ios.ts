import { AppState } from 'react-native';

import AlertActivity from './ios/AlertActivity';
import AlertWidget from './ios/AlertWidget';
import DevicesWidget from './ios/DevicesWidget';
import StatusWidget from './ios/StatusWidget';
import { createSerial } from './serial';
import type { AlertActivityProps, OngoingAlert, WidgetSet } from './types';

export const widgetSet: WidgetSet | null = { status: StatusWidget, devices: DevicesWidget, alert: AlertWidget };

/** The part of expo-widgets' LiveActivity this module uses. */
export interface ActivityInstance<P> {
  update(props: P): Promise<void> | void;
  end(policy: 'default' | 'immediate'): Promise<void> | void;
}

/** The part of expo-widgets' LiveActivityFactory this module uses. */
export interface ActivityFactory<P> {
  start(props: P, url?: string): ActivityInstance<P>;
  getInstances(): ActivityInstance<P>[];
}

/** The activity's content state: only the displayed fields, whatever else the caller passed. */
function contentState(props: AlertActivityProps): AlertActivityProps {
  return { hubName: props.hubName, title: props.title, severityLabel: props.severityLabel, firedAt: props.firedAt };
}

async function endEach(activities: readonly ActivityInstance<AlertActivityProps>[]): Promise<void> {
  let failure: unknown = null;
  for (const activity of activities) {
    try {
      await activity.end('immediate');
    } catch (e) {
      failure ??= e;
    }
  }
  if (failure !== null) throw failure;
}

/**
 * The critical alert as a Live Activity.
 *
 * - ActivityKit lets an app start an activity only while it is in the
 *   foreground; in the background a running one can only be updated or ended.
 * - Showing the same alert again (a settings change, the next refresh)
 *   updates the running activity in place.
 * - The deep link is fixed when an activity starts. Another alert in the
 *   foreground therefore replaces the activity; in the background the
 *   running one shows the new alert in place and is replaced, with the right
 *   link, the next time the app is in the foreground. The same happens once
 *   to an activity left from before a relaunch, whose link is not known.
 * - Which alert the link opens (its key) is kept in memory only; the
 *   activity itself holds only the displayed fields.
 * - Calls run one after another, so endAll() never misses an activity that
 *   show() is still starting. Rejections (Live Activities switched off, an
 *   iPad, no ActivityKit) reach the caller, which ignores them.
 *
 * Without the push and time-sensitive entitlements (the default build, P4-r)
 * nothing changes here: the activity is started and updated by the app
 * itself. In practice the refresh never shows it then, since it is offered
 * only where push via the relay works (Task 8, ongoingAllowed).
 */
export function createIosOngoing(
  factory: ActivityFactory<AlertActivityProps>,
  isForeground: () => boolean,
): OngoingAlert {
  const serial = createSerial();
  let linkedKey: string | null = null;
  return {
    show: (info) =>
      serial(async () => {
        const state = contentState(info.props);
        const running = factory.getInstances();
        const foreground = isForeground();
        if (running.length > 0 && (linkedKey === info.key || !foreground)) {
          await running[0].update(state);
          await endEach(running.slice(1));
          return;
        }
        if (!foreground) return;
        await endEach(running);
        linkedKey = null;
        factory.start(state, info.url);
        linkedKey = info.key;
      }),
    endAll: () =>
      serial(async () => {
        linkedKey = null;
        await endEach(factory.getInstances());
      }),
  };
}

export const ongoingAlert: OngoingAlert | null = createIosOngoing(
  AlertActivity,
  () => AppState.currentState === 'active',
);
