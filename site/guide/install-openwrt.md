# OpenWrt, ImmortalWrt and iStoreOS

On routers the agent comes as packages from the signed OmniViewPlus package feed at `https://tsix2019.github.io/omniviewplus/openwrt/`:

- `omniviewplus-agent`: the agent, its configuration `/etc/config/omniviewplus` and the service `/etc/init.d/omniviewplus`.
- `luci-app-omniviewplus`: a settings page under **Services → OmniViewPlus** in LuCI. Its status box refreshes every 5 seconds and shows whether the service runs, the hub connection, the device ID, whether the router has enrolled, the agent version and the last error. **Open panel** opens the hub.
- `luci-i18n-omniviewplus-zh-cn`: the Chinese translation of that page.

The hub has no router package. Run it on a NAS, a server or in Docker (see the [quick start](/guide/quick-start)) and give the router its address.

## Supported versions

- **OpenWrt 24.10** and other systems that use opkg (`.ipk` packages) get the packages from the feed directory `24.10`.
- **OpenWrt 25.12** and other systems that use apk (`.apk` packages) get them from the feed directory `25.12`.
- **ImmortalWrt** and **iStoreOS** use the directory that matches their package manager: releases based on OpenWrt 24.10 use opkg, releases based on 25.12 use apk. The install script picks the directory by the package manager it finds.
- Older systems with opkg, such as OpenWrt 23.05, get the `24.10` packages as well. That has not been tested.

The feed has packages for these package architectures:

| Package architecture | Typical devices |
|---|---|
| `x86_64` | PCs, virtual machines, soft routers |
| `aarch64_generic` | Rockchip boards such as NanoPi R4S and R5S |
| `aarch64_cortex-a53` | MediaTek Filogic (MT7981, MT7986), Qualcomm IPQ807x |
| `arm_cortex-a7_neon-vfpv4` | Qualcomm IPQ40xx |
| `arm_cortex-a9_vfpv3-d16` | Marvell Armada 38x (`mvebu`), such as Linksys WRT3200ACM and Turris Omnia |
| `mipsel_24kc` | MediaTek MT7621, MT76x8 |
| `mips_24kc` | Qualcomm Atheros (`ath79`) |
| `riscv64_riscv64` (24.10), `riscv64_generic` (25.12) | RISC-V boards |

Every architecture gets the full agent. To see the package architecture of your router, run the line for your package manager (opkg, apk):

```sh
grep DISTRIB_ARCH /etc/openwrt_release
apk --print-arch
```

The agent binary is about 11 MB; on a router whose overlay compresses files (JFFS2) it takes less flash. Check the free space with `df -h /overlay` first. When the package does not fit, the install script says so and does not install it; it installs the plain binary instead (see below), which needs about as much space. The agent is meant to stay at about 15 MB of RAM on MIPS and ARMv7 routers, which has not been measured on a real router yet.

### Targets without the agent {#unsupported}

- **ARMv7 without a floating point unit**, such as the `bcm53xx` target (package architecture `arm_cortex-a9`; Netgear R7000, ASUS RT-AC68U and similar).
- **x86 without SSE2**: the `x86/legacy` and `x86/geode` targets (package architecture `i386_pentium-mmx`).
- **ARMv5 and ARMv6** targets: there is no agent build for them, and the install script stops with "unsupported architecture".

The agent cannot run on processors without the floating point unit or SSE2. There are no packages for these targets, and the install script refuses the plain binary as well when `/proc/cpuinfo` shows that the processor lacks them.

Other architectures that are missing from the table above, such as `aarch64_cortex-a72` (Raspberry Pi 4), `aarch64_cortex-a76` (Raspberry Pi 5), `i386_pentium4` (32-bit `x86/generic`) or `arm_cortex-a15_neon-vfpv4`, get no packages either, but the install script installs the plain agent binary there (see below). On ARMv7 it does so only when `/proc/cpuinfo` lists `vfpv3` or `vfpv4` under `Features`, and on 32-bit x86 only when it lists `sse2`.

## Install

### With the install script {#install-script}

The command that **Settings → Devices → Add device** shows in the panel starts with `curl`, which OpenWrt does not have by default. On the router, as root over SSH, run the same command with `uclient-fetch -qO-` in place of `curl -fsSL`:

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --hub https://<hub> --token <token>
```

Replace `https://<hub>` with the hub address from the panel's command and `<token>` with the token. To keep the token out of the process list, export `OVP_TOKEN` in the root shell and leave out `--token`, as described in [Keeping a token out of the process list](/guide/install-script#keeping-a-token-out-of-the-process-list).

On OpenWrt the script:

1. finds the package manager (opkg or apk) and the package architecture;
2. checks that the package manager verifies signatures. opkg needs `option check_signature` (the default) and must not set `force_checksum` or `verify_program` in `/etc/opkg.conf` or `/etc/opkg/*.conf`. apk must not have an `allow-untrusted` or `keys-dir` line in `/etc/apk/config`, `/lib/apk/config` or the file `APK_CONFIG` names. Otherwise the script stops;
3. downloads the feed's public key and uses it only if its SHA-256 equals the value pinned in the script (`FEED_USIGN_SHA256` for opkg, `FEED_APK_SHA256` for apk). Any other key stops the script;
4. adds the key and the feed, keeps both over system upgrades (`/etc/sysupgrade.conf`), updates the package lists and checks that the agent package can be installed, before it changes anything else;
5. takes over an earlier script install, if there is one (see [Moving from a script install](#from-script-install));
6. installs `omniviewplus-agent`, plus `luci-app-omniviewplus` when LuCI is installed and `luci-i18n-omniviewplus-zh-cn` when LuCI's Chinese translation is installed;
7. writes the hub address and the token to `/etc/config/omniviewplus` (mode `0600`), then enables and starts the service.

The device shows up in the panel within 30 seconds. If it does not, **Last error** on the LuCI page, `cat /var/run/ovp-agent/status.json` or `logread | grep -E 'ovp-agent|omniviewplus'` shows why: the agent logs as `ovp-agent`, and the init script logs why it did not start the service as `omniviewplus`.

#### When the script installs the plain binary instead

In these cases the script says why and installs the plain agent binary instead, as `--no-feed` does:

- your hub's install script has no pinned feed key yet (a release made before the feed was set up);
- the feed cannot be reached, or has no packages for this architecture;
- the router has neither opkg nor apk;
- there is not enough free flash for the package.

The plain binary is `/usr/bin/ovp-agent` with the service `/etc/init.d/ovp-agent` and its state in `/etc/ovp-agent`. It has no LuCI page and upgrades itself when you push an upgrade from the panel, like an agent on any other Linux system. You can ask for it directly:

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --hub https://<hub> --token <token> --no-feed
```

With `--feed-url` the script never falls back: it stops instead. A feed key that does not match the pinned value always stops the script.

#### Options on OpenWrt

| Option | On OpenWrt |
|---|---|
| `--no-feed` | Install the plain binary and its own service instead of the packages |
| `--feed-url <url>` | Use another copy of the feed, for example a mirror, instead of `https://tsix2019.github.io/omniviewplus/openwrt`. It must be an `https` address, and its key must still be the pinned one |
| `--name <name>`, `--github-mirror <prefix>` | Written to the UCI options `name` and `github_mirror` |
| `--probe-write`, `--probe-write=false` | Written to the UCI option `probe_write` |
| `--enable-docker`, `--enable-smart` and their `--disable` forms | No effect: the agent runs as root |
| `--no-service` | Install the plain binary only, without a service and without the packages |
| `--uninstall`, `--purge` | See [Uninstall](#uninstall) |
| `--dry-run` | Print what would be done, including the feed and its key check |

The hub address must not contain `@`, and tokens consist of letters, digits, `_` and `-`. On a router that already has a device token the command works without a token, but only with the hub the router enrolled with. The script looks in three places: a non-empty `/etc/omniviewplus/state.json`, the option `token` in `/etc/config/omniviewplus`, and, from a script install, a `token:` line in `/etc/ovp-agent/config.yaml` or a non-empty `/etc/ovp-agent/state.json`. An enrollment token stored on its own does not count, because the agent has not enrolled with it yet. A plain-binary install (`--no-feed`) always needs a token. The other options are described under [Install with the script](/guide/install-script#script-options).

### Moving from a script install {#from-script-install}

An agent installed on OpenWrt with the install script before v0.5.0, with `--no-feed` or with `ovp-agent install` runs as the service `/etc/init.d/ovp-agent` and keeps its device token in `/etc/ovp-agent`: in `state.json` after enrolling with an enrollment token, or as the `token:` line of `config.yaml` when it was installed with a device token. To move it to the package, run the install command with the same hub address as before. No token is needed in either case, because the router keeps its device token:

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --hub https://<hub>
```

Once the package manager has confirmed that it can install the package, the script:

- stops and disables the old service, and moves its init script and binary aside without running them;
- copies `state.json` and `machine-id` from `/etc/ovp-agent` to `/etc/omniviewplus`, so the router stays the same device with its history;
- if the device token is only in the `token:` line of `config.yaml`, writes it to the option `token` in `/etc/config/omniviewplus` with `uci batch`, so it never appears on a command line or in the environment. A token you pass to the command, or one already stored in UCI, takes precedence;
- renames `/etc/ovp-agent/config.yaml` to `config.yaml.replaced-by-package` (mode `0600`), because the package reads its settings from `/etc/config/omniviewplus` only;
- installs the packages. If that fails, it puts the old install back as it was.

If there is not enough free flash for the package while the old binary is still in place, the script says so and does not install the package. Then remove the script install first and run the install command again. `--uninstall` keeps `/etc/ovp-agent` with the device token, and the router is not monitored in between:

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --uninstall
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --hub https://<hub>
```

`/etc/ovp-agent` stays on the router afterwards, and `config.yaml.replaced-by-package` in it still holds the old device token, readable by root only. If the package install failed, the script has put the old install back, and it runs from `/etc/ovp-agent` again: keep the directory then. Delete it only once the package's service runs and the old service is gone, and the router shows as online in the panel. This command checks the first two and deletes it only then; `--uninstall --purge` also removes it later:

```sh
if [ ! -e /etc/init.d/ovp-agent ] && /etc/init.d/omniviewplus running; then rm -r /etc/ovp-agent; else echo "the old script install is still there or the package's service is not running: keep /etc/ovp-agent"; fi
```

To make the move by hand instead, see [Moving to the OpenWrt package](/guide/install-script#openwrt-package).

### By hand with opkg (OpenWrt 24.10) {#by-hand-opkg}

First check that opkg verifies signatures. `/etc/opkg.conf` must have the line `option check_signature`, which it has by default. Neither it nor `/etc/opkg/*.conf` may set `force_checksum` or `verify_program`, which skip or replace the check; the install script refuses such a router.

The feed key must have the SHA-256 that the install script of your hub pins. This block reads the pin from your hub, downloads the key and compares the two. Only when they are equal does it add the key and the feed and install the packages; otherwise it prints `key NOT OK: stop here` and changes nothing:

```sh
FEED=https://tsix2019.github.io/omniviewplus/openwrt
PIN=$(uclient-fetch -qO- https://<hub>/install.sh | sed -n "s/^FEED_USIGN_SHA256='\([0-9a-f]*\)'$/\1/p")
uclient-fetch -qO /tmp/omniviewplus-usign.pub "$FEED/omniviewplus-usign.pub"
if [ -n "$PIN" ] && [ "$(sha256sum /tmp/omniviewplus-usign.pub | cut -d ' ' -f 1)" = "$PIN" ]; then
  ARCH=$(sed -n "s/^DISTRIB_ARCH='\(.*\)'$/\1/p" /etc/openwrt_release)
  FP=$(usign -F -p /tmp/omniviewplus-usign.pub)
  cp /tmp/omniviewplus-usign.pub "/etc/opkg/keys/$FP"
  printf '# omniviewplus key %s\nsrc/gz omniviewplus %s\n' "$FP" "$FEED/24.10/$ARCH" >> /etc/opkg/customfeeds.conf
  echo "/etc/opkg/keys/$FP" >> /etc/sysupgrade.conf
  opkg update && opkg install luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn
else
  echo "key NOT OK: stop here"
fi
```

`key NOT OK` also comes when `echo "$PIN"` prints 64 zeros, the placeholder of a release made before the feed was set up, or nothing at all, from a hub older than v0.5.0, whose install script has no feed pin. Use the install script then, which installs the plain binary. Do not compare the key's fingerprint (`usign -F`) instead of its SHA-256: usign picks the fingerprint at random when it makes a key, and anyone can copy it into a key of their own. The fingerprint only names the key file. The comment line above the feed line is the one the install script writes; with it, `install.sh --uninstall` also removes a feed added by hand. Then set up the agent as described under [Configuration](#configuration).

### By hand with apk (OpenWrt 25.12) {#by-hand-apk}

First check that apk verifies signatures: `/etc/apk/config`, `/lib/apk/config` and the file `APK_CONFIG` names, if any, must not have an `allow-untrusted` line, which turns the check off, or a `keys-dir` line, which takes the keys from another directory than `/etc/apk/keys`. The install script refuses such a router.

The same gated check for the apk key, against `FEED_APK_SHA256`:

```sh
FEED=https://tsix2019.github.io/omniviewplus/openwrt
PIN=$(uclient-fetch -qO- https://<hub>/install.sh | sed -n "s/^FEED_APK_SHA256='\([0-9a-f]*\)'$/\1/p")
uclient-fetch -qO /tmp/omniviewplus-apk.pem "$FEED/omniviewplus-apk.pem"
if [ -n "$PIN" ] && [ "$(sha256sum /tmp/omniviewplus-apk.pem | cut -d ' ' -f 1)" = "$PIN" ]; then
  cp /tmp/omniviewplus-apk.pem /etc/apk/keys/omniviewplus.pem
  echo "$FEED/25.12/$(apk --print-arch)/packages.adb" > /etc/apk/repositories.d/omniviewplus.list
  echo /etc/apk/keys/omniviewplus.pem >> /etc/sysupgrade.conf
  echo /etc/apk/repositories.d/omniviewplus.list >> /etc/sysupgrade.conf
  apk update && apk add luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn
else
  echo "key NOT OK: stop here"
fi
```

As with opkg, an empty or all-zero pin means that your hub has no feed key. Then set up the agent as described under [Configuration](#configuration).

With either package manager, leave out `luci-i18n-omniviewplus-zh-cn` if you do not need the Chinese page. Without LuCI, install only `omniviewplus-agent`. The lines added to `/etc/sysupgrade.conf` keep the key (and for apk the feed file) over a system upgrade that keeps the settings; `/etc/opkg/customfeeds.conf` is kept anyway.

### Single package files {#single-files}

Every release that has OpenWrt packages also carries them as single files, for routers that cannot reach the feed. Examples are `openwrt-24.10_mipsel_24kc_omniviewplus-agent_0.5.0-r1_mipsel_24kc.ipk` and `openwrt-25.12_mipsel_24kc_omniviewplus-agent-0.5.0-r1.apk`. The architecture-independent LuCI packages have names that start with `openwrt-24.10_luci-` and `openwrt-25.12_luci-`, and the optional [per-client traffic](/guide/router-clients) package names that start with `openwrt-24.10_omniviewplus-agent-clients` and `openwrt-25.12_omniviewplus-agent-clients`. Only the feed's index is signed with the feed key, not these files, and neither opkg nor apk checks a signature when it installs a local file. What vouches for them is the release's `SHA256SUMS`, signed with the release key. Check that signature before you install anything, because a mirror serves both the files and `SHA256SUMS`.

The check runs on a computer, not on the router: OpenWrt has no OpenSSL by default. It needs Linux, or WSL on Windows, with OpenSSL 3.0 or newer (`openssl version`) and GNU `sha256sum`. Put these files in one empty directory:

- `SHA256SUMS` and `SHA256SUMS.sig` of the release, and the package files you need;
- `install-hub.sh` of the same release, taken from the repository you trust and never from the mirror. It holds the release key. For example, use `deploy/install-hub.sh` from a checkout of the release tag, or `https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/deploy/install-hub.sh`.

In that directory, set `FILES` to the package files you downloaded and run the block as a whole. It stops at the first failed check, and prints `verified` for each file only when all checks pass. The checks are:

- `install-hub.sh` holds a real release key;
- the signature of `SHA256SUMS` verifies with that key;
- `SHA256SUMS` lists each file under exactly this name, so with this version and architecture: an older signed file cannot pass for the one you asked for;
- each file matches its line.

For each file, the block also writes a one-line `.sha256` file for the router.

```sh
(
set -e
FILES='openwrt-25.12_mipsel_24kc_omniviewplus-agent-0.5.0-r1.apk'
sed -n "/^RELEASE_KEY_PEM='/,/-----END PUBLIC KEY-----'/{s/^RELEASE_KEY_PEM='//;s/'\$//;p;}" install-hub.sh > release-key.pem
grep -q 'BEGIN PUBLIC KEY' release-key.pem
if grep -q 'MCowBQYDK2VwAyEAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=' release-key.pem; then echo "install-hub.sh has no release key: stop here"; exit 1; fi
openssl base64 -d -A -in SHA256SUMS.sig -out SHA256SUMS.sig.bin
openssl pkeyutl -verify -pubin -inkey release-key.pem -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig.bin
for F in $FILES; do
  awk -v f="$F" '$2 == f && $1 ~ /^[0-9a-f]+$/ && length($1) == 64' SHA256SUMS > "$F.sha256"
  if [ "$(wc -l < "$F.sha256")" -ne 1 ]; then echo "$F is not listed once in SHA256SUMS: stop here"; exit 1; fi
  sha256sum --check "$F.sha256"
  echo "verified: $F"
done
)
```

`pkeyutl` must print `Signature Verified Successfully`. If the block stops, or `openssl` is older than 3.0 and does not know `-rawin`, do not install the files. Then copy each package file together with its `.sha256` file to the router, for example with `scp -O openwrt-25.12_mipsel_24kc_omniviewplus-agent-0.5.0-r1.apk* root@192.168.1.1:/tmp/`. On the router, the install runs only if the file still matches. On opkg:

```sh
cd /tmp
F=openwrt-24.10_mipsel_24kc_omniviewplus-agent_0.5.0-r1_mipsel_24kc.ipk
if sha256sum -c "$F.sha256"; then opkg install "./$F"; else echo "checksum NOT OK: stop here"; fi
```

On apk:

```sh
cd /tmp
F=openwrt-25.12_mipsel_24kc_omniviewplus-agent-0.5.0-r1.apk
if sha256sum -c "$F.sha256"; then apk add ca-bundle && apk add --allow-untrusted "./$F"; else echo "checksum NOT OK: stop here"; fi
```

apk installs a package without a signature only with `--allow-untrusted`. The flag turns the signature check off for everything that command installs, including any dependency it fetches from the configured repositories at the same time. That is why the block first installs the agent's dependency `ca-bundle` with a normal `apk add`, so that the second command installs only the checked file. For the LuCI file, install `omniviewplus-agent` first, then `apk add luci-base rpcd-mod-ucode` without the flag, then the LuCI file the same way. Do not use `--allow-untrusted` with a file that has not passed both checks. Packages installed this way do not get updates: install the next release's files the same way.

### iStoreOS

OmniViewPlus is not in the iStore app store yet. On iStoreOS, use the install script or add the feed by hand as above: the opkg steps on releases based on OpenWrt 24.10, the apk steps on releases based on 25.12.

## Configuration

Open **Services → OmniViewPlus** in LuCI, enter the hub address and a device token or an enrollment token from the panel, tick **Enable** and press **Save & Apply**. The fields map to `/etc/config/omniviewplus` and to the agent's environment variables (see the [agent configuration reference](/reference/agent-config)):

| LuCI field | UCI option | Environment variable | Default |
|---|---|---|---|
| Enable | `enabled` | (the service starts only when it is `1`) | `0` |
| Hub address | `hub` | `OVP_HUB` | empty |
| Device token | `token` | (passed in a file, see below) | empty |
| Enrollment token | `enroll_token` | (passed in a file, see below) | empty |
| Display name | `name` | `OVP_NAME` | empty: the host name |
| Collectors | `collectors` | `OVP_COLLECTORS` | `all` |
| Probe allowlist | `probe_allow` | `OVP_PROBE_ALLOW` | `local` |
| Write requests in probes | `probe_write` | `OVP_PROBE_WRITE=true` when `1` | `0` |
| CA file | `ca_file` | `OVP_CA_FILE` | empty |
| Download mirror | `github_mirror` | `OVP_GITHUB_MIRROR` | empty |
| WAN probe targets | `wan_ping_targets` | `OVP_WAN_PING_TARGETS` | `223.5.5.5,1.1.1.1` |
| Log level | `log_level` | `OVP_LOG_LEVEL` | `info` |
| Report per-client traffic (only with the optional package `omniviewplus-agent-clients`) | `clients` | `OVP_CLIENTS=true` when `1`, otherwise `OVP_CLIENTS=false` | `0` |

- The service always sets `OVP_INSTALL_TYPE=package`, `OVP_STATE_DIR=/etc/omniviewplus` and `OVP_STATUS_FILE=/var/run/ovp-agent/status.json`. The tokens do not go into the service's environment, which `ubus call service list` would show: the init script writes them to `/var/run/ovp-agent/credentials.yaml` (mode `0600`, in RAM) and starts `ovp-agent run --config` with that file.
- The token fields never show a stored token. Their placeholder says whether one is stored; a value you type replaces it, an empty field keeps it, and the check box below the field removes it.
- Once the router has enrolled (the status box says so under **Enrollment**), the agent uses the device token it saved in `/etc/omniviewplus`, and **Enable** can be on with both token fields empty. A router whose device token is stored in the **Device token** field instead, with no state file, shows **Enrolled: device token stored in the settings below**; clearing that field then stops Enable.
- The hub address must start with `http://` or `https://` and must not contain `@`: the agent signs in with its token, not with a user name or password.
- **Report per-client traffic** collects the MAC addresses, IP addresses and host names of the devices on your network and is off by default. It is described, with its privacy rules, under [Per-client traffic on OpenWrt](/guide/router-clients).
- WAN probe targets are IP addresses only, at most four. Which interfaces count as WANs, and what to do on a router used as an access point, is described under [Router WANs](/reference/agent-config#router-wan).

**Access to this page is for administrators only.** Anyone who can change the UCI configuration `omniviewplus`, in LuCI or with `uci`, can point `hub` at another server and receive the token. Do not give other LuCI users access to `luci-app-omniviewplus` or write access to UCI.

**Changing the hub.** The device token saved at enrollment belongs to the hub the router enrolled with. If you change `hub` on an enrolled router and enter no token, the agent cannot sign in at the new hub and shows the error under **Last error**. When you move a router to another hub, enter a token from the new hub's panel as well.

Without LuCI, set the options with `uci`. A token typed on a `uci set` command line can be seen in the process list and stays in the shell history. Like the install script, pass it to `uci batch` through a here-document instead. First run this line on its own, then type or paste the token (it is not shown) and press Enter:

```sh
read -rs TOKEN
```

Then, in the same shell, run this block. It refuses anything but letters, digits, `_` and `-`:

```sh
case "$TOKEN" in
  '' | *[!A-Za-z0-9_-]*) echo "not a token: nothing changed" ;;
  *) uci batch <<EOF
set omniviewplus.main.hub='https://mon.example.com'
set omniviewplus.main.enroll_token='$TOKEN'
set omniviewplus.main.enabled='1'
commit omniviewplus
EOF
     /etc/init.d/omniviewplus restart ;;
esac
unset TOKEN
```

For a device token, write `token` in place of `enroll_token`. The block leaves a stored token of the other kind in place, and the agent prefers a device token. To switch from a device token to an enrollment token, also add the line `delete omniviewplus.main.token` before `commit`; to switch to a device token, add `delete omniviewplus.main.enroll_token`. The install script does the same.

To check the agent from a shell (the `ubus` object comes with the LuCI page):

```sh
cat /var/run/ovp-agent/status.json
ubus call luci.omniviewplus status
logread | grep -E 'ovp-agent|omniviewplus'
```

The service does not start when the hub address is empty, contains `@` or does not start with `http://` or `https://`, when there is no token and the router has not enrolled, when a token holds other characters than letters, digits, `_` and `-`, or while the script install's `/etc/init.d/ovp-agent` is still enabled or running. It logs the reason without the values, which `logread -e omniviewplus` shows. The agent does not exit on network errors. If it exits six times in a row, each time within an hour of its start, procd stops restarting it; fix the cause, then run `/etc/init.d/omniviewplus restart`.

The agent writes to flash only when the router enrolls (`/etc/omniviewplus`). The status file is in `/var/run`, which is in RAM. The Wi-Fi client count needs `rpcd-mod-iwinfo`, which comes with LuCI; the DHCP lease count needs dnsmasq.

## Upgrade

On routers the agent does not replace itself, and the panel cannot push an upgrade to a package install; it shows when a new version is out. Upgrade with the package manager, the first line on opkg, the second on apk. Leave out the packages you have not installed:

```sh
opkg update && opkg upgrade omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn
apk update && apk upgrade omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn
```

A plain binary installed with `--no-feed`, or as the install script's fallback, upgrades like an agent on any other Linux system (see [Update checks](/guide/update-checks)).

**System upgrades.** A plain OpenWrt system upgrade replaces the firmware and removes the packages you installed. When it keeps the settings, it keeps `/etc/config/omniviewplus` (a conffile of the package), the device identity and token in `/etc/omniviewplus` (listed in `/lib/upgrade/keep.d/omniviewplus-agent`) and the feed with its key. Afterwards, run the install command again; it needs no token, because the router keeps its device token (in `/etc/omniviewplus` or in the option `token`), and the router comes back as the same device, with no duplicate in the panel:

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --hub https://<hub>
```

Or install the packages again by hand, the first two lines on opkg, the other two on apk:

```sh
opkg update && opkg install luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn
/etc/init.d/omniviewplus enable && /etc/init.d/omniviewplus restart
apk update && apk add luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn
/etc/init.d/omniviewplus enable && /etc/init.d/omniviewplus restart
```

- Firmware made with the online firmware selector or with attended sysupgrade contains packages from the official feeds only, so install the OmniViewPlus packages again after such an upgrade as well. Until the package is in a feed they use, the only way to get firmware that already contains `omniviewplus-agent`, and so needs no reinstall, is to build it yourself with the Image Builder; that has not been tested.
- On iStoreOS, check after an upgrade whether the package is still there (`ls /etc/init.d/omniviewplus`), and install it again if not.
- An upgrade from a 24.10-based release to a 25.12-based one replaces opkg with apk. Run the install command again afterwards, so that it sets up the apk feed. If the upgrade kept `/etc/omniviewplus`, the router stays the same device; otherwise give a token and delete the old device in the panel.

## Uninstall

With the install script:

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --uninstall
```

It stops the service and removes the packages, the feed, its key, the lines it added to `/etc/sysupgrade.conf` and the files in `/var/run/ovp-agent`, and a script install's service if there is one. It does not run `ovp-agent`. It keeps `/etc/config/omniviewplus`, `/etc/omniviewplus` and `/etc/ovp-agent`, so that a new install is the same device. These hold the device token, also in `/etc/ovp-agent/config.yaml.replaced-by-package` when the router was moved from a script install. To remove them as well, add `--purge`; the device token is then lost:

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --uninstall --purge
```

By hand with opkg (leave out the packages you have not installed):

```sh
opkg remove luci-i18n-omniviewplus-zh-cn luci-app-omniviewplus omniviewplus-agent
for fp in $(sed -n 's/^# omniviewplus key \([0-9a-f]\{16\}\)$/\1/p' /etc/opkg/customfeeds.conf); do
  rm -f "/etc/opkg/keys/$fp"
  sed -i "/^\/etc\/opkg\/keys\/$fp\$/d" /etc/sysupgrade.conf
done
sed -i '/^# omniviewplus key /d; /^src\/gz omniviewplus /d' /etc/opkg/customfeeds.conf
```

By hand with apk (likewise):

```sh
apk del luci-i18n-omniviewplus-zh-cn luci-app-omniviewplus omniviewplus-agent
rm -f /etc/apk/keys/omniviewplus.pem /etc/apk/repositories.d/omniviewplus.list
sed -i '/^\/etc\/apk\/keys\/omniviewplus\.pem$/d; /^\/etc\/apk\/repositories\.d\/omniviewplus\.list$/d' /etc/sysupgrade.conf
```

Removing the packages by hand keeps the configuration and the device token too. The next command deletes them, and the files of an earlier script install. Like `--purge`, it cannot be undone: the device token is lost, and a new install needs a new token and shows up as a new device in the panel. Run it only after the packages are removed:

```sh
rm -rf /etc/config/omniviewplus /etc/omniviewplus /etc/ovp-agent
```

Then delete the device in the panel.

## Known limitations

- There is no hub package for routers.
- The feed has only the architectures listed under [Supported versions](#supported-versions). Elsewhere the install script installs the plain binary, without the LuCI page, and some targets get no agent at all (see [Targets without the agent](#unsupported)).
- The feed is used only with a hub whose install script pins the feed key. Releases made before the feed was set up install the plain binary.
- A plain OpenWrt system upgrade removes the packages; install them again as described under [Upgrade](#upgrade).
- Changing the hub on an enrolled router needs a new token from the new hub.
- Anyone who can write the UCI configuration `omniviewplus` can redirect the token: keep LuCI and UCI access for administrators.
- WAN probe targets must be IP addresses, at most four. On routers with several WANs, an uplink that is down when the agent starts is not reported until it has been up once (see [Router WANs](/reference/agent-config#router-wan)).
- The Wi-Fi client count needs `rpcd-mod-iwinfo`; the DHCP lease count needs dnsmasq.
- The packages are not in the official OpenWrt feeds or in iStore.
- The feed is hosted on GitHub Pages. Where GitHub Pages is slow or blocked, use a copy of the feed with `--feed-url`, or install the single package files.

## Verification status

**Not verified.**

Nobody has followed this page on a real router yet. An automated test, which every release with OpenWrt packages runs before it is published, installs the x86_64 packages with the install script in the official OpenWrt 24.10 and 25.12 root file system containers, connects the agent to a real hub, checks `ubus call luci.omniviewplus status` and the device in the hub, and uninstalls them again. The packages for the other architectures are built in the same way but have not run on a device. The tests planned on real routers are listed in [`docs/verification/p3-openwrt-agent.md`](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p3-openwrt-agent.md). Reports from your own router are welcome as issues.
