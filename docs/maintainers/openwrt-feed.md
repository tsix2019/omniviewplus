# OpenWrt package feed: keys and secrets

The OpenWrt packages (`omniviewplus-agent`, `luci-app-omniviewplus`) are served
from a signed package feed under <https://tsix2019.github.io/omniviewplus/openwrt/>.
`.github/workflows/openwrt.yml` builds and signs it for every release.

| Feed | Package manager | Signature | Private key (secret) | Public key |
|---|---|---|---|---|
| `openwrt/24.10/<arch>/` | opkg (`.ipk`) | usign (Ed25519) over `Packages` | `OVP_OPENWRT_USIGN_KEY` | `packaging/openwrt/keys/omniviewplus-usign.pub` |
| `openwrt/25.12/<arch>/` | apk (`.apk`) | EC P-256, inside `packages.adb` | `OVP_OPENWRT_APK_KEY` | `packaging/openwrt/keys/omniviewplus-apk.pem` |

The feed root serves both public keys. `hub/installer/install.sh` pins them by
the SHA-256 of the key files: `FEED_USIGN_SHA256` and `FEED_APK_SHA256`. A
router that is offered any other key refuses the feed. The usign fingerprint
(the 16 hex digits `usign -F` prints) is not a pin: usign fills it with random
bytes, and anyone can copy it into a key of their own. It only names the key
file in `/etc/opkg/keys/`.

While a pin is all zeros (the placeholder), install.sh does not use the feed:
OpenWrt routers get the plain binary, and `--feed-url` stops with an error.
The hub serves the install.sh it was built with, so routers start using the
feed with the first release after the pins are set.

## Scripts

All three live in `packaging/openwrt/scripts/`.

| Script | What it does |
|---|---|
| `gen-keys.sh OUTDIR` | Makes both key pairs: `key-build` and `omniviewplus-usign.pub` (usign), `private-key.pem` and `omniviewplus-apk.pem` (EC P-256). |
| `pins.sh print` | Prints the two install.sh lines to replace and the values to put in their place, computed from the files in `packaging/openwrt/keys/`, and what `sha256sum` prints for the installed keys on a router. |
| `pins.sh check` | Fails unless install.sh pins exactly the key files in `packaging/openwrt/keys/`. `test.sh` runs it once those files exist. |
| `check-keys.sh` | Fails unless the secrets, given as the environment variables `OVP_OPENWRT_USIGN_KEY` and `OVP_OPENWRT_APK_KEY`, belong to the committed public keys, and runs `pins.sh check`. |

`gen-keys.sh` and `check-keys.sh` need Docker and openssl. usign comes from
the OpenWrt SDK image pinned by tag and digest in both scripts (the program the
SDK signs the feed with); the EC key is made with the openssl commands the
OpenWrt build system uses for its own apk key. `OVP_SDK_IMAGE` overrides the
image. To move to a newer SDK image, change the default in both scripts
(`test.sh` checks that they agree).

How the scripts keep the private keys private:

- `gen-keys.sh` writes the private keys only to OUTDIR, as new files of mode
  0600; it never overwrites a file and never prints a key. It refuses an
  OUTDIR inside this repository or inside any other git work tree. usign
  writes its secret key to standard output, straight into `OUTDIR/key-build`,
  from a container without network, with a read-only root file system and no
  container log.
- `check-keys.sh` writes neither key to disk. It pipes the apk key into
  openssl, and the usign key into usign in the same kind of container, where
  usign signs a test message that it then verifies with the committed public
  key.
- `.gitignore` lists `key-build`, `private-key.pem` and `*.sec`.

## One-time setup (maintainer only)

Do this once, on a trusted Linux or macOS machine with Docker and openssl, from
a clean checkout of the repository. Keep the key directory outside the
repository; `gen-keys.sh` refuses anything else.

1. Make the keys and copy the two public keys into the repository:

   ```bash
   sh packaging/openwrt/scripts/gen-keys.sh ~/ovp-feed-keys
   cp ~/ovp-feed-keys/omniviewplus-usign.pub ~/ovp-feed-keys/omniviewplus-apk.pem packaging/openwrt/keys/
   ```

2. Pin them:

   ```bash
   sh packaging/openwrt/scripts/pins.sh print
   ```

   In `hub/installer/install.sh`, replace the two lines it shows under
   "Replace these lines" with the two lines under "with:", then confirm:

   ```bash
   sh packaging/openwrt/scripts/pins.sh check
   ```

3. Store the private keys as repository secrets (Settings, Secrets and
   variables, Actions), for example with the GitHub CLI:

   ```bash
   gh secret set OVP_OPENWRT_USIGN_KEY < ~/ovp-feed-keys/key-build
   gh secret set OVP_OPENWRT_APK_KEY < ~/ovp-feed-keys/private-key.pem
   gh secret list
   ```

   `gh secret list` must show both names. GitHub never shows a secret again,
   so the backup in step 5 is the only copy you can read.

4. Check that everything belongs together, run the tests, and commit only the
   public parts:

   ```bash
   OVP_OPENWRT_USIGN_KEY="$(cat ~/ovp-feed-keys/key-build)" \
   OVP_OPENWRT_APK_KEY="$(cat ~/ovp-feed-keys/private-key.pem)" \
     sh packaging/openwrt/scripts/check-keys.sh
   sh packaging/openwrt/scripts/test.sh
   go test ./hub/installer/ -run OpenWrt -count=1
   git status --short
   git add packaging/openwrt/keys/omniviewplus-usign.pub packaging/openwrt/keys/omniviewplus-apk.pem hub/installer/install.sh
   git commit -m "build(openwrt): add the feed signing public keys and pin them"
   ```

   Expected: `check-keys.sh: OK`; `test.sh` prints
   `pins.sh: install.sh pins the keys in packaging/openwrt/keys` and
   `ok   pins.sh`; `git status --short` lists only the two public keys and
   install.sh.

5. Copy `~/ovp-feed-keys/key-build` and `~/ovp-feed-keys/private-key.pem` to an
   offline backup (for example an encrypted USB stick), then delete
   `~/ovp-feed-keys`.

## How the workflow uses them

- Release builds run `check-keys.sh` with both secrets before anything is
  built, so a secret that does not match the committed public keys, or pins in
  install.sh that do not match those keys, stop the build. The SDK build step
  gets the keys as `KEY_BUILD` and `PRIVATE_KEY`; the SDK writes them into its
  own throwaway container and copies only `bin/` and `logs/` out, so the keys
  do not reach the build artifacts.
- Builds without the secrets (pull requests, checks) make throwaway keys with
  `gen-keys.sh` in the runner's temporary directory and trust them in the
  end-to-end test through the install.sh test hooks
  `OVP_TEST_FEED_USIGN_SHA256` and `OVP_TEST_FEED_APK_SHA256`. Throwaway
  private keys are never uploaded as artifacts.

## Checking a router by hand

On a router, `sha256sum` of the installed key must equal the pin in the
install.sh your hub serves (`pins.sh print` shows both values):

- opkg (24.10): the key file is named after its fingerprint, which install.sh
  writes on the `# omniviewplus key` line of `/etc/opkg/customfeeds.conf`:
  `sha256sum /etc/opkg/keys/$(sed -n 's/^# omniviewplus key //p' /etc/opkg/customfeeds.conf)`;
  compare with `FEED_USIGN_SHA256`.
- apk (25.12): `sha256sum /etc/apk/keys/omniviewplus.pem`; compare with
  `FEED_APK_SHA256`.

## Rotating the keys

1. Make a new pair as in the one-time setup, replace the files in
   `packaging/openwrt/keys/`, update the pins in install.sh and both secrets,
   and release.
2. Routers that installed from the feed still trust only the old key. Tell
   users in the release notes to run the install command from the panel again
   (it replaces the key and the feed line), or to follow the manual steps on
   the OpenWrt documentation page.

## If a private key leaks

Rotate at once as above, delete the leaked secret, and publish a security
advisory: anyone with the key can sign a feed that routers using the old key
accept. Routers are only exposed if an attacker can also serve that feed to
them (GitHub Pages, or a network position between the router and Pages).
