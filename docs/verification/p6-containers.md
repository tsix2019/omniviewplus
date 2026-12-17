# 第 6 期：容器异常默认规则与采集端体积上限的验证

对应第 6 期规格第 2 节（A 容器异常默认规则）、第 4 节（C 采集端体积上限）和验收标准 1–4、6，以及附录 A 的决定 P6-a…P6-g。

- 日期：2026-12-17
- 验证人：实施代理（p6-01 文档任务）
- 代码：`phase-6` @ `8662214`（只差本文件所在的文档提交）
- 环境：Windows 11、Go 1.26.12（`-tags nowebui`）；Linux 与 `-race` 在 Docker `golang:1.26` 中运行（Docker Desktop 挂载仓库所在的磁盘失败，改用 `git archive HEAD` 后 `docker cp` 进容器）；容器的判断只用 `agent/dockerapi/dockertest` 的假 Docker 接口测过。

> 「结果」列写「通过」「未验证」或「未执行」加原因。

## 本机已验证

| # | 内容 | 依据 | 结果 |
|---|---|---|---|
| 1 | `container.crashed`：退出码 1、OOM 为 1；`docker stop`（143）、`docker kill`（137）、运行中、重启中、从未启动为 0；再次运行后回到 0（验收 1 的采集端部分） | `TestContainerCrashedValue`、`TestContainersReportCrashes` | 通过 |
| 2 | `container.restarts_recent`：最近 10 分钟的增加次数，以第一次读数为基线；10 分钟后回到 0；次数变小时重新累计（验收 2 的采集端部分） | `TestRestartHistory`、`TestContainersReportRecentRestarts` | 通过 |
| 3 | `container.health`：运行中的 healthy 为 1、unhealthy 为 0，运行中的 `starting` 与无健康检查不报；配置了健康检查但不在运行（Docker 标为 unhealthy）的为 1，所以停止容器会让健康检查告警恢复（验收 3 的采集端部分，P6-a） | `TestContainerHealthValue`、`TestContainersReportHealth` | 通过 |
| 4 | 已有采集行为不变（快照、200 个上限、Inspect 暂时失败时沿用上一次结果，P6-b） | `agent/collector` 的其余 `TestContainers*`；Docker 中 `go test -race ./agent/collector/ ./agent/dockerapi/...` | 通过 |
| 5 | 服务端：「容器异常退出」在第一个 1 之后 60 秒触发、恢复；「容器频繁重启」第 3 次重启时触发；「容器健康检查失败」60 秒后触发、恢复（验收 1–3 的服务端部分） | `TestContainerDefaultRulesFireAndRecover`；Docker 中 `go test -race -tags nowebui ./hub/alert/` | 通过 |
| 6 | 第 4 套默认规则只插入一次；编辑或删除后不恢复；跳过已有全局规则的指标；名称跟随 `install.locale`，语言确定前插入的会被改名；从 v0.7 数据库升级（验收 4） | `TestSeedRulesV4*`、`TestUpgradedDatabaseGetsV4RulesOnce`、`TestLocalizeSeedsRenamesContainerRules`、`TestEngineSeedV4RetriesAfterFailure`、`TestSeedNamesComplete` | 通过 |
| 7 | 异常检测拒绝三个指标（服务端与网页两份列表，P6-c） | `TestNormalizeAnomalyRefusesContainerAlertMetrics`、`TestNormalizeAnomalyRefusesStatesAndCounters`、`web/src/models/anomalyRule.test.ts` | 通过 |
| 8 | 指标名、`ExpectedInterval`、Prometheus 注册表同步 | `TestContainerAlertMetricNames`、`TestRegistryMatchesProtoMetrics` | 通过 |
| 9 | 网页：规则对话框的指标名与单位、告警说明（中英文）；手机端告警说明（中英文） | `web/src/models/rules.test.ts`、`alertText.test.ts`、`src/i18n`；`mobile/src/data/__tests__/alertText.test.ts`、`mobile/src/i18n` | 通过 |
| 10 | `agentsize` 对 12 个目标都以 16 MiB 判定并通过（验收 6） | `TestLimits`；`go run ./internal/agentsize -config .goreleaser.yaml -out <仓库外目录>`，体积表见下 | 通过 |
| 11 | 最终修复（P6-y，`b9319da`、`20951e3`）：`container.crashed` 只计 Docker `State.FinishedAt` 不早于采集器启动前 24 小时的异常结束；更早的、以及没有结束时间的为 0；采集端运行期间的异常退出一直为 1（时钟前进 3 天仍为 1）。`dockerapi` 读出 `FinishedAt` | `TestContainerCrashedValueWindow`、`TestContainersReportCrashes`（含启动前 25 小时退出的容器与时钟前进 3 天）、`TestInspectExitState`；Windows 上 `go test -count=1 -run 'TestContainerCrashedValue\|TestContainersReportCrashes\|TestInspectExitState' ./agent/collector/ ./agent/dockerapi/` | 通过（Windows；`-race` 未运行，Docker 不可用） |

运行的命令（Windows，除注明的以外）：

```bash
export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"
go test -count=1 ./internal/agentsize/ ./proto/metrics/ ./agent/dockerapi/... ./agent/collector/   # ok
go test -count=1 -tags nowebui ./hub/alert/ ./hub/promexport/                                     # ok
pnpm --dir web exec vitest run src/models/alertText.test.ts src/models/rules.test.ts src/models/anomalyRule.test.ts src/i18n   # 7 files, 48 tests passed
(cd mobile && EXPO_NO_TELEMETRY=1 pnpm test -- src/data/__tests__/alertText.test.ts src/i18n)       # 4 suites, 34 tests passed
# Docker golang:1.26 (Linux): go test -race ./agent/collector/ ./agent/dockerapi/... ; go test -race -tags nowebui ./hub/alert/
```

体积表（`go run ./internal/agentsize -config .goreleaser.yaml -out <仓库外目录>` 在 `8662214` 上的输出）：

| 目标 | 字节 | 上限 | 余量 |
|---|---|---|---|
| linux/amd64 | 10,530,978 | 16,777,216 | 6,246,238 |
| linux/arm64 | 9,830,562 | 16,777,216 | 6,946,654 |
| linux/armv7 | 10,223,778 | 16,777,216 | 6,553,438 |
| linux/386 | 10,162,338 | 16,777,216 | 6,614,878 |
| linux/riscv64 | 9,371,810 | 16,777,216 | 7,405,406 |
| linux/mipsle | 11,534,529 | 16,777,216 | 5,242,687 |
| linux/mips | 11,534,529 | 16,777,216 | 5,242,687 |
| windows/amd64 | 10,486,272 | 16,777,216 | 6,290,944 |
| windows/arm64 | 9,552,896 | 16,777,216 | 7,224,320 |
| darwin/amd64 | 10,598,016 | 16,777,216 | 6,179,200 |
| darwin/arm64 | 9,905,314 | 16,777,216 | 6,871,902 |
| freebsd/amd64 | 10,055,852 | 16,777,216 | 6,721,364 |

## 在真实 Docker 中（验收 1–3）

本机有 Docker Desktop，可以做；做之前一律「未验证」。时间按服务端收到第一个值算起（P6-f），所以服务端用 5 秒上报间隔。

准备（Git Bash；临时目录在仓库之外）：

```bash
P6="$(cygpath -m /tmp)/ovp-p6-docker"   # a Windows path outside the repository, usable by docker -v
mkdir -p "$P6"
sh scripts/embed-web.sh   # the hub below is built with the panel, so no -tags nowebui
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o "$P6/ovp-hub" ./hub/cmd/ovp-hub
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o "$P6/ovp-agent" ./agent/cmd/ovp-agent
MSYS_NO_PATHCONV=1 docker run -d --name ovp-p6-hub -p 127.0.0.1:4399:4399 -v "$P6:/opt:ro" -v ovp-p6-data:/data \
  -e OVP_DATA_DIR=/data -e OVP_REPORT_INTERVAL=5s alpine /opt/ovp-hub serve
docker logs ovp-p6-hub   # the one-time setup code
```

在 `http://127.0.0.1:4399` 用设置码创建管理员（语言选简体中文，顺便核对三条规则的中文名），在「设置 → 设备」生成注册令牌，然后（采集端以 root 运行，省去套接字组的配置）：

```bash
TOKEN='<the enrollment token shown in the panel>'
MSYS_NO_PATHCONV=1 docker run -d --name ovp-p6-agent --user 0 -v /var/run/docker.sock:/var/run/docker.sock \
  -v "$P6:/opt:ro" -e OVP_HUB=http://host.docker.internal:4399 -e OVP_ENROLL_TOKEN="$TOKEN" alpine /opt/ovp-agent run
```

设备上线后，「设置 → 告警规则」里应有三条新规则。每项记下触发与恢复的时刻（告警页面或 `GET /api/v1/alerts`），没有收到的写明。

| # | 步骤 | 期望 | 结果 |
|---|---|---|---|
| D1 | `docker run -d --name p6-exit1 alpine sh -c 'if [ -f /ok ]; then sleep 3600; else touch /ok; sleep 5; exit 1; fi'` | 退出后约 60–75 秒出现「容器异常退出」（critical，标签 `p6-exit1`） | 通过：08:31:22 退出，08:32:49 触发（87 秒，比期望的 60–75 秒长；见下方「实测说明」1） |
| D2 | `docker start p6-exit1`（第二次运行会一直运行） | 告警在下一个评估周期恢复 | 通过：08:33:30 再次运行，08:33:39 恢复 |
| D3 | `docker run -d --name p6-oom --memory 32m alpine sh -c 'tail /dev/zero'` | 被 OOM 杀死（`docker inspect -f '{{.State.OOMKilled}} {{.State.ExitCode}}' p6-oom` 为 `true 137`），约 60–75 秒后「容器异常退出」 | 通过：`true 137`；08:31:18 退出，08:32:39 触发（82 秒） |
| D4 | `docker run -d --name p6-stop nginx:alpine`，运行后 `docker stop p6-stop`；再 `docker run -d --name p6-kill alpine sleep 3600` 后 `docker kill p6-kill` | 退出码分别为 0 和 137，都**不**告警 | 通过：退出码 0 与 137，都没有告警；本机另有一个 7 周前以 137 退出的容器，也没有告警 |
| D5 | `docker run -d --name p6-loop --restart on-failure:3 alpine sh -c 'sleep 20; exit 1'` | 第 3 次重启时出现「容器频繁重启」（`docker inspect -f '{{.RestartCount}}' p6-loop` 为 3）；重启策略放弃后容器以 1 退出，随后也出现「容器异常退出」（符合预期）；最后一次重启 10 分钟后「容器频繁重启」恢复 | 通过：第 3 次重启 08:32:21，08:32:29 触发；放弃后 08:34:09 出现「容器异常退出」；「容器频繁重启」在 08:39:49 恢复——早于最后一次重启后 10 分钟，因为 D11 在 08:39:42 重启了采集端，重启次数从 0 重新累计（见「实测说明」2）。另发现并修复了新容器快速重启时不告警的问题（「实测说明」3） |
| D6 | `docker run -d --name p6-health --health-cmd 'test ! -f /tmp/bad' --health-interval 5s --health-retries 1 alpine sleep 3600`，健康后 `docker exec p6-health touch /tmp/bad` | 变为 unhealthy 后约 60 秒出现「容器健康检查失败」 | 通过：约 08:33:10 变为 unhealthy，08:34:29 触发（约 79 秒） |
| D7 | `docker exec p6-health rm /tmp/bad` | 恢复 healthy 后告警恢复 | 通过：约 08:35:15 恢复 healthy，08:35:29 恢复 |
| D8 | 再 `docker exec p6-health touch /tmp/bad`，等「容器健康检查失败」再次触发后 `docker stop p6-health` | 停止后 `container.health` 为 1，告警在下一个评估周期恢复，之后不出现新的健康检查告警（P6-a）；`sleep` 不处理 SIGTERM，停止超时后以 137 退出，也不出现「容器异常退出」 | 通过：08:37:29 再次触发；08:37:48 `docker stop`（退出码 137，Docker 状态 unhealthy），08:37:59 恢复；之后没有新的健康检查告警，也没有「容器异常退出」 |
| D9 | 「容器异常退出」触发期间 `docker rm p6-oom` | 告警保持触发、不再变化（无数据，P6-d）；确认后不再提醒 | 通过：08:35:12 删除 `p6-oom`，告警一直保持触发（17 分钟后仍在） |
| D10 | 告警页面与通知里三种告警的说明文字（中英文） | 与网页测试中的句子一致 | 通过：告警页面的中文、英文、日文说明与网页测试中的句子一致（例如「容器 p6-loop3 最近 10 分钟内重启了 3 次」「Container p6-health2 fails its health check」「コンテナ p6-new が異常終了しました（…）」）；规则名按服务端语言保存，所以英文、日文界面中仍显示中文规则名。通知渠道没有配置，通知文字未验证 |
| D11 | 升级场景（P6-y、P6-d）：先停掉 `ovp-p6-agent`；准备一个异常退出超过 24 小时的容器（提前一天 `docker run --name p6-old alpine sh -c 'exit 1'`）和一个刚异常退出的容器（`docker run --name p6-new alpine sh -c 'exit 1'`），然后 `docker start ovp-p6-agent`；`p6-new` 告警后 `docker rm p6-new` | `p6-old` 的 `container.crashed` 为 0，**不**告警；`p6-new` 为 1，约 60–75 秒后「容器异常退出」；删除后告警保持触发（无数据），过 24 小时也不恢复，确认后不再提醒。另：留着一个异常退出的容器，24 小时以后重启采集端，它的告警恢复并发出恢复通知（P6-y 的已知行为） | 部分通过：停掉采集端后刚异常退出的 `p6-new` 在采集端 08:39:42 重新启动后于 08:40:59 告警；采集端重启前已在触发的 `p6-loop` 异常退出告警保持触发；08:41:36 删除 `p6-new` 后告警保持触发。**未验证**：超过 24 小时的 `p6-old` 不告警、以及 24 小时后重启采集端使告警恢复（需要等一天） |

### 实测记录（2026-12-17）

- 环境：Windows 11 上的 Docker Desktop（引擎 29.7.2）；服务端与采集端是 `main` @ `99b53da` 交叉编译的 linux/amd64 二进制，服务端带网页面板，`OVP_REPORT_INTERVAL=5s`；采集端以 root 运行在容器里并挂载 `/var/run/docker.sock`。时间为 UTC。服务端语言选简体中文，三条默认规则的中文名、阈值、持续时间与级别都与规格一致。
- 在 Git Bash 里，`docker exec … touch /tmp/bad` 会被改写成 Windows 路径，需要在命令前加 `MSYS_NO_PATHCONV=1`。

实测说明：

1. 从容器退出到告警约 80–90 秒，而不是 60–75 秒：采集端每 10 秒读一次容器状态，加上规则的 60 秒持续时间和服务端的评估周期。按服务端收到第一个值算起（P6-f）仍是 60 秒左右。
2. 采集端重启后 `container.restarts_recent` 从 0 重新累计（规格 2.1），所以「容器频繁重启」会在采集端重启时恢复，不必等满 10 分钟。
3. 发现的问题（已修复）：新建的容器在采集端第一次读到它之前就重启过时（快速崩溃循环，例如 `--restart on-failure:3` 加 2 秒退出），第一次读数已是 1，以它为基线最多只算到 2，「容器频繁重启」不会触发。修复：创建时间在最近 10 分钟内的容器，从创建时的 0 次开始计算（`newRestartHistory`，测试 `TestContainersCountRestartsOfANewContainerFromCreation`）。重建采集端后在真实 Docker 中复测：`p6-loop3` 创建后 18 秒触发「容器频繁重启」，值为 3。
4. 浏览器检查（同一服务端）：渠道表单的「合并通知」下拉框为 关闭/1/5/15/30 分钟并有「严重告警仍立即单独发送」的说明；规则对话框选择容器指标且标签为空时自动填入 `*`，换成非容器指标时不填。

清理：`docker rm -f ovp-p6-hub ovp-p6-agent p6-exit1 p6-oom p6-stop p6-kill p6-loop p6-health p6-old`、`docker volume rm ovp-p6-data`、`rm -rf "$P6"`（`scripts/embed-web.sh` 生成的 `web/dist/`、`hub/webui/dist/` 已被 `.gitignore` 忽略，不提交）。

## 未验证

| # | 内容 | 原因 / 维护者怎么做 |
|---|---|---|
| U1 | D11 中需要等 24 小时的两项 | **未验证**：要等一天；其余 D1–D11 已在真实 Docker 中通过（2026-12-17） |
| U2 | 以 systemd 安装、带 `--enable-docker` 的采集端在真实主机上的同样检查 | **未验证**：没有装 Docker 的真实 Linux 主机 |
| U3 | Podman（`OVP_DOCKER_HOST=unix:///run/podman/podman.sock`）的退出码、OOM 与健康检查字段 | **未验证**：Podman 的兼容接口未测过 |
| U4 | 手机 App 在真机上显示三种容器告警 | **未验证**：没有手机，只有 Jest 测试 |
| U5 | 约 180 个以上容器的主机上的序列上限（P6-g） | **未验证**：只有代码阅读 |

## 结论

采集端的三个指标、服务端的第 4 套默认规则和两端的文字由自动化测试覆盖并通过；体积检查对 12 个目标都以 16 MiB 判定并通过。真实 Docker 中 D1–D10 通过，D11 除需要等 24 小时的两项外通过；实测中发现新容器快速重启时不告警的问题并已修复。真实主机、Podman、手机（U2–U4）未验证。
