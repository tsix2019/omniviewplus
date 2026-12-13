// Decision P4-u: Firebase Messaging does not register at app start; the app
// gets a token only when the user turns push on (getDevicePushTokenAsync).

// The plugin is plain CommonJS so Expo can load it during prebuild.
const plugin = require('../withFcmAutoInitOff') as {
  AUTO_INIT_META_DATA: string;
  applyAutoInitOff(mainApplication: { $: Record<string, string>; 'meta-data'?: unknown[] }): void;
};

type MetaData = { $: { 'android:name': string; 'android:value'?: string; 'android:resource'?: string } };

function application(metaData: MetaData[] = []) {
  return { $: { 'android:name': '.MainApplication' }, 'meta-data': metaData };
}

describe('applyAutoInitOff', () => {
  it('adds firebase_messaging_auto_init_enabled=false to <application>', () => {
    const app = application();
    plugin.applyAutoInitOff(app);
    expect(plugin.AUTO_INIT_META_DATA).toBe('firebase_messaging_auto_init_enabled');
    expect(app['meta-data']).toEqual([
      { $: { 'android:name': 'firebase_messaging_auto_init_enabled', 'android:value': 'false' } },
    ]);
  });

  it('keeps the other meta-data and overrides an earlier value instead of adding a second entry', () => {
    const channel = { $: { 'android:name': 'com.google.firebase.messaging.default_notification_channel_id', 'android:value': 'ovp_alerts' } };
    const app = application([channel, { $: { 'android:name': 'firebase_messaging_auto_init_enabled', 'android:value': 'true' } }]);
    plugin.applyAutoInitOff(app);
    plugin.applyAutoInitOff(app);
    expect(app['meta-data']).toEqual([
      channel,
      { $: { 'android:name': 'firebase_messaging_auto_init_enabled', 'android:value': 'false' } },
    ]);
  });
});
