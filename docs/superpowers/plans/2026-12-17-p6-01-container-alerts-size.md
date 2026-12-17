# 第 6 期计划 1：容器异常默认规则、采集端体积上限 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 采集端为每个容器算出 `container.crashed`、`container.health`、`container.restarts_recent` 三个指标，服务端只插入一次第 4 套默认规则（容器异常退出、容器频繁重启、容器健康检查失败），网页面板与手机端为它们提供名称和告警说明；同时把采集端全部 12 个目标的体积上限统一为 16 MiB。

**Architecture:** 现有引擎的指标规则只比较每个序列的最新值（`Op` 只有 `>`、`<`，`Label: "*"` 每个标签各自告警），所以三个判断全部放在采集端：容器采集器 `refresh()` 已经对每个列出的容器（包括停止的）调用 Inspect，本计划让 `dockerapi.Inspect` 多读 `State.ExitCode` 与 `State.OOMKilled`，用两个纯函数算出「异常退出」与「健康」，再用一个只记变化点的内存历史算出最近 10 分钟的重启次数。服务端沿用 `seedOnce` 加一套 `seed.rules.v4`，名称进 `seedNames`/`seedDefs` 以便按 `install.locale` 命名与改名。体积上限只改 `internal/agentsize` 的一个常量。

**Tech Stack:** Go 1.26（标准库，`internal/clock`、`agent/dockerapi/dockertest` 假 Docker 接口）、SQLite（经 `hub/store`）；网页：Vue 3、TypeScript、vue-i18n、Vitest；手机端：React Native、i18next、Jest；官网：VitePress。

本文是第 6 期计划 1/3。规格来源：[第 6 期规格](../specs/2026-12-17-phase-6-alerting-polish-spec.md) 第 2 节（A 容器异常默认规则）、第 4 节（C 采集端体积上限）、第 6 节验收标准 1–4 与 6。前置：第 1–5 期全部完成（`phase-6` 分支，起点 `a8d83c0`）。计划 2（告警合并摘要，迁移 `0009_v08.sql`）与计划 3（打磨）在本计划之后实施。

## Global Constraints

- 分支 `phase-6`（E:\OmniViewPlus）；不切换分支，不 push，不建远端，不发布到任何仓库或商店。
- Go 模块 `github.com/tsix2019/omniviewplus`，单一模块，`go 1.26`，`CGO_ENABLED=0`。服务端相关的 `go build` / `go test` / `go vet` 一律带 `-tags nowebui`。
- **不新增任何依赖**（Go、网页、手机端、官网都不加）。
- **本计划不需要数据库迁移。** 下一个空闲编号 `0009_v08.sql` 留给计划 2。
- 代码标识符、注释、提交信息、日志用英文；提交信息用约定式提交（`feat:`、`fix:`、`test:`、`docs:`），每条以 `Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>` 结尾。本文说明文字用简体中文。
- 只暂存明确的路径，不用 `git add -A`；提交用 `git commit --only -m … -- <路径>`（新文件先 `git add <路径>`）。不运行 `git reset`、`git stash`、`git read-tree`、`git checkout -- .`；不删 `index.lock`，等待后重试。
- **增量修改。** 不整体替换现有的结构体、函数或文件；只加本任务需要的内容，保留第 1–5 期的全部行为。本文给出的「替换」都是逐字的局部替换（旧文本 → 新文本）。
- 所有依赖时间的逻辑经 `internal/clock.Clock`；测试里不用固定 `sleep` 等待。
- 规格 A 的固定数值（原样引用）：
  - `container.crashed`：「容器不在运行（状态不是 `running`、`restarting`、`paused`），并且 `State.OOMKilled` 为真，或 `State.ExitCode` 不在 {0, 137, 143} 中」为 1；「从未启动过的容器（`created`）为 0」。
  - `container.health`：「1 = healthy，0 = unhealthy」；「`starting` 与无健康检查（`none`）不报」。
  - `container.restarts_recent`：「最近 10 分钟内 `RestartCount` 的增加次数」；「取 10 分钟前（或该容器第一次被看到时，取较晚者）的值作为基线」；「`RestartCount` 变小（容器被重建）时重置基线」；「采集端重启后从 0 重新累计」；「容器从列表中消失时丢弃它的记录」。
  - 默认规则（`seed.rules.v4`，`kind=metric`，`label="*"`，恢复阈值与触发阈值相同，重复间隔 1800 秒）：

    | 英文名 | 中文名 | 条件 | 持续 | 级别 |
    |---|---|---|---|---|
    | Container crashed | 容器异常退出 | `container.crashed > 0` | 60 秒 | critical |
    | Container restarting repeatedly | 容器频繁重启 | `container.restarts_recent > 2` | 0 | warning |
    | Container unhealthy | 容器健康检查失败 | `container.health < 1` | 60 秒 | warning |
- 规格 C 的固定数值：全部 12 个目标的上限为 **16 MiB（16,777,216 字节）**。
- 异常检测拒绝三个新指标；服务端（`hub/alert/anomaly_floor.go`、`anomaly_api.go`）与网页（`web/src/models/anomalyRule.ts`）两份拒绝列表同步更新（决定 P5-m）。
- `proto/openapi.yaml` 有改动时，重新生成并一起提交两份 TS 客户端（`web/src/api/schema.d.ts`、`mobile/src/api/schema.d.ts`）。
- `zh-TW.json`（网页、手机端）由 `pnpm --dir site run zh-tw:json` 从 `zh-CN.json` 生成，不手改；官网 `site/zh-TW/` 构建时生成，不提交；官网的 `site/ja/` 没有 `guide/alerts.md` 与 `reference/agent-config.md`，不新建。
- 文档中英文同步；没有在真实环境验证过的写「未验证」/「not verified」。
- 没有路由器、手机、真实主机。验证靠 Go 测试（假 Docker 接口）、Docker 中的 Linux 与 `-race`、交叉编译；本机 Docker Desktop 上的真实容器步骤写进 `docs/verification/p6-containers.md`，没做的标「未验证」。GitHub Actions 额度用完，不依赖 CI。
- 工具链：
  - Go：每条命令前 `export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"`。
  - Linux 与 `-race`：`MSYS_NO_PATHCONV=1 docker run --rm -v "E:/OmniViewPlus:/src:ro" -v ovp-gomod:/go/pkg/mod -v ovp-gocache:/root/.cache/go-build -w /src -e GOFLAGS=-buildvcs=false golang:1.26 go test -race <包>`。
  - 网页：`pnpm --dir web run check:api|typecheck|test|build`，单个文件 `pnpm --dir web exec vitest run <文件>`。
  - 手机端（在 `mobile/` 下，带 `EXPO_NO_TELEMETRY=1`）：`pnpm typecheck|lint|test|check:api`。
  - 官网：`pnpm --dir site run test|check|build`。
  - 从不运行 `corepack enable`。
- 规格澄清 **P6-a…P6-g**（文末）是本计划的默认做法，执行前须经协调者确认；改了哪一条，就先修订对应任务再动手。

## 文件结构

| 文件 | 动作 | 职责 | 任务 |
|---|---|---|---|
| `internal/agentsize/main.go`、`main_test.go` | 修改 | 12 个目标统一 16 MiB | 1 |
| `.github/workflows/ci.yml` | 修改 | 体积检查步骤的注释 | 1 |
| `proto/metrics/names_p2.go` | 修改 | 三个指标名常量（与其他 `container.*` 放在一起） | 2 |
| `proto/metrics/names_p6_test.go` | 新建 | 名称、校验、`ExpectedInterval` 测试 | 2 |
| `hub/promexport/registry.go` | 修改 | Prometheus 注册表加三个名字（注册表同步测试强制） | 2 |
| `hub/alert/anomaly_floor.go`、`anomaly_api.go` | 修改 | 单位分类、第三类拒绝 `anomalyWindowCounts` | 3 |
| `hub/alert/anomaly_api_test.go`、`anomaly_test.go` | 修改 | 状态指标数 5→7，目录列表加三个指标 | 3 |
| `hub/alert/anomaly_p6_test.go` | 新建 | 三个指标被拒绝 | 3 |
| `web/src/models/anomalyRule.ts`、`anomalyRule.test.ts` | 修改 | 网页拒绝列表 | 3 |
| `proto/openapi.yaml`、`web/src/api/schema.d.ts`、`mobile/src/api/schema.d.ts` | 修改 | `kind` 说明里的拒绝列表；重新生成 | 3 |
| `agent/dockerapi/client.go`、`client_test.go` | 修改 | `Inspect.State.ExitCode`、`OOMKilled` | 4 |
| `agent/dockerapi/dockertest/fake.go` | 修改 | 假容器的 `ExitCode`、`OOMKilled` | 4 |
| `agent/collector/containers_alerts.go`、`containers_alerts_test.go` | 新建 | `containerCrashedValue`、`containerHealthValue`、`restartHistory` | 4 |
| `agent/collector/containers.go`、`deep.go` | 修改 | `refresh()` 上报三个指标；不支持列表 | 5 |
| `agent/collector/containers_test.go` | 修改 | 已有测试的期望（样本数、新指标） | 5 |
| `agent/collector/containers_alerts_collect_test.go` | 新建 | 验收 1–3 的采集端测试（假 Docker 接口） | 5 |
| `hub/alert/seed_v4.go`、`seed_v4_test.go` | 新建 | 第 4 套默认规则；插入一次、不恢复、跳过、语言、升级、触发与恢复 | 6 |
| `hub/alert/locale.go`、`engine.go` | 修改 | `seedNames`、`seedDefs`；`seededV4`、`trySeedV4`、`seedV4` | 6 |
| `hub/alert/locale_test.go`、`engine_test.go`、`seed_v2_test.go` | 修改 | 名称完整性与规则总数加上第 4 套 | 6 |
| `web/src/models/rules.ts`、`alertText.ts` 及其测试、`web/src/i18n/phase2-keys.test.ts` | 修改 | 指标名与单位；容器告警说明 | 7 |
| `web/src/i18n/en.json`、`zh-CN.json`、`ja.json`、`zh-TW.json`（生成） | 修改 | `metricName.*`、`alerts.text.*` | 7 |
| `mobile/src/data/alertText.ts`、`__tests__/alertText.test.ts` | 修改 | 容器告警说明 | 8 |
| `mobile/src/i18n/en.json`、`zh-CN.json`、`ja.json`、`zh-TW.json`（生成） | 修改 | `alerts.textContainer*` | 8 |
| `site/guide/alerts.md`、`site/zh/guide/alerts.md` | 修改 | 默认规则表、指标说明、拒绝列表、未验证 | 9 |
| `site/reference/agent-config.md`、`site/zh/reference/agent-config.md` | 修改 | 采集器表 | 9 |
| `site/guide/router-clients.md`、`install-freebsd.md` 及 `site/zh/` 对应页 | 修改 | 旧体积上限的说法 | 9 |
| `site/scripts/check-docs.mjs` | 修改 | 新指标名必须出现在文档 | 9 |
| `CONTRIBUTING.md`、`docs/ROADMAP.md` | 修改 | 新上限；第 6 期一节 | 9 |
| `docs/superpowers/specs/2026-12-10-omniviewplus-design.md`、`2026-12-10-phase-1-core-spec.md` | 修改 | §4.4 与验收标准 4 的修订说明 | 9 |
| `docs/superpowers/specs/2026-12-17-phase-6-alerting-polish-spec.md` | 修改 | 附录 A 记入 P6-a…P6-g | 9 |
| `docs/verification/p6-containers.md` | 新建 | 自动化结果与真实 Docker 步骤（验收 1–3 未验证） | 9 |

---

### Task 0: 复核前提

本文写作时（`phase-6` @ `a8d83c0`）逐条核对过下面的事实，并在仓库之外的一份副本里把 Task 1–8 的代码实际改过、跑过（见文末「本计划实际运行过的部分」）。执行前再确认一次；**任何一项不符：停下，对照差异修订对应任务，再继续。** 结果写进任务报告。

**Files:** 无（只读）

**Interfaces:**
- Consumes: 现有代码。
- Produces: 无（只确认后续任务引用的名字存在且未被占用）。

- [ ] **Step 1: 分支与迁移**

```bash
cd /e/OmniViewPlus
git rev-parse --abbrev-ref HEAD
ls hub/store/migrations/
```

Expected: `phase-6`；迁移最大编号是 `0008_v07.sql`（本计划不加迁移）。

- [ ] **Step 2: 采集端的事实**

```bash
grep -n 'ContainerRestarts = "container.restarts"' proto/metrics/names_p2.go
grep -n '"container": 10 \* time.Second' proto/metrics/names_p2.go
grep -n 'maxContainers      = 200' agent/collector/containers.go
grep -n 'if ins, err := cli.Inspect(ctx, list\[i\].ID); err == nil {' agent/collector/containers.go
grep -n 'cur.hasInspect, cur.restarts, cur.health = true, d.ins.RestartCount, ""' agent/collector/containers.go
grep -n 'add(metrics.ContainerRestarts, float64(cur.restarts))' agent/collector/containers.go
grep -n 'containersMetrics = \[\]string{' agent/collector/deep.go
grep -n 'ExitCode\|OOMKilled' agent/dockerapi/client.go
grep -n '"ExitCode": 0}' agent/dockerapi/dockertest/fake.go
grep -n 'func sampleValue\|func hasSample\|func testClock' agent/collector/deep_test.go
grep -n 'func newTestContainers' agent/collector/containers_test.go
```

Expected：除第 8 条（`client.go` 里的 `ExitCode`/`OOMKilled`）没有输出外，每条恰好一处匹配。第 4 条说明 `gather` 对**每个**列出的容器（包括停止的）调用 Inspect，所以规格 2.1「停止的容器也要读到」不需要另加 Inspect，200 个上限与超时保持不变。

- [ ] **Step 3: 服务端与网页的事实**

```bash
grep -n 'func seedOnce(ctx context.Context, st \*store.Store, clk clock.Clock, key string, rules \[\]seedRule) error' hub/alert/seed_v2.go
grep -n 'seededV3 bool\|e.trySeedV3(ctx)\|func (e \*Engine) seedV3' hub/alert/engine.go
grep -rn 'seed.rules.v4\|seededV4\|SeedRulesV4' hub
grep -n 'for _, r := range seedRulesV3()' hub/alert/locale.go hub/alert/locale_test.go
grep -n 'len(seedRulesV3())' hub/alert/engine_test.go hub/alert/seed_v2_test.go
grep -n 'func newSeedV3Store\|func seedV3Exec\|func openPhase1DB\|var phase1Defaults\|func newEngEnv' hub/alert/*_test.go
grep -n 'func (e \*engEnv) \(device\|sample\|tick\|all\)(' hub/alert/*_test.go
grep -n 'var anomalyMonotonic\|var metricUnits' hub/alert/anomaly_floor.go
grep -n 'if anomalyMonotonic\[r.Metric\]' hub/alert/anomaly_api.go
grep -n 'if states != 5' hub/alert/anomaly_api_test.go
grep -n 'metrics.ContainerRestarts, metrics.SvcFailed, metrics.PkgUpdates)' hub/alert/anomaly_test.go
grep -n 'func registryNames() \[\]string' hub/promexport/registry.go
grep -n 'limitSmall = 10 \* mib\|limitLarge = 11 \* mib\|limitMIPS  = 12 \* mib' internal/agentsize/main.go
grep -n 'const ANOMALY_REFUSED' web/src/models/anomalyRule.ts
grep -n "{ metric: 'diskio.busy', unit: 'percent' }," web/src/models/rules.ts
grep -n '"diskio_busy"' web/src/i18n/en.json web/src/i18n/zh-CN.json web/src/i18n/ja.json
grep -n '"textLoss"' mobile/src/i18n/en.json mobile/src/i18n/zh-CN.json mobile/src/i18n/ja.json
grep -n 'pool.health, container.state) and for metrics that only grow or' proto/openapi.yaml
ls site/ja/guide/
```

Expected：
- 第 3 条没有输出（`seed.rules.v4` 未被占用）。
- 第 5 条有 5 行（`engine_test.go` 1 行，`seed_v2_test.go` 4 行，即两个测试里的条件与 `Fatalf` 各一行）——Task 6 改这三处断言。
- 第 6、7 条各输出 5 行和 4 行（Task 6 的测试辅助）。
- `site/ja/guide/` 只有 `faq.md install-docker.md install-script.md quick-start.md`（没有 alerts 与 agent-config，Task 9 不写日语）。
- 其余每条至少一处匹配。

- [ ] **Step 4: 规格澄清**

读文末「规格澄清」P6-a…P6-g，确认协调者已接受（或按其决定修订相应任务）。

- [ ] **Step 5: 基线是绿的**

```bash
export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"
go build -tags nowebui ./... && go test -tags nowebui -short ./hub/... ./agent/... ./proto/... ./internal/...
pnpm --dir web run test && pnpm --dir web run typecheck
(cd mobile && EXPO_NO_TELEMETRY=1 pnpm test)
pnpm --dir site run check
```

Expected：全部 `ok`/通过，没有 `FAIL`。（`gofmt -l .` 在起点就列出 `hub/maintenance/clients_retention_test.go`，那是已有问题，不归本计划；本计划只对自己改的文件跑 `gofmt -l`。）

---

### Task 1: 采集端体积上限统一为 16 MiB

放在最前面：它与其余任务无关，且 windows/amd64 在起点上离 10 MiB 只剩 0 字节，先放宽可以让后面改采集端的任务不受旧档位干扰。

**Files:**
- Modify: `internal/agentsize/main.go`（包注释的 `Limits:` 段、常量块、`Limit()`）
- Modify: `internal/agentsize/main_test.go`（`TestLimits` 及其注释）
- Modify: `.github/workflows/ci.yml`（体积检查步骤前的注释）

**Interfaces:**
- Consumes: `repoTargets(t *testing.T) []target`（测试辅助，读 `.goreleaser.yaml` 的 `agent` 与 `agent-*` 构建）。
- Produces: `func (t target) Limit() int64` 对所有目标返回 16,777,216；常量 `limit`（取代 `limitSmall`、`limitLarge`、`limitMIPS`）。

- [ ] **Step 1: 写失败的测试**

在 `internal/agentsize/main_test.go` 中，把从注释 `// Decision D48: darwin, mips and mipsle may use 11 MiB; P5 user decision 2` 起、到 `TestLimits` 函数结束的整段替换为：

```go
// Phase 6, user decision 2: one limit of 16 MiB (16,777,216 bytes) for all
// 12 targets. It replaced the 10/11/12 MiB tiers of D48, P5-j and P5-o.
func TestLimits(t *testing.T) {
	targets := repoTargets(t)
	if len(targets) != 12 {
		t.Fatalf("%d targets, want 12", len(targets))
	}
	for _, tg := range targets {
		if got := tg.Limit(); got != 16777216 {
			t.Errorf("%s: limit %d, want 16777216", tg.Name(), got)
		}
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"; go test ./internal/agentsize/ -run TestLimits -v`
Expected: FAIL，12 行形如 `linux/amd64: limit 11534336, want 16777216`。

- [ ] **Step 3: 实现**

`internal/agentsize/main.go`：

1. 包注释中从 `// Limits: 12 MiB for linux/mips and linux/mipsle` 起到 `// when it was added in p5-03 Task 15).` 为止的段落替换为：

```go
// Limit: 16 MiB (16,777,216 bytes) for every target (phase 6, user decision
// 2). It replaced three tiers: 10 MiB for most targets, 11 MiB for darwin
// and linux/amd64 (decisions D48 and P5-j) and 12 MiB for linux/mips and
// linux/mipsle (decision P5-o).
```

2. 常量块替换为：

```go
const (
	mib   = 1 << 20
	limit = 16 * mib // 16,777,216 for every target (phase 6, user decision 2)
)
```

3. `Limit` 方法替换为（注释行保留）：

```go
// Limit is the largest size the target's agent may have (see the package doc).
func (t target) Limit() int64 { return limit }
```

`.github/workflows/ci.yml` 中 `- name: Build every release agent and check its size` 上方的六行注释替换为：

```yaml
      # Acceptance criterion 4 with phase-6 user decision 2: every agent
      # target at most 16 MiB (16,777,216 bytes). The targets, flags and
      # ldflags are read from the agent and agent-* builds in
      # .goreleaser.yaml, so all 12 release agents are built and checked.
```

- [ ] **Step 4: 运行，确认通过；实际构建 12 个目标**

Run: `gofmt -l internal/agentsize; go vet ./internal/agentsize && go test ./internal/agentsize/`
Expected: `gofmt` 无输出；`ok`。

Run: `go run ./internal/agentsize -config .goreleaser.yaml -out "$(cygpath -m /tmp)/ovp-p6-size"`
Expected: 表中 12 行的 `limit` 列都是 `16777216`，末行 `all 12 agent targets are within their size limits`。把整张表抄进任务报告（Task 9 的验证记录要用）。写作时（起点加本计划 Task 1–5）实测：linux/mips、linux/mipsle 11,534,529 字节最大，windows/amd64 10,485,760 字节，余量都在 5 MB 以上。

- [ ] **Step 5: 提交**

```bash
git commit --only -m "build(agentsize): one 16 MiB size limit for all agent targets" \
  -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  -- internal/agentsize/main.go internal/agentsize/main_test.go .github/workflows/ci.yml
```

---

### Task 2: 三个指标名与 Prometheus 注册表

**Files:**
- Modify: `proto/metrics/names_p2.go`
- Create: `proto/metrics/names_p6_test.go`
- Modify: `hub/promexport/registry.go`

**Interfaces:**
- Consumes: `metrics.ExpectedInterval(name string) time.Duration`（前缀 `container` 已是 10 秒）、`validate.MetricName(s string) bool`、`metrics.IsPercent(name string) bool`。
- Produces（后续任务都用这三个名字）：
  - `metrics.ContainerCrashed = "container.crashed"`
  - `metrics.ContainerHealth = "container.health"`
  - `metrics.ContainerRestartsRecent = "container.restarts_recent"`

- [ ] **Step 1: 写失败的测试**

新建 `proto/metrics/names_p6_test.go`：

```go
package metrics_test

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// Phase 6 spec 2.1: the three metrics of the container default rules.
func TestContainerAlertMetricNames(t *testing.T) {
	want := map[string]string{
		metrics.ContainerCrashed:        "container.crashed",
		metrics.ContainerHealth:         "container.health",
		metrics.ContainerRestartsRecent: "container.restarts_recent",
	}
	if len(want) != 3 {
		t.Fatalf("want 3 distinct names, got %d (duplicate constant value?)", len(want))
	}
	for got, w := range want {
		if got != w {
			t.Errorf("constant = %q, want %q", got, w)
		}
		if !validate.MetricName(got) {
			t.Errorf("%q is rejected by validate.MetricName", got)
		}
		// The container collector refreshes every 10 seconds (the "container" prefix).
		if d := metrics.ExpectedInterval(got); d != 10*time.Second {
			t.Errorf("ExpectedInterval(%q) = %v, want 10s", got, d)
		}
		if metrics.IsPercent(got) {
			t.Errorf("%q must not count as a percentage", got)
		}
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./proto/metrics/ -run TestContainerAlertMetricNames`
Expected: 编译失败，`undefined: metrics.ContainerCrashed`（另两个同样）。

- [ ] **Step 3: 加常量**

`proto/metrics/names_p2.go` 中，把

```go
	ContainerRestarts = "container.restarts"
```

替换为（空行把新常量隔成单独的对齐段，前面各行不必重排）：

```go
	ContainerRestarts = "container.restarts"

	// Phase 6 (v0.8): computed by the agent for the container default rules.
	ContainerCrashed        = "container.crashed"         // 1 exited abnormally (OOM kill, or an exit code other than 0, 137 and 143), 0 otherwise
	ContainerHealth         = "container.health"          // 1 healthy, 0 unhealthy; only for running containers with a health check
	ContainerRestartsRecent = "container.restarts_recent" // increase of the restart count over the last 10 minutes
```

Run: `gofmt -l proto/metrics; go test ./proto/metrics/`
Expected: `gofmt` 无输出；`ok`。

- [ ] **Step 4: 注册表同步测试失败，再补注册表**

Run: `go test ./hub/promexport/ -run TestRegistryMatchesProtoMetrics`
Expected: FAIL，`missing from the registry: [metrics.ContainerCrashed (container.crashed) metrics.ContainerHealth (container.health) metrics.ContainerRestartsRecent (container.restarts_recent)]`。

`hub/promexport/registry.go` 的 `registryNames()` 中，在

```go
		metrics.ContainerRxBps, metrics.ContainerTxBps, metrics.ContainerRestarts,
```

之后加一行：

```go
		metrics.ContainerCrashed, metrics.ContainerHealth, metrics.ContainerRestartsRecent,
```

- [ ] **Step 5: 运行，确认通过**

Run: `gofmt -l hub/promexport; go test ./proto/metrics/ ./hub/promexport/`
Expected: 两个 `ok`。

- [ ] **Step 6: 提交**

```bash
git add proto/metrics/names_p6_test.go
git commit --only -m "feat(metrics): name the three container alert metrics" \
  -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  -- proto/metrics/names_p2.go proto/metrics/names_p6_test.go hub/promexport/registry.go
```

---

### Task 3: 异常检测拒绝三个新指标（服务端、网页、OpenAPI）

`container.crashed`、`container.health` 是状态，进 `unitState`；`container.restarts_recent` 是「最近 10 分钟的次数」，几乎总是 0，既不是状态也不是单向计数，单列一类 `anomalyWindowCounts`，有自己的错误信息（P6-c）。

**Files:**
- Modify: `hub/alert/anomaly_floor.go`、`hub/alert/anomaly_api.go`
- Modify: `hub/alert/anomaly_api_test.go`、`hub/alert/anomaly_test.go`
- Create: `hub/alert/anomaly_p6_test.go`
- Modify: `web/src/models/anomalyRule.ts`、`web/src/models/anomalyRule.test.ts`
- Modify: `proto/openapi.yaml`、`web/src/api/schema.d.ts`（生成）、`mobile/src/api/schema.d.ts`（生成）

**Interfaces:**
- Consumes: Task 2 的三个常量；`normalizeAnomaly(r *store.AlertRule) error`、`metricUnits map[string]unitClass`、`anomalyMonotonic map[string]bool`、`unitState`、`unitCount`。
- Produces: `var anomalyWindowCounts = map[string]bool{metrics.ContainerRestartsRecent: true}`；`normalizeAnomaly` 对它返回含 `last few minutes` 的错误。网页 `anomalyMetricAllowed(m)` 对三个指标为 `false`。

- [ ] **Step 1: 写失败的测试（服务端）**

新建 `hub/alert/anomaly_p6_test.go`：

```go
package alert

import (
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// Phase 6 spec 2.1: anomaly rules refuse the three container alert metrics.
// container.crashed and container.health are states; container.restarts_recent
// counts the restarts of the last 10 minutes and is 0 almost always.
func TestNormalizeAnomalyRefusesContainerAlertMetrics(t *testing.T) {
	cases := []struct{ metric, want string }{
		{metrics.ContainerCrashed, "state"},
		{metrics.ContainerHealth, "state"},
		{metrics.ContainerRestartsRecent, "last few minutes"},
	}
	for _, c := range cases {
		r := store.AlertRule{Kind: "anomaly", Metric: c.metric, Label: "*", Op: ">"}
		err := normalizeAnomaly(&r)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want a refusal mentioning %q", c.metric, err, c.want)
		}
	}
	if got := metricUnits[metrics.ContainerRestartsRecent]; got != unitCount {
		t.Errorf("container.restarts_recent has unit class %v, want unitCount", got)
	}
	for m := range anomalyWindowCounts {
		if _, ok := metricUnits[m]; !ok {
			t.Errorf("window count %q is not in the catalog table metricUnits", m)
		}
		if anomalyMonotonic[m] || metricUnits[m] == unitState {
			t.Errorf("%q is listed twice: window counts are neither states nor monotonic", m)
		}
	}
}
```

再改两个已有测试，让它们描述新的目录：

`hub/alert/anomaly_api_test.go` 的 `TestNormalizeAnomalyRefusesStatesAndCounters` 中，在

```go
		case anomalyMonotonic[m]:
			if err == nil || !strings.Contains(err.Error(), "only grows") {
				t.Errorf("monotonic metric %s: err = %v, want a refusal", m, err)
			}
```

之后（`case err != nil:` 之前）插入：

```go
		case anomalyWindowCounts[m]:
			if err == nil || !strings.Contains(err.Error(), "last few minutes") {
				t.Errorf("window count %s: err = %v, want a refusal", m, err)
			}
```

并把

```go
	if states != 5 {
		t.Errorf("%d state metrics in the floor table, want 5 (wan.up, wan.mwan3_online, smart.health, pool.health, container.state)", states)
	}
```

替换为：

```go
	if states != 7 {
		t.Errorf("%d state metrics in the floor table, want 7 (wan.up, wan.mwan3_online, smart.health, pool.health, container.state, container.crashed, container.health)", states)
	}
```

`hub/alert/anomaly_test.go` 的 `TestAnomalyNoiseFloors` 中，把目录列表的最后一行

```go
		metrics.ContainerRestarts, metrics.SvcFailed, metrics.PkgUpdates)
```

替换为：

```go
		metrics.ContainerRestarts, metrics.ContainerCrashed, metrics.ContainerHealth, metrics.ContainerRestartsRecent,
		metrics.SvcFailed, metrics.PkgUpdates)
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/alert/ -run 'Anomaly|Normalize'`
Expected: 编译失败，`undefined: anomalyWindowCounts`。

- [ ] **Step 3: 实现（服务端）**

`hub/alert/anomaly_floor.go`：

1. 在 `// metricUnits is the unit class of every metric of the catalog in proto/metrics.` 这行注释之前插入：

```go
// anomalyWindowCounts lists the catalog metrics that count events in a short
// sliding window. Such a value is 0 at almost every hour of the week, so its
// baseline is 0 with the noise floor as sigma, and an anomaly rule would only
// say what a threshold rule says more simply. Anomaly rules refuse them for
// the same reason as states and monotonic counters (phase 6 spec 2.1, P5-m).
var anomalyWindowCounts = map[string]bool{
	metrics.ContainerRestartsRecent: true, // restarts in the last 10 minutes
}

```

2. `metricUnits` 中把

```go
	metrics.ContainerRestarts: unitCount,
	metrics.SvcFailed:         unitCount, metrics.PkgUpdates: unitCount,
```

替换为：

```go
	metrics.ContainerRestarts: unitCount,
	metrics.ContainerCrashed:  unitState, metrics.ContainerHealth: unitState,
	metrics.ContainerRestartsRecent: unitCount,
	metrics.SvcFailed:               unitCount, metrics.PkgUpdates: unitCount,
```

（这是 `gofmt` 之后的样子；以 `gofmt -w` 的结果为准。）

`hub/alert/anomaly_api.go` 的 `normalizeAnomaly` 中，在 `if anomalyMonotonic[r.Metric] { … }` 块之后插入：

```go
	if anomalyWindowCounts[r.Metric] {
		return fmt.Errorf("metric %s counts the events of the last few minutes and is almost always 0, so its weekly baseline says nothing: anomaly rules cannot judge it; use a metric rule", r.Metric)
	}
```

- [ ] **Step 4: 运行，确认通过（服务端）**

Run: `gofmt -l hub/alert; go vet -tags nowebui ./hub/alert/ && go test -tags nowebui ./hub/alert/ -run 'Anomaly|Normalize'`
Expected: `gofmt` 无输出；`ok`。

- [ ] **Step 5: 网页拒绝列表：先写失败的测试**

`web/src/models/anomalyRule.test.ts` 的 `it('refuses states and one-way metrics as the hub does', …)` 中，在 `client.*` 那一行

```ts
    for (const m of ['client.rx_bps', 'client.tx_bps', 'client.rx_total', 'client.tx_total']) expect(anomalyMetricAllowed(m), m).toBe(false)
```

之后加：

```ts
    // phase 6: the container alert metrics are two states and a count of recent events
    for (const m of ['container.crashed', 'container.health', 'container.restarts_recent']) expect(anomalyMetricAllowed(m), m).toBe(false)
```

Run: `pnpm --dir web exec vitest run src/models/anomalyRule.test.ts`
Expected: FAIL，`container.crashed: expected true to be false`。

- [ ] **Step 6: 实现（网页）**

`web/src/models/anomalyRule.ts` 中，把注释与常量

```ts
// P5-m: the hub refuses anomaly rules on states (hub/alert/anomaly_floor.go,
// unitState in metricUnits) and on metrics that only move one way over the
// weeks a baseline spans (anomalyMonotonic). Keep both lists in step with it.
const ANOMALY_REFUSED = new Set([
  // states
  'smart.health', 'pool.health', 'container.state', 'wan.up', 'wan.mwan3_online',
  // cumulative counters and countdowns
  'uptime', 'net.rx_total', 'net.tx_total', 'smart.power_on_hours', 'smart.reallocated', 'smart.media_errors', 'smart.wear_pct',
  'container.restarts', 'traffic.used', 'traffic.days_left',
])
```

替换为：

```ts
// P5-m: the hub refuses anomaly rules on states (hub/alert/anomaly_floor.go,
// unitState in metricUnits), on metrics that only move one way over the
// weeks a baseline spans (anomalyMonotonic) and on counts of recent events
// (anomalyWindowCounts, phase 6). Keep the lists in step with it.
const ANOMALY_REFUSED = new Set([
  // states
  'smart.health', 'pool.health', 'container.state', 'container.crashed', 'container.health', 'wan.up', 'wan.mwan3_online',
  // cumulative counters and countdowns
  'uptime', 'net.rx_total', 'net.tx_total', 'smart.power_on_hours', 'smart.reallocated', 'smart.media_errors', 'smart.wear_pct',
  'container.restarts', 'traffic.used', 'traffic.days_left',
  // counts of recent events
  'container.restarts_recent',
])
```

Run: `pnpm --dir web exec vitest run src/models/anomalyRule.test.ts`
Expected: PASS。

- [ ] **Step 7: OpenAPI 说明与两份 TS 客户端**

`proto/openapi.yaml` 中 `RuleInput`（`kind: … enum: [offline, metric, probe, anomaly]`）的 `description` 里，把

```yaml
            the last 1-4 weeks. It is refused (400) for state metrics (wan.up, wan.mwan3_online,
            smart.health, pool.health, container.state) and for metrics that only grow or
            count down (for example uptime, net.rx_total, net.tx_total, smart.power_on_hours);
            use a metric rule for those.
```

替换为：

```yaml
            the last 1-4 weeks. It is refused (400) for state metrics (wan.up, wan.mwan3_online,
            smart.health, pool.health, container.state, container.crashed, container.health),
            for metrics that only grow or count down (for example uptime, net.rx_total,
            net.tx_total, smart.power_on_hours) and for counts of recent events
            (container.restarts_recent); use a metric rule for those.
```

```bash
pnpm --dir web run gen:api && pnpm --dir web run check:api
(cd mobile && pnpm run gen:api && EXPO_NO_TELEMETRY=1 pnpm run check:api)
git diff --stat -- web/src/api/schema.d.ts mobile/src/api/schema.d.ts
```

Expected: 两个 `check:api` 都报 `is up to date`；两份 `schema.d.ts` 各改 1 行（那段描述）。

Run: `go test -tags nowebui ./hub/alert/ ./hub/api/...`
Expected: `ok`（契约测试读同一份 `openapi.yaml`）。

- [ ] **Step 8: 提交**

```bash
git add hub/alert/anomaly_p6_test.go
git commit --only -m "feat(alert): refuse anomaly rules on the container alert metrics" \
  -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  -- hub/alert/anomaly_floor.go hub/alert/anomaly_api.go hub/alert/anomaly_api_test.go hub/alert/anomaly_test.go \
     hub/alert/anomaly_p6_test.go web/src/models/anomalyRule.ts web/src/models/anomalyRule.test.ts \
     proto/openapi.yaml web/src/api/schema.d.ts mobile/src/api/schema.d.ts
```

---

### Task 4: Docker 接口读取退出状态；判定与重启窗口的纯函数

**Files:**
- Modify: `agent/dockerapi/client.go`（`Inspect.State`）、`agent/dockerapi/client_test.go`
- Modify: `agent/dockerapi/dockertest/fake.go`（`Container` 与 `inspect`）
- Create: `agent/collector/containers_alerts.go`、`agent/collector/containers_alerts_test.go`

**Interfaces:**
- Consumes: 无新依赖。
- Produces:
  - `dockerapi.Inspect.State.ExitCode int`、`dockerapi.Inspect.State.OOMKilled bool`。
  - `dockertest.Container.ExitCode int`、`dockertest.Container.OOMKilled bool`（假接口的 inspect 原样返回）。
  - `func containerCrashedValue(state string, oomKilled bool, exitCode int) float64`（1 或 0）。
  - `func containerHealthValue(status string) (float64, bool)`（`healthy`→1、`unhealthy`→0，其余无值）。
  - `const restartWindow = 10 * time.Minute`；`type restartHistory []restartPoint`；`func (h restartHistory) observe(now time.Time, count int) (restartHistory, int)`。

- [ ] **Step 1: 写失败的测试（Docker 接口）**

`agent/dockerapi/client_test.go` 中，在 `func TestListInspectStats(t *testing.T) {` 之前插入：

```go
// Phase 6: Inspect carries how the last run ended, for container.crashed.
func TestInspectExitState(t *testing.T) {
	f := dockertest.New(
		&dockertest.Container{ID: "1111", Name: "oom", Image: "busybox", State: "exited", ExitCode: 137, OOMKilled: true},
		&dockertest.Container{ID: "2222", Name: "fail", Image: "busybox", State: "exited", ExitCode: 1},
	)
	defer f.Close()
	c, ctx := client(t, f), context.Background()
	ins, err := c.Inspect(ctx, "oom")
	if err != nil || ins.State.ExitCode != 137 || !ins.State.OOMKilled || ins.State.Status != "exited" {
		t.Fatalf("oom: %+v, %v", ins, err)
	}
	ins, err = c.Inspect(ctx, "fail")
	if err != nil || ins.State.ExitCode != 1 || ins.State.OOMKilled {
		t.Fatalf("fail: %+v, %v", ins, err)
	}
}

```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/dockerapi/ -run TestInspectExitState`
Expected: 编译失败，`unknown field ExitCode in struct literal of type dockertest.Container`。

- [ ] **Step 3: 实现（Docker 接口与假接口）**

`agent/dockerapi/client.go` 的 `Inspect` 中，把

```go
	State        struct {
		Status string `json:"Status"`
		Health *struct {
```

替换为：

```go
	State        struct {
		Status    string `json:"Status"`
		ExitCode  int    `json:"ExitCode"`  // of the last run; 0 while the first run has not ended
		OOMKilled bool   `json:"OOMKilled"` // the last run was killed for running out of memory
		Health    *struct {
```

`agent/dockerapi/dockertest/fake.go`：在 `Container` 的

```go
	RestartCount           int
	TTY                    bool
```

之后加：

```go
	ExitCode               int  // State.ExitCode of inspect
	OOMKilled              bool // State.OOMKilled of inspect
```

并在 `inspect` 中把

```go
	state := map[string]any{"Status": c.State, "Running": c.State == "running", "ExitCode": 0}
```

替换为：

```go
	state := map[string]any{"Status": c.State, "Running": c.State == "running", "ExitCode": c.ExitCode, "OOMKilled": c.OOMKilled}
```

Run: `gofmt -l agent/dockerapi; go test ./agent/dockerapi/...`
Expected: `gofmt` 无输出；`ok`。

- [ ] **Step 4: 写失败的测试（纯函数）**

新建 `agent/collector/containers_alerts_test.go`：

```go
package collector

import (
	"testing"
	"time"
)

// User decision 3: only abnormal exits count; docker stop (143), docker kill
// and a stop that timed out (137) do not.
func TestContainerCrashedValue(t *testing.T) {
	cases := []struct {
		state string
		oom   bool
		exit  int
		want  float64
	}{
		{"exited", false, 1, 1},
		{"exited", false, 2, 1},
		{"exited", false, 255, 1},
		{"exited", true, 137, 1}, // killed for running out of memory
		{"exited", true, 0, 1},
		{"dead", false, 1, 1},
		{"exited", false, 0, 0},
		{"exited", false, 137, 0}, // docker kill, or docker stop after its timeout
		{"exited", false, 143, 0}, // docker stop
		{"running", false, 1, 0},
		{"restarting", false, 1, 0}, // the restart policy is already at work
		{"paused", true, 1, 0},
		{"created", false, 0, 0}, // never started
	}
	for _, c := range cases {
		if got := containerCrashedValue(c.state, c.oom, c.exit); got != c.want {
			t.Errorf("containerCrashedValue(%q, %v, %d) = %v, want %v", c.state, c.oom, c.exit, got, c.want)
		}
	}
}

func TestContainerHealthValue(t *testing.T) {
	for status, want := range map[string]float64{"healthy": 1, "unhealthy": 0} {
		if v, ok := containerHealthValue(status); !ok || v != want {
			t.Errorf("containerHealthValue(%q) = %v, %v, want %v, true", status, v, ok, want)
		}
	}
	for _, status := range []string{"starting", "none", ""} {
		if _, ok := containerHealthValue(status); ok {
			t.Errorf("containerHealthValue(%q) has a value, want none", status)
		}
	}
}

func TestRestartHistory(t *testing.T) {
	t0 := time.UnixMilli(1790000000000)
	var h restartHistory
	steps := []struct {
		at    time.Duration // since t0
		count int
		want  int
	}{
		{0, 5, 0}, // first reading: the baseline, not 5 restarts
		{10 * time.Second, 6, 1},
		{2*time.Minute + 10*time.Second, 7, 2},
		{4*time.Minute + 10*time.Second, 8, 3},  // three restarts within ten minutes
		{14 * time.Minute, 8, 1},                // the window starts 10 s before the last restart
		{14*time.Minute + 10*time.Second, 8, 0}, // ten minutes after the last restart
		{20 * time.Minute, 8, 0},
		{20*time.Minute + 10*time.Second, 2, 0}, // the count went down: start over
		{20*time.Minute + 20*time.Second, 3, 1},
	}
	var n int
	for _, s := range steps {
		h, n = h.observe(t0.Add(s.at), s.count)
		if n != s.want {
			t.Fatalf("at %v with count %d: %d recent restarts, want %d (history %+v)", s.at, s.count, n, s.want, h)
		}
	}
	// Only the baseline and the changes inside the window are kept.
	if len(h) != 2 {
		t.Fatalf("history holds %d points, want 2: %+v", len(h), h)
	}
	// An unchanged count adds no point, however long it holds.
	var flat restartHistory
	for i := 0; i < 1000; i++ {
		flat, _ = flat.observe(t0.Add(time.Duration(i)*10*time.Second), 4)
	}
	if len(flat) != 1 {
		t.Fatalf("a steady count kept %d points, want 1", len(flat))
	}
}
```

Run: `go test ./agent/collector/ -run 'ContainerCrashedValue|ContainerHealthValue|RestartHistory'`
Expected: 编译失败，`undefined: containerCrashedValue`、`undefined: containerHealthValue`、`undefined: restartHistory`。

- [ ] **Step 5: 实现（纯函数）**

新建 `agent/collector/containers_alerts.go`（无构建标签：`containers.go` 也没有，Windows 上同样编译与测试；`router.go` 里的 `boolValue` 只在 Linux 构建中存在，所以这里不用它）：

```go
package collector

import "time"

// The three metrics of the container default rules (phase 6 spec 2.1):
// container.crashed, container.health and container.restarts_recent. The
// hub's rules compare only the latest value, so the agent derives them.

// containerCrashedValue is container.crashed: 1 when a container that is not
// running (or restarting, or paused) ended its last run abnormally, that is
// killed for running out of memory or with an exit code other than 0, 137 and
// 143 (user decision 3: 137 and 143 are SIGKILL and SIGTERM, which a
// "docker stop" or "docker kill" sends). A container that never ran
// ("created") is 0.
func containerCrashedValue(state string, oomKilled bool, exitCode int) float64 {
	switch state {
	case "running", "restarting", "paused", "created":
		return 0
	}
	if oomKilled {
		return 1
	}
	switch exitCode {
	case 0, 137, 143:
		return 0
	}
	return 1
}

// containerHealthValue is container.health for a running container: 1 for
// "healthy", 0 for "unhealthy". Anything else ("starting", no health check)
// has no value. The daemon reports a stopped container's health check as
// "unhealthy", so the caller asks only for running containers.
func containerHealthValue(status string) (float64, bool) {
	switch status {
	case "healthy":
		return 1, true
	case "unhealthy":
		return 0, true
	}
	return 0, false
}

// restartWindow is how far back container.restarts_recent counts.
const restartWindow = 10 * time.Minute

type restartPoint struct {
	at    time.Time
	count int
}

// restartHistory holds the restart counts of one container that
// container.restarts_recent needs: the first reading, then one point per
// change, pruned to the last point at or before the window start plus the
// points inside the window. It lives in memory only, so it starts over when
// the agent restarts, and it is dropped with the container's other state
// when the container leaves the list.
type restartHistory []restartPoint

// observe records the restart count read at now and returns the updated
// history and how many restarts happened in the last restartWindow: count
// minus the count at the window start, or at the first reading if that is
// later. A count lower than the last one (a reset) starts the history over.
func (h restartHistory) observe(now time.Time, count int) (restartHistory, int) {
	if n := len(h); n > 0 && count < h[n-1].count {
		h = nil
	}
	if n := len(h); n == 0 || h[n-1].count != count {
		h = append(h, restartPoint{at: now, count: count})
	}
	start := now.Add(-restartWindow)
	i := 0
	for i+1 < len(h) && !h[i+1].at.After(start) {
		i++
	}
	h = h[i:]
	return h, count - h[0].count
}
```

- [ ] **Step 6: 运行，确认通过**

Run: `gofmt -l agent/collector agent/dockerapi; go test ./agent/dockerapi/... ./agent/collector/ -run 'InspectExitState|ListInspectStats|ContainerCrashedValue|ContainerHealthValue|RestartHistory' -v`
Expected: `gofmt` 无输出；五个测试 `PASS`。

- [ ] **Step 7: 提交**

```bash
git add agent/collector/containers_alerts.go agent/collector/containers_alerts_test.go
git commit --only -m "feat(agent): read how a container's last run ended; crash, health and restart-window helpers" \
  -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  -- agent/dockerapi/client.go agent/dockerapi/client_test.go agent/dockerapi/dockertest/fake.go \
     agent/collector/containers_alerts.go agent/collector/containers_alerts_test.go
```

---

### Task 5: 容器采集器上报三个指标

三个指标都要 Inspect 的数据，所以和已有的 `container.restarts` 一样只在 `cur.hasInspect` 时上报；Inspect 暂时失败时沿用上一次的结果（P6-b）。`container.health` 只对状态为 `running` 的容器上报（P6-a）。

**Files:**
- Modify: `agent/collector/containers.go`（`ctrPrev`、`refresh()`）
- Modify: `agent/collector/deep.go`（`containersMetrics`）
- Modify: `agent/collector/containers_test.go`
- Create: `agent/collector/containers_alerts_collect_test.go`

**Interfaces:**
- Consumes: Task 2 的三个常量；Task 4 的 `containerCrashedValue`、`containerHealthValue`、`restartHistory.observe`、`dockertest.Container.ExitCode/OOMKilled`；测试辅助 `newTestContainers(host string, clk clock.Clock) *containersCollector`、`testClock() *clock.Fake`、`sampleValue(t, ss, metric, label) float64`（找不到就 `t.Fatalf("sample %s{%s} not found in %v", …)`）、`hasSample(ss, metric, label) bool`。
- Produces: 采集器每 10 秒对每个 Inspect 成功过的容器上报 `container.crashed` 与 `container.restarts_recent`，对运行中且健康检查为 healthy/unhealthy 的容器上报 `container.health`；`containersMetrics` 含三个新名字（不支持时一并报告为不支持）。

- [ ] **Step 1: 写失败的测试**

新建 `agent/collector/containers_alerts_collect_test.go`：

```go
package collector

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/dockerapi/dockertest"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// The collector reports the alert metrics as unsupported together with the
// others when it cannot reach the daemon.
func TestContainersMetricsListTheAlertMetrics(t *testing.T) {
	for _, m := range []string{metrics.ContainerCrashed, metrics.ContainerHealth, metrics.ContainerRestartsRecent} {
		if !slices.Contains(containersMetrics, m) {
			t.Errorf("containersMetrics lacks %s", m)
		}
	}
}

// Acceptance 1 (phase 6): a container that exits with code 1 or is killed for
// running out of memory reports container.crashed 1; docker stop (143) and
// docker kill (137) report 0; running, restarting and never-started
// containers report 0; a crashed container that runs again goes back to 0.
func TestContainersReportCrashes(t *testing.T) {
	f := dockertest.New(
		&dockertest.Container{ID: "id-app", Name: "app", Image: "busybox", State: "running"},
		&dockertest.Container{ID: "id-stopped", Name: "stopped", Image: "busybox", State: "exited", ExitCode: 143},
		&dockertest.Container{ID: "id-killed", Name: "killed", Image: "busybox", State: "exited", ExitCode: 137},
		&dockertest.Container{ID: "id-oom", Name: "oom", Image: "busybox", State: "exited", ExitCode: 137, OOMKilled: true},
		&dockertest.Container{ID: "id-failed", Name: "failed", Image: "busybox", State: "exited", ExitCode: 1},
		&dockertest.Container{ID: "id-fresh", Name: "fresh", Image: "busybox", State: "created"},
		&dockertest.Container{ID: "id-looping", Name: "looping", Image: "busybox", State: "restarting", ExitCode: 1},
	)
	defer f.Close()
	clk := testClock()
	c := newTestContainers(f.Host(), clk)
	ctx := context.Background()

	out, _ := c.Collect(ctx, 0, nil)
	want := map[string]float64{"app": 0, "stopped": 0, "killed": 0, "oom": 1, "failed": 1, "fresh": 0, "looping": 0}
	for name, w := range want {
		if got := sampleValue(t, out, metrics.ContainerCrashed, name); got != w {
			t.Errorf("container.crashed{%s} = %v, want %v", name, got, w)
		}
	}

	// docker start: the failed container runs again, so its alert can resolve.
	f.Update("failed", func(c *dockertest.Container) { c.State, c.ExitCode = "running", 0 })
	clk.Advance(10 * time.Second)
	out, _ = c.Collect(ctx, 0, nil)
	if got := sampleValue(t, out, metrics.ContainerCrashed, "failed"); got != 0 {
		t.Errorf("container.crashed{failed} after a restart = %v, want 0", got)
	}
}

// Acceptance 2 (phase 6): container.restarts_recent is the increase of the
// restart count over the last 10 minutes, starting from the first reading.
func TestContainersReportRecentRestarts(t *testing.T) {
	f := dockertest.New(&dockertest.Container{ID: "id-loop", Name: "loop", Image: "busybox", State: "running", RestartCount: 5})
	defer f.Close()
	clk := testClock()
	c := newTestContainers(f.Host(), clk)
	ctx := context.Background()

	steps := []struct {
		advance time.Duration
		count   int
		want    float64
	}{
		{0, 5, 0}, // the agent starts: older restarts do not count
		{10 * time.Second, 6, 1},
		{2 * time.Minute, 7, 2},
		{2 * time.Minute, 8, 3},                 // the default rule (> 2) fires
		{10*time.Minute - 10*time.Second, 8, 1}, // only the last restart is still inside the window
		{10 * time.Second, 8, 0},                // ten minutes without a restart: the rule recovers
	}
	for i, s := range steps {
		f.Update("loop", func(c *dockertest.Container) { c.RestartCount = s.count })
		clk.Advance(s.advance)
		out, _ := c.Collect(ctx, 0, nil)
		if got := sampleValue(t, out, metrics.ContainerRestartsRecent, "loop"); got != s.want {
			t.Fatalf("step %d: container.restarts_recent = %v, want %v", i, got, s.want)
		}
	}
}

// Acceptance 3 (phase 6): container.health is 1 or 0 for running containers
// whose health check says healthy or unhealthy, and absent otherwise; the
// daemon calls a stopped container's health check unhealthy, which must not
// alert.
func TestContainersReportHealth(t *testing.T) {
	f := dockertest.New(
		&dockertest.Container{ID: "id-ok", Name: "ok", Image: "busybox", State: "running", Health: "healthy"},
		&dockertest.Container{ID: "id-sick", Name: "sick", Image: "busybox", State: "running", Health: "unhealthy"},
		&dockertest.Container{ID: "id-boot", Name: "boot", Image: "busybox", State: "running", Health: "starting"},
		&dockertest.Container{ID: "id-plain", Name: "plain", Image: "busybox", State: "running"},
		&dockertest.Container{ID: "id-down", Name: "down", Image: "busybox", State: "exited", Health: "unhealthy", ExitCode: 143},
	)
	defer f.Close()
	clk := testClock()
	c := newTestContainers(f.Host(), clk)
	ctx := context.Background()

	out, _ := c.Collect(ctx, 0, nil)
	if got := sampleValue(t, out, metrics.ContainerHealth, "ok"); got != 1 {
		t.Errorf("container.health{ok} = %v, want 1", got)
	}
	if got := sampleValue(t, out, metrics.ContainerHealth, "sick"); got != 0 {
		t.Errorf("container.health{sick} = %v, want 0", got)
	}
	for _, name := range []string{"boot", "plain", "down"} {
		if hasSample(out, metrics.ContainerHealth, name) {
			t.Errorf("container.health{%s} reported, want none", name)
		}
	}

	f.Update("sick", func(c *dockertest.Container) { c.Health = "healthy" })
	clk.Advance(10 * time.Second)
	out, _ = c.Collect(ctx, 0, nil)
	if got := sampleValue(t, out, metrics.ContainerHealth, "sick"); got != 1 {
		t.Errorf("container.health{sick} after recovery = %v, want 1", got)
	}
}
```

再改 `agent/collector/containers_test.go` 的两处已有期望：

1. `TestContainersCollector` 中，在

```go
	if hasSample(out, metrics.ContainerMem, "db") {
		t.Error("a stopped container must not report memory")
	}
```

之后插入（文件已导入 `strings`）：

```go
	// Phase 6: the alert metrics. web is running and healthy, db exited normally.
	alerts := map[string]float64{
		metrics.ContainerCrashed + "|web": 0, metrics.ContainerHealth + "|web": 1, metrics.ContainerRestartsRecent + "|web": 0,
		metrics.ContainerCrashed + "|db": 0, metrics.ContainerRestartsRecent + "|db": 0,
	}
	for k, w := range alerts {
		m, label, _ := strings.Cut(k, "|")
		if got := sampleValue(t, out, m, label); got != w {
			t.Errorf("%s{%s} = %v, want %v", m, label, got, w)
		}
	}
	if hasSample(out, metrics.ContainerHealth, "db") {
		t.Error("a container without a health check must not report container.health")
	}
```

2. `TestContainersTruncatesAt200` 中，把

```go
	if len(out) != 400 {
		t.Fatalf("samples = %d, want 400 (state + restarts for 200 containers)", len(out))
	}
```

替换为：

```go
	if len(out) != 800 {
		t.Fatalf("samples = %d, want 800 (state, restarts, restarts_recent and crashed for 200 containers)", len(out))
	}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./agent/collector/ -run 'Containers'`
Expected: FAIL：`containersMetrics lacks container.crashed`（等三条），`sample container.crashed{app} not found in …`，`samples = 400, want 800 …`。

- [ ] **Step 3: 实现**

`agent/collector/deep.go` 的 `containersMetrics` 中，在

```go
		metrics.ContainerRxBps, metrics.ContainerTxBps, metrics.ContainerRestarts,
```

之后加一行：

```go
		metrics.ContainerCrashed, metrics.ContainerHealth, metrics.ContainerRestartsRecent,
```

`agent/collector/containers.go`：

1. `ctrPrev` 中，把

```go
	hasInspect bool
	restarts   int
	health     string
}
```

替换为：

```go
	hasInspect bool
	restarts   int
	health     string
	oomKilled  bool // of the last run, for container.crashed
	exitCode   int

	restartLog restartHistory // for container.restarts_recent
}
```

2. `refresh()` 中，把

```go
		if d.ins != nil {
			cur.hasInspect, cur.restarts, cur.health = true, d.ins.RestartCount, ""
			if h := d.ins.State.Health; h != nil && h.Status != "none" {
				cur.health = clipString(h.Status, 32)
			}
		}
		if cur.hasInspect {
			info.Restarts, info.Health = cur.restarts, cur.health
			add(metrics.ContainerRestarts, float64(cur.restarts))
		}
```

替换为：

```go
		if d.ins != nil {
			cur.hasInspect, cur.restarts, cur.health = true, d.ins.RestartCount, ""
			if h := d.ins.State.Health; h != nil && h.Status != "none" {
				cur.health = clipString(h.Status, 32)
			}
			cur.oomKilled, cur.exitCode = d.ins.State.OOMKilled, d.ins.State.ExitCode
		}
		if cur.hasInspect {
			info.Restarts, info.Health = cur.restarts, cur.health
			add(metrics.ContainerRestarts, float64(cur.restarts))
			// The alert metrics (phase 6 spec 2.1) need the Inspect data too.
			var recent int
			cur.restartLog, recent = cur.restartLog.observe(now, cur.restarts)
			add(metrics.ContainerRestartsRecent, float64(recent))
			add(metrics.ContainerCrashed, containerCrashedValue(s.State, cur.oomKilled, cur.exitCode))
			if v, ok := containerHealthValue(cur.health); ok && running {
				add(metrics.ContainerHealth, v)
			}
		}
```

（`now`、`running`、`s`、`add` 都是 `refresh()` 里已有的局部名字；`next` 只收录本次列出的容器，所以容器消失时它的重启历史随 `c.prev = next` 一起丢弃。快照 `containerInfo` 不变。）

- [ ] **Step 4: 运行，确认通过**

Run: `gofmt -l agent/collector; go vet ./agent/collector/ && go test ./agent/collector/ ./agent/dockerapi/...`
Expected: `gofmt` 无输出；`ok`。

Run: `GOOS=linux go vet ./agent/... && GOOS=linux go vet -tags ovp_lite ./agent/collector/`
Expected: 无输出（Linux 完整构建与精简构建都能编译；精简构建用 `containersMetrics` 的桩）。

Run（Linux 与 `-race`）: `MSYS_NO_PATHCONV=1 docker run --rm -v "E:/OmniViewPlus:/src:ro" -v ovp-gomod:/go/pkg/mod -v ovp-gocache:/root/.cache/go-build -w /src -e GOFLAGS=-buildvcs=false golang:1.26 go test -race ./agent/collector/ ./agent/dockerapi/...`
Expected: `ok`（含 Unix 套接字的测试在 Linux 上运行）。

Run: `go run ./internal/agentsize -config .goreleaser.yaml -out "$(cygpath -m /tmp)/ovp-p6-size"`
Expected: `all 12 agent targets are within their size limits`；把 linux/amd64、linux/mips 的字节数写进报告。

- [ ] **Step 5: 提交**

```bash
git add agent/collector/containers_alerts_collect_test.go
git commit --only -m "feat(agent): report container.crashed, container.health and container.restarts_recent" \
  -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  -- agent/collector/containers.go agent/collector/deep.go agent/collector/containers_test.go \
     agent/collector/containers_alerts_collect_test.go
```

---

### Task 6: 第 4 套默认规则（`seed.rules.v4`）

**Files:**
- Create: `hub/alert/seed_v4.go`、`hub/alert/seed_v4_test.go`
- Modify: `hub/alert/locale.go`（`seedNames`、`seedDefs`）
- Modify: `hub/alert/engine.go`（字段 `seededV4`；`Run`、`tick` 调用 `trySeedV4`；`trySeedV4`、`seedV4`）
- Modify: `hub/alert/locale_test.go`、`hub/alert/engine_test.go`、`hub/alert/seed_v2_test.go`

**Interfaces:**
- Consumes: `seedOnce(ctx, st, clk, key string, rules []seedRule) error`；`seedRule{name, metric, op string; threshold float64; recoverAt *float64; durationSec int; severity string}`（位置字段，见 `seed_v2.go`）；`installLocaleKey`、`seedLocalizedKey`、`localizeSeeds(ctx, st, loc string) error`；测试辅助 `newSeedV3Store(t) (*store.Store, *clock.Fake)`、`seedV3Exec(t, st, q string, args ...any)`、`openPhase1DB(t, stmts ...string) (*store.Store, *clock.Fake)`、`phase1Defaults []string`、`newEngEnv(t) *engEnv` 与其方法 `device(name, group string) int64`、`sample(dev int64, metric, label string, v float64)`、`tick()`（同步调用 `evalOnce`）、`all() []store.Alert`，以及 `engEnv` 的字段 `t`、`st`、`clk`。
- Produces: `const seedRulesV4Key = "seed.rules.v4"`；`func seedRulesV4() []seedRule`；`func SeedRulesV4(ctx context.Context, st *store.Store, clk clock.Clock) error`；`Engine.seededV4 bool`；`func (e *Engine) trySeedV4(ctx context.Context)`；`func (e *Engine) seedV4(ctx context.Context) error`。

- [ ] **Step 1: 写失败的测试**

新建 `hub/alert/seed_v4_test.go`：

```go
package alert

import (
	"context"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

const v4Metrics = `('container.crashed','container.restarts_recent','container.health')`

func countContainerRules(t *testing.T, st *store.Store, where string, args ...any) int {
	t.Helper()
	q := `SELECT COUNT(*) FROM alert_rules WHERE metric IN ` + v4Metrics
	if where != "" {
		q += " AND " + where
	}
	var n int
	if err := st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// containerRuleNames returns the names of the container rules by metric.
func containerRuleNames(t *testing.T, st *store.Store) map[string]string {
	t.Helper()
	rows, err := st.Reader().Query(`SELECT metric, name FROM alert_rules WHERE metric IN ` + v4Metrics)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var m, n string
		if err := rows.Scan(&m, &n); err != nil {
			t.Fatal(err)
		}
		out[m] = n
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSeedRulesV4InsertsOnce(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	for i := 0; i < 2; i++ {
		if err := SeedRulesV4(ctx, st, clk); err != nil {
			t.Fatal(err)
		}
	}
	if n := countContainerRules(t, st, ""); n != 3 {
		t.Fatalf("%d container rules, want 3", n)
	}
	if n := countContainerRules(t, st, `scope_type = 'global' AND scope_value = '' AND kind = 'metric' AND label = '*'
		AND recover_threshold IS NULL AND repeat_sec = 1800 AND channel_ids = '[]' AND enabled = 1 AND created_at = ?`,
		clk.Now().UnixMilli()); n != 3 {
		t.Fatalf("%d rules have the common column values, want 3", n)
	}
	type row struct {
		name      string
		op        string
		threshold float64
		duration  int
		severity  string
	}
	for metric, want := range map[string]row{
		"container.crashed":         {"Container crashed", ">", 0, 60, "critical"},
		"container.restarts_recent": {"Container restarting repeatedly", ">", 2, 0, "warning"},
		"container.health":          {"Container unhealthy", "<", 1, 60, "warning"},
	} {
		var got row
		if err := st.Reader().QueryRow(`SELECT name, op, threshold, duration_sec, severity FROM alert_rules WHERE metric = ?`, metric).
			Scan(&got.name, &got.op, &got.threshold, &got.duration, &got.severity); err != nil {
			t.Fatalf("%s: %v", metric, err)
		}
		if got != want {
			t.Errorf("%s: got %+v, want %+v", metric, got, want)
		}
	}
	if v, ok, err := st.GetSetting(ctx, "seed.rules.v4"); err != nil || !ok || v == "" {
		t.Fatalf("marker = (%q, %v, %v)", v, ok, err)
	}
}

func TestSeedRulesV4NeverRestoresUserChanges(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	if err := SeedRulesV4(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	seedV3Exec(t, st, `UPDATE alert_rules SET threshold = 5, enabled = 0 WHERE metric = 'container.restarts_recent'`)
	seedV3Exec(t, st, `DELETE FROM alert_rules WHERE metric = 'container.health'`)
	if err := SeedRulesV4(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if n := countContainerRules(t, st, ""); n != 2 {
		t.Fatalf("%d rules after re-seed, want 2 (the deleted rule stays deleted)", n)
	}
	if n := countContainerRules(t, st, `metric = 'container.restarts_recent' AND threshold = 5 AND enabled = 0`); n != 1 {
		t.Fatal("the edited rule was overwritten")
	}
}

func TestSeedRulesV4SkipsMetricsTheUserAlreadyCovers(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	seedV3Exec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, label, op, threshold, created_at)
		VALUES ('my crash rule', 'global', 'metric', 'container.crashed', 'db', '>', 0, 1)`)
	seedV3Exec(t, st, `INSERT INTO alert_rules (name, scope_type, scope_value, kind, metric, threshold, created_at)
		VALUES ('one host', 'device', '7', 'metric', 'container.health', 1, 1)`)
	if err := SeedRulesV4(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if n := countContainerRules(t, st, `metric = 'container.crashed'`); n != 1 {
		t.Errorf("%d container.crashed rules, want only the user's", n)
	}
	if n := countContainerRules(t, st, `metric = 'container.health' AND scope_type = 'global'`); n != 1 {
		t.Errorf("%d global container.health rules, want 1 seeded (a device rule does not cover it)", n)
	}
	if n := countContainerRules(t, st, `metric = 'container.restarts_recent'`); n != 1 {
		t.Errorf("%d container.restarts_recent rules, want 1 seeded", n)
	}
}

func TestSeedRulesV4NamesFollowInstallLocale(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	seedV3Exec(t, st, `INSERT INTO settings (key, value) VALUES (?, 'zh-CN')`, installLocaleKey)
	if err := SeedRulesV4(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"container.crashed": "容器异常退出", "container.restarts_recent": "容器频繁重启", "container.health": "容器健康检查失败",
	}
	if got := containerRuleNames(t, st); len(got) != 3 || got["container.crashed"] != want["container.crashed"] ||
		got["container.restarts_recent"] != want["container.restarts_recent"] || got["container.health"] != want["container.health"] {
		t.Fatalf("names %v, want %v", got, want)
	}
}

// Acceptance 4 (phase 6): a v0.7 database, whose default rules were written
// and named in Chinese long ago, gets the container rules exactly once, in
// that language, and a rule deleted or edited afterwards stays that way.
func TestUpgradedDatabaseGetsV4RulesOnce(t *testing.T) {
	ctx := context.Background()
	st, clk := openPhase1DB(t, phase1Defaults...)
	if err := SeedRulesV2(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if err := SeedRulesV3(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	seedV3Exec(t, st, `INSERT INTO settings (key, value) VALUES (?, 'zh-CN'), (?, 'zh-CN')`, installLocaleKey, seedLocalizedKey)
	before := countContainerRules(t, st, "")
	if before != 0 {
		t.Fatalf("%d container rules before the upgrade", before)
	}

	for i := 0; i < 2; i++ { // two starts of the upgraded hub
		NewEngine(st, nil, nil, nil, clk, "").tick(ctx)
	}
	if n := countContainerRules(t, st, ""); n != 3 {
		t.Fatalf("%d container rules after two starts, want 3", n)
	}
	if got := containerRuleNames(t, st); got["container.crashed"] != "容器异常退出" || got["container.health"] != "容器健康检查失败" {
		t.Fatalf("names %v, want the install language", got)
	}

	seedV3Exec(t, st, `DELETE FROM alert_rules WHERE metric = 'container.crashed'`)
	seedV3Exec(t, st, `UPDATE alert_rules SET threshold = 4 WHERE metric = 'container.restarts_recent'`)
	NewEngine(st, nil, nil, nil, clk, "").tick(ctx)
	if n := countContainerRules(t, st, ""); n != 2 {
		t.Fatalf("%d container rules after a third start, want 2 (the deleted one stays deleted)", n)
	}
	if n := countContainerRules(t, st, `metric = 'container.restarts_recent' AND threshold = 4`); n != 1 {
		t.Fatal("the edited rule was overwritten")
	}
}

// Seeded in English before the install language was known, the container
// rules are renamed with the others once it is (D39).
func TestLocalizeSeedsRenamesContainerRules(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	if err := SeedRulesV4(ctx, st, clk); err != nil {
		t.Fatal(err)
	}
	if got := containerRuleNames(t, st)["container.health"]; got != "Container unhealthy" {
		t.Fatalf("seeded as %q before the language is known", got)
	}
	if err := localizeSeeds(ctx, st, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	if got := containerRuleNames(t, st); got["container.crashed"] != "容器异常退出" ||
		got["container.restarts_recent"] != "容器频繁重启" || got["container.health"] != "容器健康检查失败" {
		t.Fatalf("names after localizing: %v", got)
	}
}

// A failing v4 seed is retried by the next pass and does not break load.
func TestEngineSeedV4RetriesAfterFailure(t *testing.T) {
	ctx := context.Background()
	st, clk := newSeedV3Store(t)
	seedV3Exec(t, st, `CREATE TRIGGER fail_v4 BEFORE INSERT ON alert_rules
		WHEN NEW.metric = 'container.crashed' BEGIN SELECT RAISE(ABORT, 'busy'); END`)
	eng := NewEngine(st, nil, nil, nil, clk, "")
	if err := eng.load(ctx); err != nil {
		t.Fatalf("load: %v", err)
	}
	if err := eng.seedV4(ctx); err == nil {
		t.Fatal("seedV4 succeeded although the seed failed")
	}
	if eng.seededV4 || countContainerRules(t, st, "") != 0 {
		t.Fatal("marked seeded, or rules left behind, after a failure")
	}
	seedV3Exec(t, st, `DROP TRIGGER fail_v4`)
	if err := eng.seedV4(ctx); err != nil {
		t.Fatal(err)
	}
	if !eng.seededV4 || countContainerRules(t, st, "") != 3 {
		t.Fatal("retry did not seed")
	}
}

// containerFiring returns the severity of each firing container alert by metric.
func containerFiring(e *engEnv) map[string]string {
	e.t.Helper()
	rows, err := e.st.Reader().Query(`SELECT r.metric, a.severity FROM alerts a JOIN alert_rules r ON r.id = a.rule_id
		WHERE a.resolved_at IS NULL AND r.metric IN ` + v4Metrics)
	if err != nil {
		e.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var m, sev string
		if err := rows.Scan(&m, &sev); err != nil {
			e.t.Fatal(err)
		}
		out[m] = sev
	}
	return out
}

// Acceptance 1-3 (phase 6), on the hub's side: with the agent and the engine
// both at 10 seconds, "Container crashed" fires 60 s after the first value of
// 1 (so within about 70 s of the exit) and resolves once the container runs
// again; "Container restarting repeatedly" fires at the third restart within
// 10 minutes and resolves when the count drops; "Container unhealthy" fires
// after 60 s and resolves when the check passes again.
func TestContainerDefaultRulesFireAndRecover(t *testing.T) {
	e := newEngEnv(t)
	if err := SeedRulesV4(context.Background(), e.st, e.clk); err != nil {
		t.Fatal(err)
	}
	dev := e.device("nas", "")
	type step struct {
		crashed, restarts, health float64
		want                      map[string]string // firing container alerts after this step
	}
	none := map[string]string{}
	crash := map[string]string{"container.crashed": "critical"}
	steps := []step{
		{0, 0, 1, none},
		{1, 0, 1, none},  // the container exits with code 1: pending
		{1, 0, 1, none},  // 10 s
		{1, 0, 1, none},  // 20 s
		{1, 0, 1, none},  // 30 s
		{1, 0, 1, none},  // 40 s
		{1, 0, 1, none},  // 50 s
		{1, 0, 1, crash}, // 60 s: fires
		{0, 0, 1, none},  // running again: resolved
		{0, 1, 1, none},
		{0, 2, 1, none},
		{0, 3, 1, map[string]string{"container.restarts_recent": "warning"}}, // the third restart: no duration
		{0, 1, 1, none}, // older restarts left the window
		{0, 0, 0, none}, // unhealthy: pending
		{0, 0, 0, none},
		{0, 0, 0, none},
		{0, 0, 0, none},
		{0, 0, 0, none},
		{0, 0, 0, none},
		{0, 0, 0, map[string]string{"container.health": "warning"}}, // 60 s
		{0, 0, 1, none}, // healthy again
	}
	for i, s := range steps {
		if i > 0 {
			e.clk.Advance(10 * time.Second)
		}
		e.sample(dev, "container.crashed", "web", s.crashed)
		e.sample(dev, "container.restarts_recent", "web", s.restarts)
		e.sample(dev, "container.health", "web", s.health)
		e.tick()
		got := containerFiring(e)
		if len(got) != len(s.want) {
			t.Fatalf("step %d: firing %v, want %v", i, got, s.want)
		}
		for m, sev := range s.want {
			if got[m] != sev {
				t.Fatalf("step %d: firing %v, want %v", i, got, s.want)
			}
		}
	}
	if all := e.all(); len(all) != 3 {
		t.Fatalf("%d alerts in the history, want 3", len(all))
	}
}
```

再改三个已有测试（引擎每次 `tick` 都会写第 4 套，规则总数要加上它）：

1. `hub/alert/locale_test.go` 的 `TestSeedNamesComplete` 中，在

```go
	for _, r := range seedRulesV3() {
		seeds[r.name] = true
	}
```

之后加：

```go
	for _, r := range seedRulesV4() {
		seeds[r.name] = true
	}
```

2. `hub/alert/engine_test.go` 的 `TestLoadSeedsDefaultRulesOnce` 中，把

```go
	// The phase-1, v0.3 and router defaults, each set written once.
	if want := 5 + len(seedRulesV2()) + len(seedRulesV3()); len(rules) != want {
```

替换为：

```go
	// The phase-1, v0.3, router and container defaults, each set written once.
	if want := 5 + len(seedRulesV2()) + len(seedRulesV3()) + len(seedRulesV4()); len(rules) != want {
```

3. `hub/alert/seed_v2_test.go`：`TestUpgradedPhase1DatabaseGetsV2RulesOnce` 中，把

```go
	if len(rules) != 4+len(seedRulesV2())+len(seedRulesV3()) {
		t.Fatalf("%d rules, want the 4 phase-1 rules plus %d v0.3 and %d router rules", len(rules), len(seedRulesV2()), len(seedRulesV3()))
	}
```

替换为：

```go
	if len(rules) != 4+len(seedRulesV2())+len(seedRulesV3())+len(seedRulesV4()) {
		t.Fatalf("%d rules, want the 4 phase-1 rules plus %d v0.3, %d router and %d container rules",
			len(rules), len(seedRulesV2()), len(seedRulesV3()), len(seedRulesV4()))
	}
```

`TestUpgradedPhase1DatabaseWithoutRulesGetsOnlyV2Rules` 中，把

```go
	if len(rules) != len(seedRulesV2())+len(seedRulesV3()) || countV2Rules(t, st, "") != len(seedRulesV2()) {
		t.Fatalf("%d rules, want only the %d v0.3 and %d router rules", len(rules), len(seedRulesV2()), len(seedRulesV3()))
	}
```

替换为：

```go
	if len(rules) != len(seedRulesV2())+len(seedRulesV3())+len(seedRulesV4()) || countV2Rules(t, st, "") != len(seedRulesV2()) {
		t.Fatalf("%d rules, want only the %d v0.3, %d router and %d container rules",
			len(rules), len(seedRulesV2()), len(seedRulesV3()), len(seedRulesV4()))
	}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/alert/`
Expected: 编译失败，`undefined: SeedRulesV4`、`undefined: seedRulesV4`、`eng.seedV4 undefined`、`eng.seededV4 undefined`。

- [ ] **Step 3: 实现**

新建 `hub/alert/seed_v4.go`：

```go
package alert

import (
	"context"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// seedRulesV4Key marks that the container default rules (phase 6 spec 2.2)
// were offered to this database. Later seed sets must use a new key.
const seedRulesV4Key = "seed.rules.v4"

func seedRulesV4() []seedRule {
	return []seedRule{
		// 60 s: a container that is started again within a minute does not alert.
		{"Container crashed", metrics.ContainerCrashed, ">", 0, nil, 60, "critical"},
		// The agent counts the restarts of the last 10 minutes: 3 or more alert.
		{"Container restarting repeatedly", metrics.ContainerRestartsRecent, ">", 2, nil, 0, "warning"},
		{"Container unhealthy", metrics.ContainerHealth, "<", 1, nil, 60, "warning"},
	}
}

// SeedRulesV4 inserts the container default global rules exactly once per
// database. Rules the user edits or deletes afterwards are never restored, and
// a metric that already has a global metric rule is skipped. Names follow
// install.locale as in SeedRulesV2 (D39).
func SeedRulesV4(ctx context.Context, st *store.Store, clk clock.Clock) error {
	return seedOnce(ctx, st, clk, seedRulesV4Key, seedRulesV4())
}
```

`hub/alert/locale.go`：

1. `seedNames` 连同上方注释替换为（新增最后三项；最长的键变长，`gofmt` 会重排整张表的对齐）：

```go
// seedNames maps every English seed name (defaults.go and seed_v*.go) to its
// zh-CN name. A test keeps it complete.
var seedNames = map[string]string{
	"Device offline":                  "设备离线",
	"High CPU usage":                  "CPU 使用率过高",
	"High memory usage":               "内存使用率过高",
	"Disk almost full":                "磁盘空间不足",
	"Probe failed":                    "探测失败",
	"Traffic quota above 80%":         "流量用量超过 80%",
	"Traffic quota above 95%":         "流量用量超过 95%",
	"Service expires within 7 days":   "服务将在 7 天内到期",
	"Disk SMART health failed":        "磁盘 SMART 健康检查未通过",
	"Storage pool degraded":           "存储池降级",
	"Failed system services":          "系统服务失败",
	"Temperature high":                "温度过高",
	"WAN down":                        "WAN 断开",
	"WAN packet loss high":            "WAN 丢包率过高",
	"Container crashed":               "容器异常退出",
	"Container restarting repeatedly": "容器频繁重启",
	"Container unhealthy":             "容器健康检查失败",
}
```

2. `seedDefs()` 中，在

```go
	for _, r := range seedRulesV3() {
		out = append(out, seedDef{r.name, "metric", r.metric, "*", r.op, r.threshold})
	}
```

之后加：

```go
	for _, r := range seedRulesV4() {
		out = append(out, seedDef{r.name, "metric", r.metric, "*", r.op, r.threshold})
	}
```

`hub/alert/engine.go`：

1. 结构体字段中，在

```go
	// seededV3 is the same for SeedRulesV3 (router default rules).
	seededV3 bool
```

之后加：

```go
	// seededV4 is the same for SeedRulesV4 (container default rules).
	seededV4 bool
```

2. `Run` 中把

```go
		e.trySeedV2(ctx)
		e.trySeedV3(ctx)
	}
```

替换为：

```go
		e.trySeedV2(ctx)
		e.trySeedV3(ctx)
		e.trySeedV4(ctx)
	}
```

3. `tick` 中把

```go
	e.trySeedV2(ctx)
	e.trySeedV3(ctx)
	e.maybeLocalize(ctx) // after the seeds, so that new ones are renamed too
```

替换为：

```go
	e.trySeedV2(ctx)
	e.trySeedV3(ctx)
	e.trySeedV4(ctx)
	e.maybeLocalize(ctx) // after the seeds, so that new ones are renamed too
```

4. 在 `seedV3` 函数之后加：

```go

// trySeedV4 runs seedV4 and only logs a failure: the seed is retried on the
// next pass, and evaluation goes on without the container rules meanwhile.
func (e *Engine) trySeedV4(ctx context.Context) {
	if err := e.seedV4(ctx); err != nil {
		slog.Error("alert: writing the container default rules failed, will retry", "err", err)
	}
}

// seedV4 writes the container default rules unless an earlier pass already did.
func (e *Engine) seedV4(ctx context.Context) error {
	if e.seededV4 {
		return nil
	}
	if err := SeedRulesV4(ctx, e.st, e.clk); err != nil {
		return err
	}
	e.seededV4 = true
	return nil
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `gofmt -l hub/alert; go vet -tags nowebui ./hub/alert/ && go test -tags nowebui ./hub/alert/`
Expected: `gofmt` 无输出；`ok`。

Run: `go test -tags nowebui -short ./hub/...`
Expected: 全部 `ok`（其他包不按默认规则数断言；写作时整体跑过）。

- [ ] **Step 5: 提交**

```bash
git add hub/alert/seed_v4.go hub/alert/seed_v4_test.go
git commit --only -m "feat(alert): seed the container default rules once (seed.rules.v4)" \
  -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  -- hub/alert/seed_v4.go hub/alert/seed_v4_test.go hub/alert/locale.go hub/alert/engine.go \
     hub/alert/locale_test.go hub/alert/engine_test.go hub/alert/seed_v2_test.go
```

---

### Task 7: 网页面板：指标名称、单位与告警说明

规则对话框的指标列表 `RULE_METRICS` 加三个指标（单位「数值」），规则列表与对话框因此显示它们的名称（P6-e）；告警列表对三个指标用专门的句子，只按值决定句子，用户改过的规则仍然读得通，不合适时回到通用文字。`facts` 不加字段。

**Files:**
- Modify: `web/src/models/rules.ts`、`web/src/models/rules.test.ts`
- Modify: `web/src/models/alertText.ts`、`web/src/models/alertText.test.ts`
- Modify: `web/src/i18n/phase2-keys.test.ts`
- Modify: `web/src/i18n/en.json`、`zh-CN.json`、`ja.json`；`zh-TW.json`（生成）

**Interfaces:**
- Consumes: `alertDetail(a: Alert, t: Translate, locale: string): string`、`Translate = (key: string, named: Record<string, unknown>) => string`、`metricLabelKey(metric)`、`metricUnit(metric)`、`ruleCondition(r)`；测试辅助 `alert(over)`、`render(a, 'en' | 'zh-CN')`（`alertText.test.ts`）、`rule`（`rules.test.ts` 里的 `Rule` 夹具）。
- Produces: 键 `metricName.container_crashed`、`metricName.container_restarts_recent`、`metricName.container_health`、`alerts.text.containerCrashed`（`{name}`）、`alerts.text.containerRestarts`（`{name}`、`{n}`）、`alerts.text.containerUnhealthy`（`{name}`）。

- [ ] **Step 1: 写失败的测试**

`web/src/models/alertText.test.ts` 中，在 `it('phrases an offline alert', () => {` 之前插入：

```ts
  it('phrases the alerts of the container default rules (phase 6)', () => {
    const crashed = alert({ value: 1, facts: { metric: 'container.crashed', label: 'web', op: '>', threshold: 0, duration_sec: 60 } })
    expect(render(crashed, 'en')).toBe('Container web exited abnormally (out of memory, or an exit code other than 0, 137 or 143)')
    expect(render(crashed, 'zh-CN')).toBe('容器 web 异常退出（内存不足被终止，或退出码不是 0、137、143）')
    const restarts = alert({ value: 3, facts: { metric: 'container.restarts_recent', label: 'web', op: '>', threshold: 2 } })
    expect(render(restarts, 'en')).toBe('Container web restarted 3 times in the last 10 minutes')
    expect(render(restarts, 'zh-CN')).toBe('容器 web 最近 10 分钟内重启了 3 次')
    const sick = alert({ value: 0, facts: { metric: 'container.health', label: 'web', op: '<', threshold: 1, duration_sec: 60 } })
    expect(render(sick, 'en')).toBe('Container web fails its health check')
    expect(render(sick, 'zh-CN')).toBe('容器 web 健康检查失败')
  })

  it('uses the generic text where the container sentence does not fit', () => {
    const edited = alert({ value: 1, facts: { metric: 'container.health', label: 'web', op: '>', threshold: 0 } })
    expect(render(edited, 'en')).toBe('container.health{web} = 1 (threshold > 0)')
    const noLabel = alert({ value: 1, facts: { metric: 'container.crashed', op: '>', threshold: 0 } })
    expect(render(noLabel, 'en')).toBe('container.crashed = 1 (threshold > 0)')
  })

```

`web/src/models/rules.test.ts`：导入行

```ts
import { emptyRuleForm, formToRuleInput, metricLabelKey, ruleCondition, ruleToForm, validateRuleForm } from './rules'
```

替换为：

```ts
import { emptyRuleForm, formToRuleInput, metricLabelKey, metricUnit, RULE_METRICS, ruleCondition, ruleToForm, validateRuleForm } from './rules'
```

并在 `it('describes an anomaly rule by its direction', () => {` 之前插入：

```ts
  it('names the metrics of the container default rules (phase 6)', () => {
    for (const m of ['container.crashed', 'container.restarts_recent', 'container.health']) {
      expect(RULE_METRICS.some((r) => r.metric === m), m).toBe(true)
      expect(metricUnit(m), m).toBe('number')
    }
    const crashed: Rule = { ...rule, metric: 'container.crashed', label: '*', op: '>', threshold: 0, duration_sec: 60 }
    expect(ruleCondition(crashed).params.metric).toBe('metricName.container_crashed')
  })

```

`web/src/i18n/phase2-keys.test.ts` 的 `it('has the alert texts in both languages', …)` 中（它逐字比对 `alerts.text` 并检查 `alertText.ts` 用到的键恰好是这些）：英文对象里

```ts
      anomaly: '{metric} = {value}, outside its usual range {lo} to {hi}{duration} (baseline mean {mean}, sensitivity {sensitivity})',
    })
```

替换为：

```ts
      anomaly: '{metric} = {value}, outside its usual range {lo} to {hi}{duration} (baseline mean {mean}, sensitivity {sensitivity})',
      // p6-01: the container default rules.
      containerCrashed: 'Container {name} exited abnormally (out of memory, or an exit code other than 0, 137 or 143)',
      containerRestarts: 'Container {name} restarted {n} times in the last 10 minutes',
      containerUnhealthy: 'Container {name} fails its health check',
    })
```

中文对象里

```ts
      anomaly: '{metric} 当前为 {value}，超出平时范围 {lo} 至 {hi}{duration}（基线均值 {mean}，灵敏度 {sensitivity}）',
    })
```

替换为：

```ts
      anomaly: '{metric} 当前为 {value}，超出平时范围 {lo} 至 {hi}{duration}（基线均值 {mean}，灵敏度 {sensitivity}）',
      containerCrashed: '容器 {name} 异常退出（内存不足被终止，或退出码不是 0、137、143）',
      containerRestarts: '容器 {name} 最近 10 分钟内重启了 {n} 次',
      containerUnhealthy: '容器 {name} 健康检查失败',
    })
```

- [ ] **Step 2: 运行，确认失败**

Run: `pnpm --dir web exec vitest run src/models/alertText.test.ts src/models/rules.test.ts src/i18n/phase2-keys.test.ts`
Expected: FAIL：`expected 'container.crashed{web} = 1 (threshold > 0 for 60s)' to be 'Container web exited abnormally …'`、`container.crashed: expected false to be true`、`has the alert texts in both languages` 的对象不等。

- [ ] **Step 3: 实现**

`web/src/models/rules.ts` 的 `RULE_METRICS` 中，把

```ts
  { metric: 'diskio.busy', unit: 'percent' },
]
```

替换为：

```ts
  { metric: 'diskio.busy', unit: 'percent' },
  // The metrics of the container default rules (phase 6), so the rules list
  // and the dialog name them.
  { metric: 'container.crashed', unit: 'number' },
  { metric: 'container.restarts_recent', unit: 'number' },
  { metric: 'container.health', unit: 'number' },
]
```

（异常检测类型的下拉框经 `anomalyMetrics(RULE_METRICS)` 过滤，Task 3 已让这三个被滤掉。）

`web/src/models/alertText.ts`：

1. 在 `// alertDetail phrases an alert's detail in the reader's language from its` 这段注释之前插入：

```ts
// containerText phrases the alerts of the container default rules (phase 6):
// "Container web exited abnormally" says more than "container.crashed{web} = 1".
// The label is the container name. Only the value decides the sentence, so a
// rule the user edited (another operator or threshold) still reads right; a
// value the sentence does not fit gets the generic text (null).
function containerText(metric: string, name: string, value: number, t: Translate, num: (v: number) => string): string | null {
  if (name === '') return null
  switch (metric) {
    case 'container.crashed':
      return value >= 1 ? t('alerts.text.containerCrashed', { name }) : null
    case 'container.health':
      return value < 1 ? t('alerts.text.containerUnhealthy', { name }) : null
    case 'container.restarts_recent':
      return t('alerts.text.containerRestarts', { name, n: num(value) })
    default:
      return null
  }
}

```

2. `case 'metric':` 中把

```ts
      if (a.value === null) return a.detail
      const label = plain(f.label)
```

替换为：

```ts
      if (a.value === null) return a.detail
      const label = plain(f.label)
      const container = containerText(plain(f.metric), label, a.value, t, num)
      if (container !== null) return container
```

三个语言包（嵌套对象；只加键，不动其他内容）：

- `metricName` 对象中，在 `"diskio_busy"` 一项之后加三项：

| 键 | `en.json` | `zh-CN.json` | `ja.json` |
|---|---|---|---|
| `container_crashed` | `Container exited abnormally (1 yes, 0 no)` | `容器异常退出（1 是，0 否）` | `コンテナの異常終了（1 はい、0 いいえ）` |
| `container_restarts_recent` | `Container restarts in the last 10 minutes` | `容器最近 10 分钟的重启次数` | `直近 10 分間のコンテナ再起動回数` |
| `container_health` | `Container health check (1 healthy, 0 unhealthy)` | `容器健康检查（1 健康，0 不健康）` | `コンテナのヘルスチェック（1 正常、0 異常）` |

- `alerts.text` 对象中，在 `"anomaly"` 一项之后加三项：

| 键 | `en.json` | `zh-CN.json` | `ja.json` |
|---|---|---|---|
| `containerCrashed` | `Container {name} exited abnormally (out of memory, or an exit code other than 0, 137 or 143)` | `容器 {name} 异常退出（内存不足被终止，或退出码不是 0、137、143）` | `コンテナ {name} が異常終了しました（メモリ不足、または終了コードが 0、137、143 以外）` |
| `containerRestarts` | `Container {name} restarted {n} times in the last 10 minutes` | `容器 {name} 最近 10 分钟内重启了 {n} 次` | `コンテナ {name} が直近 10 分間に {n} 回再起動しました` |
| `containerUnhealthy` | `Container {name} fails its health check` | `容器 {name} 健康检查失败` | `コンテナ {name} のヘルスチェックが失敗しています` |

例如 `en.json` 改完后这两处是：

```json
    "diskio_busy": "Disk busy",
    "container_crashed": "Container exited abnormally (1 yes, 0 no)",
    "container_restarts_recent": "Container restarts in the last 10 minutes",
    "container_health": "Container health check (1 healthy, 0 unhealthy)"
  },
```

```json
      "anomaly": "{metric} = {value}, outside its usual range {lo} to {hi}{duration} (baseline mean {mean}, sensitivity {sensitivity})",
      "containerCrashed": "Container {name} exited abnormally (out of memory, or an exit code other than 0, 137 or 143)",
      "containerRestarts": "Container {name} restarted {n} times in the last 10 minutes",
      "containerUnhealthy": "Container {name} fails its health check"
    }
```

再生成繁体中文（同时会重写手机端的 `zh-TW.json`，Task 8 再生成一次即可，提交时各提交各的）：

```bash
pnpm --dir site run zh-tw:json
git diff --stat -- web/src/i18n/zh-TW.json
```

Expected: `wrote web/src/i18n/zh-TW.json`、`wrote mobile/src/i18n/zh-TW.json`；网页的 `zh-TW.json` 多 6 个键（例如 `容器 {name} 異常退出（記憶體不足被終止，或退出碼不是 0、137、143）`）。此时手机端的 `zh-TW.json` 应当没有变化（`git diff --stat -- mobile/src/i18n/zh-TW.json` 无输出）。

- [ ] **Step 4: 运行，确认通过**

```bash
pnpm --dir web exec vitest run src/models src/i18n
pnpm --dir web run typecheck
node scripts/i18n-check.mjs web/src/i18n --placeholders vue
pnpm --dir site run zh-tw:check
pnpm --dir web run test
```

Expected: Vitest 全部通过（写作时 `src/models src/i18n` 为 39 个文件 327 项）；`typecheck` 无错误；`i18n-check web/src/i18n: 0 error(s), 0 warning(s)`；`zh-tw:check` 不报过期；完整 `test` 通过。

- [ ] **Step 5: 提交**

```bash
git commit --only -m "feat(web): name the container alert metrics and phrase their alerts" \
  -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  -- web/src/models/rules.ts web/src/models/rules.test.ts web/src/models/alertText.ts web/src/models/alertText.test.ts \
     web/src/i18n/phase2-keys.test.ts web/src/i18n/en.json web/src/i18n/zh-CN.json web/src/i18n/ja.json web/src/i18n/zh-TW.json
```

---

### Task 8: 手机端告警说明

手机端没有指标名表（只有告警文字，P6-e），所以只移植网页 `containerText` 的三句话。

**Files:**
- Modify: `mobile/src/data/alertText.ts`、`mobile/src/data/__tests__/alertText.test.ts`
- Modify: `mobile/src/i18n/en.json`、`zh-CN.json`、`ja.json`；`zh-TW.json`（生成）

**Interfaces:**
- Consumes: `alertDetail(alert: Alert, t: Translate, locale: string): string`（其中 `num = (value: unknown) => string`、`plain(value: unknown): string`、`finite(value): value is number`）；测试辅助 `alert(over)`、`render(a, language)`。
- Produces: 键 `alerts.textContainerCrashed`（`{{name}}`）、`alerts.textContainerRestarts`（`{{name}}`、`{{n}}`）、`alerts.textContainerUnhealthy`（`{{name}}`）。

- [ ] **Step 1: 写失败的测试**

`mobile/src/data/__tests__/alertText.test.ts` 中，在 `it('phrases an offline alert', () => {` 之前插入：

```ts
  it('phrases the alerts of the container default rules (phase 6)', () => {
    const crashed = alert({
      value: 1,
      facts: { metric: 'container.crashed', label: 'web', op: '>', threshold: 0, duration_sec: 60 },
    });
    expect(render(crashed, 'en')).toBe(
      'Container web exited abnormally (out of memory, or an exit code other than 0, 137 or 143)',
    );
    expect(render(crashed, 'zh-CN')).toBe('容器 web 异常退出（内存不足被终止，或退出码不是 0、137、143）');
    const restarts = alert({
      value: 3,
      facts: { metric: 'container.restarts_recent', label: 'web', op: '>', threshold: 2 },
    });
    expect(render(restarts, 'en')).toBe('Container web restarted 3 times in the last 10 minutes');
    expect(render(restarts, 'zh-CN')).toBe('容器 web 最近 10 分钟内重启了 3 次');
    const sick = alert({
      value: 0,
      facts: { metric: 'container.health', label: 'web', op: '<', threshold: 1, duration_sec: 60 },
    });
    expect(render(sick, 'en')).toBe('Container web fails its health check');
    expect(render(sick, 'zh-CN')).toBe('容器 web 健康检查失败');
  });

  it('uses the generic text where the container sentence does not fit', () => {
    const edited = alert({ value: 1, facts: { metric: 'container.health', label: 'web', op: '>', threshold: 0 } });
    expect(render(edited, 'en')).toBe('container.health{web} = 1 (threshold > 0)');
    const noLabel = alert({ value: 1, facts: { metric: 'container.crashed', op: '>', threshold: 0 } });
    expect(render(noLabel, 'en')).toBe('container.crashed = 1 (threshold > 0)');
  });

```

Run: `cd mobile && EXPO_NO_TELEMETRY=1 pnpm test -- src/data/__tests__/alertText.test.ts`
Expected: FAIL，`Expected: "Container web exited abnormally …" Received: "container.crashed{web} = 1 (threshold > 0 for 60 s)"`。

- [ ] **Step 2: 实现**

`mobile/src/data/alertText.ts`：

1. 在

```ts
/** i18next's t, from useTranslation() or i18n.getFixedT(language). */
export type Translate = TFunction;
```

之后插入：

```ts

/**
 * The alerts of the container default rules (phase 6), as in
 * web/src/models/alertText.ts: the label is the container name, and only the
 * value decides the sentence, so a rule the user edited still reads right.
 * null means the generic metric text.
 */
function containerText(
  metric: string,
  name: string,
  value: number,
  t: Translate,
  num: (value: unknown) => string,
): string | null {
  if (name === '') return null;
  switch (metric) {
    case 'container.crashed':
      return value >= 1 ? t('alerts.textContainerCrashed', { name }) : null;
    case 'container.health':
      return value < 1 ? t('alerts.textContainerUnhealthy', { name }) : null;
    case 'container.restarts_recent':
      return t('alerts.textContainerRestarts', { name, n: num(value) });
    default:
      return null;
  }
}
```

2. `case 'metric':` 中把

```ts
      if (!finite(alert.value)) return alert.detail;
      const label = plain(facts.label);
```

替换为：

```ts
      if (!finite(alert.value)) return alert.detail;
      const label = plain(facts.label);
      const container = containerText(plain(facts.metric), label, alert.value, t, num);
      if (container !== null) return container;
```

三个语言包的 `alerts` 对象中，在 `"textLoss"` 一项之后加：

| 键 | `en.json` | `zh-CN.json` | `ja.json` |
|---|---|---|---|
| `textContainerCrashed` | `Container {{name}} exited abnormally (out of memory, or an exit code other than 0, 137 or 143)` | `容器 {{name}} 异常退出（内存不足被终止，或退出码不是 0、137、143）` | `コンテナ {{name}} が異常終了しました（メモリ不足、または終了コードが 0、137、143 以外）` |
| `textContainerRestarts` | `Container {{name}} restarted {{n}} times in the last 10 minutes` | `容器 {{name}} 最近 10 分钟内重启了 {{n}} 次` | `コンテナ {{name}} が直近 10 分間に {{n}} 回再起動しました` |
| `textContainerUnhealthy` | `Container {{name}} fails its health check` | `容器 {{name}} 健康检查失败` | `コンテナ {{name}} のヘルスチェックが失敗しています` |

（`en.json` 中改完后：`"textLoss": " (packet loss: {{v}}%)",` 后接这三行，最后一行不带逗号。）

```bash
pnpm --dir site run zh-tw:json
git diff --stat -- mobile/src/i18n/zh-TW.json
```

Expected: 手机端 `zh-TW.json` 多 3 个键（例如 `容器 {{name}} 健康檢查失敗`）；网页的 `zh-TW.json` 与 Task 7 提交的一致（`git diff --stat -- web/src/i18n/zh-TW.json` 无输出）。

- [ ] **Step 3: 运行，确认通过**

```bash
cd mobile
EXPO_NO_TELEMETRY=1 pnpm test -- src/data/__tests__/alertText.test.ts src/i18n
EXPO_NO_TELEMETRY=1 pnpm typecheck
EXPO_NO_TELEMETRY=1 pnpm lint
EXPO_NO_TELEMETRY=1 pnpm test
cd ..
node scripts/i18n-check.mjs mobile/src/i18n --placeholders i18next
pnpm --dir site run zh-tw:check
```

Expected: Jest 通过（写作时前一条命令 4 个套件 34 项）；`typecheck`、`lint` 无错误；`i18n-check mobile/src/i18n: 0 error(s), 0 warning(s)`；`zh-tw:check` 不报过期。

- [ ] **Step 4: 提交**

```bash
git commit --only -m "feat(mobile): phrase the alerts of the container default rules" \
  -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  -- mobile/src/data/alertText.ts mobile/src/data/__tests__/alertText.test.ts \
     mobile/src/i18n/en.json mobile/src/i18n/zh-CN.json mobile/src/i18n/ja.json mobile/src/i18n/zh-TW.json
```

---

### Task 9: 文档与验证清单

**Files:**
- Modify: `site/guide/alerts.md`、`site/zh/guide/alerts.md`
- Modify: `site/reference/agent-config.md`、`site/zh/reference/agent-config.md`
- Modify: `site/guide/router-clients.md`、`site/zh/guide/router-clients.md`、`site/guide/install-freebsd.md`、`site/zh/guide/install-freebsd.md`
- Modify: `site/scripts/check-docs.mjs`
- Modify: `CONTRIBUTING.md`、`docs/ROADMAP.md`
- Modify: `docs/superpowers/specs/2026-12-10-omniviewplus-design.md`、`docs/superpowers/specs/2026-12-10-phase-1-core-spec.md`、`docs/superpowers/specs/2026-12-17-phase-6-alerting-polish-spec.md`
- Create: `docs/verification/p6-containers.md`

**Interfaces:**
- Consumes: Task 1–8 的行为与测试名；Task 1、5 报告里的体积表。
- Produces: 文档；`check-docs.mjs` 的 `CONTAINER_ALERT_TOKENS`。

不改的：`site/ja/`（没有这两页）；`site/zh-TW/`（构建时生成）；`docs/verification/` 下已有的记录与历史发布说明（规格第 4 节）；`site/guide/install-openwrt.md`（它说的是二进制约 11 MB，与上限无关，仍然正确）。

- [ ] **Step 1: 先让文档检查失败**

`site/scripts/check-docs.mjs`：在 `// Pages that are not platform pages but state their verification status in` 这段注释之前插入：

```js
// v0.8 (phase 6, plan 1): the container alert metrics, in the alerts guide
// (default rules, anomaly refusals) and in the agent's collector table.
const CONTAINER_ALERT_TOKENS = ['container.crashed', 'container.health', 'container.restarts_recent']

```

在 `requireCode('guide/router-clients.md', CLIENTS_TOKENS)` 之后加：

```js
requireCode('guide/alerts.md', [...CONTAINER_ALERT_TOKENS, 'docker stop', 'docker rm', '0', '137', '143'])
requireCode('reference/agent-config.md', CONTAINER_ALERT_TOKENS)
```

Run: `pnpm --dir site run check`
Expected: 失败，列出 `guide/alerts.md: \`container.crashed\` is not documented` 等（中英文两页、两个文件）。

- [ ] **Step 2: 告警指南（英文）**

`site/guide/alerts.md`：

1. 在「Default rules」一节、v0.3 表格下面那段（以 `so the new rules stay quiet on the other devices.` 结尾）之后，空一行插入：

```markdown
Version 0.8 adds three global rules for containers, in the same way: on new installations, and once when an existing hub is upgraded.

| Rule | Condition | Duration | Severity |
|---|---|---|---|
| Container crashed | `container.crashed` > 0 on any container | 60 seconds | critical |
| Container restarting repeatedly | `container.restarts_recent` > 2 on any container (3 or more restarts in 10 minutes) | none | warning |
| Container unhealthy | `container.health` < 1 on any container | 60 seconds | warning |

They repeat every 1800 seconds too and resolve as soon as the threshold is no longer crossed. The agent's `containers` collector computes the three metrics every 10 seconds, with the container name as the label, so each container alerts on its own (see [Collectors](/reference/agent-config#collectors)):

- `container.crashed` is 1 when a container that is not running, restarting or paused ended its last run abnormally: it was killed for running out of memory, or it exited with a code other than `0`, `137` and `143`. Those three are a normal end, `docker stop` (SIGTERM) and `docker kill` or a stop that timed out (SIGKILL), so a container you stop yourself does not alert. A container that never started is 0, and so is one that its restart policy is restarting. An application that exits with another code when it is stopped (some return `1` on SIGTERM) does alert; edit the rule or create a more specific one for that machine (see [Which rule applies](#which-rule-applies)).
- `container.restarts_recent` is how often the container's restart count went up in the last 10 minutes. Docker raises that count when the restart policy restarts the container, not on `docker restart`. The agent keeps the counts in memory, so after the agent itself restarts it counts from 0 again.
- `container.health` is 1 while a running container's health check passes and 0 while it fails. Containers without a health check, or whose check is still `starting`, have no value. Stopped containers have no value either: Docker marks the check of a stopped container as unhealthy, which is no failure.

When a container is removed (`docker rm`) while one of its alerts is firing, its metrics stop and the alert has **no data**: it neither fires nor resolves (see [How an alert moves through its states](#how-an-alert-moves-through-its-states)). Acknowledge it to stop the reminders. The same holds for a health alert of a container that is stopped, until the container runs again. Agents older than 0.8 do not send the three metrics, so the rules stay quiet for them. Anomaly rules cannot use them (see [Anomaly rules](#anomaly-rules)).

**Not verified** with real containers: the collector and the rules are tested against a fake Docker API only. The steps for a real Docker host are in [docs/verification/p6-containers.md](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p6-containers.md) (in Chinese).
```

2. 「Names of the default rules」一节中，把 `Default rules added later, such as the v0.3 rules on an upgraded hub, are created in that language directly.` 替换为 `Default rules added later, such as the v0.3 or v0.8 rules on an upgraded hub, are created in that language directly.`

3. 「Anomaly rules」一节的拒绝列表

```markdown
- states: `wan.up`, `wan.mwan3_online`, `smart.health`, `pool.health`, `container.state`;
- values that only grow or count down: `uptime`, `net.rx_total`, `net.tx_total`, `smart.power_on_hours`, `smart.reallocated`, `smart.media_errors`, `smart.wear_pct`, `container.restarts`, `traffic.used`, `traffic.days_left`.
```

替换为：

```markdown
- states: `wan.up`, `wan.mwan3_online`, `smart.health`, `pool.health`, `container.state`, `container.crashed`, `container.health`;
- values that only grow or count down: `uptime`, `net.rx_total`, `net.tx_total`, `smart.power_on_hours`, `smart.reallocated`, `smart.media_errors`, `smart.wear_pct`, `container.restarts`, `traffic.used`, `traffic.days_left`;
- counts of recent events, which are 0 almost always: `container.restarts_recent`.
```

- [ ] **Step 3: 告警指南（中文）**

`site/zh/guide/alerts.md`：

1. 标题 `### 默认规则` 改为 `### 默认规则 {#default-rules}`（与英文锚点一致，下面的链接要用；全站没有指向 `#默认规则` 的链接，写作时确认过：`grep -rn 'alerts#默认规则' site` 无输出）。

2. 在 0.3 版表格下面那段（以 `所以其他设备不会触发这些新规则。` 结尾）之后，空一行插入：

```markdown
0.8 版以同样的方式新增三条容器的全局规则：新安装时创建，已有的服务端在升级时也会添加一次。

| 规则 | 条件 | 持续时间 | 级别 |
|---|---|---|---|
| 容器异常退出（Container crashed） | 任一容器 `container.crashed` > 0 | 60 秒 | critical |
| 容器频繁重启（Container restarting repeatedly） | 任一容器 `container.restarts_recent` > 2（10 分钟内重启 3 次及以上） | 无 | warning |
| 容器健康检查失败（Container unhealthy） | 任一容器 `container.health` < 1 | 60 秒 | warning |

它们的重发间隔同样是 1800 秒，不再越过阈值就恢复。这三个指标由采集端的 `containers` 采集器每 10 秒算出，标签是容器名，所以每个容器各自告警（见[采集器](/zh/reference/agent-config#采集器)）：

- `container.crashed`：容器不在运行、重启中或暂停状态，并且上一次运行异常结束（因内存不足被终止，或退出码不是 `0`、`137`、`143`）时为 1。这三个退出码对应正常结束、`docker stop`（SIGTERM）以及 `docker kill` 或停止超时（SIGKILL），所以你自己停止的容器不会告警。从未启动过的容器为 0，正在被重启策略重启的容器也为 0。有的程序在被停止时以别的退出码退出（例如收到 SIGTERM 时返回 `1`），这样的容器会告警；可以修改这条规则，或者为那台机器建一条更具体的规则（见[哪条规则生效](#哪条规则生效)）。
- `container.restarts_recent`：最近 10 分钟内容器重启次数增加了多少。Docker 只在重启策略重启容器时增加这个次数，`docker restart` 不算。采集端只在内存里记录这些次数，所以采集端自己重启后从 0 重新计数。
- `container.health`：正在运行的容器健康检查通过时为 1，失败时为 0。没有配置健康检查、或检查结果还是 `starting` 的容器没有这个值。停止的容器也没有：Docker 会把停止的容器的健康检查标为 unhealthy，那不是故障。

告警触发期间容器被删除（`docker rm`）时，它的指标不再上报，告警变为**无数据**：既不触发也不恢复（见[告警的状态流转](#告警的状态流转)）。确认这条告警即可停止重复提醒。健康检查告警触发期间容器被停止时也一样，直到容器再次运行。0.8 之前的采集端不发送这三个指标，这些规则对它们不会触发。异常检测规则不能使用这三个指标（见[异常检测规则](#anomaly-rules)）。

**未验证**：采集器和规则只用模拟的 Docker 接口测试过。在真实 Docker 主机上的检查步骤见 [docs/verification/p6-containers.md](https://github.com/tsix2019/omniviewplus/blob/main/docs/verification/p6-containers.md)。
```

3. 「默认规则的名称」一节中，把 `之后才添加的默认规则（例如升级上来的服务端上的 v0.3 规则）直接以该语言创建。` 替换为 `之后才添加的默认规则（例如升级上来的服务端上的 v0.3 或 v0.8 规则）直接以该语言创建。`

4. 「异常检测规则」一节的拒绝列表

```markdown
- 状态值：`wan.up`、`wan.mwan3_online`、`smart.health`、`pool.health`、`container.state`；
- 只增不减或只减不增的值：`uptime`、`net.rx_total`、`net.tx_total`、`smart.power_on_hours`、`smart.reallocated`、`smart.media_errors`、`smart.wear_pct`、`container.restarts`、`traffic.used`、`traffic.days_left`。
```

替换为：

```markdown
- 状态值：`wan.up`、`wan.mwan3_online`、`smart.health`、`pool.health`、`container.state`、`container.crashed`、`container.health`；
- 只增不减或只减不增的值：`uptime`、`net.rx_total`、`net.tx_total`、`smart.power_on_hours`、`smart.reallocated`、`smart.media_errors`、`smart.wear_pct`、`container.restarts`、`traffic.used`、`traffic.days_left`；
- 近期事件的次数，几乎总是 0：`container.restarts_recent`。
```

- [ ] **Step 4: 采集端参考与旧上限的说法**

`site/reference/agent-config.md` 的「Collectors」表中，`containers` 一行里把

```
network rates and restarts per container (`container.*`), plus a snapshot (name, image, state, health, ports, restarts).
```

替换为：

```
network rates and restarts per container (`container.*`), plus a snapshot (name, image, state, health, ports, restarts). For the container [default rules](/guide/alerts#default-rules) also whether it crashed (`container.crashed`, 1 or 0), its health check (`container.health`, 1 healthy or 0 unhealthy, only for running containers with a health check) and its restarts in the last 10 minutes (`container.restarts_recent`). A running container has up to 10 series and the hub keeps at most 2,000 series per device, so on a host with about 180 containers or more some new series are dropped (the hub logs a warning).
```

`site/zh/reference/agent-config.md` 的「采集器」表中，`containers` 一行里把

```
网络速率和重启次数（`container.*`），另有一份快照（名称、镜像、状态、健康状态、端口、重启次数）。
```

替换为：

```
网络速率和重启次数（`container.*`），另有一份快照（名称、镜像、状态、健康状态、端口、重启次数）。为容器的[默认规则](/zh/guide/alerts#default-rules)还会上报是否异常退出（`container.crashed`，1 或 0）、健康检查（`container.health`，1 健康、0 不健康，只对配置了健康检查且正在运行的容器）和最近 10 分钟的重启次数（`container.restarts_recent`）。一个运行中的容器最多有 10 个序列，服务端每台设备最多保存 2,000 个序列，所以容器约 180 个以上的主机会有新序列被丢弃（服务端记一条警告日志）。
```

`site/guide/router-clients.md`：把 `On mips and mipsle routers the agent binary is up to 12 MiB, because the collector is part of every Linux build.` 替换为 `Because the collector is part of every Linux build, the agent binary on mips and mipsle routers is about 11.5 MB (11,534,529 bytes when the collector was added); the size check allows 16 MiB for every target.`

`site/zh/guide/router-clients.md`：把 `由于该采集器编进了所有 Linux 版本，mips 和 mipsle 路由器上的采集端二进制最大为 12MiB。` 替换为 `由于该采集器编进了所有 Linux 版本，mips 和 mipsle 路由器上的采集端二进制约 11.5 MB（加入该采集器时实测 11,534,529 字节）；体积检查对所有目标的上限是 16 MiB。`

`site/guide/install-freebsd.md`：把 `(10,055,852 bytes, within its 10 MiB limit)` 替换为 `(10,055,852 bytes; the size limit is 16 MiB)`。
`site/zh/guide/install-freebsd.md`：把 `（10,055,852 字节，在 10 MiB 的限制之内）` 替换为 `（10,055,852 字节；体积上限为 16 MiB）`。

Run: `pnpm --dir site run check && pnpm --dir site run test && pnpm --dir site run build`
Expected: `check-docs: OK (…)`（日语缺页只是警告）；`test` 全部通过；`build` 结束于 `check-dist: OK (…)`。写作时在副本中跑过：check 通过，test 57 项通过，build 137 个 HTML。

- [ ] **Step 5: 仓库文档与规格修订说明**

`CONTRIBUTING.md`：把以 `The agent binary has a size limit` 开头的那一段整段替换为：

```markdown
The agent binary has a size limit (`-trimpath -ldflags "-s -w"`, `CGO_ENABLED=0`): 16 MiB (16,777,216 bytes) for each of the 12 release targets. CI builds all of them with `go run ./internal/agentsize -config .goreleaser.yaml -out build/agentsize` and fails when one is over the limit. The largest are linux/mips and linux/mipsle, at about 11.5 MB.
```

`docs/superpowers/specs/2026-12-10-omniviewplus-design.md` §4.4：在最后一条修订说明（`> 修订（2026-12-17）：第 5 期加入 freebsd/amd64 …`）之后，空一行加：

```markdown
> 修订（2026-12-17，第 6 期）：全部 12 个采集端目标的上限统一为 16 MiB（16,777,216 字节；第 6 期用户决定 2），取代上面 10/11/12 MiB 三档（D48、P5-j、P5-o）。统一时最大的目标是 linux/mips 与 linux/mipsle，约 11.5 MB；小闪存路由器的实际占用以压缩后的软件包为准。见[第 6 期规格](2026-12-17-phase-6-alerting-polish-spec.md)第 4 节。
```

`docs/superpowers/specs/2026-12-10-phase-1-core-spec.md` 验收标准 4 下：在最后一条修订说明（`> 修订（2026-12-17）：第 5 期加入 freebsd/amd64 …`）之后，空一行加同样一段（链接写 `2026-12-17-phase-6-alerting-polish-spec.md`，两份文件在同一目录）。

`docs/superpowers/specs/2026-12-17-phase-6-alerting-polish-spec.md` 附录 A：在 `实施中的决定从 P6-a 开始编号，记在这里。` 之后，空一行加入协调者确认后的 P6-a…P6-g（照抄本文「规格澄清」的七条；协调者改过的，写改后的内容）。

`docs/ROADMAP.md`：

1. 「总览」表最后一行之后加：

```markdown
| 6 | 告警收尾与打磨 | 实施中，计划作为 v0.8.0 发布 | 5 |
```

2. 「第 5 期」一节里 `**没有做、仍然开放的两项**（从第 2 期推迟，D50）：` 改为 `**没有做、仍然开放的两项**（从第 2 期推迟，D50；第 6 期处理，见下）：`。

3. 在「第 5 期」一节之后、`---`（「贯穿各期的要求」之前）插入：

```markdown
## 第 6 期：告警收尾与打磨（实施中，计划随 v0.8.0 发布）

按[第 6 期规格](superpowers/specs/2026-12-17-phase-6-alerting-polish-spec.md)实施，分三份计划：

- 容器异常默认规则（计划 1）：容器异常退出、频繁重启、健康检查失败，即第 2 期推迟的「容器异常」（D50）。采集端新增 `container.crashed`、`container.health`、`container.restarts_recent`，规则仍是普通的指标规则，升级时只插入一次（`seed.rules.v4`）
- 采集端体积上限（计划 1）：全部 12 个目标统一为 16 MiB（16,777,216 字节；用户决定 2），取代 10/11/12 MiB 三档
- 告警合并摘要（计划 2）：每个通知渠道可选的合并时间段，critical 告警仍立即单独发送
- 第 5 期评审留下的一批后续项（计划 3）

**当前状态（计划 1 完成时）**：容器规则与体积上限的代码、自动化测试和文档已完成；在真实 Docker 中的验收 1–3 见 [`verification/p6-containers.md`](verification/p6-containers.md)，标「未验证」的项还没有做。
```

- [ ] **Step 6: 验证清单**

运行并记下结果（写进下面文件的「本机已验证」表）：

```bash
export PATH="/c/Program Files/Go/bin:$HOME/go/bin:$PATH"
git rev-parse --short HEAD
go test -count=1 ./internal/agentsize/ ./proto/metrics/ ./agent/dockerapi/... ./agent/collector/
go test -count=1 -tags nowebui ./hub/alert/ ./hub/promexport/
pnpm --dir web exec vitest run src/models/alertText.test.ts src/models/rules.test.ts src/models/anomalyRule.test.ts src/i18n
(cd mobile && EXPO_NO_TELEMETRY=1 pnpm test -- src/data/__tests__/alertText.test.ts src/i18n)
```

新建 `docs/verification/p6-containers.md`（「代码」一行写上面 `git rev-parse` 的输出；「结果」列按实际运行结果填写，失败的不能写「通过」；真实 Docker 的各项在真正做过之前一律保留「未验证」）：

````markdown
# 第 6 期：容器异常默认规则与采集端体积上限的验证

对应第 6 期规格第 2 节（A 容器异常默认规则）、第 4 节（C 采集端体积上限）和验收标准 1–4、6，以及附录 A 的决定 P6-a…P6-g。

- 日期：2026-12-17
- 验证人：实施代理（p6-01 文档任务）
- 代码：`phase-6` @ `git rev-parse --short HEAD` 的输出
- 环境：Windows 11、Go 1.26.12（`-tags nowebui`）；Linux 与 `-race` 在 Docker `golang:1.26` 中运行；容器的判断只用 `agent/dockerapi/dockertest` 的假 Docker 接口测过。

> 「结果」列写「通过」「未验证」或「未执行」加原因。

## 本机已验证

| # | 内容 | 依据 | 结果 |
|---|---|---|---|
| 1 | `container.crashed`：退出码 1、OOM 为 1；`docker stop`（143）、`docker kill`（137）、运行中、重启中、从未启动为 0；再次运行后回到 0（验收 1 的采集端部分） | `TestContainerCrashedValue`、`TestContainersReportCrashes` | 通过 |
| 2 | `container.restarts_recent`：最近 10 分钟的增加次数，以第一次读数为基线；10 分钟后回到 0；次数变小时重新累计（验收 2 的采集端部分） | `TestRestartHistory`、`TestContainersReportRecentRestarts` | 通过 |
| 3 | `container.health`：运行中的 healthy 为 1、unhealthy 为 0；`starting`、无健康检查、已停止（Docker 标为 unhealthy）不报（验收 3 的采集端部分，P6-a） | `TestContainerHealthValue`、`TestContainersReportHealth` | 通过 |
| 4 | 已有采集行为不变（快照、200 个上限、Inspect 暂时失败时沿用上一次结果，P6-b） | `agent/collector` 的其余 `TestContainers*`；Docker 中 `go test -race ./agent/collector/ ./agent/dockerapi/...` | 通过 |
| 5 | 服务端：「容器异常退出」在第一个 1 之后 60 秒触发、恢复；「容器频繁重启」第 3 次重启时触发；「容器健康检查失败」60 秒后触发、恢复（验收 1–3 的服务端部分） | `TestContainerDefaultRulesFireAndRecover` | 通过 |
| 6 | 第 4 套默认规则只插入一次；编辑或删除后不恢复；跳过已有全局规则的指标；名称跟随 `install.locale`，语言确定前插入的会被改名；从 v0.7 数据库升级（验收 4） | `TestSeedRulesV4*`、`TestUpgradedDatabaseGetsV4RulesOnce`、`TestLocalizeSeedsRenamesContainerRules`、`TestEngineSeedV4RetriesAfterFailure`、`TestSeedNamesComplete` | 通过 |
| 7 | 异常检测拒绝三个指标（服务端与网页两份列表，P6-c） | `TestNormalizeAnomalyRefusesContainerAlertMetrics`、`TestNormalizeAnomalyRefusesStatesAndCounters`、`web/src/models/anomalyRule.test.ts` | 通过 |
| 8 | 指标名、`ExpectedInterval`、Prometheus 注册表同步 | `TestContainerAlertMetricNames`、`TestRegistryMatchesProtoMetrics` | 通过 |
| 9 | 网页：规则对话框的指标名与单位、告警说明（中英文）；手机端告警说明（中英文） | `web/src/models/rules.test.ts`、`alertText.test.ts`、`src/i18n`；`mobile/src/data/__tests__/alertText.test.ts`、`mobile/src/i18n` | 通过 |
| 10 | `agentsize` 对 12 个目标都以 16 MiB 判定并通过（验收 6） | `TestLimits`；`go run ./internal/agentsize -config .goreleaser.yaml -out <仓库外目录>`，体积表见下 | 通过 |

体积表（Task 5 Step 4 的输出，按实际抄录）：

| 目标 | 字节 | 上限 | 余量 |
|---|---|---|---|
| （12 行，照抄 `agentsize` 的输出） | | 16,777,216 | |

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
| D1 | `docker run -d --name p6-exit1 alpine sh -c 'if [ -f /ok ]; then sleep 3600; else touch /ok; sleep 5; exit 1; fi'` | 退出后约 60–75 秒出现「容器异常退出」（critical，标签 `p6-exit1`） | 未验证 |
| D2 | `docker start p6-exit1`（第二次运行会一直运行） | 告警在下一个评估周期恢复 | 未验证 |
| D3 | `docker run -d --name p6-oom --memory 32m alpine sh -c 'tail /dev/zero'` | 被 OOM 杀死（`docker inspect -f '{{.State.OOMKilled}} {{.State.ExitCode}}' p6-oom` 为 `true 137`），约 60–75 秒后「容器异常退出」 | 未验证 |
| D4 | `docker run -d --name p6-stop nginx:alpine`，运行后 `docker stop p6-stop`；再 `docker run -d --name p6-kill alpine sleep 3600` 后 `docker kill p6-kill` | 退出码分别为 0 和 137，都**不**告警 | 未验证 |
| D5 | `docker run -d --name p6-loop --restart on-failure:3 alpine sh -c 'sleep 20; exit 1'` | 第 3 次重启时出现「容器频繁重启」（`docker inspect -f '{{.RestartCount}}' p6-loop` 为 3）；重启策略放弃后容器以 1 退出，随后也出现「容器异常退出」（符合预期）；最后一次重启 10 分钟后「容器频繁重启」恢复 | 未验证 |
| D6 | `docker run -d --name p6-health --health-cmd 'test ! -f /tmp/bad' --health-interval 5s --health-retries 1 alpine sleep 3600`，健康后 `docker exec p6-health touch /tmp/bad` | 变为 unhealthy 后约 60 秒出现「容器健康检查失败」 | 未验证 |
| D7 | `docker exec p6-health rm /tmp/bad` | 恢复 healthy 后告警恢复 | 未验证 |
| D8 | `docker stop p6-health`（健康时停止） | 不出现「容器健康检查失败」（P6-a） | 未验证 |
| D9 | 「容器异常退出」触发期间 `docker rm p6-oom` | 告警保持触发、不再变化（无数据，P6-d）；确认后不再提醒 | 未验证 |
| D10 | 告警页面与通知里三种告警的说明文字（中英文） | 与网页测试中的句子一致 | 未验证 |

清理：`docker rm -f ovp-p6-hub ovp-p6-agent p6-exit1 p6-oom p6-stop p6-kill p6-loop p6-health`、`docker volume rm ovp-p6-data`、`rm -rf "$P6"`（`scripts/embed-web.sh` 生成的 `web/dist/`、`hub/webui/dist/` 已被 `.gitignore` 忽略，不提交）。

## 未验证

| # | 内容 | 原因 / 维护者怎么做 |
|---|---|---|
| U1 | 上表 D1–D10 | **未验证**：本文件写成时还没有在真实 Docker 中运行；做法见上 |
| U2 | 以 systemd 安装、带 `--enable-docker` 的采集端在真实主机上的同样检查 | **未验证**：没有装 Docker 的真实 Linux 主机 |
| U3 | Podman（`OVP_DOCKER_HOST=unix:///run/podman/podman.sock`）的退出码、OOM 与健康检查字段 | **未验证**：Podman 的兼容接口未测过 |
| U4 | 手机 App 在真机上显示三种容器告警 | **未验证**：没有手机，只有 Jest 测试 |
| U5 | 约 180 个以上容器的主机上的序列上限（P6-g） | **未验证**：只有代码阅读 |

## 结论

采集端的三个指标、服务端的第 4 套默认规则和两端的文字由自动化测试覆盖并通过；体积检查对 12 个目标都以 16 MiB 判定并通过。真实 Docker（D1–D10）与真实主机、Podman、手机（U2–U4）未验证。
````

Run: `pnpm --dir site run check`
Expected: 仍然 `check-docs: OK (…)`（`docs/` 不在站点检查范围内，这一步确认没有误改站点页面）。

- [ ] **Step 7: 提交**

```bash
git add docs/verification/p6-containers.md
git commit --only -m "docs: container default rules, the 16 MiB agent limit and the phase-6 container checklist" \
  -m "Co-Authored-By: Claude Opus 5.5 <noreply@anthropic.com>" \
  -- site/guide/alerts.md site/zh/guide/alerts.md site/reference/agent-config.md site/zh/reference/agent-config.md \
     site/guide/router-clients.md site/zh/guide/router-clients.md site/guide/install-freebsd.md site/zh/guide/install-freebsd.md \
     site/scripts/check-docs.mjs CONTRIBUTING.md docs/ROADMAP.md \
     docs/superpowers/specs/2026-12-10-omniviewplus-design.md docs/superpowers/specs/2026-12-10-phase-1-core-spec.md \
     docs/superpowers/specs/2026-12-17-phase-6-alerting-polish-spec.md docs/verification/p6-containers.md
```

---

## 规格澄清

规格写在代码之前；对照代码后，下面几处规格没有写死或与代码有冲突。本计划按右侧的默认做法写成，**执行前须由协调者确认**，确认后由 Task 9 记入规格附录 A。

- **P6-a `container.health` 只对运行中的容器上报。** 规格只说「配置了健康检查且状态为 healthy 或 unhealthy 时报」。但 Docker（moby `container/health.go` 的 `CloseMonitorChannel`）在容器停止时把健康状态置为 `unhealthy`，照原文上报会让每次 `docker stop` 一个有健康检查的容器都在 60 秒后触发「容器健康检查失败」，与用户决定 3（手动停止不告警）的本意相反。所以只对状态为 `running` 的容器上报。
- **P6-b 三个指标都要等容器至少一次 Inspect 成功后才上报。** 规格说 `container.crashed`、`container.restarts_recent`「每个列出的容器都报」。退出码与重启次数只能从 Inspect 得到；Inspect 暂时失败时沿用上一次的结果（与已有的 `container.restarts` 一致），从未 Inspect 成功过的容器不报，而不是报一个猜测的 0。
- **P6-c `container.restarts_recent` 单列为第三类被异常检测拒绝的指标。** 规格说它是「计数（与决定 P5-m 同理）」，但 P5-m 的两类是「状态」与「只增不减/只减不增」，它两者都不是（它是滑动窗口里的次数，几乎总是 0）。所以新增 `anomalyWindowCounts`，错误信息与文档列表单列一行，不混进「只增不减」。
- **P6-d 删除或停止的容器的告警停在「无数据」。** 引擎对没有新数据的序列既不触发也不恢复。告警触发期间 `docker rm` 该容器，或健康检查告警触发期间停止容器（P6-a 使它不再上报），告警会一直保持触发，只能确认。规格没有提这种情况；本计划不改引擎，只在文档写明。若希望自动恢复，需要改引擎的「无数据」规则（影响所有指标），应另起一项。
- **P6-e 「面板与手机端提供名称、单位与告警说明」。** 网页的指标名只为规则对话框的 `RULE_METRICS`（原 12 个）而存在；本计划把三个指标加进去（单位「数值」），于是规则对话框可选、规则列表显示名称，异常检测类型照旧滤掉它们。告警列表对三个指标用专门的句子（只按值决定，规则被改过时退回通用文字）。手机端没有指标名表，只加告警说明。
- **P6-f 验收 1 的「约 70 秒」从服务端收到第一个 `container.crashed = 1` 起算。** 采集器每 10 秒刷新，但样本按上报间隔发送（默认 30 秒）。从容器退出算起，默认配置下最长约 110 秒（10 秒采集 + 30 秒上报 + 60 秒持续 + 10 秒评估）。自动化测试按服务端时间断言 60 秒；真实 Docker 的验证用 `OVP_REPORT_INTERVAL=5s`。
- **P6-g 每台设备 2000 个序列的上限不变。** 一个运行中的容器原有最多 7 个序列，现在最多 10 个（`state`、`restarts`、`restarts_recent`、`crashed`、`cpu`、`mem`、`mem_limit`、`rx_bps`、`tx_bps`、`health`）。采集端最多 200 个容器，200 × 10 = 2000，所以约 180 个以上容器的主机加上主机自身的序列会达到 `hub/store` 的 `maxSeriesPerDevice`，超出的新序列被丢弃并记警告日志。本计划不改上限，只在采集端参考文档写明。

其他说明（不需要决定）：

- 规格 2.1「如果现有代码只对运行中的容器调用 Inspect，要补上」：现有 `gather` 已对每个列出的容器调用 Inspect（Task 0 Step 2 第 4 条），不需要改；200 个上限与超时不变。
- 实测（写作时在副本中，起点加 Task 1–5）：linux/mips、linux/mipsle 11,534,529 字节，linux/amd64 10,530,978 字节，windows/amd64 10,485,760 字节（容器采集器不进 Windows 构建，所以没变）。即使不放宽，本计划的改动也还在旧的三档之内；放宽是用户决定 2，与本计划的代码量无关。
- 规格第 4 节要求「v0.8.0 发布说明写新上限」：`docs/verification/v0.8.0-release-notes.md` 还不存在，本计划不新建，留给发布前的文档工作（计划 3 或发布时）。历史记录 `docs/verification/p3-openwrt-agent.md` 中的旧上限（11,534,336 / 10,485,760）按规格「历史记录保持原样」不改。
- 规格验收 2 说「10 分钟内重启 3 次」：`RestartCount` 只在重启策略重启容器时增加，`docker restart` 不算；真实 Docker 的验证用 `--restart on-failure:3`（验证清单 D5），文档也写明了这一点。
- `.github/workflows/ci.yml` 的体积检查注释写着旧档位，Task 1 一并改掉。

## 本计划实际运行过的部分

写作时把 `phase-6` @ `a8d83c0` 用 `git archive` 导出到仓库之外的临时目录（不碰仓库工作区与索引），按本文 Task 1–9 的代码与文字改过并运行：

- Go：`go build -tags nowebui ./...`；`go test -tags nowebui -short ./hub/... ./agent/... ./proto/... ./internal/...` 全部 `ok`；`GOOS=linux go vet ./agent/...` 与 `-tags ovp_lite`；`gofmt -l` 对改过的文件无输出（本文代码块即 `gofmt` 之后的样子）。`go run ./internal/agentsize` 构建 12 个目标，全部在 16 MiB 内。没有在 Docker 中跑 `-race`。
- 网页：`vitest run src/models src/i18n`（39 个文件 327 项）通过，`typecheck` 通过，`i18n-check` 0 错误；`gen:api`/`check:api` 只改 1 行。
- 手机端：Jest `alertText.test.ts` 与 `src/i18n`（4 个套件 34 项）通过，`typecheck` 通过；`lint` 在副本中因模块解析失败没有跑成（副本的 `node_modules` 是指向仓库的目录联接），执行时在仓库里跑。
- 官网：`check-docs` OK、`pnpm run test` 57 项通过、`pnpm run build` 成功（137 个 HTML）。站点文字在副本中跑检查时还没有加两句「Not verified / 未验证」和采集端参考里的序列上限那一句，执行时以 Task 9 Step 4 的检查为准。
- 没有运行：Docker 中的 `-race`，完整的 `pnpm --dir web run test` 与手机端完整 `pnpm test`，真实 Docker（验证清单 D1–D10）。

## Self-Review

**规格覆盖（第 6 期规格第 2、4 节与验收标准 1–4、6）**

| 规格要求 | 任务 |
|---|---|
| 三个指标在容器采集器中产生，标签为容器名，间隔 10 秒 | Task 4、5 |
| `container.crashed` 的判定（不在 running/restarting/paused；OOM 或退出码不在 {0,137,143}；created 为 0；每个容器都报，以便恢复） | Task 4（`TestContainerCrashedValue`）、Task 5（`TestContainersReportCrashes`）；P6-b |
| `container.health` 只报 healthy/unhealthy，`starting`、`none` 不报 | Task 4、5（`TestContainersReportHealth`）；P6-a |
| `container.restarts_recent`：10 分钟窗口、首次看到为基线、变小重置、采集端重启从 0、容器消失丢弃 | Task 4（`TestRestartHistory`）、Task 5（`TestContainersReportRecentRestarts`；`next` 只收录列出的容器） |
| 停止的容器也读 OOMKilled、ExitCode；200 上限与超时不变 | Task 0 Step 2（已对所有容器 Inspect）、Task 4 |
| 指标名注册表、Prometheus 导出及其同步测试、`ExpectedInterval` | Task 2 |
| 异常检测拒绝三个指标，服务端与网页两份列表 | Task 3；P6-c |
| `seed.rules.v4` 只插入一次、不恢复、跳过已有全局规则、名称按 `install.locale` | Task 6 |
| 三条规则的条件、持续、级别；恢复阈值同触发阈值；重复 1800 秒 | Task 6（`TestSeedRulesV4InsertsOnce`） |
| `seedNames` 与 `seedDefs` 及完整性测试 | Task 6 |
| 网页（四种语言）与手机端的名称、单位与告警说明；`facts` 不加字段 | Task 7、8；P6-e |
| 验收 1–3（假 Docker 接口的自动化测试；真实 Docker 写进验证清单） | Task 5、6（`TestContainerDefaultRulesFireAndRecover`）、Task 9（`p6-containers.md` D1–D10）；P6-f |
| 验收 4（升级后恰好一次、不恢复、名称跟随语言） | Task 6（`TestUpgradedDatabaseGetsV4RulesOnce`、`TestLocalizeSeedsRenamesContainerRules`） |
| C：12 个目标 16 MiB；验收 6 | Task 1 |
| C：总体设计 §4.4、第 1 期验收 4 修订说明；CONTRIBUTING、路线图写新上限；安装页闪存说明按需修改 | Task 9（install-openwrt 不需要改；另改了 router-clients 与 install-freebsd 里旧上限的说法；v0.8.0 发布说明见规格澄清） |
| 文档：告警指南默认规则表、采集端参考（中英文，zh-TW 生成，ja 无此页） | Task 9 |
| 不需要迁移（`0009_v08.sql` 归计划 2） | 全文没有迁移 |

**占位符扫描**：没有 `TBD`、`TODO`、「类似 Task N」。需要执行时才知道的只有验证记录里的运行结果：提交号（给了取得它的命令）、体积表（照抄 Task 5 Step 4 的输出）和「结果」列（按实际运行填写），都写明了来源。

**类型与名字一致性**：`metrics.ContainerCrashed`/`ContainerHealth`/`ContainerRestartsRecent`（Task 2）→ Task 3、5、6；`containerCrashedValue`、`containerHealthValue`、`restartHistory.observe`、`dockertest.Container.ExitCode/OOMKilled`（Task 4）→ Task 5；`anomalyWindowCounts`（Task 3）只在 `hub/alert` 内部；`seedRulesV4`、`SeedRulesV4`、`seededV4`、`seedV4`、`trySeedV4`（Task 6）彼此一致；网页键 `alerts.text.containerCrashed|containerRestarts|containerUnhealthy`（参数 `name`、`n`）与 `metricName.container_*`（Task 7），手机端键 `alerts.textContainerCrashed|textContainerRestarts|textContainerUnhealthy`（参数 `name`、`n`，Task 8）。测试辅助 `countContainerRules`、`containerRuleNames`、`containerFiring`、`v4Metrics` 只在 `seed_v4_test.go` 定义，与包内已有名字不重名（副本中编译确认）。
