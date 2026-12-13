# 第 3 期：LuCI 页面、软件源与安装脚本真机验证

对应第 3 期规格 3.2、3.3、3.4 与第 8 节验收标准 1（经软件源安装、LuCI 页面填写）、4（系统升级保留软件源与配置）、5（「已实测」状态），是计划 2 的最后一份清单。采集端本身（服务、令牌、WAN、资源、闪存写入、手动安装的包）已在 [`p3-openwrt-agent.md`](p3-openwrt-agent.md) 中列出，本清单不重复其中任何一行，只在需要时引用它的行号。

编写时的代码：计划 2 全部任务合入之后的 `phase-3`（见提交记录）
编写日期：2026-12-13

> **本清单中没有任何一项是在真实路由器或 GitHub 上验证的。** 能在本机做的检查都已在 Docker 中完成，见文末「已在容器中完成的检查」。真机和 GitHub 上的测试由用户自己做（用户决定，2026-12-13）：每一行的「结果」列留空，测完填写「通过」「不通过」或「未验证」，并写上设备、日期和与期望不同的实际输出；不做的行写「未验证」和原因，不要留空。全部填完之前，两个 OpenWrt 安装页（`site/guide/install-openwrt.md`、`site/zh/guide/install-openwrt.md`）的「验证状态」保持「未验证」。

除非另有说明，命令都在路由器的 SSH 里以 root 执行。命令中的 `<…>` 换成实际值。`<服务端>` 是面板地址（带 `https://` 或 `http://`），`<令牌>` 是面板「设置 → 设备 → 添加设备」给出的注册令牌。

**做的顺序。** 软件源要先有维护者的密钥才能用：第 1 节（生成密钥并写入固定值）和第 2 节（第一次发布）做完之前，`install.sh` 在 OpenWrt 上只会安装「纯二进制」（第 3.9 行），第 3 至 10 节中经软件源的各行无法做。第 2 节的 PR 运行部分（2.1）不依赖密钥，可以现在就做。

## 0. 测试前准备

### 0.1 设备

| # | 型号 | 架构（`. /etc/openwrt_release; echo $DISTRIB_ARCH $DISTRIB_TARGET`） | 系统版本 | 内存 / 闪存（`free`、`df -h /overlay`） | 包格式 | 用于 |
|---|---|---|---|---|---|---|
| A | | | OpenWrt 24.10.x | | ipk（opkg） | 第 3 至 8 节 |
| B | | | OpenWrt 25.12.x | | apk | 第 3 至 8 节 |
| C | | | iStoreOS（记下基于 24.10 还是 25.12） | | | 第 9 节 |
| D | | `arm_cortex-a9_vfpv3-d16`（`mvebu`）或其他带 FPU 的 ARMv7 | OpenWrt 24.10.x 或 25.12.x | | | 第 10 节 |

A 与 B 与 `p3-openwrt-agent.md` 第 0.1 节中的 A、B 可以是同一批设备。C、D 没有设备时，对应的节整节写「未验证：没有设备」。做第 8 节的行需要能刷机并保留配置升级（`sysupgrade`）；做第 7 节的行需要设备上已有一份旧的脚本安装（见 7.0）。

### 0.2 服务端

- 用 `phase-3` 构建的服务端，或 v0.5.0 发布后的正式版。服务端放在路由器的局域网内。
- 服务端的 `install.sh` 要是带有真实固定值（`FEED_USIGN_SHA256`、`FEED_APK_SHA256` 不是 64 个零）的版本，否则第 3 节以后经软件源的行都会变成「纯二进制」。核对：

  ```sh
  curl -fsS <服务端>/install.sh | grep -E "^FEED_(USIGN|APK)_SHA256="
  ```

  期望：两行，值各为 64 位十六进制，不是全零。

### 0.3 要记下的东西

- 面板里新建的注册令牌 `<令牌>`；它的前 12 个字符记作 `<令牌开头>`，用来检查令牌有没有泄露（与 `p3-openwrt-agent.md` 第 0.2 节相同）。
- 每台设备在面板里的设备 ID，用于第 7、8 节比较前后是否一致。

## 1. 维护者：生成软件源密钥（发布前，一次性）

这一节**只由维护者**在自己信任的 Linux 或 macOS 机器上做，步骤全文在 [`docs/maintainers/openwrt-feed.md`](../maintainers/openwrt-feed.md)「One-time setup」。这里只列检查点，不要在本清单、聊天或日志里写出任何私钥。没有做完这一节就发布，v0.5.0 的发布会跳过 OpenWrt 软件包（决定 P3-v），装出来的路由器只有纯二进制。

| # | 步骤 | 期望 | 结果 |
|---|---|---|---|
| 1.1 | 在本地 Docker 守护进程上运行 `sh packaging/openwrt/scripts/gen-keys.sh ~/ovp-feed-keys`（`unset DOCKER_HOST; docker context use default`）。Windows 的 Git Bash 下加 `MSYS2_ARG_CONV_EXCL="/tmp;/bin/sh"` | 在仓库之外生成 `key-build`、`omniviewplus-usign.pub`、`private-key.pem`、`omniviewplus-apk.pem`；两个私钥文件的权限是 0600；脚本没有打印任何密钥 | |
| 1.2 | 把两个公钥复制到 `packaging/openwrt/keys/`；`sh packaging/openwrt/scripts/pins.sh print`，把它给出的两行替换进 `hub/installer/install.sh` | `FEED_USIGN_SHA256`、`FEED_APK_SHA256` 不再是全零 | |
| 1.3 | `OVP_OPENWRT_USIGN_KEY="$(cat ~/ovp-feed-keys/key-build)" OVP_OPENWRT_APK_KEY="$(cat ~/ovp-feed-keys/private-key.pem)" sh packaging/openwrt/scripts/check-keys.sh`；再 `sh packaging/openwrt/scripts/test.sh` 和 `go test ./hub/installer/ -run OpenWrt -count=1` | `check-keys.sh: OK`；`test.sh` 含 `ok   pins.sh`；`go test` 输出 `ok` | |
| 1.4 | 两个私钥存为 GitHub Environment `release` 的机密（决定 P3-ab；Environment 本身见 `p3-first-run.md` 第 1.5 行）：`gh secret set OVP_OPENWRT_USIGN_KEY --env release --repo tsix2019/omniviewplus < ~/ovp-feed-keys/key-build`，`OVP_OPENWRT_APK_KEY` 同理（用 `private-key.pem`）；`gh secret list --env release --repo tsix2019/omniviewplus`，再 `gh secret list --repo tsix2019/omniviewplus` | 两个机密名都在 `release` 的列表中；仓库级列表里没有同名机密（有就用 `gh secret delete <名称> --repo tsix2019/omniviewplus` 删除） | |
| 1.5 | `git status --short`，然后只提交两个公钥和 `install.sh` | 清单里只有这三个文件，没有任何私钥 | |
| 1.6 | 把 `key-build`、`private-key.pem` 拷到离线备份，再删除 `~/ovp-feed-keys` | 备份已做；本机上目录已不存在 | |
| 1.7 | 发布方提交的仓库里，`packaging/openwrt/keys/` 的两个文件在 `.gitattributes` 中是二进制 | `git check-attr -a packaging/openwrt/keys/omniviewplus-apk.pem` 含 `text: unset` | |

## 2. GitHub 上第一次真实运行

下列行都是只有 GitHub 能验证的：工作流在本机无法运行，只做过语法检查（`actionlint`）和脚本级的容器测试。每一行的「结果」写运行链接或日志中的关键行。

### 2.1 `openwrt.yml` 的 PR 运行（不需要密钥，可以现在做）

开一个改动 `packaging/openwrt/` 下任一文件的 PR（可以是一行注释）。

| # | 检查 | 期望 | 结果 |
|---|---|---|---|
| 2.1.1 | PR 上出现并通过的检查 | `openwrt.yml` 的 lint、build（只有 x86_64 的 24.10 与 25.12 两个组合）、rootfs-test 都成功；运行没有引用 `secrets.*`，日志里没有 `OVP_OPENWRT_` | |
| 2.1.2 | 一次性密钥的处理 | 构建物里只有公钥；没有任何 `key-build`、`private-key.pem` 或 `*.sec`（Actions 页的 Artifacts 列表） | |
| 2.1.3 | 构建物目录布局 | `pkgs-*`、`openwrt-feed` 等构建物能被下游作业下载，没有「artifact not found」或路径多一层的错误 | |
| 2.1.4 | `fromJSON` 矩阵 | build 作业按矩阵展开，名称与 `packaging/openwrt/targets.txt` 对应的行一致 | |
| 2.1.5 | SDK 镜像拉取 | 作业日志里镜像按摘要拉取成功，没有 Docker Hub 限流错误 | |
| 2.1.6 | `ubuntu-latest` 上的工具 | `jq`、`msgfmt`、Node 22 的 `--test-reporter=spec` 都可用；节点测试末尾有 `ℹ fail 0`（不要核对 `pass` 的个数） | |
| 2.1.7 | 路径过滤 | 只改 `site/` 下一个文件的 PR 不触发 `openwrt.yml`；改 `packaging/istore/` 或 `scripts/test-site-add-openwrt-feed.sh` 的 PR 触发 `site.yml` 与 `ci.yml` 的相应检查 | |

### 2.2 rootfs-test 里的宿主网关路径

rootfs-test 在 GitHub 的 runner 上要让容器里的路由器连到 runner 上的测试服务端，靠的是 Docker 的 `host-gateway`（本机 Docker Desktop 上用的是另一条路径）。

| # | 检查 | 期望 | 结果 |
|---|---|---|---|
| 2.2.1 | rootfs-test（24.10 与 25.12）的日志 | 测试服务端绑定的地址是容器能到达的那一个；日志里有设备在测试服务端上线、`"connected":true`、`ubus call luci.omniviewplus status` 的输出；没有「connection refused」或超时 | |
| 2.2.2 | 容器没有死而测试照过 | 日志中没有 `docker exec` 失败后仍然「通过」的等待；故意让容器启动失败（例如在一个测试分支里把镜像摘要改错）时，作业失败 | |
| 2.2.3 | 并行运行互不冲突 | 同一次运行里两个版本的容器名与端口不同；同时开两个 PR 运行也不互相干扰 | |
| 2.2.4 | 卸载后什么都不剩 | 日志末尾的 `--uninstall --purge` 检查通过（包、配置、状态目录、软件源、公钥、`sysupgrade.conf` 中的行都已删除） | |

### 2.3 发布：用真实密钥构建（第 1 节做完之后）

合并第 1.5 步的提交后，打正式版本的标签（预发布版如 `v0.5.0-rc.1` 不会有 OpenWrt 包，所以无法用来演练）。发布工作流先建草稿，构建、签名并测试 OpenWrt 包，把它们加进草稿和重新签名的 `SHA256SUMS`，然后**自己发布**，中间没有暂停，也不需要维护者操作。

- **不要在 GitHub 网页上点「Publish release」。** 工作流还在运行时手动发布，发布出去的 `SHA256SUMS` 缺少 OpenWrt 的行，之后的作业也会被跳过。
- 下面各行看的是这次运行的作业日志和发布之后的发布页。有一行不过时，先不要宣布这个版本，把问题登记到第 12 节第 4 条所说的位置。
- 发布步骤之后的某一步失败（例如登录 ghcr 或移动 `latest` 镜像标签时的临时错误）时，在运行页点「Re-run failed jobs」：发布已经为同一标签和提交完成时，`publish` 跳过发布步骤，继续做后面的步骤，后续的 `site`、`nas`、`packages`、`chart` 作业照常运行。

| # | 检查 | 期望 | 结果 |
|---|---|---|---|
| 2.3.1 | `kind` 步骤 | 正式 tag 上判定为「要构建 OpenWrt 包」；没有「OpenWrt packages skipped」警告 | |
| 2.3.2 | `check-keys.sh` 在构建之前运行 | 日志中先出现 `check-keys.sh: OK`；密钥没有出现在任何日志行里（多行机密的打码**未验证过**：整份日志搜索 `BEGIN`、`ovp_` 和密钥的前几个字符，应该一个也没有） | |
| 2.3.3 | 16 个 SDK 构建（8 个架构 × 24.10、25.12） | 全部成功；没有磁盘空间不足；各自上传 `pkgs-<系列>-<架构>` | |
| 2.3.4 | 非 x86_64 的包 | 任取 `mipsel_24kc` 的 ipk 与 apk，解包核对：`Architecture`、`Depends`、二进制是该架构的 ELF | |
| 2.3.5 | 机密只在预期的步骤里 | 用到签名私钥的作业（`release`、`openwrt-prepare`、`openwrt-build`、`publish`）在运行页显示 `release` Environment 的部署（决定 P3-ab）；工作流日志中，`OVP_OPENWRT_*`、`KEY_BUILD`、`PRIVATE_KEY` 只出现在 `check-keys.sh` 步骤和 SDK 构建步骤的 env 里（仓库里 `grep -n 'secrets.OVP_OPENWRT' .github/workflows/*.yml` 同样只有这两类位置） | |
| 2.3.6 | `verify-feed.sh` | 日志中每个 24.10 索引有 `usign -V` 通过、每个 25.12 索引有 `apk verify` 通过，`Packages.gz` 与 `Packages` 一致；条数等于 `targets.txt` 的行数 | |
| 2.3.7 | rootfs-test（发布模式，真实固定值） | 24.10 与 25.12 都通过，用的是真实的固定值，不是 `OVP_TEST_FEED_*` 测试钩子 | |
| 2.3.8 | 发布上的资产 | 工作流结束后 `gh release view v0.5.0 --json assets,isDraft`：`isDraft` 为 `false`；有 `openwrt-feed.tar.gz` 和各单包文件；`SHA256SUMS` 比 GoReleaser 原来的 28 行多出 OpenWrt 各文件的行（具体行数以 `publish` 作业日志为准）并有新的 `.sig` | |
| 2.3.9 | 重新签名后的校验 | `SHA256SUMS.sig` 用发布公钥验证通过（`publish` 作业中的 `relsign` 步骤；也可以按安装页「Single package files」的代码块在电脑上验证） | |
| 2.3.10 | `gh release upload --clobber`、`delete-asset` 对草稿有效；重新运行 | 日志中没有权限错误；重新运行作业（re-run）后资产没有重复；若有发布之后的失败而重新运行过，日志显示 `publish` 跳过了发布步骤并完成后面的步骤 | |
| 2.3.11 | 发布后触发站点部署 | 工作流发布之后 `site.yml` 被 `workflow_dispatch` 触发（只有 `actions: write` 权限），部署成功 | |

### 2.4 站点部署：`/openwrt/`

| # | 检查 | 期望 | 结果 |
|---|---|---|---|
| 2.4.1 | 站点上的软件源 | 浏览器或 `curl -fsSI` 访问 `https://tsix2019.github.io/omniviewplus/openwrt/omniviewplus-usign.pub`、`omniviewplus-apk.pem`、`24.10/x86_64/Packages.sig`、`25.12/x86_64/packages.adb` 都是 200 | |
| 2.4.2 | 公钥与固定值一致 | `curl -fsS https://tsix2019.github.io/omniviewplus/openwrt/omniviewplus-usign.pub \| sha256sum` 等于 `FEED_USIGN_SHA256`；apk 的 `.pem` 等于 `FEED_APK_SHA256` | |
| 2.4.3 | 目录完整 | 站点上 16 个组合的目录都在；`site-add-openwrt-feed.sh` 的检查没有因为发布物少一行而失败 | |
| 2.4.4 | 文档页 | `/guide/install-openwrt` 与 `/zh/guide/install-openwrt` 都能打开，页内锚点（`#unsupported`、`#from-script-install`、`#single-files`）有效 | |
| 2.4.5 | 站点的发布版本选择 | 站点上的 OpenWrt 软件源来自最新的发布版本，没有因为存在更新的旧系列补丁版而选错（见 Task 10/11 复审意见） | |

## 3. 经软件源安装（opkg 24.10 与 apk 25.12）

在设备 A、B 上各做一遍。设备上没有旧的脚本安装（第 7 节单独做）。进入这一节之前，`p3-openwrt-agent.md` 第 0.4 节的「手动安装包」不要做，改用下面的软件源安装；它们的采集端检查行（第 1、2 节）在本节安装之后照做一遍即可，不用重做这里已有的。

| # | 项 | 操作 | 期望 | A 结果 | B 结果 |
|---|---|---|---|---|---|
| 3.1 | 一条命令安装（验收 1） | `uclient-fetch -qO- <服务端>/install.sh \| sh -s -- --hub <服务端> --token <令牌>` | 输出含 `OpenWrt: package manager opkg`（B 为 `apk`）、`package architecture <架构>`、`added the feed …/24.10/<架构>/ and its key`（B 为 `25.12`）、`installed omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn …`；没有 `installing the plain binary`；30 秒内设备在面板上线 | | |
| 3.2 | 公钥的固定值（P3-f） | 在路由器上 `sha256sum /etc/opkg/keys/*`（A）或 `sha256sum /etc/apk/keys/omniviewplus.pem`（B） | 其中一个值等于 `FEED_USIGN_SHA256`（A）或 `FEED_APK_SHA256`（B），也等于第 2.4.2 行的值 | | |
| 3.3 | 软件源配置 | A：`cat /etc/opkg/customfeeds.conf; ls /etc/opkg/keys`；B：`cat /etc/apk/repositories.d/omniviewplus.list; ls /etc/apk/keys` | A：有一行 `# omniviewplus key <16 位指纹>` 和 `src/gz omniviewplus https://tsix2019.github.io/omniviewplus/openwrt/24.10/<架构>`，`/etc/opkg/keys/` 下有同名文件；B：`…/openwrt/25.12/<架构>/packages.adb` 和 `omniviewplus.pem` | | |
| 3.4 | 系统升级保留项 | `grep omniviewplus /etc/sysupgrade.conf` | A：`/etc/opkg/keys/<指纹>`；B：`/etc/apk/keys/omniviewplus.pem` 与 `/etc/apk/repositories.d/omniviewplus.list` | | |
| 3.5 | 三个包都装上了 | A：`opkg list-installed \| grep omniviewplus`；B：`apk list -I \| grep omniviewplus` | `omniviewplus-agent`、`luci-app-omniviewplus`、`luci-i18n-omniviewplus-zh-cn` 三个都在，版本都是 0.5.0（`luci-i18n-…` 的版本也是 0.5.0，不是 `0.261212.x` 一类） | | |
| 3.6 | 以后可以经软件源升级 | `opkg update && opkg list-upgradable`（A）、`apk update && apk upgrade -s`（B） | 没有签名错误；没有可升级项（刚装好）。有新版本时才会列出 | | |
| 3.7 | 软件源签名确实被检查 | 在设备上临时把软件源的索引换成被篡改的（例如用 `uhttpd` 或另一台机器上的 https 镜像，改一个字节后用 `--feed-url` 的方式装；做不了就写「未验证」） | 软件包管理器报签名错误，不安装；`install.sh` 以非零退出 | | |
| 3.8 | 固定值不符时拒绝 | 在设备上把 `install.sh` 下载到 `/tmp/i.sh`，把其中 `FEED_USIGN_SHA256`（B 为 `FEED_APK_SHA256`）的末位改一位，执行 `sh /tmp/i.sh --hub <服务端> --token <令牌>`（已装过时先 `--uninstall`） | 报密钥与固定值不符并停止，不添加软件源，不回退到纯二进制（设备上没有新增 `/etc/opkg/keys` 文件或 `repositories.d/omniviewplus.list`） | | |
| 3.9 | 固定值是占位时回退到纯二进制 | 用发布前（固定值全零）的 `install.sh`，或把两个固定值都改成 64 个零 | 日志含 `this install.sh has no pinned feed key yet …` 和 `installing the plain binary instead`；装上的是 `/usr/bin/ovp-agent` 与 `/etc/init.d/ovp-agent`；`--feed-url` 此时停止并报 `feed key not set` | | |
| 3.10 | 不满足签名检查的路由器被拒绝 | 在 `/etc/opkg.conf` 里加一行 `option force_checksum`（B：在 `/etc/apk/config` 里加 `allow-untrusted`），运行安装命令；做完删掉那一行 | 报「opkg … set to skip or replace the package checks」（B：「apk … accepts packages without a valid signature」）并停止，不添加软件源 | | |
| 3.11 | 闪存不足时不安装包 | 用 `dd if=/dev/zero of=/overlay/fill bs=1k count=<剩余可用 KB 减 2000>` 把剩余空间压到约 2 MB（没有 `/overlay` 的设备改用 `/`），运行安装命令；做完 `rm /overlay/fill` | 日志说明闪存不足、没有安装包；没有留下半个软件源配置或半装的包（A：`opkg list-installed \| grep omniviewplus` 为空；B 同理）；`--no-feed` 能装上纯二进制 | | |
| 3.12 | `--dry-run` | 先 `--uninstall`，再运行安装命令加 `--dry-run` | 输出 `[dry-run]` 行，含检查固定值、添加软件源、保留到 `sysupgrade`；设备上没有任何文件被改动（`/etc/opkg/customfeeds.conf`、`sysupgrade.conf` 与运行前相同） | | |

## 4. LuCI 页面

在 A、B 上用浏览器打开路由器的 LuCI（先 3.1 装好）。页面在 **服务 → OmniViewPlus**。令牌行的含义：设备令牌来自面板「设置 → 设备」，注册令牌是上文的 `<令牌>`。

### 4.1 状态区

| # | 项 | 操作 | 期望 | A 结果 | B 结果 |
|---|---|---|---|---|---|
| 4.1.1 | 菜单与权限 | 以 root 登录，看左侧菜单 | 「服务」下有 OmniViewPlus；打开页面不报权限错误 | | |
| 4.1.2 | 状态显示 | 页面打开后看状态框 | 服务为「运行中」，服务端连接为「已连接」，设备 ID 与面板一致，采集端版本为 0.5.0，登记状态为「已登记：设备令牌已保存在本路由器上」，最近错误为空 | | |
| 4.1.3 | 打开面板 | 点 **打开面板** | 新标签页打开 `<服务端>` | | |
| 4.1.4 | 5 秒刷新 | 页面不动，执行 `/etc/init.d/omniviewplus stop`，等 10 秒，再 `start` | 10 秒内状态变为「已停止」「未连接」，`start` 后 15 秒内回到「运行中」「已连接」，无需刷新页面 | | |
| 4.1.5 | 最近错误 | 把 `hub` 改成一个连不上的地址并保存应用（把「服务端地址」临时改成 `http://192.0.2.1:4399` 后保存应用，做完改回） | 最近错误区出现错误文字，不含令牌；改回后错误消失 | | |
| 4.1.6 | ubus 对象 | `ubus call luci.omniviewplus status; ubus call luci.omniviewplus version` | `status` 含 `running`、`connected`、`device_id`、`enrolled`（为 `true`），与页面一致；输出里没有任何令牌；`version` 为 0.5.0 | | |

### 4.2 表单

先把设备恢复成「已登记、`enabled=1`」的状态。每行做完恢复原值。

| # | 项 | 操作 | 期望 | A 结果 | B 结果 |
|---|---|---|---|---|---|
| 4.2.1 | 保存并应用 | 把「显示名」改成 `luci-test`，点 **保存并应用** | 保存成功；`uci get omniviewplus.main.name` 为 `luci-test`；服务重新载入；面板里新登记的设备才会用新名字，已登记设备的名称不变（记下实际现象） | | |
| 4.2.2 | 令牌：保持 | 设备已有令牌时，页面上两个令牌框的占位字为「已保存（不显示），留空则保留」，框中是空的；不填，改别的项后保存 | 令牌框不显示任何令牌；保存后 `uci show omniviewplus.main` 里的令牌值与保存前相同（用 `uci get omniviewplus.main.token \| md5sum` 前后比较，不要显示它） | | |
| 4.2.3 | 令牌：替换 | 在设备令牌框里填一个新的有效设备令牌，保存并应用 | 设备用新令牌连上（面板里仍是同一设备，或按令牌所属的设备）；`uci get omniviewplus.main.token \| md5sum` 变了；占位字仍是「已保存…」 | | |
| 4.2.4 | 令牌：清除 | 勾选「删除已保存的设备令牌」，保存并应用 | `uci get omniviewplus.main.token` 报 `Entry not found`；已登记的路由器仍然在线（它用 `/etc/omniviewplus` 里保存的令牌）；占位字变为「未设置」 | | |
| 4.2.5 | 已登记且两个令牌都空 | 令牌框都是空的，`enrolled` 为真，勾选启用，保存 | 表单不报「请填写设备令牌或注册令牌」；服务运行，设备在线（决定 P3-u） | | |
| 4.2.6 | 未登记且两个令牌都空 | 先 `/etc/init.d/omniviewplus stop; rm /etc/omniviewplus/state.json`（会让设备以新设备登记，做完在面板里删掉旧的；做不了就写「未验证」），令牌清空，勾选启用，保存 | 表单报「请填写设备令牌或注册令牌」，不保存 | | |
| 4.2.7 | 更换服务端、不填令牌 | 已登记路由器，把「服务端地址」改成另一个服务端（或同一服务端的另一个端口），不填令牌，保存并应用 | 采集端登录失败，「最近错误」显示原因（页面与安装页都写明：旧令牌属于旧服务端）；填新服务端的令牌后恢复 | | |
| 4.2.8 | 服务端地址校验 | 地址分别填 `https://user:pass@host`、`ftp://host`、`HTTP://host`、空（启用时） | 依次报「地址中不能包含用户名或密码」「地址必须以 http:// 或 https:// 开头」「请用小写的 http:// 或 https://」「启用采集端前请填写服务端地址」；都不保存 | | |
| 4.2.9 | 采集器多选 | 取消「磁盘读写」，保存并应用；`uci get omniviewplus.main.collectors` | `all,-diskio`；面板中该设备的磁盘读写图表不再更新；页面没有列出的采集器（GPU、容器等）保持原样 | | |
| 4.2.10 | WAN 探测目标校验 | 填 `dns.example.com`；再填五个 IP | 都报「请填写最多 4 个用逗号分隔的 IP 地址，不支持主机名」，不保存；填 `223.5.5.5,1.1.1.1` 可保存 | | |
| 4.2.11 | 探测中的写请求 | 打开该选项，保存；`uci get omniviewplus.main.probe_write`；`tr '\0' '\n' < /proc/$(pidof ovp-agent)/environ \| grep OVP_PROBE_WRITE` | `1`；`OVP_PROBE_WRITE=true`；关闭后变量消失 | | |
| 4.2.12 | 令牌不会泄露 | 保存带令牌的表单之后：`logread \| grep -c '<令牌开头>'`；`ubus call service list \| grep -c '<令牌开头>'`；浏览器里「查看页面源代码」搜索令牌开头 | 三者都是 `0`（LuCI 发出的 `uci` 请求体里的令牌不计，它只在保存那一刻经 HTTPS 或局域网发出：记下路由器的 LuCI 是 http 还是 https） | | |
| 4.2.13 | 配置文件权限 | `ls -l /etc/config/omniviewplus` | 保存前后都是 `-rw-------` | | |
| 4.2.14 | 管理员专用的说明 | 页面上和安装页上都写明：能改 UCI `omniviewplus` 的人可以把 `hub` 指到别处并收到令牌 | 记下页面本身有没有这条提醒（安装页「Access to this page is for administrators only」有；页面上没有的话，只要安装页有就行）；用一个没有 `luci-app-omniviewplus` 权限的 LuCI 账号登录，看不到该页面或不能保存 | | |

## 5. 中文翻译

| # | 项 | 操作 | 期望 | A 结果 | B 结果 |
|---|---|---|---|---|---|
| 5.1 | 切换语言 | LuCI「系统 → 系统 → 语言和样式」选「简体中文（zh_cn）」，保存应用，刷新 | 菜单项、状态区各标签、表单全部字段与说明文字、校验提示、「保存并应用」按钮都是中文；没有留下英文的整句（`OmniViewPlus` 本身和 `ovp-agent` 等名字除外） | | |
| 5.2 | 页脚 | 页面底部 | 显示「项目地址」「联系邮箱」，地址是 `https://github.com/tsix2019/omniviewplus` 与 `tsix2019@gmail.com` | | |
| 5.3 | 语言包的来源 | 没有装 LuCI 中文时的安装行为 | 装有 LuCI 中文翻译（`luci-i18n-base-zh-cn`）时，`install.sh` 才一并安装 `luci-i18n-omniviewplus-zh-cn`（第 3.1 行的输出）；没装的路由器上不装它，页面显示英文 | | |
| 5.4 | 切回英文 | 语言改回 English（auto 或 en） | 页面回到英文，没有乱码 | | |

## 6. 安装脚本的选项：`--no-feed`、`--uninstall`、`--purge`

这些行都会改变设备状态，按顺序做；每一行的起点写在「前提」里。

| # | 项 | 前提与操作 | 期望 | A 结果 | B 结果 |
|---|---|---|---|---|---|
| 6.1 | `--no-feed` | 干净的设备：`uclient-fetch -qO- <服务端>/install.sh \| sh -s -- --hub <服务端> --token <令牌> --no-feed` | 日志含 `--no-feed: installing the plain binary`；有 `/usr/bin/ovp-agent`、`/etc/init.d/ovp-agent`、`/etc/ovp-agent`；没有 `omniviewplus-agent` 包、没有 LuCI 页面、没有软件源；设备在面板上线；`cat /usr/share/ovp-agent/install-type` 不存在（不是包安装） | | |
| 6.2 | 已装包再 `--no-feed` | 在已经装了包的设备上运行 6.1 的命令 | 报 `the omniviewplus-agent package is installed, so the plain binary is not installed over it` 并停止，设备上没有改变 | | |
| 6.3 | `--no-service` | 干净的设备：加 `--no-service` | 只放二进制，没有服务、没有包、没有软件源 | | |
| 6.4 | `--uninstall`（纯二进制） | 接 6.1：`… \| sh -s -- --uninstall` | 服务和二进制删除；`/etc/config/omniviewplus`（若有）、`/etc/ovp-agent` 保留（日志 `were kept, so that a new install is the same device`）；面板上设备离线但还在 | | |
| 6.5 | 重新安装保留设备 | 6.4 之后先用同样的命令但不带令牌（`--hub` 同前、`--no-feed`），再带上原来的 `--token <令牌>` 重装 | 不带令牌时按设计拒绝：报 `one of --token or --enroll-token is required` 并停止，设备上没有改变（纯二进制安装始终需要令牌；不带令牌的重装只在软件源安装时可用，见 6.5a）。带令牌重装后设备 ID 与面板中原来的相同，没有新设备 | | |
| 6.5a | 经软件源重装也不需要令牌 | 6.4 之后不带 `--no-feed`、不带令牌运行安装命令（`--hub` 同前） | 日志含 `no token given: the agent keeps the device token this router already has`；包装好，设备令牌取自保留下来的 `/etc/ovp-agent`（`config.yaml` 的 `token:` 行写入 UCI `token`，或复制的 `state.json`），日志不显示令牌；设备 ID 不变、没有新设备 | | |
| 6.6 | `--uninstall`（包） | 在 3.1 装好的设备上：`… \| sh -s -- --uninstall` | 三个包、软件源配置、公钥、`sysupgrade.conf` 中加入的行、`/var/run/ovp-agent/*` 消失（`opkg list-installed \| grep omniviewplus`、`ls /etc/opkg/keys`、`cat /etc/opkg/customfeeds.conf`；B 看 `ls /etc/apk/keys /etc/apk/repositories.d`）；`/etc/config/omniviewplus` 与 `/etc/omniviewplus` 保留；LuCI 菜单里没有 OmniViewPlus（刷新页面，必要时 `rm -rf /tmp/luci-*`） | | |
| 6.7 | 保留后重装是同一设备 | 6.6 之后再运行安装命令，不带令牌 | 设备以原 ID 上线 | | |
| 6.8 | `--uninstall --purge` | 之后运行 `… \| sh -s -- --uninstall --purge` | 日志 `--purge: removed /etc/config/omniviewplus, /etc/omniviewplus and /etc/ovp-agent with the device token`；这三处都不存在；`find / -xdev \( -name '*omniviewplus*' -o -name '*ovp-agent*' \) 2>/dev/null` 没有输出（除 `/tmp/i.sh` 之类自己放的文件） | | |
| 6.9 | `--purge` 单独使用 | `… \| sh -s -- --purge` | 报 `--purge goes with --uninstall`，不做任何事 | | |
| 6.10 | `--purge` 之后新设备 | 重装时需要令牌 | 不带令牌时安装停止或服务不启动（日志说明没有令牌）；带令牌后在面板上是新设备（旧设备要在面板里删除） | | |
| 6.11 | 手动卸载的代码块 | 安装页「Uninstall」里的 opkg / apk 手动代码块，在装好包的设备上运行（先 `opkg remove …`/`apk del …`） | 软件源配置、公钥和 `sysupgrade.conf` 中的行被删除；`install.sh --uninstall` 之后不再报告有东西可清 | | |
| 6.12 | 手动添加软件源的代码块 | 安装页「By hand with opkg / apk」里的代码块，在没有软件源的设备上运行 | 固定值相符时添加成功并装上 LuCI 包；`install.sh --uninstall` 也能清理手动添加的软件源（因为代码块写了 `# omniviewplus key` 行） | | |
| 6.13 | `--feed-url` | 先在另一台机器上用 https 搭一份软件源的镜像（`wget -r` 站点的 `/openwrt/`，或用 `--feed-url` 指向另一个确实在线的副本），再装 | 安装成功，公钥仍按固定值校验；`--feed-url` 用 `http://` 报 `--feed-url must start with https://`；用到固定值不符的镜像时拒绝 | | |
| 6.14 | 路由器没有 curl 时的命令 | 面板里的安装命令以 `curl` 开头；改成 `uclient-fetch -qO-` 的写法（安装页写明的） | 同 3.1 | | |

## 7. 接管旧的脚本安装与回滚

接管指：路由器上已有 `install.sh`（v0.4.0 及之前或 `--no-feed`）安装的采集端，改为软件包。做之前在面板里记下设备 ID。

### 7.0 准备旧安装

在设备 A（B 也做更好）上先 `uclient-fetch -qO- <服务端>/install.sh | sh -s -- --hub <服务端> --token <令牌> --no-feed`（第 6.1 行），确认设备在线、`ls /etc/init.d/ovp-agent /etc/ovp-agent` 存在。分两种旧安装各做一遍 7.1：用**注册令牌**（`--enroll-token`）装的，登记后令牌在 `/etc/ovp-agent/state.json`；用**设备令牌**（`--token`）装的，令牌只在 `/etc/ovp-agent/config.yaml` 的 `token:` 行，没有 `state.json`（7.1a）。每次做下面一行前，用同样的命令恢复这个状态（没有设备令牌丢失的话，不需要重新给令牌）。

| # | 项 | 操作 | 期望 | A 结果 | B 结果 |
|---|---|---|---|---|---|
| 7.1 | 接管（安装页「Moving from a script install」） | `uclient-fetch -qO- <服务端>/install.sh \| sh -s -- --hub <服务端>`（不带令牌） | 日志先添加软件源并确认包可安装，然后停止并禁用旧服务；`/etc/init.d/ovp-agent` 不再存在；`/etc/omniviewplus/state.json` 与 `machine-id` 是从 `/etc/ovp-agent` 复制来的；`/etc/ovp-agent/config.yaml.replaced-by-package` 存在、权限 `-rw-------`；包已装、服务运行；面板中设备 ID 不变、没有新设备 | | |
| 7.1a | 接管用设备令牌装的旧安装（FB 修复 I-1） | 旧安装用 `--token <设备令牌> --no-feed` 装好、确认 `/etc/ovp-agent/state.json` 不存在；然后同 7.1，不带令牌 | 不报 `one of --token or --enroll-token is required`；日志说明令牌取自 `/etc/ovp-agent/config.yaml`（不显示令牌本身）；`uci -q get omniviewplus.main.token` 有值（不要把值贴进本文件，只记「有」）、`enroll_token` 为空；整份日志与 `logread` 中搜索令牌前几个字符没有结果；包的服务运行，设备 ID 不变、没有新设备；LuCI 状态区**登记状态**显示 `Enrolled: device token stored in the settings below`（中文界面「已登记：设备令牌保存在下方的设置中」） | | |
| 7.1b | 给出的令牌优先 | 同 7.1a 的旧安装，但运行时带 `--token <另一个设备令牌>` | UCI 中保存的是命令给出的令牌，不是 `config.yaml` 中的旧令牌 | | |
| 7.2 | 旧服务在接管之后没有残留 | `pidof ovp-agent \| wc -w; ls /usr/bin/ovp-agent /etc/init.d/ovp-agent` | 只有一个 `ovp-agent` 进程，`/usr/bin/ovp-agent` 是包里的，`/etc/init.d/ovp-agent` 不存在；`/etc/rc.d/` 里没有指向旧脚本的链接 | | |
| 7.3 | 旧令牌的残留 | `ls -l /etc/ovp-agent/` | `config.yaml.replaced-by-package` 仍在，只有 root 可读；其余旧文件按安装页描述处理 | | |
| 7.4 | 安装页的清理命令 | 运行安装页给出的 `if [ ! -e /etc/init.d/ovp-agent ] && /etc/init.d/omniviewplus running; then rm -r /etc/ovp-agent; …` | 包的服务在运行时删除 `/etc/ovp-agent`；服务没运行时打印 `the old script install is still there or the package's service is not running: keep /etc/ovp-agent` 并不删除（用 `/etc/init.d/omniviewplus stop` 试一次） | | |
| 7.5 | 回滚：包安装失败时恢复旧安装（P3 复审 I-1） | 先恢复旧安装（7.0）。在一台电脑上搭一个 https 软件源镜像，其中把设备架构的 `omniviewplus-agent` 包文件改一个字节（索引与签名不动），然后 `… \| sh -s -- --hub <服务端> --feed-url <镜像>`。做不了镜像就写「未验证」 | 干跑（`opkg install --noaction` 或 `apk add -s`）通过，之后真正安装失败：日志说明失败，旧服务重新启用并运行，`/etc/init.d/ovp-agent`、`/usr/bin/ovp-agent`、`/etc/ovp-agent/config.yaml` 都回到原位，面板里设备保持在线，设备 ID 不变；`/etc/omniviewplus/` 里复制来的状态可以保留。若日志说 `could not be put back completely`，把完整输出贴到结果里：这是需要修的问题 | | |
| 7.6 | 包不可安装时不动旧安装 | 恢复旧安装；让软件源在干跑时失败（例如把设备 DNS 指向不存在的地址，或把 `--feed-url` 指向一个没有该架构的镜像） | 安装停止（`--feed-url` 时）或回退到纯二进制（不带 `--feed-url` 时）；旧服务**没有**被停止或移动；设备一直在线 | | |
| 7.7 | 闪存不足时先卸载再装 | 恢复旧安装；按 3.11 把剩余空间压到约 2 MB；运行安装命令 | 日志说明闪存不足、旧安装原封不动；`rm /overlay/fill` 后，先 `--uninstall`（保留 `/etc/ovp-agent`）再运行安装命令（不带令牌）：设备 ID 不变 | | |
| 7.8 | 已有 UCI 配置时再次安装 | 在 3.1 装好的设备上，把 `name` 改成 `keep-me`、`probe_allow` 改成 `none`，再运行安装命令（相同的 `--hub`，不带 `--name`） | 这两个值保留不变；`install.sh` 没有把它们改回默认值 | | |

## 8. 系统升级保留软件源与配置（验收标准 4）

在 A、B 上各做一遍；`p3-openwrt-agent.md` 第 8 节检查的是身份（设备 ID）与 `sysupgrade -l` 中的采集端文件，这里补软件源与重装。

| # | 项 | 操作 | 期望 | A 结果 | B 结果 |
|---|---|---|---|---|---|
| 8.1 | 升级前列表 | `sysupgrade -l \| grep -E 'omniviewplus\|opkg/keys\|apk'` | 列出 `/etc/config/omniviewplus`、`/etc/omniviewplus/…`、公钥文件（B 还有 `/etc/apk/repositories.d/omniviewplus.list`） | | |
| 8.2 | 保留配置升级 | 刷同一大版本的另一固件，保留配置（不加 `-n`） | 路由器重启后可登录 | | |
| 8.3 | 升级后软件源还在 | A：`cat /etc/opkg/customfeeds.conf; ls /etc/opkg/keys`；B：`cat /etc/apk/repositories.d/omniviewplus.list; ls /etc/apk/keys` | 与升级前相同，不必重新添加软件源 | | |
| 8.4 | 升级后的包 | `ls /etc/init.d/omniviewplus` | 原版 OpenWrt 上包被清掉（文件不存在）；iStoreOS 上记下实际情况（第 9 节） | | |
| 8.5 | 经软件源重装 | `opkg update && opkg install luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn omniviewplus-agent`（B：`apk update && apk add …`），然后 `/etc/init.d/omniviewplus enable && /etc/init.d/omniviewplus restart`（安装页「Upgrade」的手动写法） | 没有签名错误；`/etc/config/omniviewplus` 保留原值（没有 `-opkg` 或 `.apk-new` 文件覆盖它）；设备以原 ID 上线 | | |
| 8.6 | 经 `install.sh` 重装 | 另一次升级后：`uclient-fetch -qO- <服务端>/install.sh \| sh -s -- --hub <服务端>`（不带令牌） | 日志含 `added the feed` 或说明软件源已在；包装好；设备 ID 不变；`sysupgrade.conf` 里没有重复的行（`sort /etc/sysupgrade.conf \| uniq -d` 为空） | | |
| 8.6a | 设备令牌路由器升级后经 `install.sh` 重装 | 在一台用设备令牌装包的路由器上（`--token <设备令牌>`，从未用注册令牌登记，`/etc/omniviewplus/state.json` 不存在）保留配置升级，然后同 8.6，不带令牌 | 不报 `one of --token or --enroll-token is required`；日志含 `no token given: the agent keeps the device token this router already has`；`uci -q get omniviewplus.main.token` 仍有值；设备 ID 不变、没有新设备；LuCI **登记状态**显示 `Enrolled: device token stored in the settings below` | | |
| 8.7 | 重复运行安装命令 | 在装好的设备上，同样的命令再运行一次 | 幂等：没有重复的软件源行、公钥文件、`sysupgrade.conf` 行；包版本不变 | | |
| 8.8 | 软件包升级（发布新版本之后做） | `opkg update && opkg upgrade omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn`；B：`apk update && apk upgrade omniviewplus-agent luci-app-omniviewplus luci-i18n-omniviewplus-zh-cn` | 版本更新，设备 ID 不变，服务重启后在线。**`apk upgrade <包名>` 的写法未验证**：不行时记下报错，并把安装页改成 `apk upgrade`（不带包名） | | |
| 8.9 | 24.10 到 25.12 的升级（有条件才做） | 用保留配置的方式从 24.10 升到 25.12，再运行安装命令 | 软件源改成 apk 的 `25.12`，旧的 opkg 软件源配置文件不再有用；设备 ID 是否保留按安装页描述记录 | | |
| 8.10 | 在线固件选择器 / attended sysupgrade | 用 firmware selector 构建固件（不含本包）并刷入，保留配置 | 安装页说「官方源之外的包要重装」：核对此说法，记下重装后设备是否保持原 ID | | |

## 9. iStoreOS（设备 C）

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 9.1 | 包管理器与目录 | `. /etc/openwrt_release; echo $DISTRIB_ID $DISTRIB_RELEASE; command -v opkg apk` | 记下：基于 24.10 的用 opkg，基于 25.12 的用 apk；`install.sh` 日志中的 `OpenWrt: package manager …` 与之相符 | |
| 9.2 | 经软件源安装 | 同 3.1 | 同 3.1；软件源目录与包管理器对应（opkg 对 `24.10`、apk 对 `25.12`）；设备在线 | |
| 9.3 | LuCI 页面 | iStoreOS 的 LuCI 里找 OmniViewPlus（可能不在「服务」下） | 页面可以打开，状态区正常，保存应用可用。记下菜单位置；若主题把页面渲染坏了，记下截图 | |
| 9.4 | 签名检查的设置 | 看 `/etc/opkg.conf`、`/etc/opkg/*.conf`（apk：`/etc/apk/config`） | 没有 `force_checksum`、`verify_program`、`allow-untrusted`、`keys-dir`；有则 `install.sh` 拒绝，记下 iStoreOS 默认是否触发 | |
| 9.5 | iStore 应用商店不受影响 | 装好后打开 iStore | 商店正常；本包不在商店里（安装页写的是「not in iStore yet」） | |
| 9.6 | 保留配置升级后的包（文档说要检查） | 保留配置升级后 `ls /etc/init.d/omniviewplus` | 记下包是否还在；与安装页「On iStoreOS, check after an upgrade whether the package is still there」一致 | |
| 9.7 | 卸载 | `--uninstall`；`--uninstall --purge` | 同 6.6、6.8 | |

## 10. mvebu（`arm_cortex-a9_vfpv3-d16`，设备 D）

这是软件源中唯一一个 Cortex-A9 架构，对应带 FPU 的 Marvell Armada 38x（如 Linksys WRT3200ACM）。`bcm53xx` 一类没有 FPU 的 Cortex-A9 设备不在支持范围，不在这里测。

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 10.1 | 架构与 FPU | `grep -E 'DISTRIB_ARCH' /etc/openwrt_release; grep -i -E 'vfpv3|vfpv4' /proc/cpuinfo \| head -n 1` | `arm_cortex-a9_vfpv3-d16`；`Features` 一行含 `vfpv3` | |
| 10.2 | 经软件源安装 | 同 3.1 | 同 3.1，软件源路径含 `arm_cortex-a9_vfpv3-d16`；设备在线 | |
| 10.3 | 二进制能运行 | `ovp-agent version; ovp-agent diagnose \| head -n 20` | 没有 `Illegal instruction`；`build: full` | |
| 10.4 | 体积与内存 | `p3-openwrt-agent.md` 第 0.4 节「闪存占用」与第 6 节常驻内存两行，在这台设备上各做一次 | 记下数字；VmRSS ≤ 约 15 MB | |
| 10.5 | LuCI 页面 | 同第 4 节 4.1.2、4.2.1 | 页面与保存可用 | |
| 10.6 | 没有 FPU 的设备被拒绝 | 有 `bcm53xx` 设备时运行 `install.sh` | 软件源中没有该架构，`install.sh` 也拒绝安装纯二进制（`/proc/cpuinfo` 里没有 vfp 特性）；见 `p3-openwrt-agent.md` 第 9 节 | |
| 10.7 | 不在表中的 ARMv7 架构 | 有 `arm_cortex-a15_neon-vfpv4` 之类设备时运行 `install.sh` | 回退到纯二进制，且只在 `/proc/cpuinfo` 含 `vfpv3` 或 `vfpv4` 时 | |

## 11. 之前报告中标为「未实测」的主张

这些都在安装页或研究记录里以「未测」「软化」的方式写了，需要用设备证实后才能改成肯定的说法。

| # | 主张 | 来源 | 操作 | 期望 | 结果 |
|---|---|---|---|---|---|
| 11.1 | OpenWrt 23.05 可以用 24.10 的包 | 研究记录第 9 节、安装页「Supported versions」 | 23.05 设备上运行 3.1 | 安装成功，依赖（`rpcd-mod-ucode` 等）可解析；LuCI 页面可用。不行时记下缺的依赖 | |
| 11.2 | ImmortalWrt 与 24.10 / 25.12 同目录 | 同上 | ImmortalWrt（24.10 系 opkg 或 25.12 系 apk 各一台，有则做）上运行 3.1 | 同 3.1 | |
| 11.3 | apk 能读取 `repositories.d/*.list`，并且用自己的密钥签名的 `packages.adb` 能通过校验 | 研究记录第 9 节（第一半已在容器里实测，第二半「未实测」） | 3.1 的 B 列已覆盖 | `apk update` 不报签名错误，`apk policy omniviewplus-agent` 显示来自该软件源 | |
| 11.4 | 安装页中「典型设备」一列 | Task 13 报告 | 对照设备 A、B、D 的实际型号与架构 | 表中的对应关系正确；不正确的改正 | |
| 11.5 | 单包文件的校验流程 | 安装页「Single package files」 | 在电脑上按页面的代码块验证真实发布的 `SHA256SUMS`，再把一个单包文件复制到路由器安装 | `pkeyutl` 输出 `Signature Verified Successfully`，`verified:` 行出现；opkg 或 apk 装上；apk 的 `--allow-untrusted` 流程可用 | |
| 11.6 | 站点 `/openwrt/` 在中国大陆网络下的速度 | 安装页「Known limitations」 | 在大陆网络的路由器上 `time uclient-fetch -qO /dev/null https://tsix2019.github.io/omniviewplus/openwrt/24.10/<架构>/Packages.gz` | 记下耗时与是否成功；失败时说明用 `--feed-url` 或单包文件是否可行 | |
| 11.7 | 多行机密在 Actions 日志中的打码 | 研究记录第 9 节「未实测」 | 见 2.3.2 | 日志中没有密钥内容 | |

## 12. 完成之后要改的文档

全部通过后，按下面改，不要在测试之前改：

1. `site/guide/install-openwrt.md` 与 `site/zh/guide/install-openwrt.md`：把「验证状态」一节首行改为 `**Verified on <型号> with OpenWrt <版本>.**` / `**已在 <型号>（OpenWrt <版本>）实测。**`，写明哪些设备、哪些版本、哪些行没做；删除或改写之后「没有人在真实路由器上……」的说明。只实测了一部分时，只写已实测的部分。
2. 第 11 节中被推翻的主张（23.05、`apk upgrade <包名>`、attended sysupgrade）：改正页面上的文字。
3. `site/reference/agent-config.md` 与中文页里 `router` 一行的「尚未在真实路由器上验证」：由 `p3-openwrt-agent.md` 的结果决定，不在本清单范围内。
4. 发现的问题在 `docs/verification/v0.5.0-release-notes.md` 的「发布前必须补上的」中登记，修好之前不要发布 v0.5.0。
5. README.md 与 README.zh-CN.md「Tested platforms / 已测试的平台」中对应平台的「尚未测试」说法，`site/index.md` 与 `site/zh/index.md` 首页「支持的平台」说明（`platforms.note`）中的「未验证」，`SECURITY.md` 中「has not been verified」一类的说法，以及 `docs/ROADMAP.md` 第 3 期的「待真机验证」：按实测结果改写，中英文同步；只实测了一部分时只改那一部分。

## 已在容器中完成的检查

这些检查不需要真机，已在开发机的 Docker 中完成，供对照（细节见各任务报告）：

| 项 | 做法 | 结果 |
|---|---|---|
| `install.sh` 的 OpenWrt 逻辑（固定值、软件源添加与清理、接管、卸载、`--purge`、干跑、签名检查被关闭时的拒绝、`@` 的拒绝） | `hub/installer` 的 Go 测试，在 dash、bash、busybox ash 三种 shell 下，带假的 `opkg`、`apk`、`uci`、`uclient-fetch` | 通过 |
| 在官方 `openwrt/rootfs` 容器（24.10.8、25.12.6，x86_64，procd 为 1 号进程）里运行 `install.sh`，连真实的服务端 | `packaging/openwrt/tests/rootfs-test.sh` | 通过：安装、设备上线、`ubus call luci.omniviewplus status`、卸载与 `--purge` 后没有残留；本机用 Docker Desktop，GitHub 上的路径（宿主网关）见 2.2 |
| LuCI 页面的纯逻辑与文件结构 | `node --test 'packaging/openwrt/luci-app-omniviewplus/tests/*.test.mjs'`，期望 `ℹ fail 0`；ESLint 10.16.0；`ucode -c` | 通过 |
| rpcd 的 ucode 对象 | `luci-app-omniviewplus/tests/rpcd/run.sh`，在 rootfs 容器里 | 通过 |
| 软件源的签名与组装 | `packaging/openwrt/scripts/test.sh`、`verify-feed.sh`（`usign -V`、`apk verify`，固定摘要的 SDK 镜像） | 通过 |
| 软件源在站点中的位置 | `scripts/test-site-add-openwrt-feed.sh` | 通过 |
| iStore 材料 | `packaging/istore/check.sh` | 通过 |
| 工作流语法 | `actionlint` | 通过 |
| shellcheck | `koalaman/shellcheck`（脚本与测试脚本） | 无发现 |
| 站点检查 | `pnpm --dir site run check` | 通过 |

**没有做过的事：** 非 x86_64 架构的包没有在任何设备或模拟器上运行；LuCI 页面没有在真实浏览器里对真实 LuCI 点过（节点测试只测逻辑，rootfs 容器里没有 LuCI 前端）；GitHub Actions 上的任何一次运行；用真实密钥签名的索引；真实路由器上的 `opkg`、`apk`、`procd` 行为。
