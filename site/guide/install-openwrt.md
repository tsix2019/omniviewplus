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

The agent binary is about 11 MB; on a router whose overlay compresses files (JFFS2) it takes less flash. Check the free space with `df -h /overlay` first; the install script stops with a message when the package does not fit. The agent is meant to stay at about 15 MB of RAM on MIPS and ARMv7 routers, which has not been measured on a real router yet.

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
2. downloads the feed's public key and uses it only if its SHA-256 equals the value pinned in the script (`FEED_USIGN_SHA256` for opkg, `FEED_APK_SHA256` for apk). Any other key stops the script;
3. checks that the package manager verifies signatures: opkg needs `option check_signature` (the default), and apk must not be set to `allow-untrusted` or to another `keys-dir`;
4. adds the key and the feed, keeps both over system upgrades (`/etc/sysupgrade.conf`), updates the package lists and checks that the agent package can be installed, before it changes anything else;
5. takes over an earlier script install, if there is one (see [Moving from a script install](#from-script-install));
6. installs `omniviewplus-agent`, plus `luci-app-omniviewplus` when LuCI is installed and `luci-i18n-omniviewplus-zh-cn` when LuCI's Chinese translation is installed;
7. writes the hub address and the token to `/etc/config/omniviewplus` (mode `0600`), then enables and starts the service.

The device shows up in the panel within 30 seconds. If it does not, `logread -e omniviewplus` shows why.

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

The hub address must not contain `@`, and tokens consist of letters, digits, `_` and `-`. A router that has enrolled keeps its device token, so the command works without a token there, but only with the hub the router enrolled with. The other options are described under [Install with the script](/guide/install-script#script-options).

### Moving from a script install {#from-script-install}

An agent installed on OpenWrt with the install script before v0.5.0, with `--no-feed` or with `ovp-agent install` runs as the service `/etc/init.d/ovp-agent` and keeps its device token in `/etc/ovp-agent`. To move it to the package, run the install command with the same hub address as before. No token is needed, because the router keeps its device token:

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --hub https://<hub>
```

Once the package manager has confirmed that it can install the package, the script:

- stops and disables the old service, and moves its init script and binary aside without running them;
- copies `state.json` and `machine-id` from `/etc/ovp-agent` to `/etc/omniviewplus`, so the router stays the same device with its history;
- renames `/etc/ovp-agent/config.yaml` to `config.yaml.replaced-by-package` (mode `0600`), because the package reads its settings from `/etc/config/omniviewplus` only;
- installs the packages. If that fails, it puts the old install back as it was.

If there is not enough free flash for the package while the old binary is still in place, the script says so and does not install the package. Then remove the script install first and run the install command again. `--uninstall` keeps `/etc/ovp-agent` with the device token, and the router is not monitored in between:

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --uninstall
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --hub https://<hub>
```

`/etc/ovp-agent` stays on the router afterwards, and `config.yaml.replaced-by-package` in it still holds the old device token, readable by root only. Once the router shows as online in the panel, delete the directory with `rm -r /etc/ovp-agent`; `--uninstall --purge` also removes it later. To make the move by hand instead, see [Moving to the OpenWrt package](/guide/install-script#openwrt-package).

### By hand with opkg (OpenWrt 24.10) {#by-hand-opkg}

The feed key must have the SHA-256 that the install script of your hub pins. This block reads the pin from your hub, downloads the key and compares the two:

```sh
FEED=https://tsix2019.github.io/omniviewplus/openwrt
PIN=$(uclient-fetch -qO- https://<hub>/install.sh | sed -n "s/^FEED_USIGN_SHA256='\([0-9a-f]*\)'$/\1/p")
uclient-fetch -qO /tmp/omniviewplus-usign.pub "$FEED/omniviewplus-usign.pub"
if [ "$(sha256sum /tmp/omniviewplus-usign.pub | cut -d ' ' -f 1)" = "$PIN" ]; then echo "key OK"; else echo "key NOT OK: stop here"; fi
```

Go on only after `key OK`. If `echo "$PIN"` prints 64 zeros, your hub's release has no feed key yet: use the install script, which installs the plain binary. Do not compare the key's fingerprint (`usign -F`) instead of its SHA-256: usign picks the fingerprint at random when it makes a key, and anyone can copy it into a key of their own. The fingerprint only names the key file. In the same shell:

```sh
ARCH=$(sed -n "s/^DISTRIB_ARCH='\(.*\)'$/\1/p" /etc/openwrt_release)
FP=$(usign -F -p /tmp/omniviewplus-usign.pub)
cp /tmp/omniviewplus-usign.pub "/etc/opkg/keys/$FP"
printf '# omniviewplus key %s\nsrc/gz omniviewplus %s\n' "$FP" "$FEED/24.10/$ARCH" >> /etc/opkg/customfeeds.conf
echo "/etc/opkg/keys/$FP" >> /etc/sysupgrade.conf
opkg update
opkg install luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn
```

opkg checks the feed's signature only when `/etc/opkg.conf` has the line `option check_signature`, which it has by default. The comment line above the feed line is the one the install script writes; with it, `install.sh --uninstall` also removes a feed added by hand. Then set up the agent as described under [Configuration](#configuration).

### By hand with apk (OpenWrt 25.12) {#by-hand-apk}

The same check for the apk key, against `FEED_APK_SHA256`:

```sh
FEED=https://tsix2019.github.io/omniviewplus/openwrt
PIN=$(uclient-fetch -qO- https://<hub>/install.sh | sed -n "s/^FEED_APK_SHA256='\([0-9a-f]*\)'$/\1/p")
uclient-fetch -qO /tmp/omniviewplus-apk.pem "$FEED/omniviewplus-apk.pem"
if [ "$(sha256sum /tmp/omniviewplus-apk.pem | cut -d ' ' -f 1)" = "$PIN" ]; then echo "key OK"; else echo "key NOT OK: stop here"; fi
```

Go on only after `key OK`, in the same shell:

```sh
cp /tmp/omniviewplus-apk.pem /etc/apk/keys/omniviewplus.pem
echo "$FEED/25.12/$(apk --print-arch)/packages.adb" > /etc/apk/repositories.d/omniviewplus.list
echo /etc/apk/keys/omniviewplus.pem >> /etc/sysupgrade.conf
echo /etc/apk/repositories.d/omniviewplus.list >> /etc/sysupgrade.conf
apk update
apk add luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn
```

Then set up the agent as described under [Configuration](#configuration).

With either package manager, leave out `luci-i18n-omniviewplus-zh-cn` if you do not need the Chinese page. Without LuCI, install only `omniviewplus-agent`. The lines added to `/etc/sysupgrade.conf` keep the key (and for apk the feed file) over a system upgrade that keeps the settings; `/etc/opkg/customfeeds.conf` is kept anyway.

### Single package files {#single-files}

Every release that has OpenWrt packages also carries them as single files, for routers that cannot reach the feed: for example `openwrt-24.10_mipsel_24kc_omniviewplus-agent_0.5.0-r1_mipsel_24kc.ipk`, `openwrt-25.12_mipsel_24kc_omniviewplus-agent-0.5.0-r1.apk`, and the architecture-independent LuCI packages whose names start with `openwrt-24.10_luci-` and `openwrt-25.12_luci-`. Only the feed's index is signed with the feed key, not the single packages. They are listed in the release's signed `SHA256SUMS` instead: check the files on a computer as described in [How the script verifies the release](/guide/install-script#hub-signature) (steps 1 and 2, with the package files in place of the hub archive), then copy them to the router (`scp -O`) and install them:

```sh
opkg install /tmp/openwrt-24.10_mipsel_24kc_omniviewplus-agent_0.5.0-r1_mipsel_24kc.ipk
apk add --allow-untrusted /tmp/openwrt-25.12_mipsel_24kc_omniviewplus-agent-0.5.0-r1.apk
```

apk installs a package without a signature only with `--allow-untrusted`, which turns its signature check off for that one command; do not use it with a file you have not checked. Packages installed this way do not get updates: install the next release's files the same way.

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

- The service always sets `OVP_INSTALL_TYPE=package`, `OVP_STATE_DIR=/etc/omniviewplus` and `OVP_STATUS_FILE=/var/run/ovp-agent/status.json`. The tokens do not go into the service's environment, which `ubus call service list` would show: the init script writes them to `/var/run/ovp-agent/credentials.yaml` (mode `0600`, in RAM) and starts `ovp-agent run --config` with that file.
- The token fields never show a stored token. Their placeholder says whether one is stored; a value you type replaces it, an empty field keeps it, and the check box below the field removes it.
- Once the router has enrolled (the status box says so under **Enrollment**), the agent uses the device token it saved in `/etc/omniviewplus`, and **Enable** can be on with both token fields empty.
- The hub address must start with `http://` or `https://` and must not contain `@`: the agent signs in with its token, not with a user name or password.
- WAN probe targets are IP addresses only, at most four. Which interfaces count as WANs, and what to do on a router used as an access point, is described under [Router WANs](/reference/agent-config#router-wan).

**Access to this page is for administrators only.** Anyone who can change the UCI configuration `omniviewplus`, in LuCI or with `uci`, can point `hub` at another server and receive the token. Do not give other LuCI users access to `luci-app-omniviewplus` or write access to UCI.

**Changing the hub.** The device token saved at enrollment belongs to the hub the router enrolled with. If you change `hub` on an enrolled router and enter no token, the agent cannot sign in at the new hub and shows the error under **Last error**. When you move a router to another hub, enter a token from the new hub's panel as well.

Without LuCI, set the options with `uci`:

```sh
uci set omniviewplus.main.hub='https://mon.example.com'
uci set omniviewplus.main.enroll_token='<token>'
uci set omniviewplus.main.enabled='1'
uci commit omniviewplus
/etc/init.d/omniviewplus restart
```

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

**System upgrades.** An OpenWrt system upgrade that keeps the settings keeps `/etc/config/omniviewplus`, the device identity in `/etc/omniviewplus` and the feed with its key, but not the installed packages. Afterwards, run the install command again; it needs no token, because the router keeps its device token, and the router comes back as the same device:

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

- Firmware made with the online firmware selector or with attended sysupgrade contains packages from the official feeds only, so install the OmniViewPlus packages again after such an upgrade as well.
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

Removing the packages by hand keeps the configuration and the device token too. To delete them, and the files of an earlier script install:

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
