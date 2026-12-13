import * as Notifications from 'expo-notifications';

import { ONGOING_NOTIFICATION_ID, ongoingAlert, widgetSet } from '../registry.android';
import type { OngoingAlertInfo } from '../types';

const INFO: OngoingAlertInfo = {
  key: 'h1:9',
  hubInstanceId: 'a'.repeat(32),
  alertId: 9,
  url: 'ovp://open-alert',
  title: 'disk full',
  body: 'Critical alert on Home',
  props: { hubName: 'Home', title: 'disk full', severityLabel: 'Critical', firedAt: 100 },
};

function deferred() {
  let resolve!: (value: string) => void;
  const promise = new Promise<string>((r) => {
    resolve = r;
  });
  return { promise, resolve };
}

describe('Android registry', () => {
  it('exposes the three widgets', () => {
    expect(widgetSet?.alert.updateSnapshot).toEqual(expect.any(Function));
    expect(widgetSet?.status.updateSnapshot).toEqual(expect.any(Function));
    expect(widgetSet?.devices.updateSnapshot).toEqual(expect.any(Function));
  });

  it('posts one sticky notification and replaces it', async () => {
    await ongoingAlert?.show({
      key: 'h1:9',
      hubInstanceId: 'a'.repeat(32),
      alertId: 9,
      url: 'ovp://open-alert',
      title: 'disk full',
      body: 'Critical alert on Home',
      props: { hubName: 'Home', title: 'disk full', severityLabel: 'Critical', firedAt: 100 },
    });
    expect(Notifications.scheduleNotificationAsync).toHaveBeenCalledWith({
      identifier: ONGOING_NOTIFICATION_ID,
      content: {
        title: 'disk full',
        body: 'Critical alert on Home',
        sticky: true,
        autoDismiss: false,
        data: { hub: 'a'.repeat(32), alert_id: '9', event: 'ongoing' },
      },
      trigger: { channelId: 'ovp_ongoing' },
    });
  });

  it('dismisses it', async () => {
    await ongoingAlert?.endAll();
    expect(Notifications.dismissNotificationAsync).toHaveBeenCalledWith(ONGOING_NOTIFICATION_ID);
  });

  it('updates the same notification in place when shown again', async () => {
    await ongoingAlert?.show(INFO);
    const hidden = { ...INFO, title: 'Critical alert', body: 'Open the app for details' };
    await ongoingAlert?.show(hidden);
    const calls = jest.mocked(Notifications.scheduleNotificationAsync).mock.calls;
    expect(calls).toHaveLength(2);
    expect(calls.map((c) => c[0].identifier)).toEqual([ONGOING_NOTIFICATION_ID, ONGOING_NOTIFICATION_ID]);
    expect(calls[1][0].content).toEqual(expect.objectContaining({ title: 'Critical alert', body: 'Open the app for details' }));
  });

  it('carries only the routing data a push carries: not the local key and not the displayed props', async () => {
    await ongoingAlert?.show(INFO);
    const request = jest.mocked(Notifications.scheduleNotificationAsync).mock.calls[0][0];
    expect(Object.keys(request.content.data ?? {}).sort()).toEqual(['alert_id', 'event', 'hub']);
    expect(JSON.stringify(request)).not.toContain(INFO.key);
  });

  it('runs show and endAll one after another, so a dismissal never misses a notification being posted', async () => {
    const gate = deferred();
    jest.mocked(Notifications.scheduleNotificationAsync).mockImplementationOnce(() => gate.promise);
    const shown = ongoingAlert!.show(INFO);
    const ended = ongoingAlert!.endAll();
    await Promise.resolve();
    expect(Notifications.dismissNotificationAsync).not.toHaveBeenCalled();
    gate.resolve('id');
    await Promise.all([shown, ended]);
    expect(Notifications.dismissNotificationAsync).toHaveBeenCalledWith(ONGOING_NOTIFICATION_ID);
  });

  it('keeps working after a failed post', async () => {
    jest.mocked(Notifications.scheduleNotificationAsync).mockRejectedValueOnce(new Error('notifications are off'));
    await expect(ongoingAlert!.show(INFO)).rejects.toThrow('off');
    await ongoingAlert!.endAll();
    expect(Notifications.dismissNotificationAsync).toHaveBeenCalledWith(ONGOING_NOTIFICATION_ID);
  });
});
