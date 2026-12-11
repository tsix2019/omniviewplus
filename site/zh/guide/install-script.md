# 脚本安装

服务端提供两个采集端安装脚本，脚本里已经填好服务端自己的地址：

- `https://<服务端>/install.sh`：用于 Linux 和 macOS（POSIX `sh`）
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

### 校验和能防什么

- 从你的服务端下载时，脚本用服务端的 `/dl/SHA256SUMS` 校验文件。这份清单由服务端自己生成，没有签名，所以它只能防止下载损坏，并且信任服务端。请给服务端配置 `https` 地址（`OVP_PUBLIC_URL`），否则网络路径上的任何人都能把文件和清单一起替换。
- 从 GitHub 下载时，脚本用发布版本的 `SHA256SUMS` 校验。脚本不检查签名文件 `SHA256SUMS.sig`，所以通过 `--github-mirror` 指定的镜像必须是你信任的。`ovp-agent update` 会检查签名；从面板推送的升级只按服务端公布的校验和检查。
- 对 `https` 地址，脚本使用会校验证书的 `curl`、GNU `wget` 或 `uclient-fetch`。除非加上 `--insecure-download`（接受连接未经验证的风险），否则脚本拒绝使用 BusyBox `wget`。

### 已测试的平台

systemd 和 Docker 路径由 CI 与自动化测试覆盖。Windows 服务、launchd、procd 和 OpenRC 的安装路径，在本版本中尚未在真实系统上测试过，欢迎反馈（请提交 issue）。

### 脚本参数

| 参数 | 含义 |
|---|---|
| `--hub <url>` | 服务端地址。默认使用提供该脚本的服务端 |
| `--token <token>` | 设备令牌，由**添加设备**生成。也可以从环境变量 `OVP_TOKEN` 读取 |
| `--enroll-token <token>` | 注册令牌，用一条命令登记多台机器。也可以从 `OVP_ENROLL_TOKEN` 读取 |
| `--name <name>` | 设备首次登记时使用的显示名 |
| `--github-mirror <prefix>` | 回退到 GitHub 下载时使用的镜像前缀 |
| `--no-service` | 只安装二进制，不注册服务 |
| `--enable-docker` | 允许采集端使用容器运行时的套接字，用于容器指标和日志。只对 systemd 生效。会让采集端等同于 root，见[容器与 SMART 数据的访问权限](/zh/reference/agent-config#privileges) |
| `--enable-smart` | 允许采集端用 `smartctl` 读取 SMART 数据。只对 systemd 生效。会让采集端等同于 root，见[容器与 SMART 数据的访问权限](/zh/reference/agent-config#privileges) |
| `--disable-docker`、`--disable-smart` | 收回授权。选择保存在配置文件里，所以不带这几个参数运行时会保留之前的授权 |
| `--probe-write` | 允许多步骤探测发送 `POST`、`PUT`、`DELETE` 请求、请求体和提取的值；不开启时只发送 `GET` 和 `HEAD`。对所有服务管理器都生效。`--probe-write=false` 关闭；不带这个参数运行时保留已保存的选择。见[探测中的写请求](/zh/reference/agent-config#probe-write) |
| `--insecure-download` | 允许用 BusyBox `wget` 下载 `https` 地址，它不校验证书。不推荐 |
| `--dry-run` | 只打印将要执行的操作，不做任何改动 |
| `--uninstall` | 移除服务和采集端，不运行已安装的二进制。配置文件、状态目录和服务用户会保留 |

### 容器与 SMART 数据

在 systemd 下，采集端以非特权用户运行，访问不了 Docker 套接字和磁盘，所以在你允许之前，容器和 SMART 都显示为「不支持」。这两项权限都需要主动开启，因为每一项都会让采集端的服务用户等同于 root：

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token> --enable-docker --enable-smart
```

要收回，带 `--disable-docker` 和/或 `--disable-smart` 再运行一次脚本。不带这些参数运行时，脚本沿用配置文件里的选择。这些参数只改 systemd 单元：在 OpenRC 下采集端两项权限都拿不到；在 procd 和 launchd 下它本来就以 root 运行。详细说明（包括 NVMe 盘）见[容器与 SMART 数据的访问权限](/zh/reference/agent-config#privileges)。

### 从 v0.1 升级采集端 {#upgrade-from-v01}

从面板推送的升级和 `ovp-agent update` 只替换采集端二进制，服务定义仍是 v0.1 安装时写的那份。新采集器照样会运行，不需要额外权限的（例如温度、大多数 GPU、存储池和系统服务）会开始上报。要采集容器指标和日志、SMART 数据，请在那台机器上带 `--enable-docker` 或 `--enable-smart` 重新运行安装脚本，这是把权限写进 systemd 单元的唯一途径。脚本和首次安装时一样需要令牌（`--token`、`--enroll-token` 或 `OVP_TOKEN`）；用注册令牌再运行一次会怎样，见[多台机器用同一条命令](#多台机器用同一条命令)。

以后若要把采集端回退到 v0.1，请注意[配置文件与旧版采集端](/zh/reference/agent-config#older-agents)。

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
| systemd | `/etc/systemd/system/ovp-agent.service`，带加固选项 | 专用用户 `ovp-agent` |
| OpenRC | `/etc/init.d/ovp-agent` | 专用用户 `ovp-agent` |
| procd（OpenWrt） | `/etc/init.d/ovp-agent`，带自动重启 | `root` |
| launchd（macOS） | `/Library/LaunchDaemons/com.tsix2019.omniviewplus.agent.plist` | `root` |

### 文件的位置

| 系统 | 采集端二进制 | 配置文件 | 状态目录 |
|---|---|---|---|
| systemd、OpenRC | `/opt/ovp-agent/ovp-agent`（并链接为 `/usr/local/bin/ovp-agent`） | `/etc/ovp-agent/config.yaml` | `/var/lib/ovp-agent` |
| procd（OpenWrt） | `/usr/bin/ovp-agent` | `/etc/ovp-agent/config.yaml` | `/etc/ovp-agent`（这样重启后不会丢失） |
| launchd（macOS） | `/usr/local/bin/ovp-agent` | `/usr/local/etc/ovp-agent/config.yaml` | `/usr/local/var/ovp-agent` |

配置文件里保存着令牌，所以只有 `root` 可读；在 systemd 和 OpenRC 上，服务用户也可读。如果系统没有受支持的服务管理器，`ovp-agent install` 会给出提示并停止；这时请用自己的守护程序运行 `ovp-agent run`。

### 以 root 身份运行采集端 {#root-and-force}

在 systemd 和 OpenRC 上，`/opt/ovp-agent` 及其中的二进制属于服务用户 `ovp-agent`，这样采集端才能自行升级。这也意味着，攻击者一旦控制了采集端服务，就能替换这个二进制；之后如果 root 运行它，被替换的程序就以 root 身份运行。因此，绝不要以 root 身份运行已安装的二进制。

为此，`ovp-agent install`、`ovp-agent uninstall`、`ovp-agent update` 和 `ovp-agent diagnose` 以 root 身份启动时，会先检查自己所在的文件（`diagnose` 不需要 root，但运行的是同一个二进制）：该文件及其所在目录必须属于 root，且其所属组和其他用户都不能写入。不满足时，命令会停止并说明原因。已安装的 `/opt/ovp-agent/ovp-agent` 按设计永远通不过这项检查。请改用以下方式：

- 安装、重新安装或修复服务：再次运行安装脚本。它会下载并校验一份新的副本（属于 root），然后运行这份副本。
- 卸载：使用 `install.sh --uninstall`（见下文）。脚本自己停止并移除服务，从不运行已安装的二进制。
- 在命令行升级：以拥有该二进制的服务用户身份执行升级，然后重启服务：`sudo -u ovp-agent /opt/ovp-agent/ovp-agent update`，再执行 `systemctl restart ovp-agent` 或 `rc-service ovp-agent restart`。从面板推送的升级不需要这两步。
- 诊断：同样以服务用户身份运行 `diagnose`：`sudo -u ovp-agent /opt/ovp-agent/ovp-agent diagnose`。

请写出完整路径 `/opt/ovp-agent/ovp-agent`：在 RHEL 等系统上，`sudo` 只在它的 `secure_path` 中查找命令，而其中不包含 `/usr/local/bin`。系统没有安装 `sudo` 时，改用 `su -s /bin/sh ovp-agent -c '<命令>'`。服务用户没有登录 shell，所以 `su` 需要加上 `-s /bin/sh`。如果 `doas` 配置为允许 root 使用（默认通常不允许），也可以用 `doas -u ovp-agent <命令>`。

`--force` 把拒绝改为警告。它用于你自己检查过的二进制，例如你下载、用 `SHA256SUMS` 校验并以自己的用户身份解压的发布版本：这个文件属于你而不属于 root。不要对已安装的二进制使用它。

这项检查在二进制内部进行，所以拦不住已经被替换的二进制。它保证的是：这里记载的命令和脚本绝不会以 root 身份运行服务用户的文件。在 procd 下，采集端以 root 身份运行，二进制及其目录都属于 root，所以检查能通过。在 macOS 上，`/usr/local/bin` 属于 root 时同样能通过；属于 root 且 `admin` 组可写的 `/usr/local/bin` 也被接受，因为 `admin` 组的成员本来就能成为 root。但在装有 Homebrew 的 Intel Mac 上，`/usr/local/bin` 通常属于安装 Homebrew 的用户。这时检查会拒绝已安装的二进制，请用 `install.sh --uninstall` 卸载采集端。还要注意，这个用户能够替换 launchd 以 root 身份运行的二进制。

### 卸载

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --uninstall
```

脚本通过服务管理器（`systemctl`、`rc-service` 和 `rc-update`、OpenWrt 上的 init 脚本，或 `launchctl`）停止并移除服务，然后删除二进制和 `/opt/ovp-agent`。它不运行已安装的 `ovp-agent`。`/opt/ovp-agent` 属于服务用户，服务用户可能在删除过程中把其中的某个目录换成符号链接，所以 root 从不遍历这个目录。脚本改为以 `ovp-agent` 用户的身份（通过 `su`）删除其中的内容，这样即使链接被替换，能删到的也只是该用户本来就能删除的文件。随后 root 删除已经清空的目录。如果有剩余内容，例如服务用户无法删除的文件，脚本会列出它并停止，请手动删除。缺少 `su` 时，脚本也会这样停止。手动删除时，要么先结束该用户的所有进程（`pkill -KILL -u ovp-agent`，然后确认 `pgrep -u ovp-agent` 没有任何输出），再以 root 身份删除；要么以 `ovp-agent` 用户的身份清空目录（该用户只能清空，不能删除目录本身），再以 root 身份执行 `rmdir /opt/ovp-agent`。在这些进程可能仍在运行时，不要直接执行 `sudo rm -rf /opt/ovp-agent`，否则符号链接的竞争问题又会出现。

## Windows 采集端

以管理员身份打开 PowerShell，执行**添加设备**对话框为 Windows 给出的命令，形如（面板会填好服务端地址和令牌）：

```powershell
& ([scriptblock]::Create((irm https://mon.example.com/install.ps1))) -Hub https://mon.example.com -Token <token>
```

脚本把采集端安装到 `%ProgramFiles%\OmniViewPlus\agent\`，并注册名为 `OmniViewPlusAgent` 的 Windows 服务。配置文件和状态目录在 `%ProgramData%\OmniViewPlus\agent\` 下。它提供与 `install.sh` 同等的功能，参数为 PowerShell 写法：`-Hub`、`-Token`、`-EnrollToken`、`-Name`、`-GithubMirror`、`-NoService`、`-Uninstall`、`-DryRun`。Windows 采集端提供 amd64 和 arm64 构建。校验和的检查方式与 `install.sh` 相同。`install.ps1` 暂时没有与 `--probe-write` 对应的参数：要允许多步骤探测发送写请求，请在配置文件中加入 `probe_write: true` 并重启服务。

服务以它自己的虚拟账户 `NT SERVICE\OmniViewPlusAgent` 运行。这个账户由 Windows 管理，不与其他服务共用。它可以修改程序目录（自行升级需要）、读取配置文件、写入状态目录；普通用户这些都做不到。在旧版本（以 `LocalService` 运行）之上重新安装时，服务会改用新账户，并移除 `LocalService` 对程序目录的权限。从面板推送的升级不会更改账户，所以这样的采集端会继续以 `LocalService` 运行，直到你再次运行 `install.ps1`。

由于服务账户可以修改程序目录，这里适用与 Linux 相同的规则：在管理员提示符下，从 `%ProgramFiles%\OmniViewPlus\agent\` 运行的 `ovp-agent.exe install`、`uninstall`、`update` 和 `diagnose` 会拒绝执行，除非加上 `--force`（见[以 root 身份运行采集端](#root-and-force)）。请改为在非管理员提示符下运行 `diagnose`。只有管理员和服务可以读取 `config.yaml`，所以要让它使用一份空配置：`& 'C:\Program Files\OmniViewPlus\agent\ovp-agent.exe' diagnose --config NUL`。要重新安装或从服务端获取最新的采集端，请再次运行 `install.ps1`。`-Uninstall` 通过服务管理器停止并删除服务，不运行已安装的 `ovp-agent.exe`。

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

仓库中的 `deploy/install-hub.sh` 会在 Linux（amd64、arm64 或 armv7）上把 `ovp-hub` 安装为 systemd 服务。先下载并阅读脚本，再以 root 身份执行：

```sh
curl -fsSLO https://raw.githubusercontent.com/tsix2019/omniviewplus/main/deploy/install-hub.sh
less install-hub.sh
sudo sh install-hub.sh
```

脚本下载最新版本，用该版本的 `SHA256SUMS` 校验压缩包，安装到 `/opt/ovp-hub`（数据目录 `/var/lib/ovp-hub`），创建 `ovp-hub` 用户并启动 `ovp-hub` 服务。配置写在 `/etc/ovp-hub/ovp-hub.env` 中，脚本会创建这个文件并附上被注释掉的示例，修改后重启服务即可。再次执行脚本即为升级。脚本只校验来自同一个 GitHub 地址的 SHA-256 清单，不校验 `SHA256SUMS.sig`。参数：

| 参数 | 含义 |
|---|---|
| `--github-mirror URL` | GitHub 下载地址的前缀 |
| `--uninstall` | 停止并删除服务与程序文件 |
| `--purge` | 与 `--uninstall` 一起使用：同时删除数据目录和配置文件 |
| `--dry-run` | 只打印将要执行的操作，不做任何改动 |

脚本完成后，打开 `http://<this-host>:4399` 创建管理员。初始化向导会要求输入一次性安装码：`sudo cat /var/lib/ovp-hub/setup-code`，或在 `journalctl -u ovp-hub` 中查找包含 `setup_code=` 的那一行。脚本结束时也会打印这两个位置。在管理员创建之前，每次重启都会生成新的安装码，见[常见问题](/zh/guide/faq)。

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

压缩包里还有一个 `agents/` 目录，包含全部架构的采集端。服务端启动时会导入它，安装脚本就可以从服务端下载采集端。

发布版本里还有 `SHA256SUMS.sig`，它是对 `SHA256SUMS` 的 Ed25519 签名。`ovp-hub update` 和 `ovp-agent update` 会校验它；安装脚本和服务端推送的升级不校验。

服务端默认监听 `:4399`，在 Linux 上把数据保存在 `/var/lib/ovp-hub`。修改方法见[服务端配置](/zh/reference/hub-config)；仓库的 [`deploy/` 目录](https://github.com/tsix2019/omniviewplus/tree/main/deploy)中有 systemd 单元和 nginx 反向代理示例。

放在反向代理后面时，服务端需要设置 `OVP_PUBLIC_URL` 和 `OVP_TRUSTED_PROXIES`，代理还要放行 `/ws/agent` 的 WebSocket 升级，并且不缓冲 `/api/v1/stream`。见[放在反向代理后面](/zh/guide/install-docker#放在反向代理后面)。
