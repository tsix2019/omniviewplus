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
| `--insecure-download` | 允许用 BusyBox `wget` 下载 `https` 地址，它不校验证书。不推荐 |
| `--dry-run` | 只打印将要执行的操作，不做任何改动 |
| `--uninstall` | 移除服务和采集端。配置文件、状态目录和服务用户会保留 |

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

### 卸载

```sh
curl -fsSL https://mon.example.com/install.sh | sh -s -- --uninstall
```

## Windows 采集端

以管理员身份打开 PowerShell，执行**添加设备**对话框为 Windows 给出的命令，形如（面板会填好服务端地址和令牌）：

```powershell
& ([scriptblock]::Create((irm https://mon.example.com/install.ps1))) -Hub https://mon.example.com -Token <token>
```

脚本把采集端安装到 `%ProgramFiles%\OmniViewPlus\agent\`，并注册名为 `OmniViewPlusAgent` 的 Windows 服务，以 `LocalService` 身份运行。配置文件和状态目录在 `%ProgramData%\OmniViewPlus\agent\` 下。它提供与 `install.sh` 同等的功能，参数为 PowerShell 写法：`-Hub`、`-Token`、`-EnrollToken`、`-Name`、`-GithubMirror`、`-NoService`、`-Uninstall`、`-DryRun`。Windows 采集端提供 amd64 和 arm64 构建。校验和的检查方式与 `install.sh` 相同。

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

首次连接时，服务端创建设备并为它签发独立的设备令牌，采集端把令牌保存在自己的状态目录中。服务端通过机器指纹识别机器，所以在同一台机器上执行两次不会产生第二台设备。

## 检查安装结果

```sh
ovp-agent version    # 版本与联系方式
ovp-agent diagnose   # 每个采集器执行一次采集并打印结果，同时列出本平台不支持的项
```

某项指标缺失时，先运行 `ovp-agent diagnose`。采集端的配置项见[采集端配置](/zh/reference/agent-config)。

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

压缩包里还有一个 `agents/` 目录，包含全部架构的采集端。服务端启动时会导入它，安装脚本就可以从服务端下载采集端。

发布版本里还有 `SHA256SUMS.sig`，它是对 `SHA256SUMS` 的 Ed25519 签名。`ovp-hub update` 和 `ovp-agent update` 会校验它；安装脚本和服务端推送的升级不校验。

服务端默认监听 `:4399`，在 Linux 上把数据保存在 `/var/lib/ovp-hub`。修改方法见[服务端配置](/zh/reference/hub-config)；仓库的 [`deploy/` 目录](https://github.com/tsix2019/omniviewplus/tree/main/deploy)中有 systemd 单元和 nginx 反向代理示例。

放在反向代理后面时，服务端需要设置 `OVP_PUBLIC_URL` 和 `OVP_TRUSTED_PROXIES`，代理还要放行 `/ws/agent` 的 WebSocket 升级，并且不缓冲 `/api/v1/stream`。见[放在反向代理后面](/zh/guide/install-docker#放在反向代理后面)。
