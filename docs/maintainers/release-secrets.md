# Release secrets

Every secret the workflows use, where it lives and which jobs can read it
(decision P3-ab). `GITHUB_TOKEN` is not in this list: GitHub makes it for each
job, and each job's `permissions:` decide what it can do.

| Secret | Where it lives | Read by | What it is |
|---|---|---|---|
| `OVP_RELEASE_SIGNING_KEY` | environment `release` | `release.yml`: `release` (relsign check, GoReleaser's "Build, sign and upload"), `publish` (relsign check, "Sign the new SHA256SUMS") | Ed25519 private seed that signs `SHA256SUMS`. Every hub and agent self-update, `install-hub.sh`, the Proxmox VE script and the phone app's update check trust it. See CONTRIBUTING.md, "The release signing key". |
| `OVP_OPENWRT_USIGN_KEY` | environment `release` | `release.yml`: `openwrt-prepare` (`check-keys.sh`), the 24.10 legs of `openwrt-build` (SDK build step, as `KEY_BUILD`) | usign secret key of the OpenWrt 24.10 feed. See openwrt-feed.md. |
| `OVP_OPENWRT_APK_KEY` | environment `release` | `release.yml`: `openwrt-prepare` (`check-keys.sh`), the 25.12 legs of `openwrt-build` (SDK build step, as `PRIVATE_KEY`) | EC P-256 private key of the OpenWrt 25.12 feed. See openwrt-feed.md. |
| `OVP_PKG_REPO_TOKEN` | environment `release` | `release.yml`: `packages`, its push step only | Fine-grained token, Contents: Read and write on `tsix2019/omniviewplus-packages` only. See package-managers.md. |
| `OVP_ANDROID_KEYSTORE_BASE64` | environment `release` | `mobile.yml` (called by `release.yml`'s `mobile` job): `android-sign`, its "Align and sign" step only | The Android release keystore (PKCS12), base64 on one line. Signs the APK; its certificate must be the one pinned in `mobile/release-cert.sha256`. See mobile.md. |
| `OVP_ANDROID_KEYSTORE_PASSWORD` | environment `release` | as `OVP_ANDROID_KEYSTORE_BASE64` | The keystore's password. Reaches `apksigner` as `--ks-pass env:...`, never as an argument. A long random value: GitHub drops a job output that contains a secret, so a password that is part of the APK's `<sha256>  <name>` line would keep every release a draft (mobile.md). |
| `OVP_ANDROID_KEY_ALIAS` | environment `release` | as `OVP_ANDROID_KEYSTORE_BASE64` | The key's alias in the keystore (`ovp-release-key` in mobile.md). Not part of the APK's line (not `omniviewplus` in any case, `android` or a version), for the same reason as the password. |
| `OVP_ANDROID_KEY_PASSWORD` | environment `release` | as `OVP_ANDROID_KEYSTORE_BASE64` | The key's password (for PKCS12, the keystore's password). |
| `RELEASE_PLEASE_TOKEN` | repository secret | `release-please.yml` | Fine-grained token on this repository only (Contents, Pull requests and Issues: Read and write). Tags that `GITHUB_TOKEN` creates start no workflow, so release-please needs it for its tags to start `release.yml`. It runs on pushes to `main`, so it cannot live in the tag-only `release` environment. Until it is set, the workflow only prints a notice. |

No other secret exists. `nas.yml`, `openwrt.yml`, `ci.yml` and `site.yml` use
none (`nas.yml` gets no `secrets: inherit`), and pull requests never reach a
secret. `mobile.yml` gets no `secrets: inherit` either: only its
`android-sign` job reads the four `OVP_ANDROID_*` secrets, by declaring
`environment: release` itself, and that job runs only in a release (and
only when `mobile/release-cert.sha256` is set, mobile.md). It runs no npm or
Gradle code. While the pin is all zeros, no job reads these secrets and they
need not exist. There is no Firebase secret (`OVP_GOOGLE_SERVICES_JSON_BASE64`
in the phase 4 plan): v0.6.0 has no FCM (decision P4-c, mobile.md).

## Variables

Variables are not secrets: anyone can read them in the workflow logs and in
the binaries they end up in.

| Variable | Where it lives | Read by | What it is |
|---|---|---|---|
| `OVP_PUSH_RELAY_URL` | Variables of the GitHub Environment `release` (an environment variable, not a repository variable). **Do not define a repository or organization variable with this name:** `${{ vars.OVP_PUSH_RELAY_URL }}` falls back to one when the environment has none, which would silently build that address into `ovp-hub` | `release.yml`: `release`, GoReleaser's "Build, sign and upload" (step-level `env:`), which injects it into `ovp-hub` only (an `-X` on the `id: hub` build), never into `ovp-agent` | The hub's built-in push relay address for the `app` channel (`meta.PushRelayURL`). **Unset for v0.6.0:** the project does not run a public relay, so the built-in address is empty and the `app` channel works only where an administrator enters a relay. If it is set later, set it before tagging and do not change it between the draft and the publish: a re-run would build a hub that differs from the signed `SHA256SUMS`. See deploy/RELAY.md. |

## Why an environment

A repository secret can be read by any workflow that someone with write
access pushes to any branch. An environment secret can be read only by jobs
that declare the environment, and the `release` environment admits only runs
for `v*` tags. So the signing keys, the Android keystore and the
side-repository token are readable only by the release workflow of a tag,
and only in the jobs that name `environment: release`: `release`,
`openwrt-prepare`, `openwrt-build`, `publish`, `packages` and `chart` in
`release.yml` (`chart` uses no secret; it runs there so that its
`packages: write` token is used only for tags), and `android-sign` in
`mobile.yml`, which `release.yml` calls. Inside those jobs, each secret is
still given only to the steps listed above, in step-level `env:`.

A tag is still a write-access action. Protect `v*` tags as well (step 2
below), so that only maintainers can start a release.

## One-time setup, or moving from repository secrets

Do this before the first release with real keys. If the keys were stored as
repository secrets by an older setup, this moves them.

1. Create the `release` environment: repository Settings, Environments, New
   environment, name `release`. Under "Deployment branches and tags", choose
   "Selected branches and tags" and add one rule of type Tag with the pattern
   `v*`. Add no branch rule. Leave "Required reviewers" off: `openwrt-build`
   runs 16 jobs in the environment, and each one would wait for its own
   approval. (A release that should wait for a person needs a separate
   publish gate, which the workflow does not have.)
2. Protect the release tags: Settings, Rules, Rulesets, New tag ruleset.
   Target `v*`, restrict creation, update and deletion, and add only the
   maintainers and the release-please token's owner to the bypass list.
3. Store each secret in the environment. `gh secret set` prompts for the value
   or reads it from standard input, so it stays out of your shell history:

   ```sh
   gh secret set OVP_RELEASE_SIGNING_KEY --env release --repo tsix2019/omniviewplus
   gh secret set OVP_OPENWRT_USIGN_KEY --env release --repo tsix2019/omniviewplus < ~/ovp-feed-keys/key-build
   gh secret set OVP_OPENWRT_APK_KEY --env release --repo tsix2019/omniviewplus < ~/ovp-feed-keys/private-key.pem
   gh secret set OVP_PKG_REPO_TOKEN --env release --repo tsix2019/omniviewplus
   gh secret list --env release --repo tsix2019/omniviewplus
   ```

   The last command must list all four names. GitHub never shows a secret
   again: when moving, take the values from your offline backup, not from
   GitHub.

   Once there is an Android release keystore (mobile.md; not needed while
   `mobile/release-cert.sha256` is all zeros), add its four secrets the same
   way. `base64 -w0` (macOS: `base64 -i FILE`) puts the keystore on one
   line; the pipe keeps it out of your shell history and out of a file:

   ```sh
   base64 -w0 omniviewplus-release.keystore | gh secret set OVP_ANDROID_KEYSTORE_BASE64 --env release --repo tsix2019/omniviewplus
   gh secret set OVP_ANDROID_KEYSTORE_PASSWORD --env release --repo tsix2019/omniviewplus
   gh secret set OVP_ANDROID_KEY_ALIAS --env release --repo tsix2019/omniviewplus
   gh secret set OVP_ANDROID_KEY_PASSWORD --env release --repo tsix2019/omniviewplus
   gh secret list --env release --repo tsix2019/omniviewplus
   ```

   The list then has eight names. Set the secrets before committing the
   pin: a tag whose pin is set but whose secrets are missing stays a draft.
4. Delete the repository secrets of the same names, so that no workflow on a
   branch can read them:

   ```sh
   gh secret list --repo tsix2019/omniviewplus
   gh secret delete OVP_RELEASE_SIGNING_KEY --repo tsix2019/omniviewplus
   gh secret delete OVP_OPENWRT_USIGN_KEY --repo tsix2019/omniviewplus
   gh secret delete OVP_OPENWRT_APK_KEY --repo tsix2019/omniviewplus
   gh secret delete OVP_PKG_REPO_TOKEN --repo tsix2019/omniviewplus
   ```

   Afterwards `gh secret list --repo tsix2019/omniviewplus` lists only
   `RELEASE_PLEASE_TOKEN`. (A repository secret of the same name would also
   be shadowed by the environment's inside the release jobs, but every other
   workflow could still read it.)

## Rotating or replacing a secret

Run the `gh secret set ... --env release` command again with the new value.
For the signing keys, follow the rotation steps of their own documents first
(new public keys and pins have to be committed and released): CONTRIBUTING.md
for the release key, openwrt-feed.md for the feed keys, mobile.md
("Replacing the keystore") for the Android keystore, whose replacement
forces every user to reinstall the app. For a leaked feed
key, follow "If a private key leaks" in openwrt-feed.md. A leaked release key
needs the same urgency: make a new key as in CONTRIBUTING.md, replace the
secret, release with the new public key, and publish a security advisory
with the steps users have to take.
