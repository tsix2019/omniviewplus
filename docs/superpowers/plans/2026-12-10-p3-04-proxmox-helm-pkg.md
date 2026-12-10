# Proxmox、Helm、包管理器与各平台文档（第 3 期计划 4/4）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 交付 Proxmox VE 的服务端 LXC 脚本、Kubernetes 的 Helm chart（服务端 StatefulSet + 采集端 DaemonSet，发布为 OCI 制品）、由 GoReleaser 生成的 Homebrew / Scoop / WinGet 包，以及官网上这三类平台的中英文安装页和汇总全部第 3 期平台的「安装总览」页。

**Architecture:** 三类封装都只做「放置二进制或镜像、把平台配置转成 `OVP_*` 环境变量、注册服务」三件事，不含业务逻辑。Proxmox 脚本按 community-scripts 当前模板编写，放在本仓库 `packaging/proxmox/` 下即可直接运行，同一份文件改一行后可提交到社区开发仓库。Helm chart 复用第 1 期的两个镜像，不新增镜像。包管理器没有地方给二进制设置环境变量，所以在 `internal/installtype` 中增加「按可执行文件路径和旁置标记文件识别包管理器」的兜底判定，环境变量仍然优先。

**Tech Stack:** Bash（community-scripts `core` 引擎）、shellcheck、jq；Helm 4（chart `apiVersion: v2`）、kubeconform v0.8.0；GoReleaser v2（`homebrew_casks`、`scoops`、`winget`）；Go 1.26；VitePress 1.6.4；GitHub Actions（`azure/setup-helm@v5`、`actions/upload-artifact@v7`，其余沿用第 1 期已用的版本）。

## Global Constraints

以下各项取自[第 3 期规格](../specs/2026-12-10-phase-3-packaging-spec.md)第 1、5、6、7、8 节和[第 1 期规格](../specs/2026-12-10-phase-1-core-spec.md)第 2、7、13、15 节，每个任务都默认受其约束。

- GitHub 仓库 `tsix2019/omniviewplus`；Go 模块 `github.com/tsix2019/omniviewplus`（仓库根目录单一模块）；Go 1.26；`CGO_ENABLED=0`。
- 不新增 Go 依赖（第 1 期规格第 2 节的白名单不变）。
- 联系邮箱 `tsix2019@gmail.com`。Go 代码中只在 `proto/meta/meta.go` 定义一次；官网页面里出现的真实邮箱只能是它（`site/scripts/check-docs.mjs` 会检查）。
- 默认端口 4399；环境变量前缀 `OVP_`；二进制名 `ovp-hub`、`ovp-agent`。
- 镜像 `ghcr.io/tsix2019/omniviewplus-hub`（用户 10001、卷 `/data`、健康检查 `/healthz`）、`ghcr.io/tsix2019/omniviewplus-agent`；两者内置 `OVP_INSTALL_TYPE=docker`。
- 「所有封装只做三件事：放置二进制或镜像、把平台配置转成 `OVP_*` 环境变量、注册服务。任何业务逻辑都不放在封装里。」
- 「所有平台包设置 `OVP_INSTALL_TYPE=package`（Docker 类为 `docker`），不自升级，只提示新版本。」
- chart 发布地址：`ghcr.io/tsix2019/charts/omniviewplus`（OCI）。
- 附属仓库：`tsix2019/omniviewplus-packages`（Homebrew cask、Scoop 清单与 unRAID 模板共用），由维护者预先创建。
- 官网每个平台页的固定结构：适用版本、安装步骤、配置、升级、卸载、该平台已知限制、**验证状态**（「已在 <型号/版本> 实测」或「未验证」）。
- **不得编造验证结论。** 本计划写出的每个平台页的验证状态一律是「未验证」；只有任务 11 里有人在真实环境走通并记录了版本之后才能改。
- 提交规范：约定式提交，提交信息用英文。代码标识符、注释、日志用英文；文档中英双语，每个页面两种语言都要有。
- 计划正文用简体中文；每个文件的内容用该文件应有的语言。
- 文档中的示例域名统一用 `mon.example.com`。
- 默认分支为 `main`。
- 执行环境：命令均在仓库根目录用 bash 执行（Windows 用 Git Bash）。任务 1、2、3、7 的测试脚本需要 Linux 或 macOS（`shellcheck`、`jq`、`helm`、`kubeconform`），Windows 开发机上交给 CI 运行。

## 已查证的外部事实（2026-12-10）

写计划时对照了下列一手来源。标「未确认」的条目在对应任务的第一步里有确认动作。

**community-scripts（Proxmox VE Helper-Scripts）**

来源：<https://github.com/community-scripts/DevScripts/blob/main/AGENTS.md>、<https://github.com/community-scripts/DevScripts/blob/main/docs/guides/source-origin.md>、<https://github.com/community-scripts/DevScripts/blob/main/docs/guides/pr-script-testing.md>、<https://github.com/community-scripts/DevScripts/blob/main/.github/pull_request_template.md>、<https://github.com/community-scripts/ProxmoxVE/blob/main/.github/pull_request_template.md>、<https://github.com/community-scripts/core/blob/main/core/core.func>、<https://github.com/community-scripts/core/blob/main/lib/forge.func>，以及现有脚本 <https://github.com/community-scripts/DevScripts/blob/main/ct/bark-server.sh>。

- 开发仓库原名 `community-scripts/ProxmoxVED`，现已更名为 **`community-scripts/DevScripts`**（旧地址由 GitHub 重定向）。新脚本必须先提交到 DevScripts；`ProxmoxVE` 的 PR 模板写明「New scripts must be submitted to DevScripts for testing」。
- 一个应用是三个文件：`ct/<app>.sh`（在 PVE 宿主机上运行，建容器）、`install/<app>-install.sh`（由宿主机读入后送进容器执行）、`json/<app>.json`（网站元数据）。安装脚本的文件名不是约定而是推导出来的：引擎把 `APP` 转小写、去空格得到 `NSAPP`，再拼 `-install`。所以 `APP="OmniViewPlus"` 对应 `ct/omniviewplus.sh` 与 `install/omniviewplus-install.sh`，与规格第 5 节的路径一致。
- 引擎在独立仓库 `community-scripts/core`。`ct` 脚本的第 2–4 行是固定的引导块；第 2 行 `_CS_DEFAULT_URL` 指明「脚本根目录」的原始文件地址。用 `bash -c "$(curl …)"` 运行时，引擎从 `_CS_DEFAULT_URL/install/<app>-install.sh` 取安装脚本。因此把这一行指向本仓库的 `packaging/proxmox`，脚本就能不经社区仓库直接运行；提交到社区时把它改回 DevScripts 的地址。
- 硬性规则（违反即被拒）：不使用 Docker；只定义 `update_script()` 一个函数；容器内以 root 运行，不创建专用用户；用 `apt` 不用 `apt-get`；下载与版本检查只用 `fetch_and_deploy_gh_release`、`check_for_gh_release`；这两个函数自带进度消息，不得再包 `msg_info`/`msg_ok`；除文件头外不写注释；文件用 heredoc 写；新建服务不需要 `systemctl daemon-reload`；安装脚本以 `motd_ssh`、`customize`、`cleanup_lxc` 三行结尾；面向用户的消息写出应用名，不用 `$APP` 占位。
- `fetch_and_deploy_gh_release "<名字>" "<owner/repo>" "prebuild" "latest" "<目标目录>" "<文件名或通配>"`：下载发布里的压缩包并解到目标目录；压缩包顶层只有一个目录时去掉这层，否则原样复制。部署的版本号记在 `~/.<名字>`。`CLEAN_INSTALL=1` 会先清空目标目录，`CLEAN_INSTALL_KEEP="a b"` 列出要保留的相对路径。
- `arch_resolve` 不带参数时在 amd64 上输出 `amd64`、在 arm64 上输出 `arm64`，正好是本项目发布物的架构后缀。
- `var_arm64` 必须明确写 `yes` 或 `no`，并与 JSON 的 `architectures` 一致。
- 社区 CI 对每个 PR 在真实 PVE 和 Incus 上建容器，判定通过的条件包括：脚本打印 `Completed successfully`、容器内没有失败的 systemd 单元、脚本打印的 `http://${IP}:端口` 能访问、把版本文件改回去之后更新流程能跑通。
- **收录门槛**（DevScripts PR 模板的 Application Requirements）：应用至少发布 6 个月、仍在维护、GitHub 星标 1000 以上、发布官方 release 压缩包。OmniViewPlus 在首次发布后的一段时间内不满足前三项中的两项，所以**提交社区是后续动作，本仓库内可直接运行的脚本才是本计划的交付物**。
- 使用 AI 编写脚本的 PR 必须在描述中写明模型名称与推理强度。
- 容器内的 `update` 命令（`/usr/bin/update`）由引擎在安装时生成（`core.func` 的 `write_update_entrypoint`），其中写死了建容器时的脚本根地址（即本仓库的 `packaging/proxmox`）。执行时它先取 <https://github.com/community-scripts/core/blob/main/misc/update.sh>，后者向 `community-scripts.org/api/update-info?slug=<slug>` 查询该脚本的状态：只有明确标记为「已删除」才拒绝更新；目录里没有记录（`unknown`，本项目提交社区之前就是这种情况）或网站不可达时照常从脚本根地址取 `ct/<名字>.sh` 执行更新。所以未被社区收录的脚本也能用 `update` 升级，但每次升级会向 community-scripts.org 发一次查询——文档里要说明这一点。

**GoReleaser v2**（当前最新 v2.20）

来源：<https://goreleaser.com/customization/homebrew_casks/>、<https://goreleaser.com/customization/scoop/>、<https://goreleaser.com/customization/winget/>、<https://goreleaser.com/deprecations/>、<https://goreleaser.com/customization/templates/>，以及源码 <https://github.com/goreleaser/goreleaser/tree/main/internal/pipe>（`cask`、`scoop`、`winget`）。

- `brews`（Homebrew formula）自 v2.10 起弃用，v2.16 起正式标记，替代者是 **`homebrew_casks`**（v2.10 引入）。本计划只用 `homebrew_casks`。
- `homebrew_casks` 的现行键：`name`、`ids`、`binaries`（列表；单数的 `binary` 自 v2.12.6 弃用）、`homepage`、`description`、`caveats`、`skip_upload`（可用模板；`true`/`false`/`auto`）、`hooks.post.install_steps`（v2.19 引入；旧的 `hooks.post.install` 已弃用）、`repository.{owner,name,token}`、`directory`（默认 `Casks`）。只选取 `darwin`/`linux` × `amd64`/`arm64` 的压缩包；同一系统架构出现多个压缩包会报错，所以必须用 `ids` 限定。
- cask 应当签名；不签名时官方给出的做法是在安装后钩子里去掉隔离属性（下文的 `xattr` 写法逐字取自官方文档）。官方同时警告这绕过了 Gatekeeper，Apple 将来可能禁用。
- 没有配置 `zap` 时生成 `zap :not_required`，官方文档称这需要 Homebrew 7.0.11 或更高版本。
- `scoops`（复数；单数 `scoop` 已在 v2 移除）的现行键：`name`、`ids`、`homepage`、`description`、`license`、`skip_upload`、`post_install`、`repository`；`bucket` 已改名 `repository`，`folder` 已改名 `directory`（官方建议留空，清单放仓库根目录）。只接受 Windows 的 zip 压缩包，每个清单每种架构一个。`use` 选项仅专业版可用，不设置。
- `winget` 的现行键：`name`、`publisher`（必填）、`short_description`（必填）、`license`（必填）、`package_identifier`、`package_name`、`publisher_url`、`publisher_support_url`、`homepage`、`license_url`、`ids`、`release_notes_url`、`tags`、`skip_upload`、`repository`。只接受 Windows 的 zip 压缩包，生成 `InstallerType: zip` 的便携包清单。源码显示 `repository.name` 为空时整个步骤被跳过，所以即使 `skip_upload: true` 也要填。默认清单路径 `manifests/<首字母小写>/<标识符按点拆成目录>/<版本>`。弃用列表中没有 winget 相关条目。
- 模板函数 `isEnvSet "NAME"`（已设置且非空时为真）和 `envOrDefault "NAME" "默认值"` 可用。
- 三个发布器的清单都在构建阶段写入 `dist/`（`dist/homebrew/Casks/`、`dist/scoop/`、`dist/winget/`），提交到外部仓库发生在发布阶段。可用 `--skip=homebrew`、`--skip=scoop`、`--skip=winget` 跳过。**未确认：** `--snapshot` 下三者是否都照常生成清单（源码中三者的 `Skip` 只看 `--skip` 和是否配置，推断会生成）；任务 6 第一步确认。
- 从一个仓库的 Actions 向另一个仓库提交，不能用默认的 `GITHUB_TOKEN`，必须另备对目标仓库有内容写权限的令牌。

**Helm 与 kubeconform**

来源：<https://helm.sh/docs/topics/registries/>、<https://helm.sh/docs/helm/helm_registry_login/>、<https://github.com/yannh/kubeconform>、<https://github.com/Azure/setup-helm>。

- Helm 当前版本 4.3.3。`echo "$TOKEN" | helm registry login ghcr.io -u <用户> --password-stdin`；`helm push <chart>-<版本>.tgz oci://ghcr.io/tsix2019/charts` 推送后的引用是 `ghcr.io/tsix2019/charts/omniviewplus:<版本>`——仓库名取自 chart 名，标签取自 chart 版本，目标地址里不写 chart 名和标签。安装：`helm install <发布名> oci://ghcr.io/tsix2019/charts/omniviewplus --version <版本>`。
- kubeconform 最新 v0.8.0；`go install github.com/yannh/kubeconform/cmd/kubeconform@v0.8.0`；从标准输入读清单；本计划用到的参数：`-strict`、`-summary`、`-kubernetes-version 1.31.0`。它从 GitHub 下载 JSON Schema，运行时需要联网。
- `azure/setup-helm` 最新主版本 `v5`，默认安装最新稳定版 Helm。
- **未确认：** 写计划的环境里没有 `helm`、`kubeconform`、`shellcheck`、`goreleaser`，所以本计划中的 chart 模板、脚本和 GoReleaser 配置**没有被实际运行过**。各任务的测试步骤就是第一次运行；失败时按该步骤给出的处理办法修正。

**文档页用到的其他事实**（任务 8–10）

- community-scripts 的容器脚本接受 Proxmox VE 8.0–8.9 与 9.0–9.2（只比较主、次版本号），9.3 及以后提示「not yet supported」；arm64 上由脚本的 `var_arm64` 决定是否运行。来源：<https://community-scripts.org/docs/misc/platforms>。
- Pod 安全标准的 Baseline 级别禁止 `hostNetwork`、`hostPID` 和 `hostPath` 卷，所以采集端所在命名空间需要 `privileged` 级别（标签 `pod-security.kubernetes.io/enforce`）。来源：<https://kubernetes.io/docs/concepts/security/pod-security-standards/>。
- 删除 StatefulSet 不会删除它的卷。来源：<https://kubernetes.io/docs/concepts/workloads/controllers/statefulset/#limitations>。
- ingress-nginx 控制器已于 2026 年 3 月退役，不再发布安全修复；因此文档不给出它的注解示例。来源：<https://kubernetes.io/blog/2026/01/29/ingress-nginx-statement/>。
- GoReleaser 生成的 cask 在未配置 `zap` 时写 `zap :not_required`，需要 Homebrew 7.0.11 或更高（<https://goreleaser.com/customization/homebrew_casks/>）；生成的 cask 同时含 `on_macos` 与 `on_linux`，Linux 上安装 cask 依赖较新的 Homebrew（<https://github.com/goreleaser/goreleaser/discussions/5563>）。**未确认：** Linux 上能安装 cask 的最低 Homebrew 版本，文档因此只写「较新的 Homebrew」并给出改用安装脚本的退路。
- VitePress 构建遇到 Markdown 中的死链会失败，正文里的 `<…>` 会被当作 HTML 标签解析；侧边栏分组的 `collapsed` 选项见 <https://vitepress.dev/reference/default-theme-sidebar#collapsible-sidebar-groups>。

## 前置条件与跨计划约定

- **依赖第 1 期全部 8 份计划**已经执行（仓库里有 `.goreleaser.yaml`、`deploy/`、`internal/installtype`、`internal/updatecmd`、`agent/cmd/ovp-agent`、`site/`、`.github/workflows/{ci,release,site}.yml`）。任务 0 逐项确认。
- **与第 3 期计划 1–3 的关系**：本计划不依赖它们的代码。只有任务 10 的「安装总览」页要链接它们的文档页；它们尚未合入时按任务 10 给出的降级写法处理。
- **页面路径约定**（任务 10 的总览页按此链接；计划 1–3 若用了别的路径，以实际文件为准）：

  | 平台 | 英文页 | 归属 |
  |---|---|---|
  | 安装总览 | `site/guide/install-overview.md` | 本计划 |
  | OpenWrt / ImmortalWrt / iStoreOS | `site/guide/install-openwrt.md` | 计划 2 |
  | 群晖 | `site/guide/install-synology.md` | 计划 3 |
  | 威联通 | `site/guide/install-qnap.md` | 计划 3 |
  | 飞牛 fnOS | `site/guide/install-fnos.md` | 计划 3 |
  | unRAID | `site/guide/install-unraid.md` | 计划 3 |
  | CasaOS / ZimaOS | `site/guide/install-casaos.md` | 计划 3 |
  | TrueNAS SCALE | `site/guide/install-truenas.md` | 计划 3 |
  | Proxmox VE | `site/guide/install-proxmox.md` | 本计划 |
  | Kubernetes | `site/guide/install-kubernetes.md` | 本计划 |
  | 包管理器 | `site/guide/install-packages.md` | 本计划 |

  中文页在 `site/zh/` 下同路径。这沿用了第 1 期 `guide/install-docker.md`、`guide/install-script.md` 的命名。

## 文件结构

```
packaging/
  proxmox/
    ct/omniviewplus.sh                 在 PVE 宿主机上运行：建 Debian LXC，含 update_script
    install/omniviewplus-install.sh    在容器内运行：部署 /opt/ovp-hub、写 .env 和 systemd 单元
    json/omniviewplus.json             community-scripts 网站元数据
    test.sh                            静态检查：语法、shellcheck、社区规则、三个文件互相一致
    SUBMITTING.md                      向 DevScripts 提交的手动清单
  helm/
    omniviewplus/
      Chart.yaml                       chart 元信息（版本在打包时由标签注入）
      values.yaml                      全部可配置项，逐项带注释
      .helmignore
      templates/_helpers.tpl           名称、标签、采集端的服务端地址与 Secret 名
      templates/hub-statefulset.yaml   服务端：单副本、PVC、/healthz 探针、非 root
      templates/hub-service.yaml       服务端 Service
      templates/hub-ingress.yaml       可选 Ingress
      templates/agent-daemonset.yaml   采集端：hostNetwork、hostPID、只读挂载宿主根目录
      templates/agent-secret.yaml      注册令牌 Secret（未指定已有 Secret 时创建）
      templates/NOTES.txt              安装后的提示
      ci/agent-values.yaml             测试用：容忍度等列表类取值
    test.sh                            helm lint + helm template + kubeconform + 断言
internal/installtype/
  installtype.go                       （修改）Detect 增加包管理器兜底
  manager.go                           包管理器识别、标记文件、升级命令
  manager_test.go
internal/updatecmd/updatecmd.go        （修改）Options.UpgradeHint
agent/cmd/ovp-agent/
  update.go 或 runUpdate 所在文件      （修改）传入 UpgradeHint
  service_unix.go                      （修改）install 写标记、保留 Homebrew 链接
  service_windows.go                   （修改）install 写标记、uninstall 删标记
.goreleaser.yaml                       （修改）追加 homebrew_casks、scoops、winget
docs/maintainers/package-managers.md   维护者前置条件与 WinGet 手动提交
.github/workflows/ci.yml               （修改）追加 packaging 作业；snapshot 作业加一步
.github/workflows/release.yml          （修改）传令牌、上传 WinGet 清单、追加 chart 作业
site/
  guide/install-overview.md            安装总览与支持矩阵（及 zh/ 对应页）
  guide/install-proxmox.md             Proxmox VE（及 zh/）
  guide/install-kubernetes.md          Kubernetes（及 zh/）
  guide/install-packages.md            Homebrew、Scoop、WinGet（及 zh/）
  scripts/check-docs.mjs               （修改）必需页面加 4 个；平台页固定结构检查
  .vitepress/locales/en.ts、zh.ts      （修改）侧边栏加「Installation / 安装」分组
docs/research/2026-12-10-competitive-research.md   （修改）回写 Proxmox 与包管理器的查证结论
```

任务顺序与依赖：0 → 1；0 → 2 → 3；0 → 4 → 5 → 6；7 依赖 1、3、6；8 依赖 1、3、6（文档要与产物逐字一致）；9 依赖 8；10 依赖 9；11 最后。1、2、4 之间互不依赖，可并行。

---

### Task 0: 复核前提

本计划写于第 1 期代码写出之前，下表每一项都取自第 1 期的规格或计划。先逐项确认；不一致时以仓库里的实际代码为准，按「不一致时」一栏调整后续任务，并把差异记在 PR 描述里。

**Files:** 无（只读）。

**Interfaces:**
- Consumes: 第 1 期的全部产物。
- Produces: 一份「前提核对记录」（写进本计划执行分支的第一个 PR 的描述），后续任务据此决定是否需要改名。

- [ ] **Step 1: 发布物与 GoReleaser 配置**

Run:

```bash
grep -nE '^(version|project_name|builds|archives|checksum|signs|release|dockers_v2|homebrew_casks|scoops|winget|brews):' .goreleaser.yaml
grep -nE '^\s+- id: (agent|hub)$|name_template:|^\s+- (tar\.gz|zip)$' .goreleaser.yaml
```

Expected: 第一条输出里有 `version: 2`、`project_name: omniviewplus`、`builds:`、`archives:`、`checksum:`、`signs:`、`release:`、`dockers_v2:`，**没有** `homebrew_casks:`、`scoops:`、`winget:`、`brews:`。第二条输出里 `archives` 下有 `- id: agent` 和 `- id: hub`，采集端的 `name_template` 是 `ovp-agent_{{ .Version }}_{{ .Os }}_{{ .Arch }}{{ if .Arm }}v{{ .Arm }}{{ end }}`，Windows 用 `zip`、其余用 `tar.gz`。

本计划依赖的结论：采集端压缩包的 archive id 是 `agent`；发布物名为 `ovp-agent_<version>_<os>_<arch>.tar.gz`（Windows 为 `.zip`）和 `ovp-hub_<version>_linux_<amd64|arm64|armv7>.tar.gz`；服务端压缩包顶层直接是 `ovp-hub`、`agents/`、`deploy/ovp-hub.service`、`LICENSE`、`NOTICE`（没有外层目录）；采集端有 `windows/amd64`、`windows/arm64`、`darwin/amd64`、`darwin/arm64`、`linux/amd64`、`linux/arm64`。

不一致时：archive id 不同 → 任务 6 的三处 `ids` 改成实际 id；服务端压缩包有外层目录 → 不影响（引擎会去掉单一外层目录）。

- [ ] **Step 2: 镜像与 Dockerfile**

Run:

```bash
grep -nE 'ghcr\.io/tsix2019/omniviewplus-(hub|agent)' .goreleaser.yaml
grep -nE '^(USER|VOLUME|EXPOSE|ENV|ENTRYPOINT|CMD|HEALTHCHECK)|OVP_|healthz' deploy/Dockerfile.hub deploy/Dockerfile.agent
grep -nE 'HOST_[A-Z]+|/host/|network_mode|pid:' deploy/docker-compose.yml
```

Expected: 两个镜像名都在；`Dockerfile.hub` 有 `USER 10001:10001`、`VOLUME /data`、`EXPOSE 4399`、`OVP_INSTALL_TYPE=docker`、`OVP_DATA_DIR=/data`、`/healthz`、`ENTRYPOINT ["/opt/ovp-hub/ovp-hub"]`、`CMD ["serve"]`；`Dockerfile.agent` 有 `USER 10001:10001`、`OVP_STATE_DIR=/var/lib/ovp-agent`、`ENTRYPOINT ["/usr/local/bin/ovp-agent"]`、`CMD ["run"]`，基础镜像是 `alpine`（任务 3 的初始化容器要用其中的 `sh` 和 `chown`）。第三条输出给出采集端容器示例使用的 `HOST_*` 变量与挂载点。

本计划依赖的结论：采集端容器读宿主机指标所需的环境变量是 `HOST_PROC=/host/proc`、`HOST_SYS=/host/sys`、`HOST_ETC`，挂载 `/proc`→`/host/proc`、`/sys`→`/host/sys`、`/`→`/host/root`，均只读。第 1 期计划 7 的 compose 示例与本 chart 一样用 `HOST_ETC=/host/root/etc`。

不一致时：compose 里若还有别的 `HOST_*` 变量（例如 `HOST_ROOT`、`HOST_PROC_MOUNTINFO`），把名字和值加进任务 3 `values.yaml` 的 `agent.hostEnv`；挂载点不同则改 `agent-daemonset.yaml` 的 `volumeMounts` 和 `hostEnv` 里对应的路径；任务 8 的 Kubernetes 页不出现这些路径，无需改。镜像用户不是 10001 → 任务 2、3 中的 `10001` 全部替换为实际值。

- [ ] **Step 3: 服务端安装布局**

Run:

```bash
ls deploy/install-hub.sh deploy/ovp-hub.service
grep -nE '^(PREFIX|DATA_DIR|ENV_DIR|UNIT|LINK)=' deploy/install-hub.sh
grep -nE '^(ExecStart|EnvironmentFile|Environment|User)=' deploy/ovp-hub.service
```

Expected: 两个文件都存在；`PREFIX=/opt/ovp-hub`；`ExecStart=/opt/ovp-hub/ovp-hub serve`；`User=ovp-hub`。

本计划依赖的结论：服务端的启动命令是 `<路径>/ovp-hub serve`，配置全部可由 `OVP_*` 环境变量给出，数据目录由 `OVP_DATA_DIR` 指定。Proxmox 容器里**不使用**这份单元和 `install-hub.sh`（community-scripts 规定容器内以 root 运行、单元用 heredoc 写、不调用外部安装脚本，见文末「规格澄清」第 1 条），只沿用 `/opt/ovp-hub` 这个位置。

不一致时：启动子命令不是 `serve` → 改任务 1 安装脚本里的 `ExecStart`。

- [ ] **Step 4: `/healthz`**

Run（需要能编译服务端；没有前端产物时带 `-tags nowebui`）:

```bash
d=$(mktemp -d) && go build -tags nowebui -o "$d/ovp-hub" ./hub/cmd/ovp-hub && (OVP_DATA_DIR="$d/data" OVP_LISTEN=127.0.0.1:43990 "$d/ovp-hub" serve >"$d/log" 2>&1 & echo $! >"$d/pid"); sleep 3; curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:43990/healthz; kill "$(cat "$d/pid")"
```

Expected: `200`。这说明未完成初始化向导的服务端 `/healthz` 也返回 200 且不需要登录——Helm 的探针和社区 CI 的可达性检查都依赖这一点。

不一致时（返回 409 或 401）：停下来，这是第 1 期的缺陷（规格 19.3 写明 `/healthz` 注册在根路由上、不经过 `/api/v1` 的初始化检查），先修第 1 期。

- [ ] **Step 5: 安装类型判定与 `update` 命令**

Run:

```bash
grep -nE '^(func|const|\t(Binary|Docker|Package) )' internal/installtype/installtype.go
grep -rn 'config\.InstallType(' agent/ --include='*.go' | grep -v _test.go
grep -n 'installtype\.' internal/updatecmd/updatecmd.go
grep -rln 'func runUpdate' agent/cmd/ovp-agent/
grep -n 'InstallType' internal/updatecmd/updatecmd.go
```

Expected: `installtype.go` 有 `Binary`、`Docker`、`Package` 三个常量和 `func FromEnv(v string) string`、`func Detect() string`；`updatecmd.go` 里有 `case o.InstallType == installtype.Package:` 分支，`Options` 结构体有 `InstallType string` 字段；第四条输出给出采集端 `runUpdate` 所在的文件（记下来，任务 4 Step 6 要改它）。

第二条命令如果**有输出**，说明采集端仍在用 `agent/config.InstallType(os.Getenv)` 而不是 `installtype.Detect()`（第 1 期计划 7 任务 6 说过要统一）。记下这些位置，任务 4 Step 6 会处理。

不一致时：`installtype` 包不存在 → 第 1 期计划 7 没执行完，不能继续。

- [ ] **Step 6: `ovp-agent install` 的实现**

Run:

```bash
grep -nE 'func \(s \*system\) (install|uninstall|placeBinary|removeBinary|path)\(|func binaryPath\(|localBinPath\s+=|ownedBinDir\s+=' agent/cmd/ovp-agent/service_unix.go
grep -nE 'func (installWindowsService|uninstallWindowsService|placeBinary|windowsBinaryPath)\(' agent/cmd/ovp-agent/service_windows.go
grep -nE 'func (fakeSystem|testConfig|readFile)\(|testExe\s*=' agent/cmd/ovp-agent/service_unix_test.go
```

Expected: 列出的函数与常量全部存在。`system` 结构体有 `root`、`goos`、`euid`、`run`、`has` 字段；测试里有 `fakeSystem(t, goos, tools, markers...) (*system, *recorder)`、`testConfig() *config.Config`。

再确认不带参数重复执行 `install` 会沿用已有配置文件：

```bash
grep -n 'func Load' -A30 agent/config/*.go | grep -nE 'config\.yaml|DefaultPath|ReadFile' | head
```

Expected: `config.Load` 在没有 `--config` 时读取默认路径的配置文件（Linux `/etc/ovp-agent/config.yaml`）。任务 8 的包管理器页写了「升级后再执行一次 `ovp-agent install`，不需要再带参数」，依赖这一点。

不一致时：函数名不同 → 任务 5 按实际名字改；`config.Load` 不读默认配置文件 → 任务 8 的升级步骤改为「带上与首次安装相同的参数」。

- [ ] **Step 7: 工作流**

Run:

```bash
grep -nE '^  [a-z0-9-]+:$' .github/workflows/ci.yml .github/workflows/release.yml
grep -nE 'uses: (actions/checkout|actions/setup-go|goreleaser/goreleaser-action|docker/login-action)@' .github/workflows/ci.yml .github/workflows/release.yml | sort -u -t@ -k2
grep -n 'name: Build, sign and publish' -A10 .github/workflows/release.yml
grep -nE '^permissions:' -A3 .github/workflows/release.yml
```

Expected: `ci.yml` 有作业 `scripts`、`snapshot`（还有其他）；`release.yml` 有作业 `release`，其中名为 `Build, sign and publish` 的步骤用 `goreleaser/goreleaser-action` 执行 `release --clean`，`env` 里有 `GITHUB_TOKEN` 和 `OVP_RELEASE_SIGNING_KEY`；工作流级权限含 `contents: write`、`packages: write`。记下各 Action 实际使用的主版本，任务 7 新增的步骤与之保持一致（本计划按 `actions/checkout@v7`、`actions/setup-go@v7` 书写）。

- [ ] **Step 8: 官网**

Run:

```bash
ls site/.vitepress/locales/en.ts site/.vitepress/locales/zh.ts site/scripts/check-docs.mjs site/guide/install-docker.md site/zh/guide/install-docker.md site/reference/hub-config.md site/reference/agent-config.md
grep -n "const PAGES" -A14 site/scripts/check-docs.mjs
grep -nE '^const (en|zh|all|problems) =|^function read\(|^if \(problems\.length > 0\)' site/scripts/check-docs.mjs
grep -n "text: 'Getting started'" -A7 site/.vitepress/locales/en.ts
grep -n "text: '开始使用'" site/.vitepress/locales/zh.ts
grep -n '"check"' site/package.json
grep -nE 'tsix2019' lychee.toml
ls site/guide/ | grep -E '^install-' ; ls site/zh/guide/ | grep -E '^install-'
```

Expected: 文件都存在；`PAGES` 是一个页面路径数组；`check-docs.mjs` 在顶层定义了 `const en =`（英文页面路径的集合）、`const zh =`、`const all =`、`const problems =`、`function read(`，并以 `if (problems.length > 0)` 汇总块结尾（任务 8、10 在汇总块之前插入检查）；英文侧边栏有 `Getting started` 分组，中文侧边栏有 `开始使用` 分组；`check` 脚本依次运行 `check-meta.mjs` 和 `check-docs.mjs`；`lychee.toml` 排除了 `github.com/tsix2019/omniviewplus` 与 `raw.githubusercontent.com/tsix2019/omniviewplus`（所以文档里指向本仓库的链接不会在发布前被判为死链，而指向 `tsix2019/omniviewplus-packages` 之类其他仓库的链接**会**被检查——本计划的页面因此只把它们写成行内代码，不写成链接）。最后一条列出已有的 `install-*` 页面：记下计划 1–3 已经合入了哪些平台页以及它们的实际文件名，任务 10 要用。

- [ ] **Step 9: 写核对记录**

把 Step 1–8 的结论（一致 / 不一致及处理办法）整理成一个列表，放进本计划第一个 PR 的描述。没有产生文件改动，本任务不提交。

---

### Task 1: Proxmox VE 脚本

**Files:**
- Create: `packaging/proxmox/test.sh`
- Create: `packaging/proxmox/ct/omniviewplus.sh`
- Create: `packaging/proxmox/install/omniviewplus-install.sh`
- Create: `packaging/proxmox/json/omniviewplus.json`
- Create: `packaging/proxmox/SUBMITTING.md`

**Interfaces:**
- Consumes:
  - 发布物 `ovp-hub_<version>_linux_<amd64|arm64>.tar.gz`（GitHub Releases，仓库 `tsix2019/omniviewplus`），顶层含可执行文件 `ovp-hub` 和目录 `agents/`。
  - 服务端命令 `ovp-hub serve`；环境变量 `OVP_LISTEN`、`OVP_DATA_DIR`、`OVP_INSTALL_TYPE`；`GET /healthz` 无需登录即返回 200。
  - community-scripts 引擎（运行时从 `community-scripts/core` 取得）提供的函数与变量：`header_info`、`variables`、`color`、`catch_errors`、`start`、`build_container`、`description`、`check_container_storage`、`check_container_resources`、`check_for_gh_release`、`fetch_and_deploy_gh_release`、`arch_resolve`、`msg_info`、`msg_ok`、`msg_error`、`verb_ip6`、`setting_up_container`、`network_check`、`update_os`、`motd_ssh`、`customize`、`cleanup_lxc`，以及 `$IP`、`$CREATING`、`$GN`、`$CL`、`$INFO`、`$YW`、`$TAB`、`$GATEWAY`、`$BGN`、`$FUNCTIONS_FILE_PATH`。
- Produces:
  - 脚本根目录的原始文件地址：`https://raw.githubusercontent.com/tsix2019/omniviewplus/main/packaging/proxmox`。任务 8 的文档给出的安装命令是 `bash -c "$(curl -fsSL https://raw.githubusercontent.com/tsix2019/omniviewplus/main/packaging/proxmox/ct/omniviewplus.sh)"`。
  - 容器内布局：程序 `/opt/ovp-hub/ovp-hub`，内置采集端 `/opt/ovp-hub/agents/`，配置 `/opt/ovp-hub/.env`，数据 `/opt/ovp-hub/data`，单元 `/etc/systemd/system/ovp-hub.service`（服务名 `ovp-hub`），版本记录 `~/.ovp-hub`，端口 4399。容器默认规格：Debian 13、非特权、1 核、512 MB 内存、4 GB 磁盘。
  - `packaging/proxmox/test.sh`：成功时最后一行输出 `proxmox-test: OK` 并以 0 退出；任务 7 的 CI 作业调用它。

**为什么是这个布局：** community-scripts 的惯例是应用整个放在 `/opt/<名字>`，配置为其中的 `.env`，更新时用 `CLEAN_INSTALL=1` 清空目录再部署、用 `CLEAN_INSTALL_KEEP` 保留数据。数据放在 `/opt/ovp-hub/data` 并列入保留清单，更新就不会碰到数据库和主密钥。`.env` 中的 `OVP_INSTALL_TYPE=package` 让 `ovp-hub update` 和面板只提示新版本、不自升级——升级走容器里的 `update` 命令。

- [ ] **Step 1: 确认社区模板没有变**

community-scripts 的模板改动频繁。打开下面两个地址，与本任务 Step 4、Step 5 的脚本逐行比对固定部分（引导块三行、文件头四行、`header_info "$APP"` 到 `catch_errors` 四行、`update_script` 的骨架、结尾 `start` 起的七行；安装脚本的 `source /dev/stdin` 起的七行和结尾三行）：

- <https://github.com/community-scripts/DevScripts/blob/main/AGENTS.md>（「Script Types and Their Structure」一节）
- <https://github.com/community-scripts/DevScripts/blob/main/ct/bark-server.sh> 与 <https://github.com/community-scripts/DevScripts/blob/main/install/bark-server-install.sh>（一个与本项目同类的单二进制应用）

Run:

```bash
curl -fsSL https://raw.githubusercontent.com/community-scripts/DevScripts/main/ct/bark-server.sh | sed -n '2,4p;21,24p'
curl -fsSL https://raw.githubusercontent.com/community-scripts/core/main/core/core.func | grep -n -A12 '^arch_resolve() {'
```

Expected: 第一条输出的前三行是 `_CS_DEFAULT_URL=…`、`_cs_boot=…`、`source "$_cs_boot" 2>/dev/null || source <(curl -fsSL …/core/build.func")`，后四行是 `header_info "$APP"`、`variables`、`color`、`catch_errors`。第二条输出显示 `arch_resolve` 的两个参数默认值为 `amd64` 和 `arm64`。

如果固定部分有变化：以社区当前模板为准改写 Step 4、Step 5 的对应行，其余（应用相关的行）不变，并同步更新 Step 2 测试脚本里对固定行的断言。

- [ ] **Step 2: 写失败的测试**

创建 `packaging/proxmox/test.sh`：

```bash
#!/usr/bin/env bash
# Static checks for the Proxmox VE helper scripts. The scripts only run on a
# Proxmox VE host, so this verifies syntax, shellcheck, the community-scripts
# rules that can be checked mechanically, and that the three files agree.
# Needs bash, shellcheck and jq.
set -euo pipefail
cd "$(dirname "$0")"

CT=ct/omniviewplus.sh
INSTALL=install/omniviewplus-install.sh
META=json/omniviewplus.json
ASSET='"ovp-hub" "tsix2019/omniviewplus" "prebuild" "latest" "/opt/ovp-hub" "ovp-hub_*_linux_$(arch_resolve).tar.gz"'

fail() {
  echo "proxmox-test: FAIL: $*" >&2
  exit 1
}
has() { grep -qF -- "$2" "$1" || fail "$1: missing: $2"; }
hasnt() {
  if grep -qE -- "$2" "$1"; then
    fail "$1: must not contain: $2"
  fi
}

for f in "$CT" "$INSTALL" "$META"; do
  [[ -f "$f" ]] || fail "$f does not exist"
done

bash -n "$CT"
bash -n "$INSTALL"
# SC1090/SC1091: the engine is sourced at run time. SC2034/SC2154: variables
# are read or set by the engine, not by these files.
shellcheck -s bash -S warning -e SC1090,SC1091,SC2034,SC2154 "$CT" "$INSTALL"
jq -e . "$META" >/dev/null

# The engine derives the install script name from APP.
app=$(sed -n 's/^APP="\(.*\)"$/\1/p' "$CT")
nsapp=$(printf '%s' "$app" | tr '[:upper:]' '[:lower:]' | tr -d ' ')
[[ "$nsapp" == "omniviewplus" ]] || fail "APP=\"$app\" does not map to omniviewplus"
[[ "$INSTALL" == "install/${nsapp}-install.sh" ]] || fail "install script name does not match APP"

# Line 2 pins the scripts root to this repository.
[[ "$(sed -n 2p "$CT")" == '_CS_DEFAULT_URL="https://raw.githubusercontent.com/tsix2019/omniviewplus/main/packaging/proxmox"' ]] ||
  fail "$CT: line 2 must pin _CS_DEFAULT_URL to packaging/proxmox of this repository"

# Structure required by community-scripts.
[[ "$(grep -cE '^(function [a-z_]+|[a-z_]+)\(\) \{' "$CT")" -eq 1 ]] || fail "$CT: exactly one function (update_script) is allowed"
has "$CT" 'function update_script() {'
has "$CT" 'if check_for_gh_release "ovp-hub" "tsix2019/omniviewplus"; then'
has "$CT" 'CLEAN_INSTALL=1 CLEAN_INSTALL_KEEP="data .env" fetch_and_deploy_gh_release '"$ASSET"
has "$CT" 'var_unprivileged="${var_unprivileged:-1}"'
has "$CT" 'var_os="${var_os:-debian}"'
has "$CT" 'http://${IP}:4399'
[[ "$(grep -cE '^(function [a-z_]+|[a-z_]+)\(\) \{' "$INSTALL")" -eq 0 ]] || fail "$INSTALL: no functions are allowed"
has "$INSTALL" 'fetch_and_deploy_gh_release '"$ASSET"
has "$INSTALL" 'OVP_INSTALL_TYPE=package'
has "$INSTALL" 'OVP_DATA_DIR=/opt/ovp-hub/data'
has "$INSTALL" 'OVP_LISTEN=:4399'
has "$INSTALL" 'ExecStart=/opt/ovp-hub/ovp-hub serve'
has "$INSTALL" 'EnvironmentFile=/opt/ovp-hub/.env'
has "$INSTALL" 'systemctl enable -q --now ovp-hub'
[[ "$(tail -n 3 "$INSTALL")" == $'motd_ssh\ncustomize\ncleanup_lxc' ]] || fail "$INSTALL: must end with motd_ssh, customize, cleanup_lxc"

# Things community-scripts rejects.
for f in "$CT" "$INSTALL"; do
  hasnt "$f" 'apt-get|useradd|adduser|docker|sudo |git (clone|pull)|daemon-reload|\$\{?APP\}? (setup|Installation)'
done

# Metadata agrees with the scripts.
jq -e '.slug == "omniviewplus" and .type == "ct" and .interface_port == 4399
       and .updateable == true and .privileged == false
       and .install_methods[0].script == "ct/omniviewplus.sh"
       and .install_methods[0].config_path == "/opt/ovp-hub/.env"
       and (.notes | length) <= 3' "$META" >/dev/null || fail "$META: unexpected field values"
for pair in cpu:var_cpu ram:var_ram hdd:var_disk version:var_version; do
  want=$(sed -n "s/^${pair#*:}=\"\${${pair#*:}:-\(.*\)}\"\$/\1/p" "$CT")
  got=$(jq -r ".install_methods[0].resources.${pair%%:*}" "$META")
  [[ -n "$want" && "$want" == "$got" ]] || fail "$META: resources.${pair%%:*}=$got but $CT has ${pair#*:}=$want"
done
arm=$(sed -n 's/^var_arm64="${var_arm64:-\(.*\)}"$/\1/p' "$CT")
archs=$(jq -c '.architectures' "$META")
case "$arm:$archs" in
  'yes:["amd64","arm64"]' | 'no:["amd64"]') ;;
  *) fail "var_arm64=$arm does not agree with architectures=$archs" ;;
esac

echo "proxmox-test: OK"
```

- [ ] **Step 3: 运行测试确认失败**

Run（Linux 或 macOS；需要 `shellcheck` 和 `jq`）: `bash packaging/proxmox/test.sh; echo "exit=$?"`

Expected:

```
proxmox-test: FAIL: ct/omniviewplus.sh does not exist
exit=1
```

- [ ] **Step 4: 写容器脚本**

创建 `packaging/proxmox/ct/omniviewplus.sh`（文件权限 0755）：

```bash
#!/usr/bin/env bash
_CS_DEFAULT_URL="https://raw.githubusercontent.com/tsix2019/omniviewplus/main/packaging/proxmox"
_cs_boot="${COMMUNITY_SCRIPTS_CORE_DIR:-$(dirname "${BASH_SOURCE[0]}")/../../core}/core/build.func"
source "$_cs_boot" 2>/dev/null || source <(curl -fsSL "${COMMUNITY_SCRIPTS_CORE_URL:-https://raw.githubusercontent.com/community-scripts/core/main}/core/build.func")
# Copyright (c) 2021-2026 community-scripts ORG
# Author: tsix2019
# License: MIT | https://github.com/community-scripts/DevScripts/raw/main/LICENSE
# Source: https://github.com/tsix2019/omniviewplus

APP="OmniViewPlus"
var_tags="${var_tags:-monitoring}"
var_cpu="${var_cpu:-1}"
var_ram="${var_ram:-512}"
var_disk="${var_disk:-4}"
var_os="${var_os:-debian}"
var_version="${var_version:-13}"
var_arm64="${var_arm64:-yes}"
var_unprivileged="${var_unprivileged:-1}"

header_info "$APP"
variables
color
catch_errors

function update_script() {
  header_info
  check_container_storage
  check_container_resources

  if [[ ! -d /opt/ovp-hub ]]; then
    msg_error "No OmniViewPlus Installation Found!"
    exit
  fi

  if check_for_gh_release "ovp-hub" "tsix2019/omniviewplus"; then
    msg_info "Stopping OmniViewPlus"
    systemctl stop ovp-hub
    msg_ok "Stopped OmniViewPlus"

    CLEAN_INSTALL=1 CLEAN_INSTALL_KEEP="data .env" fetch_and_deploy_gh_release "ovp-hub" "tsix2019/omniviewplus" "prebuild" "latest" "/opt/ovp-hub" "ovp-hub_*_linux_$(arch_resolve).tar.gz"

    msg_info "Starting OmniViewPlus"
    systemctl start ovp-hub
    msg_ok "Started OmniViewPlus"
    msg_ok "Updated successfully!"
  fi
  exit
}

start
build_container
description

msg_ok "Completed Successfully!\n"
echo -e "${CREATING}${GN}OmniViewPlus setup has been successfully initialized!${CL}"
echo -e "${INFO}${YW}Access it using the following URL:${CL}"
echo -e "${TAB}${GATEWAY}${BGN}http://${IP}:4399${CL}"
```

说明（不写进文件——社区规则不允许文件头之外的注释）：

- `var_arm64` 取 `yes`：发布物里有 `ovp-hub_<version>_linux_arm64.tar.gz`。
- 更新时没有 `create_backup`/`restore_backup`：数据在 `/opt/ovp-hub/data`、配置在 `/opt/ovp-hub/.env`，两者都列在 `CLEAN_INSTALL_KEEP` 里，清空目录时不会被动到。这一点要写进提交社区时的 PR 描述（见 `SUBMITTING.md`）。
- 文件头的许可证行是社区模板的固定写法。本仓库整体是 Apache-2.0；这三份文件为了能原样提交到社区仓库，按社区要求以 MIT 提供（见文末「规格澄清」第 2 条）。

- [ ] **Step 5: 写安装脚本**

创建 `packaging/proxmox/install/omniviewplus-install.sh`（文件权限 0755）：

```bash
#!/usr/bin/env bash

# Copyright (c) 2021-2026 community-scripts ORG
# Author: tsix2019
# License: MIT | https://github.com/community-scripts/DevScripts/raw/main/LICENSE
# Source: https://github.com/tsix2019/omniviewplus

source /dev/stdin <<<"$FUNCTIONS_FILE_PATH"
color
verb_ip6
catch_errors
setting_up_container
network_check
update_os

fetch_and_deploy_gh_release "ovp-hub" "tsix2019/omniviewplus" "prebuild" "latest" "/opt/ovp-hub" "ovp-hub_*_linux_$(arch_resolve).tar.gz"

msg_info "Configuring OmniViewPlus"
mkdir -p /opt/ovp-hub/data
cat <<EOF >/opt/ovp-hub/.env
OVP_LISTEN=:4399
OVP_DATA_DIR=/opt/ovp-hub/data
OVP_INSTALL_TYPE=package
EOF
msg_ok "Configured OmniViewPlus"

msg_info "Creating Service"
cat <<EOF >/etc/systemd/system/ovp-hub.service
[Unit]
Description=OmniViewPlus Hub
After=network.target

[Service]
Type=simple
User=root
WorkingDirectory=/opt/ovp-hub
EnvironmentFile=/opt/ovp-hub/.env
ExecStart=/opt/ovp-hub/ovp-hub serve
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
EOF
systemctl enable -q --now ovp-hub
msg_ok "Created Service"

motd_ssh
customize
cleanup_lxc
```

- [ ] **Step 6: 写元数据**

创建 `packaging/proxmox/json/omniviewplus.json`。`date_created` 写执行本任务当天的日期（提交社区时再改成提交当天）：

```json
{
  "name": "OmniViewPlus",
  "slug": "omniviewplus",
  "categories": [
    9
  ],
  "date_created": "2026-12-10",
  "type": "ct",
  "platforms": ["pve"],
  "architectures": ["amd64", "arm64"],
  "updateable": true,
  "privileged": false,
  "interface_port": 4399,
  "documentation": "https://tsix2019.github.io/omniviewplus/",
  "website": "https://tsix2019.github.io/omniviewplus/",
  "repository": "https://github.com/tsix2019/omniviewplus",
  "logo": "https://raw.githubusercontent.com/tsix2019/omniviewplus/main/site/public/logo.svg",
  "description": "OmniViewPlus is a lightweight self-hosted server monitor. This container runs the hub: it receives metrics from small agents installed on your servers, routers and NAS devices, stores history in an embedded SQLite database, evaluates alert rules and sends notifications. The web panel and the agent downloads are served by the same single binary.",
  "install_methods": [
    {
      "type": "default",
      "script": "ct/omniviewplus.sh",
      "config_path": "/opt/ovp-hub/.env",
      "resources": {
        "cpu": 1,
        "ram": 512,
        "hdd": 4,
        "os": "Debian",
        "version": "13"
      }
    }
  ],
  "default_credentials": {
    "username": null,
    "password": null
  },
  "notes": [
    {
      "text": "Open the web panel right after the install and create the administrator account. Until then, anyone who can reach port 4399 can claim the hub.",
      "type": "warning"
    },
    {
      "text": "This container only runs the hub. To monitor the Proxmox host itself, install the agent on the host with the command the panel shows under Add device.",
      "type": "info"
    }
  ]
}
```

分类 `9` 是「Monitoring & Analytics」（AGENTS.md 的分类表）。

- [ ] **Step 7: 运行测试确认通过**

Run: `chmod +x packaging/proxmox/ct/omniviewplus.sh packaging/proxmox/install/omniviewplus-install.sh && bash packaging/proxmox/test.sh; echo "exit=$?"`

Expected:

```
proxmox-test: OK
exit=0
```

如果 shellcheck 报出排除清单之外的告警：告警所在的行若与社区模板逐字相同（Step 1 比对过的固定部分），把该编号加进 `test.sh` 的 `-e` 列表并在注释里说明来自模板；否则修改脚本。不要为了让检查通过去改动模板的固定行。

Windows 上保留可执行位：`git update-index --chmod=+x packaging/proxmox/ct/omniviewplus.sh packaging/proxmox/install/omniviewplus-install.sh packaging/proxmox/test.sh`（在 `git add` 之后执行）。

- [ ] **Step 8: 写提交清单**

创建 `packaging/proxmox/SUBMITTING.md`：

````markdown
# Submitting the OmniViewPlus script to community-scripts

The files in this directory run as they are, straight from this repository:

```sh
bash -c "$(curl -fsSL https://raw.githubusercontent.com/tsix2019/omniviewplus/main/packaging/proxmox/ct/omniviewplus.sh)"
```

Getting listed on <https://community-scripts.org> is a separate, manual step that
only a maintainer can take. This page is the checklist for it.

## Before you start

community-scripts only accepts an application that meets all of these
(the "Application Requirements" block of their pull request template):

- [ ] The application is at least 6 months old (count from the first public release).
- [ ] The application is actively maintained.
- [ ] The repository has 1,000 or more GitHub stars.
- [ ] Official release archives are published.

Do not open a pull request before all four are true. It will be closed without review.

Their rules change often. Read the current versions first:

- <https://github.com/community-scripts/DevScripts/blob/main/AGENTS.md>
- <https://community-scripts.org/docs/contribution/readme>

## Test on a real Proxmox VE host

Run these from the shell of a Proxmox VE node. Record the Proxmox VE version.

- [ ] Fresh install with default settings: run the command at the top of this page.
      The script ends with "Completed Successfully!" and prints `http://<IP>:4399`.
- [ ] `http://<IP>:4399` shows the setup page. Create the administrator.
- [ ] Inside the container (`pct enter <id>`): `systemctl --failed` lists nothing,
      and `/opt/ovp-hub/ovp-hub version` prints the released version.
- [ ] Inside the container, with the service's environment loaded:
      `(set -a; . /opt/ovp-hub/.env; set +a; /opt/ovp-hub/ovp-hub update --check)`
      reports the install as managed by a package manager and does not replace
      anything. (A plain shell does not load `.env`; the service does.)
- [ ] In the web panel, the update notice for the hub offers no "upgrade now"
      action, only the notice.
- [ ] Update: inside the container run `echo 0.0.0 >~/.ovp-hub`, then `update`.
      The service restarts on the latest release, the administrator account still
      exists, and `/opt/ovp-hub/.env` is unchanged.
- [ ] Install the agent on the Proxmox host with the command from the panel's
      "Add device" dialog. The host appears in the overview within 30 seconds.
- [ ] Repeat the fresh install on an arm64 host if you have one. If you do not,
      tick "arm64 not tested" in the pull request.

After a successful run, update the "Verification status" section of
`site/guide/install-proxmox.md` and `site/zh/guide/install-proxmox.md` with the
Proxmox VE version you used.

## Open the pull request against DevScripts

New scripts go to <https://github.com/community-scripts/DevScripts> first, never
directly to `community-scripts/ProxmoxVE`. Their maintainers move a script to
ProxmoxVE after it has been tested there.

- [ ] Fork `community-scripts/DevScripts` and create a branch.
- [ ] Copy the three files:
      `ct/omniviewplus.sh` to `ct/`, `install/omniviewplus-install.sh` to `install/`,
      `json/omniviewplus.json` to `json/`.
- [ ] In the copied `ct/omniviewplus.sh`, change line 2 back to
      `_CS_DEFAULT_URL="https://raw.githubusercontent.com/community-scripts/DevScripts/main"`.
      This is the only line that differs between the two repositories.
- [ ] Set `date_created` in the JSON file to today's date.
- [ ] Test the fork exactly as their guide describes
      (<https://github.com/community-scripts/DevScripts/blob/main/docs/guides/source-origin.md>):

      ```sh
      export COMMUNITY_SCRIPTS_URL=https://raw.githubusercontent.com/<you>/DevScripts/<branch>
      bash -c "$(curl -fsSL "$COMMUNITY_SCRIPTS_URL/ct/omniviewplus.sh")"
      ```

- [ ] Open the pull request and fill in their template. Nothing outside its sections.
      Description, two to five sentences. Say:
      - what OmniViewPlus is (one sentence);
      - that the steps come from the upstream `deploy/Dockerfile.hub`: one prebuilt Go
        binary, no runtime, no database server;
      - that the update has no `create_backup` because data (`/opt/ovp-hub/data`) and
        configuration (`/opt/ovp-hub/.env`) are kept with `CLEAN_INSTALL_KEEP`;
      - that `var_arm64` is `yes` because `linux_arm64` release archives are published;
      - how you tested it (Proxmox VE version, fresh install and update).
- [ ] Their template asks whether an AI tool was used. These scripts were drafted
      with one. Tick "AI was used", name the model and reasoning level, and confirm
      that you reviewed the scripts against `AGENTS.md` yourself.
- [ ] Their CI builds the container on Proxmox VE and Incus and posts a comment.
      Fix what it reports by editing the files, not by regenerating them.

## Keeping the two copies the same

After the pull request is merged, the copy in this repository stays. People who
prefer to run the script from here can keep doing so. When you change one copy,
change the other in the same week, and keep line 2 as the only difference.
````

- [ ] **Step 9: 提交**

```bash
git add packaging/proxmox
git update-index --chmod=+x packaging/proxmox/ct/omniviewplus.sh packaging/proxmox/install/omniviewplus-install.sh packaging/proxmox/test.sh
git commit -m "feat(packaging): add Proxmox VE LXC scripts for the hub"
```

---

### Task 2: Helm chart——服务端

**Files:**
- Create: `packaging/helm/test.sh`
- Create: `packaging/helm/omniviewplus/Chart.yaml`
- Create: `packaging/helm/omniviewplus/.helmignore`
- Create: `packaging/helm/omniviewplus/values.yaml`
- Create: `packaging/helm/omniviewplus/templates/_helpers.tpl`
- Create: `packaging/helm/omniviewplus/templates/hub-statefulset.yaml`
- Create: `packaging/helm/omniviewplus/templates/hub-service.yaml`
- Create: `packaging/helm/omniviewplus/templates/hub-ingress.yaml`
- Create: `packaging/helm/omniviewplus/templates/NOTES.txt`

**Interfaces:**
- Consumes:
  - 镜像 `ghcr.io/tsix2019/omniviewplus-hub:<版本>`：以用户 10001 运行，数据卷 `/data`，监听 4399，镜像内已设 `OVP_INSTALL_TYPE=docker`、`OVP_DATA_DIR=/data`、`OVP_LISTEN=:4399`，入口 `ovp-hub serve`。
  - `GET /healthz`：无需登录，正常时返回 200。
  - 服务端环境变量 `OVP_PUBLIC_URL`、`OVP_TRUSTED_PROXIES`（第 1 期规格 8.2）。
- Produces:
  - chart 名 `omniviewplus`，目录 `packaging/helm/omniviewplus`。源码里 `version: 0.0.0`、`appVersion: "latest"`；发布时由 `helm package --version X --app-version X` 注入真实版本，镜像标签默认取 `appVersion`。
  - 模板助手（任务 3 使用）：`omniviewplus.name`、`omniviewplus.fullname`（发布名不含 chart 名时为 `<发布名>-omniviewplus`，截断到 55 个字符，给 `-hub`、`-agent` 后缀留位置）、`omniviewplus.labels`、`omniviewplus.selectorLabels`。
  - 资源名：StatefulSet 与 Service 都叫 `<fullname>-hub`；Service 端口名 `http`，默认端口 4399；组件标签 `app.kubernetes.io/component: hub`。发布名为 `ovp` 时 Service 是 `ovp-omniviewplus-hub`，PVC 是 `data-ovp-omniviewplus-hub-0`。
  - `values.yaml` 的 `hub.*`、`imagePullSecrets`、`nameOverride`、`fullnameOverride` 各键（见 Step 4）。任务 3 向同一文件追加 `agent.*`。
  - `packaging/helm/test.sh`：成功时最后一行输出 `helm-test: OK` 并以 0 退出。文件中有一行标记注释 `# --- agent cases ---`，任务 3 在它后面插入采集端的用例。

**设计要点：**
- 服务端用 SQLite，只能有一个副本，所以 `replicas` 写死为 1，不做成可配置项。
- 镜像以 10001 运行，所以 Pod 级 `fsGroup: 10001` 让 PVC 可写；根文件系统只读，另挂一个 `emptyDir` 到 `/tmp`。
- 镜像已经设好 `OVP_LISTEN`、`OVP_DATA_DIR`、`OVP_INSTALL_TYPE`，chart 不重复设置，只在用户给了值时传 `OVP_PUBLIC_URL`、`OVP_TRUSTED_PROXIES`，其余配置经 `hub.extraEnv` 或 `hub.envFromSecret` 透传。
- `/healthz` 同时用于启动、存活、就绪三个探针。

- [ ] **Step 1: 确认工具可用**

Run: `helm version --short && kubeconform -v`

Expected: 形如 `v4.3.3+g…` 和 `v0.8.0`。没有安装时：Helm 见 <https://helm.sh/docs/intro/install/>；kubeconform 用 `go install github.com/yannh/kubeconform/cmd/kubeconform@v0.8.0`。Helm 3.8 及以上也可以（OCI 支持自 3.8 起正式可用），本 chart 不使用 Helm 4 独有的功能。

- [ ] **Step 2: 写失败的测试**

创建 `packaging/helm/test.sh`：

```bash
#!/usr/bin/env bash
# Lints the chart, renders it with several sets of values, validates every
# render against the Kubernetes schemas and asserts on what the spec fixes.
# Needs helm (3.8+ or 4) and kubeconform on PATH, and network access
# (kubeconform downloads the schemas from GitHub).
set -euo pipefail
cd "$(dirname "$0")"

CHART=omniviewplus
KUBE_VERSION="${KUBE_VERSION:-1.31.0}"

fail() {
  echo "helm-test: FAIL: $*" >&2
  exit 1
}
# render CASE [helm template arguments...]
render() {
  local name="$1"
  shift
  helm template ovp "$CHART" --namespace monitoring "$@" || fail "$name: helm template failed"
}
# conform CASE MANIFESTS
conform() {
  kubeconform -strict -summary -kubernetes-version "$KUBE_VERSION" - <<<"$2" || fail "$1: kubeconform rejected the manifests"
}
# has CASE MANIFESTS TEXT / hasnt CASE MANIFESTS TEXT
has() { grep -qF -- "$3" <<<"$2" || fail "$1: missing: $3"; }
hasnt() {
  if grep -qF -- "$3" <<<"$2"; then
    fail "$1: must not contain: $3"
  fi
}
# count MANIFESTS KIND
count() { grep -c "^kind: $2\$" <<<"$1" || true; }
# want_count CASE MANIFESTS KIND N
want_count() {
  [[ "$(count "$2" "$3")" -eq "$4" ]] || fail "$1: want $4 x $3, got $(count "$2" "$3")"
}

[[ -f "$CHART/Chart.yaml" ]] || fail "$CHART/Chart.yaml does not exist"
helm lint --strict "$CHART"

c=default
out=$(render "$c")
conform "$c" "$out"
want_count "$c" "$out" StatefulSet 1
want_count "$c" "$out" Service 1
want_count "$c" "$out" Ingress 0
want_count "$c" "$out" DaemonSet 0
want_count "$c" "$out" Secret 0
has "$c" "$out" 'name: ovp-omniviewplus-hub'
has "$c" "$out" 'replicas: 1'
has "$c" "$out" 'image: "ghcr.io/tsix2019/omniviewplus-hub:latest"'
has "$c" "$out" 'containerPort: 4399'
has "$c" "$out" 'path: /healthz'
has "$c" "$out" 'runAsNonRoot: true'
has "$c" "$out" 'runAsUser: 10001'
has "$c" "$out" 'fsGroup: 10001'
has "$c" "$out" 'readOnlyRootFilesystem: true'
has "$c" "$out" 'allowPrivilegeEscalation: false'
has "$c" "$out" 'mountPath: /data'
has "$c" "$out" 'volumeClaimTemplates:'
has "$c" "$out" 'storage: 5Gi'
has "$c" "$out" 'app.kubernetes.io/component: hub'
hasnt "$c" "$out" 'OVP_PUBLIC_URL'
hasnt "$c" "$out" 'storageClassName'

c=ingress
out=$(render "$c" --set hub.ingress.enabled=true --set hub.ingress.host=mon.example.com \
  --set hub.ingress.className=nginx --set hub.ingress.tlsSecretName=mon-tls \
  --set hub.publicUrl=https://mon.example.com --set 'hub.trustedProxies=10.42.0.0/16')
conform "$c" "$out"
want_count "$c" "$out" Ingress 1
has "$c" "$out" 'ingressClassName: nginx'
has "$c" "$out" 'host: "mon.example.com"'
has "$c" "$out" 'secretName: mon-tls'
has "$c" "$out" 'name: OVP_PUBLIC_URL'
has "$c" "$out" 'value: "https://mon.example.com"'
has "$c" "$out" 'name: OVP_TRUSTED_PROXIES'
has "$c" "$out" 'value: "10.42.0.0/16"'

c=ephemeral
out=$(render "$c" --set hub.persistence.enabled=false)
conform "$c" "$out"
hasnt "$c" "$out" 'volumeClaimTemplates:'
hasnt "$c" "$out" 'persistentVolumeClaim:'

c=existing-claim
out=$(render "$c" --set hub.persistence.existingClaim=ovp-data --set hub.persistence.storageClass=fast)
conform "$c" "$out"
has "$c" "$out" 'claimName: ovp-data'
hasnt "$c" "$out" 'volumeClaimTemplates:'

c=storage-class
out=$(render "$c" --set hub.persistence.storageClass=fast --set hub.persistence.size=20Gi \
  --set hub.envFromSecret=ovp-hub-env --set hub.image.tag=0.3.0)
conform "$c" "$out"
has "$c" "$out" 'storageClassName: "fast"'
has "$c" "$out" 'storage: 20Gi'
has "$c" "$out" 'name: ovp-hub-env'
has "$c" "$out" 'image: "ghcr.io/tsix2019/omniviewplus-hub:0.3.0"'

c=packaged
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
helm package "$CHART" --version 1.2.3 --app-version 1.2.3 --destination "$tmp" >/dev/null
[[ -f "$tmp/omniviewplus-1.2.3.tgz" ]] || fail "$c: helm package did not write omniviewplus-1.2.3.tgz"
out=$(helm template ovp "$tmp/omniviewplus-1.2.3.tgz" --namespace monitoring) || fail "$c: helm template failed"
conform "$c" "$out"
has "$c" "$out" 'image: "ghcr.io/tsix2019/omniviewplus-hub:1.2.3"'
has "$c" "$out" 'helm.sh/chart: omniviewplus-1.2.3'

# --- agent cases ---

echo "helm-test: OK"
```

- [ ] **Step 3: 运行测试确认失败**

Run: `bash packaging/helm/test.sh; echo "exit=$?"`

Expected:

```
helm-test: FAIL: omniviewplus/Chart.yaml does not exist
exit=1
```

- [ ] **Step 4: 写 chart 元信息与默认值**

创建 `packaging/helm/omniviewplus/Chart.yaml`：

```yaml
apiVersion: v2
name: omniviewplus
description: OmniViewPlus self-hosted server monitoring. Hub as a StatefulSet, optional agent as a DaemonSet.
type: application
# Both versions are placeholders. The release workflow runs
#   helm package --version X.Y.Z --app-version X.Y.Z
# so a published chart always pins the images of the same release.
version: 0.0.0
appVersion: "latest"
kubeVersion: ">=1.25.0-0"
home: https://tsix2019.github.io/omniviewplus/
icon: https://raw.githubusercontent.com/tsix2019/omniviewplus/main/site/public/logo.svg
sources:
  - https://github.com/tsix2019/omniviewplus
keywords:
  - monitoring
  - self-hosted
maintainers:
  - name: tsix2019
    url: https://github.com/tsix2019
```

创建 `packaging/helm/omniviewplus/.helmignore`：

```
.DS_Store
.git/
*.swp
*.bak
*.tmp
*.orig
ci/
```

创建 `packaging/helm/omniviewplus/values.yaml`：

```yaml
# Default values for the omniviewplus chart.
# Documentation: https://tsix2019.github.io/omniviewplus/guide/install-kubernetes

# -- Overrides the chart name used in resource names and labels.
nameOverride: ""
# -- Overrides the whole base name of every resource.
fullnameOverride: ""
# -- Pull secrets for both images, e.g. [{name: my-registry}].
imagePullSecrets: []

hub:
  # -- Deploy the hub. Set to false to run only the agent against a hub elsewhere.
  enabled: true
  image:
    repository: ghcr.io/tsix2019/omniviewplus-hub
    # -- Image tag. Empty means the chart's appVersion (the release the chart was published with).
    tag: ""
    pullPolicy: IfNotPresent
  # -- Address users and agents reach the hub at, e.g. https://mon.example.com.
  # Sets OVP_PUBLIC_URL; used in install commands and notification links.
  publicUrl: ""
  # -- Comma-separated CIDRs whose X-Forwarded-* headers the hub trusts
  # (your ingress controller's pod network). Sets OVP_TRUSTED_PROXIES.
  trustedProxies: ""
  # -- Extra environment variables, e.g. [{name: OVP_REPORT_INTERVAL, value: 60s}].
  # Every hub setting has an OVP_* variable; see the hub configuration reference.
  extraEnv: []
  # -- Name of an existing Secret whose keys become environment variables
  # (for example OVP_MASTER_KEY).
  envFromSecret: ""
  service:
    type: ClusterIP
    port: 4399
    annotations: {}
  ingress:
    enabled: false
    # -- IngressClass name, e.g. nginx or traefik. Empty uses the cluster default.
    className: ""
    # -- The hub holds long-lived connections (agent WebSockets, live updates).
    # Raise your controller's read timeout here.
    annotations: {}
    host: mon.example.com
    path: /
    pathType: Prefix
    # -- Name of a TLS Secret for the host. Empty serves plain HTTP.
    tlsSecretName: ""
  persistence:
    # -- Keep the database, backups and master key on a PersistentVolumeClaim.
    # With false the data lives in an emptyDir and is lost when the pod is deleted.
    enabled: true
    # -- StorageClass name. Empty uses the cluster default.
    storageClass: ""
    accessModes:
      - ReadWriteOnce
    size: 5Gi
    # -- Use this existing claim instead of creating one.
    existingClaim: ""
  resources: {}
  podAnnotations: {}
  nodeSelector: {}
  tolerations: []
  affinity: {}
```

- [ ] **Step 5: 写模板助手**

创建 `packaging/helm/omniviewplus/templates/_helpers.tpl`：

```yaml
{{/*
Chart name, optionally overridden.
*/}}
{{- define "omniviewplus.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 55 | trimSuffix "-" }}
{{- end }}

{{/*
Base name of every resource. Cut to 55 characters so that the "-hub" and
"-agent" suffixes still fit into the 63 characters Kubernetes allows.
*/}}
{{- define "omniviewplus.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 55 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 55 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 55 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Labels that select the pods of this release. Callers add the component label.
*/}}
{{- define "omniviewplus.selectorLabels" -}}
app.kubernetes.io/name: {{ include "omniviewplus.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Labels of every resource.
*/}}
{{- define "omniviewplus.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "omniviewplus.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}
```

- [ ] **Step 6: 写 StatefulSet**

创建 `packaging/helm/omniviewplus/templates/hub-statefulset.yaml`：

```yaml
{{- if .Values.hub.enabled }}
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: {{ include "omniviewplus.fullname" . }}-hub
  labels:
    {{- include "omniviewplus.labels" . | nindent 4 }}
    app.kubernetes.io/component: hub
spec:
  # The hub stores everything in one SQLite database: exactly one replica.
  replicas: 1
  serviceName: {{ include "omniviewplus.fullname" . }}-hub
  selector:
    matchLabels:
      {{- include "omniviewplus.selectorLabels" . | nindent 6 }}
      app.kubernetes.io/component: hub
  template:
    metadata:
      labels:
        {{- include "omniviewplus.selectorLabels" . | nindent 8 }}
        app.kubernetes.io/component: hub
      {{- with .Values.hub.podAnnotations }}
      annotations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
    spec:
      automountServiceAccountToken: false
      {{- with .Values.imagePullSecrets }}
      imagePullSecrets:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      securityContext:
        runAsNonRoot: true
        runAsUser: 10001
        runAsGroup: 10001
        fsGroup: 10001
        fsGroupChangePolicy: OnRootMismatch
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: hub
          image: "{{ .Values.hub.image.repository }}:{{ .Values.hub.image.tag | default .Chart.AppVersion }}"
          imagePullPolicy: {{ .Values.hub.image.pullPolicy }}
          {{- if or .Values.hub.publicUrl .Values.hub.trustedProxies .Values.hub.extraEnv }}
          env:
            {{- with .Values.hub.publicUrl }}
            - name: OVP_PUBLIC_URL
              value: {{ . | quote }}
            {{- end }}
            {{- with .Values.hub.trustedProxies }}
            - name: OVP_TRUSTED_PROXIES
              value: {{ . | quote }}
            {{- end }}
            {{- with .Values.hub.extraEnv }}
            {{- toYaml . | nindent 12 }}
            {{- end }}
          {{- end }}
          {{- with .Values.hub.envFromSecret }}
          envFrom:
            - secretRef:
                name: {{ . }}
          {{- end }}
          ports:
            - name: http
              containerPort: 4399
              protocol: TCP
          startupProbe:
            httpGet:
              path: /healthz
              port: http
            periodSeconds: 5
            failureThreshold: 30
          livenessProbe:
            httpGet:
              path: /healthz
              port: http
            periodSeconds: 30
            timeoutSeconds: 5
          readinessProbe:
            httpGet:
              path: /healthz
              port: http
            periodSeconds: 10
            timeoutSeconds: 5
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop:
                - ALL
          {{- with .Values.hub.resources }}
          resources:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          volumeMounts:
            - name: data
              mountPath: /data
            - name: tmp
              mountPath: /tmp
      volumes:
        - name: tmp
          emptyDir: {}
        {{- if not .Values.hub.persistence.enabled }}
        - name: data
          emptyDir: {}
        {{- else if .Values.hub.persistence.existingClaim }}
        - name: data
          persistentVolumeClaim:
            claimName: {{ .Values.hub.persistence.existingClaim }}
        {{- end }}
      {{- with .Values.hub.nodeSelector }}
      nodeSelector:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .Values.hub.tolerations }}
      tolerations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .Values.hub.affinity }}
      affinity:
        {{- toYaml . | nindent 8 }}
      {{- end }}
  {{- if and .Values.hub.persistence.enabled (not .Values.hub.persistence.existingClaim) }}
  volumeClaimTemplates:
    - metadata:
        name: data
      spec:
        accessModes:
          {{- toYaml .Values.hub.persistence.accessModes | nindent 10 }}
        {{- with .Values.hub.persistence.storageClass }}
        storageClassName: {{ . | quote }}
        {{- end }}
        resources:
          requests:
            storage: {{ .Values.hub.persistence.size }}
  {{- end }}
{{- end }}
```

- [ ] **Step 7: 写 Service 与 Ingress**

创建 `packaging/helm/omniviewplus/templates/hub-service.yaml`：

```yaml
{{- if .Values.hub.enabled }}
apiVersion: v1
kind: Service
metadata:
  name: {{ include "omniviewplus.fullname" . }}-hub
  labels:
    {{- include "omniviewplus.labels" . | nindent 4 }}
    app.kubernetes.io/component: hub
  {{- with .Values.hub.service.annotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  type: {{ .Values.hub.service.type }}
  ports:
    - name: http
      port: {{ .Values.hub.service.port }}
      targetPort: http
      protocol: TCP
  selector:
    {{- include "omniviewplus.selectorLabels" . | nindent 4 }}
    app.kubernetes.io/component: hub
{{- end }}
```

创建 `packaging/helm/omniviewplus/templates/hub-ingress.yaml`：

```yaml
{{- if and .Values.hub.enabled .Values.hub.ingress.enabled }}
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: {{ include "omniviewplus.fullname" . }}-hub
  labels:
    {{- include "omniviewplus.labels" . | nindent 4 }}
    app.kubernetes.io/component: hub
  {{- with .Values.hub.ingress.annotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  {{- with .Values.hub.ingress.className }}
  ingressClassName: {{ . }}
  {{- end }}
  {{- with .Values.hub.ingress.tlsSecretName }}
  tls:
    - hosts:
        - {{ $.Values.hub.ingress.host | quote }}
      secretName: {{ . }}
  {{- end }}
  rules:
    - host: {{ .Values.hub.ingress.host | quote }}
      http:
        paths:
          - path: {{ .Values.hub.ingress.path }}
            pathType: {{ .Values.hub.ingress.pathType }}
            backend:
              service:
                name: {{ include "omniviewplus.fullname" . }}-hub
                port:
                  name: http
{{- end }}
```

- [ ] **Step 8: 写安装后提示**

创建 `packaging/helm/omniviewplus/templates/NOTES.txt`（任务 3 会在末尾追加采集端的段落）：

```
{{- if .Values.hub.enabled }}
The OmniViewPlus hub is starting in namespace {{ .Release.Namespace }}.

1. Open the web panel and create the administrator account right away.
   Until you do, anyone who can reach the hub can claim it.
{{- if .Values.hub.ingress.enabled }}

     http{{ if .Values.hub.ingress.tlsSecretName }}s{{ end }}://{{ .Values.hub.ingress.host }}{{ .Values.hub.ingress.path }}
{{- else }}

     kubectl -n {{ .Release.Namespace }} port-forward svc/{{ include "omniviewplus.fullname" . }}-hub 4399:{{ .Values.hub.service.port }}
     # then open http://127.0.0.1:4399
{{- end }}

2. The hub does not upgrade itself in Kubernetes. To upgrade, install a newer
   chart version:

     helm upgrade {{ .Release.Name }} oci://ghcr.io/tsix2019/charts/omniviewplus -n {{ .Release.Namespace }} --reuse-values --version <new version>
{{- if not .Values.hub.persistence.enabled }}

WARNING: hub.persistence.enabled is false. All data, including the master key,
is lost when the pod is deleted.
{{- end }}
{{- end }}
```

- [ ] **Step 9: 运行测试确认通过**

Run: `bash packaging/helm/test.sh; echo "exit=$?"`

Expected: `helm lint` 输出 `1 chart(s) linted, 0 chart(s) failed`；六个用例各打印一行 kubeconform 汇总，形如 `Summary: 2 resources found parsing stdin - Valid: 2, Invalid: 0, Errors: 0, Skipped: 0`（`ingress` 用例为 3 个资源）；最后：

```
helm-test: OK
exit=0
```

失败时的处理：
- `helm lint` 报模板错误 → 按报出的文件和行号修模板；最常见的是 `nindent` 的数值与所在层级不符。
- kubeconform 报某字段类型为 null → 模板在值为空时输出了一个没有内容的键；把这个键整体放进 `{{- with … }}` 或 `{{- if … }}`。
- `has`/`hasnt` 断言失败 → 用 `helm template ovp packaging/helm/omniviewplus --namespace monitoring <该用例的参数>` 看实际输出再对照。断言里的字符串是规格固定的值，不要为了通过去改断言。

- [ ] **Step 10: 提交**

```bash
git add packaging/helm
git update-index --chmod=+x packaging/helm/test.sh
git commit -m "feat(helm): add the chart with the hub StatefulSet, Service and optional Ingress"
```

---

### Task 3: Helm chart——采集端 DaemonSet

**Files:**
- Modify: `packaging/helm/test.sh`（在标记行后插入用例）
- Modify: `packaging/helm/omniviewplus/values.yaml`（追加 `agent` 段）
- Modify: `packaging/helm/omniviewplus/templates/_helpers.tpl`（追加两个助手）
- Modify: `packaging/helm/omniviewplus/templates/NOTES.txt`（追加一段）
- Create: `packaging/helm/omniviewplus/templates/agent-daemonset.yaml`
- Create: `packaging/helm/omniviewplus/templates/agent-secret.yaml`
- Create: `packaging/helm/omniviewplus/ci/agent-values.yaml`

**Interfaces:**
- Consumes:
  - 任务 2 的 chart：助手 `omniviewplus.fullname`、`omniviewplus.labels`、`omniviewplus.selectorLabels`；服务端 Service 名 `<fullname>-hub`、端口 `.Values.hub.service.port`；`test.sh` 中的标记行 `# --- agent cases ---` 和函数 `render`、`conform`、`has`、`hasnt`、`want_count`、`fail`。
  - 镜像 `ghcr.io/tsix2019/omniviewplus-agent:<版本>`：基于 alpine（有 `/bin/sh` 与 `chown`），以用户 10001 运行，入口 `ovp-agent run`，状态目录 `/var/lib/ovp-agent`，镜像内已设 `OVP_INSTALL_TYPE=docker`。
  - 采集端环境变量 `OVP_HUB`、`OVP_ENROLL_TOKEN`（第 1 期规格 7.2）；读宿主机指标用的 `HOST_PROC`、`HOST_SYS`、`HOST_ETC`（任务 0 Step 2 核对过）。
  - 采集端行为（第 1 期规格 7.6、19.2）：机器指纹取 `/etc/machine-id` 加主网卡 MAC；容器里没有 `/etc/machine-id` 时在状态目录生成并保存一个随机值。用注册令牌连接时，指纹已登记的设备不消耗令牌的使用次数。
- Produces:
  - DaemonSet `<fullname>-agent`，组件标签 `app.kubernetes.io/component: agent`；chart 自建的 Secret 也叫 `<fullname>-agent`，键名默认 `enroll-token`。
  - `values.yaml` 的 `agent.*` 各键（见 Step 3）。任务 8 的文档按这些键名书写。

**设计要点：**
- `hostNetwork` 让网卡指标和探测面向节点本身；`hostPID` 让进程探测看到节点上的进程；`dnsPolicy: ClusterFirstWithHostNet` 让使用宿主网络的 Pod 仍能解析集群内的服务端 Service 名。
- 状态目录默认用节点上的 `hostPath`（`/var/lib/ovp-agent`）：Pod 重建后指纹文件还在，同一个节点始终是同一台设备。设为空则用 `emptyDir`，此时每次重建 Pod 都会登记成一台新设备，只适合节点本身也是一次性的集群。
- `hostPath` 目录由 kubelet 以 root 创建，10001 写不了，所以加一个只做 `chown` 的初始化容器（root，但只保留 `CHOWN`、`FOWNER` 两项能力）。主容器仍是非 root、只读根文件系统、丢弃全部能力。
- 采集端没有 HTTP 端口，不配探针；进程退出由 kubelet 重启。
- 默认不部署采集端（`agent.enabled: false`）：注册令牌要先在已运行的服务端面板里创建。

- [ ] **Step 1: 写失败的测试**

在 `packaging/helm/test.sh` 里找到 `# --- agent cases ---` 这一行，在它的下一行插入：

```bash
c=agent
out=$(render "$c" --set agent.enabled=true --set agent.enrollToken=ovp_enr_test)
conform "$c" "$out"
want_count "$c" "$out" DaemonSet 1
want_count "$c" "$out" Secret 1
want_count "$c" "$out" StatefulSet 1
has "$c" "$out" 'name: ovp-omniviewplus-agent'
has "$c" "$out" 'image: "ghcr.io/tsix2019/omniviewplus-agent:latest"'
has "$c" "$out" 'hostNetwork: true'
has "$c" "$out" 'hostPID: true'
has "$c" "$out" 'dnsPolicy: ClusterFirstWithHostNet'
has "$c" "$out" 'value: "http://ovp-omniviewplus-hub.monitoring.svc:4399"'
has "$c" "$out" 'name: OVP_ENROLL_TOKEN'
has "$c" "$out" 'key: enroll-token'
has "$c" "$out" 'enroll-token: "ovp_enr_test"'
has "$c" "$out" 'checksum/enroll-token:'
has "$c" "$out" 'mountPath: /host/root'
has "$c" "$out" 'mountPropagation: HostToContainer'
has "$c" "$out" 'path: /var/lib/ovp-agent'
has "$c" "$out" 'type: DirectoryOrCreate'
has "$c" "$out" 'name: HOST_PROC'
has "$c" "$out" 'app.kubernetes.io/component: agent'
# The three host mounts are read-only; only the state directory is writable.
[[ "$(grep -c 'readOnly: true' <<<"$out")" -eq 3 ]] || fail "$c: want exactly 3 read-only mounts"
hasnt "$c" "$out" 'privileged: true'

c=agent-existing-secret
out=$(render "$c" -f "$CHART/ci/agent-values.yaml")
conform "$c" "$out"
want_count "$c" "$out" DaemonSet 1
want_count "$c" "$out" Secret 0
has "$c" "$out" 'name: ovp-enroll'
has "$c" "$out" 'operator: Exists'
has "$c" "$out" 'kubernetes.io/os: linux'
has "$c" "$out" 'memory: 64Mi'
hasnt "$c" "$out" 'checksum/enroll-token:'

c=agent-only
out=$(render "$c" --set hub.enabled=false --set agent.enabled=true \
  --set agent.hubUrl=https://mon.example.com --set agent.existingSecret=ovp-enroll \
  --set agent.secretKey=token --set agent.state.hostPath=)
conform "$c" "$out"
want_count "$c" "$out" StatefulSet 0
want_count "$c" "$out" Service 0
want_count "$c" "$out" DaemonSet 1
has "$c" "$out" 'value: "https://mon.example.com"'
has "$c" "$out" 'key: token'
hasnt "$c" "$out" 'initContainers:'
hasnt "$c" "$out" 'DirectoryOrCreate'

c=agent-no-token
if helm template ovp "$CHART" --namespace monitoring --set agent.enabled=true >/dev/null 2>&1; then
  fail "$c: rendering must fail when no enrollment token is given"
fi

c=agent-no-hub
if helm template ovp "$CHART" --namespace monitoring --set hub.enabled=false \
  --set agent.enabled=true --set agent.existingSecret=ovp-enroll >/dev/null 2>&1; then
  fail "$c: rendering must fail when the hub is disabled and agent.hubUrl is empty"
fi
```

- [ ] **Step 2: 运行测试确认失败**

Run: `bash packaging/helm/test.sh; echo "exit=$?"`

Expected: 任务 2 的六个用例照常通过，然后：

```
helm-test: FAIL: agent: want 1 x DaemonSet, got 0
exit=1
```

（如果先在 kubeconform 一步失败并提示 `agent: kubeconform rejected the manifests`，同样算预期的失败——此时还没有任何采集端模板。）

- [ ] **Step 3: 追加默认值**

在 `packaging/helm/omniviewplus/values.yaml` 末尾追加：

```yaml

agent:
  # -- Run the agent on every node. Needs an enrollment token, which you create
  # in the hub's web panel first, so this is off for the first install.
  enabled: false
  image:
    repository: ghcr.io/tsix2019/omniviewplus-agent
    # -- Image tag. Empty means the chart's appVersion.
    tag: ""
    pullPolicy: IfNotPresent
  # -- Hub address. Empty means the hub deployed by this release (its Service
  # inside the cluster). Required when hub.enabled is false.
  hubUrl: ""
  # -- Name of an existing Secret that holds the enrollment token (recommended).
  existingSecret: ""
  # -- Key inside the Secret that holds the token.
  secretKey: enroll-token
  # -- Enrollment token. The chart stores it in a Secret of its own.
  # Prefer existingSecret so that the token does not end up in your values file.
  enrollToken: ""
  state:
    # -- Directory on the node that keeps the agent's identity and device token,
    # so that a node stays the same device when its pod is recreated.
    # Empty uses an emptyDir: every new pod then enrolls as a new device.
    hostPath: /var/lib/ovp-agent
  # -- Where the agent finds the node's /proc, /sys and /etc inside the container.
  # They match the read-only host mounts of the DaemonSet; change both together.
  hostEnv:
    HOST_PROC: /host/proc
    HOST_SYS: /host/sys
    HOST_ETC: /host/root/etc
  # -- Extra environment variables, e.g. [{name: OVP_COLLECTORS, value: "all,-diskio"}].
  extraEnv: []
  # -- Security context of the agent container. The defaults are enough for the
  # host, disk, disk I/O and network collectors.
  securityContext:
    runAsNonRoot: true
    runAsUser: 10001
    runAsGroup: 10001
    allowPrivilegeEscalation: false
    readOnlyRootFilesystem: true
    capabilities:
      drop:
        - ALL
  resources: {}
  podAnnotations: {}
  nodeSelector: {}
  # -- Tolerations of the agent pods. To also run on control-plane and other
  # tainted nodes use: [{operator: Exists}].
  tolerations: []
```

- [ ] **Step 4: 追加助手**

在 `packaging/helm/omniviewplus/templates/_helpers.tpl` 末尾追加：

```yaml

{{/*
Name of the Secret that holds the agent's enrollment token.
*/}}
{{- define "omniviewplus.agent.secretName" -}}
{{- .Values.agent.existingSecret | default (printf "%s-agent" (include "omniviewplus.fullname" .)) }}
{{- end }}

{{/*
Hub address the agent connects to.
*/}}
{{- define "omniviewplus.agent.hubUrl" -}}
{{- if .Values.agent.hubUrl }}
{{- .Values.agent.hubUrl }}
{{- else if .Values.hub.enabled }}
{{- printf "http://%s-hub.%s.svc:%d" (include "omniviewplus.fullname" .) .Release.Namespace (int .Values.hub.service.port) }}
{{- else }}
{{- fail "agent.hubUrl is required when hub.enabled is false" }}
{{- end }}
{{- end }}
```

- [ ] **Step 5: 写 Secret 与 DaemonSet**

创建 `packaging/helm/omniviewplus/templates/agent-secret.yaml`：

```yaml
{{- if and .Values.agent.enabled (not .Values.agent.existingSecret) }}
apiVersion: v1
kind: Secret
metadata:
  name: {{ include "omniviewplus.fullname" . }}-agent
  labels:
    {{- include "omniviewplus.labels" . | nindent 4 }}
    app.kubernetes.io/component: agent
type: Opaque
stringData:
  {{ .Values.agent.secretKey }}: {{ .Values.agent.enrollToken | quote }}
{{- end }}
```

创建 `packaging/helm/omniviewplus/templates/agent-daemonset.yaml`：

```yaml
{{- if .Values.agent.enabled }}
{{- if and (not .Values.agent.enrollToken) (not .Values.agent.existingSecret) }}
{{- fail "agent.enabled needs an enrollment token: set agent.existingSecret (recommended) or agent.enrollToken" }}
{{- end }}
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: {{ include "omniviewplus.fullname" . }}-agent
  labels:
    {{- include "omniviewplus.labels" . | nindent 4 }}
    app.kubernetes.io/component: agent
spec:
  selector:
    matchLabels:
      {{- include "omniviewplus.selectorLabels" . | nindent 6 }}
      app.kubernetes.io/component: agent
  updateStrategy:
    type: RollingUpdate
  template:
    metadata:
      labels:
        {{- include "omniviewplus.selectorLabels" . | nindent 8 }}
        app.kubernetes.io/component: agent
      {{- if or (not .Values.agent.existingSecret) .Values.agent.podAnnotations }}
      annotations:
        {{- if not .Values.agent.existingSecret }}
        # Restart the pods when the chart-managed token changes.
        checksum/enroll-token: {{ .Values.agent.enrollToken | sha256sum | quote }}
        {{- end }}
        {{- with .Values.agent.podAnnotations }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
      {{- end }}
    spec:
      automountServiceAccountToken: false
      # Network metrics and probes are about the node itself.
      hostNetwork: true
      # Process probes see the node's processes.
      hostPID: true
      # Still resolve the hub's Service name while on the host network.
      dnsPolicy: ClusterFirstWithHostNet
      {{- with .Values.imagePullSecrets }}
      imagePullSecrets:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- if .Values.agent.state.hostPath }}
      initContainers:
        # The kubelet creates the hostPath directory as root; hand it to the
        # unprivileged user the agent runs as.
        - name: state-dir
          image: "{{ .Values.agent.image.repository }}:{{ .Values.agent.image.tag | default .Chart.AppVersion }}"
          imagePullPolicy: {{ .Values.agent.image.pullPolicy }}
          command:
            - /bin/sh
            - -c
            - chmod 0700 /var/lib/ovp-agent && chown 10001:10001 /var/lib/ovp-agent
          securityContext:
            runAsUser: 0
            runAsNonRoot: false
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop:
                - ALL
              add:
                - CHOWN
                - FOWNER
          volumeMounts:
            - name: state
              mountPath: /var/lib/ovp-agent
      {{- end }}
      containers:
        - name: agent
          image: "{{ .Values.agent.image.repository }}:{{ .Values.agent.image.tag | default .Chart.AppVersion }}"
          imagePullPolicy: {{ .Values.agent.image.pullPolicy }}
          env:
            - name: OVP_HUB
              value: {{ include "omniviewplus.agent.hubUrl" . | quote }}
            - name: OVP_ENROLL_TOKEN
              valueFrom:
                secretKeyRef:
                  name: {{ include "omniviewplus.agent.secretName" . }}
                  key: {{ .Values.agent.secretKey }}
            {{- range $name, $value := .Values.agent.hostEnv }}
            - name: {{ $name }}
              value: {{ $value | quote }}
            {{- end }}
            {{- with .Values.agent.extraEnv }}
            {{- toYaml . | nindent 12 }}
            {{- end }}
          securityContext:
            {{- toYaml .Values.agent.securityContext | nindent 12 }}
          {{- with .Values.agent.resources }}
          resources:
            {{- toYaml . | nindent 12 }}
          {{- end }}
          volumeMounts:
            - name: proc
              mountPath: /host/proc
              readOnly: true
            - name: sys
              mountPath: /host/sys
              readOnly: true
            - name: root
              mountPath: /host/root
              readOnly: true
              mountPropagation: HostToContainer
            - name: state
              mountPath: /var/lib/ovp-agent
      volumes:
        - name: proc
          hostPath:
            path: /proc
        - name: sys
          hostPath:
            path: /sys
        - name: root
          hostPath:
            path: /
        - name: state
          {{- if .Values.agent.state.hostPath }}
          hostPath:
            path: {{ .Values.agent.state.hostPath }}
            type: DirectoryOrCreate
          {{- else }}
          emptyDir: {}
          {{- end }}
      {{- with .Values.agent.nodeSelector }}
      nodeSelector:
        {{- toYaml . | nindent 8 }}
      {{- end }}
      {{- with .Values.agent.tolerations }}
      tolerations:
        {{- toYaml . | nindent 8 }}
      {{- end }}
{{- end }}
```

- [ ] **Step 6: 写测试用的取值文件并追加提示**

创建 `packaging/helm/omniviewplus/ci/agent-values.yaml`：

```yaml
# Used by packaging/helm/test.sh: list- and map-valued settings of the agent.
agent:
  enabled: true
  existingSecret: ovp-enroll
  tolerations:
    - operator: Exists
  nodeSelector:
    kubernetes.io/os: linux
  resources:
    limits:
      memory: 64Mi
```

在 `packaging/helm/omniviewplus/templates/NOTES.txt` 末尾追加：

```
{{- if .Values.agent.enabled }}

The agent runs on every node as DaemonSet {{ include "omniviewplus.fullname" . }}-agent and reports to
{{ include "omniviewplus.agent.hubUrl" . }}. Nodes appear in the overview about 30 seconds after
their pod starts. The agent pods use the host network, the host PID namespace
and read-only host mounts, so the namespace must allow privileged pods.
{{- else if .Values.hub.enabled }}

3. To monitor the nodes of this cluster, create an enrollment token in the web
   panel (Settings, Devices) with at least one use per node, then:

     kubectl -n {{ .Release.Namespace }} create secret generic ovp-enroll --from-literal=enroll-token=<token>
     helm upgrade {{ .Release.Name }} oci://ghcr.io/tsix2019/charts/omniviewplus -n {{ .Release.Namespace }} --reuse-values --version {{ .Chart.Version }} --set agent.enabled=true --set agent.existingSecret=ovp-enroll
{{- end }}
```

- [ ] **Step 7: 运行测试确认通过**

Run: `bash packaging/helm/test.sh; echo "exit=$?"`

Expected: 全部用例的 kubeconform 汇总都是 `Invalid: 0, Errors: 0`（`agent` 用例为 4 个资源：StatefulSet、Service、Secret、DaemonSet）；最后：

```
helm-test: OK
exit=0
```

`agent` 用例里「恰好 3 个 `readOnly: true`」的断言如果得到 4：`readOnlyRootFilesystem: true` 不含 `readOnly: true` 这个子串，所以不是它；检查是否误把状态目录也标成了只读。

再看一眼安装后提示是否通顺：

Run: `helm install ovp packaging/helm/omniviewplus --namespace monitoring --dry-run=client | sed -n '/^NOTES:/,$p'`

Expected: 打印三条编号的提示，第 3 条里的 `helm upgrade` 命令带 `--set agent.enabled=true --set agent.existingSecret=ovp-enroll`。（`--dry-run=client` 不访问集群。若所用 Helm 版本在没有 kubeconfig 时拒绝执行，跳过这一步，在任务 11 的真实集群验证里看。）

- [ ] **Step 8: 提交**

```bash
git add packaging/helm
git commit -m "feat(helm): add the agent DaemonSet with host access and a token Secret"
```

---

### Task 4: 识别包管理器安装（`internal/installtype`）与升级提示

**背景。** 第 1 期规格第 13 节规定「环境变量 `OVP_INSTALL_TYPE` 优先（Docker 镜像设为 `docker`，各平台包设为 `package`），否则为 `binary`」。OpenWrt、NAS 的包和 Proxmox 脚本都有自己的服务定义，可以在那里设置环境变量。Homebrew、Scoop、WinGet 不行：它们只把可执行文件放到某个目录，用户直接在终端里运行，没有任何地方能给它设环境变量。所以二进制要自己认出来。做法分两层，环境变量仍然最优先：

| 顺序 | 依据 | 结果 |
|---|---|---|
| 1 | `OVP_INSTALL_TYPE` 为 `docker` 或 `package` | 取该值 |
| 2 | 可执行文件旁有标记文件 `<可执行文件>.managed-by`，内容是已知的包管理器名 | `package` |
| 3 | 可执行文件（解析符号链接后）的路径符合某个包管理器的目录结构 | `package` |
| 4 | 以上都不是 | `binary` |

各包管理器的目录结构（第 3 层）：

| 包管理器 | 可执行文件所在位置 | 匹配规则 |
|---|---|---|
| Homebrew（cask） | `<prefix>/Caskroom/ovp-agent/<版本>/ovp-agent`；`<prefix>` 为 `/opt/homebrew`、`/usr/local` 或 `/home/linuxbrew/.linuxbrew`，`<prefix>/bin/ovp-agent` 是指向它的符号链接 | 路径含 `/Caskroom/` 或 `/Cellar/`（区分大小写） |
| Scoop | `<scoop 根>\apps\ovp-agent\<版本或 current>\ovp-agent.exe`；用户级根目录 `%USERPROFILE%\scoop`，全局 `%ProgramData%\scoop` | 路径含 `\scoop\apps\`（不分大小写） |
| WinGet（便携包） | 用户级 `%LOCALAPPDATA%\Microsoft\WinGet\Packages\<包标识>_<源>\ovp-agent.exe`，机器级 `%ProgramFiles%\WinGet\Packages\…`；`…\WinGet\Links\ovp-agent.exe` 是指向它的符号链接 | 路径含 `\winget\packages\` 或 `\winget\links\`（不分大小写） |

第 2 层的标记文件是给服务用的：`ovp-agent install` 会把自己复制到服务专用的位置（Windows 上是 `%ProgramFiles%\OmniViewPlus\agent\`，因为 LocalService 读不了用户目录下的 Scoop/WinGet 文件），复制之后路径就不再带包管理器的特征了。任务 5 让 `install` 在复制的同时写下标记文件，服务进程据此仍然知道自己归包管理器管。

**未确认：** 上表 WinGet 与 Scoop 的目录来自这两个工具的公开文档和常见安装的实际路径，没有在写计划时逐一实测。任务 11 的真机清单里有核对项；路径规则集中在 `ManagerFromPath` 一个函数里，届时如有出入只改这一处和它的测试表。

**Files:**
- Create: `internal/installtype/manager.go`
- Test: `internal/installtype/manager_test.go`
- Modify: `internal/installtype/installtype.go`（`Detect` 一个函数）
- Modify: `internal/updatecmd/updatecmd.go`（`Options` 加一个字段，`Run` 改一个分支）
- Modify: `internal/updatecmd/updatecmd_test.go`（追加一个测试）
- Modify: `agent/cmd/ovp-agent` 中 `runUpdate` 所在的文件（任务 0 Step 5 找到的那个）
- Modify: `agent/cmd/ovp-agent` 中调用 `config.InstallType(` 的文件（若任务 0 Step 5 发现有）

**Interfaces:**
- Consumes（第 1 期计划 7）:
  ```go
  // internal/installtype
  const Binary, Docker, Package = "binary", "docker", "package"
  func FromEnv(v string) string // docker/package (case-insensitive, trimmed) or binary
  func Detect() string          // 改动前：FromEnv(os.Getenv("OVP_INSTALL_TYPE"))
  // internal/updatecmd
  type Options struct { Binary, Current string; CheckOnly, Enabled bool; InstallType string; /* … */ Out io.Writer; /* … */ }
  func Run(ctx context.Context, o Options) int
  // internal/updatecmd 的测试助手：newEnv(t, current) *env；e.opts；e.run()；e.wantOutput(t, parts...)；e.replaced
  ```
- Produces（任务 5 与文档依赖这些名字）:
  ```go
  // internal/installtype
  const (
      ManagerHomebrew = "homebrew"
      ManagerScoop    = "scoop"
      ManagerWinGet   = "winget"
      MarkerSuffix    = ".managed-by"
  )
  func ManagerFromPath(exe string) string       // "" when the path belongs to no package manager
  func ReadMarker(exe string) string            // manager recorded in exe+MarkerSuffix, or ""
  func WriteMarker(exe, manager string) error   // manager "" removes the file
  func ManagerOf(exe string) string             // ReadMarker, then ManagerFromPath
  func DetectManager() string                   // ManagerOf(the running executable, symlinks resolved)
  func UpgradeCommand(manager, binary string) string // e.g. "scoop update ovp-agent"; "" when unknown
  func Detect() string                          // 改动后：环境变量 → 包管理器 → binary
  // internal/updatecmd
  type Options struct { /* …原有字段… */ UpgradeHint string }
  ```
  `ovp-agent update` 在包管理器安装下的输出：
  ```
  This ovp-agent was installed by a package manager. Upgrade it with:
    scoop update ovp-agent
  ```
  三个包管理器对应的命令：`brew upgrade --cask ovp-agent`、`scoop update ovp-agent`、`winget upgrade --id tsix2019.OmniViewPlusAgent`。

- [ ] **Step 1: 写失败的测试**

创建 `internal/installtype/manager_test.go`：

```go
package installtype

import (
	"os"
	"path/filepath"
	"testing"
)

func withExecutable(t *testing.T, path string) {
	t.Helper()
	old := executable
	executable = func() (string, error) { return path, nil }
	t.Cleanup(func() { executable = old })
}

func TestManagerFromPath(t *testing.T) {
	for exe, want := range map[string]string{
		"/opt/homebrew/Caskroom/ovp-agent/0.3.0/ovp-agent":              ManagerHomebrew,
		"/usr/local/Caskroom/ovp-agent/0.3.0/ovp-agent":                 ManagerHomebrew,
		"/home/linuxbrew/.linuxbrew/Caskroom/ovp-agent/0.3.0/ovp-agent": ManagerHomebrew,
		"/opt/homebrew/Cellar/ovp-agent/0.3.0/bin/ovp-agent":            ManagerHomebrew,
		`C:\Users\me\scoop\apps\ovp-agent\0.3.0\ovp-agent.exe`:          ManagerScoop,
		`C:\ProgramData\scoop\apps\ovp-agent\current\ovp-agent.exe`:     ManagerScoop,
		`D:\Scoop\Apps\ovp-agent\current\ovp-agent.exe`:                 ManagerScoop,
		`C:\Users\me\AppData\Local\Microsoft\WinGet\Packages\tsix2019.OmniViewPlusAgent_Microsoft.Winget.Source_8wekyb3d8bbwe\ovp-agent.exe`: ManagerWinGet,
		`C:\Program Files\WinGet\Packages\tsix2019.OmniViewPlusAgent_Microsoft.Winget.Source_8wekyb3d8bbwe\ovp-agent.exe`:                   ManagerWinGet,
		`C:\Users\me\AppData\Local\Microsoft\WinGet\Links\ovp-agent.exe`: ManagerWinGet,

		"/opt/ovp-agent/ovp-agent":                          "",
		"/usr/local/bin/ovp-agent":                          "",
		"/usr/bin/ovp-agent":                                "",
		`C:\Program Files\OmniViewPlus\agent\ovp-agent.exe`: "",
		"/home/me/cellar/ovp-agent":                         "", // Homebrew directories are matched case-sensitively
		"":                                                  "",
	} {
		if got := ManagerFromPath(exe); got != want {
			t.Errorf("ManagerFromPath(%q) = %q, want %q", exe, got, want)
		}
	}
}

func TestMarkerRoundTrip(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "ovp-agent")
	if got := ReadMarker(exe); got != "" {
		t.Errorf("no marker yet, ReadMarker = %q", got)
	}
	if err := WriteMarker(exe, ManagerScoop); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe + MarkerSuffix)
	if err != nil || string(b) != "scoop\n" {
		t.Fatalf("marker file = %q, %v", b, err)
	}
	if got := ReadMarker(exe); got != ManagerScoop {
		t.Errorf("ReadMarker = %q, want scoop", got)
	}
	if got := ManagerOf(exe); got != ManagerScoop {
		t.Errorf("ManagerOf = %q, want scoop (the marker)", got)
	}
	// An empty manager removes the record; doing it twice is not an error.
	for range 2 {
		if err := WriteMarker(exe, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(exe + MarkerSuffix); !os.IsNotExist(err) {
		t.Errorf("marker file should be gone: %v", err)
	}
}

func TestMarkerRejectsUnknownManagers(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "ovp-agent")
	if err := WriteMarker(exe, "apt"); err == nil {
		t.Error("WriteMarker must reject a manager it does not know")
	}
	if err := os.WriteFile(exe+MarkerSuffix, []byte("apt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ReadMarker(exe); got != "" {
		t.Errorf("ReadMarker = %q for an unknown manager, want empty", got)
	}
}

func TestManagerOfPrefersMarkerOverPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Caskroom", "ovp-agent", "0.3.0")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "ovp-agent")
	if got := ManagerOf(exe); got != ManagerHomebrew {
		t.Errorf("ManagerOf = %q, want homebrew (the path)", got)
	}
	if err := WriteMarker(exe, ManagerWinGet); err != nil {
		t.Fatal(err)
	}
	if got := ManagerOf(exe); got != ManagerWinGet {
		t.Errorf("ManagerOf = %q, want winget (the marker)", got)
	}
}

func TestDetectFallsBackToThePackageManager(t *testing.T) {
	t.Setenv("OVP_INSTALL_TYPE", "")

	withExecutable(t, "/opt/homebrew/Caskroom/ovp-agent/0.3.0/ovp-agent")
	if got := Detect(); got != Package {
		t.Errorf("Detect() = %q for a Homebrew path, want package", got)
	}
	if got := DetectManager(); got != ManagerHomebrew {
		t.Errorf("DetectManager() = %q, want homebrew", got)
	}

	plain := filepath.Join(t.TempDir(), "ovp-agent")
	withExecutable(t, plain)
	if got := Detect(); got != Binary {
		t.Errorf("Detect() = %q for a plain path, want binary", got)
	}
	if got := DetectManager(); got != "" {
		t.Errorf("DetectManager() = %q, want empty", got)
	}

	// The copy that "ovp-agent install" makes for the service carries a marker.
	if err := WriteMarker(plain, ManagerScoop); err != nil {
		t.Fatal(err)
	}
	if got := Detect(); got != Package {
		t.Errorf("Detect() = %q with a marker next to the executable, want package", got)
	}
}

func TestEnvironmentWinsOverThePackageManager(t *testing.T) {
	withExecutable(t, "/opt/homebrew/Caskroom/ovp-agent/0.3.0/ovp-agent")
	t.Setenv("OVP_INSTALL_TYPE", "docker")
	if got := Detect(); got != Docker {
		t.Errorf("Detect() = %q, want docker", got)
	}
}

func TestUpgradeCommand(t *testing.T) {
	for _, c := range []struct{ manager, binary, want string }{
		{ManagerHomebrew, "ovp-agent", "brew upgrade --cask ovp-agent"},
		{ManagerScoop, "ovp-agent", "scoop update ovp-agent"},
		{ManagerWinGet, "ovp-agent", "winget upgrade --id tsix2019.OmniViewPlusAgent"},
		{ManagerWinGet, "ovp-hub", ""}, // the hub is not published to WinGet
		{"", "ovp-agent", ""},
		{"apt", "ovp-agent", ""},
	} {
		if got := UpgradeCommand(c.manager, c.binary); got != c.want {
			t.Errorf("UpgradeCommand(%q, %q) = %q, want %q", c.manager, c.binary, got, c.want)
		}
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `go test ./internal/installtype/`

Expected: 编译失败，`undefined: executable`、`undefined: ManagerHomebrew`、`undefined: ManagerFromPath`、`undefined: WriteMarker` 等。

- [ ] **Step 3: 写实现**

创建 `internal/installtype/manager.go`：

```go
package installtype

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Package managers that install the release archives without any place to
// set OVP_INSTALL_TYPE. They are recognised by where they put the binary.
const (
	ManagerHomebrew = "homebrew"
	ManagerScoop    = "scoop"
	ManagerWinGet   = "winget"
)

// MarkerSuffix is appended to the path of an executable to name the file
// that records which package manager the executable was copied from.
// "ovp-agent install" writes it next to the copy the service runs.
const MarkerSuffix = ".managed-by"

// wingetIDs maps a binary to its WinGet package identifier.
var wingetIDs = map[string]string{"ovp-agent": "tsix2019.OmniViewPlusAgent"}

// executable returns the running binary with symlinks resolved. Tests replace it.
var executable = func() (string, error) {
	p, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	return p, nil
}

func known(manager string) bool {
	return manager == ManagerHomebrew || manager == ManagerScoop || manager == ManagerWinGet
}

// ManagerFromPath recognises the directory layout of a package manager in
// the path of an executable (with its symlinks resolved). It returns "" for
// any other path.
func ManagerFromPath(exe string) string {
	p := strings.ReplaceAll(exe, `\`, "/")
	// <prefix>/Caskroom/<cask>/<version>/ and <prefix>/Cellar/<formula>/<version>/bin/
	if strings.Contains(p, "/Caskroom/") || strings.Contains(p, "/Cellar/") {
		return ManagerHomebrew
	}
	lower := strings.ToLower(p)
	switch {
	// <scoop root>\apps\<app>\<version or "current">\
	case strings.Contains(lower, "/scoop/apps/"):
		return ManagerScoop
	// ...\WinGet\Packages\<id>_<source>\ and the ...\WinGet\Links\ symlinks
	case strings.Contains(lower, "/winget/packages/"), strings.Contains(lower, "/winget/links/"):
		return ManagerWinGet
	}
	return ""
}

// ReadMarker returns the package manager recorded next to exe, or "" when
// there is no record or it names a manager this build does not know.
func ReadMarker(exe string) string {
	b, err := os.ReadFile(exe + MarkerSuffix)
	if err != nil {
		return ""
	}
	if m := strings.TrimSpace(string(b)); known(m) {
		return m
	}
	return ""
}

// WriteMarker records next to exe that it was copied from the given package
// manager. An empty manager removes the record.
func WriteMarker(exe, manager string) error {
	path := exe + MarkerSuffix
	if manager == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if !known(manager) {
		return fmt.Errorf("installtype: unknown package manager %q", manager)
	}
	return os.WriteFile(path, []byte(manager+"\n"), 0o644)
}

// ManagerOf returns the package manager that owns exe: the one recorded next
// to it, otherwise the one its path belongs to, otherwise "".
func ManagerOf(exe string) string {
	if m := ReadMarker(exe); m != "" {
		return m
	}
	return ManagerFromPath(exe)
}

// DetectManager returns the package manager that owns the running binary.
func DetectManager() string {
	exe, err := executable()
	if err != nil {
		return ""
	}
	return ManagerOf(exe)
}

// UpgradeCommand returns the command that upgrades binary with the given
// package manager, or "" when there is none to suggest.
func UpgradeCommand(manager, binary string) string {
	switch manager {
	case ManagerHomebrew:
		return "brew upgrade --cask " + binary
	case ManagerScoop:
		return "scoop update " + binary
	case ManagerWinGet:
		if id := wingetIDs[binary]; id != "" {
			return "winget upgrade --id " + id
		}
	}
	return ""
}
```

在 `internal/installtype/installtype.go` 中，把 `Detect` 函数（连同它上方的注释）整个替换为：

```go
// Detect returns the install type of the running process. OVP_INSTALL_TYPE
// wins (Docker images and platform packages set it). Package managers that
// cannot set an environment variable are recognised by where the binary
// lives; see DetectManager.
func Detect() string {
	if t := FromEnv(os.Getenv("OVP_INSTALL_TYPE")); t != Binary {
		return t
	}
	if DetectManager() != "" {
		return Package
	}
	return Binary
}
```

同时把该文件开头的包注释改为：

```go
// Package installtype tells how this binary was installed. Managed installs
// (Docker images, platform packages, package managers) never replace themselves.
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./internal/installtype/`

Expected: `ok  	github.com/tsix2019/omniviewplus/internal/installtype`（第 1 期已有的 `TestFromEnv`、`TestDetectReadsEnvironment` 也仍然通过：测试进程的可执行文件在临时构建目录里，不属于任何包管理器）。

- [ ] **Step 5: 让 `update` 命令打印升级命令（先写测试）**

在 `internal/updatecmd/updatecmd_test.go` 末尾追加：

```go
func TestPackageInstallPrintsTheUpgradeCommand(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.opts.Binary = "ovp-agent"
	e.opts.InstallType = "package"
	e.opts.UpgradeHint = "scoop update ovp-agent"
	if code := e.run(); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	e.wantOutput(t, "Latest version:  0.2.0",
		"This ovp-agent was installed by a package manager. Upgrade it with:\n  scoop update ovp-agent\n")
	if len(e.replaced) != 0 || len(e.gh.Requests()) != 1 {
		t.Error("a package-managed install must not download or replace anything")
	}
}

// "update --check" on a managed install must not suggest "ovp-agent update",
// which would only print the guidance again.
func TestManagedInstallCheckOnlyPrintsTheGuidance(t *testing.T) {
	for typ, want := range map[string]string{
		"docker":  "docker pull ghcr.io/tsix2019/omniviewplus-agent:0.2.0",
		"package": "Upgrade it with:\n  scoop update ovp-agent\n",
	} {
		e := newEnv(t, "0.1.0")
		e.opts.Binary = "ovp-agent"
		e.opts.CheckOnly = true
		e.opts.InstallType = typ
		e.opts.UpgradeHint = "scoop update ovp-agent"
		if code := e.run(); code != 0 {
			t.Errorf("%s: exit %d, want 0", typ, code)
		}
		e.wantOutput(t, "Latest version:  0.2.0", want)
		if strings.Contains(e.out.String(), "Run `ovp-agent update`") {
			t.Errorf("%s: --check must not suggest the self-upgrade:\n%s", typ, e.out.String())
		}
		if len(e.replaced) != 0 || len(e.gh.Requests()) != 1 {
			t.Errorf("%s: --check must not download or replace anything", typ)
		}
	}
}
```

`e.out` 是第 1 期 `newEnv` 里接收输出的缓冲区（`wantOutput` 就读它），测试文件已经导入 `strings`。

第二个测试修的是第 1 期留下的顺序问题：第 1 期 `Run` 的 `switch` 里 `case o.CheckOnly:`（打印 ``Run `<binary> update` to upgrade.``）排在 Docker 和包管理器两个分支前面，于是 `ovp-agent update --check` 在 Homebrew/Scoop/WinGet 安装下会建议执行一个并不会升级的命令。本计划的文档和真机清单都以 `update --check` 打印包管理器命令为准，所以把这个分支限定在 `binary` 安装上。

Run: `go test ./internal/updatecmd/ -run 'TestPackageInstallPrintsTheUpgradeCommand|TestManagedInstallCheckOnlyPrintsTheGuidance'`

Expected: 编译失败，`e.opts.UpgradeHint undefined (type Options has no field or method UpgradeHint)`。

在 `internal/updatecmd/updatecmd.go` 的 `Options` 结构体里，`InstallType` 字段的下一行加入：

```go
	UpgradeHint string // command that upgrades a package-managed install; may be empty
```

把 `Run` 中的这个分支：

```go
	case o.CheckOnly:
		fmt.Fprintf(o.Out, "Run `%s update` to upgrade.\n", o.Binary)
		return 0
```

替换为（Docker 与包管理器安装继续往下走，进入各自打印升级指引的分支，那两个分支都不下载、不替换）：

```go
	case o.CheckOnly && o.InstallType != installtype.Docker && o.InstallType != installtype.Package:
		fmt.Fprintf(o.Out, "Run `%s update` to upgrade.\n", o.Binary)
		return 0
```

再把 `Run` 中的这个分支：

```go
	case o.InstallType == installtype.Package:
		fmt.Fprintf(o.Out, "This %s was installed by a package manager. Upgrade it with that package manager.\n", o.Binary)
		return 0
```

替换为：

```go
	case o.InstallType == installtype.Package:
		if o.UpgradeHint != "" {
			fmt.Fprintf(o.Out, "This %s was installed by a package manager. Upgrade it with:\n  %s\n", o.Binary, o.UpgradeHint)
		} else {
			fmt.Fprintf(o.Out, "This %s was installed by a package manager. Upgrade it with that package manager.\n", o.Binary)
		}
		return 0
```

Run: `go test ./internal/updatecmd/`

Expected: `ok  	github.com/tsix2019/omniviewplus/internal/updatecmd`（包括第 1 期的 `TestManagedInstallsOnlyPrintGuidance`，它只要求输出里有 `package manager`）。

- [ ] **Step 6: 接入采集端**

在 `agent/cmd/ovp-agent` 的 `runUpdate` 里（任务 0 Step 5 找到的文件），给传入 `updatecmd.Run` 的 `updatecmd.Options` 字面量在 `InstallType: installtype.Detect(),` 的下一行加入：

```go
		UpgradeHint: installtype.UpgradeCommand(installtype.DetectManager(), "ovp-agent"),
```

服务端的 `runUpdate` 不改：服务端不通过包管理器发布（见文末「规格澄清」第 3 条），`UpgradeHint` 留空时输出与原来相同。

如果任务 0 Step 5 的第二条命令有输出（采集端还在调用 `config.InstallType(os.Getenv)`）：把 `agent/cmd/ovp-agent` 下非测试文件里的每一处 `config.InstallType(os.Getenv)` 改为 `installtype.Detect()`，并在该文件的 import 中加入 `"github.com/tsix2019/omniviewplus/internal/installtype"`。`agent/config` 包里的 `InstallType` 函数及其测试保持原样（它不认识包管理器，只是不再被主程序调用）。这样采集端在握手消息 `Hello.install_type` 里上报的就是包含包管理器判定的结果，服务端据此拒绝向它推送升级。

Run:

```bash
go build ./agent/cmd/ovp-agent/ && go vet ./agent/cmd/ovp-agent/ ./internal/installtype/ ./internal/updatecmd/
go test ./agent/cmd/ovp-agent/ ./internal/installtype/ ./internal/updatecmd/
grep -rn 'config\.InstallType(' agent/cmd --include='*.go' | grep -v _test.go || echo "no direct callers left"
```

Expected: 构建与 `vet` 无输出；三个包的测试都是 `ok`；最后一行输出 `no direct callers left`。

- [ ] **Step 7: 提交**

```bash
git add internal/installtype internal/updatecmd agent/cmd/ovp-agent
git commit -m "feat(installtype): recognise Homebrew, Scoop and WinGet installs and print their upgrade command"
```

---

### Task 5: `ovp-agent install` 在服务副本旁记录包管理器

**背景。** `ovp-agent install` 会把正在运行的可执行文件复制到服务专用的位置（第 1 期规格 7.7）。从 Scoop、WinGet、Homebrew 目录里运行它时，复制出去的那一份路径不再带包管理器的特征，任务 4 的路径判定就失效了，服务会把自己当成 `binary` 安装并接受自升级——与「平台包不自升级」相违。本任务让 `install` 在复制的同时写下任务 4 定义的标记文件。

另有一个要避开的冲突：Intel Mac 上 Homebrew 的前缀是 `/usr/local`，它把 `ovp-agent` 链接到 `/usr/local/bin/ovp-agent`——正是 launchd 服务的二进制位置。此时不能用副本覆盖 Homebrew 的链接（否则下次 `brew upgrade` 会因为目标被占而失败），而是让服务直接运行这个链接；卸载服务时也不能删它。

**Files:**
- Modify: `agent/cmd/ovp-agent/service_unix.go`
- Modify: `agent/cmd/ovp-agent/service_unix_test.go`（追加测试）
- Modify: `agent/cmd/ovp-agent/service_windows.go`

**Interfaces:**
- Consumes:
  ```go
  // 任务 4（internal/installtype）
  const MarkerSuffix = ".managed-by"
  const ManagerHomebrew = "homebrew"
  func ManagerFromPath(exe string) string
  func ManagerOf(exe string) string
  func WriteMarker(exe, manager string) error // manager "" removes the file
  // 第 1 期计划 2（agent/cmd/ovp-agent，package main）
  type system struct { root, goos string; euid int; run func(name string, args ...string) error; has func(name string) bool }
  func (s *system) path(p string) string                          // filepath.Join(s.root, p)
  func (s *system) install(cfg *config.Config, exe string) (string, error)
  func (s *system) uninstall() (string, error)
  func (s *system) placeBinary(exe, dst string) error
  func (s *system) removeBinary(mgr string) error
  func binaryPath(mgr string) string
  const localBinPath = "/usr/local/bin/ovp-agent"; ownedBinPath = "/opt/ovp-agent/ovp-agent"
  const mgrSystemd, mgrOpenRC = "systemd", "openrc"
  // 测试助手：fakeSystem(t, goos, tools, markers...) (*system, *recorder)；testConfig()；readFile(t, s, p)；testExe
  // service_windows.go：installWindowsService(cfg, exe)、uninstallWindowsService()、placeBinary(exe, dst)、windowsBinaryPath(programFiles)
  ```
- Produces:
  - `install` 之后，服务二进制旁存在 `<二进制>.managed-by`（内容为包管理器名加换行），当且仅当 `install` 是从包管理器安装的可执行文件、或从另一份带标记的副本运行的。从普通下载的二进制重新 `install` 会删掉标记，自升级随之恢复。
  - `func (s *system) managedLink(p string) bool`：`p` 是指向包管理器目录的符号链接时为真。
  - `uninstall` 删除标记文件；不删除包管理器的链接。

- [ ] **Step 1: 写失败的测试**

在 `agent/cmd/ovp-agent/service_unix_test.go` 的 import 中加入 `"github.com/tsix2019/omniviewplus/internal/installtype"`，并在文件末尾追加：

```go
// putExe writes a fake agent binary at an absolute path inside the fake root.
func putExe(t *testing.T, s *system, p string) {
	t.Helper()
	full := s.path(p)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte("agent binary"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// Installed from a Homebrew directory, the service copy remembers who owns it.
func TestInstallFromPackageManagerRecordsIt(t *testing.T) {
	s, _ := fakeSystem(t, "darwin", nil)
	const cask = "/opt/homebrew/Caskroom/ovp-agent/0.3.0/ovp-agent"
	putExe(t, s, cask)
	if _, err := s.install(testConfig(), cask); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, s, localBinPath); got != "agent binary" {
		t.Errorf("service binary = %q", got)
	}
	if got := readFile(t, s, localBinPath+installtype.MarkerSuffix); got != "homebrew\n" {
		t.Errorf("marker = %q, want homebrew", got)
	}
}

// Reinstalling from the service copy keeps the record; reinstalling from a
// plain download removes it, which turns the self-upgrade back on.
func TestReinstallKeepsOrClearsTheRecord(t *testing.T) {
	s, rec := fakeSystem(t, "linux", []string{"useradd"}, "run/systemd/system")
	rec.userExists = true
	const cask = "/home/linuxbrew/.linuxbrew/Caskroom/ovp-agent/0.3.0/ovp-agent"
	putExe(t, s, cask)
	marker := s.path(ownedBinPath + installtype.MarkerSuffix)

	if _, err := s.install(testConfig(), cask); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "homebrew\n" {
		t.Fatalf("after installing from Homebrew: marker = %q, %v", b, err)
	}

	if _, err := s.install(testConfig(), ownedBinPath); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(marker); err != nil || string(b) != "homebrew\n" {
		t.Errorf("after reinstalling from the service copy: marker = %q, %v", b, err)
	}

	if _, err := s.install(testConfig(), testExe); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Errorf("after installing a plain download the marker must be gone: %v", err)
	}
}

// On Intel Macs Homebrew links its binary to /usr/local/bin/ovp-agent, the
// very path the launchd service runs. The link must survive install and uninstall.
func TestInstallAndUninstallLeaveTheHomebrewLinkAlone(t *testing.T) {
	s, _ := fakeSystem(t, "darwin", nil)
	const cask = "/usr/local/Caskroom/ovp-agent/0.3.0/ovp-agent"
	putExe(t, s, cask)
	link := s.path(localBinPath)
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(s.path(cask), link); err != nil {
		t.Fatal(err)
	}
	isLink := func() bool {
		fi, err := os.Lstat(link)
		return err == nil && fi.Mode()&os.ModeSymlink != 0
	}

	if _, err := s.install(testConfig(), cask); err != nil {
		t.Fatal(err)
	}
	if !isLink() {
		t.Fatal("install replaced the Homebrew link with a copy")
	}
	if _, err := os.Stat(link + installtype.MarkerSuffix); !os.IsNotExist(err) {
		t.Errorf("no marker is needed next to a Homebrew link: %v", err)
	}
	wantLines(t, readFile(t, s, launchdPlistPath), "<string>"+localBinPath+"</string>")

	if _, err := s.uninstall(); err != nil {
		t.Fatal(err)
	}
	if !isLink() {
		t.Error("uninstall removed the Homebrew link")
	}
	if _, err := os.Stat(s.path(launchdPlistPath)); !os.IsNotExist(err) {
		t.Errorf("the service definition should be gone: %v", err)
	}
}

func TestUninstallRemovesTheRecord(t *testing.T) {
	s, _ := fakeSystem(t, "darwin", nil)
	const cask = "/opt/homebrew/Caskroom/ovp-agent/0.3.0/ovp-agent"
	putExe(t, s, cask)
	if _, err := s.install(testConfig(), cask); err != nil {
		t.Fatal(err)
	}
	if _, err := s.uninstall(); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{localBinPath, localBinPath + installtype.MarkerSuffix} {
		if _, err := os.Stat(s.path(p)); !os.IsNotExist(err) {
			t.Errorf("%s should be gone: %v", p, err)
		}
	}
}
```

如果第 1 期的 `launchdPlist` 把可执行文件路径写成别的形式（不是独占一行的 `<string>路径</string>`），把第三个测试里 `wantLines` 的期望串改成 plist 中实际出现的、包含 `/usr/local/bin/ovp-agent` 的那一段。

- [ ] **Step 2: 运行测试确认失败**

Run（Linux 或 macOS；这些文件带 `//go:build !windows`）: `go test ./agent/cmd/ovp-agent/ -run 'TestInstallFromPackageManagerRecordsIt|TestReinstallKeepsOrClearsTheRecord|TestInstallAndUninstallLeaveTheHomebrewLinkAlone|TestUninstallRemovesTheRecord'`

Expected: FAIL。`TestInstallFromPackageManagerRecordsIt` 报读不到 `…/usr/local/bin/ovp-agent.managed-by`（`no such file or directory`）；`TestInstallAndUninstallLeaveTheHomebrewLinkAlone` 报 `install replaced the Homebrew link with a copy`。

- [ ] **Step 3: 修改 `service_unix.go`**

在 import 中加入 `"github.com/tsix2019/omniviewplus/internal/installtype"`。

在 `func (s *system) install` 里，把这一段：

```go
	// Binary: copy ourselves to the location the service runs from.
	bin := binaryPath(mgr)
	if err := s.placeBinary(exe, bin); err != nil {
		return "", fmt.Errorf("install the binary to %s: %w", bin, err)
	}
```

替换为：

```go
	// Binary: copy ourselves to the location the service runs from, and note
	// next to the copy which package manager (if any) it came from. The
	// service then reports itself as a managed install and never replaces
	// itself. A package manager's own link at that location is left alone:
	// the service runs it directly.
	bin := binaryPath(mgr)
	if !s.managedLink(bin) {
		manager := installtype.ManagerOf(s.path(exe))
		if err := s.placeBinary(exe, bin); err != nil {
			return "", fmt.Errorf("install the binary to %s: %w", bin, err)
		}
		if err := installtype.WriteMarker(s.path(bin), manager); err != nil {
			return "", fmt.Errorf("record the package manager next to %s: %w", bin, err)
		}
	}
```

（这段之后原有的 `if dedicatedUser { chown -R …; link … }` 和 `exe = bin` 保持不变；systemd 与 OpenRC 下标记文件在 `/opt/ovp-agent/` 里，会被紧随其后的 `chown -R` 一并交给服务用户。）

在 `placeBinary` 函数之后加入一个新函数：

```go
// managedLink reports whether p is a symlink into a package manager's
// directory. Homebrew links its binaries into <prefix>/bin, and on Intel
// Macs that is /usr/local/bin, where the launchd service runs from.
func (s *system) managedLink(p string) bool {
	full := s.path(p)
	fi, err := os.Lstat(full)
	if err != nil || fi.Mode()&os.ModeSymlink == 0 {
		return false
	}
	target, err := filepath.EvalSymlinks(full)
	return err == nil && installtype.ManagerFromPath(target) != ""
}
```

把 `removeBinary` 函数（连同它上方的注释）整个替换为：

```go
// removeBinary deletes the binary copy made by install together with its
// package manager record, and under systemd and OpenRC the whole
// service-owned directory plus the symlink to it. A package manager's own
// link is not ours to delete.
func (s *system) removeBinary(mgr string) error {
	if mgr != mgrSystemd && mgr != mgrOpenRC {
		bin := binaryPath(mgr)
		if s.managedLink(bin) {
			return nil
		}
		if err := installtype.WriteMarker(s.path(bin), ""); err != nil {
			return err
		}
		err := os.Remove(s.path(bin))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if fi, err := os.Lstat(s.path(localBinPath)); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(s.path(localBinPath)); err != nil {
			return err
		}
	}
	return os.RemoveAll(s.path(ownedBinDir))
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `go test ./agent/cmd/ovp-agent/`

Expected: `ok  	github.com/tsix2019/omniviewplus/agent/cmd/ovp-agent`——新增的四个测试和第 1 期原有的全部安装、卸载测试都通过（原有测试从 `/tmp/dl/ovp-agent` 这类普通路径安装，`ManagerOf` 返回空，`WriteMarker(…, "")` 只是确认没有标记文件，不产生新的文件或命令，所以它们对命令序列的断言不受影响）。

- [ ] **Step 5: 修改 `service_windows.go`**

在 import 中加入 `"github.com/tsix2019/omniviewplus/internal/installtype"`。

在 `installWindowsService` 里，把这一段：

```go
	bin := windowsBinaryPath(os.Getenv("ProgramFiles"))
	if err := placeBinary(exe, bin); err != nil {
		return "", fmt.Errorf("install the binary to %s: %w", bin, err)
	}
```

替换为：

```go
	bin := windowsBinaryPath(os.Getenv("ProgramFiles"))
	// Scoop and WinGet keep the binary in a per-user directory that the
	// service account cannot read, so the service runs a copy. The record
	// next to the copy keeps it a managed install that never replaces itself.
	manager := installtype.ManagerOf(exe)
	if err := placeBinary(exe, bin); err != nil {
		return "", fmt.Errorf("install the binary to %s: %w", bin, err)
	}
	if err := installtype.WriteMarker(bin, manager); err != nil {
		return "", fmt.Errorf("record the package manager next to %s: %w", bin, err)
	}
```

在 `uninstallWindowsService` 里，`os.Remove(bin + ".failed")` 的下一行加入：

```go
	os.Remove(bin + installtype.MarkerSuffix)
```

Run:

```bash
GOOS=windows GOARCH=amd64 go vet ./agent/cmd/ovp-agent/ ./internal/installtype/
GOOS=darwin GOARCH=arm64 go vet ./agent/cmd/ovp-agent/
```

Expected: 无输出，退出码 0。（Windows 服务的安装需要管理员权限和真实的服务管理器，没有单元测试；标记文件的读写逻辑已由任务 4 的测试覆盖，真机行为在任务 11 的清单里核对。）

- [ ] **Step 6: 提交**

```bash
git add agent/cmd/ovp-agent
git commit -m "feat(agent): keep package-managed installs managed after registering the service"
```

---

### Task 6: GoReleaser 发布 Homebrew、Scoop、WinGet

**Files:**
- Modify: `.goreleaser.yaml`（末尾追加三个顶层段）
- Create: `docs/maintainers/package-managers.md`

**Interfaces:**
- Consumes:
  - 第 1 期的 `.goreleaser.yaml`：`version: 2`；`archives` 中 id 为 `agent` 的条目产出 `ovp-agent_<version>_<os>_<arch>.tar.gz`（Windows 为 `.zip`），覆盖 `darwin/amd64`、`darwin/arm64`、`linux/amd64`、`linux/arm64`、`windows/amd64`、`windows/arm64` 等目标；压缩包内可执行文件名为 `ovp-agent`（Windows 为 `ovp-agent.exe`）。
  - 任务 4 的路径规则：Homebrew cask 把文件放在 `<prefix>/Caskroom/ovp-agent/<版本>/`；Scoop 放在 `…\scoop\apps\ovp-agent\…`；WinGet 包标识符必须是 `tsix2019.OmniViewPlusAgent`（`installtype.UpgradeCommand` 里写的就是它）。
- Produces:
  - Homebrew cask `ovp-agent`，发布到 `tsix2019/omniviewplus-packages` 的 `Casks/ovp-agent.rb`；用户命令 `brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages` 后 `brew install --cask tsix2019/omniviewplus/ovp-agent`。
  - Scoop 清单 `ovp-agent`，发布到同一仓库根目录的 `ovp-agent.json`；用户命令 `scoop bucket add omniviewplus https://github.com/tsix2019/omniviewplus-packages` 后 `scoop install omniviewplus/ovp-agent`。
  - WinGet 清单（包标识符 `tsix2019.OmniViewPlusAgent`），只生成到 `dist/winget/` 下，不自动提交。
  - 环境变量约定：`OVP_PKG_REPO_TOKEN`（对附属仓库 `tsix2019/omniviewplus-packages` 有内容写权限的令牌）。已设置时向该仓库提交（预发布版本除外）；未设置时只在 `dist/` 里生成清单。任务 7 在 `release.yml` 中把同名机密传给 GoReleaser。
  - 快照构建后的文件：`dist/homebrew/Casks/ovp-agent.rb`、`dist/scoop/ovp-agent.json`、`dist/winget/` 下三份 `.yaml`。任务 7 的 CI 断言这些文件存在。

**只发布采集端。** 服务端压缩包里除了 `ovp-hub` 还有 `agents/` 目录和 systemd 单元，不是这三个包管理器擅长的「单个命令行程序」；规格第 5 节点名的也只是采集端的服务注册。见文末「规格澄清」第 3 条。

- [ ] **Step 1: 确认配置键仍是现行写法**

GoReleaser 的发布器键名变动频繁（`brews` → `homebrew_casks`、`binary` → `binaries`、`hooks.post.install` → `hooks.post.install_steps` 都发生在最近十个小版本内）。对照 <https://goreleaser.com/deprecations/> 的当前内容，确认 Step 2 用到的这些键都不在弃用列表里：`homebrew_casks[].{name,ids,binaries,homepage,description,caveats,skip_upload,hooks.post.install_steps,repository}`、`scoops[].{name,ids,homepage,description,license,skip_upload,post_install,repository}`、`winget[].{name,publisher,package_identifier,package_name,short_description,license,license_url,publisher_url,publisher_support_url,homepage,ids,release_notes_url,tags,skip_upload,repository}`。

Run: `goreleaser --version | head -n 3`

Expected: 版本不低于 `2.19`（`install_steps` 自 v2.19 起可用）。更低则先升级：`go install github.com/goreleaser/goreleaser/v2@latest`。

机械的确认在 Step 3：`goreleaser check` 会对未知键报错、对已弃用的键给出提示。

- [ ] **Step 2: 追加配置**

在 `.goreleaser.yaml` 末尾追加（保持文件原有内容不变；如果任务 0 Step 1 发现采集端的 archive id 不是 `agent`，把下面三处 `- agent` 改成实际 id）：

```yaml

# ---------------------------------------------------------------------------
# Package managers (agent only). Each manifest points at the agent archives of
# this release. The binaries learn that a package manager owns them from the
# directory they are installed in (internal/installtype), so they never
# replace themselves; "ovp-agent update" prints the manager's upgrade command.
#
# OVP_PKG_REPO_TOKEN is a token with write access to
# tsix2019/omniviewplus-packages (docs/maintainers/package-managers.md), which
# holds the Homebrew cask (Casks/), the Scoop manifest (repository root) and
# the unRAID templates. Without it the manifests are only written to dist/.
# ---------------------------------------------------------------------------

homebrew_casks:
  - name: ovp-agent
    ids:
      - agent
    binaries:
      - ovp-agent
    homepage: https://tsix2019.github.io/omniviewplus/
    description: Agent of the OmniViewPlus self-hosted server monitor
    caveats: "To run the agent as a service, see https://tsix2019.github.io/omniviewplus/guide/install-packages"
    # auto: pre-releases are not pushed to the tap.
    skip_upload: '{{ if isEnvSet "OVP_PKG_REPO_TOKEN" }}auto{{ else }}true{{ end }}'
    hooks:
      post:
        # The binary is not signed with an Apple developer certificate. Without
        # this, macOS refuses to run a file that Homebrew downloaded.
        install_steps: |
          on_macos do
            run "/usr/bin/xattr", args: ["-dr", "com.apple.quarantine", "{{ .StagedPath }}/ovp-agent"]
          end
    repository:
      owner: tsix2019
      name: omniviewplus-packages
      directory: Casks
      token: '{{ envOrDefault "OVP_PKG_REPO_TOKEN" "" }}'

scoops:
  - name: ovp-agent
    ids:
      - agent
    homepage: https://tsix2019.github.io/omniviewplus/
    description: Agent of the OmniViewPlus self-hosted server monitor
    license: Apache-2.0
    skip_upload: '{{ if isEnvSet "OVP_PKG_REPO_TOKEN" }}auto{{ else }}true{{ end }}'
    post_install:
      - >-
        Write-Host 'To run the agent as a Windows service, open an elevated prompt and run: ovp-agent install --hub HUB_URL --enroll-token TOKEN'
    repository:
      owner: tsix2019
      name: omniviewplus-packages
      token: '{{ envOrDefault "OVP_PKG_REPO_TOKEN" "" }}'

winget:
  - name: OmniViewPlusAgent
    publisher: tsix2019
    # Must stay in sync with wingetIDs in internal/installtype/manager.go.
    package_identifier: tsix2019.OmniViewPlusAgent
    package_name: OmniViewPlus Agent
    short_description: Agent of the OmniViewPlus self-hosted server monitor
    license: Apache-2.0
    license_url: https://github.com/tsix2019/omniviewplus/blob/main/LICENSE
    publisher_url: https://github.com/tsix2019
    publisher_support_url: https://github.com/tsix2019/omniviewplus/issues
    homepage: https://tsix2019.github.io/omniviewplus/
    ids:
      - agent
    release_notes_url: "https://github.com/tsix2019/omniviewplus/releases/tag/{{ .Tag }}"
    tags:
      - monitoring
      - self-hosted
      - agent
    # The manifests are only written to dist/winget. Submitting them to
    # microsoft/winget-pkgs is a manual step (docs/maintainers/package-managers.md).
    skip_upload: true
    # Not pushed to (see skip_upload), but GoReleaser skips the whole step
    # when the repository name is empty.
    repository:
      owner: tsix2019
      name: winget-pkgs
```

- [ ] **Step 3: 校验配置**

Run: `goreleaser check`

Expected: 末行 `1 configuration file(s) validated`，没有 deprecation 提示。

出现「unknown field」或弃用提示时：以提示和 <https://goreleaser.com/customization/homebrew_casks/>、<https://goreleaser.com/customization/scoop/>、<https://goreleaser.com/customization/winget/> 的当前内容为准改键名，不要凭记忆改；改动的键名同步到本计划 PR 的描述里。

- [ ] **Step 4: 快照构建并检查生成的清单**

Run（需要已完成网页面板的构建脚本；本地没有 Docker 时保留 `,docker`）:

```bash
sh scripts/embed-web.sh
goreleaser release --snapshot --clean --skip=sign,docker
ls dist/homebrew/Casks/ovp-agent.rb dist/scoop/ovp-agent.json
find dist/winget -name '*.yaml' | sort
```

Expected: 两个文件都存在；`find` 列出三份清单，文件名以 `tsix2019.OmniViewPlusAgent.yaml`、`tsix2019.OmniViewPlusAgent.installer.yaml`、`tsix2019.OmniViewPlusAgent.locale.en-US.yaml` 结尾，位于 `dist/winget/manifests/t/tsix2019/OmniViewPlusAgent/<版本>/` 下。

这是本计划里「未确认」的一项（快照模式下三个发布器是否都生成清单）。如果某一类文件没有生成：看 GoReleaser 输出里该发布器的那几行（`homebrew cask`、`scoop`、`winget`）给出的跳过原因；若原因是快照模式本身，把这一条记入 PR 描述，并把任务 7 Step 3 里对应的断言去掉，改为在首次正式发布后人工核对。

再检查内容：

```bash
grep -cE '^\s+sha256 "' dist/homebrew/Casks/ovp-agent.rb
grep -nE 'binary "ovp-agent"|on_macos|on_linux|com\.apple\.quarantine|ovp-agent_.*_(darwin|linux)_(amd64|arm64)\.tar\.gz' dist/homebrew/Casks/ovp-agent.rb
grep -cE 'ovp-agent_.*_windows_(amd64|arm64)\.zip' dist/scoop/ovp-agent.json
grep -c 'ovp-agent.exe' dist/scoop/ovp-agent.json
grep -hnE 'PackageIdentifier: tsix2019\.OmniViewPlusAgent|InstallerType: zip|NestedInstallerType: portable|Architecture: (x64|arm64)|ovp-agent\.exe' $(find dist/winget -name '*.installer.yaml')
grep -c '_linux_\(armv7\|386\|riscv64\|mipsle\|mips\)' dist/homebrew/Casks/ovp-agent.rb
```

Expected: 第一条为 `4`（macOS 与 Linux 各两种架构）；第二条能看到 `binary "ovp-agent"`、`on_macos`、`on_linux`、去隔离属性的那一行和四个压缩包文件名；第三条为 `2`；第四条不小于 `2`；第五条能看到包标识符、`InstallerType: zip`、`NestedInstallerType: portable`、`x64` 与 `arm64` 两种架构和 `ovp-agent.exe`；最后一条为 `0`（cask 只收 amd64 与 arm64）。

同时确认第 1 期的产物数量没有变：

```bash
ls dist/ovp-agent_*.tar.gz dist/ovp-agent_*.zip | wc -l
ls dist/ovp-hub_*.tar.gz dist/ovp-hub_*.zip | wc -l
wc -l < dist/SHA256SUMS
```

Expected: `11`、`6`、`17`（清单不是发布物，不进 `SHA256SUMS`）。

- [ ] **Step 5: 写维护者文档**

创建 `docs/maintainers/package-managers.md`：

````markdown
# Package managers

Every release can publish the agent to Homebrew and Scoop and produces the
manifests for WinGet. Only `ovp-agent` is packaged; the hub is distributed as a
Docker image, a release archive and the platform packages.

| Manager | Where it is published | Automatic |
|---|---|---|
| Homebrew | `Casks/ovp-agent.rb` in `tsix2019/omniviewplus-packages` | Yes, once the token below exists |
| Scoop | `ovp-agent.json` at the root of `tsix2019/omniviewplus-packages` | Yes, once the token below exists |
| WinGet | `manifests/t/tsix2019/OmniViewPlusAgent/<version>/` in `microsoft/winget-pkgs` | No. A maintainer opens the pull request |

Pre-releases (tags such as `v1.0.0-rc.1`) are never pushed to Homebrew or Scoop.

## Secrets

| Secret | Used by | What it is |
|---|---|---|
| `OVP_PKG_REPO_TOKEN` | `release.yml`, passed to GoReleaser | Fine-grained personal access token with **Contents: Read and write** on `tsix2019/omniviewplus-packages`, and nothing else |

The default `GITHUB_TOKEN` of a workflow cannot push to another repository, which
is why a separate token is needed. Without the secret a release still succeeds:
GoReleaser writes the manifests to `dist/` and pushes nothing.

## One-time setup

1. Create one public repository, `tsix2019/omniviewplus-packages`, with a first
   commit (tick "Add a README file"; GoReleaser pushes to the default branch,
   so the branch has to exist). It holds the Homebrew cask in `Casks/`, the
   Scoop manifest at the root and the unRAID templates (phase-3 plan 3). Its
   name does not start with `homebrew-`, so users tap it with the full URL:
   `brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages`.
2. Create the token: GitHub, Settings, Developer settings, Fine-grained tokens.
   Repository access: only `tsix2019/omniviewplus-packages`. Permissions:
   Contents: Read and write. Give it an expiry date and put the date in your calendar.
3. Store it as the repository secret `OVP_PKG_REPO_TOKEN` of `tsix2019/omniviewplus`:

   ```sh
   gh secret set OVP_PKG_REPO_TOKEN --repo tsix2019/omniviewplus
   ```

4. After the next release, check that `tsix2019/omniviewplus-packages` received the cask and manifest commits, and
   that these work on a clean machine:

   ```sh
   brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages
   brew install --cask tsix2019/omniviewplus/ovp-agent && ovp-agent version
   ```

   ```powershell
   scoop bucket add omniviewplus https://github.com/tsix2019/omniviewplus-packages
   scoop install omniviewplus/ovp-agent
   ovp-agent version
   ```

   Then run `ovp-agent update --check` on each. It must name the package
   manager's upgrade command and must not offer to replace the binary.

## Submitting to WinGet

The release workflow attaches the generated manifests to its run as the
artifact `winget-manifests`. For every release you want in WinGet:

1. Download the artifact from the `release` workflow run of that tag and unpack it.
   It contains `manifests/t/tsix2019/OmniViewPlusAgent/<version>/` with three files.
2. On a Windows machine, validate and test-install them:

   ```powershell
   winget validate --manifest .\manifests\t\tsix2019\OmniViewPlusAgent\<version>
   winget settings --enable LocalManifestFiles   # once, from an elevated prompt
   winget install --manifest .\manifests\t\tsix2019\OmniViewPlusAgent\<version>
   ovp-agent version
   ovp-agent update --check
   winget uninstall --id tsix2019.OmniViewPlusAgent
   ```

   `ovp-agent update --check` must print `winget upgrade --id tsix2019.OmniViewPlusAgent`.
   If it offers to replace the binary instead, the install directory does not
   match what `internal/installtype` expects: note the path that
   `where.exe ovp-agent` and the directory listing of
   `%LOCALAPPDATA%\Microsoft\WinGet\Packages` show, and fix `ManagerFromPath`
   and its test table before submitting.
3. Fork `microsoft/winget-pkgs`, copy the version directory to the same path in
   the fork, and open a pull request. The first one asks you to sign the
   Microsoft contributor license agreement. Their validation pipeline installs
   the package on a clean Windows image; fix what it reports.
4. Until the first pull request is merged, `winget install tsix2019.OmniViewPlusAgent`
   does not work for users, and the documentation says so. After it is merged,
   update the "Verification status" and "Known limitations" sections of
   `site/guide/install-packages.md` and `site/zh/guide/install-packages.md`.

The package identifier `tsix2019.OmniViewPlusAgent` is also compiled into the
agent (`wingetIDs` in `internal/installtype/manager.go`). Change both together or not at all.

## macOS and code signing

The release binaries are not signed with an Apple developer certificate. The
cask removes the quarantine attribute after install so that macOS runs the
binary (the hook GoReleaser documents for unsigned casks). Apple may stop
honouring this in a future macOS release. The durable fix is to sign and
notarize the macOS binaries, which needs a paid Apple developer account; until
then, a report of "ovp-agent is damaged and cannot be opened" after
`brew install` means this hook stopped working.

## Rotating or revoking the token

Create a new token as in step 2, run the `gh secret set` command again, then
delete the old token on GitHub. If the token leaks, delete it first: it can
write to `tsix2019/omniviewplus-packages` and to nothing else. Then look through
its commit history for commits that did not come from a release.
````

- [ ] **Step 6: 提交**

```bash
git add .goreleaser.yaml docs/maintainers/package-managers.md
git commit -m "build: publish the agent to Homebrew and Scoop and generate WinGet manifests"
```

---

### Task 7: CI 与发布流水线

**Files:**
- Modify: `.github/workflows/ci.yml`（追加 `packaging` 作业；`snapshot` 作业末尾加一步）
- Modify: `.github/workflows/release.yml`（`release` 作业改一处、加一步；追加 `chart` 作业）
- Create: `docs/maintainers/helm-chart.md`

**Interfaces:**
- Consumes:
  - 任务 1：`bash packaging/proxmox/test.sh`，成功时末行 `proxmox-test: OK`，需要 `bash`、`shellcheck`、`jq`。
  - 任务 2、3：`bash packaging/helm/test.sh`，成功时末行 `helm-test: OK`，需要 `helm`、`kubeconform` 和网络；chart 目录 `packaging/helm/omniviewplus`，chart 名 `omniviewplus`。
  - 任务 6：快照构建产出 `dist/homebrew/Casks/ovp-agent.rb`、`dist/scoop/ovp-agent.json`、`dist/winget/manifests/t/tsix2019/OmniViewPlusAgent/<版本>/` 下三份 `.yaml`；GoReleaser 读取环境变量 `OVP_PKG_REPO_TOKEN`。
  - 第 1 期的 `ci.yml`：`jobs:` 下已有 `snapshot` 作业，它的最后一步名为 `Check the artifacts`；各作业用 `actions/checkout@v7`、`actions/setup-go@v7`（带 `go-version-file: go.mod`）。
  - 第 1 期的 `release.yml`：由 `v*` 标签触发；工作流级权限 `contents: write`、`packages: write`；唯一的作业 `release`，其中名为 `Build, sign and publish` 的步骤带 `env:`（`GITHUB_TOKEN`、`OVP_RELEASE_SIGNING_KEY`），最后一步名为 `Verify the published signature`。镜像标签是 `{{ .Version }}`（不带 `v` 前缀）。
- Produces:
  - CI 作业 `packaging`：每个 PR 上运行 Proxmox 脚本的静态检查（含 shellcheck）和 chart 的 lint、模板渲染、kubeconform 校验。
  - 发布时：chart 以版本 `X.Y.Z`（标签去掉 `v`）推送到 `oci://ghcr.io/tsix2019/charts`，引用为 `ghcr.io/tsix2019/charts/omniviewplus:X.Y.Z`，`appVersion` 同为 `X.Y.Z`，所以默认拉取同一版本的两个镜像。
  - 发布作业的运行记录里有名为 `winget-manifests` 的附件（`docs/maintainers/package-managers.md` 的 WinGet 步骤引用这个名字）。
  - 仓库机密名 `OVP_PKG_REPO_TOKEN`。

- [ ] **Step 1: 追加 `packaging` 作业**

在 `.github/workflows/ci.yml` 的 `jobs:` 映射末尾追加（与已有作业相同的两格缩进；如果任务 0 Step 7 记下的 Action 主版本与这里不同，以仓库里已用的为准）：

```yaml
  packaging:
    name: Packaging (Proxmox VE scripts, Helm chart)
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - uses: azure/setup-helm@v5
      - name: Install shellcheck, jq and kubeconform
        run: |
          set -eu
          sudo apt-get update
          sudo apt-get install -y --no-install-recommends shellcheck jq
          go install github.com/yannh/kubeconform/cmd/kubeconform@v0.8.0
          echo "$(go env GOPATH)/bin" >> "$GITHUB_PATH"
      - name: Proxmox VE scripts (syntax, shellcheck, community-scripts rules)
        run: bash packaging/proxmox/test.sh
      - name: Helm chart (lint, template, kubeconform)
        run: bash packaging/helm/test.sh
      - name: Package the chart the way the release does
        run: |
          set -eu
          helm package packaging/helm/omniviewplus --version 0.0.0-ci --app-version 0.0.0-ci --destination "$RUNNER_TEMP/chart"
          helm show chart "$RUNNER_TEMP/chart/omniviewplus-0.0.0-ci.tgz" | grep -E '^appVersion: "?0\.0\.0-ci"?$'
          helm template ovp "$RUNNER_TEMP/chart/omniviewplus-0.0.0-ci.tgz" | grep -F 'image: "ghcr.io/tsix2019/omniviewplus-hub:0.0.0-ci"'
```

最后一条 `grep` 的期望串与任务 2 的 StatefulSet 模板一致：模板把镜像写成带引号的 `image: "<仓库>:<标签>"`，标签为空时取 chart 的 `appVersion`。

- [ ] **Step 2: 本地预跑（Linux 或 macOS）**

Run:

```bash
bash packaging/proxmox/test.sh && bash packaging/helm/test.sh
d=$(mktemp -d)
helm package packaging/helm/omniviewplus --version 0.0.0-ci --app-version 0.0.0-ci --destination "$d"
helm show chart "$d/omniviewplus-0.0.0-ci.tgz" | grep -E '^(name|version|appVersion):'
helm template ovp "$d/omniviewplus-0.0.0-ci.tgz" | grep -n 'image:'
```

Expected: 前两个脚本的末行分别是 `proxmox-test: OK`、`helm-test: OK`；`helm package` 输出 `Successfully packaged chart and saved it to: …/omniviewplus-0.0.0-ci.tgz`；随后是 `appVersion: 0.0.0-ci`、`name: omniviewplus`、`version: 0.0.0-ci` 三行（顺序可能不同）；最后一条输出一行 `image: "ghcr.io/tsix2019/omniviewplus-hub:0.0.0-ci"`（默认不部署采集端，所以只有服务端一个镜像）。

- [ ] **Step 3: 快照作业里检查包管理器清单**

在 `.github/workflows/ci.yml` 的 `snapshot` 作业末尾（`Check the artifacts` 这一步之后）追加一步：

```yaml
      - name: Check the package manager manifests
        run: |
          set -eu
          test -s dist/homebrew/Casks/ovp-agent.rb
          test -s dist/scoop/ovp-agent.json
          test "$(find dist/winget -name '*.yaml' | wc -l)" -eq 3
          # macOS and Linux, amd64 and arm64.
          test "$(grep -cE '^\s+sha256 "' dist/homebrew/Casks/ovp-agent.rb)" -eq 4
          grep -q 'com.apple.quarantine' dist/homebrew/Casks/ovp-agent.rb
          test "$(grep -cE 'ovp-agent_.*_windows_(amd64|arm64)\.zip' dist/scoop/ovp-agent.json)" -eq 2
          grep -q 'PackageIdentifier: tsix2019.OmniViewPlusAgent' "$(find dist/winget -name '*.installer.yaml')"
          # The same identifier is compiled into the agent for "ovp-agent update".
          grep -q '"tsix2019.OmniViewPlusAgent"' internal/installtype/manager.go
```

这些断言与任务 6 Step 4 本地看到的结果一一对应。如果任务 6 Step 4 发现某个发布器在快照模式下不生成清单，这里去掉它对应的几行，并在 `docs/maintainers/package-managers.md` 的「One-time setup」第 4 步里补一句，要求首次正式发布后人工核对该清单。

- [ ] **Step 4: 修改 `release.yml`**

三处改动。

（1）在 `release` 作业 `Build, sign and publish` 这一步的 `env:` 下追加一行，使该步骤成为：

```yaml
      - name: Build, sign and publish
        uses: goreleaser/goreleaser-action@v7
        with:
          distribution: goreleaser
          version: "~> v2"
          args: release --clean
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          OVP_RELEASE_SIGNING_KEY: ${{ secrets.OVP_RELEASE_SIGNING_KEY }}
          # Write access to tsix2019/omniviewplus-packages.
          # Empty when the secret does not exist: the manifests are then only generated.
          OVP_PKG_REPO_TOKEN: ${{ secrets.OVP_PKG_REPO_TOKEN }}
```

（2）在 `release` 作业末尾（`Verify the published signature` 之后）追加一步：

```yaml
      - name: Keep the WinGet manifests for the manual submission
        uses: actions/upload-artifact@v7
        with:
          name: winget-manifests
          path: dist/winget
          if-no-files-found: error
```

（3）在 `jobs:` 映射末尾追加作业：

```yaml
  chart:
    name: Publish the Helm chart
    # The chart pins the images of this release, so they have to exist first.
    needs: release
    runs-on: ubuntu-latest
    permissions:
      contents: read
      packages: write
    steps:
      - uses: actions/checkout@v7
      - uses: azure/setup-helm@v5
      - name: Package
        run: |
          set -eu
          version="${GITHUB_REF_NAME#v}"
          helm lint packaging/helm/omniviewplus
          helm package packaging/helm/omniviewplus --version "$version" --app-version "$version" --destination chart-dist
      - name: Push to oci://ghcr.io/tsix2019/charts
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
        run: |
          set -eu
          version="${GITHUB_REF_NAME#v}"
          echo "$GITHUB_TOKEN" | helm registry login ghcr.io -u "$GITHUB_ACTOR" --password-stdin
          helm push "chart-dist/omniviewplus-$version.tgz" oci://ghcr.io/tsix2019/charts
          helm show chart oci://ghcr.io/tsix2019/charts/omniviewplus --version "$version" | grep -E "^appVersion: \"?${version}\"?\$"
      - name: Check that the chart can be pulled without signing in
        run: |
          version="${GITHUB_REF_NAME#v}"
          helm registry logout ghcr.io
          if ! helm show chart oci://ghcr.io/tsix2019/charts/omniviewplus --version "$version" >/dev/null 2>&1; then
            echo "::warning::The chart was pushed but cannot be pulled anonymously. Make the package charts/omniviewplus public (docs/maintainers/helm-chart.md)."
          fi
```

- [ ] **Step 5: 校验工作流语法**

Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/ci.yml .github/workflows/release.yml`

Expected: 无输出，退出码 0。（`go run pkg@version` 不修改 `go.mod`。）

Run:

```bash
grep -c 'OVP_PKG_REPO_TOKEN' .github/workflows/release.yml
grep -nE '^  (release|chart|packaging|snapshot):$' .github/workflows/release.yml .github/workflows/ci.yml
```

Expected: 第一条为 `1`；第二条列出 `release.yml` 的 `release`、`chart` 和 `ci.yml` 的 `snapshot`、`packaging` 四行。

- [ ] **Step 6: 写 chart 的维护者文档**

创建 `docs/maintainers/helm-chart.md`：

````markdown
# Helm chart

The chart lives in `packaging/helm/omniviewplus`. Every release publishes it as
an OCI artifact:

```
oci://ghcr.io/tsix2019/charts/omniviewplus
```

The `chart` job of `.github/workflows/release.yml` runs after the images have
been published. It packages the chart with the version of the tag (without the
leading `v`) as both the chart version and the app version, so chart `1.2.3`
installs the images tagged `1.2.3`. The versions in `Chart.yaml` (`0.0.0` and
`latest`) are placeholders and are never published.

No extra secret is needed: the job signs in to ghcr.io with the workflow's own
`GITHUB_TOKEN`.

## After the first release

GitHub may create the package as private. The job prints a warning when the
chart cannot be pulled anonymously. To fix it, once:

1. Open the profile page of `tsix2019` on GitHub, tab Packages, package
   `charts/omniviewplus`.
2. Package settings, Change visibility, Public.
3. On the same page, under "Manage Actions access", check that the repository
   `tsix2019/omniviewplus` has the role Write. Without it the next release
   cannot push.

Then check from a machine that is not signed in to ghcr.io:

```sh
helm show chart oci://ghcr.io/tsix2019/charts/omniviewplus --version <version>
```

## Changing the chart

- `bash packaging/helm/test.sh` lints the chart, renders it with several sets of
  values, validates every render with kubeconform and asserts on what the
  specification fixes (one replica, probes on `/healthz`, non-root, read-only
  host mounts). CI runs it on every pull request (job `packaging`).
- A change to `values.yaml` is a change to the public interface of the chart.
  Document it in `site/guide/install-kubernetes.md` and
  `site/zh/guide/install-kubernetes.md` in the same pull request.
- The hub is a single replica because it stores its data in SQLite. Do not make
  the replica count configurable.

## Withdrawing a chart version

A published version can be deleted on the package page (Package settings,
Manage versions). Prefer publishing a fixed patch release: people who already
pulled the broken version keep it either way.
````

- [ ] **Step 7: 提交**

```bash
git add .github/workflows/ci.yml .github/workflows/release.yml docs/maintainers/helm-chart.md
git commit -m "ci: check the packaging on every pull request and publish the chart on release"
```

---

### Task 8: 平台页的结构检查与三个英文平台页

**Files:**
- Modify: `site/scripts/check-docs.mjs`（`PAGES` 数组加 3 项；新增第 5 项检查）
- Create: `site/guide/install-proxmox.md`
- Create: `site/guide/install-kubernetes.md`
- Create: `site/guide/install-packages.md`

**Interfaces:**
- Consumes:
  - 第 1 期计划 8 的 `site/scripts/check-docs.mjs`：常量 `PAGES`（页面路径数组）；函数 `read(page)`（不存在时返回 `null`）；集合 `en`（全部英文页面的相对路径，如 `guide/install-docker.md`）；数组 `problems`；末尾的 `if (problems.length > 0) { … }` 汇总块。成功输出 `check-docs: OK (<页面数> pages, <PAGES.length> required per language)`，失败时每条 `check-docs: <问题>`，最后 `check-docs: <N> problem(s)`。
  - 第 1 期已有页面（站内链接目标）：`/guide/install-script`、`/guide/install-docker`、`/guide/update-checks`、`/reference/hub-config`、`/reference/agent-config`。面板路径「Settings → Devices」与「Add device」按钮（第 1 期快速开始页的写法）。
  - 任务 1：安装命令 `bash -c "$(curl -fsSL https://raw.githubusercontent.com/tsix2019/omniviewplus/main/packaging/proxmox/ct/omniviewplus.sh)"`；容器内布局 `/opt/ovp-hub/{ovp-hub,agents/,.env,data/}`、服务 `ovp-hub`、版本文件 `~/.ovp-hub`；默认规格 Debian 13、1 核、512 MB、4 GB、非特权；`.env` 三行 `OVP_LISTEN=:4399`、`OVP_DATA_DIR=/opt/ovp-hub/data`、`OVP_INSTALL_TYPE=package`。
  - 任务 2、3：chart `oci://ghcr.io/tsix2019/charts/omniviewplus`；`values.yaml` 的全部键（`hub.enabled`、`hub.image.{repository,tag,pullPolicy}`、`hub.publicUrl`、`hub.trustedProxies`、`hub.extraEnv`、`hub.envFromSecret`、`hub.service.{type,port,annotations}`、`hub.ingress.{enabled,className,annotations,host,path,pathType,tlsSecretName}`、`hub.persistence.{enabled,storageClass,accessModes,size,existingClaim}`、`hub.{resources,podAnnotations,nodeSelector,tolerations,affinity}`、`agent.enabled`、`agent.image.*`、`agent.hubUrl`、`agent.existingSecret`、`agent.secretKey`、`agent.enrollToken`、`agent.state.hostPath`、`agent.hostEnv`、`agent.extraEnv`、`agent.securityContext`、`agent.{resources,podAnnotations,nodeSelector,tolerations}`、`imagePullSecrets`、`nameOverride`、`fullnameOverride`）；发布名 `ovp`、命名空间 `monitoring` 时的资源名 `ovp-omniviewplus-hub`、`ovp-omniviewplus-hub-0`、PVC `data-ovp-omniviewplus-hub-0`、DaemonSet `ovp-omniviewplus-agent`。
  - 任务 4、5：升级命令 `brew upgrade --cask ovp-agent`、`scoop update ovp-agent`、`winget upgrade --id tsix2019.OmniViewPlusAgent`；标记文件后缀 `.managed-by`；路径特征 `/Caskroom/`、`/Cellar/`、`\scoop\apps\`、`\WinGet\Packages\`、`\WinGet\Links\`；Windows 服务副本 `%ProgramFiles%\OmniViewPlus\agent\ovp-agent.exe`。
  - 任务 6：cask `tsix2019/omniviewplus/ovp-agent`；bucket 地址 `https://github.com/tsix2019/omniviewplus-packages`、清单 `omniviewplus/ovp-agent`；WinGet 包标识符 `tsix2019.OmniViewPlusAgent`（尚未提交到 `microsoft/winget-pkgs`）。
- Produces:
  - `check-docs.mjs` 第 5 项检查：`site/guide/` 下除 `install-docker.md`、`install-script.md`、`install-overview.md` 之外的每个 `install-*.md`（及其 `zh/` 对应页）都是「平台页」，必须按顺序含有下列二级标题，且「验证状态」一节的第一行是固定格式的状态行：

    | 语言 | 二级标题（按顺序） | 状态行 |
    |---|---|---|
    | 英文 | `## Supported versions`、`## Install`、`## Configuration`、`## Upgrade`、`## Uninstall`、`## Known limitations`、`## Verification status` | `**Not verified.**` 或 `**Verified on <型号/版本>.**` |
    | 中文 | `## 适用版本`、`## 安装步骤`、`## 配置`、`## 升级`、`## 卸载`、`## 已知限制`、`## 验证状态` | `**未验证。**` 或 `**已在 <型号/版本> 实测。**` |

    页面可以在这些标题之间另加二级、三级标题。第 3 期计划 1–3 的平台页同样受这项检查约束。
  - 三个英文页面，验证状态均为 `**Not verified.**`。任务 9 写出逐段对应的中文页；任务 10 的总览页链接它们。

**写作约束（三个页面都适用）：**
- 尖括号占位符（`<token>`、`<CTID>` 等）只出现在代码块或行内代码里——VitePress 把正文里的 `<…>` 当作 HTML 标签，会导致构建失败。正文里也不出现两个连续的左花括号（Vue 插值语法）。
- 指向 `tsix2019/omniviewplus-packages` 这类尚可能不存在的仓库时只写行内代码，不写链接（见任务 0 Step 8 关于 `lychee.toml` 的说明）。
- 不链接 `/guide/install-overview`：它在任务 10 才创建，提前链接会让 VitePress 构建报死链。

- [ ] **Step 1: 扩充 `PAGES` 并加入平台页检查（先写检查）**

在 `site/scripts/check-docs.mjs` 中，把 `PAGES` 数组整体替换为下面的内容。数组里如果已经有第 1 期之后其他计划加入的条目，保留它们，只把本计划的 3 项加在末尾：

```js
// Every page must exist at <path> (English) and zh/<path> (Chinese).
const PAGES = [
  'index.md',
  'guide/quick-start.md',
  'guide/install-docker.md',
  'guide/install-script.md',
  'guide/alerts.md',
  'guide/update-checks.md',
  'guide/faq.md',
  'reference/hub-config.md',
  'reference/agent-config.md',
  'api/index.md',
  'contact.md',
  // Phase 3, plan 4: platform pages.
  'guide/install-proxmox.md',
  'guide/install-kubernetes.md',
  'guide/install-packages.md',
]
```

再在文件末尾汇总块 `if (problems.length > 0) {` 的**前面**插入第 5 项检查：

```js
// 5. Platform installation pages (phase 3 spec, section 6) share a fixed
// structure, and each one states its verification status in a fixed form so
// that nobody can blur "not verified" into something that sounds better.
const GENERIC_INSTALL_PAGES = new Set([
  'guide/install-docker.md',
  'guide/install-script.md',
  'guide/install-overview.md',
])
const PLATFORM_SECTIONS = {
  en: ['Supported versions', 'Install', 'Configuration', 'Upgrade', 'Uninstall', 'Known limitations', 'Verification status'],
  zh: ['适用版本', '安装步骤', '配置', '升级', '卸载', '已知限制', '验证状态'],
}
const STATUS_LINE = {
  en: { re: /^\*\*(Not verified|Verified on .+)\.\*\*$/, text: '**Not verified.** or **Verified on <device/version>.**' },
  zh: { re: /^\*\*(未验证|已在 .+ 实测)。\*\*$/, text: '**未验证。** or **已在 <型号/版本> 实测。**' },
}
const platformPages = [...en]
  .filter((p) => /^guide\/install-[a-z0-9-]+\.md$/.test(p) && !GENERIC_INSTALL_PAGES.has(p))
  .sort()
for (const page of platformPages) {
  for (const [lang, p] of [['en', page], ['zh', `zh/${page}`]]) {
    const text = read(p)
    if (text === null) continue // reported by check 2
    const want = PLATFORM_SECTIONS[lang]
    const got = [...text.matchAll(/^## (.+)$/gm)].map((m) => m[1].trim()).filter((h) => want.includes(h))
    if (got.join('|') !== want.join('|')) {
      problems.push(
        `${p}: a platform page needs the sections ${want.map((s) => `"## ${s}"`).join(', ')} in this order ` +
          `(found: ${got.length > 0 ? got.join(', ') : 'none'})`,
      )
    }
    const last = want[want.length - 1]
    const section = text.split(/^## /m).find((s) => s.startsWith(`${last}\n`) || s.startsWith(`${last}\r\n`))
    const first = section
      ?.split(/\r?\n/)
      .slice(1)
      .map((l) => l.trim())
      .find((l) => l !== '')
    if (!first || !STATUS_LINE[lang].re.test(first)) {
      problems.push(`${p}: the first line under "## ${last}" must be ${STATUS_LINE[lang].text}`)
    }
  }
}
```

- [ ] **Step 2: 运行检查，确认因缺页而失败**

Run:

```bash
cd site && node scripts/check-docs.mjs; echo "exit=$?"
```

Expected:

```
check-docs: guide/install-proxmox.md: page is missing
check-docs: zh/guide/install-proxmox.md: page is missing
check-docs: guide/install-kubernetes.md: page is missing
check-docs: zh/guide/install-kubernetes.md: page is missing
check-docs: guide/install-packages.md: page is missing
check-docs: zh/guide/install-packages.md: page is missing
check-docs: 6 problem(s)
exit=1
```

如果另外出现 `a platform page needs the sections …` 或 `the first line under …`，报的是第 3 期计划 1–3 已经合入的平台页：它们的结构不符合规格第 6 节。在本任务里把那些页面的二级标题改成上表的写法、把验证状态的第一行改成固定格式（只改标题和状态行的措辞，不改内容和结论；原来写的是实测结论就保留结论，例如 `**Verified on OpenWrt 24.10.4 (GL-MT3000).**`），并在 PR 描述里列出改了哪些页面。

- [ ] **Step 3: 确认检查能识别结构错误**

用一对临时页面验证第 5 项检查确实生效，然后删除它们：

```bash
cd site
printf '# Test\n\n## Install\n\nText.\n\n## Verification status\n\nWorks for me.\n' > guide/install-zz-test.md
printf '# 测试\n\n## 适用版本\n## 安装步骤\n## 配置\n## 升级\n## 卸载\n## 已知限制\n## 验证状态\n\n**已在 某设备 实测。**\n' > zh/guide/install-zz-test.md
node scripts/check-docs.mjs 2>&1 | grep 'install-zz-test'
rm guide/install-zz-test.md zh/guide/install-zz-test.md
```

Expected: 恰好两行，都出自英文临时页：

```
check-docs: guide/install-zz-test.md: a platform page needs the sections "## Supported versions", "## Install", "## Configuration", "## Upgrade", "## Uninstall", "## Known limitations", "## Verification status" in this order (found: Install, Verification status)
check-docs: guide/install-zz-test.md: the first line under "## Verification status" must be **Not verified.** or **Verified on <device/version>.**
```

中文临时页结构完整、状态行合规，不报错。

- [ ] **Step 4: 写 Proxmox VE 英文页**

创建 `site/guide/install-proxmox.md`：

````markdown
# Proxmox VE

This page runs the hub in a Debian LXC container on Proxmox VE. The container is created by a script written for the [Proxmox VE Helper-Scripts](https://community-scripts.org) engine. The Proxmox host itself is monitored by the regular agent.

## Supported versions

- Proxmox VE 8.0 to 8.9 and 9.0 to 9.2, on amd64 or arm64. This range is enforced by the community-scripts engine that the script loads when it runs, not by OmniViewPlus. When Proxmox VE publishes a newer release, the engine decides when to accept it ([platform notes](https://community-scripts.org/docs/misc/platforms)).
- The container runs Debian 13, unprivileged, with 1 CPU core, 512 MB of memory and a 4 GB disk unless you change them during setup.
- OmniViewPlus is not listed on community-scripts.org yet. The script runs from this project's repository.

## Install

1. Open a shell on a Proxmox VE node as root: in the web interface select the node, then **Shell**, or connect with SSH.
2. Run:

   ```sh
   bash -c "$(curl -fsSL https://raw.githubusercontent.com/tsix2019/omniviewplus/main/packaging/proxmox/ct/omniviewplus.sh)"
   ```

   Choose the default settings, or change CPU, memory, disk, network and storage in the advanced settings.
3. The script ends with the address of the web panel, `http://<container IP>:4399`. Open it right away and create the administrator account. Until you do, anyone who can reach port `4399` can claim the hub.

What the script does: it loads the community-scripts engine from `github.com/community-scripts/core`, creates the container, installs the latest `ovp-hub_<version>_linux_<arch>.tar.gz` from the GitHub releases of OmniViewPlus into `/opt/ovp-hub`, writes the configuration and a systemd service, and starts it. You can read the scripts before you run them in [packaging/proxmox](https://github.com/tsix2019/omniviewplus/tree/main/packaging/proxmox).

### Monitor the Proxmox host

The container runs only the hub. To see the Proxmox host in the panel, install the agent on the host:

1. In the panel go to **Settings → Devices**, click **Add device** and copy the Linux command.
2. Run it in the shell of the Proxmox VE node, not inside the container. It installs the agent as the systemd service `ovp-agent` in `/opt/ovp-agent`, running as the unprivileged user `ovp-agent`.
3. Repeat this on every node of a cluster. For many nodes, create an enrollment token and use one command everywhere, see [Install with the script](/guide/install-script).

To monitor a guest (a container or a virtual machine) as a device of its own, run the same command inside that guest.

## Configuration

| Path inside the container | Content |
|---|---|
| `/opt/ovp-hub/ovp-hub` | The hub |
| `/opt/ovp-hub/agents/` | Agent binaries that the hub serves to install commands |
| `/opt/ovp-hub/.env` | Configuration, as `OVP_*` environment variables |
| `/opt/ovp-hub/data/` | Database, backups and the master key `master.key` |
| `/etc/systemd/system/ovp-hub.service` | The service `ovp-hub` |

The script writes this `.env`:

```sh
OVP_LISTEN=:4399
OVP_DATA_DIR=/opt/ovp-hub/data
OVP_INSTALL_TYPE=package
```

Every hub setting has an environment variable, listed in [Hub configuration](/reference/hub-config). To change one, open the container's console (`pct enter <CTID>` on the node), edit `/opt/ovp-hub/.env`, then run `systemctl restart ovp-hub`. Set at least `OVP_PUBLIC_URL` when the hub is reachable under a name or behind a reverse proxy, so that install commands and notification links use that address:

```sh
OVP_PUBLIC_URL=https://mon.example.com
```

Keep `OVP_INSTALL_TYPE=package`. It tells the hub that the script, not the hub, replaces the program (see Upgrade).

The service runs as root inside the container, which is the community-scripts convention. In an unprivileged container that root user is mapped to an unprivileged user on the host.

The hub writes a database backup to `/opt/ovp-hub/data/backups` once a day. A Proxmox VE backup of the container (`vzdump`) contains the data, the configuration and the master key together.

## Upgrade

In this container the hub never replaces itself. The panel tells you when a new version is out, and `ovp-hub update` prints guidance instead of downloading anything.

To upgrade, open the container's console and run:

```sh
update
```

The command checks GitHub for a newer release. If there is one, it stops the service, replaces everything in `/opt/ovp-hub` except `data/` and `.env`, and starts the service again. Take a snapshot or backup of the container first.

Two things to know about `update`:

- It was written into the container when the container was created. It downloads `ct/omniviewplus.sh` from this project's repository and runs its update part.
- Before that it asks `community-scripts.org` whether the script has been withdrawn there. OmniViewPlus is not listed, so the answer is "unknown" and the update goes ahead. If the site cannot be reached, the update also goes ahead.

The agent on the Proxmox host is a normal binary install. It upgrades itself when you start an upgrade from the panel, or with `ovp-agent update` on the host. See [Update checks](/guide/update-checks).

## Uninstall

The hub: on the Proxmox VE node stop and delete the container. This deletes all monitoring data with it.

```sh
pct stop <CTID>
pct destroy <CTID>
```

The agent on the host:

```sh
ovp-agent uninstall
rm -rf /etc/ovp-agent /var/lib/ovp-agent
```

`ovp-agent uninstall` removes the service and the program and keeps the configuration and state, which the second command deletes. The system user `ovp-agent` may remain; remove it with `userdel ovp-agent` if you like.

## Known limitations

- The script is not listed on community-scripts.org. Their rules accept applications that are at least six months old and have at least 1,000 GitHub stars, so the listing will come later. Until then the script runs from this repository.
- The script and the `update` command load the community-scripts engine from GitHub every time they run. A change there can break them. Report such a problem to OmniViewPlus first.
- Only the hub has a container script. The agent on the host and in guests is installed with the regular install command.
- A hub on the same host cannot tell you that this host went down: it goes down with it. If you need that alert, run the hub on another machine.

## Verification status

**Not verified.**

The scripts pass static checks in CI (bash syntax, shellcheck and the community-scripts rules that can be checked automatically), but nobody has run them on a real Proxmox VE host yet. If you do, please open an issue with your Proxmox VE version and the result.
````

- [ ] **Step 5: 写 Kubernetes 英文页**

创建 `site/guide/install-kubernetes.md`：

````markdown
# Kubernetes

The Helm chart runs the hub as a StatefulSet with a persistent volume and, optionally, the agent as a DaemonSet on every node. It uses the same container images as [Install with Docker](/guide/install-docker).

## Supported versions

- Kubernetes 1.25 or newer.
- Helm 3.8 or newer (the chart is distributed as an OCI artifact), or Helm 4.
- Linux nodes on `amd64`, `arm64` or `arm/v7` for the hub. The agent image additionally runs on `386` and `riscv64`.
- Each chart version is published with the OmniViewPlus release of the same number and installs the images of that release. Find the versions on the [releases page](https://github.com/tsix2019/omniviewplus/releases).

## Install

1. Install the hub. Replace `<version>` with a release number such as `1.2.0`:

   ```sh
   helm install ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version <version> \
     --namespace monitoring --create-namespace
   ```

2. Open the web panel and create the administrator account right away. Until you do, anyone who can reach the hub can claim it. Without an Ingress, forward a local port:

   ```sh
   kubectl -n monitoring port-forward svc/ovp-omniviewplus-hub 4399:4399
   ```

   Then open `http://127.0.0.1:4399`.

3. Monitor the nodes of the cluster. In the panel go to **Settings → Devices**, create an enrollment token that can be used at least once per node, and store it in a Secret:

   ```sh
   kubectl -n monitoring create secret generic ovp-enroll --from-literal=enroll-token=<token>
   ```

   The agent pods use the host network, the host PID namespace and read-only `hostPath` mounts. If your cluster enforces the Pod Security Standards, the namespace must allow the `privileged` level ([Pod Security Standards](https://kubernetes.io/docs/concepts/security/pod-security-standards/)):

   ```sh
   kubectl label namespace monitoring pod-security.kubernetes.io/enforce=privileged --overwrite
   ```

   Then turn the agent on:

   ```sh
   helm upgrade ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version <version> \
     --namespace monitoring --reuse-values \
     --set agent.enabled=true --set agent.existingSecret=ovp-enroll
   ```

   Each node appears in the overview about 30 seconds after its agent pod starts.

The chart prints these steps again after `helm install`.

### A values file for a typical setup

Keep your settings in a file instead of `--set` flags:

```yaml
# ovp-values.yaml
hub:
  publicUrl: https://mon.example.com
  # Pod network of your ingress controller, so that the hub trusts its X-Forwarded-* headers.
  trustedProxies: 10.42.0.0/16
  ingress:
    enabled: true
    className: traefik
    host: mon.example.com
    tlsSecretName: mon-example-com-tls
  persistence:
    size: 10Gi
agent:
  enabled: true
  existingSecret: ovp-enroll
  nodeSelector:
    kubernetes.io/os: linux
  # Also run on control-plane nodes and other tainted nodes.
  tolerations:
    - operator: Exists
```

```sh
helm upgrade --install ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version <version> \
  --namespace monitoring --create-namespace -f ovp-values.yaml
```

## Configuration

`helm show values oci://ghcr.io/tsix2019/charts/omniviewplus --version <version>` prints every setting with a comment. The ones you are most likely to change:

| Value | Default | Meaning |
|---|---|---|
| `hub.enabled` | `true` | Deploy the hub. Set to `false` to run only the agent against a hub elsewhere. |
| `hub.image.tag` | empty | Image tag. Empty means the release the chart was published with. |
| `hub.publicUrl` | empty | Address users and agents reach the hub at. Sets `OVP_PUBLIC_URL`. |
| `hub.trustedProxies` | empty | Comma-separated CIDRs whose `X-Forwarded-*` headers the hub trusts. Sets `OVP_TRUSTED_PROXIES`. |
| `hub.extraEnv` | `[]` | More environment variables, for example `[{name: OVP_RETENTION_RAW, value: 48h}]`. |
| `hub.envFromSecret` | empty | Name of a Secret whose keys become environment variables, for example `OVP_MASTER_KEY`. |
| `hub.service.type`, `hub.service.port` | `ClusterIP`, `4399` | The hub's Service. |
| `hub.ingress.enabled` | `false` | Create an Ingress. |
| `hub.ingress.className`, `hub.ingress.host`, `hub.ingress.tlsSecretName`, `hub.ingress.annotations` | empty, `mon.example.com`, empty, `{}` | IngressClass, host name, TLS Secret and controller annotations. |
| `hub.persistence.enabled` | `true` | Keep the data on a PersistentVolumeClaim. With `false` the data is lost when the pod is deleted. |
| `hub.persistence.size`, `hub.persistence.storageClass` | `5Gi`, empty | Size and StorageClass of the claim. Empty uses the cluster default. |
| `hub.persistence.existingClaim` | empty | Use an existing claim instead of creating one. |
| `agent.enabled` | `false` | Run the agent on every node. |
| `agent.hubUrl` | empty | Hub address for the agents. Empty means the hub of this release, through its Service inside the cluster. Required when `hub.enabled` is `false`. |
| `agent.existingSecret`, `agent.secretKey` | empty, `enroll-token` | Secret and key that hold the enrollment token. |
| `agent.enrollToken` | empty | The token itself; the chart then creates the Secret. Prefer `agent.existingSecret`, so the token does not end up in a values file. |
| `agent.state.hostPath` | `/var/lib/ovp-agent` | Directory on each node that keeps the agent's identity, so a node stays the same device when its pod is recreated. Empty uses an `emptyDir`: every new pod then registers as a new device. |
| `agent.extraEnv` | `[]` | More environment variables for the agent, for example `[{name: OVP_COLLECTORS, value: "all,-diskio"}]`. |
| `agent.nodeSelector`, `agent.tolerations`, `agent.resources` | `{}`, `[]`, `{}` | Where the agent runs and how much it may use. |

Every hub and agent setting has an `OVP_*` environment variable, described in [Hub configuration](/reference/hub-config) and [Agent configuration](/reference/agent-config). Pass the ones the chart has no value for through `hub.extraEnv` and `agent.extraEnv`.

The hub keeps long-lived connections open: a WebSocket per agent and a live-update stream per open panel. Your Ingress controller must support WebSockets, and its read or idle timeout must not cut connections after a few seconds. Set the controller-specific annotations in `hub.ingress.annotations`. If you use the Gateway API instead of Ingress, leave `hub.ingress.enabled` off and point your own HTTPRoute at the Service `ovp-omniviewplus-hub`, port `http`.

The agents inside the cluster connect to the hub's Service directly, not through the Ingress.

## Upgrade

The hub and the agents in the cluster never replace themselves: the images report themselves as a Docker install. The panel tells you when a new version is out. To upgrade both, install the chart of the new release:

```sh
helm upgrade ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version <new version> \
  --namespace monitoring --reuse-values
```

There is a single hub pod, so the panel is unavailable for the few seconds the new pod needs to start. Agents keep their measurements meanwhile and send them after reconnecting.

To take a backup of the database before an upgrade:

```sh
kubectl -n monitoring exec ovp-omniviewplus-hub-0 -- /opt/ovp-hub/ovp-hub backup /data/before-upgrade.db
```

The file stays on the hub's volume. Copy it off the cluster with `kubectl -n monitoring cp ovp-omniviewplus-hub-0:/data/before-upgrade.db ./before-upgrade.db`.

## Uninstall

```sh
helm uninstall ovp --namespace monitoring
```

Helm leaves three things behind on purpose:

- The claim `data-ovp-omniviewplus-hub-0` with the database and the master key. Kubernetes does not delete the volumes of a StatefulSet ([StatefulSet limitations](https://kubernetes.io/docs/concepts/workloads/controllers/statefulset/#limitations)). Delete it when you no longer need the data: `kubectl -n monitoring delete pvc data-ovp-omniviewplus-hub-0`.
- The Secret `ovp-enroll`, which you created yourself: `kubectl -n monitoring delete secret ovp-enroll`.
- The directory `/var/lib/ovp-agent` on every node that ran the agent. Remove it on the nodes if you want the nodes to register as new devices later.

## Known limitations

- One hub pod only. The hub stores its data in SQLite and cannot run as several replicas. With a `ReadWriteOnce` volume, the pod can move to another node only if the volume can follow it.
- The agent needs the host network, the host PID namespace and read-only host mounts, so its namespace must allow privileged pods.
- In a pod the agent reports the node's CPU, memory, disks, disk I/O and network. Collectors that need more access to the node than read-only mounts, or the container runtime's socket, report their metrics as unsupported. The chart does not mount the container runtime socket.
- The images do not upgrade themselves. Upgrades happen only through a new chart version.
- The chart creates no NetworkPolicy, no Gateway API route and no Prometheus ServiceMonitor.
- Windows nodes are not supported. On mixed clusters set `agent.nodeSelector` to `kubernetes.io/os: linux`, as in the example above.

## Verification status

**Not verified.**

CI lints the chart, renders it with several sets of values and validates every result against the Kubernetes 1.31 schemas with kubeconform. Nobody has installed it on a real cluster yet. If you do, please open an issue with your Kubernetes distribution and version and the result.
````

- [ ] **Step 6: 写包管理器英文页**

创建 `site/guide/install-packages.md`：

````markdown
# Package managers: Homebrew, Scoop, WinGet

The agent `ovp-agent` is available from three package managers. The package manager installs and upgrades the program; `ovp-agent install` then registers it as a system service, exactly as with the [install script](/guide/install-script).

Only the agent is packaged. Run the hub with [Docker](/guide/install-docker) or as a [plain binary](/guide/install-script).

## Supported versions

| Package manager | Systems | Package |
|---|---|---|
| Homebrew | macOS on Apple silicon and Intel; Linux on `amd64` and `arm64` | cask `tsix2019/omniviewplus/ovp-agent` |
| Scoop | Windows 10 and 11 on `amd64` and `arm64` | `ovp-agent` in the bucket `tsix2019` |
| WinGet | Windows 10 and 11 on `amd64` and `arm64` | `tsix2019.OmniViewPlusAgent`, **not yet available** (see Known limitations) |

- Homebrew 7.0.11 or newer is needed: the generated cask uses a directive that older versions do not know. On Linux, Homebrew installs casks only in its recent versions; if `brew` refuses, use the [install script](/guide/install-script) instead.
- Pre-releases (versions such as `1.0.0-rc.1`) are not published to package managers.

## Install

You need the hub's address and a token from the panel. Under **Settings → Devices** either create an enrollment token (one token for many machines) or click **Add device** and copy the device token from the command it shows. The examples use an enrollment token with `--enroll-token`; with a device token use `--token` instead.

### Homebrew

```sh
brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages
brew install --cask tsix2019/omniviewplus/ovp-agent
ovp-agent version
```

Register the service:

```sh
sudo "$(brew --prefix)/bin/ovp-agent" install --hub https://mon.example.com --enroll-token <token>
```

On macOS the service is a launchd daemon running as root. On Linux it is the systemd service `ovp-agent`, running as the user `ovp-agent`.

Always start the Homebrew copy through `"$(brew --prefix)/bin/ovp-agent"` when you use `sudo`. `sudo` may not search Homebrew's directory, and after the first `install` a plain `ovp-agent` can find the service's own copy in `/usr/local/bin` instead of the one Homebrew manages.

### Scoop

```powershell
scoop bucket add omniviewplus https://github.com/tsix2019/omniviewplus-packages
scoop install omniviewplus/ovp-agent
ovp-agent version
```

Register the service from a PowerShell window opened with **Run as administrator**:

```powershell
ovp-agent install --hub https://mon.example.com --enroll-token <token>
```

### WinGet

Once the package is listed in the WinGet community repository (see Known limitations):

```powershell
winget install --id tsix2019.OmniViewPlusAgent
```

Open a new terminal so that `ovp-agent` is on the `PATH`, then register the service from an elevated PowerShell window as shown for Scoop.

### What `ovp-agent install` does here

On Windows, Scoop and WinGet keep the program in your user profile, which the service account cannot read. `ovp-agent install` therefore copies the program to `%ProgramFiles%\OmniViewPlus\agent\ovp-agent.exe` and registers the service `OmniViewPlusAgent`. On macOS and Linux it copies the program to the location the service runs from; on Intel Macs, where Homebrew already links `ovp-agent` into `/usr/local/bin`, the service runs Homebrew's link directly.

Next to the copy it writes a small file, `ovp-agent.exe.managed-by` (`ovp-agent.managed-by` on macOS and Linux), that names the package manager. That is how the service knows it must not replace itself (see Upgrade).

## Configuration

`ovp-agent install` writes the settings it was started with to the configuration file:

| System | Configuration file |
|---|---|
| Linux | `/etc/ovp-agent/config.yaml` |
| macOS | `/usr/local/etc/ovp-agent/config.yaml` |
| Windows | `%ProgramData%\OmniViewPlus\agent\config.yaml` |

All settings are described in [Agent configuration](/reference/agent-config). After editing the file, run `ovp-agent install` again without arguments, as in Upgrade below. It keeps the file and restarts the service.

To try the agent without a service, run it in the foreground: `ovp-agent run --hub https://mon.example.com --enroll-token <token>`.

How the agent knows that a package manager owns it, in this order:

1. The environment variable `OVP_INSTALL_TYPE`, if it is set to `package` or `docker`.
2. The file `<program>.managed-by` next to the program, written by `ovp-agent install`.
3. The directory of the program: Homebrew's `Caskroom` or `Cellar`, Scoop's `scoop\apps`, WinGet's `WinGet\Packages` or `WinGet\Links`.

Otherwise it is a plain binary install that may replace itself.

## Upgrade

Upgrade with the package manager:

| Package manager | Command |
|---|---|
| Homebrew | `brew upgrade --cask ovp-agent` |
| Scoop | `scoop update` and then `scoop update ovp-agent` |
| WinGet | `winget upgrade --id tsix2019.OmniViewPlusAgent` |

An agent installed this way never replaces itself. An upgrade started from the panel is refused, and `ovp-agent update` (also with `--check`) only prints the command above for your package manager.

The service keeps running the copy made by `ovp-agent install` until you run that command again. After every upgrade, with Homebrew:

```sh
sudo "$(brew --prefix)/bin/ovp-agent" install
```

On Windows, run `ovp-agent install` from an elevated PowerShell window. Without arguments it reuses the configuration file, copies the new version into place and restarts the service.

## Uninstall

Remove the service first, then the package:

```sh
sudo "$(brew --prefix)/bin/ovp-agent" uninstall
brew uninstall --cask ovp-agent
```

```powershell
# elevated PowerShell
ovp-agent uninstall
scoop uninstall ovp-agent        # or: winget uninstall --id tsix2019.OmniViewPlusAgent
```

`ovp-agent uninstall` keeps the configuration file and the state directory. Delete them if you do not plan to reinstall: the configuration directories are listed under Configuration, the state directory under [Agent configuration](/reference/agent-config). Finally delete the device in the panel.

## Known limitations

- WinGet: the manifests are generated for every release, but they reach the WinGet community repository only after a maintainer submits them and Microsoft's review accepts them. Until then `winget install tsix2019.OmniViewPlusAgent` finds nothing; use Scoop or the [install script](/guide/install-script).
- macOS: the program is not signed with an Apple developer certificate. The cask removes the quarantine attribute after installing so that macOS runs it. A future macOS version may stop allowing this. If macOS reports that `ovp-agent` is damaged, use the install script and open an issue.
- After a package upgrade the service runs the old version until you run `ovp-agent install` again (see Upgrade).
- If you moved Scoop to a directory whose path does not contain `scoop\apps`, the agent cannot tell that Scoop owns it. It then behaves like a downloaded binary and may replace itself, after which Scoop reports an outdated version. Keep Scoop's default location, or run `ovp-agent update` yourself instead of `scoop update ovp-agent`.
- Only the agent is packaged.

## Verification status

**Not verified.**

CI builds the Homebrew cask, the Scoop manifest and the WinGet manifests for every change and checks their contents. Nobody has installed the published packages on a real machine yet. If you do, please open an issue with your operating system version, the package manager and its version, and the result.
````

- [ ] **Step 7: 运行检查**

Run:

```bash
cd site && node scripts/check-docs.mjs; echo "exit=$?"
```

Expected（中文页在任务 9 写出，此时只剩缺中文页的 6 条）：

```
check-docs: zh/guide/install-proxmox.md: page is missing
check-docs: zh/guide/install-kubernetes.md: page is missing
check-docs: zh/guide/install-packages.md: page is missing
check-docs: guide/install-kubernetes.md: no Chinese counterpart at zh/guide/install-kubernetes.md
check-docs: guide/install-packages.md: no Chinese counterpart at zh/guide/install-packages.md
check-docs: guide/install-proxmox.md: no Chinese counterpart at zh/guide/install-proxmox.md
check-docs: 6 problem(s)
exit=1
```

（「no Chinese counterpart」三行的先后取决于目录遍历顺序。）没有任何 `platform page` 或 `first line under` 的报错，说明三个英文页的结构合规。

再核对页面里的命令与产物一致（这几条字符串都应各至少出现一次）：

```bash
grep -c 'packaging/proxmox/ct/omniviewplus.sh' guide/install-proxmox.md
grep -c 'oci://ghcr.io/tsix2019/charts/omniviewplus' guide/install-kubernetes.md
grep -c 'ovp-omniviewplus-hub' guide/install-kubernetes.md
grep -cE 'brew upgrade --cask ovp-agent|scoop update ovp-agent|winget upgrade --id tsix2019.OmniViewPlusAgent' guide/install-packages.md
grep -nE '\{\{' guide/install-proxmox.md guide/install-kubernetes.md guide/install-packages.md || echo "no mustache"
```

Expected: 前四条输出的数字都大于 0；最后一条输出 `no mustache`。

- [ ] **Step 8: 提交**

本任务之后 `pnpm run check` 仍因缺中文页而失败，任务 8–10 应在同一个 PR 中合入。

```bash
git add site/scripts/check-docs.mjs site/guide/install-proxmox.md site/guide/install-kubernetes.md site/guide/install-packages.md
git commit -m "docs: add the Proxmox VE, Kubernetes and package manager pages"
```

---

### Task 9: 三个中文平台页

**Files:**
- Create: `site/zh/guide/install-proxmox.md`
- Create: `site/zh/guide/install-kubernetes.md`
- Create: `site/zh/guide/install-packages.md`

**Interfaces:**
- Consumes: 任务 8 的三个英文页（逐段对应，命令与代码块逐字相同）；任务 8 的第 5 项检查（中文二级标题 `## 适用版本`、`## 安装步骤`、`## 配置`、`## 升级`、`## 卸载`、`## 已知限制`、`## 验证状态`，状态行 `**未验证。**`）；第 1 期中文页的链接写法 `/zh/guide/…`、`/zh/reference/…`；中文界面里面板路径写作「设置 → 设备」与「添加设备」（第 1 期中文快速开始页的写法；任务 0 Step 8 已确认 `site/zh/guide/` 存在，如中文页里实际用的菜单名不同，以实际为准）。
- Produces: 三个中文页面，验证状态均为 `**未验证。**`。`check-docs.mjs` 从此通过。

写作约束同任务 8。

- [ ] **Step 1: 写 Proxmox VE 中文页**

创建 `site/zh/guide/install-proxmox.md`：

````markdown
# Proxmox VE

本页在 Proxmox VE 上用一个 Debian LXC 容器运行服务端。容器由一个按 [Proxmox VE Helper-Scripts](https://community-scripts.org) 引擎编写的脚本创建。Proxmox 宿主机本身用普通的采集端监控。

## 适用版本

- Proxmox VE 8.0–8.9 与 9.0–9.2，amd64 或 arm64。这个范围由脚本运行时加载的 community-scripts 引擎检查，不由 OmniViewPlus 决定；Proxmox VE 发布新版本后何时放行，由引擎决定（[平台说明](https://community-scripts.org/docs/misc/platforms)）。
- 容器默认是 Debian 13、非特权、1 核、512 MB 内存、4 GB 磁盘，可以在安装时修改。
- OmniViewPlus 目前还没有被 community-scripts.org 收录，脚本直接从本项目仓库运行。

## 安装步骤

1. 以 root 身份打开 Proxmox VE 节点的终端：在网页界面中选中节点，点「Shell」；或用 SSH 登录。
2. 执行：

   ```sh
   bash -c "$(curl -fsSL https://raw.githubusercontent.com/tsix2019/omniviewplus/main/packaging/proxmox/ct/omniviewplus.sh)"
   ```

   选择默认设置，或在高级设置里调整 CPU、内存、磁盘、网络和存储。
3. 脚本最后打印网页面板地址 `http://<容器 IP>:4399`。请立即打开并创建管理员账号。在此之前，任何能访问 `4399` 端口的人都可以抢先占用这个服务端。

脚本做了什么：从 `github.com/community-scripts/core` 加载 community-scripts 引擎，创建容器，从 OmniViewPlus 的 GitHub 发布页下载最新的 `ovp-hub_<版本>_linux_<架构>.tar.gz` 并解压到 `/opt/ovp-hub`，写入配置和 systemd 服务并启动。运行之前可以在 [packaging/proxmox](https://github.com/tsix2019/omniviewplus/tree/main/packaging/proxmox) 阅读脚本。

### 监控 Proxmox 宿主机

容器里只运行服务端。要在面板里看到 Proxmox 宿主机，需在宿主机上安装采集端：

1. 在面板中进入「设置 → 设备」，点击「添加设备」，复制 Linux 命令。
2. 在 Proxmox VE 节点的终端里执行（不是在容器里）。它把采集端安装为 systemd 服务 `ovp-agent`，程序在 `/opt/ovp-agent`，以非特权用户 `ovp-agent` 运行。
3. 集群的每个节点都执行一次。节点很多时，创建一个注册令牌，所有节点用同一条命令，见[脚本安装](/zh/guide/install-script)。

要把某个客户机（容器或虚拟机）单独作为一台设备监控，在该客户机里执行同样的命令。

## 配置

| 容器内路径 | 内容 |
|---|---|
| `/opt/ovp-hub/ovp-hub` | 服务端程序 |
| `/opt/ovp-hub/agents/` | 服务端提供给安装命令下载的采集端程序 |
| `/opt/ovp-hub/.env` | 配置，形式为 `OVP_*` 环境变量 |
| `/opt/ovp-hub/data/` | 数据库、备份和主密钥 `master.key` |
| `/etc/systemd/system/ovp-hub.service` | 服务 `ovp-hub` |

脚本写入的 `.env`：

```sh
OVP_LISTEN=:4399
OVP_DATA_DIR=/opt/ovp-hub/data
OVP_INSTALL_TYPE=package
```

服务端的每一项设置都有对应的环境变量，见[服务端配置](/zh/reference/hub-config)。修改方法：打开容器的控制台（在节点上执行 `pct enter <CTID>`），编辑 `/opt/ovp-hub/.env`，然后执行 `systemctl restart ovp-hub`。如果服务端通过域名或反向代理访问，至少要设置 `OVP_PUBLIC_URL`，这样安装命令和通知里的链接才会使用这个地址：

```sh
OVP_PUBLIC_URL=https://mon.example.com
```

请保留 `OVP_INSTALL_TYPE=package`。它告诉服务端：替换程序的是脚本，不是服务端自己（见「升级」）。

服务在容器内以 root 运行，这是 community-scripts 的惯例。在非特权容器里，这个 root 映射为宿主机上的一个非特权用户。

服务端每天把数据库备份到 `/opt/ovp-hub/data/backups`。对容器做 Proxmox VE 备份（`vzdump`）会把数据、配置和主密钥一起备份。

## 升级

在这个容器里，服务端从不自行替换程序。有新版本时面板会提示，`ovp-hub update` 也只打印说明，不下载任何东西。

升级方法：打开容器控制台，执行：

```sh
update
```

该命令到 GitHub 检查是否有更新的版本。有则停止服务，替换 `/opt/ovp-hub` 中除 `data/` 和 `.env` 以外的全部内容，再启动服务。升级前请先给容器做快照或备份。

关于 `update` 需要知道两点：

- 它是创建容器时写进容器的，会从本项目仓库下载 `ct/omniviewplus.sh` 并执行其中的升级部分。
- 执行前它会向 `community-scripts.org` 查询该脚本是否已被下架。OmniViewPlus 未被收录，查询结果是「未知」，升级照常进行；网站无法访问时也照常进行。

Proxmox 宿主机上的采集端是普通的二进制安装，在面板中发起升级、或在宿主机上执行 `ovp-agent update` 时会自行升级。见[检查更新](/zh/guide/update-checks)。

## 卸载

服务端：在 Proxmox VE 节点上停止并删除容器。全部监控数据会随之删除。

```sh
pct stop <CTID>
pct destroy <CTID>
```

宿主机上的采集端：

```sh
ovp-agent uninstall
rm -rf /etc/ovp-agent /var/lib/ovp-agent
```

`ovp-agent uninstall` 删除服务和程序，保留配置和状态，第二条命令删除它们。系统用户 `ovp-agent` 可能仍然存在，需要时用 `userdel ovp-agent` 删除。

## 已知限制

- 脚本尚未被 community-scripts.org 收录。对方只收录发布满六个月、GitHub 星标不少于 1000 的应用，所以收录要等以后。在此之前脚本从本仓库运行。
- 脚本和 `update` 命令每次运行都从 GitHub 加载 community-scripts 引擎，对方的改动可能导致它们失效。遇到这种问题请先向 OmniViewPlus 反馈。
- 只有服务端有容器脚本。宿主机和客户机上的采集端用普通的安装命令安装。
- 与宿主机同在一台机器上的服务端无法告诉你这台宿主机宕机了，因为它会跟着一起停掉。需要这类告警时，把服务端放在另一台机器上。

## 验证状态

**未验证。**

脚本在 CI 中通过了静态检查（bash 语法、shellcheck，以及 community-scripts 规则中能自动检查的部分），但还没有人在真实的 Proxmox VE 主机上运行过。如果你运行过，欢迎提交 issue，写明 Proxmox VE 版本和结果。
````

- [ ] **Step 2: 写 Kubernetes 中文页**

创建 `site/zh/guide/install-kubernetes.md`：

````markdown
# Kubernetes

Helm chart 把服务端作为带持久卷的 StatefulSet 运行，并可选地把采集端作为 DaemonSet 运行在每个节点上。它使用的镜像与 [Docker 安装](/zh/guide/install-docker)相同。

## 适用版本

- Kubernetes 1.25 及以上。
- Helm 3.8 及以上（chart 以 OCI 制品发布），或 Helm 4。
- 服务端需要 `amd64`、`arm64` 或 `arm/v7` 的 Linux 节点；采集端镜像另外支持 `386` 和 `riscv64`。
- 每个 chart 版本随同号的 OmniViewPlus 版本发布，安装的就是该版本的镜像。版本号见[发布页](https://github.com/tsix2019/omniviewplus/releases)。

## 安装步骤

1. 安装服务端。把 `<version>` 换成一个版本号，例如 `1.2.0`：

   ```sh
   helm install ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version <version> \
     --namespace monitoring --create-namespace
   ```

2. 打开网页面板，立即创建管理员账号。在此之前，任何能访问服务端的人都可以抢先占用它。没有 Ingress 时，先转发一个本地端口：

   ```sh
   kubectl -n monitoring port-forward svc/ovp-omniviewplus-hub 4399:4399
   ```

   然后打开 `http://127.0.0.1:4399`。

3. 监控集群的节点。在面板中进入「设置 → 设备」，创建一个可用次数不少于节点数的注册令牌，存进 Secret：

   ```sh
   kubectl -n monitoring create secret generic ovp-enroll --from-literal=enroll-token=<token>
   ```

   采集端 Pod 使用宿主机网络、宿主机 PID 命名空间和只读的 `hostPath` 挂载。如果集群启用了 Pod 安全标准，该命名空间必须允许 `privileged` 级别（[Pod 安全标准](https://kubernetes.io/docs/concepts/security/pod-security-standards/)）：

   ```sh
   kubectl label namespace monitoring pod-security.kubernetes.io/enforce=privileged --overwrite
   ```

   然后启用采集端：

   ```sh
   helm upgrade ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version <version> \
     --namespace monitoring --reuse-values \
     --set agent.enabled=true --set agent.existingSecret=ovp-enroll
   ```

   采集端 Pod 启动约 30 秒后，对应节点出现在总览中。

`helm install` 之后，chart 会再打印一遍这些步骤。

### 常见部署的取值文件

把设置写在文件里，而不是用 `--set`：

```yaml
# ovp-values.yaml
hub:
  publicUrl: https://mon.example.com
  # Pod network of your ingress controller, so that the hub trusts its X-Forwarded-* headers.
  trustedProxies: 10.42.0.0/16
  ingress:
    enabled: true
    className: traefik
    host: mon.example.com
    tlsSecretName: mon-example-com-tls
  persistence:
    size: 10Gi
agent:
  enabled: true
  existingSecret: ovp-enroll
  nodeSelector:
    kubernetes.io/os: linux
  # Also run on control-plane nodes and other tainted nodes.
  tolerations:
    - operator: Exists
```

```sh
helm upgrade --install ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version <version> \
  --namespace monitoring --create-namespace -f ovp-values.yaml
```

## 配置

`helm show values oci://ghcr.io/tsix2019/charts/omniviewplus --version <version>` 会打印全部设置及注释。最常改动的几项：

| 取值 | 默认 | 含义 |
|---|---|---|
| `hub.enabled` | `true` | 部署服务端。设为 `false` 时只运行采集端，连接别处的服务端。 |
| `hub.image.tag` | 空 | 镜像标签。为空表示 chart 发布时对应的版本。 |
| `hub.publicUrl` | 空 | 用户和采集端访问服务端的地址，设置 `OVP_PUBLIC_URL`。 |
| `hub.trustedProxies` | 空 | 逗号分隔的 CIDR，服务端只信任这些来源的 `X-Forwarded-*` 头，设置 `OVP_TRUSTED_PROXIES`。 |
| `hub.extraEnv` | `[]` | 额外的环境变量，例如 `[{name: OVP_RETENTION_RAW, value: 48h}]`。 |
| `hub.envFromSecret` | 空 | 一个 Secret 的名字，其中每个键都成为环境变量，例如 `OVP_MASTER_KEY`。 |
| `hub.service.type`、`hub.service.port` | `ClusterIP`、`4399` | 服务端的 Service。 |
| `hub.ingress.enabled` | `false` | 创建 Ingress。 |
| `hub.ingress.className`、`hub.ingress.host`、`hub.ingress.tlsSecretName`、`hub.ingress.annotations` | 空、`mon.example.com`、空、`{}` | IngressClass、域名、TLS Secret 和控制器注解。 |
| `hub.persistence.enabled` | `true` | 数据保存在 PersistentVolumeClaim 上。设为 `false` 时删除 Pod 即丢失数据。 |
| `hub.persistence.size`、`hub.persistence.storageClass` | `5Gi`、空 | 卷的大小和 StorageClass，为空时用集群默认值。 |
| `hub.persistence.existingClaim` | 空 | 使用已有的卷声明，不新建。 |
| `agent.enabled` | `false` | 在每个节点上运行采集端。 |
| `agent.hubUrl` | 空 | 采集端连接的服务端地址。为空表示本次发布的服务端，经集群内的 Service 访问。`hub.enabled` 为 `false` 时必填。 |
| `agent.existingSecret`、`agent.secretKey` | 空、`enroll-token` | 存放注册令牌的 Secret 及其键名。 |
| `agent.enrollToken` | 空 | 直接给出令牌，chart 会自建 Secret。建议用 `agent.existingSecret`，免得令牌出现在取值文件里。 |
| `agent.state.hostPath` | `/var/lib/ovp-agent` | 每个节点上保存采集端身份的目录，使 Pod 重建后节点仍是同一台设备。为空则用 `emptyDir`：每个新 Pod 都登记为一台新设备。 |
| `agent.extraEnv` | `[]` | 采集端的额外环境变量，例如 `[{name: OVP_COLLECTORS, value: "all,-diskio"}]`。 |
| `agent.nodeSelector`、`agent.tolerations`、`agent.resources` | `{}`、`[]`、`{}` | 采集端运行在哪些节点、可用多少资源。 |

服务端和采集端的每一项设置都有 `OVP_*` 环境变量，见[服务端配置](/zh/reference/hub-config)和[采集端配置](/zh/reference/agent-config)。chart 没有提供取值的设置，通过 `hub.extraEnv`、`agent.extraEnv` 传入。

服务端会保持长连接：每个采集端一条 WebSocket，每个打开的面板一条实时更新流。Ingress 控制器必须支持 WebSocket，读取超时或空闲超时不能在几秒内就断开连接；控制器相关的注解写在 `hub.ingress.annotations` 里。如果使用 Gateway API 而不是 Ingress，保持 `hub.ingress.enabled` 关闭，自行创建 HTTPRoute 指向 Service `ovp-omniviewplus-hub` 的 `http` 端口。

集群内的采集端直接连接服务端的 Service，不经过 Ingress。

## 升级

集群里的服务端和采集端都不会自行替换程序：镜像把自己报告为 Docker 安装。有新版本时面板会提示。升级两者的方法是安装新版本的 chart：

```sh
helm upgrade ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version <new version> \
  --namespace monitoring --reuse-values
```

服务端只有一个 Pod，新 Pod 启动的几秒内面板不可用。采集端在此期间保留测量数据，重新连上后补传。

升级前备份数据库：

```sh
kubectl -n monitoring exec ovp-omniviewplus-hub-0 -- /opt/ovp-hub/ovp-hub backup /data/before-upgrade.db
```

备份文件留在服务端的卷上。用 `kubectl -n monitoring cp ovp-omniviewplus-hub-0:/data/before-upgrade.db ./before-upgrade.db` 复制到集群外。

## 卸载

```sh
helm uninstall ovp --namespace monitoring
```

Helm 有意留下三样东西：

- 卷声明 `data-ovp-omniviewplus-hub-0`，里面是数据库和主密钥。Kubernetes 不会删除 StatefulSet 的卷（[StatefulSet 的限制](https://kubernetes.io/docs/concepts/workloads/controllers/statefulset/#limitations)）。不再需要这些数据时删除它：`kubectl -n monitoring delete pvc data-ovp-omniviewplus-hub-0`。
- 你自己创建的 Secret `ovp-enroll`：`kubectl -n monitoring delete secret ovp-enroll`。
- 运行过采集端的每个节点上的目录 `/var/lib/ovp-agent`。如果希望这些节点以后作为新设备登记，在节点上删除它。

## 已知限制

- 服务端只能有一个 Pod。它用 SQLite 存储数据，不能运行多个副本。使用 `ReadWriteOnce` 卷时，只有卷能跟着迁移，Pod 才能换到别的节点。
- 采集端需要宿主机网络、宿主机 PID 命名空间和只读的宿主机挂载，所在命名空间必须允许特权 Pod。
- 在 Pod 里，采集端上报节点的 CPU、内存、磁盘、磁盘 I/O 和网络。需要比只读挂载更多权限、或需要容器运行时套接字的采集器，会把相应指标报为「不支持」。chart 不挂载容器运行时套接字。
- 镜像不会自行升级，只能通过新版本的 chart 升级。
- chart 不创建 NetworkPolicy、Gateway API 路由和 Prometheus ServiceMonitor。
- 不支持 Windows 节点。混合集群请把 `agent.nodeSelector` 设为 `kubernetes.io/os: linux`，如上面的示例。

## 验证状态

**未验证。**

CI 会检查 chart（`helm lint`），用几组取值渲染，并用 kubeconform 按 Kubernetes 1.31 的结构定义校验每次渲染的结果。还没有人在真实集群上安装过。如果你安装过，欢迎提交 issue，写明 Kubernetes 发行版、版本和结果。
````

- [ ] **Step 3: 写包管理器中文页**

创建 `site/zh/guide/install-packages.md`：

````markdown
# 包管理器：Homebrew、Scoop、WinGet

采集端 `ovp-agent` 可以通过三种包管理器安装。包管理器负责安装和升级程序；之后用 `ovp-agent install` 把它注册为系统服务，与[脚本安装](/zh/guide/install-script)完全相同。

只有采集端提供了包。服务端请用 [Docker](/zh/guide/install-docker) 或[二进制方式](/zh/guide/install-script)运行。

## 适用版本

| 包管理器 | 系统 | 包 |
|---|---|---|
| Homebrew | macOS（Apple 芯片与 Intel）；Linux（`amd64`、`arm64`） | cask `tsix2019/omniviewplus/ovp-agent` |
| Scoop | Windows 10、11（`amd64`、`arm64`） | bucket `tsix2019` 中的 `ovp-agent` |
| WinGet | Windows 10、11（`amd64`、`arm64`） | `tsix2019.OmniViewPlusAgent`，**暂不可用**（见「已知限制」） |

- 需要 Homebrew 7.0.11 或更高版本：生成的 cask 用到了旧版本不认识的指令。在 Linux 上，只有较新的 Homebrew 才能安装 cask；如果 `brew` 拒绝安装，请改用[安装脚本](/zh/guide/install-script)。
- 预发布版本（如 `1.0.0-rc.1`）不会发布到包管理器。

## 安装步骤

需要服务端地址和面板里的令牌。在「设置 → 设备」中，可以创建一个注册令牌（多台机器共用），也可以点「添加设备」并从它显示的命令里复制设备令牌。下面的示例用注册令牌和 `--enroll-token`；使用设备令牌时改用 `--token`。

### Homebrew

```sh
brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages
brew install --cask tsix2019/omniviewplus/ovp-agent
ovp-agent version
```

注册服务：

```sh
sudo "$(brew --prefix)/bin/ovp-agent" install --hub https://mon.example.com --enroll-token <token>
```

在 macOS 上，服务是以 root 运行的 launchd 守护进程；在 Linux 上是 systemd 服务 `ovp-agent`，以用户 `ovp-agent` 运行。

配合 `sudo` 使用时，始终通过 `"$(brew --prefix)/bin/ovp-agent"` 调用 Homebrew 管理的那一份。`sudo` 未必会搜索 Homebrew 的目录；而且第一次 `install` 之后，直接写 `ovp-agent` 可能找到 `/usr/local/bin` 里服务自己的副本，而不是 Homebrew 管理的那一份。

### Scoop

```powershell
scoop bucket add omniviewplus https://github.com/tsix2019/omniviewplus-packages
scoop install omniviewplus/ovp-agent
ovp-agent version
```

在「以管理员身份运行」打开的 PowerShell 窗口里注册服务：

```powershell
ovp-agent install --hub https://mon.example.com --enroll-token <token>
```

### WinGet

等该包被 WinGet 社区仓库收录之后（见「已知限制」）：

```powershell
winget install --id tsix2019.OmniViewPlusAgent
```

重新打开一个终端，让 `ovp-agent` 出现在 `PATH` 中，然后像 Scoop 一节那样在管理员 PowerShell 窗口里注册服务。

### `ovp-agent install` 在这里做了什么

在 Windows 上，Scoop 和 WinGet 把程序放在你的用户目录里，服务账号读不到。所以 `ovp-agent install` 会把程序复制到 `%ProgramFiles%\OmniViewPlus\agent\ovp-agent.exe`，再注册服务 `OmniViewPlusAgent`。在 macOS 和 Linux 上，它把程序复制到服务运行的位置；Intel Mac 上 Homebrew 已经把 `ovp-agent` 链接到 `/usr/local/bin`，服务就直接运行 Homebrew 的这个链接。

它还会在副本旁写一个小文件 `ovp-agent.exe.managed-by`（macOS 与 Linux 上是 `ovp-agent.managed-by`），记下包管理器的名字。服务据此知道自己不应自行替换程序（见「升级」）。

## 配置

`ovp-agent install` 把启动时的设置写入配置文件：

| 系统 | 配置文件 |
|---|---|
| Linux | `/etc/ovp-agent/config.yaml` |
| macOS | `/usr/local/etc/ovp-agent/config.yaml` |
| Windows | `%ProgramData%\OmniViewPlus\agent\config.yaml` |

全部设置见[采集端配置](/zh/reference/agent-config)。修改文件后，按下面「升级」一节的写法不带参数再执行一次 `ovp-agent install`，它会保留文件并重启服务。

不注册服务、只想试一试时，在前台运行：`ovp-agent run --hub https://mon.example.com --enroll-token <token>`。

采集端按以下顺序判断自己是否归包管理器管理：

1. 环境变量 `OVP_INSTALL_TYPE` 设为 `package` 或 `docker` 时，以它为准。
2. 程序旁有 `ovp-agent install` 写下的 `<程序>.managed-by` 文件。
3. 程序所在目录：Homebrew 的 `Caskroom` 或 `Cellar`，Scoop 的 `scoop\apps`，WinGet 的 `WinGet\Packages` 或 `WinGet\Links`。

都不满足时，视为普通的二进制安装，可以自行替换程序。

## 升级

用包管理器升级：

| 包管理器 | 命令 |
|---|---|
| Homebrew | `brew upgrade --cask ovp-agent` |
| Scoop | 先 `scoop update`，再 `scoop update ovp-agent` |
| WinGet | `winget upgrade --id tsix2019.OmniViewPlusAgent` |

这样安装的采集端从不自行替换程序。从面板发起的升级会被拒绝，`ovp-agent update`（包括加 `--check`）只打印上表中对应包管理器的命令。

在你再次执行 `ovp-agent install` 之前，服务一直运行它当初复制的那一份。所以每次升级之后，使用 Homebrew 时执行：

```sh
sudo "$(brew --prefix)/bin/ovp-agent" install
```

Windows 上在管理员 PowerShell 窗口里执行 `ovp-agent install`。不带参数时，它沿用配置文件，把新版本复制到位并重启服务。

## 卸载

先删除服务，再删除包：

```sh
sudo "$(brew --prefix)/bin/ovp-agent" uninstall
brew uninstall --cask ovp-agent
```

```powershell
# elevated PowerShell
ovp-agent uninstall
scoop uninstall ovp-agent        # or: winget uninstall --id tsix2019.OmniViewPlusAgent
```

`ovp-agent uninstall` 保留配置文件和状态目录。不打算重新安装时删除它们：配置目录见「配置」一节，状态目录见[采集端配置](/zh/reference/agent-config)。最后在面板中删除这台设备。

## 已知限制

- WinGet：每个版本都会生成清单，但要由维护者提交、并通过微软审核，才会进入 WinGet 社区仓库。在此之前 `winget install tsix2019.OmniViewPlusAgent` 找不到这个包；请用 Scoop 或[安装脚本](/zh/guide/install-script)。
- macOS：程序没有用 Apple 开发者证书签名。cask 在安装后去掉隔离属性，macOS 才会运行它；将来的 macOS 版本可能不再允许这样做。如果 macOS 提示 `ovp-agent` 已损坏，请改用安装脚本并提交 issue。
- 包管理器升级之后，在你再次执行 `ovp-agent install` 之前，服务运行的仍是旧版本（见「升级」）。
- 如果把 Scoop 移到了路径中不含 `scoop\apps` 的目录，采集端无法判断它归 Scoop 管理，会表现得像下载的二进制并可能自行替换程序，之后 Scoop 显示的版本就过时了。请使用 Scoop 的默认位置，或者不用 `scoop update ovp-agent`、改为自己执行 `ovp-agent update`。
- 只有采集端提供了包。

## 验证状态

**未验证。**

CI 在每次改动时生成 Homebrew cask、Scoop 清单和 WinGet 清单并检查其内容。还没有人在真实机器上安装过已发布的包。如果你安装过，欢迎提交 issue，写明操作系统版本、包管理器及其版本和结果。
````

- [ ] **Step 4: 运行检查**

Run:

```bash
cd site && node scripts/check-docs.mjs; echo "exit=$?"
grep -nE '\{\{' zh/guide/install-proxmox.md zh/guide/install-kubernetes.md zh/guide/install-packages.md || echo "no mustache"
```

Expected: `check-docs: OK (<页面数> pages, 14 required per language)`（若其他计划已向 `PAGES` 加了条目，数字相应更大）、`exit=0`，然后 `no mustache`。

再逐页比对中英文代码块是否一致（两边的代码块应逐字相同；中文页只翻译正文和表格）：

```bash
cd site
for p in install-proxmox install-kubernetes install-packages; do
  diff <(awk '/^```/{f=!f; print; next} f' "guide/$p.md") <(awk '/^```/{f=!f; print; next} f' "zh/guide/$p.md") >/dev/null && echo "$p: code blocks match" || echo "$p: code blocks differ"
done
```

Expected: 三行都是 `…: code blocks match`。出现 `differ` 时用不带 `>/dev/null` 的 `diff` 看差异，把中文页的代码块改成与英文页一致（中文页 `<容器 IP>` 这类正文里的占位符不在代码块里，不受影响）。

- [ ] **Step 5: 提交**

```bash
git add site/zh/guide/install-proxmox.md site/zh/guide/install-kubernetes.md site/zh/guide/install-packages.md
git commit -m "docs: add the Chinese Proxmox VE, Kubernetes and package manager pages"
```

---

### Task 10: 安装总览页、侧边栏与调研报告回写

**Files:**
- Modify: `site/scripts/check-docs.mjs`（`PAGES` 加 1 项；新增第 6 项检查）
- Create: `site/guide/install-overview.md`
- Create: `site/zh/guide/install-overview.md`
- Modify: `site/.vitepress/locales/en.ts`（`sidebar` 中新增「Installation」分组）
- Modify: `site/.vitepress/locales/zh.ts`（`sidebar` 中新增「安装」分组）
- Modify: `docs/research/2026-12-10-competitive-research.md`（6.2 节表格三行，并在表后加一段核实结论）

**Interfaces:**
- Consumes:
  - 任务 8 的 `check-docs.mjs` 第 5 项检查中的 `platformPages`（全部平台页的英文相对路径，已排序）与 `read(page)`。
  - 任务 8、9 的三个平台页；第 1 期的 `install-docker`、`install-script` 页；第 3 期计划 1–3 的平台页（路径见本计划「前置条件与跨计划约定」的表格；任务 0 Step 8 记下了实际已合入的页面）。
  - 第 1 期 `en.ts`、`zh.ts` 的 `sidebar` 数组，第一个分组是 `Getting started` / `开始使用`。
- Produces:
  - 页面 `/guide/install-overview`、`/zh/guide/install-overview`：支持矩阵与每个平台页的链接。
  - `check-docs.mjs` 第 6 项检查：每个平台页都必须在两种语言的总览页里被链接。以后第 3 期计划 1–3 新增平台页时，漏掉总览页就会被检查出来。
  - 侧边栏分组 `Installation` / `安装`，位于 `Getting started` / `开始使用` 之后。

**尚未合入的平台页的处理（降级写法）：** 总览页和侧边栏只能链接已存在的页面，否则 VitePress 构建会报死链。下面给出的是全部平台都有页面时的完整内容。执行时对照任务 0 Step 8 的记录（或再执行一次 `ls site/guide/ | grep -E '^install-'`），对每个**不存在**的页面：
- 总览页表格里该行的链接 `[名称](/guide/install-xxx)` 改为纯文本 `名称 (documentation not published yet)`，中文页改为 `名称（文档尚未发布）`；该行其余各列保留。
- 侧边栏里删去该页对应的一项。
- 在 PR 描述里列出这些平台。日后添加该页面的计划负责恢复链接和侧边栏项——第 6 项检查会提醒它（页面存在而总览页没有链接时报错）。

实际文件名与本计划的约定不同时（例如计划 3 用了 `install-casaos-zimaos.md`），按实际文件名写链接。

- [ ] **Step 1: 加入总览页与第 6 项检查（先写检查）**

在 `site/scripts/check-docs.mjs` 的 `PAGES` 数组末尾（任务 8 加入的三项之后）加入一项，使这一段成为：

```js
  // Phase 3, plan 4: platform pages.
  'guide/install-proxmox.md',
  'guide/install-kubernetes.md',
  'guide/install-packages.md',
  'guide/install-overview.md',
]
```

在任务 8 加入的第 5 项检查（`for (const page of platformPages) { … }` 循环）之后、汇总块 `if (problems.length > 0) {` 之前插入：

```js
// 6. The installation overview links every platform page in both languages,
// so that a new platform page cannot be forgotten in the support matrix.
for (const [overview, prefix] of [
  ['guide/install-overview.md', '/guide/'],
  ['zh/guide/install-overview.md', '/zh/guide/'],
]) {
  const text = read(overview)
  if (text === null) continue // reported by check 1
  for (const page of platformPages) {
    const link = `](${prefix}${page.slice('guide/'.length, -'.md'.length)})`
    if (!text.includes(link)) problems.push(`${overview}: does not link the platform page ${prefix}${page.slice('guide/'.length)}`)
  }
}
```

- [ ] **Step 2: 运行检查，确认失败**

Run: `cd site && node scripts/check-docs.mjs; echo "exit=$?"`

Expected:

```
check-docs: guide/install-overview.md: page is missing
check-docs: zh/guide/install-overview.md: page is missing
check-docs: 2 problem(s)
exit=1
```

（总览页不存在时第 6 项检查跳过，所以只有这两条。）

- [ ] **Step 3: 写英文总览页**

创建 `site/guide/install-overview.md`（按本任务开头的降级写法处理尚不存在的页面）：

````markdown
# Installation overview

OmniViewPlus has two programs. The **hub** (`ovp-hub`) is the central server with the web panel; you need exactly one. The **agent** (`ovp-agent`) runs on every machine you want to monitor. You can install them in different ways: for example the hub in Docker on a NAS and the agents through the package of each router or server.

If you are unsure, start with the [Quick start](/guide/quick-start): the hub in Docker, agents with the install script.

## Support matrix

| Platform | Hub | Agent | How | Upgrades | Page |
|---|---|---|---|---|---|
| Any Linux host with Docker | Yes | Yes | Container images | New image | [Install with Docker](/guide/install-docker) |
| Linux, macOS, Windows | Yes (Linux service) | Yes | Install script and plain binaries | The programs replace themselves | [Install with the script](/guide/install-script) |
| OpenWrt, ImmortalWrt, iStoreOS | No | Yes | `omniviewplus-agent` and `luci-app-omniviewplus` packages from a signed feed | Router's package manager | [OpenWrt](/guide/install-openwrt) |
| Synology DSM 7 | Yes | Yes | Container Manager project; agent also as an unsigned package | New image, or a new package | [Synology](/guide/install-synology) |
| QNAP | Yes | Yes | Container Station; agent also as a QPKG package | New image, or a new package | [QNAP](/guide/install-qnap) |
| fnOS | Yes | Yes | fnOS app packages | fnOS app center | [fnOS](/guide/install-fnos) |
| unRAID | Yes | Yes | Container templates | unRAID Docker page | [unRAID](/guide/install-unraid) |
| CasaOS, ZimaOS | Yes | Yes | Apps from the OmniViewPlus app store source | CasaOS app store | [CasaOS and ZimaOS](/guide/install-casaos) |
| TrueNAS SCALE | Yes | Yes | Install via YAML | TrueNAS apps | [TrueNAS SCALE](/guide/install-truenas) |
| Proxmox VE | Yes (LXC container) | Yes (on the host, with the install script) | Container script | `update` in the container | [Proxmox VE](/guide/install-proxmox) |
| Kubernetes | Yes (StatefulSet) | Yes (DaemonSet) | Helm chart | New chart version | [Kubernetes](/guide/install-kubernetes) |
| macOS, Linux (Homebrew); Windows (Scoop, WinGet) | No | Yes | Packages | The package manager | [Package managers](/guide/install-packages) |

"Upgrades" says who replaces the program. Only the plain binaries of the install script replace themselves. Every other way reports itself as a package or Docker install: the panel then shows when a new version is out, and `ovp-hub update` or `ovp-agent update` tells you how to upgrade on that platform instead of replacing anything.

## Verification status

Every platform page ends with a section that says whether the steps on that page have been carried out on a real device or an official image, and on which model or version. "Not verified" means exactly that: the packaging is built and checked automatically, but nobody has walked through the page on real hardware yet. Reports from your own setup are welcome as issues.

## Choosing a way to install

- **The hub needs to be always on** and reachable by all agents. A NAS, a home server, a Proxmox VE container or a small cloud machine all work. There is no hub package for routers: they rarely have the memory and storage that months of history need.
- **For the agent, prefer the platform's own package** where one exists. It registers the service the way the platform expects and survives system upgrades. Use the install script everywhere else.
- **Install the agent only once per machine.** Two agents on the same machine identify as the same machine and get in each other's way.
````

- [ ] **Step 4: 写中文总览页**

创建 `site/zh/guide/install-overview.md`（同样按降级写法处理）：

````markdown
# 安装总览

OmniViewPlus 有两个程序。**服务端**（`ovp-hub`）是带网页面板的中心服务，只需要一个；**采集端**（`ovp-agent`）运行在每一台要监控的机器上。两者可以用不同的方式安装，例如服务端用 Docker 跑在 NAS 上，采集端用各台路由器或服务器自己的软件包安装。

拿不准时，从[快速开始](/zh/guide/quick-start)入手：服务端用 Docker，采集端用安装脚本。

## 支持矩阵

| 平台 | 服务端 | 采集端 | 方式 | 由谁升级 | 页面 |
|---|---|---|---|---|---|
| 任何装有 Docker 的 Linux 主机 | 支持 | 支持 | 容器镜像 | 换新镜像 | [Docker 安装](/zh/guide/install-docker) |
| Linux、macOS、Windows | 支持（Linux 服务） | 支持 | 安装脚本与二进制 | 程序自行替换 | [脚本安装](/zh/guide/install-script) |
| OpenWrt、ImmortalWrt、iStoreOS | 不支持 | 支持 | 签名软件源中的 `omniviewplus-agent` 与 `luci-app-omniviewplus` 包 | 路由器的包管理器 | [OpenWrt](/zh/guide/install-openwrt) |
| 群晖 DSM 7 | 支持 | 支持 | Container Manager 项目；采集端另有未签名套件 | 换新镜像或新套件 | [群晖](/zh/guide/install-synology) |
| 威联通 | 支持 | 支持 | Container Station；采集端另有 QPKG 包 | 换新镜像或新包 | [威联通](/zh/guide/install-qnap) |
| 飞牛 fnOS | 支持 | 支持 | fnOS 应用包 | fnOS 应用中心 | [飞牛 fnOS](/zh/guide/install-fnos) |
| unRAID | 支持 | 支持 | 容器模板 | unRAID 的 Docker 页面 | [unRAID](/zh/guide/install-unraid) |
| CasaOS、ZimaOS | 支持 | 支持 | OmniViewPlus 应用商店源中的应用 | CasaOS 应用商店 | [CasaOS 与 ZimaOS](/zh/guide/install-casaos) |
| TrueNAS SCALE | 支持 | 支持 | 通过 YAML 安装 | TrueNAS 应用 | [TrueNAS SCALE](/zh/guide/install-truenas) |
| Proxmox VE | 支持（LXC 容器） | 支持（宿主机上用安装脚本） | 容器脚本 | 容器内执行 `update` | [Proxmox VE](/zh/guide/install-proxmox) |
| Kubernetes | 支持（StatefulSet） | 支持（DaemonSet） | Helm chart | 新版本 chart | [Kubernetes](/zh/guide/install-kubernetes) |
| macOS、Linux（Homebrew）；Windows（Scoop、WinGet） | 不支持 | 支持 | 软件包 | 包管理器 | [包管理器](/zh/guide/install-packages) |

「由谁升级」指由谁替换程序。只有安装脚本放置的二进制会自行替换；其他方式都把自己报告为软件包安装或 Docker 安装，面板只提示有新版本，`ovp-hub update` 和 `ovp-agent update` 只说明在该平台上如何升级，不替换任何东西。

## 验证状态

每个平台页的最后一节都写明该页的步骤是否在真实设备或官方镜像上走通过，以及用的是什么型号或版本。「未验证」就是字面意思：打包产物已自动构建和检查，但还没有人在真实硬件上按页面完整走过一遍。欢迎把你自己环境中的结果以 issue 的形式反馈。

## 怎么选

- **服务端需要一直在线**，并且所有采集端都能访问到它。NAS、家用服务器、Proxmox VE 容器或一台小云主机都可以。路由器没有服务端的包：它们很少有保存几个月历史数据所需的内存和存储。
- **采集端优先用平台自己的软件包**（如果有）。它按平台的方式注册服务，系统升级后也能保留。其他情况用安装脚本。
- **每台机器只装一个采集端。** 同一台机器上的两个采集端会被识别为同一台机器，互相干扰。
````

- [ ] **Step 5: 运行检查**

Run: `cd site && node scripts/check-docs.mjs; echo "exit=$?"`

Expected: `check-docs: OK (<页面数> pages, 15 required per language)`、`exit=0`（若其他计划已向 `PAGES` 加了条目，数字相应更大）。

若报 `does not link the platform page …`：该平台页存在，但总览页里它那一行用了降级写法或文件名不对——改成链接。

- [ ] **Step 6: 侧边栏**

在 `site/.vitepress/locales/en.ts` 的 `sidebar` 数组中，紧接 `text: 'Getting started'` 那个分组之后插入下面的分组（按降级写法删去不存在的页面；如果第 3 期计划 1–3 已经加了一个放平台页的分组，把它的条目并入这个分组并删去原分组，不要出现两个分组）：

```ts
      {
        text: 'Installation',
        collapsed: false,
        items: [
          { text: 'Overview', link: '/guide/install-overview' },
          { text: 'OpenWrt / iStoreOS', link: '/guide/install-openwrt' },
          { text: 'Synology', link: '/guide/install-synology' },
          { text: 'QNAP', link: '/guide/install-qnap' },
          { text: 'fnOS', link: '/guide/install-fnos' },
          { text: 'unRAID', link: '/guide/install-unraid' },
          { text: 'CasaOS / ZimaOS', link: '/guide/install-casaos' },
          { text: 'TrueNAS SCALE', link: '/guide/install-truenas' },
          { text: 'Proxmox VE', link: '/guide/install-proxmox' },
          { text: 'Kubernetes', link: '/guide/install-kubernetes' },
          { text: 'Package managers', link: '/guide/install-packages' },
        ],
      },
```

在 `site/.vitepress/locales/zh.ts` 的 `sidebar` 数组中，紧接 `text: '开始使用'` 那个分组之后插入：

```ts
      {
        text: '安装',
        collapsed: false,
        items: [
          { text: '总览', link: '/zh/guide/install-overview' },
          { text: 'OpenWrt / iStoreOS', link: '/zh/guide/install-openwrt' },
          { text: '群晖', link: '/zh/guide/install-synology' },
          { text: '威联通', link: '/zh/guide/install-qnap' },
          { text: '飞牛 fnOS', link: '/zh/guide/install-fnos' },
          { text: 'unRAID', link: '/zh/guide/install-unraid' },
          { text: 'CasaOS / ZimaOS', link: '/zh/guide/install-casaos' },
          { text: 'TrueNAS SCALE', link: '/zh/guide/install-truenas' },
          { text: 'Proxmox VE', link: '/zh/guide/install-proxmox' },
          { text: 'Kubernetes', link: '/zh/guide/install-kubernetes' },
          { text: '包管理器', link: '/zh/guide/install-packages' },
        ],
      },
```

`collapsed: false` 是 VitePress 默认主题侧边栏分组的现行选项（可折叠、默认展开），见 <https://vitepress.dev/reference/default-theme-sidebar#collapsible-sidebar-groups>。

确认两边的侧边栏条目一一对应：

```bash
cd site
diff <(grep -oE "link: '/guide/install-[a-z-]+'" .vitepress/locales/en.ts | sed 's#/guide/##') \
     <(grep -oE "link: '/zh/guide/install-[a-z-]+'" .vitepress/locales/zh.ts | sed 's#/zh/guide/##') && echo "sidebars match"
```

Expected: `sidebars match`。

- [ ] **Step 7: 类型检查与构建**

Run:

```bash
cd site && pnpm run check && pnpm run build
```

Expected: `check` 打印 `check-meta: OK …` 与 `check-docs: OK …`；`build` 以 `build complete in …` 结束，没有 `dead link` 报错。

构建报 `Found dead link /guide/install-xxx`：该页不存在，总览页或侧边栏里漏了降级处理（侧边栏的死链不会让构建失败，但会在页面上 404，同样要删）。

- [ ] **Step 8: 回写调研报告**

第 3 期规格第 6 行要求把打包事项的核实结论回写到调研报告。在 `docs/research/2026-12-10-competitive-research.md` 的 6.2 节表格中，把以下三行：

```markdown
| Proxmox VE | community-scripts 脚本 | 新脚本要先提交到开发仓库 | 提交中心的 LXC 脚本 |
| Kubernetes | Helm chart + DaemonSet | 仅 k8s 用户需要 | 低优先级 |
```

```markdown
| Windows / macOS | WinGet、Scoop、Homebrew | Windows 需要服务封装 | 参考 Beszel |
```

分别替换为：

```markdown
| Proxmox VE | community-scripts 脚本 | 新脚本要先提交到开发仓库（原 `ProxmoxVED`，现名 `community-scripts/DevScripts`）；收录门槛为发布满 6 个月、GitHub 星标不少于 1000、持续维护、发布官方压缩包 | 服务端 LXC 脚本放在本仓库 `packaging/proxmox/`，可直接运行；满足门槛后再提交（第 3 期计划 4） |
| Kubernetes | Helm chart + DaemonSet | 采集端需要 hostNetwork、hostPID、hostPath，命名空间须允许 Pod 安全标准的 `privileged` 级别 | chart 以 OCI 制品发布到 `ghcr.io/tsix2019/charts/omniviewplus`（第 3 期计划 4） |
```

```markdown
| Windows / macOS | WinGet、Scoop、Homebrew | Windows 需要服务封装；包管理器无处设置环境变量；GoReleaser 的 `brews` 已弃用，改用 `homebrew_casks`；WinGet 需人工向 `microsoft/winget-pkgs` 提交 | GoReleaser 生成三种清单；采集端按安装路径和旁置标记文件识别包管理器（第 3 期计划 4） |
```

并在该表格之后、「**经验**」一段之前插入一段：

```markdown
**核实结论（2026-12，第 3 期计划 4）**：community-scripts 的引擎已拆到独立仓库 `community-scripts/core`，容器脚本接受 Proxmox VE 8.0–8.9 与 9.0–9.2（<https://community-scripts.org/docs/misc/platforms>）；容器内的 `update` 命令会先向 community-scripts.org 查询脚本状态，未收录的脚本照常升级。GoReleaser v2 的 `homebrew_casks` 生成同时含 macOS 与 Linux 的 cask，未签名的 macOS 二进制需在安装后去掉隔离属性（<https://goreleaser.com/customization/homebrew_casks/>）。Helm 3.8 起支持 OCI 注册表（<https://helm.sh/docs/topics/registries/>）。以上平台的真机验证结果见官网各平台页的「验证状态」。
```

Run: `grep -c '第 3 期计划 4' docs/research/2026-12-10-competitive-research.md`

Expected: `4`。

- [ ] **Step 9: 提交**

```bash
git add site/scripts/check-docs.mjs site/guide/install-overview.md site/zh/guide/install-overview.md site/.vitepress/locales/en.ts site/.vitepress/locales/zh.ts docs/research/2026-12-10-competitive-research.md
git commit -m "docs: add the installation overview with the support matrix of every platform"
```

---

### Task 11: 真机验证与验证状态

本任务是人工操作，需要真实环境，**只能在首个包含本计划产物的正式版本发布之后进行**（脚本、chart 和包都从正式发布物安装）。没有条件做某一项时跳过它，对应页面保持「未验证」——这是规格第 8 节第 5 条允许的结果，不要用推测代替实测。

**Files:**
- Modify（仅在对应项实测通过后）: `site/guide/install-proxmox.md`、`site/zh/guide/install-proxmox.md`、`site/guide/install-kubernetes.md`、`site/zh/guide/install-kubernetes.md`、`site/guide/install-packages.md`、`site/zh/guide/install-packages.md` 的「验证状态」一节
- Modify（仅在实测发现路径规则不符时）: `internal/installtype/manager.go`、`internal/installtype/manager_test.go`

**Interfaces:**
- Consumes: 任务 1–10 的全部产物；一个已发布的版本号（下文记为 `X.Y.Z`）；`packaging/proxmox/SUBMITTING.md` 的「Test on a real Proxmox VE host」清单；`docs/maintainers/package-managers.md` 的「One-time setup」第 4 步与「Submitting to WinGet」第 2 步。
- Produces: 每个走通的平台页把状态行改为固定格式，并在其后记录验证的日期、版本与范围：

  | 语言 | 状态行格式 | 例 |
  |---|---|---|
  | 英文 | `**Verified on <环境与版本>.**` | `**Verified on Proxmox VE 9.1.4 (amd64).**` |
  | 中文 | `**已在 <环境与版本> 实测。**`（「已在」后、「实测」前各有一个空格，`check-docs.mjs` 按此匹配） | `**已在 Proxmox VE 9.1.4（amd64） 实测。**` |

**记录规则：**
- 状态行写实际用过的环境和精确版本号，不写「最新版」「8.x」这类范围。
- 状态行下面用一段话写：验证日期（`YYYY-MM-DD`）、OmniViewPlus 版本、走通了页面上的哪些小节、哪些没有走（例如「arm64 未测」「WinGet 未测」）。
- 只走通一部分时，状态行只写走通的部分，例如包管理器页 `**Verified on Windows 11 24H2 with Scoop 0.5.3.**`，下一段写明 Homebrew 与 WinGet 未验证。
- 发现页面写错了：先改页面（两种语言同步）再记为已验证；发现产物有缺陷：开 issue 修复，在修复发布并重测之前保持「未验证」。

- [ ] **Step 1: Proxmox VE**

在一台 Proxmox VE 8.0–8.9 或 9.0–9.2 的节点上，按 `packaging/proxmox/SUBMITTING.md` 的「Test on a real Proxmox VE host」逐项执行（全新安装、创建管理员、`systemctl --failed`、`ovp-hub update --check`、面板无「立即升级」、`echo 0.0.0 >~/.ovp-hub` 后执行 `update`、在宿主机装采集端）。另外按官网 Proxmox 页的「卸载」一节在宿主机上卸载采集端，确认 `systemctl status ovp-agent` 报告服务不存在。

记下：`pveversion` 的输出、宿主机架构（`dpkg --print-architecture`）、容器内 `cat /etc/debian_version`、`/opt/ovp-hub/ovp-hub version` 的输出。

Expected: 每一项都符合清单描述。`ovp-hub update --check` 在容器内（加载 `.env` 后）的输出含 `This ovp-hub was installed by a package manager.`，不含 ``Run `ovp-hub update` to upgrade.``。

- [ ] **Step 2: Kubernetes**

在一个真实集群或 k3s/kind 这类官方发行的单机集群（Kubernetes 1.25 以上）上，按官网 Kubernetes 页的「Install」一节走完三步：安装 `X.Y.Z` 版本的 chart、端口转发后创建管理员、建 Secret 后启用采集端。然后：

```bash
kubectl -n monitoring get pods -o wide
kubectl -n monitoring exec ovp-omniviewplus-hub-0 -- /opt/ovp-hub/ovp-hub version
kubectl -n monitoring delete pod -l app.kubernetes.io/component=agent
```

Expected: 服务端 Pod `1/1 Running`，每个节点一个采集端 Pod `1/1 Running`；面板总览中每个节点一台设备；删掉采集端 Pod 后新 Pod 起来，面板里**没有**多出新设备（`agent.state.hostPath` 保住了身份）。再按页面「Upgrade」一节做一次数据库备份，按「Uninstall」一节卸载并确认 `data-ovp-omniviewplus-hub-0` 仍在。

同时看一眼 `helm install` 打印的提示（任务 3 Step 7 在没有集群时可能跳过了这一步）：应有三条编号提示，第 3 条含 `--set agent.enabled=true --set agent.existingSecret=ovp-enroll`。

记下：发行版与版本（`kubectl version` 的 Server Version）、节点数与架构、Helm 版本（`helm version --short`）。

- [ ] **Step 3: Homebrew**

在一台 macOS 机器上（有条件时再加一台装了 Homebrew 的 Linux）按 `docs/maintainers/package-managers.md`「One-time setup」第 4 步安装，然后按官网包管理器页注册服务、检查升级提示、卸载：

```bash
brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages
brew install --cask tsix2019/omniviewplus/ovp-agent
ovp-agent version
ovp-agent update --check
sudo "$(brew --prefix)/bin/ovp-agent" install --hub https://mon.example.com --enroll-token <token>
ls -l "$(brew --prefix)/bin/ovp-agent" /usr/local/bin/ovp-agent /usr/local/bin/ovp-agent.managed-by
sudo "$(brew --prefix)/bin/ovp-agent" uninstall
brew uninstall --cask ovp-agent
```

（`mon.example.com` 和 `<token>` 换成测试用服务端的地址和一个注册令牌。）

Expected: `ovp-agent version` 能运行（没有「已损坏」提示，说明去隔离属性的钩子有效）；`update --check` 输出含 `brew upgrade --cask ovp-agent`；注册后设备在 30 秒内上线；Apple 芯片机器上 `/usr/local/bin/ovp-agent` 是普通文件且旁边有内容为 `homebrew` 的 `.managed-by` 文件，Intel 机器上 `/usr/local/bin/ovp-agent` 是指向 `Caskroom` 的链接且**没有** `.managed-by` 文件；卸载后 `launchctl print system/com.tsix2019.omniviewplus.agent` 报告找不到服务。

记下：macOS 版本（`sw_vers -productVersion`）、芯片、`brew --version`。

- [ ] **Step 4: Scoop**

在一台 Windows 10 或 11 上：

```powershell
scoop bucket add omniviewplus https://github.com/tsix2019/omniviewplus-packages
scoop install omniviewplus/ovp-agent
(Get-Command ovp-agent).Source
ovp-agent update --check
```

再在管理员 PowerShell 中：

```powershell
ovp-agent install --hub https://mon.example.com --enroll-token <token>
Get-Content "$env:ProgramFiles\OmniViewPlus\agent\ovp-agent.exe.managed-by"
Get-Service OmniViewPlusAgent
ovp-agent uninstall
```

最后 `scoop uninstall ovp-agent`。

Expected: `update --check` 输出含 `scoop update ovp-agent`；`.managed-by` 的内容是 `scoop`；服务状态 `Running`，设备在 30 秒内上线；卸载后 `Get-Service OmniViewPlusAgent` 报错找不到服务。

如果 `update --check` 没有给出 Scoop 的命令：说明实际安装路径不符合任务 4 的规则。记下 `(Get-Command ovp-agent).Source` 和 `Get-Item "$(scoop prefix ovp-agent)\ovp-agent.exe" | Select-Object FullName, LinkType, Target` 的输出，按实际路径在 `internal/installtype/manager_test.go` 的 `TestManagerFromPath` 表里加一行（先失败），再改 `ManagerFromPath` 使其通过，`go test ./internal/installtype/` 为 `ok` 后随下一个版本发布，然后重测本步。

记下：Windows 版本（`winver` 或 `[Environment]::OSVersion`）、架构、`scoop --version` 的第一行。

- [ ] **Step 5: WinGet**

清单被 `microsoft/winget-pkgs` 合并之前，按 `docs/maintainers/package-managers.md`「Submitting to WinGet」第 2 步用本地清单安装并检查；合并之后改用 `winget install --id tsix2019.OmniViewPlusAgent` 再走一遍官网页面的步骤。

Expected: `ovp-agent update --check` 输出含 `winget upgrade --id tsix2019.OmniViewPlusAgent`；服务注册后 `%ProgramFiles%\OmniViewPlus\agent\ovp-agent.exe.managed-by` 的内容是 `winget`。路径不符时的处理同 Step 4（`where.exe ovp-agent` 与 `%LOCALAPPDATA%\Microsoft\WinGet\Packages` 的目录列表）。

只用本地清单验证时，包管理器页的「已知限制」中关于 WinGet 尚未收录的那一条保持不变；被收录后按 `docs/maintainers/package-managers.md` 第 4 步改写那一条（两种语言）。

记下：`winget --version`、Windows 版本、是本地清单还是社区仓库。

- [ ] **Step 6: 更新验证状态**

对每个走通的平台，按本任务开头的格式改写两种语言页面「验证状态」一节的第一行，并把原来的说明段改成记录段。例如 Proxmox 英文页：

```markdown
## Verification status

**Verified on Proxmox VE 9.1.4 (amd64).**

Checked on 2027-01-15 with OmniViewPlus X.Y.Z: fresh install with the default settings, the setup page, `update` after resetting the version file, and the agent on the host. arm64 was not tested.
```

对应的中文页：

```markdown
## 验证状态

**已在 Proxmox VE 9.1.4（amd64） 实测。**

2027-01-15 用 OmniViewPlus X.Y.Z 验证：默认设置全新安装、初始化页面、改回版本文件后执行 `update`、在宿主机上安装采集端。未测试 arm64。
```

（日期、版本号和范围写实际的；上面只是格式示例。）

Run:

```bash
cd site && node scripts/check-docs.mjs && pnpm run build
grep -hE '^\*\*(Not verified|Verified on .+)\.\*\*$|^\*\*(未验证|已在 .+ 实测)。\*\*$' guide/install-proxmox.md zh/guide/install-proxmox.md guide/install-kubernetes.md zh/guide/install-kubernetes.md guide/install-packages.md zh/guide/install-packages.md
```

Expected: `check-docs: OK …`；构建成功；`grep` 输出六行，每对中英文页面的状态一致（同为未验证，或写的是同一个环境）。

- [ ] **Step 7: 提交**

```bash
git add site/guide/install-proxmox.md site/zh/guide/install-proxmox.md site/guide/install-kubernetes.md site/zh/guide/install-kubernetes.md site/guide/install-packages.md site/zh/guide/install-packages.md
git commit -m "docs: record the verification status of the Proxmox VE, Kubernetes and package manager pages"
```

如果 Step 4 或 Step 5 改了 `internal/installtype`，那部分单独提交（`fix(installtype): …`），在页面状态之前合入并发布。

---

## 规格澄清

执行本计划时，以下几处规格没有写明或与外部现实冲突，按此处的理解实施：

1. **Proxmox 容器内不用第 1 期的 `ovp-hub.service` 和 `install-hub.sh`。** 第 3 期规格第 5 节只说「安装服务端二进制与 systemd 单元」。community-scripts 规定容器内以 root 运行、不建专用用户、单元用 heredoc 写在安装脚本里、下载只用 `fetch_and_deploy_gh_release`，第 1 期的单元（`User=ovp-hub`、加固选项）和 `install-hub.sh` 都不符合，所以任务 1 在安装脚本里写一份最小单元，只沿用 `/opt/ovp-hub` 这个位置；配置放 `/opt/ovp-hub/.env`、数据放 `/opt/ovp-hub/data`，而不是第 1 期默认的 `/var/lib/ovp-hub`，以便 `CLEAN_INSTALL_KEEP` 保留它们。
2. **三份 Proxmox 脚本文件以 MIT 提供。** 仓库整体为 Apache-2.0；community-scripts 要求文件头使用其 MIT 许可证行，为了能原样提交，这三份文件按 MIT 提供。`packaging/proxmox/` 不含其他代码。
3. **包管理器只发布采集端。** 规格第 5 节说「GoReleaser 生成 Homebrew tap、Scoop bucket、WinGet 清单」，没有说包含哪个程序；同一节又只提到 Windows 下的采集端如何注册服务。服务端压缩包含 `agents/` 目录和单元文件，不适合这三种包管理器，服务端也有 Docker 和脚本两种现成方式，所以只打包采集端；服务端的 `update` 输出不变。
4. **包管理器安装如何得知 `OVP_INSTALL_TYPE=package`。** 第 1 期规格第 13 节只规定了环境变量，而 Homebrew、Scoop、WinGet 没有地方给可执行文件设环境变量。任务 4 增加了两层兜底：可执行文件旁的 `.managed-by` 标记文件和包管理器的目录特征；环境变量仍然最优先。这是在第 13 节「否则为 `binary`」之前插入的判定，不改变 Docker 和其他平台包的行为。
5. **`update --check` 在受管安装下的输出。** 第 1 期实现中 `--check` 分支排在 Docker、包管理器分支之前，会对受管安装建议执行 ``<binary> update``。规格第 13 节写明「`install_type` 不是 `binary` 时只打印最新版本和升级指引」，任务 4 Step 5 据此把 `--check` 分支限定在 `binary` 安装上。
6. **Proxmox 容器里的服务端设 `OVP_INSTALL_TYPE=package`，但 `ovp-hub update` 的提示是通用的「用包管理器升级」。** 服务端没有可配置的升级提示，新增配置键会改变第 1 期规格 8.2 的配置表，所以不加；正确的升级方法（容器内执行 `update`）写在官网 Proxmox 页。
7. **chart 的服务端与采集端都是 Docker 镜像，安装类型为 `docker` 而非 `package`。** 规格第 1 节写「所有平台包设置 `OVP_INSTALL_TYPE=package`（Docker 类为 `docker`）」，chart 直接使用第 1 期镜像（内置 `docker`），属于 Docker 类，chart 不覆盖它。
8. **chart 的版本号与应用版本号一致，源码中的 `version: 0.0.0` 是占位。** 规格只给出发布地址；本计划让每个发布版本的 chart 固定安装同版本的镜像，chart 本身的改动随应用版本一起发布，不单独发版。
9. **平台页的固定结构如何落地。** 规格第 6 节列了七项内容，没有规定标题措辞。本计划在 `check-docs.mjs` 中固定了中英文二级标题和状态行的写法，并对 `site/guide/install-*.md`（Docker、脚本、总览页除外）一律检查，因此第 3 期计划 1–3 的平台页也必须使用这套标题；它们若先合入且措辞不同，由任务 8 Step 2 统一。
10. **「安装」栏。** 规格第 6 节说官网「安装」栏新增各平台页。第 1 期侧边栏没有「安装」分组（安装页在「Getting started / 开始使用」下），本计划新建 `Installation` / `安装` 分组，放总览页和全部平台页；第 1 期的 Docker 与脚本安装页留在原分组不动。
11. **总览页链接尚未存在的平台页。** 总览页要「链接所有平台页」，但计划 1–3 可能晚于本计划合入。本计划只链接已存在的页面，其余写成「文档尚未发布」，由 `check-docs.mjs` 第 6 项检查保证后来者补上链接。
12. **Proxmox 宿主机上的采集端。** 规格第 5 节写「PVE 宿主机上的采集端用通用 `install.sh`」。本计划没有为宿主机另写脚本，文档直接使用面板「添加设备」给出的命令；卸载步骤沿用 `ovp-agent uninstall`（保留配置与状态，再手动删除）。
13. **一个附属仓库（维护者决定，2026-12-10）。** Homebrew cask、Scoop 清单与 unRAID 模板共用 `tsix2019/omniviewplus-packages`：cask 在 `Casks/`（`homebrew_casks[].repository.directory: Casks`），Scoop 清单在根目录，unRAID 模板在 `unraid/`、`ca_profile.xml` 在根目录（计划 3）。仓库名不以 `homebrew-` 开头，所以文档里的 tap 命令带完整地址：`brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages`，之后 `brew install --cask tsix2019/omniviewplus/ovp-agent`；Scoop 的 bucket 名为 `omniviewplus`。`OVP_PKG_REPO_TOKEN` 只对这一个仓库有写权限。

---

## 自查

**规格覆盖：**

| 要求（来源） | 任务 |
|---|---|
| `ct/omniviewplus.sh`、`install/omniviewplus-install.sh`，Debian LXC、`/opt/ovp-hub`、systemd 单元、`update_script`（3 期 §5） | 1 |
| 新脚本先提交开发仓库、提交清单、维护者手动提交（3 期 §5、§7） | 1 Step 8（`SUBMITTING.md`） |
| PVE 宿主机上的采集端用通用安装脚本并有文档（3 期 §5） | 8 Step 4「Monitor the Proxmox host」、9 Step 1 |
| chart：StatefulSet 单副本、PVC、Service、可选 Ingress、`/healthz` 探针、非 root（3 期 §5） | 2 |
| chart：DaemonSet、hostNetwork、hostPID、只读挂载宿主根目录、注册令牌 Secret、容忍度（3 期 §5） | 3 |
| `values.yaml` 注释、`NOTES.txt` | 2 Step 4/8、3 Step 3/6 |
| `helm lint` 与 `helm template` 进 CI，外加 kubeconform；shellcheck 进 CI | 7 Step 1 |
| 发布到 `ghcr.io/tsix2019/charts/omniviewplus`（OCI） | 7 Step 4 |
| Homebrew tap、Scoop bucket、WinGet 清单（GoReleaser v2 现行键） | 6 |
| 平台包 `OVP_INSTALL_TYPE=package`、不自升级、只提示（3 期 §1；1 期 §13） | 1（`.env`）、4、5 |
| 维护者前置条件：附属仓库 `omniviewplus-packages` 与令牌、WinGet/community-scripts 手动提交（3 期 §7） | 6 Step 5、1 Step 8、7 Step 6 |
| 每个平台一页中英文、固定七项结构、验证状态默认「未验证」（3 期 §6、§8.5） | 8、9；结构由 `check-docs.mjs` 强制 |
| 安装总览与支持矩阵，链接第 3 期全部平台页 | 10 |
| 调研报告回写（3 期文首注意事项、§8.6） | 10 Step 8 |
| 真机验证与如实标注 | 11 |

**占位符扫描：** 所有文件内容都已完整给出。`<version>`、`<token>`、`<CTID>`、`<new version>` 只出现在给最终用户看的命令里，属于文档中的占位符，不是计划的空缺；任务 11 Step 6 中的日期和版本号明确标为格式示例。

**名称一致性（按产物核对）：**
- 安装命令 `…/packaging/proxmox/ct/omniviewplus.sh`：任务 1 Interfaces、`SUBMITTING.md`、任务 8/9 页面一致。
- 容器内路径 `/opt/ovp-hub/{.env,data}`、服务 `ovp-hub`、版本文件 `~/.ovp-hub`：任务 1 脚本、测试、页面一致。
- chart 引用 `oci://ghcr.io/tsix2019/charts/omniviewplus`、资源名 `ovp-omniviewplus-hub`、`ovp-omniviewplus-hub-0`、`data-ovp-omniviewplus-hub-0`、Secret 键 `enroll-token`：任务 2/3 测试断言、`NOTES.txt`、任务 7 工作流、任务 8/9 页面一致。
- 升级命令 `brew upgrade --cask ovp-agent`、`scoop update ovp-agent`、`winget upgrade --id tsix2019.OmniViewPlusAgent` 与包名 `tsix2019/omniviewplus/ovp-agent`、`omniviewplus/ovp-agent`、`tsix2019.OmniViewPlusAgent`：任务 4 测试、任务 6 配置、任务 7 CI 断言、维护者文档、任务 8/9 页面一致。
- 标记文件后缀 `.managed-by`、Windows 服务副本路径：任务 4、5、8/9、11 一致。
- 中英文标题与状态行：任务 8 的检查、任务 8/9 页面、任务 11 的格式一致；中文状态行的空格要求在任务 11 中写明。

**自查中发现并已修正的问题：**
- 第 1 期 `updatecmd.Run` 的 `--check` 分支排在受管安装分支前，会让 `ovp-agent update --check` 在包管理器安装下建议执行 `ovp-agent update`，与维护者文档和真机清单的期望相反。已在任务 4 Step 5 加测试 `TestManagedInstallCheckOnlyPrintsTheGuidance` 并限定该分支（规格澄清第 5 条）。
- 包管理器页原先写 `sudo ovp-agent install`：Linux 上 `sudo` 的 `secure_path` 不含 Homebrew 目录；而首次 `install` 之后 `/usr/local/bin/ovp-agent` 可能是服务自己的副本，用它重新 `install` 不会带来新版本。已统一改为 `sudo "$(brew --prefix)/bin/ovp-agent" …`。
- Kubernetes 页的备份目标原为 `/data/backups/…`，该目录在首次自动备份前可能不存在，已改为 `/data/before-upgrade.db` 并给出 `kubectl cp` 命令。
- 页面不再给出 ingress-nginx 的注解示例：该控制器已于 2026 年 3 月退役（<https://kubernetes.io/blog/2026/01/29/ingress-nginx-statement/>），改为说明对长连接的要求和 Gateway API 的替代做法。
- 总览页与平台页之间不互相链接到尚未创建的页面（平台页不链接总览页；总览页按降级写法处理计划 1–3 的页面），避免 VitePress 死链导致构建失败。
