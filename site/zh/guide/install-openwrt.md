# OpenWrt、ImmortalWrt 与 iStoreOS

在路由器上，采集端以软件包的形式提供，来自 OmniViewPlus 的签名软件源 `https://tsix2019.github.io/omniviewplus/openwrt/`：

- `omniviewplus-agent`：采集端本身、配置文件 `/etc/config/omniviewplus` 和服务 `/etc/init.d/omniviewplus`。
- `luci-app-omniviewplus`：LuCI 中**服务 → OmniViewPlus** 下的设置页。页面上的状态区每 5 秒刷新一次，显示服务是否在运行、与服务端的连接、设备 ID、路由器是否已登记、采集端版本和最近错误；**打开面板**按钮打开服务端。
- `luci-i18n-omniviewplus-zh-cn`：该页面的中文翻译。

服务端没有路由器版本的包。请把服务端装在 NAS、服务器或 Docker 中（见[快速开始](/zh/guide/quick-start)），再把它的地址填给路由器。

## 适用版本

- **OpenWrt 24.10** 及其他使用 opkg（`.ipk` 包）的系统，从软件源目录 `24.10` 获取软件包。
- **OpenWrt 25.12** 及其他使用 apk（`.apk` 包）的系统，从软件源目录 `25.12` 获取。
- **ImmortalWrt** 与 **iStoreOS** 按自带的包管理器使用对应的目录：基于 OpenWrt 24.10 的版本使用 opkg，基于 25.12 的版本使用 apk。安装脚本按它找到的包管理器选择目录。
- 更早的 opkg 系统（例如 OpenWrt 23.05）同样会使用 `24.10` 的软件包，这一点未经测试。

软件源提供以下包架构的软件包：

| 包架构 | 常见设备 |
|---|---|
| `x86_64` | 电脑、虚拟机、软路由 |
| `aarch64_generic` | 瑞芯微平台，如 NanoPi R4S、R5S |
| `aarch64_cortex-a53` | 联发科 Filogic（MT7981、MT7986）、高通 IPQ807x |
| `arm_cortex-a7_neon-vfpv4` | 高通 IPQ40xx |
| `arm_cortex-a9_vfpv3-d16` | Marvell Armada 38x（`mvebu`），如 Linksys WRT3200ACM、Turris Omnia |
| `mipsel_24kc` | 联发科 MT7621、MT76x8 |
| `mips_24kc` | 高通 Atheros（`ath79`） |
| `riscv64_riscv64`（24.10）、`riscv64_generic`（25.12） | RISC-V 开发板 |

所有架构都使用完整版采集端。查看路由器的包架构，执行与包管理器对应的那一行（第一行用于 opkg，第二行用于 apk）：

```sh
grep DISTRIB_ARCH /etc/openwrt_release
apk --print-arch
```

采集端二进制约 11 MB；overlay 会压缩文件的路由器（JFFS2）上，实际占用的闪存更少。安装前先用 `df -h /overlay` 查看剩余空间。放不下软件包时，安装脚本会给出提示，不安装软件包，而是改为安装采集端二进制（见下文），后者需要的空间差不多。采集端在 MIPS 和 ARMv7 路由器上的目标内存占用约为 15 MB，尚未在真实路由器上测量过。

### 没有采集端的目标 {#unsupported}

- **没有浮点运算单元的 ARMv7**，例如 `bcm53xx` 目标（包架构 `arm_cortex-a9`；Netgear R7000、华硕 RT-AC68U 等）。
- **没有 SSE2 的 x86**：`x86/legacy` 和 `x86/geode` 目标（包架构 `i386_pentium-mmx`）。
- **ARMv5 和 ARMv6** 目标：没有为它们构建的采集端，安装脚本会以「unsupported architecture」停止。

采集端无法在缺少浮点运算单元或 SSE2 的处理器上运行。这些目标没有软件包；如果 `/proc/cpuinfo` 显示处理器缺少它们，安装脚本也不会安装采集端二进制。

上表之外的其他架构，例如 `aarch64_cortex-a72`（树莓派 4）、`aarch64_cortex-a76`（树莓派 5）、`i386_pentium4`（32 位 `x86/generic`）或 `arm_cortex-a15_neon-vfpv4`，软件源里同样没有软件包，但安装脚本会在这些设备上安装采集端二进制（见下文）。在 ARMv7 上，只有 `/proc/cpuinfo` 的 `Features` 中列出 `vfpv3` 或 `vfpv4` 时才会安装；在 32 位 x86 上，只有列出 `sse2` 时才会安装。

## 安装步骤

### 使用安装脚本 {#install-script}

面板**设置 → 设备 → 添加设备**给出的命令以 `curl` 开头，而 OpenWrt 默认没有 `curl`。在路由器上通过 SSH 以 root 身份执行同一条命令，把 `curl -fsSL` 换成 `uclient-fetch -qO-`：

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --hub https://<hub> --token <token>
```

把 `https://<hub>` 换成面板命令中的服务端地址，把 `<token>` 换成令牌。不想让令牌出现在进程列表中，可以在 root shell 中导出 `OVP_TOKEN` 并去掉 `--token`，做法见[不让令牌出现在进程列表中](/zh/guide/install-script#不让令牌出现在进程列表中)。

在 OpenWrt 上，脚本会：

1. 识别包管理器（opkg 或 apk）与包架构；
2. 检查包管理器会校验签名：opkg 需要 `option check_signature`（默认就有），并且 `/etc/opkg.conf` 和 `/etc/opkg/*.conf` 中不能设置 `force_checksum` 或 `verify_program`；apk 的 `/etc/apk/config`、`/lib/apk/config` 以及 `APK_CONFIG` 指定的文件中不能有 `allow-untrusted` 或 `keys-dir` 行。否则脚本停止；
3. 下载软件源公钥，只有它的 SHA-256 与脚本中固定的值（opkg 为 `FEED_USIGN_SHA256`，apk 为 `FEED_APK_SHA256`）相同时才使用。遇到其他公钥，脚本会停止；
4. 添加公钥和软件源，并让两者在系统升级后保留（`/etc/sysupgrade.conf`），更新软件包列表，确认采集端软件包可以安装，然后才改动其他内容；
5. 如果之前用脚本安装过采集端，接管那个安装（见[从脚本安装迁移](#from-script-install)）；
6. 安装 `omniviewplus-agent`；装有 LuCI 时同时安装 `luci-app-omniviewplus`，装有 LuCI 中文翻译时再安装 `luci-i18n-omniviewplus-zh-cn`；
7. 把服务端地址和令牌写入 `/etc/config/omniviewplus`（权限 `0600`），然后启用并启动服务。

设备会在 30 秒内出现在面板中。没有出现时，LuCI 页面上的**最近错误**、`cat /var/run/ovp-agent/status.json` 或 `logread | grep -E 'ovp-agent|omniviewplus'` 会显示原因：采集端以 `ovp-agent` 的名义记录日志，init 脚本以 `omniviewplus` 的名义记录它为何没有启动服务。

#### 脚本改为安装采集端二进制的情况

以下情况下，脚本会说明原因，然后像 `--no-feed` 那样改为安装采集端二进制：

- 你的服务端提供的安装脚本中还没有固定软件源公钥（软件源建立之前的发布版本）；
- 无法访问软件源，或软件源中没有该架构的软件包；
- 路由器上既没有 opkg 也没有 apk；
- 闪存剩余空间放不下软件包。

采集端二进制安装在 `/usr/bin/ovp-agent`，服务为 `/etc/init.d/ovp-agent`，状态保存在 `/etc/ovp-agent`。它没有 LuCI 页面；在面板中推送升级时，它会像其他 Linux 系统上的采集端一样自行升级。也可以直接要求这种安装方式：

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --hub https://<hub> --token <token> --no-feed
```

带 `--feed-url` 时，脚本不会改为安装二进制，而是停止。软件源公钥与固定值不符时，脚本总是停止。

#### OpenWrt 上的参数

| 参数 | 在 OpenWrt 上的作用 |
|---|---|
| `--no-feed` | 安装采集端二进制及其自带的服务，不安装软件包 |
| `--feed-url <url>` | 使用软件源的另一个副本（例如镜像），代替 `https://tsix2019.github.io/omniviewplus/openwrt`。必须是 `https` 地址，公钥也必须仍是固定的那一个 |
| `--name <name>`、`--github-mirror <prefix>` | 写入 UCI 选项 `name` 和 `github_mirror` |
| `--probe-write`、`--probe-write=false` | 写入 UCI 选项 `probe_write` |
| `--enable-docker`、`--enable-smart` 及对应的 `--disable` 参数 | 不起作用：采集端以 root 身份运行 |
| `--no-service` | 只安装采集端二进制，不注册服务，也不安装软件包 |
| `--uninstall`、`--purge` | 见[卸载](#卸载) |
| `--dry-run` | 打印将要执行的操作，包括软件源及其公钥的检查 |

服务端地址中不能有 `@`，令牌只能由字母、数字、`_` 和 `-` 组成。在已有设备令牌的路由器上，不带令牌也能运行这条命令，但只适用于它登记时所用的服务端。脚本检查三个位置：非空的 `/etc/omniviewplus/state.json`、`/etc/config/omniviewplus` 中的 `token` 选项，以及脚本安装留下的 `/etc/ovp-agent/config.yaml` 中的 `token:` 行或非空的 `/etc/ovp-agent/state.json`。只保存了注册令牌不算，因为采集端还没有用它登记。纯二进制安装（`--no-feed`）始终需要令牌。其他参数见[脚本安装](/zh/guide/install-script#脚本参数)。

### 从脚本安装迁移 {#from-script-install}

在 OpenWrt 上用 v0.5.0 之前的安装脚本、用 `--no-feed` 或用 `ovp-agent install` 安装的采集端，以服务 `/etc/init.d/ovp-agent` 运行，设备令牌保存在 `/etc/ovp-agent`：用注册令牌登记后在 `state.json` 中，用设备令牌安装时是 `config.yaml` 中的 `token:` 行。要把它迁移到软件包，用与之前相同的服务端地址运行安装命令。两种情况都不需要令牌，因为路由器保存着自己的设备令牌：

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --hub https://<hub>
```

包管理器确认可以安装软件包之后，脚本会：

- 停止并停用旧服务，把它的 init 脚本和二进制移到一旁，不运行它们；
- 把 `state.json` 和 `machine-id` 从 `/etc/ovp-agent` 复制到 `/etc/omniviewplus`，这样路由器仍是原来的设备，历史数据也保留；
- 如果设备令牌只在 `config.yaml` 的 `token:` 行中，用 `uci batch` 把它写入 `/etc/config/omniviewplus` 的 `token` 选项，令牌不会出现在命令行或环境变量中。命令中给出的令牌或 UCI 中已有的令牌优先；
- 把 `/etc/ovp-agent/config.yaml` 改名为 `config.yaml.replaced-by-package`（权限 `0600`），因为软件包只从 `/etc/config/omniviewplus` 读取设置；
- 安装软件包。安装失败时，把旧的安装原样恢复。

如果旧的二进制还在时闪存剩余空间放不下软件包，脚本会给出提示，不安装软件包。这时先移除脚本安装，再运行一次安装命令。`--uninstall` 会保留 `/etc/ovp-agent` 及其中的设备令牌；在两条命令之间，路由器不受监控：

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --uninstall
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --hub https://<hub>
```

迁移之后 `/etc/ovp-agent` 仍留在路由器上，其中的 `config.yaml.replaced-by-package` 仍保存着旧的设备令牌，只有 root 可读。如果软件包安装失败，脚本已把旧的安装恢复，它会重新从 `/etc/ovp-agent` 运行，这时要保留这个目录。只有在软件包的服务在运行、旧服务已不存在、并且面板中显示路由器在线之后，才删除它。下面的命令先检查前两项，满足时才删除；以后执行 `--uninstall --purge` 也会删除它：

```sh
if [ ! -e /etc/init.d/ovp-agent ] && /etc/init.d/omniviewplus running; then rm -r /etc/ovp-agent; else echo "the old script install is still there or the package's service is not running: keep /etc/ovp-agent"; fi
```

要手动迁移，见[改用 OpenWrt 软件包](/zh/guide/install-script#openwrt-package)。

### 用 opkg 手动安装（OpenWrt 24.10） {#by-hand-opkg}

先确认 opkg 会校验签名：`/etc/opkg.conf` 中必须有 `option check_signature` 一行（默认就有）；它和 `/etc/opkg/*.conf` 都不能设置 `force_checksum` 或 `verify_program`，这两项会跳过或替换签名检查。安装脚本会拒绝这样的路由器。

软件源公钥的 SHA-256 必须等于你的服务端提供的安装脚本中固定的值。下面这段命令从服务端读取固定值，下载公钥并比较两者；只有两者相同时，才添加公钥和软件源并安装软件包，否则输出 `key NOT OK: stop here`，不做任何改动：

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

如果 `echo "$PIN"` 输出 64 个零（软件源建立之前的发布版本中的占位值），或者什么也不输出（v0.5.0 之前的服务端，其安装脚本中没有软件源的固定值），同样会得到 `key NOT OK`。这时请使用安装脚本，它会安装采集端二进制。不要用公钥的指纹（`usign -F`）代替 SHA-256 来比较：usign 在生成密钥时随机选取指纹，任何人都能把它抄进自己的密钥。指纹只用来给公钥文件命名。软件源那一行上方的注释行与安装脚本写入的相同；有了它，`install.sh --uninstall` 也能删除手动添加的软件源。然后按[配置](#配置)一节设置采集端。

### 用 apk 手动安装（OpenWrt 25.12） {#by-hand-apk}

先确认 apk 会校验签名：`/etc/apk/config`、`/lib/apk/config` 以及 `APK_CONFIG` 指定的文件（如果有）中，不能有 `allow-untrusted` 行（它关闭签名检查），也不能有 `keys-dir` 行（它改从 `/etc/apk/keys` 以外的目录读取公钥）。安装脚本会拒绝这样的路由器。

对 apk 公钥做同样的检查并据此决定是否安装，比较对象是 `FEED_APK_SHA256`：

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

与 opkg 一样，固定值为空或全为零，说明你的服务端还没有软件源公钥。然后按[配置](#配置)一节设置采集端。

无论用哪种包管理器，不需要中文页面时都可以去掉 `luci-i18n-omniviewplus-zh-cn`；没有 LuCI 时只安装 `omniviewplus-agent`。加入 `/etc/sysupgrade.conf` 的几行让公钥（apk 还有软件源文件）在保留配置的系统升级后仍然保留；`/etc/opkg/customfeeds.conf` 本来就会保留。

### 单个软件包文件 {#single-files}

每个带 OpenWrt 软件包的发布版本，也把这些包作为单个文件附带，供无法访问软件源的路由器使用，例如 `openwrt-24.10_mipsel_24kc_omniviewplus-agent_0.5.0-r1_mipsel_24kc.ipk`、`openwrt-25.12_mipsel_24kc_omniviewplus-agent-0.5.0-r1.apk`，以及名称以 `openwrt-24.10_luci-` 和 `openwrt-25.12_luci-` 开头、与架构无关的 LuCI 软件包，和名称以 `openwrt-24.10_omniviewplus-agent-clients` 和 `openwrt-25.12_omniviewplus-agent-clients` 开头的可选[按设备流量](/zh/guide/router-clients)软件包。只有软件源的索引用软件源密钥签名，这些文件本身没有签名，opkg 和 apk 安装本地文件时也不检查签名。能为它们担保的是发布版本中用发布密钥签名的 `SHA256SUMS`。由于镜像会同时提供这些文件和 `SHA256SUMS`，安装之前必须先检查这个签名。

这项检查在电脑上进行，而不是在路由器上（OpenWrt 默认没有 OpenSSL）。需要 Linux（Windows 上可用 WSL），以及 OpenSSL 3.0 或更新的版本（`openssl version`）和 GNU `sha256sum`。把以下文件放进同一个空目录：

- 发布版本的 `SHA256SUMS`、`SHA256SUMS.sig`，以及你需要的软件包文件；
- 同一发布版本的 `install-hub.sh`，它包含发布公钥。必须从你信任的仓库获取，不能从镜像获取，例如发布标签检出中的 `deploy/install-hub.sh`，或 `https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/deploy/install-hub.sh`。

在该目录中，把 `FILES` 设为你下载的软件包文件，然后整段执行。它依次检查：`install-hub.sh` 中有真正的发布公钥；`SHA256SUMS` 的签名能用该公钥验证；`SHA256SUMS` 中恰好以这个文件名（因而也是这个版本和架构）列出每个文件，这样旧的已签名文件无法冒充你要的文件；每个文件与它的那一行相符。任何一项失败都会停止；全部通过时，为每个文件输出 `verified`，并写出一个只有一行的 `.sha256` 文件，供路由器使用：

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

`pkeyutl` 必须输出 `Signature Verified Successfully`。如果这段命令停止，或者 `openssl` 低于 3.0、不认识 `-rawin`，不要安装这些文件。然后把每个软件包文件连同它的 `.sha256` 文件复制到路由器，例如 `scp -O openwrt-25.12_mipsel_24kc_omniviewplus-agent-0.5.0-r1.apk* root@192.168.1.1:/tmp/`。在路由器上，只有文件仍然相符时才会安装。opkg：

```sh
cd /tmp
F=openwrt-24.10_mipsel_24kc_omniviewplus-agent_0.5.0-r1_mipsel_24kc.ipk
if sha256sum -c "$F.sha256"; then opkg install "./$F"; else echo "checksum NOT OK: stop here"; fi
```

apk：

```sh
cd /tmp
F=openwrt-25.12_mipsel_24kc_omniviewplus-agent-0.5.0-r1.apk
if sha256sum -c "$F.sha256"; then apk add ca-bundle && apk add --allow-untrusted "./$F"; else echo "checksum NOT OK: stop here"; fi
```

apk 只有加上 `--allow-untrusted` 才会安装没有签名的软件包。这个参数会在这条命令安装的所有内容上关闭签名检查，包括它同时从已配置软件源获取的依赖。所以上面先用普通的 `apk add` 安装采集端的依赖 `ca-bundle`，让第二条命令只安装检查过的文件。安装 LuCI 文件时，先装好 `omniviewplus-agent`，再不加该参数执行 `apk add luci-base rpcd-mod-ucode`，然后用同样的方法安装 LuCI 文件。不要对没有通过上述两项检查的文件使用 `--allow-untrusted`。这样安装的软件包不会获得更新：新版本发布后，用同样的方法安装新文件。

### iStoreOS

OmniViewPlus 目前还不在 iStore 应用商店中。在 iStoreOS 上，请使用安装脚本，或按上文手动添加软件源：基于 OpenWrt 24.10 的版本按 opkg 的步骤，基于 25.12 的版本按 apk 的步骤。

## 配置

在 LuCI 中打开**服务 → OmniViewPlus**，填写服务端地址，以及在面板中获得的设备令牌或注册令牌，勾选**启用**，然后点击**保存并应用**。各字段与 `/etc/config/omniviewplus` 和采集端环境变量的对应关系如下（另见[采集端配置参考](/zh/reference/agent-config)）：

| LuCI 字段 | UCI 选项 | 环境变量 | 默认值 |
|---|---|---|---|
| 启用 | `enabled` | （为 `1` 时服务才会启动） | `0` |
| 服务端地址 | `hub` | `OVP_HUB` | 空 |
| 设备令牌 | `token` | （通过文件传递，见下文） | 空 |
| 注册令牌 | `enroll_token` | （通过文件传递，见下文） | 空 |
| 显示名 | `name` | `OVP_NAME` | 空：使用主机名 |
| 采集器 | `collectors` | `OVP_COLLECTORS` | `all` |
| 探测白名单 | `probe_allow` | `OVP_PROBE_ALLOW` | `local` |
| 探测中的写请求 | `probe_write` | 为 `1` 时设置 `OVP_PROBE_WRITE=true` | `0` |
| CA 文件 | `ca_file` | `OVP_CA_FILE` | 空 |
| 下载镜像 | `github_mirror` | `OVP_GITHUB_MIRROR` | 空 |
| WAN 探测目标 | `wan_ping_targets` | `OVP_WAN_PING_TARGETS` | `223.5.5.5,1.1.1.1` |
| 日志级别 | `log_level` | `OVP_LOG_LEVEL` | `info` |
| 上报按设备流量（只在装了可选包 `omniviewplus-agent-clients` 时出现） | `clients` | 为 `1` 时设置 `OVP_CLIENTS=true`，否则为 `OVP_CLIENTS=false` | `0` |

- 服务总会设置 `OVP_INSTALL_TYPE=package`、`OVP_STATE_DIR=/etc/omniviewplus` 和 `OVP_STATUS_FILE=/var/run/ovp-agent/status.json`。令牌不放进服务的环境变量，因为 `ubus call service list` 会显示环境变量：init 脚本把令牌写入 `/var/run/ovp-agent/credentials.yaml`（权限 `0600`，位于内存中），再用 `ovp-agent run --config` 加上这个文件启动采集端。
- 令牌字段从不显示已保存的令牌。占位文字说明是否已保存令牌；输入新值会替换它，留空则保留它，字段下方的复选框用来删除它。
- 路由器登记之后（状态区的**登记状态**一行会显示），采集端使用它保存在 `/etc/omniviewplus` 中的设备令牌，这时两个令牌字段都为空也可以勾选**启用**。如果设备令牌保存在**设备令牌**字段中、没有状态文件，这一行显示**已登记：设备令牌保存在下方的设置中**；这时清除该字段后就不能勾选启用。
- 服务端地址必须以 `http://` 或 `https://` 开头，不能含有 `@`：采集端用令牌登录，不用用户名和密码。
- **上报按设备流量**会采集你网络中设备的 MAC 地址、IP 地址和主机名，默认关闭。它及其隐私规则见 [OpenWrt 按设备流量](/zh/guide/router-clients)。
- WAN 探测目标只能是 IP 地址，最多 4 个。哪些接口算作 WAN，以及作为接入点使用的路由器该怎么处理，见[路由器的 WAN](/zh/reference/agent-config#router-wan)。

**这个页面只应由管理员访问。** 任何能修改 UCI 配置 `omniviewplus` 的人（通过 LuCI 或 `uci`），都可以把 `hub` 指向另一台服务器并拿到令牌。不要给其他 LuCI 用户访问 `luci-app-omniviewplus` 的权限或 UCI 的写权限。

**更换服务端。** 登记时保存的设备令牌属于路由器登记时所用的服务端。在已登记的路由器上修改 `hub` 而不填写令牌，采集端无法登录新的服务端，并在**最近错误**中显示这个错误。把路由器迁移到另一台服务端时，请同时填写从新服务端面板获得的令牌。

没有 LuCI 时，用 `uci` 设置选项。在 `uci set` 命令行中输入的令牌会出现在进程列表中，也会留在 shell 历史里。请像安装脚本那样，通过 here-document 把它交给 `uci batch`。先单独执行下面这一行，然后输入或粘贴令牌（不会显示）并按回车：

```sh
read -rs TOKEN
```

然后在同一个 shell 中执行下面这段命令。字母、数字、`_` 和 `-` 以外的输入会被拒绝：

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

设备令牌请把 `enroll_token` 换成 `token`。这段命令不会删除已保存的另一种令牌，而采集端优先使用设备令牌。要从设备令牌改为注册令牌，在 `commit` 之前加一行 `delete omniviewplus.main.token`；改为设备令牌时加 `delete omniviewplus.main.enroll_token`。安装脚本也是这样做的。

在命令行检查采集端（`ubus` 对象随 LuCI 页面一起安装）：

```sh
cat /var/run/ovp-agent/status.json
ubus call luci.omniviewplus status
logread | grep -E 'ovp-agent|omniviewplus'
```

以下情况下服务不会启动：服务端地址为空、含有 `@` 或不以 `http://`、`https://` 开头；没有令牌且路由器尚未登记；令牌含有字母、数字、`_` 和 `-` 以外的字符；脚本安装的 `/etc/init.d/ovp-agent` 仍处于启用状态或仍在运行。服务会记录原因（不含选项的值），用 `logread -e omniviewplus` 查看。采集端遇到网络错误不会退出。如果它连续 6 次在启动后一小时内退出，procd 会停止重启它；排除原因后执行 `/etc/init.d/omniviewplus restart`。

采集端只在路由器登记时写一次闪存（`/etc/omniviewplus`）。状态文件位于内存中的 `/var/run`。Wi-Fi 客户端数需要 `rpcd-mod-iwinfo`（随 LuCI 安装）；DHCP 租约数需要 dnsmasq。

## 升级

在路由器上，采集端不会自行替换，面板也不能向软件包安装推送升级；有新版本时面板会提示。用包管理器升级，第一行用于 opkg，第二行用于 apk。没有安装的软件包请从命令中去掉：

```sh
opkg update && opkg upgrade omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn
apk update && apk upgrade omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn
```

用 `--no-feed` 安装、或由安装脚本改为安装的采集端二进制，像其他 Linux 系统上的采集端一样升级（见[更新检查](/zh/guide/update-checks)）。

**系统升级。** 普通的 OpenWrt 系统升级会替换固件，删除你安装的软件包。保留配置时，它会保留 `/etc/config/omniviewplus`（软件包的 conffile）、`/etc/omniviewplus` 中的设备身份和令牌（列在 `/lib/upgrade/keep.d/omniviewplus-agent` 中）以及软件源和公钥。升级后再运行一次安装命令；不需要令牌，因为路由器保存着自己的设备令牌（在 `/etc/omniviewplus` 中或 `token` 选项中），它会以原来的设备身份重新上线，面板中不会多出重复的设备：

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --hub https://<hub>
```

也可以手动重新安装软件包，前两行用于 opkg，后两行用于 apk：

```sh
opkg update && opkg install luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn
/etc/init.d/omniviewplus enable && /etc/init.d/omniviewplus restart
apk update && apk add luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn
/etc/init.d/omniviewplus enable && /etc/init.d/omniviewplus restart
```

- 用在线固件选择器或 attended sysupgrade 生成的固件只包含官方软件源中的软件包，所以这类升级之后同样要重新安装 OmniViewPlus 的软件包。在本包进入它们使用的软件源之前，要得到已经包含 `omniviewplus-agent`、升级后不需要重装的固件，唯一的办法是用 Image Builder 自己构建；这一点尚未测试。
- 在 iStoreOS 上，升级后检查软件包是否还在（`ls /etc/init.d/omniviewplus`），不在就重新安装。
- 从基于 24.10 的版本升级到基于 25.12 的版本时，opkg 会被 apk 取代。升级后再运行一次安装命令，让它设置 apk 软件源。如果升级保留了 `/etc/omniviewplus`，路由器仍是原来的设备；否则请提供令牌，并在面板中删除旧设备。

## 卸载

使用安装脚本：

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --uninstall
```

它会停止服务，删除软件包、软件源、公钥、它在 `/etc/sysupgrade.conf` 中加入的行和 `/var/run/ovp-agent` 中的文件，如有脚本安装的服务也一并删除。它不运行 `ovp-agent`。它保留 `/etc/config/omniviewplus`、`/etc/omniviewplus` 和 `/etc/ovp-agent`，这样重新安装后仍是同一台设备。这些位置保存着设备令牌；路由器是从脚本安装迁移过来的，`/etc/ovp-agent/config.yaml.replaced-by-package` 中也有。要一并删除，加上 `--purge`，设备令牌随之丢失：

```sh
uclient-fetch -qO- https://<hub>/install.sh | sh -s -- --uninstall --purge
```

用 opkg 手动卸载（没有安装的软件包请从命令中去掉）：

```sh
opkg remove luci-i18n-omniviewplus-zh-cn luci-app-omniviewplus omniviewplus-agent
for fp in $(sed -n 's/^# omniviewplus key \([0-9a-f]\{16\}\)$/\1/p' /etc/opkg/customfeeds.conf); do
  rm -f "/etc/opkg/keys/$fp"
  sed -i "/^\/etc\/opkg\/keys\/$fp\$/d" /etc/sysupgrade.conf
done
sed -i '/^# omniviewplus key /d; /^src\/gz omniviewplus /d' /etc/opkg/customfeeds.conf
```

用 apk 手动卸载（同上）：

```sh
apk del luci-i18n-omniviewplus-zh-cn luci-app-omniviewplus omniviewplus-agent
rm -f /etc/apk/keys/omniviewplus.pem /etc/apk/repositories.d/omniviewplus.list
sed -i '/^\/etc\/apk\/keys\/omniviewplus\.pem$/d; /^\/etc\/apk\/repositories\.d\/omniviewplus\.list$/d' /etc/sysupgrade.conf
```

手动删除软件包同样会保留配置和设备令牌。下面的命令会删除它们以及早先脚本安装留下的文件。与 `--purge` 一样，这无法撤销：设备令牌随之丢失，重新安装需要新的令牌，设备会在面板中显示为一台新设备。请在删除软件包之后再执行：

```sh
rm -rf /etc/config/omniviewplus /etc/omniviewplus /etc/ovp-agent
```

最后在面板中删除该设备。

## 已知限制

- 服务端没有路由器版本的包。
- 软件源只包含[适用版本](#适用版本)中列出的架构。其他架构上，安装脚本安装不带 LuCI 页面的采集端二进制，有些目标则完全没有采集端（见[没有采集端的目标](#unsupported)）。
- 只有服务端提供的安装脚本中固定了软件源公钥时，才会使用软件源。软件源建立之前的发布版本会安装采集端二进制。
- 原版 OpenWrt 的系统升级会删除这些软件包，需要按[升级](#升级)一节重新安装。
- 在已登记的路由器上更换服务端，需要从新服务端获得的令牌。
- 能写 UCI 配置 `omniviewplus` 的人都可以把令牌转走：LuCI 与 UCI 的访问权限只给管理员。
- WAN 探测目标只能是 IP 地址，最多 4 个。在有多条 WAN 的路由器上，采集端启动时已经断开的上联，要等它恢复一次之后才会上报（见[路由器的 WAN](/zh/reference/agent-config#router-wan)）。
- Wi-Fi 客户端数需要 `rpcd-mod-iwinfo`；DHCP 租约数需要 dnsmasq。
- 这些软件包不在 OpenWrt 官方软件源中，也不在 iStore 中。
- 软件源托管在 GitHub Pages 上。访问 GitHub Pages 较慢或无法访问时，可以用 `--feed-url` 指定软件源的副本，或者安装单个软件包文件。

## 验证状态

**未验证。**

目前还没有人在真实路由器上按本页操作过。每个带 OpenWrt 软件包的发布版本在发布前都会运行一项自动测试：在 OpenWrt 24.10 和 25.12 官方的 x86_64 根文件系统容器中，用安装脚本安装 x86_64 软件包，把采集端连接到真实的服务端，检查 `ubus call luci.omniviewplus status` 和服务端中的设备，然后再卸载。其他架构的软件包以同样的方式构建，但还没有在设备上运行过。计划在真实路由器上进行的测试列在 [`docs/verification/p3-openwrt-agent.md`](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p3-openwrt-agent.md) 中。欢迎把你自己路由器上的结果以 issue 的形式反馈。
