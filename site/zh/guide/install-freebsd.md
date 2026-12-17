# FreeBSD

采集端在 FreeBSD 上以 rc.d 服务运行。FreeBSD 没有服务端：请把服务端放在 NAS、服务器或 Docker 里（见[快速开始](/zh/guide/quick-start)），再把它的地址告诉 FreeBSD 机器。

## 适用版本

- 从 OmniViewPlus v0.7.0 起提供。
- **amd64** 上的 FreeBSD 14 和 15。其他架构（arm64 等）没有构建，安装脚本会拒绝它们。
- FreeBSD 13 不是目标版本。

## 安装步骤

以 root 执行。FreeBSD 基础系统有 `fetch(1)`，没有 `curl`；装了 `curl` 时脚本用 `curl`，否则用 `fetch`。`fetch(3)` 的文档说它默认校验证书，但没有在真实系统上试过（见[验证状态](#验证状态)）：

```sh
fetch -qo - https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>
```

在面板的 **设置 → 设备 → 添加设备** 里可以得到完整的命令，但它以 `curl` 开头，而 FreeBSD 基础系统没有 `curl`。请像上面那样，把 `curl -fsSL` 换成 `fetch -qo -`。脚本会：

1. 识别 FreeBSD 与 CPU 架构，遇到 amd64 以外的架构就停止。
2. 从你的服务端（`/dl/`）下载 `freebsd_amd64` 采集端，失败时改从 GitHub Releases 下载，并用 `sha256(1)` 校验 SHA-256。
3. 先检查文件是 FreeBSD 可执行文件（ELF 的 OS/ABI），再运行一次它。
4. 执行 `ovp-agent install`，它会：
   - 用 `pw useradd` 创建用户和组 `ovp-agent`（没有主目录，shell 为 `/usr/sbin/nologin`）；
   - 把二进制复制到 `/opt/ovp-agent/ovp-agent`，属主为 `ovp-agent`，并在 `/usr/local/bin/ovp-agent` 建符号链接；
   - 写入 `/usr/local/etc/ovp-agent/config.yaml`，创建状态目录 `/var/db/ovp-agent`；
   - 写入 rc.d 脚本 `/usr/local/etc/rc.d/ovp_agent`，执行 `sysrc ovp_agent_enable=YES` 并启动服务。

服务经 `daemon(8)` 运行采集端：采集端退出五秒后自动重启，输出以标签 `ovp-agent` 进入 syslog（见 `/var/log/messages`）。用 `service` 查看和控制：

```sh
service ovp_agent status
service ovp_agent restart
```

### 谁拥有什么

rc.d 沿用 OpenRC 的布局：**服务用户拥有 `/opt/ovp-agent`**。采集端因此能在升级时替换自己的二进制，因为 FreeBSD 上没有 systemd 那样的 root 助手。rc.d 下也没有 systemd 式的沙箱：采集端就是一个普通的无特权用户，除此之外没有能力集或文件系统限制。

`/usr/local/bin/ovp-agent` 在 root 的 `PATH` 里，却指向服务用户拥有的目录。谁控制了 `ovp-agent` 用户，就能替换这个二进制。所以**不要以 root 运行 `ovp-agent`**（例如 `ovp-agent update`、`ovp-agent diagnose`）：改用服务用户，`su -m ovp-agent -c 'ovp-agent diagnose'`。安装器的检查只能保护真正的二进制。

状态目录或配置路径里出现字母、数字和 `/ . _ - + @ ,` 以外的字符时，安装器会拒绝（这些路径会写进 shell 脚本）。它也拒绝把共享的系统目录交给服务用户，例如 `/var/db`、`/usr/local/etc`、`/usr/local/bin`，以及 rc(8) 以 root 执行的目录（`/etc/rc.d`、`/etc/rc.conf.d`、`/usr/local/etc/rc.d`、`/usr/local/etc/rc.conf.d`）。

## 配置

编辑 `/usr/local/etc/ovp-agent/config.yaml`（见[采集端配置](/zh/reference/agent-config)），然后执行 `service ovp_agent restart`。状态目录是 `/var/db/ovp-agent`。要使用其他配置文件，在 `rc.conf` 里设置：

```sh
sysrc ovp_agent_config=/path/to/config.yaml
```

`ovp_agent_umask`（默认 `027`）由 rc.subr 在启动采集端之前设置。采集端写文件时自己指定权限，所以文件权限不依赖它。

安装参数 `--enable-docker`、`--enable-smart` 和 `--enable-journal` 在 rc.d 下不授予任何权限，选择只保存在配置文件里；采集端用户没有额外的权限。

### 采集内容

CPU、内存、交换区、负载、运行时间、磁盘用量、磁盘读写（含繁忙度）和网络流量。温度、GPU、存储池、容器、系统服务显示为**不支持**。SMART 需要 `smartctl`（`pkg install smartmontools`），并且要有权读取磁盘的用户，而采集端用户没有这个权限。

名字以 `bridge`、`epair`、`tap`、`vm-`、`pflog`、`pfsync`、`ipfw` 开头的网卡以及 `enc0` 算作虚拟网卡，不计入流量合计。这条规则只在 FreeBSD 上生效：同样的名字在 Linux 上保持原来的含义。磁盘读写统计 `kern.devstat` 列出的整块磁盘（`ada`、`da`、`nvd`、`nda`、`vtbd`、`xbd`、`mmcsd` 等），不含分区和光驱。`devfs`、`fdescfs`、`linprocfs` 等伪文件系统不算磁盘。设备标识来自 `kern.hostuuid`（或 `/etc/hostid`）。

## 升级

采集端在原地替换自己的二进制，因为服务用户拥有这个目录。可以在面板里升级（推送经过签名的发布版），也可以用服务用户运行：

```sh
su -m ovp-agent -c 'ovp-agent update'
service ovp_agent restart
```

重启之前，运行中的采集端仍用旧的二进制。

也可以再执行一次安装命令：脚本下载新的二进制并运行这个新文件（不是已安装的那个），`ovp-agent install` 会替换二进制并重启服务。

## 卸载

```sh
fetch -qo - https://mon.example.com/install.sh | sh -s -- --uninstall
```

脚本不会运行已安装的采集端，所以应当用它卸载：已安装的二进制属于服务用户，root 不应该运行它。脚本会停止服务（`service ovp_agent onestop`），从 `rc.conf` 删除 `ovp_agent_enable`（`sysrc -x`），并删除 rc.d 脚本、符号链接和 `/opt/ovp-agent` 里的内容（以服务用户身份，用 `su -f -m`）。配置、状态目录和用户会保留。要一并删除：

```sh
rm -r /usr/local/etc/ovp-agent /var/db/ovp-agent
pw userdel ovp-agent
```

最后在面板的 **设置 → 设备** 里删除这台设备。

## 已知限制

- 只有 amd64。
- 请把采集端装在宿主上，不要装在 jail 里。jail 里的多数指标反映的也是宿主，而且 `ovp-agent install` 需要宿主的 root 权限。jail 是否有自己的设备标识没有验证：jail 默认继承宿主的 `kern.hostuuid`，采集端还会用第一块物理网卡的 MAC 地址，所以只有带自己 `epair` 网卡的 vnet jail 才能与宿主区分开。
- `daemon -u` 可能按用户的登录类重置 umask，所以 `027` 不一定能传到采集端。这不影响采集端写的文件（权限是显式设置的），但这也是这里 umask 不算安全边界的原因。
- 卸载时的清理会执行 `su -f -m ovp-agent -c …`，它使用 root 自己的 shell：FreeBSD 13 及以前是 `csh`，14 起是 `sh`。
- 温度、GPU、存储池和系统服务采集不可用（显示为不支持）。
- `fetch(1)` 下载无法限制为跨重定向也只走 https。SHA-256 校验保护的是二进制本身，但请给服务端配 https 地址。
- 按设备流量（OpenWrt 功能）不可用。
- pfSense 与 OPNsense 见 [pfSense 与 OPNsense](/zh/guide/install-pfsense-opnsense)。

## 验证状态

**未验证。**

没有人在 FreeBSD 机器上跑过本页。已经检查过的是代码，在其他系统上做的：

- 采集端能交叉编译为 freebsd/amd64（10,055,852 字节；体积上限为 16 MiB）；它的单元测试，包括用模拟系统测试 rc.d 安装，在 Docker 的 Linux 里带 `-race` 运行过，在 Windows 上也运行过；
- rc.d 脚本通过了 `shellcheck`，并针对 `rc.subr` 的替身运行正确；
- `install.sh` 在 Linux 上用 `uname`、`fetch(1)`、`sha256(1)` 和 `su` 的替身测试过，通过了 `shellcheck`，并且把下载文件的 ELF OS/ABI 字节与发布的二进制对照检查过。v0.8.0 对 `--uninstall` 的改动（只在 FreeBSD 上移除 rc.d 服务）还没有在这些 Linux 测试中运行，也没有经过 `shellcheck`，只用替身手动试过。

特别是：`fetch(1)` 默认是否校验证书、能否找到 CA 证书库，以及[安装步骤](#安装步骤)里其他需要真实 FreeBSD 系统的环节，都没有验证。仍未完成的事项和手动步骤在仓库的 `docs/verification/p5-freebsd.md` 里。欢迎在 FreeBSD 机器上试用并反馈：请提交 issue。
