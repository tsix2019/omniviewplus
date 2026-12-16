# 第 5 期：异常检测（C 部分）的验证

对应第 5 期规格第 4 节和验收标准 3（「合成的周期性序列不误报；注入阶跃与尖峰能触发与恢复」），以及 p5-02 预检 A6、A11、B4、B6、C6、D10 和决定 P5-e、P5-k、P5-m。

- 日期：2026-12-16
- 验证人：实施代理（p5-02 文档任务）
- 代码：`phase-5` @ `c50933f`（异常检测相关提交 `c66ead3`、`6b6dc7f`、`33005f5`、`2bc4621`、`4783a94`、`dff2ca0`）
- 环境：Windows 11、Go 1.26.12（`-tags nowebui`）；Linux 与 `-race` 在 Docker `golang:1.26` 中由各任务的实施者运行（见各任务报告）。没有路由器、手机或真实的一周数据。

> 「结果」列写「通过」「未验证」或「未执行」加原因。

## 本机已验证

| # | 内容 | 依据 | 结果 |
|---|---|---|---|
| 1 | 基线取值：过去 4 周同一星期几、同一 UTC 小时及前后各 1 小时，共最多 12 个；少于 6 个不判定；σ = max(样本标准差, 5%·\|μ\|, 百分比指标 2) | `hub/baseline`：`TestSlotTimes`、`TestComputeWorkedExample`、`TestComputeFloors`、`TestComputeNeedsSixSamples` | 通过 |
| 2 | 基线每小时只算一次、缓存在内存，出错不缓存，时钟回拨后重建 | `TestCacheComputesOncePerHour`、`TestCacheDoesNotCacheErrors`、`TestCacheOlderHourDoesNotResetTheCache`、`TestCacheConcurrentUse`（Docker 中 `-race`） | 通过 |
| 3 | 合成的周期性一周（工作日与周末振幅不同、加不抵消的噪声）不误报 | `TestSyntheticWeekStaysInsideTheBand`（最大偏离 1.48σ，远小于灵敏度 3）、`TestAnomalyNoFalsePositivesOverAWeek` | 通过 |
| 4 | 阶跃 ±40：第 2/3 分钟进入待定，第 17/18 分钟触发，第 44 分钟恢复（回到灵敏度 − 1 以内）；双向规则两边都能触发与恢复 | `TestAnomalyStepFiresAndRecovers`、`TestAnomalyBothDirectionsStepFiresAndRecovers`、`TestSyntheticStepLeavesAndReentersTheBand`（精确到分钟，σ 放大或缩小都会失败） | 通过 |
| 5 | P5-k 按单位的噪声下限（百分比 2、字节 64 MiB、字节每秒 128 KiB/s、负载 0.5、个数 1、毫秒 5、秒 60、摄氏度 2、瓦 5、转速 100、天 1、其他 1）；从不除以 σ = 0 | `TestAnomalyNoiseFloors`、`TestAnomalyNoiseFloorAtZero` | 通过 |
| 6 | P5-m：拒绝 5 个状态指标和 10 个单向指标（`400 bad_request`，错误信息写明原因），其余目录指标与目录外指标都接受；灵敏度 1–10，持续时间 ≥ 60 秒 | `TestNormalizeAnomaly`、`TestNormalizeAnomalyRefusesStatesAndCounters`、`TestAnomalyRuleAPIValidation` | 通过 |
| 7 | 规则接口、角色、OpenAPI 契约（`Alert.kind` 含 `anomaly`，`AlertFacts` 含新字段） | `TestAnomalyRuleAPI`、`TestAnomalyRuleAPIRoles`、`TestAnomalyAlertMatchesTheContract` | 通过 |
| 8 | 删除后 id 复用：同 id 的新规则不接管旧状态（A6） | `TestAnomalyReusedRuleIDDoesNotInheritState` | 通过 |
| 9 | 引擎锁外读取 SQLite（C6）；读取错误的日志每分钟至多一条 | `TestAnomalyReadsOutsideTheEngineLock`、`TestAnomalyReadErrorsAreThrottled` | 通过 |
| 10 | 同一指标上的 `metric` 与 `anomaly` 规则并存 | `TestAnomalyCoexistsWithMetricRule` | 通过 |
| 11 | 网页规则对话框：类型「异常检测」、灵敏度/持续时间/方向字段、拒绝的指标、编辑接口创建的规则不丢字段；告警文字中英文 | `web/src/models/anomalyRule.test.ts`、`rules.test.ts`、`alertText.test.ts`、`components/settings/RuleDialog.test.ts`（Vitest） | 通过（2026-12-16 重跑：4 个文件 40 项） |
| 12 | 手机 App：`ALERT_KINDS` 含 `anomaly`，事实字段解析，中英文告警文字，缺字段时退回服务端文字（P5-e） | `mobile/src/data/alertText.test.ts`、`live.test.ts`（Jest） | 通过（2026-12-16 重跑：5 个测试套件 99 项） |
| 13 | Go 包整体 | `go test -tags nowebui ./hub/alert/ ./hub/baseline/ ./hub/report/ ./hub/notify/ ./hub/store/ ./hub/maintenance/` | 通过（2026-12-16 在本机 Windows 重跑，`-count=1`，六个包全部 `ok`；未在本次重跑 `-race`） |

## 未验证

| # | 内容 | 原因 / 维护者怎么做 |
|---|---|---|
| U1 | 真实设备上一周以上的真实数据（例如一台服务器的 `cpu.usage`）：两周后开始判定、日常波动不误报、真实的负载突增能触发 | **未验证**：本机没有积累数周数据的服务端。做法：在有 ≥ 2 周历史的服务端上建一条 `cpu.usage` 的 `anomaly` 规则（灵敏度 3，持续 15 分钟），观察一周；再用 `stress` 之类的工具制造 30 分钟的高负载，确认触发并在负载结束后恢复 |
| U2 | 小内存路由器上的字节类指标（例如 128 MiB 内存的 OpenWrt 上的 `mem.used`）永远不触发、`mem.usage` 能正常判定 | **未验证**：没有路由器。行为由噪声下限决定（192 MiB 的最小变化），文档已建议改用百分比指标 |
| U3 | 网页规则对话框在浏览器里的布局（说明文字、三个字段，持续时间字段隐藏后网格的空位） | **未验证**：只有 Vitest 组件测试，没有在浏览器里打开 |
| U4 | 手机 App 在真机上显示异常告警；旧版 App（v0.6）收到 `anomaly` 告警时把它从列表中略过（D10） | **未验证**：没有手机；只有 Jest 测试和代码阅读 |
| U5 | 实行夏令时的时区里，时钟拨动后的第一周基线（UTC 小时与本地小时错开一小时）是否误报 | **未验证**：只有前后各一小时取值的设计依据，没有真实数据 |

## 结论

服务端与两端界面的逻辑由自动化测试覆盖并通过；涉及真实数据、硬件、浏览器和手机的项目（U1–U5）未验证。官网 `guide/alerts.md` 的「异常检测规则」一节按上述实现编写。
