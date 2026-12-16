# 脚本安装

服务端提供两个采集端安装脚本，脚本里已经填好服务端自己的地址：

- `https://<服务端>/install.sh`：用于 Linux、macOS 和 FreeBSD（POSIX `sh`）
- `https://<服务端>/install.ps1`：用于 Windows（PowerShell）

获得完整命令最简单的办法，是在面板的**设置 → 设备 → 添加设备**中复制。

## Linux 与 macOS 采集端

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>
```

以 root 身份执行。脚本会：

1. 检测操作系统、CPU 架构和服务管理器。
2. 从你的服务端（`/dl/`）下载对应的采集端；失败时回退到 GitHub Releases。
3. 校验下载文件的 SHA-256。
4. 先运行一次下载的采集端，确认它能在本机运行。
5. 执行 `ovp-agent install`：把采集端复制到最终位置、写入配置文件并注册服务。

在 OpenWrt 上，脚本默认从 OmniViewPlus 的签名软件源安装软件包 `omniviewplus-agent`，装有 LuCI 时还安装 `luci-app-omniviewplus`；无法使用软件源时才回到上面的步骤。`--no-feed` 直接要求按上面的步骤安装。见 [OpenWrt、ImmortalWrt 与 iStoreOS](/zh/guide/install-openwrt)。

### 校验和能防什么

- 从你的服务端下载时，脚本用服务端的 `/dl/SHA256SUMS` 校验文件。这份清单由服务端自己生成，没有签名，所以它只能防止下载损坏，并且信任服务端。请给服务端配置 `https` 地址（`OVP_PUBLIC_URL`），否则网络路径上的任何人都能把文件和清单一起替换。
- 从 GitHub 下载时，脚本用发布版本的 `SHA256SUMS` 校验。脚本不检查签名文件 `SHA256SUMS.sig`，所以通过 `--github-mirror` 指定的镜像必须是你信任的。`ovp-agent update` 会检查签名；v0.4 及更新的采集端收到从面板推送的升级时也会检查（见[推送升级的签名校验](/zh/guide/update-checks#signed-push)）。
- 对 `https` 地址，脚本使用会校验证书的 `curl`、GNU `wget` 或 `uclient-fetch`。除非加上 `--insecure-download`（接受连接未经验证的风险），否则脚本拒绝使用 BusyBox `wget`。

### 已测试的平台

systemd 和 Docker 路径由 CI 与自动化测试覆盖。Windows 服务、launchd、procd、OpenRC 和 FreeBSD rc.d 的安装路径，在本版本中尚未在真实系统上测试过。在 OpenWrt 上，这既包括从软件源安装（有一项自动测试在 OpenWrt x86_64 容器中运行它），也包括安装采集端二进制：两者都还没有在真实路由器上测试过（见[验证状态](/zh/guide/install-openwrt#验证状态)）。欢迎反馈（请提交 issue）。

### 脚本参数

| 参数 | 含义 |
|---|---|
| `--hub <url>` | 服务端地址。默认使用提供该脚本的服务端 |
| `--token <token>` | 设备令牌，由**添加设备**生成。也可以从环境变量 `OVP_TOKEN` 读取 |
| `--enroll-token <token>` | 注册令牌，用一条命令登记多台机器。也可以从 `OVP_ENROLL_TOKEN` 读取 |
| `--name <name>` | 设备首次登记时使用的显示名 |
| `--github-mirror <prefix>` | 回退到 GitHub 下载时使用的镜像前缀 |
| `--no-service` | 只安装二进制，不注册服务（在 OpenWrt 上也不安装软件包） |
| `--no-feed` | OpenWrt：安装采集端二进制及其自带的服务 `/etc/init.d/ovp-agent`，不从 OmniViewPlus 软件源安装软件包 |
| `--feed-url <url>` | OpenWrt：使用软件源的这个副本，代替 `https://tsix2019.github.io/omniviewplus/openwrt`。只接受 `https`；它的公钥必须仍是脚本中固定的那一个，并且脚本在无法使用它时停止，不改为安装二进制 |
| `--enable-docker` | 允许采集端使用容器运行时的套接字，用于容器指标和日志。只对 systemd 生效。会让采集端等同于 root，见[容器与 SMART 数据的访问权限](/zh/reference/agent-config#privileges) |
| `--enable-smart` | 允许采集端用 `smartctl` 读取 SMART 数据。只对 systemd 生效。会让采集端等同于 root，见[容器与 SMART 数据的访问权限](/zh/reference/agent-config#privileges) |
| `--disable-docker`、`--disable-smart` | 收回授权。选择保存在配置文件里，所以不带这几个参数运行时会保留之前的授权 |
| `--enable-journal` | 让采集端的服务用户读取系统日志（加入 `systemd-journal` 组），用于「日志」标签页；采集端还要设置 `OVP_SYSTEM_LOGS=true`，服务端才能请求日志。只对 systemd 生效。可读取所有系统日志，但不会让采集端等同于 root，见[系统日志](/zh/reference/agent-config#system-logs)。`--enable-journal=false` 和 `--disable-journal` 收回授权 |
| `--probe-write` | 允许多步骤探测发送 `POST`、`PUT`、`DELETE` 请求、请求体和提取的值；不开启时只发送 `GET` 和 `HEAD`。对所有服务管理器都生效。`--probe-write=false` 关闭；不带这个参数运行时保留已保存的选择。见[探测中的写请求](/zh/reference/agent-config#probe-write) |
| `--insecure-download` | 允许用 BusyBox `wget` 下载 `https` 地址，它不校验证书。不推荐 |
| `--dry-run` | 只打印将要执行的操作，不做任何改动 |
| `--uninstall` | 移除服务和采集端，不运行已安装的二进制。配置文件、状态目录和服务用户会保留。在 OpenWrt 上，它删除软件包、软件源及其公钥，保留 `/etc/config/omniviewplus`、`/etc/omniviewplus` 和 `/etc/ovp-agent` |
| `--purge` | 只用于 OpenWrt，与 `--uninstall` 一起使用：同时删除 `/etc/config/omniviewplus`、`/etc/omniviewplus` 和 `/etc/ovp-agent`，设备令牌随之删除。在其他系统上脚本拒绝这个参数，请手动删除配置文件和状态目录 |

### 容器与 SMART 数据

在 systemd 下，采集端以非特权用户运行，访问不了 Docker 套接字和磁盘，所以在你允许之前，容器和 SMART 都显示为「不支持」。这两项权限都需要主动开启，因为每一项都会让采集端的服务用户等同于 root：

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token> --enable-docker --enable-smart
```

要收回，带 `--disable-docker` 和/或 `--disable-smart` 再运行一次脚本。不带这些参数运行时，脚本沿用配置文件里的选择。这些参数只改 systemd 单元：在 OpenRC 下采集端两项权限都拿不到；在 procd 和 launchd 下它本来就以 root 运行。详细说明（包括 NVMe 盘）见[容器与 SMART 数据的访问权限](/zh/reference/agent-config#privileges)。

### 从开发版本升级采集端 {#upgrade-from-v01}

v0.4.0 是首个公开发布的版本，首次安装无需理会本节。本节只针对用更早的开发版本安装的采集端，即在容器和 SMART 采集器加入之前从源码构建的版本。从面板推送的升级和 `ovp-agent update` 只替换采集端二进制，服务定义仍是那次安装时写的那份。新采集器照样会运行，不需要额外权限的（例如温度、大多数 GPU、存储池和系统服务）会开始上报。要采集容器指标和日志、SMART 数据，请在那台机器上带 `--enable-docker` 或 `--enable-smart` 重新运行安装脚本，这是把权限写进 systemd 单元的唯一途径。脚本和首次安装时一样需要令牌（`--token`、`--enroll-token` 或 `OVP_TOKEN`），但不要用**添加设备**给出的命令，它会为这台机器再建一台设备：请用设备所在行的**轮换令牌**，或设备所在分组的注册令牌，见[转换已有的安装](#switch-to-root-layout)。用注册令牌再运行一次会怎样，见[多台机器用同一条命令](#多台机器用同一条命令)。

以后若要把采集端回退到这样的版本，请注意[配置文件与旧版采集端](/zh/reference/agent-config#older-agents)。

### 不让令牌出现在进程列表中

通过 `--token` 或 `--enroll-token` 给出的令牌是命令行的一部分，脚本运行期间，机器上的其他用户可以在进程列表中看到命令行。`sudo OVP_TOKEN=<token> sh ...` 同样如此，因为 sudo 是以参数形式收到令牌的。脚本自己把令牌交给 `ovp-agent install` 时用的是环境变量，而不是参数。

要让令牌不出现在任何命令行上，先把它放进自己的环境变量，再让 sudo 带过去（sudo 1.8.21 及以上）：

```sh
read -rs OVP_TOKEN && export OVP_TOKEN; echo
curl -fsSL https://mon.example.com/install.sh | sudo --preserve-env=OVP_TOKEN sh -s -- --hub https://mon.example.com
```

`read -s` 是 bash 的功能。在 `sh`、`dash` 或 BusyBox `ash` 中，需要自己关闭终端回显：

```sh
stty -echo; read -r OVP_TOKEN; stty echo; echo
export OVP_TOKEN
```

在 root shell 里，先导出 `OVP_TOKEN`，再不加 sudo 执行 `sh -s -- --hub ...`。直接输入 `export OVP_TOKEN=<token>` 也可以，但会把令牌留在 shell 历史里。

### 服务管理器

| 系统 | 服务定义 | 运行身份 |
|---|---|---|
| systemd | `/etc/systemd/system/ovp-agent.service`，带加固选项；以及[升级助手](#upgrade-helper)的单元 `ovp-agent-upgrade.path` 和 `ovp-agent-upgrade.service` | 专用用户 `ovp-agent`；升级助手以 `root` 运行 |
| OpenRC | `/etc/init.d/ovp-agent` | 专用用户 `ovp-agent` |
| procd（OpenWrt，采集端二进制） | `/etc/init.d/ovp-agent`，带自动重启 | `root` |
| procd（OpenWrt，软件包） | 软件包 `omniviewplus-agent` 提供的 `/etc/init.d/omniviewplus`，带自动重启 | `root` |
| launchd（macOS） | `/Library/LaunchDaemons/com.tsix2019.omniviewplus.agent.plist` | `root` |
| rc.d（FreeBSD） | `/usr/local/etc/rc.d/ovp_agent`，经 `daemon(8)` 运行采集端，见 [FreeBSD](/zh/guide/install-freebsd) | 专用用户 `ovp-agent` |

### 文件的位置

| 系统 | 采集端二进制 | 配置文件 | 状态目录 |
|---|---|---|---|
| systemd | `/opt/ovp-agent/ovp-agent`，属于 `root`（并链接为 `/usr/local/bin/ovp-agent`） | `/etc/ovp-agent/config.yaml` | `/var/lib/ovp-agent`，其中有升级助手的投递目录 `/var/lib/ovp-agent/upgrade` |
| OpenRC | `/opt/ovp-agent/ovp-agent`，属于服务用户（并链接为 `/usr/local/bin/ovp-agent`） | `/etc/ovp-agent/config.yaml` | `/var/lib/ovp-agent` |
| procd（OpenWrt，采集端二进制） | `/usr/bin/ovp-agent` | `/etc/ovp-agent/config.yaml` | `/etc/ovp-agent`（这样重启后不会丢失） |
| procd（OpenWrt，软件包） | `/usr/bin/ovp-agent` | `/etc/config/omniviewplus`（UCI） | `/etc/omniviewplus` |
| launchd（macOS） | `/usr/local/bin/ovp-agent` | `/usr/local/etc/ovp-agent/config.yaml` | `/usr/local/var/ovp-agent` |
| rc.d（FreeBSD） | `/opt/ovp-agent/ovp-agent`，属主为服务用户（同时链接为 `/usr/local/bin/ovp-agent`） | `/usr/local/etc/ovp-agent/config.yaml` | `/var/db/ovp-agent` |

配置文件里保存着令牌，所以只有 `root` 可读；在 systemd 和 OpenRC 上，服务用户也可读。如果系统没有受支持的服务管理器，`ovp-agent install` 会给出提示并停止；这时请用自己的守护程序运行 `ovp-agent run`。

### systemd 上的升级助手 {#upgrade-helper}

从 v0.4 起，systemd 安装让采集端程序不受服务用户控制：`/opt/ovp-agent` 和 `/opt/ovp-agent/ovp-agent` 属于 `root`（权限 `0755`），以 `ovp-agent` 身份运行的采集端无法修改它们。推送的升级改由一个特权助手完成：

1. 采集端照常校验升级（见[推送升级的签名校验](/zh/guide/update-checks#signed-push)），然后把新二进制、`SHA256SUMS`、`SHA256SUMS.sig` 和一个请求放进它的投递目录 `<state_dir>/upgrade`（`/var/lib/ovp-agent/upgrade`，权限 `0700`）。
2. `ovp-agent-upgrade.path` 发现请求后，启动 `ovp-agent-upgrade.service`，一个以 root 运行的一次性服务。这个单元先用 `sh` 和 `stat` 检查 `/opt/ovp-agent` 及其中的二进制属于 root、不是符号链接、只有 root 能写入；不满足就拒绝运行。
3. 它以 `ovp-agent upgrade-helper` 运行已安装的、归 root 所有的二进制。助手不信任投递目录中的任何内容：它用自己内置的公钥验签，只接受本机所需、恰为请求版本且比当前版本新的文件，把它复制进 `/opt/ovp-agent` 并核对复制结果的哈希，然后替换二进制，旧版本保留为 `ovp-agent.bak`。
4. 采集端以新版本重启。之后的确认，或者 60 秒内未被服务端接受时的回滚，同样经助手完成。

助手单元没有网络，只有能力 `CAP_DAC_OVERRIDE`（用于进入投递目录），并且只能写入 `/opt/ovp-agent` 和状态目录。助手需要发布公钥：安装在 systemd 上的开发构建（占位公钥）完全收不到推送的升级，助手会拒绝每一个安装请求。

OpenRC 和 Windows 保持原来的布局：程序目录归服务账户所有，由它自己替换二进制（见[以 root 身份运行采集端](#root-and-force)）。procd 和 launchd 本来就以 root 运行采集端，没有变化。

#### 转换已有的安装 {#switch-to-root-layout}

本节只针对 v0.4.0（首个公开发布的版本）之前用开发版本在 systemd 上安装的采集端。这样的采集端收到推送的升级后仍保持旧布局：推送升级从不改变布局。要转换，先把服务端升级到 v0.4.0 或更新版本，然后在这台机器上重新执行安装命令。脚本需要令牌，而**添加设备**给出的命令在这里不适用：它会新建一台设备，这台机器随后就会出现两次。请改用以下任一方式：

- 在**设置 → 设备**中该设备所在行点击**轮换令牌**。它为这台设备签发新令牌，并给出带新令牌的安装命令。旧令牌立即失效，采集端在你于这台机器上执行新命令之前一直处于断开状态，所以请马上执行。
- 用该设备当前分组的注册令牌，配合 `--enroll-token`。服务端按指纹识别这台机器，保留原设备，并占用该令牌的一次使用次数（见[多台机器用同一条命令](#多台机器用同一条命令)）。

本页其他地方说「重新执行安装命令」时也是如此。脚本从服务端下载并校验采集端，再运行它的 `install`，它会：

- 把 `/opt/ovp-agent` 改归 root、权限设为 `0755`，然后只删除采集端自己留在其中的内容（`ovp-agent.bak`、`ovp-agent.failed` 和临时文件），并用一份新的、归 root 所有的副本替换二进制；
- 在不跟随符号链接的前提下，为服务用户创建投递目录 `<state_dir>/upgrade`；
- 写入并启用两个助手单元，然后重启采集端。

`--dry-run` 会写明这一点："make /opt/ovp-agent and the binary root's, and register the upgrade helper units"。如果 `/opt/ovp-agent` 中还有其他内容，例如中断的 `ovp-agent update` 留下的 `.ovp-update-*` 目录，安装会停止并给出它的名字，同时说明如何安全地手动删除；删除后再执行一次安装。

- **不要手动修改 `/opt/ovp-agent` 的属主**（例如 `chown -R root`）：请重新执行安装命令。它转换目录时不会遍历服务用户可能换成符号链接的任何内容，会拒绝不是它创建的内容，还会设置投递目录和单元，这些都是 `chown` 做不到的。
- **不要在采用 root 布局的机器上执行 v0.4.0 之前的开发版本服务端给出的安装命令。** 旧的安装程序会把 `/opt/ovp-agent` 交还给服务用户。之后助手单元会拒绝运行（日志中写明 `/opt/ovp-agent` 必须属于 root），推送升级随之停止，直到你再次执行当前的安装命令。

#### 排错

```sh
systemctl status ovp-agent-upgrade.path ovp-agent-upgrade.service
journalctl -u ovp-agent-upgrade
```

助手会记录每个请求及其结果。助手 2 分钟内没有应答的推送会失败，提示 "the upgrade helper did not answer within 2 minutes"。

路径单元每分钟最多启动助手 10 次，助手服务每分钟最多接受 10 次启动。采集端每次升级、确认或回滚只写一个请求，所以只有投递目录被灌满请求或遭到破坏（例如属主或权限被改动）时才会达到这些上限。这时单元以 `trigger-limit-hit` 或 `start-limit-hit` 失败，推送升级随之停止。在此期间，助手已经完成的升级也无法确认：采集端保留着备份，之后每次推送都只会让采集端重启、再次尝试确认，而不会升级它。恢复方法：排除原因（重新执行安装命令可以修复投递目录），等待一分钟，然后执行：

```sh
systemctl reset-failed ovp-agent-upgrade.path ovp-agent-upgrade.service
systemctl start ovp-agent-upgrade.path
```

`systemctl cat ovp-agent-upgrade.path` 也写有这些步骤。在这一分钟内只执行 `reset-failed` 并不能解除上限。

### 以 root 身份运行采集端 {#root-and-force}

二进制归谁所有取决于服务管理器：

- **systemd（v0.4 起）：** `/opt/ovp-agent` 及其中的二进制属于 root，所以可以以 root 身份运行已安装的二进制：`install`、`uninstall`、`update` 和 `diagnose` 都可以用 `sudo /opt/ovp-agent/ovp-agent ...` 执行。
- **OpenRC，以及 v0.4 之前安装、尚未转换的 systemd 安装：** `/opt/ovp-agent` 及其中的二进制属于服务用户 `ovp-agent`，这样采集端才能自行升级。这也意味着，攻击者一旦控制了采集端服务，就能替换这个二进制；之后如果 root 运行它，被替换的程序就以 root 身份运行。因此，在这些系统上绝不要以 root 身份运行已安装的二进制。

为此，`ovp-agent install`、`ovp-agent uninstall`、`ovp-agent update` 和 `ovp-agent diagnose` 以 root 身份启动时，会先检查自己所在的文件（`diagnose` 不需要 root，但运行的是同一个二进制）：该文件及其所在目录必须属于 root，且其所属组和其他用户都不能写入。不满足时，命令会停止并说明原因。在 OpenRC 上，以及尚未转换的 systemd 安装中，已安装的 `/opt/ovp-agent/ovp-agent` 按设计永远通不过这项检查；在 systemd 上，拒绝信息会提示你重新执行安装命令，由它把安装[转换](#switch-to-root-layout)为 root 布局。请改用以下方式：

- 安装、重新安装或修复服务：再次运行安装脚本。它会下载并校验一份新的副本（属于 root），然后运行这份副本。
- 卸载：使用 `install.sh --uninstall`（见下文）。脚本自己停止并移除服务，从不运行已安装的二进制。
- 在 OpenRC 上从命令行升级：以拥有该二进制的服务用户身份执行升级，然后重启服务：`sudo -u ovp-agent /opt/ovp-agent/ovp-agent update`，再执行 `rc-service ovp-agent restart`。从面板推送的升级不需要这两步。
- 诊断：同样以服务用户身份运行 `diagnose`：`sudo -u ovp-agent /opt/ovp-agent/ovp-agent diagnose`。在 systemd 上，这也是查看服务所见内容的方法。

请写出完整路径 `/opt/ovp-agent/ovp-agent`：在 RHEL 等系统上，`sudo` 只在它的 `secure_path` 中查找命令，而其中不包含 `/usr/local/bin`。系统没有安装 `sudo` 时，改用 `su -s /bin/sh ovp-agent -c '<命令>'`。服务用户没有登录 shell，所以 `su` 需要加上 `-s /bin/sh`。如果 `doas` 配置为允许 root 使用（默认通常不允许），也可以用 `doas -u ovp-agent <命令>`。

`--force` 把拒绝改为警告。它用于你自己检查过的二进制，例如你下载、用 `SHA256SUMS` 校验并以自己的用户身份解压的发布版本：这个文件属于你而不属于 root。不要对已安装的二进制使用它。

这项检查在二进制内部进行，所以拦不住已经被替换的二进制。它保证的是：这里记载的命令和脚本绝不会以 root 身份运行服务用户的文件。在 procd 下，采集端以 root 身份运行，二进制及其目录都属于 root，所以检查能通过。在 macOS 上，`/usr/local/bin` 属于 root 时同样能通过；属于 root 且 `admin` 组可写的 `/usr/local/bin` 也被接受，因为 `admin` 组的成员本来就能成为 root。但在装有 Homebrew 的 Intel Mac 上，`/usr/local/bin` 通常属于安装 Homebrew 的用户。这时检查会拒绝已安装的二进制，请用 `install.sh --uninstall` 卸载采集端。还要注意，这个用户能够替换 launchd 以 root 身份运行的二进制。

### 卸载

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --uninstall
```

脚本通过服务管理器（`systemctl`、`rc-service` 和 `rc-update`、OpenWrt 上的 init 脚本，或 `launchctl`）停止并移除服务，然后删除二进制和 `/opt/ovp-agent`。在 systemd 上，它先停止并移除升级助手的单元。它不运行已安装的 `ovp-agent`。归 root 所有的 `/opt/ovp-agent`（v0.4 起的 systemd 安装）会被直接删除，除非其中有其他账户能写入的目录；这时脚本会停止并给出它的名字。在 OpenRC 上，以及尚未转换的 systemd 安装中，`/opt/ovp-agent` 属于服务用户，服务用户可能在删除过程中把其中的某个目录换成符号链接，所以 root 从不遍历这个目录。脚本改为以 `ovp-agent` 用户的身份（通过 `su`）删除其中的内容，这样即使链接被替换，能删到的也只是该用户本来就能删除的文件。随后 root 删除已经清空的目录。如果有剩余内容，例如服务用户无法删除的文件，脚本会列出它并停止，请手动删除。缺少 `su` 时，脚本也会这样停止。手动删除时，要么先结束该用户的所有进程（`pkill -KILL -u ovp-agent`，然后确认 `pgrep -u ovp-agent` 没有任何输出），再以 root 身份删除；要么以 `ovp-agent` 用户的身份清空目录（该用户只能清空，不能删除目录本身），再以 root 身份执行 `rmdir /opt/ovp-agent`。在这些进程可能仍在运行时，不要直接执行 `sudo rm -rf /opt/ovp-agent`，否则符号链接的竞争问题又会出现。

在装有软件包的 OpenWrt 上，脚本停止服务 `/etc/init.d/omniviewplus`，用 opkg 或 apk 删除软件包，然后删除 OmniViewPlus 软件源、它的公钥和它在 `/etc/sysupgrade.conf` 中加入的行，如果旁边还有采集端二进制的安装，也一并删除。在 OpenWrt 上它保留 `/etc/config/omniviewplus`、`/etc/omniviewplus` 和 `/etc/ovp-agent`，这样重新安装后仍是同一台设备；`--uninstall --purge` 会把它们连同设备令牌一起删除。见 OpenWrt 页面的[卸载](/zh/guide/install-openwrt#卸载)一节。

### 改用 OpenWrt 软件包 {#openwrt-package}

从 v0.5.0 起，OpenWrt 有专门的软件包 `omniviewplus-agent`：配置在 `/etc/config/omniviewplus`，以服务 `/etc/init.d/omniviewplus` 运行，状态保存在 `/etc/omniviewplus`。用本脚本加 `--no-feed`、用本脚本的早期版本或用 `ovp-agent install` 安装的采集端，则使用 `/etc/init.d/ovp-agent` 和 `/etc/ovp-agent`。两个采集端会把同一台路由器上报两次，所以只要 `/etc/init.d/ovp-agent` 仍处于启用状态或仍在运行，软件包的服务就不启动，原因可用 `logread -e omniviewplus` 查看。

安装脚本会替你完成迁移：在路由器上用相同的 `--hub`、不加 `--no-feed` 再运行一次即可。不需要令牌，因为路由器保存着自己的设备令牌。脚本会停止并停用旧服务，把 `state.json` 和 `machine-id` 复制到 `/etc/omniviewplus`，把 `/etc/ovp-agent/config.yaml` 改名为 `config.yaml.replaced-by-package`，然后安装软件包；安装失败时，把旧的安装原样恢复。详细说明（包括闪存放不下两者时怎么办）见[从脚本安装迁移](/zh/guide/install-openwrt#from-script-install)。

如果要手动迁移并保留设备及其历史数据，请在安装软件包之前执行：

```sh
/etc/init.d/ovp-agent stop
mkdir -p /etc/omniviewplus
for f in state.json machine-id; do
  [ -f /etc/ovp-agent/$f ] && cp -p /etc/ovp-agent/$f /etc/omniviewplus/
done
/usr/bin/ovp-agent uninstall
```

`ovp-agent uninstall` 删除 `/etc/init.d/ovp-agent` 和 `/usr/bin/ovp-agent`，保留 `/etc/ovp-agent`。然后安装软件包，并填写与之前相同的服务端地址，因为保存的令牌只对这个地址有效：

```sh
uci set omniviewplus.main.hub='https://mon.example.com'
uci set omniviewplus.main.enabled='1'
uci commit omniviewplus
/etc/init.d/omniviewplus restart
```

如果 `/etc/ovp-agent/config.yaml` 中有 `token:` 一行，说明采集端用的是设备令牌而不是注册令牌：请同样用 `uci set omniviewplus.main.token=...` 填入这个值。面板中显示设备在线后，删除 `/etc/ovp-agent`。

如果已经装了软件包，`ovp-agent uninstall` 会拒绝运行，因为二进制此时归软件包所有。这时请按上文复制 `state.json` 和 `machine-id`，然后手动移除旧服务并启动软件包的服务：

```sh
/etc/init.d/ovp-agent stop
/etc/init.d/ovp-agent disable
rm /etc/init.d/ovp-agent
/etc/init.d/omniviewplus start
```

软件包支持 x86_64、aarch64、带 FPU 的 ARMv7、mipsel、mips、riscv64，以及支持 SSE2 的 32 位 x86（`x86/generic` 目标）。没有 FPU 的 ARMv7 目标（例如 `bcm53xx`，即 Netgear R7000、华硕 RT-AC68U 等）以及 `x86/legacy`、`x86/geode` 目标没有这个软件包，因为采集端二进制无法在这些处理器上运行。采集端二进制约占 11 MB 闪存。软件源只提供其中一部分包架构的软件包，列表见 [OpenWrt 页面](/zh/guide/install-openwrt#适用版本)。

## Windows 采集端

以管理员身份打开 PowerShell，执行**添加设备**对话框为 Windows 给出的命令，形如（面板会填好服务端地址和令牌）：

```powershell
& ([scriptblock]::Create((irm https://mon.example.com/install.ps1))) -Hub https://mon.example.com -Token <token>
```

脚本把采集端安装到 `%ProgramFiles%\OmniViewPlus\agent\`，并注册名为 `OmniViewPlusAgent` 的 Windows 服务。配置文件和状态目录在 `%ProgramData%\OmniViewPlus\agent\` 下。它提供与 `install.sh` 同等的功能，参数为 PowerShell 写法：`-Hub`、`-Token`、`-EnrollToken`、`-Name`、`-GithubMirror`、`-NoService`、`-ProbeWrite`、`-Uninstall`、`-DryRun`。Windows 采集端提供 amd64 和 arm64 构建。校验和的检查方式与 `install.sh` 相同。

`-ProbeWrite` 对应 `--probe-write`：允许多步骤探测发送写请求；`-ProbeWrite:$false` 重新关闭；不写则保留已保存的选择。与 `-NoService` 同用时它不起作用，脚本会给出警告，请改为在 `config.yaml` 中设置 `probe_write`。Windows PowerShell 5.1 无法把 `-ProbeWrite:$false` 传给用 `powershell -File install.ps1` 启动的脚本；请按上面的方式以脚本块运行，或者使用 PowerShell 7。

服务以它自己的虚拟账户 `NT SERVICE\OmniViewPlusAgent` 运行。这个账户由 Windows 管理，不与其他服务共用。它可以修改程序目录（自行升级需要）、读取配置文件、写入状态目录；普通用户这些都做不到。在旧版本（以 `LocalService` 运行）之上重新安装时，服务会改用新账户，并移除 `LocalService` 对程序目录的权限。从面板推送的升级不会更改账户，所以这样的采集端会继续以 `LocalService` 运行，直到你再次运行 `install.ps1`。

Windows 上没有 systemd 的升级助手，布局不变。由于服务账户可以修改程序目录，这里适用与 OpenRC 相同的规则：在管理员提示符下，从 `%ProgramFiles%\OmniViewPlus\agent\` 运行的 `ovp-agent.exe install`、`uninstall`、`update` 和 `diagnose` 会拒绝执行，除非加上 `--force`（见[以 root 身份运行采集端](#root-and-force)）。请改为在非管理员提示符下运行 `diagnose`。只有管理员和服务可以读取 `config.yaml`，所以要让它使用一份空配置：`& 'C:\Program Files\OmniViewPlus\agent\ovp-agent.exe' diagnose --config NUL`。要重新安装或从服务端获取最新的采集端，请再次运行 `install.ps1`。`-Uninstall` 通过服务管理器停止并删除服务，不运行已安装的 `ovp-agent.exe`。

直接写在命令里的令牌会保存进 PowerShell 历史记录，在开启了脚本块日志的机器上还会进入事件日志。要避免这一点，先把令牌放进环境变量，命令里不再写这个参数：

```powershell
$env:OVP_TOKEN = Read-Host -Prompt 'device token'
& ([scriptblock]::Create((irm https://mon.example.com/install.ps1)))
```

## 多台机器用同一条命令

1. 在**设置 → 设备**中点击**新建注册令牌**。可以设置有效天数（`0` 表示永不过期）、使用上限（`0` 表示不限）以及新设备自动加入的分组。
2. 在每台机器上执行带 `--enroll-token` 的命令：

   ```sh
   curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --enroll-token <token>
   ```

首次连接时，服务端创建设备并为它签发独立的设备令牌，采集端把令牌保存在自己的状态目录中。服务端通过机器指纹识别机器，所以在同一台机器上执行两次不会产生第二台设备。在服务端已经认识的机器上再次执行时，需要该设备当前分组下一个可用的注册令牌（未过期，且还有剩余使用次数），并且和登记新机器一样，会用掉该令牌的一次使用次数。已用尽、已过期或属于其他分组的令牌会被拒绝，此后采集端每 5 分钟才重试一次。如果设备已被移到其他分组，请使用那个分组的令牌。

## 检查安装结果

```sh
ovp-agent version    # 版本与联系方式
ovp-agent diagnose   # 每个采集器执行一次采集并打印结果，同时列出本平台不支持的项
```

某项指标缺失时，先运行 `ovp-agent diagnose`。在 systemd 和 OpenRC 上，请以服务用户身份运行，看到的就是服务所见的结果：`sudo -u ovp-agent /opt/ovp-agent/ovp-agent diagnose`。你自己的用户无法读取保存着令牌的配置文件，所以以自己的用户运行时，要让 `diagnose` 使用一份空配置：`ovp-agent diagnose --config /dev/null`。`diagnose` 不需要令牌；如果配置文件设置了 `collectors`，请再加上 `--collectors`。以 root 身份运行时，它会拒绝运行服务用户的二进制（见[以 root 身份运行采集端](#root-and-force)）。采集端的配置项见[采集端配置](/zh/reference/agent-config)。

## 不用 Docker 运行服务端

### 使用 systemd 安装脚本

仓库中的 `deploy/install-hub.sh` 会在 Linux（amd64、arm64 或 armv7）上把 `ovp-hub` 安装为 systemd 服务。从发布标签下载脚本（这里是 `v0.5.0`，请换成最新的发布版本），不要从分支下载；阅读后再以 root 身份执行：

```sh
curl -fsSLO https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/deploy/install-hub.sh
less install-hub.sh
sudo sh install-hub.sh
```

脚本下载最新版本并校验（见下文），安装到 `/opt/ovp-hub`（数据目录 `/var/lib/ovp-hub`），创建 `ovp-hub` 用户并启动 `ovp-hub` 服务。配置写在 `/etc/ovp-hub/ovp-hub.env` 中，脚本会创建这个文件并附上被注释掉的示例，修改后重启服务即可。再次执行脚本即为升级。参数：

| 参数 | 含义 |
|---|---|
| `--github-mirror URL` | GitHub 下载地址的前缀。发布版本仍然向 `api.github.com` 查询，并且签名必须通过校验（见下文） |
| `--version X.Y.Z` | 安装这个版本而不是最新版本，可以带前缀 `v`。使用 `--github-mirror` 且无法访问 `api.github.com` 时必须指定 |
| `--uninstall` | 停止并删除服务与程序文件。`/opt/ovp-hub` 属于 `ovp-hub` 用户，所以脚本以该用户的身份删除其中的内容，再以 root 删除已清空的目录，并列出未能删除的内容 |
| `--purge` | 与 `--uninstall` 一起使用：用同样的方式删除数据目录，并删除整个配置目录 `/etc/ovp-hub`，包括你放在 `ovp-hub.env` 旁边的证书、密钥等任何文件 |
| `--dry-run` | 只打印将要执行的操作，不做任何改动；使用镜像时还会说明本机的 OpenSSL 能否校验签名 |

脚本完成后，打开 `http://<this-host>:4399` 创建管理员。初始化向导会要求输入一次性安装码：`sudo cat /var/lib/ovp-hub/setup-code`，或在 `journalctl -u ovp-hub` 中查找包含 `setup_code=` 的那一行。脚本结束时也会打印这两个位置。在管理员创建之前，每次重启都会生成新的安装码，见[常见问题](/zh/guide/faq)。

#### 脚本如何校验发布版本 {#hub-signature}

1. 向 `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` 查询最新版本的标签：直接访问，从不经过镜像；用 `--version` 指定版本时不查询。不用镜像时，如果无法访问该接口，脚本给出警告，改为取 `releases/latest` 下列出的最新服务端压缩包；使用镜像时则停止，并要求用 `--version` 指定版本。
2. 下载该版本的 `SHA256SUMS` 和 `SHA256SUMS.sig`（指定了镜像时经镜像下载），用脚本内置的发布公钥和 `openssl pkeyutl -verify -rawin` 验证 Ed25519 签名。这需要 OpenSSL 3.0 或更新版本；在信任 `openssl` 之前，脚本先用一组内置的测试签名检查它。
3. `SHA256SUMS` 必须恰好列出第 1 步所得版本的 `ovp-hub_<version>_linux_<arch>.tar.gz`，所以镜像无法用一个较旧的、同样签过名的发布来冒充。
4. 压缩包必须与它在清单中的 SHA-256 一致。

无法校验签名时的处理：

| 情况 | 不带 `--github-mirror` | 带 `--github-mirror` |
|---|---|---|
| 脚本中还没有正式的发布公钥（占位值） | 记录 "no release key is embedded in this script; skipping the SHA256SUMS signature check" 后继续安装，经 HTTPS 从 github.com 下载并校验 SHA-256 | 拒绝："release key not set"。在维护者生成正式密钥之前，无法经镜像安装 |
| 没有 `openssl`，或版本低于 3.0（OpenSSL 1.1.1 没有 `-rawin`：Debian 11、Ubuntu 20.04、RHEL 8 及其衍生版；BusyBox 和 slim 镜像没有 `openssl`） | 给出警告，只校验 SHA-256 | 拒绝，并给出解决办法（见下文）。没有跳过校验的参数 |
| 签名不匹配 | 拒绝 | 拒绝 |

Debian 12、Ubuntu 22.04 及更新版本、RHEL 9 默认装有 OpenSSL 3；Alpine 3.17 及更新版本请先执行 `apk add openssl`。

本机无法校验时，要经镜像安装，有以下办法：不用 `--github-mirror`；安装或升级到 OpenSSL 3.0 或更新版本；或者在另一台机器上手动校验，再手动安装压缩包，步骤如下。

1. 在装有 OpenSSL 3 的机器上，下载该发布的 `SHA256SUMS`、`SHA256SUMS.sig` 和 `ovp-hub_<version>_linux_<arch>.tar.gz`。把发布公钥保存为 `release-key.pem`；`install-hub.sh` 要取自你信任的仓库，而不是镜像。公钥是 `# BEGIN OVP RELEASE KEY` 与 `# END OVP RELEASE KEY` 之间 `RELEASE_KEY_PEM` 的值；要去掉 shell 的引号（`RELEASE_KEY_PEM='` 和结尾的 `'`），让文件里只有从 `-----BEGIN PUBLIC KEY-----` 到 `-----END PUBLIC KEY-----` 的几行。可以这样做：

   ```sh
   sed -n "/^RELEASE_KEY_PEM='/,/-----END PUBLIC KEY-----'/{s/^RELEASE_KEY_PEM='//;s/'\$//;p;}" install-hub.sh > release-key.pem
   ```

   在发布标签的代码检出中，`go run ./internal/ghrelease/cmd/relsign pem > release-key.pem` 会写出同样的文件。
2. 验证签名，确认清单中有你要的版本，再校验压缩包：

   ```sh
   openssl base64 -d -A -in SHA256SUMS.sig -out SHA256SUMS.sig.bin
   openssl pkeyutl -verify -pubin -inkey release-key.pem -rawin -in SHA256SUMS -sigfile SHA256SUMS.sig.bin
   grep ' ovp-hub_<version>_linux_<arch>.tar.gz$' SHA256SUMS
   sha256sum --check --ignore-missing SHA256SUMS
   ```

   `pkeyutl` 必须输出 "Signature Verified Successfully" 并以状态 0 退出，`sha256sum` 必须报告压缩包为 `OK`。任何一步失败都请停止。
3. 把压缩包和 `SHA256SUMS` 复制到服务端所在的机器。在那台机器上以 root 身份进入存放它们的目录，替换 `<version>` 和 `<arch>`，然后把下面的代码块整体执行：括号让它在子 shell 中运行，所以 `set -e` 会在第一条失败的命令处停止这段代码，而不会关闭你的 shell。它把压缩包复制进一个新建的临时目录，按 `SHA256SUMS` 校验这份副本的 SHA-256，再解压同一份副本，所以校验的文件就是安装的文件；压缩包里缺少 `ovp-hub` 或 `deploy/ovp-hub.service` 时它会停止；临时目录在结束时删除。首次安装：

   ```sh
   (
   set -e
   f=ovp-hub_<version>_linux_<arch>.tar.gz
   [ ! -e /opt/ovp-hub ] || { echo "/opt/ovp-hub exists: use the upgrade steps" >&2; exit 1; }
   x=$(mktemp -d)
   trap 'rm -rf "$x"' EXIT
   cp "$f" "$x/$f"
   line=$(grep " $f\$" SHA256SUMS)
   printf '%s\n' "$line" | (cd "$x" && sha256sum -c -)
   tar -xzf "$x/$f" -C "$x"
   [ -f "$x/ovp-hub" ] && [ -f "$x/deploy/ovp-hub.service" ] || { echo "$f lacks ovp-hub or deploy/ovp-hub.service" >&2; exit 1; }
   id ovp-hub >/dev/null 2>&1 || useradd --system --user-group --home-dir /var/lib/ovp-hub --no-create-home --shell /usr/sbin/nologin ovp-hub
   mkdir -p /opt/ovp-hub /etc/ovp-hub /var/lib/ovp-hub
   chmod 0700 /var/lib/ovp-hub
   chown ovp-hub:ovp-hub /var/lib/ovp-hub
   install -m 0755 -o ovp-hub -g ovp-hub "$x/ovp-hub" /opt/ovp-hub/ovp-hub
   if [ -d "$x/agents" ]; then cp -R "$x/agents" /opt/ovp-hub/agents; fi
   chown -R -h ovp-hub:ovp-hub /opt/ovp-hub
   ln -sf /opt/ovp-hub/ovp-hub /usr/local/bin/ovp-hub
   install -m 0644 "$x/deploy/ovp-hub.service" /etc/systemd/system/ovp-hub.service
   systemctl daemon-reload
   systemctl enable --now ovp-hub.service
   )
   ```

   在没有 `useradd` 的 Alpine 上，用 `addgroup -S ovp-hub` 和 `adduser -S -D -H -h /var/lib/ovp-hub -s /sbin/nologin -G ovp-hub ovp-hub` 创建用户。配置同样写在 `/etc/ovp-hub/ovp-hub.env` 中（权限 `0640`，属主 `root:ovp-hub`）。

   手动升级已有的安装时，绝不要直接复制进 `/opt/ovp-hub`：它属于服务用户，服务用户可能在其中放了符号链接，`cp` 或 `install` 会跟随它。请照脚本的做法：在旁边一个归 root 所有的目录里准备好文件，用改名的方式放进去，并安装新的 systemd 单元：

   ```sh
   (
   set -e
   f=ovp-hub_<version>_linux_<arch>.tar.gz
   x=$(mktemp -d)
   trap 'rm -rf "$x"' EXIT
   cp "$f" "$x/$f"
   line=$(grep " $f\$" SHA256SUMS)
   printf '%s\n' "$line" | (cd "$x" && sha256sum -c -)
   tar -xzf "$x/$f" -C "$x"
   [ -f "$x/ovp-hub" ] && [ -f "$x/deploy/ovp-hub.service" ] || { echo "$f lacks ovp-hub or deploy/ovp-hub.service" >&2; exit 1; }
   stage=$(mktemp -d /opt/.ovp-hub-stage.XXXXXX)
   trap 'rm -rf "$x" "$stage"' EXIT
   install -m 0755 -o ovp-hub -g ovp-hub "$x/ovp-hub" "$stage/ovp-hub"
   mv -fT "$stage/ovp-hub" /opt/ovp-hub/ovp-hub
   if [ -d "$x/agents" ]; then
     cp -R "$x/agents" "$stage/agents"
     chown -R -h ovp-hub:ovp-hub "$stage/agents"
     if [ -e /opt/ovp-hub/agents ] || [ -L /opt/ovp-hub/agents ]; then
       mv -T /opt/ovp-hub/agents "$stage/old-agents"
     fi
     mv -T "$stage/agents" /opt/ovp-hub/agents
   fi
   install -m 0644 "$x/deploy/ovp-hub.service" /etc/systemd/system/ovp-hub.service
   systemctl daemon-reload
   systemctl restart ovp-hub.service
   )
   ```

   服务端装好之后，`ovp-hub update` 会用它自己内置的公钥校验发布版本，经镜像下载也是如此，所以只有首次安装需要这样做。

这项校验防的是镜像和被改动的下载。它保护不了没有可用 OpenSSL 3、又不经镜像安装的机器：这时脚本和 v0.4 之前一样，依靠到 github.com 的 HTTPS 和 SHA-256，并在警告中说明这一点。如果这对你很重要，请安装 OpenSSL 3 或手动校验。

### 手动安装

1. 从[发布页](https://github.com/tsix2019/omniviewplus/releases)下载 `ovp-hub_<version>_<os>_<arch>.tar.gz`（Windows 为 `.zip`）和 `SHA256SUMS`。服务端提供 Linux（amd64、arm64、armv7）、Windows（amd64）、macOS（amd64、arm64）的构建。
2. 校验下载的文件：

   ```sh
   sha256sum --check --ignore-missing SHA256SUMS
   ```

3. 解压并启动服务端。默认的数据目录需要写权限，不是 root 时请指定另一个目录：

   ```sh
   ./ovp-hub serve --data-dir ./data
   ```

   在管理员创建之前，服务端启动时会把一次性安装码写入日志（包含 `setup_code=` 的那一行），并写入数据目录下的 `setup-code`，这里就是 `./data/setup-code`。初始化向导会要求输入它。

压缩包里还有一个 `agents/` 目录，包含全部架构的采集端。服务端启动时会导入它，安装脚本就可以从服务端下载采集端。这些采集端不带签名清单，见[服务端从哪里取得签名清单](/zh/guide/update-checks#signed-list)。

发布版本里还有 `SHA256SUMS.sig`，它是对 `SHA256SUMS` 的 Ed25519 签名。`ovp-hub update`、`ovp-agent update`、`install-hub.sh`，以及 v0.4 起收到推送升级的采集端都会校验它；手动校验的方法见[脚本如何校验发布版本](#hub-signature)。采集端安装脚本不校验。

服务端默认监听 `:4399`，在 Linux 上把数据保存在 `/var/lib/ovp-hub`。修改方法见[服务端配置](/zh/reference/hub-config)；仓库的 [`deploy/` 目录](https://github.com/tsix2019/omniviewplus/tree/main/deploy)中有 systemd 单元和 nginx 反向代理示例。

放在反向代理后面时，服务端需要设置 `OVP_PUBLIC_URL` 和 `OVP_TRUSTED_PROXIES`，代理还要放行 `/ws/agent` 的 WebSocket 升级，并且不缓冲 `/api/v1/stream`。见[放在反向代理后面](/zh/guide/install-docker#放在反向代理后面)。
