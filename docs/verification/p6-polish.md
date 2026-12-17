# 第 6 期：打磨（D 部分）的验证

对应第 6 期规格第 5 节第 1–13 项与验收标准 7（「第 5 节每一项有对应的测试或检查」），以及附录 A 的决定 P6-r…P6-x。

- 日期：2026-12-17
- 验证人：实施代理（p6-03 Task 10）
- 代码：`phase-6` @ `8077e30`（只差本文件所在的文档提交）
- 环境：Windows 11、Go 1.26.12（`-tags nowebui`）；Node 24 与 pnpm（网页、官网、手机端）。**Docker 不可用**：开发机上的 Docker Desktop 在本期中途停止工作（`docker info` 连不上 Linux 引擎），所以只能在 Linux 上运行的测试与 `-race` 都没有运行，见下面「待补跑」。没有 FreeBSD 机器、路由器、手机、浏览器或真实邮件服务器。

> 「结果」列写「通过」「未验证」或「未执行」加原因。

## 本机已验证

| 项 | 内容 | 依据 | 结果 |
|---|---|---|---|
| 1 | 删除渠道后只剩 app 渠道的报告停用；只判断列表因删除而改变的报告；规则不受影响 | `hub/store`：`TestDeleteChannelDisablesReportsLeftWithAppChannelsOnly`（以及原有的 `TestDeleteChannelStripsReportReferences`、`TestDeleteChannelKeepsReportsWithChannelsLeftEnabled`） | 通过 |
| 2 | zh-TW 账户的推送通用文字为简体中文；ja 与跟随浏览器的账户仍为英文 | `hub/notify`：`TestAppGenericTextLanguage` | 通过 |
| 3 | freebsd/amd64 的采集端不链接 MCP SDK | `hub/mcpserver`：`TestAgentDoesNotLinkTheMCPSDK`（p6-03 Task 4 用 `-overlay` 给 freebsd 加一个导入 SDK 的文件，确认测试会失败） | 通过 |
| 4 | OpenAPI 删除渠道的说明写明升级渠道、报告、停用规则 | `proto`：`TestDeleteChannelDocMentionsReports`；两份 `schema.d.ts` 由 `check:api` 确认最新 | 通过 |
| 5 | 报告调度器在第一次汇总之后才开始 | `hub/cmd/ovp-hub`：`TestServeStartsReportsAfterTheFirstRollup`（对回归是概率性的：p6-03 Task 4 用 `-overlay` 去掉等待后，Windows 上 20 次里失败 16 次） | 通过 |
| 6 | `install.sh --uninstall` 的 rc.d 块只在 FreeBSD 上执行 | `hub/installer`：`TestInstallShUninstallLeavesRcdAloneOffFreeBSD`、`TestInstallShFreeBSDUninstall`（需要 Linux 的 `uname`，在 Windows 上跳过）。p6-03 Task 6 在 Git Bash 里用假的 `uname`、`service`、`sysrc` 手动运行过一次：报告 Linux 时不调用 `service`/`sysrc`、rc.d 文件保留；报告 FreeBSD 时执行 `service ovp_agent onestop` 与 `sysrc -x ovp_agent_enable` | 通过（2026-12-17 Docker 恢复后在 Linux 容器中补跑，见「补跑」一节）；`./hub/installer` 包在 Windows 上也通过 |
| 7 | `clients_leases` 只接受绝对路径 | `agent/config`：`TestValidateClientsLeasesMustBeAbsolute` | 通过 |
| 8 | 采集端启动的每条外部命令都去掉 `OVP_*` | `internal/childenv`：`TestScrubDropsOVPVariables`、`TestEveryCommandGetsAScrubbedEnvironment`；`agent/execx` 原有的 `TestRunScrubsOVPEnvironment`、`TestStartScrubsOVPEnvironment`；`agent/cmd/ovp-agent`：`TestHostRunDropsOVPVariables`（`//go:build !windows`，在 Windows 以外的系统上运行，本机只有 Windows） | `childenv` 与 `execx` 通过；`TestHostRunDropsOVPVariables` 通过（2026-12-17 在 Linux 容器中补跑） |
| 9 | 告警指南（en、zh）的噪声下限表与 `anomaly_floor.go` 一致；网页 `ANOMALY_REFUSED` 与服务端拒绝的指标一致 | `hub/alert`：`TestAnomalyFloorDocsMatchTheCode`、`TestWebAnomalyRefusalsMatchTheHub`（p6-03 Task 5 在仓库外的副本上各用一处临时改动确认能失败：改 en 文档的 64 MiB、删 zh 文档的一个指标、删网页列表的 `uptime`、换掉 `container.restarts_recent`、改 `client.` 前缀） | 通过 |
| 10 | 页面带 `hreflang`；站点地图没有日语占位页；check-docs 不再判断生成的 zh-TW 页 | `site/scripts`：`hreflang.test.mjs`、`locales.test.mjs`（配置接线、`listSitePages`）、`platform-pages.test.mjs`；构建产物：`zh/guide/alerts.html` 带 `en`、`zh-CN`、`zh-TW`、`x-default`，`ja/guide/faq.html` 另带 `ja`，日语占位页 `ja/guide/alerts.html` 没有 `hreflang`，`sitemap.xml` 的日语条目只有 6 个有译文的页面；`check-dist: OK (137 HTML files, every page in every language)` | 通过 |
| 11 | 网页面板只打包英文，其他语言包各成一块、按需加载；登录后等账户语言的语言包加载完再显示界面，并按新语言改页面标题 | `web`：`src/i18n/lazy.test.ts`、`src/components/layout/AuthFrame.test.ts`、`src/localeChunksGuard.test.ts`、`src/App.test.ts`（账户语言与浏览器语言不同）；构建时的 `ovp-locale-chunks-guard` | 通过 |
| 12 | 每封邮件带 `Message-ID`；中文报告的时间行是中文 | `hub/notify`：`TestEmailCarriesAMessageID`、`TestMessageIDDomain`、`TestTimeLineFollowsTheReportLanguage`、`TestEmailSend`；`hub/report`：`TestScheduledReportMessageIsInTheReportLanguage` | 通过 |
| 13 | 记住最近两次报告的周期，周报、月报来回切换不重发 | `hub/store`：`TestMigration10AddsThePreviousReportPeriod`、`TestSetReportSentKeepsThePreviousPeriod`；`hub/report`：`TestDecideAfterSwitchingKindAndBack`（以及原有的 `TestDecideAfterScheduleEdit`、`TestTickScheduleEditAfterSend`） | 通过 |

运行的命令（Windows，`8077e30`）：

```bash
export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"
go build -tags nowebui ./... && go vet -tags nowebui ./...        # ok
go test -tags nowebui ./... -count=1                               # 见下
pnpm --dir web run check:api && pnpm --dir web run typecheck && pnpm --dir web test && pnpm --dir web run build # 141 files, 1046 tests passed; ovp-locale-chunks-guard, check-dist OK
(cd mobile && EXPO_NO_TELEMETRY=1 pnpm typecheck && pnpm lint && pnpm test && pnpm check:api)   # 145 suites, 1834 tests passed
pnpm --dir site run check && pnpm --dir site run test && pnpm --dir site run build && pnpm --dir site run zh-tw:check   # 64 tests passed; check-dist OK
sh scripts/check-action-pins.sh                                    # all 146 uses lines are pinned
```

`go test`：79 个有测试的包里 78 个通过。`agent/cmd/ovp-agent` 的 `TestHandOverCall`、`TestTakeDirOwnerCall` 在这台机器上以 `Access is denied` 失败，与第 6 期无关：`main` 分支的干净副本上同样失败（这两个测试以 `WRITE_OWNER` 打开临时文件，取决于运行账户的权限）；跳过这两个测试后该包通过。

采集端体积（`go run ./internal/agentsize -config .goreleaser.yaml -out <仓库外目录>`，在 `git archive HEAD` 的干净副本上运行，上限一律 16,777,216 字节）：

| 目标 | 字节 | 余量 |
|---|---|---|
| linux/amd64 | 10,530,978 | 6,246,238 |
| linux/arm64 | 9,830,562 | 6,946,654 |
| linux/armv7 | 10,223,778 | 6,553,438 |
| linux/386 | 10,162,338 | 6,614,878 |
| linux/riscv64 | 9,371,810 | 7,405,406 |
| linux/mipsle | 11,534,529 | 5,242,687 |
| linux/mips | 11,534,529 | 5,242,687 |
| windows/amd64 | 10,486,784 | 6,290,432 |
| windows/arm64 | 9,552,896 | 7,224,320 |
| darwin/amd64 | 10,598,016 | 6,179,200 |
| darwin/arm64 | 9,905,314 | 6,871,902 |
| freebsd/amd64 | 10,055,852 | 6,721,364 |

12 个目标都在上限之内（`all 12 agent targets are within their size limits`）。

## 补跑（Docker 恢复后，2026-12-17）

Docker 中途不可用时，下面这些没有运行；Docker 恢复后（腾出 C 盘空间并重启 Docker Desktop）已补跑，结果见表。做法：在仓库根目录运行（Docker Desktop 挂载仓库所在的磁盘失败时，按 `p6-containers.md` 的做法用 `git archive HEAD` 后 `docker cp` 进容器）：

```bash
MSYS_NO_PATHCONV=1 docker run --rm -v "$(pwd -W):/src:ro" -v ovp-gomod:/go/pkg/mod -v ovp-gocache:/root/.cache/go-build -w /src -e GOFLAGS=-buildvcs=false golang:1.26 \
  go test -race -tags nowebui ./hub/store/ ./hub/report/ ./hub/notify/ ./hub/cmd/ovp-hub/ ./hub/installer/ ./agent/... ./internal/...
```

| 内容 | 结果 |
|---|---|
| `-race`：`./hub/store/`、`./hub/report/`、`./hub/notify/`、`./hub/cmd/ovp-hub/`、`./hub/installer/`、`./agent/...`、`./internal/...`（上面命令里的全部包，含计划 3 改过的 `internal/selfupdate` 与新增的 `internal/childenv`） | 通过：`./agent/... ./internal/... ./hub/report/... ./hub/store/... ./hub/installer/...` 在 `20951e3`；最终修复后 `./hub/notify/... ./hub/alert/... ./hub/cmd/...` 以 `-count=2` 在 `8699578`；均无 DATA RACE |
| 第 8 项 `TestHostRunDropsOVPVariables`（Linux；Windows 以外的系统都会运行） | 通过（golang:1.26 容器） |
| 第 6 项 `TestInstallShUninstallLeavesRcdAloneOffFreeBSD`、`TestInstallShFreeBSDUninstall` 与整个 `./hub/installer` 包在 Linux 上 | 通过（golang:1.26 容器，含 `-race`） |
| `shellcheck -s sh hub/installer/install.sh …`（ci.yml 的 shellcheck 步骤；本机没有 shellcheck，在 Docker 中运行） | 通过（固定摘要的 `koalaman/shellcheck` 镜像，退出码 0） |

## 未验证

| 项 | 内容 | 原因 |
|---|---|---|
| 6 | 在真实的 FreeBSD 与 Linux 主机上运行 `install.sh --uninstall` | 没有 FreeBSD 机器；Linux 上只在测试容器中运行过（见上） |
| 8 | 在真实主机上运行 `ovp-agent install` 并确认服务命令看不到令牌；Windows 的 `icacls` 与 macOS 的 `ioreg` | 只有守卫测试与 Windows 上的单元测试 |
| 10 | 搜索引擎对 `hreflang` 与站点地图的处理 | 只检查了构建产物 |
| 11 | 离线时切换语言（Service Worker 预缓存了语言包）、部署新版本后经 Service Worker 加载语言包；首屏有无一闪而过的其他语言（没有逐帧检查） | 2026-12-17 在内置浏览器（Chromium）中对真实服务端检查过：切换到 English、日本語、简体中文时界面与页面标题立即跟着变（如「アカウント · OmniViewPlus」），`<html lang>` 随之改变；只下载了用到的语言包（浏览器语言 zh-CN 的包和切换到的 `ja` 包，各自单独一个文件）；账户语言为日语、浏览器为中文时刷新告警页，标题与内容都是日语。离线与部署新版本的情形没有测 |
| 12 | 真实邮件服务对 `Message-ID` 的处理；真实客户端里中文报告的时间行 | 不向真实邮件服务器发送（mailpit 未在本任务中运行） |
| 2 | 手机上收到的 zh-TW 通用推送 | 没有手机 |

## 结论

第 5 节 13 项都有对应的测试或检查（验收标准 7）。在 Windows 上都已运行并通过；只能在 Linux 上运行的测试、`-race` 与 `shellcheck` 在 Docker 恢复后补跑并通过。网页面板的语言切换在浏览器中检查过（第 11 项）。需要真实主机、手机或邮件服务的部分，以及离线和部署新版本后的语言包加载，未验证。
