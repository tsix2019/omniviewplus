# Mobile app: releasing it

How the release workflow builds, signs and publishes the mobile app
(`mobile/`, phase 4), and what the maintainer has to set up for it. The
secrets it needs are listed only in [release-secrets.md](release-secrets.md);
this page links there. Push (Firebase, the relay, an Apple developer
account) and the device checks before an announcement are separate steps
(phase 4 plan 4, Task 16) and are not needed for the APK.

**Not verified.** None of this has run yet: no tag has been pushed since the
mobile jobs were written, and nobody has built the app with Gradle or Xcode
(phase 4 user decision 2). The checklist for the first run is
[docs/verification/p4-release.md](../verification/p4-release.md).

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
   the package against Google's repository), and runs only `zipalign` and
   `apksigner`. The passwords reach `apksigner` through the environment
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
     -alias omniviewplus -keyalg RSA -keysize 4096 -validity 36500
   ```

   With PKCS12 the key password is the store password.

2. Store the keystore and its passwords as the four `OVP_ANDROID_*` secrets
   of the environment `release`, with the commands in
   [release-secrets.md](release-secrets.md) (one-time setup, step 3). Never
   store them as repository secrets, and never commit the keystore
   (`mobile/.gitignore` ignores `*.keystore` and `*.jks`).

3. Pin its certificate. The certificate SHA-256 that `apksigner` prints is
   the SHA-256 of the certificate in DER form, which `keytool -exportcert`
   writes:

   ```sh
   keytool -exportcert -keystore omniviewplus-release.keystore -alias omniviewplus |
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

## Firebase

v0.6.0 is released without Firebase (decision P4-c): the APK has no FCM and
the app hides push. No Firebase secret exists, and the release jobs read
none. Adding FCM later means putting a `google-services.json` into the
unsigned build job (`android-release`), which runs npm and Gradle code; the
file ends up in every APK and is public anyway, but how it is stored and
passed to that job is a change to `mobile.yml` and to
[release-secrets.md](release-secrets.md), made together with the relay
setup (Task 16).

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

## Checks before a release

- `mobile/release-cert.sha256` holds the pin you expect (or zeros, if the
  release is to have no app).
- `gh secret list --env release --repo tsix2019/omniviewplus` lists the four
  `OVP_ANDROID_*` names (only if the pin is set).
- After the first release with the app, fill in
  [docs/verification/p4-release.md](../verification/p4-release.md).
