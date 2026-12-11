# 检查更新

OmniViewPlus 通过 GitHub Releases 检查新版本。本页说明会发送什么、下载如何校验、如何使用镜像，以及如何关闭。

## 工作方式

- 服务端向 `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` 查询最新版本。启动 5 分钟后首次检查，之后每 24 小时一次。
- 结果显示在面板的**关于**页：当前版本、最新版本和更新日志链接。有新版本时，管理员还会在导航栏看到一个小提示，并可以点击**立即检查**（每分钟最多一次，期间重复点击只会显示缓存的结果）。
- 不提示预发布版本。
- GitHub 无法访问时，只记为检查失败，不影响其他功能。

## 隐私

检查更新只是向 GitHub 发送一个普通的 HTTPS 请求，唯一带有标识的请求头是 `User-Agent: OmniViewPlus`。不发送任何设备、用户或安装信息，也不向项目作者发送任何数据。

## 下载校验

每个发布都包含 `SHA256SUMS` 及其 Ed25519 签名 `SHA256SUMS.sig`。公钥内置在 `ovp-hub` 和 `ovp-agent` 中。没有内置发布公钥的构建，会拒绝安装任何从 GitHub 下载的文件。

服务端或采集端每次从 GitHub 下载时（`ovp-hub update`、`ovp-agent update`，以及服务端为推送升级获取采集端二进制），都会先用内置公钥验证 `SHA256SUMS` 的签名，再把文件的 SHA-256 与清单比对。任何一步不通过，文件都会被拒绝。

在面板中推送升级时，采集端不会访问 GitHub。它从你的服务端下载二进制，并按服务端告知的 SHA-256 和大小校验，这一步信任的是你的服务端，所以被攻破的服务端可以推送被修改的采集端。这是已知限制，计划在第二阶段通过向采集端转发带签名的校验和来解决。请给服务端配置 `https` 地址（`OVP_PUBLIC_URL`），避免下载在途中被篡改。

## 升级服务端

| 安装方式 | 升级方法 |
|---|---|
| 二进制 | 执行 `ovp-hub update`，脚本安装时以服务用户执行（`sudo -u ovp-hub /opt/ovp-hub/ovp-hub update`，要写完整路径，因为 `sudo` 的 `secure_path` 可能不包含 `/usr/local/bin`；以 root 运行时，它会拒绝运行服务用户可能替换过的二进制，除非加上 `--force`）：检查、下载对应系统的压缩包、校验并替换二进制，旧版本保留为 `.bak` 文件。命令本身不重启服务端：完成后请重启服务（systemd 服务执行 `sudo systemctl restart ovp-hub`）。新版本首次启动、迁移数据库之前，会把数据库复制为旁边的 `ovp.db.pre-update-<version>`，这需要能容纳一份同样大小副本的可用磁盘空间；空间不足时启动失败，并换回旧二进制。如果新版本启动失败，会自动换回旧二进制，用这份副本恢复数据库，并以退出码 11 退出。新版本正常运行后，副本会被删除。`ovp-hub update --check` 只报告是否有新版本 |
| Docker | 拉取新镜像并重建容器。此时 `ovp-hub update` 只打印最新版本和应使用的 `docker pull` 命令 |

压缩包里还带有全部架构的采集端二进制，新版服务端会用它们来响应面板中的采集端升级。

## 升级采集端

有两种方式：

- **在面板中推送。** 操作员或管理员打开设备详情页，点击**升级采集端**。这个按钮只对在线、且以普通二进制方式安装的采集端可用。
- **在机器上执行。** 运行 `ovp-agent update`（或 `ovp-agent update --check`）。它从 GitHub 或你的镜像下载，而不是从服务端，并且不会自行重启服务：完成后请重启服务。在 systemd 和 OpenRC 上，请以拥有该二进制的服务用户身份运行：`sudo -u ovp-agent /opt/ovp-agent/ovp-agent update`。以 root 身份（或在 Windows 的管理员提示符下）从已安装的二进制运行时，除非加上 `--force`，它会拒绝执行，见[以 root 身份运行采集端](/zh/guide/install-script#root-and-force)。在 Windows 上请改为再次运行 `install.ps1`。

通过面板升级时，采集端从你的服务端下载新二进制，试运行一次以确认版本号正确，把旧二进制保留为备份，然后以退出码 10 退出，让服务管理器启动新版本。`ovp-agent install` 安装的采集端服务都配置为任何退出后自动重启。

新版本随后有 60 秒时间连上服务端并被接受。如果超时，采集端会换回旧二进制并以退出码 11 退出，服务管理器会重新启动旧版本；成功则删除备份。

采集端不会降级，上一次升级尚未确认时也不会开始新的升级。

用 Docker 安装的采集端不会替换自身，收到推送的升级时会回复 "managed install"，升级方法是拉取新镜像。

### 服务端能推送哪些版本

默认情况下，服务端提供它手上最新的采集端：随服务端一起发布的采集端，或者在开启检查更新时，GitHub 上的最新发布。它不会提供比服务端自身更旧的采集端。

关闭检查更新后，服务端无法获取任何新文件，只提供随它一起发布的采集端二进制（位于服务端二进制旁的 `agents` 目录），版本与服务端相同。要推送更新的采集端，请先升级服务端，或开启检查更新让服务端自行获取发布文件。

## 使用下载镜像

如果你的网络访问 GitHub 下载较慢或受限，可以设置镜像前缀：

| 组件 | 配置 |
|---|---|
| 服务端 | `OVP_GITHUB_MIRROR`、`--github-mirror`，或配置文件中的 `update.github_mirror` |
| 采集端（`ovp-agent update`） | `OVP_GITHUB_MIRROR` 或 `--github-mirror`（该命令不读取配置文件） |
| 安装脚本 | `--github-mirror <prefix>`（脚本不验证签名，见[脚本安装](/zh/guide/install-script)） |

前缀会加在原始下载地址之前：`<镜像>/<原始地址>`。只有下载走镜像，版本查询仍然访问 `api.github.com`。对 `ovp-hub update`、`ovp-agent update` 和服务端下载采集端来说，签名和校验和的验证规则不变，镜像无法替换成被修改过的文件。

## 关闭

| 组件 | 配置 | 效果 |
|---|---|---|
| 服务端 | `OVP_UPDATE_CHECK=false`、`--update-check=false` 或 `update.check: false` | 服务端不再向 GitHub 发出任何请求。面板会提示检查更新已关闭，`ovp-hub update` 也不会执行 |
| 采集端 | `OVP_UPDATE_CHECK=false`、`--update-check=false` 或 `update_check: false` | 采集端拒绝服务端推送的升级；`ovp-agent update`（读取环境变量）也不会执行 |

采集端从不自行访问 GitHub，只有你运行 `ovp-agent update` 时才会。

另见[服务端配置](/zh/reference/hub-config)和[采集端配置](/zh/reference/agent-config)。

## 发布文件

| 文件 | 内容 |
|---|---|
| `ovp-agent_<version>_<os>_<arch>.tar.gz`（Windows 为 `.zip`） | 采集端 |
| `ovp-hub_<version>_<os>_<arch>.tar.gz`（Windows 为 `.zip`） | 服务端，`agents/` 目录下含全部架构的采集端 |
| `SHA256SUMS`、`SHA256SUMS.sig` | 校验和及其签名 |
