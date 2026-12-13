# Mobile app: releasing it

How the release workflow builds, signs and publishes the mobile app
(`mobile/`, phase 4), and what the maintainer has to set up for it. The
secrets it needs are listed only in [release-secrets.md](release-secrets.md);
this page links there. Push (Firebase, the relay, an Apple developer
account) is optional and not needed for the APK; the checks to make on a
phone before you announce a release are at the end of this page.

**Not verified.** None of this has run yet: no tag has been pushed since the
mobile jobs were written, and nobody has built the app with Gradle or Xcode
(phase 4 user decision 2). The checklist for the first run is
[docs/verification/p4-release.md](../verification/p4-release.md).

## What you have to do, and what happens if you don't

Everything on this list is done by the maintainer, by hand. Nothing in the
repository creates a key, a keystore or an account for you, and the release
workflow never does either. The decision numbers (P4-a to P4-v) are listed
in appendix A of the
[phase 4 spec](../superpowers/specs/2026-12-10-phase-4-mobile-spec.md#附录-a实施中的决定p4-ap4-v).

| Step | Needed for v0.6.0? | Without it |
|---|---|---|
| [Android keystore](#setting-up-android-signing-once) and its pinned certificate `mobile/release-cert.sha256` (P4-a) | Only if the release is to have an app | The pin stays all zeros: the release has no APK and no IPA (`::warning::Mobile app skipped`); the hub and the agents are released as usual. |
| The four `OVP_ANDROID_*` secrets of the environment `release` ([release-secrets.md](release-secrets.md)) | With the pin | A tag whose pin is set but whose secrets are missing stays a draft. |
| [Pins for the Android build tools](#pinning-the-android-build-tools-after-the-first-release) `mobile/android-build-tools.sha256` (P4-v) | After the first release with an app | The signing job prints the hashes and a warning but does not check them. |
| The release signing key `OVP_RELEASE_SIGNING_KEY` ([CONTRIBUTING.md, "The release signing key"](../../CONTRIBUTING.md)) and its public key, which goes into `internal/ghrelease/pubkey.go`; `pnpm --dir mobile gen:meta` then writes it to `mobile/src/config/meta.ts` (`releasePublicKey`, currently the all-zeros placeholder) | **Yes, for every release**, with or without the app | No release at all: the release workflow runs `relsign check` first, and it fails unless the secret's public half equals the key in `pubkey.go`. While that is the all-zeros placeholder, neither the hub, the agents nor the app can be published (and the app would offer no install, only the link to the release page). |
| [Firebase](#firebase-optional) (P4-c, P4-u) | No | Android has no native push and the app hides the push switch. |
| [A push relay](#push-relay-optional) (`deploy/RELAY.md`) | No | The `app` notification channel is unavailable; ntfy, Bark and Telegram work as before. **The project runs no public relay.** |
| An Apple developer account and `OVP_IOS_PUSH=1` ([iOS push builds](#ios-push-builds-ovp_ios_push1), P4-r) | No | The IPA has no push and no Live Activity; it is sideloaded with a free Apple ID. |
| Apple and Google Play developer accounts | No, later | The `store` channel is only built to check it. |

The acceptance criterion "a push arrives within 30 s after the app was
killed" needs a relay, Firebase and (for iPhone) a paid Apple team, none of
which exists for v0.6.0. It stays **not verified** until the checklist in
[docs/verification/p4-relay.md](../verification/p4-relay.md) has been done.

## What a release contains

`mobile/release-cert.sha256` in the tag decides (decision P4-a). It holds
one line: the SHA-256 of the certificate the release APK must be signed
with, 64 lowercase hex digits.

| Pin | Release |
|---|---|
| All zeros (the placeholder; v0.6.0 has no keystore yet) | No app. The `gate` job of `mobile.yml` prints `::warning::Mobile app skipped` and every other mobile job is skipped. The hub and the agents are released as usual. |
| Set | `OmniViewPlus_<version>_android.apk` and `OmniViewPlus_<version>_ios_unsigned.ipa` are required. If either build fails, or the APK is signed with any other certificate, the publish job does not run and the release stays a draft. |
| Anything else (uppercase, a missing digit, two lines, CRLF) | The `gate` job fails, in pull requests too. A typo never skips the app. |

Pre-releases (`v0.6.0-rc.1`) get the app as well. The rc and the final
release have the same Android `versionCode`; whether an rc build installs
over itself as the final one is on the device checklist.

When the pin is set, the release workflow:

1. runs the app's checks (`mobile.yml` job `check`);
2. builds the `direct` channel's release APK **unsigned**
   (`OVP_ANDROID_UNSIGNED_RELEASE=1`, see `mobile/plugins/withReleaseSigning.js`)
   in a job that has no secrets and restores no cache;
3. signs it in the job `android-sign`, which is the only job with the
   keystore. That job runs no npm, pnpm, Expo or Gradle code: it checks the
   unsigned APK against the build job's digest, installs a pinned version
   of the Android build tools with the runner's `sdkmanager` (which checks
   the package against Google's repository), checks those files against the
   SHA-256 pinned in `mobile/android-build-tools.sha256` before any of them
   runs (decision P4-v, "Pinning the Android build tools" below), and
   runs only `zipalign` and `apksigner`. The passwords reach `apksigner`
   through the environment
   (`--ks-pass env:...`), and the keystore is a file only during that one
   step. `apksigner verify --print-certs` must then show exactly one signer
   whose certificate SHA-256 is the pin (`scripts/mobile-release.sh
   apk-cert`). This is the same separation of build and key as the OpenWrt
   signing container (decision P3-w);
4. archives the iOS app without signing on macOS, signs it ad hoc with the
   entitlements `expo prebuild` wrote, and checks the final entitlements of
   the app and of the widget extension: the App Group
   `group.com.tsix2019.omniviewplus` is there, `aps-environment` and the
   time-sensitive entitlement are not (decisions P4-b, P4-r). The ad hoc
   signature only carries the entitlements; users sign the IPA again with
   their own Apple ID (AltStore, Sideloadly, Xcode). That is why the file is
   still called `_ios_unsigned.ipa`;
5. in the `publish` job, appends the two `"<sha256>  <name>"` lines to
   `SHA256SUMS` after the OpenWrt lines, signs it again with
   `OVP_RELEASE_SIGNING_KEY`, uploads the APK, the IPA, `SHA256SUMS` and its
   signature to the draft, and verifies everything it downloads back
   (`scripts/release-publish.sh`). GoReleaser's own lines stay
   `GORELEASER_SUMS` (28).

The app's update check (direct channel) trusts an APK only if
`SHA256SUMS.sig` verifies against the public key built into the app (the
same key as `internal/ghrelease/pubkey.go`, see "The release signing key" in
[CONTRIBUTING.md](../../CONTRIBUTING.md)) and the APK's SHA-256 is its line
in `SHA256SUMS`. While that key is the all-zeros placeholder, the app offers
no install at all, only the link to the release page.

## Setting up Android signing (once)

Do these steps in this order. If the pin is committed before the secrets
exist, the next tag stays a draft (`Align and sign` fails with "is not set
in the environment").

1. Create the keystore on your own machine and keep an offline backup of it
   and of its password. If it is lost, no later APK can update an installed
   app: every user has to uninstall it (losing the app's data) and install
   the new one.

   ```sh
   keytool -genkeypair -v -storetype PKCS12 -keystore omniviewplus-release.keystore \
     -alias ovp-release-key -keyalg RSA -keysize 4096 -validity 36500
   ```

   With PKCS12 the key password is the store password. Use a long random
   password (for example `openssl rand -base64 24`) and the alias
   `ovp-release-key`. GitHub hides every secret's value in the logs, and drops
   a job output that contains one: if the alias or a password were part of
   the line `<sha256>  OmniViewPlus_<version>_android.apk` (a short password
   can be a run of hex digits), the APK's line would never reach the publish
   job and every release would stay a draft. That fails safe, but it is
   avoided by a password nobody would find in that line, and an alias that is
   not part of that line (not `omniviewplus` in any case, `android` or a
   version).

2. Store the keystore and its passwords as the four `OVP_ANDROID_*` secrets
   of the environment `release`, with the commands in
   [release-secrets.md](release-secrets.md) (one-time setup, step 3). Never
   store them as repository secrets, and never commit the keystore
   (`mobile/.gitignore` ignores `*.keystore` and `*.jks`).

3. Pin its certificate. The certificate SHA-256 that `apksigner` prints is
   the SHA-256 of the certificate in DER form, which `keytool -exportcert`
   writes:

   ```sh
   keytool -exportcert -keystore omniviewplus-release.keystore -alias ovp-release-key |
     sha256sum | cut -d ' ' -f 1 >mobile/release-cert.sha256
   ```

   (macOS: `shasum -a 256` instead of `sha256sum`.) The file must be that
   one line of lowercase hex and a newline. Commit it in a pull request; the
   `gate` job of `mobile.yml` checks its form there. The certificate is
   public (anyone can read it from the APK), so the pin is not a secret.

From the next tag on, every release has the APK and the IPA.

### Replacing the keystore

Only if the old one leaked or is lost: installed apps cannot be updated by an
APK signed with another key. Make a new keystore (step 1), replace the four
secrets (step 2), commit the new pin (step 3), and say in the release notes
that users have to uninstall the app and install the new APK. If the old key
leaked, also publish a security advisory: anyone with it could sign an APK
that installs over the app (it would still fail the app's own update check,
which needs the release signing key, but users can sideload it by hand).

## Firebase (optional)

v0.6.0 is released without Firebase (decisions P4-c, P4-u): the APK has no
FCM and the app hides push. No Firebase secret exists, and the release jobs
read none. Even a build that has FCM does not register with Google until the
user turns push on in the app: the build sets
`firebase_messaging_auto_init_enabled=false` (P4-u).

If you want Android push later:

1. Create a Firebase project and add an Android app with the package name
   `com.tsix2019.omniviewplus`.
2. Download `google-services.json`. It goes into the build of the app. The
   file ends up in every APK and is public anyway, but the unsigned build job
   (`android-release`) runs npm and Gradle code, so how the file is stored
   and passed to it is a change to `mobile.yml` and to
   [release-secrets.md](release-secrets.md), made in a reviewed pull
   request. Nothing reads such a file today.
3. Project settings, Service accounts, generate a private key. That JSON file
   is for the relay (`FCM_SERVICE_ACCOUNT_FILE`, see `deploy/RELAY.md`).
   Never commit it, never put it in a workflow.

## Push relay (optional)

The project runs **no public relay**: a release hub's built-in relay address
(`meta.PushRelayURL`, the variable `OVP_PUSH_RELAY_URL`) is empty. The `app`
notification channel then works only where a hub administrator enters a relay
address, and the mobile app hides its push switch when no signed-in hub has
one. Anyone can run their own relay: [deploy/RELAY.md](../../deploy/RELAY.md)
describes the container, the credentials (APNs key, FCM service account), the
rate limits and the residual risk of an unauthenticated relay (P4-d).

If you run one for the project:

1. Deploy it as in `deploy/RELAY.md`.
2. Set the variable `OVP_PUSH_RELAY_URL` in the **Variables of the GitHub
   Environment `release`** (not a repository variable; see
   [release-secrets.md](release-secrets.md)) to its HTTPS base URL, before you
   tag. Do not change it between the draft and the publish.
3. Do the real-delivery checks in
   [docs/verification/p4-relay.md](../verification/p4-relay.md).

## Apple developer account (optional)

With a paid team you can build an iPhone app that has push and Live
Activities (see the next section) and give the relay an APNs key
(`APNS_KEY_FILE`, `APNS_KEY_ID`, `APNS_TEAM_ID`, `APNS_TOPIC=com.tsix2019.omniviewplus`).
Without one, the published unsigned IPA is still released, and users sign it
themselves with a free Apple ID; the app tells them that this has no native
push. Whether a free personal team can sign the App Group the home screen
widgets need is not verified: see "Free-signing test" below.

## iOS push builds (`OVP_IOS_PUSH=1`)

The published IPA never has push: it is built without `OVP_IOS_PUSH`, so it
has neither `aps-environment` nor the time-sensitive entitlement, which a
free personal team cannot sign (P4-r), and the workflow fails if either
appears. A maintainer (or anyone) with a paid Apple developer team and a
relay holding an APNs key of that team can build a push-capable app
themselves:

```sh
cd mobile
OVP_IOS_PUSH=1 OVP_APS_ENV=production npx expo prebuild --platform ios --clean
```

then sign it in Xcode with that team. `OVP_APS_ENV` is `development`
(default) or `production` and is used only with `OVP_IOS_PUSH=1`; any other
value of either variable stops the build. The release workflow never sets
them. See the build variables on the site's mobile app page
(`site/guide/mobile-app.md`).

## Pinning the Android build tools (after the first release)

The signing job (`android-sign`) installs the Android build tools with the
runner's `sdkmanager` and runs only files from them: `apksigner` (the wrapper
script), `lib/apksigner.jar`, `zipalign` and `lib64/libc++.so`. Decision
P4-v pins those four files by SHA-256 in `mobile/android-build-tools.sha256`,
one line `<sha256>  <path>` each (the form `sha256sum -c` reads, paths below
the build-tools directory). Nobody has downloaded the tools to compute the
hashes in advance, so the file starts with 64 zeros on every line.

- **All zeros (now):** the job checks the form of the file, prints the four
  lines with the hashes of the files it just installed and a `::warning::`.
  It does not fail.
- **After the first release with an app:**
  1. Read the printed lines in the log of the step "Check the build tools
     against their pinned hashes" of `Sign the Android release`. Trust them
     only if that run's APK is the one you then install and test (the tools
     come from Google through `sdkmanager`, which checks the package, but the
     pin is only as good as that first run).
  2. If you can, compare the four hashes with a second source: the same
     package installed with `sdkmanager "build-tools;36.0.0"` on your own
     machine.
  3. Commit them, exactly as printed, as `mobile/android-build-tools.sha256`.
     A file that is partly zero, or has a missing or an extra line, fails
     the `gate` job of the pull request.
- **Set:** the job runs the equivalent of `sha256sum -c` before it signs; a
  changed or missing file fails the job and the release stays a draft.
- **Changing the build-tools version** (`BUILD_TOOLS` in `mobile.yml`) changes
  every hash: put the zeros back in the same pull request, release once, and
  paste the new hashes as above.

### The Maestro CLI of the smoke test

The pull request smoke test (`mobile.yml` job `e2e`) downloads the Maestro
CLI (`maestro.zip` of the release `cli-2.13.0`, `MAESTRO_VERSION` in
`mobile.yml`) and runs it on a runner with no secrets. It is pinned the same
way, in `mobile/maestro-cli.sha256` (one line `<sha256>  maestro.zip`), which
also starts as zeros. While it is zeros, the step "Download and check the
Maestro CLI" prints the line to commit and a `::warning::`; compare the hash
with the zip on the Maestro release page if you can, and commit it. Once set,
a different zip fails the job before it is unpacked. A new `MAESTRO_VERSION`
needs the zeros back and a new pin.

## Where the app downloads updates from

The update check asks only
`https://api.github.com/repos/tsix2019/omniviewplus/releases/latest`. The
downloads (`SHA256SUMS`, its signature and the APK) follow redirects only to
these hosts, in `mobile/src/update/hosts.ts`:

- `github.com` (the release download links),
- `objects.githubusercontent.com` and `release-assets.githubusercontent.com`
  (where GitHub stores release files),
- and the origin of the download mirror a user set on the About page.

A redirect anywhere else fails the download. If GitHub moves release
storage to another host, add it to that list in a release; until users have
that release, the in-app update fails for them and they install the new APK
from the release page by hand. Say so in the release notes.

## Trusting user-installed CAs (Android)

Decision P4-t: the Android app trusts the certificate authorities that the
user installed on the phone, as well as the system's, so a hub with a
self-signed or internal CA works (since Android 7 an app has to say so in its
network security config). `mobile/plugins/withAndroidNetworkSecurity.js` writes
`res/xml/ovp_network_security_config.xml`: one `<base-config>`, trust anchors
`system` and `user`, no per-domain rules, no pinning, no `debug-overrides`.
Plain `http://` is decided only by `usesCleartextTraffic`, as before. There is
no switch that ignores certificate errors.

The risk to say in the release notes and to users: this is a setting of the
whole app, not of one hub. Any CA installed on the phone, including one that
a company's device management put there, can read the app's HTTPS traffic and
the tokens in it. That includes hubs whose certificate comes from a public
CA. Users should install only CAs they control. (Before v0.6.0 on Android 7
and later, the app did not trust user CAs at all.)

`pnpm check:manifest` checks the generated manifest and the file. If the
manifest already has a `networkSecurityConfig` that is not ours (another
plugin or a future template set it), the plugin fails `expo prebuild` with a
message naming it instead of replacing it: merge the two configs by hand.

## Donation and store links

`mobile/src/config/links.ts` holds `DONATE_LINKS` (shown only in the direct
channel; empty until the project has a sponsorship channel, and then the About
page shows no donation block) and `STORE_URLS` (empty until the app is
listed; the store channel then shows no "go to the store" button). Edit them
in a normal pull request.

## Free-signing test (needs a Mac)

The default iOS build is already the free-signing configuration: it has the
App Group the widgets need and neither push nor time-sensitive entitlements
(P4-r). There is no variable for it; `OVP_IOS_PERSONAL_TEAM`, which older
plans mention, does not exist. With a Mac, Xcode and a free Apple ID:

```sh
cd mobile
EXPO_NO_TELEMETRY=1 npx expo prebuild --platform ios --clean
open ios/OmniViewPlus.xcworkspace
```

In Xcode choose your personal team for the app target and for the widget
extension target and run on a device. Record whether signing succeeded with
the App Group on both targets, and whether the three widgets show data after
you add a server. Then replace the widgets bullet in the iPhone section of
`site/guide/mobile-app.md` and `site/zh/guide/mobile-app.md` with
`**Verified on <device and iOS version>.**` or the matching "does not work"
sentence, and update the page's `## Verification status` section to match.
`site/scripts/check-docs.mjs` (check 8) validates only that section, not the
iPhone bullet, so keep the two consistent by hand. Without a Mac the sentence
stays as it is: it says "not verified".

## Device checks before you announce a release

Use an Android 12 or later phone with the release APK and, if you can, an
iPhone. Write the results into the release pull request, and fill in the
three checklists, which have the step-by-step versions of everything below:

- [docs/verification/p4-app.md](../verification/p4-app.md): the app on a
  phone or emulator;
- [docs/verification/p4-release.md](../verification/p4-release.md): the first
  run of the CI and release jobs;
- [docs/verification/p4-relay.md](../verification/p4-relay.md): real push
  delivery (only with a relay).

| # | Check (phase 4 spec, section 14) | How |
|---|---|---|
| 1 | Install the APK, pair by QR code, see the overview within 30 s. With Firebase and a relay: a push arrives within 30 s while the app is killed | Swipe the app away, trigger an alert (stop an agent), time the notification. The push half is not possible for v0.6.0 (no relay) |
| 2 | With the `app` channel off, ntfy or Bark still deliver | Disable the channel in the web panel, trigger an alert |
| 3 | iOS 26: system glass tab bar and cards; iOS 18 and Android 12: fallbacks; Reduce Transparency: opaque | Look |
| 4 | Revoke the phone in the web panel: the next request signs the app out of that hub; widgets ask to sign in again | Revoke, reopen the app |
| 5 | The direct APK finds, downloads, verifies and installs a newer version; a tampered APK is refused | Install the previous release, check for updates; then serve a modified APK through a mirror and expect the checksum error |
| 6 | The store build has no update entry, no donation links and no `REQUEST_INSTALL_PACKAGES` | The `check` job's manifest check and the About tests; optionally install a store build |
| 7 | "Contact the author" opens a mail to tsix2019@gmail.com with no server address or token | Open it and read the draft |
| 8 | The relay's logs contain no alert title or body | `docker logs` after a push (only with a relay) |
| 9 | Switching between Chinese and English leaves no untranslated text | Settings, Language |
| 10 | The merged release manifest has only the allowed permissions: Gradle merges in more from Firebase and WorkManager | `aapt2 dump permissions` on the unsigned APK; checklist section 21 |
| 11 | A hub with a self-signed or internal CA works on Android, and plain `http://` behaves as before | Checklist section 29 |
| 12 | A `-rc` build installs over a release of the same `versionCode`, and the final release installs over the rc | Sideload both |

After the first release that has an app, check the published files:

```sh
V=<the new version, without the v>
gh release download "v$V" --repo tsix2019/omniviewplus --dir "$(mktemp -d)" \
  --pattern SHA256SUMS --pattern SHA256SUMS.sig --pattern "OmniViewPlus_*"
```

then, in that directory, `go run ./internal/ghrelease/cmd/relsign verify -in
SHA256SUMS -sig SHA256SUMS.sig` (from the repository root, with the paths
filled in) and `grep OmniViewPlus_ SHA256SUMS | sha256sum -c -`. Both
`OmniViewPlus_<V>_android.apk: OK` and `OmniViewPlus_<V>_ios_unsigned.ipa: OK`
must appear. (Do the download of a draft release only when you own it; the
workflow itself already verifies these files before it publishes.)

## Checks before a release

- The real release public key is in `internal/ghrelease/pubkey.go` (not the
  all-zeros placeholder), and `pnpm --dir mobile gen:meta` was run in the
  same pull request, so `mobile/src/config/meta.ts` matches it. Without the
  key, `relsign check` stops every release; with a stale `meta.ts`, the
  `check:meta` step of the mobile `check` job fails.
- `mobile/release-cert.sha256` holds the pin you expect (or zeros, if the
  release is to have no app).
- `mobile/android-build-tools.sha256` holds the hashes of the build tools
  `BUILD_TOOLS` in `mobile.yml` names (or zeros, before the first release).
- `gh secret list --env release --repo tsix2019/omniviewplus` lists the four
  `OVP_ANDROID_*` names (only if the pin is set).
- After the first release with the app, fill in
  [docs/verification/p4-release.md](../verification/p4-release.md).
