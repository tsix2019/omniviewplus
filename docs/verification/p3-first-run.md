# 第 3 期：NAS、Helm 与包管理器在 GitHub 上的第一次真实运行

第 3 期计划 3（NAS）与计划 4（Proxmox VE、Helm、包管理器）的工作流只做过语法检查（`actionlint`）和在容器里用替身 `gh`、`git`、`helm`、fnpack 运行的脚本测试，没有一个作业在 GitHub 上运行过。本清单列出只有 GitHub 能验证的项，来自 p3-03 Task 9 与 p3-04 Task 7 的报告和复审（「Verifiable only on the first real run」「First-run-only items」），以及 c43edaf 之后的工作流。真机上的检查在 [`p3-nas.md`](p3-nas.md) 与 [`p3-platforms.md`](p3-platforms.md)。

OpenWrt 的部分（`openwrt.yml` 的 PR 运行、发布草稿阶段、`/openwrt/` 的站点部署、草稿阶段的 `SHA256SUMS` 行数）在 [`p3-luci-feed.md`](p3-luci-feed.md) 第 1、2 节，本清单不重复；同一次 v0.5.0 发布要两份清单一起看。

编写时的代码：c43edaf（`phase-3`）
编写日期：2026-12-13

> **本清单中没有任何一项在 GitHub 上运行过。** 由用户（维护者）在第一次 PR 运行与第一次正式发布时逐项填写（用户决定，2026-12-13）：「结果」列写运行链接或日志中的关键行，或「通过」「不通过」「未验证」；不做的行写「未验证」和原因，不要留空。在日志里搜索令牌时只搜前几个字符，不要把令牌本身贴进本文件。

**做的顺序。** 第 1 节是发布之前维护者要做的一次性准备；第 2 节在一个改动了 `packaging/` 的 PR 上做，不需要任何机密，可以现在就做；第 3、4 节在 v0.5.0 发布时做；第 5 节是发布之后的手动提交。

## 1. 维护者：发布之前的一次性准备

| # | 步骤 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 1.1 | fnpack 的校验和 | 按 `docs/maintainers/nas-packages.md`「fnpack checksum」：从可信的网络下载 `https://static2.fnnas.com/fnpack/fnpack-1.3.4-linux-amd64`（版本见 `nas.yml` 的 `FNPACK_VERSION`），把它的 SHA-256（64 位小写十六进制，一行）写进 `packaging/fnos/fnpack.sha256` 并提交 | 文件不再是全零。不做这一步也能发布：发布中没有 `.fpk`，`nas.yml` 打印 fnOS 的 `::warning::` | |
| 1.2 | TrueNAS 渲染依赖的锁文件 | 按 `nas-packages.md`「TrueNAS render dependencies」：在 `TRUENAS_APPS_REF`（`nas.yml`）处检出 `https://github.com/truenas/apps`，`sh packaging/truenas/lock-ci-requirements.sh <检出目录>`（需要 Docker 和网络），审阅 `packaging/truenas/ci-requirements.txt` 后提交 | 每个包都带 `--hash=sha256:`。不做时 PR 上的 `truenas` 作业跳过渲染并打印 `::warning::`（`ready=false`），目录应用一直没有被渲染过 | |
| 1.3 | 附属仓库 | 按 `docs/maintainers/package-managers.md`「One-time setup」第 1 步建公开仓库 `tsix2019/omniviewplus-packages`，勾选「Add a README file」；unRAID 提交还要求根目录有 Apache-2.0 的 `LICENSE`（`packaging/unraid/SUBMITTING.md`） | 仓库公开，有默认分支和 `LICENSE`；默认分支**没有**要求 PR 的分支保护（否则 `packages` 作业的推送会被拒绝） | |
| 1.4 | 令牌 | 第 2 步：细粒度令牌，只对该仓库有 Contents: Read and write，设到期日并记进日历 | 令牌只有这一个仓库、这一项权限 | |
| 1.5 | GitHub Environment `release` | 五个机密的清单与一次性迁移见 [`docs/maintainers/release-secrets.md`](../maintainers/release-secrets.md)。第 3 步：仓库 Settings → Environments → New environment，名称 `release`；「Deployment branches and tags」选「Selected branches and tags」，只加一条 Tag 规则 `v*`，不加分支规则。不要设必需的审批人：OpenWrt 的 16 个构建作业都在这个 Environment 中，每个作业都要批一次 | Environment 存在，规则只有 `v*` 标签。决定 P3-ab：用到签名私钥或令牌的 `release.yml` 作业都声明 `environment: release`（`release`、`openwrt-prepare`、`openwrt-build`、`publish`，以及 `packages` 与 `chart`）。建议再加一条标签规则集，限制谁能创建 `v*` 标签：能推这种标签的人就能让这些作业读到机密 | |
| 1.6 | 把机密存进 Environment | 按 [`docs/maintainers/release-secrets.md`](../maintainers/release-secrets.md) 的一次性迁移。第 4 步：`gh secret set OVP_PKG_REPO_TOKEN --env release --repo tsix2019/omniviewplus`；发布签名私钥 `OVP_RELEASE_SIGNING_KEY`（第 1.8 行）与两个 OpenWrt 软件源私钥（`p3-luci-feed.md` 第 1.4 行）同样用 `--env release` 存入（决定 P3-ab）。旧的仓库级同名机密用 `gh secret delete <名称> --repo tsix2019/omniviewplus` 删除；`gh secret list --env release --repo tsix2019/omniviewplus` 与 `gh secret list --repo tsix2019/omniviewplus` | 这四个机密只在 `release` Environment 中，仓库级列表里没有它们 | |
| 1.7 | 不可变发布（release immutability） | 仓库 Settings → General → Releases，看是否开启了不可变发布 | **未开启。** `nas` 作业在发布之后才附加 NAS 文件（决定 P3-h）；开启后发布即锁定，附加会失败，要先改为在草稿阶段附加（p3-03 Task 9 报告中的 E2(b)）再发布 | |
| 1.8 | 发布公钥 | `v0.4-carryovers.md` 开头的说明：用真实的发布公钥替换全零占位值（`internal/ghrelease/pubkey.go`、`deploy/install-hub.sh`、`packaging/proxmox/omniviewplus-lxc.sh` 中的 `# BEGIN/END OVP RELEASE KEY`，三处一起改）；私钥存为 `release` Environment 的机密 `OVP_RELEASE_SIGNING_KEY`（第 1.6 行） | `go test ./packaging/proxmox/ -run TestReleaseKeyMatchesPubkeyGo` 为 `ok`。不做时 `nas` 作业的 `relsign verify` 失败、Proxmox 脚本拒绝安装 | |
| 1.9 | 镜像公开 | 在没有登录 ghcr.io 的机器上 `docker pull ghcr.io/tsix2019/omniviewplus-hub:latest`、`…-agent:latest` | 能拉取（CasaOS 商店构建、unRAID、TrueNAS 都依赖公开镜像） | |

## 2. 第一次 PR 检查运行（不需要机密）

开一个改动 `packaging/` 下 NAS、Proxmox、Helm 文件的 PR（例如在 `packaging/nas/` 和 `packaging/helm/` 下各改一行注释），触发 `nas.yml` 的检查模式与 `ci.yml`。

### 2.1 `nas.yml`：check 与 packages 作业

| # | 检查 | 期望 | 结果 |
|---|---|---|---|
| 2.1.1 | `check` 作业 | `go test ./packaging/nas/... ./packaging/icons/...` 在 ubuntu 上（`CI=true`）通过，没有因缺工具而跳过的脚本测试；`xmllint` 与 runner 自带 Compose 插件的 `docker compose config` 都通过 | |
| 2.1.2 | QDK 镜像构建 | `packaging/qnap/Dockerfile.qdk` 构建成功：QDK deb 的 SHA-256 与其依赖都对；日志中 qbuild 在 `--network none` 下运行 | |
| 2.1.3 | qbuild 的参数与输出名 | qbuild 接受 `build.sh` 给的参数，输出的文件名就是 `build.sh` 找的那个，两个 `.qpkg` 都生成 | |
| 2.1.4 | `nas-packages` 构建物 | 3 个 `.spk`（`x86_64`、`aarch64`、`armv7`）与 2 个 `.qpkg`（`x86_64`、`arm_64`），文件名带 `0.0.0`；第 1.1 步之前日志中有 fnOS 的 `::warning::`，之后多出 2 个 `_unsigned.fpk` | |
| 2.1.5 | fnpack（第 1.1 步之后） | 下载地址存在，SHA-256 相符；fnpack 在没有网络、只读根目录、`HOME=/tmp`、任意 uid 下能运行；`build --nosign` 把一个 `.fpk` 写在 `build.sh` 找的位置 | |
| 2.1.6 | 多行的作业输出 | `packages` 作业的 `manifest`（每行 `<sha256>  <文件名>`）经 `needs.*.outputs` 传递后行数不变、末尾没有多出的空行（检查模式下只看日志里打印的清单） | |
| 2.1.7 | 可复现性：QDK 头部与 spk | 对同一提交把 `nas.yml` 运行两次（重新运行全部作业），下载两次的 `nas-packages`，比较每个文件的 `sha256sum` | `.spk` 两次相同（已在本机验证过）。记下 `.qpkg` 是否相同：不同说明 QDK 的头部记录了构建时间，或 qbuild 没有遵守 `TAR_OPTIONS`（p3-03 Task 3–5 报告） | |
| 2.1.8 | 构建物不可信 | 无需操作 | 检查模式下 `truenas` 作业能改写 PR 的 `nas-packages` 构建物；在 `p3-nas.md` 中用它测试时只在测试机上用（`nas-packages.md` 已写明） | |

### 2.2 `nas.yml`：truenas 作业（第 1.2 步之后）

| # | 检查 | 期望 | 结果 |
|---|---|---|---|
| 2.2.1 | 只装带哈希的轮子 | `pip install --require-hashes --no-deps --only-binary :all: -r packaging/truenas/ci-requirements.txt` 成功（每个包都有 wheel） | |
| 2.2.2 | 可编辑安装 | `pip install --no-deps --no-build-isolation --no-index -e ./_truenas-apps` 成功 | |
| 2.2.3 | 渲染 | `ci.py --render-only=true` 渲染两个应用的每个测试值文件（采集端两个），`port_validation.py` 通过；日志末尾为 `render.sh: both apps rendered`。目录库报未声明的风险或值错误时，在 `packaging/truenas/` 改正（连同测试），不要只改 fork | |
| 2.2.4 | 网络 | 记下 `ci.py` 渲染时是否拉取了镜像（渲染步骤保留了网络，报告中记为限制） | |

### 2.3 `ci.yml`：packaging 与 snapshot 作业（计划 4）

| # | 检查 | 期望 | 结果 |
|---|---|---|---|
| 2.3.1 | 工具 | `azure/setup-helm`（按提交固定）以 `checksum-policy: required` 装上 Helm v4.3.3，日志中断言的版本为 `v4.3.3`；shellcheck v0.12.0 的压缩包 SHA-256 与工作流中固定的值相符；`go install` 的 kubeconform v0.8.0 能下载模块和 schema | |
| 2.3.2 | 测试 | `bash packaging/proxmox/test.sh` 输出 `proxmox-test: OK`；`bash packaging/helm/test.sh` 输出 `helm-test: OK`；`OVP_TEST_HELM=1 OVP_TEST_OPENSSL=ed25519 go test ./packaging/helm/... ./packaging/proxmox/...` 都是 `ok`，没有跳过 | |
| 2.3.3 | 打包 chart | `--version 0.0.0-ci --app-version 0.0.0-ci` 打包成功，包里没有 `ci/` | |
| 2.3.4 | GoReleaser 快照 | goreleaser-action（按提交固定的 v7.3.0）安装的是精确的 v2.20.6；「Check the package manager manifests」通过，`dist/homebrew` 与 `dist/scoop` 恰好 2 个文件 | |
| 2.3.5 | fork 的 PR | 从 fork 开的 PR 上 `ci.yml` 与 `nas.yml` 都能运行，并且都碰不到任何机密（工作流里没有 `secrets.*`，Environment 也不会给 PR 运行） | |

### 2.4 `site.yml`（合并到 `main` 之后的部署运行）

| # | 检查 | 期望 | 结果 |
|---|---|---|---|
| 2.4.1 | 还没有商店时 | runner 上的 `gh release list --exclude-drafts --exclude-pre-releases` 可用；找不到带 `casaos-store.tar.gz` 的发布时打印 `::warning::`，站点照常部署，没有 `/casaos/` | |

## 3. 第一次正式发布：`nas` 作业与 CasaOS 商店

打 `v0.5.0` 标签之后，`release.yml` 自己完成草稿阶段并发布（不要在网页上点发布，见 `p3-luci-feed.md` 第 2.3 节），然后 `nas` 作业调用 `nas.yml`（发布模式）。发布之后的某一步失败时，用「Re-run failed jobs」重新运行：发布已经完成时 `publish` 跳过发布步骤，后面的作业照常运行。

| # | 检查 | 期望 | 结果 |
|---|---|---|---|
| 3.1 | `nas` 作业在 OpenWrt 作业被跳过时也运行 | 若这次发布跳过了 OpenWrt 包（固定值仍为全零），`nas` 作业仍在 `publish` 之后运行（`!cancelled()` 的推理成立）；没有跳过时也照常运行 | |
| 3.2 | 被调用工作流的语义 | `nas.yml` 中 `github.ref` 为 `refs/tags/v0.5.0`，`GITHUB_SHA` 为标签的提交；作业权限不超过调用方作业的 `contents: write`、`actions: write`；并发组 `nas-refs/tags/v0.5.0` 与 `release.yml` 的并发组没有互相等待 | |
| 3.3 | 发布物的校验 | `gh release download`（`contents: read`）下载到 `SHA256SUMS`、`.sig` 和 3 个 linux 采集端压缩包；`relsign verify` 通过（要求第 1.8 步已做）；每个压缩包恰好匹配一行签名清单 | |
| 3.4 | 发布模式的 packages | 用发布物里的程序构建 spk 与 qpkg（以及第 1.1 步之后的 fpk）；`SOURCE_DATE_EPOCH` 为标签提交的时间 | |
| 3.5 | 商店构建 Action | `IceWhaleTech/build-appstore-action`（`c9bb47f…`）接受 `source`、`output`、`base-url` 三个输入；它对 ghcr 上镜像与架构（`amd64`、`arm64`）的检查通过；不需要令牌（作业只有 `contents: read`、没有机密）；输出里有 `store.json`、`index.json` 与 `apps/…` | |
| 3.6 | `storecheck` 接受真实的构建输出 | `store-check` 作业通过。它很严格，以下任一情况都会拒绝：构建器不保留 `Apps/<应用>/` 的目录结构（文件按路径与源文件绑定）；重新编码了图标（PNG 必须与源文件逐字节相同）；输出了 SVG、JPG 或其他文件类型；`index.json` 用了 `hostname`、`scheme`、`index`、`port_map`、`*-cmd` 这类平铺的键或与 Compose 同名的键而值与源文件不同；内嵌的 Compose 中数字与字符串的类型和源文件不同；保留并改动了服务级 `x-casaos`；`image` 以外的键里出现镜像。被拒绝时商店不附加（NAS 包照常附加），站点不提供 `/casaos/`。看清真实输出后再放宽 `packaging/casaos/storecheck` 中对应的规则（带测试），不要关掉检查 | |
| 3.7 | `packages` 失败时 `store-check` 仍运行 | 只在 `packages` 作业真的失败时才能观察到（例如 QDK 构建失败）：`store-check` 仍运行，商店仍可单独附加。没有遇到时写「未验证：没有发生」 | |
| 3.8 | `upload` 作业的 GitHub API 调用 | `gh api repos/…/git/ref/tags/v0.5.0` 的 `.object.type`、`.sha` 与预期一致（release-please 打的标签，轻量或附注都要能跟到提交）；`gh release view --json tagName,isDraft,isPrerelease` 的形式与脚本一致；多行的 `manifest` 输出通过白名单检查 | |
| 3.9 | 附加到已发布的发布 | 发布页上出现 3 个 `.spk`、2 个 `.qpkg`、（第 1.1 步之后）2 个 `_unsigned.fpk` 和 `casaos-store.tar.gz`；第一次运行没有用 `--clobber`；`SHA256SUMS` 与 `.sig` 没有被改动（行数仍是草稿阶段的数字）。附加失败、报发布不可修改时，回到第 1.7 行 | |
| 3.10 | 触发站点部署 | `site` 作业用 `GITHUB_TOKEN` 执行 `gh workflow run site.yml` 后确实出现一次站点运行（依赖 GitHub 对 `workflow_dispatch` 的例外） | |
| 3.11 | 站点提供商店 | 站点运行中 `git archive refs/tags/v0.5.0` 在 Pages 的检出里可用，`storecheck` 再次通过；`curl -fsSI https://tsix2019.github.io/omniviewplus/casaos/store.json` 为 200 | |
| 3.12 | 重新运行失败的 `nas` 作业 | 有失败的作业时「Re-run failed jobs」：被调用工作流中 `GITHUB_RUN_ATTEMPT` 大于 1，已存在的文件用 `--clobber` 替换。没有失败时写「未验证：没有发生」 | |
| 3.13 | 手动重新打包 | 在 Actions 中对 `nas.yml` 选 `workflow_dispatch`，「Use workflow from」选标签 `v0.5.0`、输入同一标签：重新构建并替换文件。再从 `main` 分支发起一次：`mode` 作业报错退出，什么都不附加 | |
| 3.14 | 预发布版本（有预发布时） | 对 `v0.5.1-rc.1` 一类的标签：`nas`、`packages`、`chart` 三个作业都跳过，发布中没有 NAS 文件、附属仓库与 ghcr 没有变化 | |

## 4. 第一次正式发布：包管理器清单与 Helm chart

| # | 检查 | 期望 | 结果 |
|---|---|---|---|
| 4.1 | `release` 作业的清单检查 | 「Check the package manager manifests」在签名校验之后通过；作业输出 `manifests` 的两行（cask 与 Scoop 清单）通过 `packages` 作业的白名单（heredoc 输出没有多出空行）；作业摘要中有 WinGet 清单三个文件的哈希 | |
| 4.2 | 重新运行 `release` 作业 | 有需要重新运行时：构建物以 `overwrite: true` 覆盖，下游仍按哈希检查通过。没有发生时写「未验证」 | |
| 4.3 | `packages` 作业：推送到附属仓库 | 在 `release` Environment 中运行（运行页显示该 Environment 的部署）；匿名克隆附属仓库成功；推送用细粒度令牌（用户名 `x-access-token`）成功；附属仓库多出一个提交，只改了 `Casks/ovp-agent.rb` 和 `ovp-agent.json`，`unraid/`、`templates/`、`ca_profile.xml` 不变；日志中搜索令牌前几个字符没有结果 | |
| 4.4 | WinGet 清单与提交 | 按 `package-managers.md`「Submitting to WinGet」：下载 `winget-manifests` 构建物，用 `sha256sum --check --strict` 对照作业摘要中的哈希；在 Windows 上 `winget validate` 并本地安装（`p3-platforms.md` 第 4.5 节）；fork `microsoft/winget-pkgs` 开 PR，第一次要签微软的贡献者许可协议；他们的校验流水线通过（`UpgradeBehavior: uninstallPrevious`、压缩包里多出的 `LICENSE` 与 `NOTICE` 能被接受） | |
| 4.5 | `chart` 作业：推送到 ghcr | 在 `release` Environment 中运行；Helm 二进制与固定的 `HELM_SHA256` 相符；`helm push … oci://ghcr.io/tsix2019/charts` 用 `GITHUB_TOKEN` 推送嵌套的包名 `charts/omniviewplus` 成功；`helm show chart` 的 `appVersion` 为 `0.5.0` | |
| 4.6 | 让 chart 公开 | 第一次推送后包多半是私有的，作业打印 `::warning::The chart cannot be pulled anonymously…`。按 `docs/maintainers/helm-chart.md`「After the first release (once)」：tsix2019 的 Packages → `charts/omniviewplus` → Package settings → Change visibility → Public；「Manage Actions access」中 `tsix2019/omniviewplus` 为 Write。之后在没有登录的机器上 `helm show chart oci://ghcr.io/tsix2019/charts/omniviewplus --version 0.5.0` 成功 | |
| 4.7 | 同名包已存在时 | 只在推送报权限错误时：说明之前已有一个没有链接到本仓库的同名包，按 4.6 在「Manage Actions access」中给仓库 Write 后重新运行 `chart` 作业 | |
| 4.8 | 重新运行是安全的 | 重新运行 `packages` 与 `chart`：附属仓库里版本相同时不推送（「equal is done」）；ghcr 上已有该版本时不替换，只核对 `appVersion` | |
| 4.9 | 没有令牌时（可选，在测试仓库里） | `OVP_PKG_REPO_TOKEN` 不存在时 `packages` 只打印 `::notice::` 并成功；令牌存在但附属仓库不存在时作业失败 | |

## 5. 发布之后的手动提交（维护者）

这些不是自动化的一部分，记在这里便于跟踪；每一项都有自己的清单。

| # | 提交 | 清单 | 前提 | 结果 |
|---|---|---|---|---|
| 5.1 | unRAID Community Applications | `packaging/unraid/SUBMITTING.md`：模板与 `ca_profile.xml` 复制进附属仓库（模板放 `templates/`，以后每次模板变化都要再复制），在 ca.unraid.net/submit 提交 | 第 1.3、1.9 行；`p3-nas.md` 第 5 节在真机上通过 | |
| 5.2 | TrueNAS 社区目录 | `packaging/truenas/SUBMITTING.md`：fork `truenas/apps`，按摘要固定镜像，渲染与 `ci.py` 部署测试，开 PR | 第 2.2 节通过 | |
| 5.3 | community-scripts（Proxmox VE） | `packaging/proxmox/SUBMITTING.md`：先做 D1 比较，再向 `community-scripts/DevScripts` 开 PR | `p3-platforms.md` 第 1.8、1.9 节；满足他们的收录条件 | |
| 5.4 | WinGet | 第 4.4 行 | 每个想进 WinGet 的版本都要提交一次 | |
| 5.5 | iStore | `packaging/istore/SUBMITTING.md`：向 `linkease/openwrt-app-meta` 提交元数据、向 `linkease/istore-repo` 提交预构建的包，两个 PR 都手动开 | 发布中有 `openwrt-feed.tar.gz`，软件源已在站点上线（`p3-luci-feed.md` 第 2.3、2.4 节）；最好先做完 `p3-luci-feed.md` 第 9 节（iStoreOS） | |

## 6. 完成之后要改的文档

1. 本清单推翻的假设（例如 `storecheck` 必须放宽的规则、qbuild 的参数、fnpack 的用法）：在对应的工作流、脚本和 `docs/maintainers/nas-packages.md`、`package-managers.md`、`helm-chart.md` 中改正，并删去这些文件里「Not verified until the first real run」一类的说明中已经验证过的项。
2. 发现的问题在 `docs/verification/v0.5.0-release-notes.md` 的「发布前必须补上的」中登记；第 1 节没做完之前不要打 v0.5.0 标签。
