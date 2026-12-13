import { AndroidImportance, setNotificationChannelAsync } from 'expo-notifications';

import { setupNotificationChannels } from '../channels';

const t = (key: string) => `t:${key}`;

describe('setupNotificationChannels', () => {
  it('creates the channels the relay targets on Android', async () => {
    await setupNotificationChannels(t, 'android');
    expect(setNotificationChannelAsync).toHaveBeenCalledWith('ovp_alerts', {
      name: 't:push.channelAlerts',
      importance: AndroidImportance.HIGH,
    });
    expect(setNotificationChannelAsync).toHaveBeenCalledWith('ovp_critical', {
      name: 't:push.channelCritical',
      importance: AndroidImportance.MAX,
    });
    expect(setNotificationChannelAsync).toHaveBeenCalledWith('ovp_ongoing', {
      name: 't:push.channelOngoing',
      importance: AndroidImportance.LOW,
    });
  });

  it('does nothing on iOS', async () => {
    await setupNotificationChannels(t, 'ios');
    expect(setNotificationChannelAsync).not.toHaveBeenCalled();
  });
});
