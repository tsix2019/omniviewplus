# Mobile app

The OmniViewPlus app for Android and iPhone shows your servers, devices, probes and alerts, lets you acknowledge alerts, and puts status widgets on the home screen. It can also receive push notifications, but only where a push relay is available, which is not the case out of the box (see [Push notifications](#push-notifications)). Configuration (devices, rules, channels, users) stays in the web panel.

- Available from OmniViewPlus v0.6.0. The app works with hubs of v0.6.0 or newer only: older hubs do not have the phone routes it uses.
- The app is not in any app store. Releases on [GitHub Releases](https://github.com/tsix2019/omniviewplus/releases) carry the Android APK and an unsigned iPhone IPA once the maintainer has set up app signing (see below).
- The data the app keeps and sends is described in the [privacy policy](../privacy). The app contains no analytics, crash reporting, advertising or tracking code.

::: warning Not verified on a device
The app has been checked with automated tests, type checks and `expo prebuild` only. It has not run on an Android phone, an emulator, an iPhone or a simulator yet. Everything on this page that happens on a phone is therefore **not verified**; see [Verification status](#verification-status).
:::

## Android

1. Download `OmniViewPlus_<version>_android.apk` from a release.
2. Open it on the phone and allow your browser or file manager to install unknown apps when Android asks.

A release contains the APK only after the maintainer has set up the Android signing key: the release workflow builds the app only once the fingerprint of the signing certificate is pinned in the repository (`mobile/release-cert.sha256`), and then refuses to publish an APK signed with any other certificate. If a release has no APK, there is no app for that release yet.

To check a download by hand, compare the output of `sha256sum OmniViewPlus_<version>_android.apk` with its line in the release's `SHA256SUMS`.

An APK you build yourself is signed with a different key than the released one. Android does not install one over the other: uninstall first, which deletes the app's data on the phone.

## iPhone

When the maintainer has set up app signing (the same pinned certificate as for Android), releases also contain `OmniViewPlus_<version>_ios_unsigned.ipa`. You sign and install it yourself with your Apple ID, for example with AltStore, Sideloadly or Xcode. The IPA is **not verified**: nobody has signed or installed it on an iPhone yet.

The IPA is built without the push and time-sensitive notification entitlements, so that a free Apple ID can sign it. Limits of self-signed installs:

- With a free Apple ID the app must be re-signed every 7 days.
- **No native push notifications.** Free signing cannot include the push entitlement. Use a [Bark or ntfy channel](./alerts) instead; the app tells you this under **Settings → Notifications → Alerts on this phone**.
- No Live Activities: the app shows them only for servers where push works.
- Home screen widgets need an App Group. Whether a free personal team can sign it is **not verified yet**; this section will say so once it has been tested on a device.

With a paid Apple developer account you can build the app yourself with push (`OVP_IOS_PUSH=1`, see below). Push then also needs a relay that holds an APNs key of your team and sends to your app's bundle identifier, see [Running your own relay](#running-your-own-relay).

## Building from source

You need Node 22.13+, 24.3+ or 26+ and pnpm 10, and for Android a JDK and the Android SDK; for iOS a Mac with Xcode. No Expo account is needed: the app is built with `expo prebuild` and Gradle or Xcode, never with Expo's cloud services. None of these builds has been run yet (**not verified**).

A development build on an Android phone or emulator:

```bash
cd mobile
pnpm install --frozen-lockfile
pnpm android
```

`pnpm android` (and `pnpm ios` on a Mac) runs `expo run:android` through `scripts/expo.mjs`, which turns off the Expo CLI's telemetry (`EXPO_NO_TELEMETRY=1`). If you call the Expo CLI yourself, set `EXPO_NO_TELEMETRY=1` as below.

A release APK:

```bash
cd mobile
export EXPO_NO_TELEMETRY=1 OVP_CHANNEL=direct OVP_VERSION=0.6.0
npx expo prebuild --platform android --clean
cd android
./gradlew assembleRelease
```

The file is `android/app/build/outputs/apk/release/app-release.apk` (`app-release-unsigned.apk` with `OVP_ANDROID_UNSIGNED_RELEASE=1`). Keep the variables exported for the Gradle step as well: the build reads them again.

Build options are environment variables:

| Variable | Meaning |
|---|---|
| `OVP_CHANNEL` | `direct` (default) or `store`. `store` has no update check, no in-app install, no donation links and no `REQUEST_INSTALL_PACKAGES` permission. Only `direct` builds are published. |
| `OVP_VERSION` | App version in the form `X.Y.Z`, for example `0.6.0` (default `0.0.0`). The Android `versionCode` and the iOS build number are `X*10000 + Y*100 + Z`, so `0.6.0` is `600`; `Y` and `Z` must be below 100. |
| `OVP_GOOGLE_SERVICES_FILE` | Path of your Firebase `google-services.json` (default: `mobile/google-services.json` if it exists). Without one the Android app cannot receive push and says so. |
| `OVP_IOS_PUSH` | `1` adds the push (`aps-environment`) and time-sensitive notification entitlements, which need a paid Apple developer team. Without it the iOS app has neither, which is what a free personal team can sign; the published IPA is built that way. |
| `OVP_APS_ENV` | `development` (default) or `production`: the APNs environment written into `aps-environment`. Only used with `OVP_IOS_PUSH=1`. |
| `OVP_ANDROID_UNSIGNED_RELEASE` | `1` leaves the release APK unsigned. The release workflow builds it this way and signs it in a separate job. |
| `OVP_ANDROID_KEYSTORE`, `OVP_ANDROID_KEYSTORE_PASSWORD`, `OVP_ANDROID_KEY_ALIAS`, `OVP_ANDROID_KEY_PASSWORD` | Signing key for `./gradlew assembleRelease`. Without them (and without `OVP_ANDROID_UNSIGNED_RELEASE=1`) the release APK is signed with the debug key. |

On a Mac, run `npx expo prebuild --platform ios --clean` with the same variables, open the workspace in `ios/` in Xcode, choose your team and build. To build with push for your own team you also have to change the bundle identifier in `mobile/app.config.ts`, because `com.tsix2019.omniviewplus` belongs to the maintainer's team.

## Adding a server

- **QR code:** in the web panel open **Account → Phones → Add phone**. In the app choose **Scan the pairing QR code**, check the server on the confirmation screen and press **Pair**. The code is valid for 5 minutes and works once.
- **Pairing code:** choose **Enter the address manually**, enter the hub address, choose **Use a pairing code** and type the 8-digit code shown under the QR code. After 5 wrong codes the code stops working.
- **Password:** choose **Enter the address manually**, then **Use a password**, and enter your user name and password, and the two-step code (or a recovery code) when asked. A hub can limit password sign-in to administrators; use a pairing code then.

Accounts that sign in with single sign-on pair with the QR code or the pairing code: the app has no single sign-on.

The phone appears under **Account → Phones** with its model name, for example "iPhone 17". For `http://` addresses the app warns that the connection is not encrypted and asks you to confirm.

The app has no switch to ignore certificate errors. On an iPhone you can use a hub with a certificate from your own CA after installing the CA profile and turning on full trust for it in **Settings → General → About → Certificate Trust Settings**. On Android the app trusts the CA certificates you install yourself as well as the system's: install your CA under **Settings → Security → Encryption & credentials → Install a certificate → CA certificate** (the menu names differ between phones). This also means that any CA installed on the phone, including one that a company's device management installed, can read the app's traffic, tokens included. That is true for every server, also one with a certificate from a public CA, because the setting covers the whole app, not one server: install only CAs you control. Plain `http://` is handled as before. Neither case is verified on a device.

If a pairing link (a QR code or an `ovp://pair` link) belongs to a different user than the one this phone is already signed in as on the same server address, the app asks before it replaces the account: **Sign in as {name}** or **Stay signed in as {name}**. If you decline, the app signs the new session out at the hub and keeps the current account. When the hub cannot be reached at that moment, it cannot do that: the declined session stays listed under **Account → Phones** in the web panel until you revoke it there. Typing a pairing code or a password yourself does not ask. Not verified on a device.

You can add several servers and switch between them. Removing a server in the app deletes its tokens and cached data on the phone and tries to sign the phone out at the hub; if the hub cannot be reached, the app tells you to revoke the phone in the web panel. Revoking the phone in the web panel under **Account → Phones** signs the app out of that server at its next request, and the widgets ask you to sign in again.

## Push notifications

**In v0.6.0 native push does not work out of the box.** Push needs three things that the project does not provide yet: a push relay (the project runs no public relay and release hubs have no built-in relay address), a Firebase project for Android (release APKs are built without one) and the push entitlement for iPhone (the published IPA has none, see [iPhone](#iphone)). Until then, send alerts to your phone with an [ntfy, Bark or Telegram channel](./alerts). Those channels deliver through their own apps and need no relay.

The app hides its push switch when no signed-in server has a relay (unless push is already on, so that you can still turn it off), or explains under **Settings → Notifications → Alerts on this phone** why the build cannot receive push. On a build that can receive push, that page also lists, for each server, whether it has a relay; the published v0.6.0 APK and IPA cannot receive push, so they never show that list. Push has only been tested against simulated APNs and FCM services; real delivery is **not verified**.

How it works where all parts are in place:

1. A hub administrator adds a notification channel of type `app` in the web panel, with the address of a push relay (or the hub has one built in).
2. You turn on **Settings → Notifications → Alerts on this phone → Push notifications** in the app. The app asks the system for permission, gets the phone's native push token from Apple (APNs) or Google (FCM) and registers it with each of your servers, together with your minimum severity (default: warning) and your notification content setting (default: full).
3. When an alert fires, your hub sends the message to the relay, the relay forwards it to APNs or FCM, and they deliver it.

Only alerts are pushed: [periodic reports](./reports) never go to the app.

Push is off until you turn it on. What leaves your hub is listed in the [privacy policy](../privacy#push-notifications-through-the-relay).

### What a notification shows

What a notification and the other displays outside the app show is decided by **Notification content**, not by the [app lock](#app-lock):

- **Full:** the alert title and a short summary. They pass through the relay and Apple or Google. Banners and the system lock screen show them even while the app lock is on.
- **Generic:** the notification only says "You have a new alert"; the relay, Apple and Google never see the alert's text. The alerts widget then shows neither the alert title nor the server name, and the Live Activity or ongoing notification shows neither either. The hub then sends no severity, so every alert arrives as an ordinary notification: critical alerts are not time-sensitive on iPhone and do not use the "Critical alerts" channel on Android.

Generic hides alert content only. The status and devices widgets still show the server name and the names of the devices you chose for them.

The app shows push text as plain text and never opens a link from a push. Tapping a notification switches to the server it came from and opens the alert, after you unlock the app if the app lock is on. With **Full** content, critical alerts are delivered as time-sensitive notifications on iPhone (builds with `OVP_IOS_PUSH=1`) and on the "Critical alerts" channel on Android; with **Generic** they arrive like any other alert.

### Acknowledging from a notification

On iPhone, fired alerts have a **Review & acknowledge** button when you may acknowledge alerts on one of your servers. It does not acknowledge anything by itself: it opens the app, and after you unlock it the app fetches the alert from your hub and shows it as the hub reports it now, not the text of the notification. You check it and press **Acknowledge** in the app. The app never acknowledges in the background, because the relay does not authenticate who sends a push (see below), so a notification's text cannot be trusted. Android notifications have no buttons (the relay sends FCM notification messages); tap the notification instead.

### The relay's residual risk

The relay does not authenticate callers and keeps no state; rate limits (30 messages a minute per push token) are its only protection. Anyone who holds a phone's push token can therefore send that phone notifications with any text in the app's name: the administrators of the hubs the phone is paired with, and the operator of the relay a hub's `app` channel points at. Only hub administrators can set a custom relay, and the app shows such text as plain text and opens no link. See [deploy/RELAY.md](https://github.com/tsix2019/omniviewplus/blob/main/deploy/RELAY.md).

### Running your own relay

The relay is part of the repository (`/relay`) and is documented in [deploy/RELAY.md](https://github.com/tsix2019/omniviewplus/blob/main/deploy/RELAY.md). A relay only reaches apps whose push credentials it holds: to use your own relay you need your own Apple and Google credentials and your own build of the app (`OVP_IOS_PUSH=1`, your bundle identifier, your `google-services.json`). Then an administrator enters the relay address in the `app` channel.

## Widgets and Live Activities

Three home screen widgets, small and medium, for the server selected in the app:

- **Status:** devices online and offline, and firing alerts.
- **Devices:** CPU, memory and disk of up to four devices you choose under **Settings → Notifications → Alerts on this phone → Home screen widgets** (the small widget shows the first one).
- **Alerts:** the most severe firing alert and the number of firing alerts.

Widgets cannot connect to your hub themselves. The app fetches a compact summary with a read-only widget token when it comes to the foreground and when a push arrives. It does not refresh them in the background by default: turn on **Update widgets in the background** under **Settings → Notifications → Alerts on this phone → Home screen widgets** once you have added a widget, and the phone then runs a background task about every 15 minutes (the system decides when, and may run it less often). The switch is off by default, and while it is off the app does not register the background task. The ongoing alert for critical alerts (see below) keeps the background task on by itself while it can show. Each widget shows when its data was updated. If the phone was revoked, the widgets ask you to open the app and sign in again. The widgets show their data whether or not the app lock is on; see [What a notification shows](#what-a-notification-shows) for what Generic hides. The widget names in the system's widget gallery are in English only.

While a critical alert fires on the selected server and push works for that server, the iPhone app shows a Live Activity on the lock screen with the elapsed time, and the Android app shows an ongoing notification. Both end when the alert resolves. The app starts them itself when it refreshes; the relay does not start them. You can switch this off under **Settings → Notifications → Alerts on this phone**: the switch is **Live Activity for critical alerts** on iPhone and **Ongoing notification for critical alerts** on Android. It is shown only while push is turned on.

Widgets, the Live Activity and the ongoing notification are **not verified** on a device.

## App lock

Under **Settings → Security → Unlock with biometrics** the app can ask for Face ID, Touch ID or a fingerprint (the device passcode also works) when it starts and after 5 minutes away.

- The lock is a cover the app draws over its screens. As soon as the app leaves the foreground its content is covered; when you come back after 5 minutes or more, or after the clock was turned back, it asks you to unlock.
- Turning the lock on needs an enrolled Face ID, Touch ID or fingerprint and one successful check; turning it off needs a check as well.
- If the phone has neither biometrics nor a passcode any more, the app stays locked until you set one up in the system settings. It never opens without a check.
- While the lock is on, screen capture is blocked: on Android, screenshots and screen recordings of the app are refused and its thumbnail in the recent apps is blank; on iPhone, screenshots are blocked and the app switcher shows a blurred image. Turning the lock off allows screenshots again.
- Whether the lock is on is stored twice, in the settings and in the system's secure storage. If either says on, the lock is on, so a damaged settings file cannot turn it off. On an iPhone the secure copy can survive reinstalling the app or restoring a backup, so a reinstalled app may start locked.

The lock protects what is on the screen, not the data on the phone: the tokens are not tied to biometrics, so that background refreshes, widgets and notifications keep working, and the offline cache is not encrypted (see the [privacy policy](../privacy)). Notifications and widgets keep showing what [Notification content](#what-a-notification-shows) allows. The lock and the screen capture blocking are **not verified** on a device.

## Updates

**Settings → About → Check for updates** asks `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` for the latest release. With **Check once a day when the app starts** (on by default) the app also checks at most once a day when it starts. Pre-release versions are not offered.

On Android, when a newer release has an APK, the app downloads the release's `SHA256SUMS` and `SHA256SUMS.sig` and verifies the Ed25519 signature with the release key built into the app, the same key as the hub's. Only then does it offer **Download and install**. It downloads the APK, compares its SHA-256 with the signed list and opens the system installer only if they match; a file that does not match is deleted. A build without a release key (a development build) offers no install, only a link to the release page. On iPhone the app shows the new version and links to the release page.

In networks where GitHub is slow, set a **Download mirror** on the About page. It has the same meaning as `OVP_GITHUB_MIRROR` on the hub: it is put in front of download addresses only. The version check always asks `api.github.com`, and the signature and checksum checks do not change.

Builds of the `store` channel have no update check and never contact GitHub. Only `direct` builds are published.

The APK download, the signature check and the installer are **not verified** on a device. What the update check sends is in the [privacy policy](../privacy#update-checks).

## Troubleshooting

- **"The server redirected the app to another address".** The app refuses every redirect, so that a token is never sent to another address. A hub behind a proxy that redirects (for example from `http` to `https`, from a bare host name to `www`, or to a sign-in page) shows this error. Enter the hub's exact final address: scheme, host and port, as the proxy serves it, or change the proxy so that it forwards the request instead of redirecting it. The widgets treat a redirect as a network error and keep their last data. Not verified on a device.

## Known limitations

- Push does not work out of the box in v0.6.0, see [Push notifications](#push-notifications).
- Android notifications have no Acknowledge button.
- The app has no single sign-on; accounts that use it pair with a QR code or pairing code.
- On Android the app trusts every CA installed on the phone, including one installed by device management, for every server and also for servers with a public certificate, see [Adding a server](#adding-a-server).
- The app lock does not encrypt the offline cache or protect the tokens on disk. If the phone sleeps while the app is in the background, someone who holds the unlocked phone can turn the system clock back to open the app without a check, as if it had been away for less than 5 minutes.
- The widget names in the widget gallery are in English only.
- Alerts of [anomaly rules](./alerts#anomaly-rules) (kind `anomaly`, hub v0.7) are shown from app v0.7; older versions of the app leave them out of their alert lists.

## Verification status

**Not verified.**

The app has passed its automated tests (Jest with stand-ins for the camera, the router and the native modules), the type checks, the linter and `expo prebuild`, which checks the generated Android manifest and iOS settings. The hub side of pairing and the live stream was checked with a development hub. Nothing has run on a phone, an emulator, an iPhone or a simulator: installing and upgrading the APK, signing the IPA, push, widgets, Live Activities, the ongoing notification, the app lock and screen capture blocking, and the backup rules are all untested. The device checks are listed in [docs/verification/p4-app.md](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p4-app.md) (in Chinese). If you try the app, please open an issue with your phone, system version and result.
