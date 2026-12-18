# 检查更新

OmniViewPlus 通过 GitHub Releases 检查新版本。本页说明会发送什么、下载如何校验、如何使用镜像，以及如何关闭。

## 工作方式

- 服务端向 `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` 查询最新版本。启动 5 分钟后首次检查，之后每 24 小时一次。
- 结果显示在面板的**关于**页：当前版本、最新版本和更新日志链接。有新版本时，管理员还会在导航栏看到一个小提示，并可以点击**立即检查**（每分钟最多一次，期间重复点击只会显示缓存的结果）。
- 不提示预发布版本。
- 手机 App（自 v0.6.0 起）自己检查更新，见[手机 App](/zh/guide/mobile-app#更新)。
- GitHub 无法访问时，只记为检查失败，不影响其他功能。

## 隐私

检查更新只是向 GitHub 发送一个普通的 HTTPS 请求，唯一带有标识的请求头是 `User-Agent: OmniViewPlus`。不发送任何设备、用户或安装信息，也不向项目作者发送任何数据。手机 App 的检查也是同样的请求；App 发送的全部内容见[隐私政策](/zh/privacy)。

## 下载校验

每个发布都包含 `SHA256SUMS` 及其 Ed25519 签名 `SHA256SUMS.sig`。从 v0.4 起，`SHA256SUMS` 除压缩包外还列出未压缩的采集端二进制 `ovp-agent_<version>_<os>_<arch>`（Windows 为 `.exe`）：服务端在 `/dl/` 下提供、并推送给采集端的正是这些文件。公钥内置在 `ovp-hub` 和 `ovp-agent` 中。没有内置发布公钥的构建，会拒绝安装任何从 GitHub 下载的文件。

服务端或采集端每次从 GitHub 下载时（`ovp-hub update`、`ovp-agent update`，以及服务端为推送升级获取采集端二进制），都会先用内置公钥验证 `SHA256SUMS` 的签名，再把文件的 SHA-256 与清单比对。任何一步不通过，文件都会被拒绝。

在面板中推送的升级由采集端自己验签，见[推送升级的签名校验](#signed-push)。`deploy/install-hub.sh` 用 OpenSSL 验签，见[不用 Docker 安装服务端](/zh/guide/install-script#hub-signature)。采集端安装脚本 `install.sh` 和 `install.ps1` 只校验 SHA-256。

安卓 App（自 v0.6.0 起）以同样的方式校验自己的更新：用 App 内置的发布公钥（与服务端相同）验证 `SHA256SUMS` 的签名，把下载的 `OmniViewPlus_<version>_android.apk` 与清单比对之后，才调起系统安装器。没有发布公钥的构建不提供安装。见[手机 App](/zh/guide/mobile-app#更新)；这一点尚未在设备上验证。

::: warning 发布公钥目前仍是占位值
正式的发布签名公钥已于 2026-12-18 加入源代码。在那之前的源代码带的是全零的占位公钥，任何签名都无法通过，用它构建的属于开发构建：`ovp-hub update` 和 `ovp-agent update` 拒绝所有下载；推送的升级只按服务端公布的 SHA-256 校验（在 systemd 上则根本不会安装）；`install-hub.sh` 跳过签名校验，并拒绝 `--github-mirror`。没有正式密钥时发布流程会拒绝发布（`relsign check`），所以本页所述的保护适用于用该密钥签名的发布。
:::

## 升级服务端

| 安装方式 | 升级方法 |
|---|---|
| 二进制 | 执行 `ovp-hub update`，脚本安装时以服务用户执行（`sudo -u ovp-hub /opt/ovp-hub/ovp-hub update`，要写完整路径，因为 `sudo` 的 `secure_path` 可能不包含 `/usr/local/bin`；以 root 运行时，它会拒绝运行服务用户可能替换过的二进制，除非加上 `--force`）：检查、下载对应系统的压缩包、校验并替换二进制，旧版本保留为 `.bak` 文件。命令本身不重启服务端：完成后请重启服务（systemd 服务执行 `sudo systemctl restart ovp-hub`）。新版本首次启动、迁移数据库之前，会把数据库复制为旁边的 `ovp.db.pre-update-<version>`，这需要能容纳一份同样大小副本的可用磁盘空间；空间不足时启动失败，并换回旧二进制。如果新版本启动失败，会自动换回旧二进制，用这份副本恢复数据库，并以退出码 11 退出。新版本正常运行后，副本会被删除。`ovp-hub update --check` 只报告是否有新版本 |
| Docker | 拉取新镜像并重建容器。此时 `ovp-hub update` 只打印最新版本和应使用的 `docker pull` 命令 |
| 软件包（`OVP_INSTALL_TYPE=package`，由平台软件包设置） | 通过软件包升级。此时 `ovp-hub update` 只打印最新版本，并提示使用包管理器 |

压缩包里还带有全部架构的采集端二进制，新版服务端会用它们来响应面板中的采集端升级。

## 升级采集端

有两种方式：

- **在面板中推送。** 操作员或管理员打开设备详情页，点击**升级采集端**。这个按钮只对在线、且以普通二进制方式安装的采集端可用。
- **在机器上执行。** 运行 `ovp-agent update`（或 `ovp-agent update --check`）。它从 GitHub 或你的镜像下载，而不是从服务端，并且不会自行重启服务：完成后请重启服务。由谁运行取决于二进制归谁所有：
  - systemd，且采用 v0.4 起的 root 布局（见 [systemd 上的升级助手](/zh/guide/install-script#upgrade-helper)）：以 root 身份运行 `sudo /opt/ovp-agent/ovp-agent update`，然后执行 `sudo systemctl restart ovp-agent`。
  - OpenRC，以及 v0.4 之前安装、尚未转换的 systemd 安装：以拥有该二进制的服务用户身份运行 `sudo -u ovp-agent /opt/ovp-agent/ovp-agent update`。以 root 身份运行时，除非加上 `--force`，它会拒绝运行这个二进制，见[以 root 身份运行采集端](/zh/guide/install-script#root-and-force)。
  - Windows：请改为再次运行 `install.ps1`。
  - 用包管理器（Homebrew、Scoop、WinGet）安装或作为平台软件包安装的：`ovp-agent update` 只打印如何用包管理器升级，见下文。

通过面板升级时，采集端从你的服务端下载新二进制，试运行一次以确认版本号正确，把旧二进制保留为备份，然后以退出码 10 退出，让服务管理器启动新版本。`ovp-agent install` 安装的采集端服务都配置为任何退出后自动重启。在 systemd 上，替换由归 root 所有的升级助手完成，见 [systemd 上的升级助手](/zh/guide/install-script#upgrade-helper)。

新版本随后有 60 秒时间连上服务端并被接受。如果超时，采集端会换回旧二进制并以退出码 11 退出，服务管理器会重新启动旧版本；成功则删除备份。从 v0.5.0 起，新版本无法启动时不再等待，例如它拒绝旧版本一直在用的配置（服务端地址带用户名或密码，v0.5.0 起不再接受）：它立即换回旧二进制，同样以退出码 11 退出。例外是 `metrics_listen` 的端口仍被占用：采集端以退出码 2 退出，由服务管理器重试。

只要二进制旁边有备份 `ovp-agent.bak`（Windows 上为 `ovp-agent.exe.bak`），升级就算作等待确认。因此，早先升级遗留的备份（例如确认失败时）会使二进制在无法启动时换回这个备份，手动以错误的 `--config` 运行 `ovp-agent run` 时也一样。重新运行安装命令（`install.sh`、`install.ps1` 或 `ovp-agent install`）会删除这样的备份。

采集端不会降级，上一次升级尚未确认时也不会开始新的升级。

用 Docker 安装的采集端不会替换自身，收到推送的升级时会回复 "managed install"，升级方法是拉取新镜像。作为平台软件包或用包管理器安装的采集端同样不会替换自身，面板也不为它们提供升级：请用包管理器升级。在 Windows 上，`scoop update` 或 `winget upgrade` 之后，请在管理员窗口中再次执行 `ovp-agent install`，让服务运行新版本，见[包管理器](/zh/guide/install-packages#升级)。

### 推送升级的签名校验 {#signed-push}

从 v0.4 起，内置发布公钥的采集端只接受附带该发布 `SHA256SUMS` 与 `SHA256SUMS.sig` 的推送升级。采集端用自己内置的公钥验签，在清单中查找自己的文件名 `ovp-agent_<version>_<os>_<arch>`，并按清单中的哈希校验下载的文件。文件名里带有版本号，采集端只安装这个确切的版本，且从不降级，所以被攻破的服务端最多只能让它安装一个确实发布过的更新版本，既不能推送自制的二进制，也不能推送旧版本。这样的采集端通过能力 `upgrade.signed` 告知服务端。

- 以下推送会被采集端拒绝：没有附带清单、签名无效、清单中没有它的文件、服务端公布的哈希与清单不一致。采集端在日志中记录原因并报告给服务端，服务端以 `agent upgrade failed` 记录采集端给出的错误，例如 "the hub sent no signed checksum list; upgrade the hub, or put SHA256SUMS and SHA256SUMS.sig of this release on it; a development build of the hub never sends one"。
- **先升级服务端。** v0.4 之前的服务端不发送清单，所以 v0.4 及更新的采集端会拒绝它推送的所有升级。
- 服务端的开发构建（占位公钥）从不保存、获取或发送清单，即使你把文件放到它上面也一样，也不会返回 `409`：发布版采集端会以上面的消息拒绝它的推送。请运行服务端的发布构建。
- 采集端的开发构建（占位公钥）不声明 `upgrade.signed`。它像 v0.4 之前一样只按服务端公布的 SHA-256 校验下载，并记录一次日志。在 systemd 上它根本不会安装推送的升级，因为升级助手要求发布公钥。
- v0.4 之前的采集端从不要求清单，服务端照旧只带 SHA-256 向它们推送。

### 服务端从哪里取得签名清单 {#signed-list}

服务端把每个采集端版本的清单和采集端文件放在一起：`<data_dir>/agents/<version>/SHA256SUMS` 和 `SHA256SUMS.sig`。来源有三种：

1. 从 GitHub 下载采集端时，把该发布已验证的清单一并保存。
2. 推送一个还没有清单的版本、且检查更新已开启时，获取发布 `v<version>` 的这两个文件：在 `api.github.com` 上查找该发布，文件经你设置的镜像下载，验签通过后保存。获取失败后，10 分钟内不再为这个版本访问 GitHub。
3. 离线环境下由你自己放进去（见下文），或者放在服务端二进制旁 `agents` 目录中、与捆绑的采集端放在一起，服务端在下次启动时导入。

服务端发布包里捆绑的采集端不带清单：发布的 `SHA256SUMS` 也列出服务端压缩包本身，所以它不可能放在这个压缩包里。因此，关闭了检查更新的服务端要先放好离线副本，才能向带 `upgrade.signed` 的采集端推送。v0.4.0 之前的开发构建没有列出未压缩的采集端，它们的清单不会被接受；带签名的推送从 v0.4 开始。

手动添加清单：从发布页下载该发布的 `SHA256SUMS` 和 `SHA256SUMS.sig`，放进对应版本的目录，属主为服务端的用户，且可读（权限 `0644`）。以脚本安装（`/var/lib/ovp-hub`）的 0.4.0 版本为例：

```sh
sudo install -d -o ovp-hub -g ovp-hub -m 0755 /var/lib/ovp-hub/agents/0.4.0
sudo install -o ovp-hub -g ovp-hub -m 0644 SHA256SUMS SHA256SUMS.sig /var/lib/ovp-hub/agents/0.4.0/
```

Docker 中数据目录为 `/data`，服务端的用户为 `10001:10001`。服务端在每次推送时读取这两个文件，无需重启。它每次都会验签，忽略验签不通过的文件；读不到文件时记录一条警告并写明版本，权限错误时附带提示 "owner ovp-hub, mode 0644"。

### 推送的错误

| 响应 | 含义 | 处理方法 |
|---|---|---|
| `409` `signature_unavailable` | 采集端声明了 `upgrade.signed`，而服务端没有该版本可用的清单 | 开启检查更新，或把该发布的 `SHA256SUMS` 和 `SHA256SUMS.sig` 放进 `<data_dir>/agents/<version>/`（见上文） |
| `502` `signature_mismatch` | 服务端保存的清单中，该采集端文件的哈希与服务端持有的文件不一致：服务端上的采集端文件不是该发布所发布的文件，或者清单属于另一个发布。服务端日志写明两个哈希 | 确认清单属于该发布。否则停止服务端，删除 `<data_dir>/agents/<version>/` 后再启动：服务端会重新导入捆绑的采集端，或在下次推送时从 GitHub 下载该发布 |

发布是可复现构建的：二进制中的构建日期取发布提交的日期，所以重新构建同一个发布会得到逐字节相同的采集端，服务端不会因为发布被重新构建而遇到 `signature_mismatch`。

### 服务端能推送哪些版本

默认情况下，服务端提供它手上最新的采集端：随服务端一起发布的采集端，或者在开启检查更新时，GitHub 上的最新发布。它不会提供比服务端自身更旧的采集端。

关闭检查更新后，服务端无法获取任何新文件，只提供随它一起发布的采集端二进制（位于服务端二进制旁的 `agents` 目录），版本与服务端相同。要推送更新的采集端，请先升级服务端，或开启检查更新让服务端自行获取发布文件。带 `upgrade.signed` 的采集端还需要该发布的清单，见上文。

## 使用下载镜像

如果你的网络访问 GitHub 下载较慢或受限，可以设置镜像前缀：

| 组件 | 配置 |
|---|---|
| 服务端 | `OVP_GITHUB_MIRROR`、`--github-mirror`，或配置文件中的 `update.github_mirror` |
| 采集端（`ovp-agent update`） | `OVP_GITHUB_MIRROR` 或 `--github-mirror`（该命令不读取配置文件） |
| 采集端安装脚本 | `--github-mirror <prefix>`、`-GithubMirror <prefix>`（这两个脚本只校验 SHA-256，不验证签名，见[脚本安装](/zh/guide/install-script)） |
| `deploy/install-hub.sh` | `--github-mirror <prefix>`：签名必须通过校验，这要求脚本中内置正式发布公钥，并且有 OpenSSL 3.0 或更新版本，见[不用 Docker 安装服务端](/zh/guide/install-script#hub-signature) |

前缀会加在原始下载地址之前：`<镜像>/<原始地址>`。只有下载走镜像。服务端、`ovp-hub update`、`ovp-agent update` 和 `install-hub.sh` 直接向 `api.github.com` 查询版本，所以镜像无法把旧发布冒充成最新发布；采集端安装脚本则把镜像提供的内容当作最新发布。对 `ovp-hub update`、`ovp-agent update`、服务端下载采集端、服务端为推送升级获取的签名清单以及 `install-hub.sh` 来说，签名和校验和的验证规则不变，镜像无法替换成被修改过的文件。

## 关闭

| 组件 | 配置 | 效果 |
|---|---|---|
| 服务端 | `OVP_UPDATE_CHECK=false`、`--update-check=false` 或 `update.check: false` | 服务端不再向 GitHub 发出任何请求。面板会提示检查更新已关闭，`ovp-hub update` 也不会执行 |
| 采集端 | `OVP_UPDATE_CHECK=false`、`--update-check=false` 或 `update_check: false` | 采集端拒绝服务端推送的升级；`ovp-agent update`（读取环境变量）也不会执行 |
| 手机 App | 关于页的 **启动时每天自动检查一次** | App 只在你点 **检查更新** 时检查。`store` 渠道的构建从不检查 |

采集端从不自行访问 GitHub，只有你运行 `ovp-agent update` 时才会。

另见[服务端配置](/zh/reference/hub-config)和[采集端配置](/zh/reference/agent-config)。

## 发布文件

| 文件 | 内容 |
|---|---|
| `ovp-agent_<version>_<os>_<arch>.tar.gz`（Windows 为 `.zip`） | 采集端 |
| （只列在 `SHA256SUMS` 中）`ovp-agent_<version>_<os>_<arch>`，Windows 为 `.exe` | 未压缩的采集端，与服务端在 `/dl/` 下提供的文件相同。它们不作为单独的文件上传；其哈希供采集端校验推送的升级 |
| `ovp-hub_<version>_<os>_<arch>.tar.gz`（Windows 为 `.zip`） | 服务端，`agents/` 目录下含全部架构的采集端 |
| `OmniViewPlus_<version>_android.apk` | 安卓 App（自 v0.6.0 起）。只有维护者设置好 App 签名密钥之后的发布才有，见[手机 App](/zh/guide/mobile-app#安卓) |
| `OmniViewPlus_<version>_ios_unsigned.ipa` | 未签名的 iPhone App，供你自行签名（自 v0.6.0 起，条件与 APK 相同）。未验证 |
| `SHA256SUMS`、`SHA256SUMS.sig` | 校验和及其签名 |
