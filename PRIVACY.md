# Privacy policy

OmniViewPlus is self-hosted software. Your hub, your agents and the data they collect stay on machines you run; the project never receives them. This policy covers the parts that talk to anything other than your own hub: the mobile app (from v0.6.0), the update checks and the push relay. It also covers the hub features that send monitoring data to services you choose, or that collect data about other devices on your network (from v0.7.0).

The same text is in the repository as [PRIVACY.md](https://github.com/tsix2019/omniviewplus/blob/main/PRIVACY.md) and [on the website](https://tsix2019.github.io/omniviewplus/privacy), also [in Chinese](https://tsix2019.github.io/omniviewplus/zh/privacy).

## In short

- No analytics, no telemetry, no crash reporting, no advertising and no tracking, in the app, the hub or the agents.
- The app talks to your own hubs. It talks to GitHub only for update checks (Android and iPhone builds of the `direct` channel), to Apple or Google only to get a push token when you turn push on, and to nobody else unless you open a link or a mail draft yourself.
- The push relay is used only when a hub has a push channel. It forwards notifications and stores nothing. With the Generic setting it never sees the alert's text, only which kind of event happened and the alert number.
- Some hub features send monitoring data to services you choose: the MCP server to an AI assistant and its model provider, notification channels and periodic reports to mail and chat providers. Per-client router traffic keeps the MAC addresses, IP addresses and host names of other devices on your network on your hub. All of them are off until you set them up; see [Hub features that send or collect more data](#hub-features-that-send-or-collect-more-data).

## The mobile app

### What the app stores

Everything stays on the phone:

- **In the system's secure storage** (Android Keystore, iOS Keychain), readable after the phone has been unlocked once since it started, so that widgets and the optional background refresh work: for each hub, the phone token and the widget token; and a copy of the app lock switch.
- **In the app's storage** (AsyncStorage, not encrypted):
  - the list of your hubs: address, name, the hub's instance id and version, and your user name, user id and role there;
  - your settings: theme, language, app lock, push switch, minimum severity, notification content, the switch for the Live Activity (iPhone) or the ongoing notification (Android) for critical alerts, the switch "Update widgets in the background" (off by default), the daily update check, the download mirror and the devices chosen for the widget;
  - the result of the last update check, and for each hub whether push registration worked (never the push token itself);
  - the offline cache (`ovp.queryCache.v1`): the overview, device pages, alerts, needs-attention items, probe lists and your account, so that the app can show the last known state without a network. Each entry is kept for at most 7 days, and the whole cache is dropped when the app version changes. It never contains tokens, the hardware inventory (with MAC and public IP addresses), metric history, probe history or status pages. The address agents connect from (`last_ip`) and probe settings (`params`, which can hold credentials) are blanked before anything is written. The cache belongs to the user signed in to each hub and is deleted when you sign out, remove the hub, sign in as someone else or the hub is set up again at the same address.
- **In the widgets' storage** (an App Group shared with the widget extension on iPhone, the file `expo.modules.widgets.xml` on Android): what the widgets show, that is the hub name, the device counts, the names and CPU, memory and disk use of the devices you chose, the most severe firing alert with its title and severity, and the time of the last update. The Live Activity on iPhone and the ongoing notification on Android show the alert title and hub name. With the Generic notification content setting, the alert title and the hub name are left out of the alerts widget, the Live Activity and the ongoing notification; the status and devices widgets still show the hub name and the names of the devices you chose. Widget data is wiped when the hub is removed or signed out, when the user changes, and after a reinstall.
- **Temporarily:** a downloaded update APK in the app's cache, deleted when it fails the checks and otherwise at the next start of the app.

The app does not store your password (it is sent once to your hub to sign in), the pairing code or the QR code's key, and the push token (it asks the system for it each time; in a build with Firebase, the Firebase library keeps its own copy of the FCM token in the app's storage, not verified).

### Backups

- **Android:** cloud backup is off, and the rules for device-to-device transfer leave out the hub list, the settings, the offline cache, the secure storage and the widget data, so none of them travel to another phone. Not verified on a device.
- **iPhone:** the app excludes nothing from backups. Its files, the widget data and its Keychain entries, tokens included, can travel to a new phone with an iCloud or computer backup, and Keychain entries can survive uninstalling the app. Revoke a phone you no longer use in the web panel under **Account → Phones**: that makes its tokens useless. Not verified on a device.

### What the app sends, and to whom

- **Your hubs.** Pairing or signing in sends the pairing code (with the QR code's key) or your user name, password and two-step code, plus the phone's model name (for example "iPhone 17"; if the system reports no model, the phone's name), the platform and the app version. Afterwards the app uses the phone token for its requests and the widget token for the widgets' summary. The app fetches that summary when it is in the foreground and when a push arrives. It also fetches it in a background task, about every 15 minutes (the system decides when), but only while the "Update widgets in the background" switch is on or the ongoing alert for critical alerts is active; with the switch off (the default) and no ongoing alert, the app registers no background task. When you turn push on, it sends each hub the phone's push token, the provider (APNs or FCM), the APNs environment, your minimum severity and your notification content setting. Removing a hub in the app asks that hub to sign the phone out. Your hub stores the push token in plain text, because it has to hand it to the relay.
- **Apple or Google.** Only when you turn push on, the system gets a push token from Apple Push Notification service or Firebase Cloud Messaging. Android builds made without Firebase, which includes the released ones so far, cannot do this. In an Android build made with Firebase, the app turns off the Firebase library's automatic registration at start, so it registers with Firebase only when you turn push on (not verified on a device).
- **GitHub.** The update check, see [Update checks](#update-checks). Builds of the `store` channel never contact GitHub.
- **The push relay.** The app never talks to the relay. Your hub does, see [Push notifications through the relay](#push-notifications-through-the-relay).
- **Mail.** Only when you tap **Contact the author**, see [Contacting the author](#contacting-the-author).
- **Links** to GitHub, the website or a store open in your browser or store app when you tap them.

### No analytics or telemetry

The app contains no analytics, crash reporting, advertising or tracking SDKs, and does not use the advertising ID (its permission is blocked in the Android build). It uses no Expo service at run time: no over-the-air updates and no Expo push service. The project's build scripts run the Expo command-line tools with telemetry turned off (`EXPO_NO_TELEMETRY=1`). The camera is used only to scan the pairing QR code; nothing it sees is stored or sent. Face ID, Touch ID and fingerprints are checked by the system; the app only learns whether the check succeeded.

### App lock and screen capture

The optional app lock covers the app's screens until you pass Face ID, Touch ID, a fingerprint or the device passcode. While it is on, screenshots and screen recordings of the app are blocked, and the app switcher shows a blank or blurred image. It protects the screen, not the stored data: the tokens are not tied to biometrics and the offline cache is not encrypted. Notifications and widgets are outside the app: what they show is decided by the notification content setting, not by the lock, so with Full content banners and the lock screen show alert titles even while the app is locked. Not verified on a device.

### Removing your data

Removing a hub in the app deletes its tokens, its cached data and its widget data on the phone, and tries to sign the phone out at the hub; if the hub cannot be reached, the app tells you to revoke the phone in the web panel. Revoking the phone in the web panel under **Account → Phones** invalidates both of its tokens and deletes its push token on the hub. Uninstalling the app deletes its data, except Keychain entries on iPhone, which may remain until the phone is reset.

## Update checks

The hub and the app check `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` with a plain request whose only identifying header is `User-Agent: OmniViewPlus`. No device, user or server information is sent, and no cookies. The agents never contact GitHub on their own; they only do when you run `ovp-agent update`.

- The hub checks 5 minutes after it starts and then once a day. Turn it off with `OVP_UPDATE_CHECK=false`.
- The app checks when you press **Check for updates** and, unless you turn off **Check once a day when the app starts**, at most once a day when it starts. When a newer release has an Android APK, the check also downloads the release's `SHA256SUMS` and `SHA256SUMS.sig` to verify them. The APK itself is downloaded only when you press **Download and install**.
- Downloads come from GitHub or from a mirror you configure. The version check itself always goes to `api.github.com`.

## Push notifications through the relay

Push is off until you turn it on in the app, and it needs a hub with an `app` notification channel. The project runs no public relay, and v0.6.0 hubs have no built-in relay address. When an alert should reach a phone, your hub sends the relay, per message:

| Field | Content |
|---|---|
| `provider`, `token`, `env` | APNs or FCM, the phone's native push token, the APNs environment |
| `title` | Full: the alert title, at most 120 characters. Generic: `OmniViewPlus` |
| `body` | Full: the alert text (or the device name when the alert has none), at most 180 characters. Generic: a fixed "You have a new alert", in the language set for your account in the web panel (English if none is set) |
| `severity` | `info`, `warning` or `critical`; not sent with Generic |
| `data` | your hub's random instance id, the event (`fired`, `resolved`, `repeat`, `escalated`, `test` or `security`) and, for alerts, the alert id |
| `collapse_key` | `alert-<id>`, for alerts |

The notification content setting (Full or Generic) is chosen in the app and stored per phone on each hub; the hub applies it before anything leaves. Generic keeps the alert's text away from the relay, Apple and Google, but they still see which kind of event happened (for example a fired alert or a security event), on which hub (by its random instance id), the alert number, and when. Generic also sends no severity, so critical alerts are not delivered as time-sensitive notifications on iPhone or on the critical channel on Android.

The relay forwards each message to Apple Push Notification service or Firebase Cloud Messaging and keeps nothing: no database, no files. Its log line for each message contains only the time, the provider, the result, the provider's HTTP status and error code, and the first 8 characters of a hash of the push token, never titles, bodies, data or the push token itself. Other lines record the start and count rate-limited messages, without addresses or tokens. The one exception is a bug: if a request handler crashes, Go's HTTP server logs the sending hub's address and the crash value. Apple and Google process the notification to deliver it under their own privacy policies.

The relay does not authenticate who sends to it. Anyone who holds a phone's push token, which means the administrators of the hubs the phone is paired with and the operator of the relay a hub uses, can send that phone notifications with any text. The app shows such text as plain text and opens no link in it.

You can avoid the relay entirely by using an [ntfy, Bark or Telegram channel](https://tsix2019.github.io/omniviewplus/guide/alerts), or [run your own relay](https://tsix2019.github.io/omniviewplus/guide/mobile-app#running-your-own-relay).

## Hub features that send or collect more data

These features are part of the hub (from v0.7.0) and are all off until you set them up. The project still receives nothing. But with them, monitoring data leaves your machines, or the hub holds data about devices that are not yours.

### The MCP server

- An administrator turns it on. An AI client with a personal API token can then read device names, metrics, alerts, probes (names and targets, without credentials or query strings) and the needs-attention list. See [MCP server](https://tsix2019.github.io/omniviewplus/guide/mcp).
- What the client reads, it normally sends to its model provider as part of the conversation: for Claude Code and Claude Desktop that is Anthropic. That provider's privacy policy applies to it, not this one.
- With a custom connector in Claude Desktop, Anthropic's cloud connects to your hub itself, so the hub must be reachable from the internet.
- Kept out of every answer: API tokens, users and sessions, channel settings, device notes, machine fingerprints, IP and MAC addresses, the extra parameters of probes, system logs and per-client traffic.
- Every tool call is written to the hub's audit log.

### Periodic reports and notification channels

- Alerts go to the notification channels you set up, as before. A periodic report, once you create one, sends more on a schedule: device names, availability, alert counts, CPU, memory and disk figures, disks filling up, expiring certificates and domain names, and traffic. Email channels receive the full report, chat channels a short summary with a link to the panel. See [Periodic reports](https://tsix2019.github.io/omniviewplus/guide/reports).
- The providers behind those channels (your mail provider, Feishu, Telegram, Slack and the others) receive this and may store it. Their policies apply.
- `app` (phone push) channels never receive reports.

### Per-client traffic on OpenWrt routers

- When you turn it on, the router's agent reports the MAC address, IP address and host name of every device on the network, and how much each one transfers. These devices may belong to other people. Turn it on only if you are allowed to monitor them.
- The data stays on your hub. It is kept for 30 days by default (`OVP_RETENTION_CLIENTS`), and only operators and administrators see it.
- Masking hides only the last three parts of a MAC address in what the hub shows. Host names and IP addresses stay visible, and the database and every backup, S3 uploads included, keep the full addresses.
- It never appears on status pages, in the Prometheus export, through the MCP server, in the phone app or in reports. See [Per-client traffic](https://tsix2019.github.io/omniviewplus/guide/router-clients).

### System logs

- When an agent allows it (`OVP_SYSTEM_LOGS`), an operator can open a machine's system log. It passes from the agent through the hub to the browser and is not stored on the hub. Each opening is written to the audit log. System logs can contain personal data and secrets.

## Contacting the author

**Contact the author** in the app opens your mail app with a draft that contains the app version, the build channel, the system and its version and the device model. The same lines are shown on the About page before you tap. The draft never contains server addresses, tokens or monitoring data, and nothing is sent until you send it from your mail app. If no mail app is found, the address is copied to the clipboard. What you send is used only to answer you.

## Contact

[tsix2019@gmail.com](mailto:tsix2019@gmail.com)

Changes to this policy are tracked in the repository history.
