// Firebase Messaging auto-init off (decision P4-u).
//
// With auto-init on (the default), Firebase Messaging creates a Firebase
// Installations id and an FCM registration token when the app starts, before
// the user has turned push on. The manifest flag below stops that. The app
// asks for a token only in src/push/register.ts, once push is on, through
// expo-notifications' getDevicePushTokenAsync, which on Android calls
// FirebaseMessaging.getInstance().getToken() (PushTokenModule.kt). An explicit
// getToken registers whatever the auto-init flag says, so nothing has to turn
// auto-init back on; expo-notifications exposes no call for it anyway.
// src/push/__tests__/fcmOptIn.test.ts covers the JS side; the device check is
// on docs/verification/p4-app.md.
//
// The flag is written in every build, with or without google-services.json:
// without Firebase it is unused.
const { AndroidConfig, withAndroidManifest } = require('expo/config-plugins');

const AUTO_INIT_META_DATA = 'firebase_messaging_auto_init_enabled';

/** Sets the flag on <application>, replacing an earlier value. */
function applyAutoInitOff(mainApplication) {
  AndroidConfig.Manifest.addMetaDataItemToMainApplication(mainApplication, AUTO_INIT_META_DATA, 'false');
}

function withFcmAutoInitOff(config) {
  return withAndroidManifest(config, (mod) => {
    applyAutoInitOff(AndroidConfig.Manifest.getMainApplicationOrThrow(mod.modResults));
    return mod;
  });
}

module.exports = withFcmAutoInitOff;
module.exports.AUTO_INIT_META_DATA = AUTO_INIT_META_DATA;
module.exports.applyAutoInitOff = applyAutoInitOff;
