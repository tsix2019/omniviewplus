# 第 5 期：定期报告（D 部分）的验证

对应第 5 期规格第 5 节和验收标准中的定期报告部分，以及 p5-02 预检 B4、B5、C1、C2、C4、C5、B7、D4–D7 和决定 P5-f、P5-g、P5-h、P5-l。

- 日期：2026-12-16
- 验证人：实施代理（p5-02 文档任务）
- 代码：`phase-5` @ `c50933f`（报告相关提交 `4b05cc3`、`96f548c`、`1207522`、`a47b6bc`、`6072c23`、`bc60a3e`、`79ea6c5`、`23770f8`、`21559ef`、`c50933f`）
- 环境：Windows 11、Go 1.26.12 windows/amd64（`-tags nowebui`）、Docker 29.7.2。网页报告页面（Task 14，`f0dd808`）只有 Vitest 测试，没有在浏览器中检查（见 U5）。

> 「结果」列写「通过」「未验证」或「未执行」加原因。不要把令牌、密码或真实邮箱地址写进本文件。

## 一、自动化测试（本机）

| # | 内容 | 依据 | 结果 |
|---|---|---|---|
| 1 | 发送计划：周报 1–7、月报 1–28、分钟 0–1439；时区按 `tzname`；夏令时缺口顺延缺口长度、重叠取较早；周期为上一个完整的自然周（周一到周一）或自然月 | `hub/report`：`TestLastDue`、`TestLocalInstant`、`TestPeriodBefore`、`TestPeriodBeforeMore`、`TestLastDueSweep`（纽约、柏林、豪勋爵岛、哈瓦那、加尔各答、UTC） | 通过 |
| 2 | 内容与统计；可用率向下取整到两位（C1，96.42 而不是 96.43）；从未连接的设备不列出 | `TestBuildHandWorkedExample`、`TestBuildFollowsThePanel` | 通过 |
| 3 | **报告数字与面板一致**：用面板接口（`/overview`、`/devices/{id}`、`/alerts`、`/devices/{id}/metrics`、`/attention`、`/devices/{id}/traffic`）独立重算全局、分组、设备三种范围 | `TestReportNumbersMatchTheAPI`（对 `build.go` 的 7 种改动都会让它失败） | 通过 |
| 4 | 渲染：内联样式、无图片/脚本/样式表/外部资源；面板链接只接受 http(s)；名称去掉控制字符与双向控制字符；中英文金样 | `TestRenderGolden`、`TestRenderEmailRules`、`TestRenderEscapesEveryValue`、`TestRenderTimeZone` | 通过 |
| 5 | 邮件 `multipart/alternative`（先 text/plain 后 text/html，quoted-printable，行长 ≤ 998，边界不出现在内容中），头部防注入不变 | `hub/notify`：`TestBuildEmailMultipartAlternative`、`TestBuildEmailBoundaryNeverInContent`、`TestEmailSendsReportAsMultipart`（进程内假 SMTP） | 通过 |
| 6 | 报告不受渠道最低级别限制；不回退到其他渠道（C5）；超过每分钟 20 条时等待下一分钟而不是并进摘要，每渠道最多 50 份；`app` 渠道不接收（P5-f） | `TestReportBypassesMinSeverity`、`TestReportHasNoFallback`、`TestRateLimitHoldsReports`、`TestRateLimitHeldReportsSpanWindowsAndAreBounded`、`TestReportSkipsAppChannel`、`TestAppChannelSendSkipsReports` | 通过 |
| 7 | 各聊天渠道收到标题 + 五行摘要 + 时间 + 链接；Webhook `"event":"report"`；ntfy 标签 `bar_chart`；厂商标题不带 `[REPORT]` | `TestChatChannelsSendReportsAsText`（全部注册的渠道类型）、`TestNtfyReportTag`、`TestVendorTitleForReports`（`httptest`，不连外网） | 通过 |
| 8 | P5-h：期末 2 小时后且小时汇总越过期末 + 2 小时才生成；推迟仍受 6 小时补发窗口约束；立即发送在此期间回 `409 rolling_up` | `TestTickWaitsForTheRollup`、`TestTickPostponedPastCatchUpIsSkipped`、`TestTickCatchUpAndSkip`、`TestSendNowWaitsForTheRollup`、`TestHourlyRollupMark`、`TestFirstRollup` | 通过 |
| 9 | 至多一次：先记 `last_sent_at` 再交给渠道；生成期间被修改/删除/id 复用时不发送；增删改等待正在进行的生成 | `TestTickRecordsBeforeDelivering`、`TestTickReportChangedWhileGenerating`、`TestReportMutationsWaitForAGeneration` | 通过 |
| 10 | 立即发送：每份报告每分钟一次（`429 rate_limited`）、停用的报告 `409 report_disabled`、不改变定时计划；接口校验、角色、审计 | `TestSendNowRateLimited`、`TestSendNowRefusesDisabled`、`TestSendNowKeepsSchedule`、`TestReportRoutesCRUD`、`TestReportRoutesValidation`、`TestReportRoutesSendNowRefusals`、`TestReportRoutesSendNowAndHistory`、`TestReportRoutesRoles`、`TestReportNameKeepsTheSubjectShort` | 通过 |
| 11 | 删除渠道：报告的最后一个渠道被删时报告停用、列表留空（P5-l）；删除设备时删除设备范围的报告及历史；历史保留 12 份 | `hub/store`：`TestDeleteChannelStripsReportReferences`、`TestDeleteChannelKeepsReportsWithChannelsLeftEnabled`、`TestDeleteDeviceDeletesItsReports`、`TestReportDocsKeepTwelveNewest` | 通过 |
| 12 | 2026-12-16 重跑 | `go test -tags nowebui -count=1 ./hub/alert/ ./hub/baseline/ ./hub/report/ ./hub/notify/ ./hub/store/ ./hub/maintenance/` | 通过：六个包全部 `ok`（本次未跑 `-race`；各任务实施者已在 Docker `golang:1.26` 中跑过） |

## 二、本机 mailpit 收信检查（决定 P5-g）

- mailpit：`axllent/mailpit@sha256:1f1a10999bb1ff72519f4d2693b1e08d878dd90f3beeb6abb5ecf1889f960721`（2026-12-16 拉取的 `latest`，`/api/v1/info` 报告版本 v1.35.1）。只在 `127.0.0.1` 上发布 SMTP（41025 → 1025）和网页/API（48025 → 8025）：

  ```sh
  docker run -d --rm --name ovp-p5-mailpit -p 127.0.0.1:41025:1025 -p 127.0.0.1:48025:8025 \
    axllent/mailpit@sha256:1f1a10999bb1ff72519f4d2693b1e08d878dd90f3beeb6abb5ecf1889f960721
  ```

  注意：mailpit 自己会检查新版本（`/api/v1/info` 里有 `LatestVersion`），这是 mailpit 的外连，不是服务端的。
- 服务端：`go build -tags nowebui ./hub/cmd/ovp-hub`（版本 `dev`），放在仓库外的临时目录，`--listen 127.0.0.1:47431 --data-dir <临时目录> --public-url http://127.0.0.1:47431 --update-check=false`。管理员经一次性初始化码创建（A18）。用同一分支构建的 `ovp-agent run` 接入一台临时设备 `scratch-win`（本机）。
- 邮件渠道：`host` `127.0.0.1`、`port` 41025、`tls` `none`、不带用户名和密码，`from` / `to` 为 `example.com` 地址，最低级别 `warning`。只发往本机的 mailpit，没有连接任何真实邮件服务器。
- 报告：周报「Weekly ops」（`en`）和「每周运维」（`zh-CN`），`Asia/Shanghai`，全局范围，渠道为上述邮件渠道。

| # | 步骤 | 期望 | 结果 |
|---|---|---|---|
| M1 | `POST /api/v1/reports/1/send-now` | `200`，返回报告文档 | 通过：`period_start` 1796572800000、`period_end` 1797177600000（2026-12-07 00:00 至 2026-12-14 00:00 CST）。全新的服务端启动后维护任务已把小时汇总推进到当前，所以没有出现 `rolling_up` |
| M2 | 一分钟内再次立即发送 | `429 rate_limited` | 通过：`the report was sent on request less than a minute ago` |
| M3 | `GET /api/v1/reports/1/history` | 1 份 | 通过 |
| M4 | mailpit 收到的英文报告 | 一封邮件，`multipart/alternative`，先 `text/plain` 后 `text/html`，都是 `charset=utf-8` | 通过：顶层 `Content-Type: multipart/alternative; boundary=…`，无顶层 `Content-Transfer-Encoding`；两部分都是 `quoted-printable`、`charset=utf-8`；`MIME-Version: 1.0` |
| M5 | 主题 | 报告标题，非 ASCII 字符按 RFC 2047 编码 | 通过：`Subject: =?utf-8?q?Weekly_report:_Weekly_ops_(2026-12-07_=E2=80=93_2026-12-13)?=`，解码为 `Weekly report: Weekly ops (2026-12-07 – 2026-12-13)`。中文报告为两个 encoded-word，解码为 `周报：每周运维（2026-12-07 – 2026-12-13）` |
| M6 | 纯文本部分 | 标题 + 五行摘要 + 时间 + 面板链接 | 通过：8 行，链接 `http://127.0.0.1:47431/settings/reports/1/history?period=1796572800000`。中文报告的摘要是中文，但第 7 行仍是英文的 `Time: 2026-12-16 11:05:58 UTC`（服务端通用消息格式，告警消息也是如此） |
| M7 | HTML 部分无外部资源 | 没有 `<img`、`<script`、`<style`、`<link`、`<iframe`、`src=`、`url(`、`background=`、`@import`；唯一的 URL 是面板链接 | 通过：上述标记计数全部为 0；唯一的 `href` 和唯一的 http(s) URL 是面板链接；`<html lang="en">` / `<html lang="zh-CN">` |
| M8 | 行长 | 原始邮件每行 ≤ 998 | 通过：最长 106 字符（英文）和 146 字符（中文主题行）；正文 quoted-printable 行 ≤ 76 |
| M9 | 渠道最低级别为 `warning` 时报告（`info`）仍送达 | 收到 | 通过 |
| M10 | 对照：同一渠道的告警邮件 | 仍为单部分纯文本 | 通过：本机 `C:` 盘使用率超过 90%，默认规则触发了一封 `[WARNING] Disk almost full` 邮件，`Content-Type: text/plain; charset=utf-8` |
| M11 | 删除唯一的渠道（P5-l） | 两份报告都停用、`channel_ids` 为 `[]` | 通过：`enabled=false`、`channel_ids=[]`；之后（等满一分钟）`send-now` 为 `409 report_disabled`，mailpit 没有再收到报告 |
| M12 | 审计 | 有 `report.create`、`report.update`、`report.send_now` | 通过：`report.create` ×2、`report.update` ×3、`report.send_now` ×2（被拒绝的请求没有记录） |
| M13 | `rolling_up` 门槛 | 期末 2 小时内立即发送回 `409 rolling_up` | 未执行：当天最近一个完整周（2026-12-14 00:00 CST 结束）已过去两天多，无法在本机现场触发；由 `TestSendNowWaitsForTheRollup`、`TestReportRoutesSendNowRefusals` 覆盖 |
| M14 | mailpit 的 HTML 兼容性检查（`/api/v1/message/{id}/html-check`，基于 caniemail 的静态数据，不是真实客户端） | 仅供参考 | 记录：支持 79.5%、部分支持 19.7%、不支持 0.7%。主要提示：`<body>` 上的样式（背景色）在部分客户端会被丢弃；`margin`、`text-align` 部分支持；`border-radius`、`max-width` 少数客户端不支持 |

说明：
- 临时设备在报告周期结束后才创建，所以这两份报告的可用率、资源等部分为空（「本周期内没有设备」）。内容丰富时的版式由金样测试（`hub/report/testdata/*.golden.html`）覆盖，金样的中文版本在 Task 10 时用 Edge 打开看过。
- 服务端发送的邮件没有 `Message-ID` 头（mailpit 自己补了一个 `…@mailpit`）。这是邮件渠道原有的行为，告警邮件也一样；真实的邮件服务器通常会补上，但有些反垃圾规则会因此扣分。是否加上留给后续决定，见文档任务报告。
- 检查结束后已停止 mailpit 容器（`--rm`，已删除）、服务端和采集端进程（按 PID），并删除临时目录（数据库、主密钥、初始化码、令牌、密码、收到的邮件）。`axllent/mailpit` 镜像保留在本机 Docker 中。

## 三、未验证（需要维护者用自己的账号或设备做）

| # | 内容 | 做法 |
|---|---|---|
| U1 | HTML 邮件在真实邮件客户端中的显示：Gmail（网页与手机）、Outlook（Windows 桌面版、网页版）、Apple Mail（macOS、iOS）、QQ 邮箱、163 邮箱（D5） | **未验证**。在有一周以上数据的服务端上建一份周报，渠道为发往自己邮箱的邮件渠道，点「立即发送」；在各客户端中查看：表格是否完整、640px 宽度在手机上是否可读、颜色（可用率低于 100% 的红色加粗）是否保留、链接能否打开面板 |
| U2 | 暗色模式下的可读性（Gmail、Outlook、Apple Mail 会改写颜色） | **未验证**。同 U1，切换到暗色模式查看文字与背景的对比度 |
| U3 | 经真实 SMTP 服务商（QQ、163、Gmail、企业邮箱）投递多部分邮件：STARTTLS / TLS、8bit 头部、Q 编码主题、没有 `Message-ID` 时是否进垃圾箱（D6） | **未验证**。用自己的 SMTP 账号建邮件渠道，先「测试发送」，再立即发送报告，检查是否进入收件箱、主题是否乱码 |
| U4 | 聊天渠道的显示与长度上限：飞书、钉钉、企业微信、Telegram、Discord、Slack、Bark、ntfy、Gotify、Server酱、PushPlus（D7） | **未验证**。为每个机器人建渠道并立即发送；检查标题、五行摘要、时间和链接都显示完整，厂商渠道多出的 `Severity: info` 行是否可以接受 |
| U5 | 网页报告页面（**设置 → 定期报告**、编辑对话框、立即发送、历史页、`?period=` 链接）在浏览器中的显示与操作 | **未验证**。在浏览器中逐项操作；特别检查 P5-l 停用的报告（渠道为空）重新启用时的提示 |
| U6 | 基于一周真实 CPU、内存、磁盘数据的报告：数字与设备页图表一致、变化值合理、磁盘预测与「需要关注」一致 | **未验证**。在有两周以上数据的服务端上立即发送，与设备页同一时间范围的图表和「需要关注」页对照 |
| U7 | 计划发送的真实时序：周一 09:00（`Asia/Shanghai`）按时发出；服务端在发送时间前停机、5 小时后启动时补发一次；超过 6 小时不补发 | **未验证**（只有假时钟的 Go 测试）。在测试服务端上按真实时间观察一次 |
| U8 | 手机 App 不收到报告推送（P5-f），旧版 App 不受影响 | **未验证**：没有手机，也没有推送中继。由 `TestReportSkipsAppChannel`、`TestAppChannelSendSkipsReports` 覆盖服务端一侧 |

## 结论

服务端一侧（计划、内容、与面板一致、渲染、投递规则、接口、P5-f/h/l）由自动化测试覆盖并通过；报告邮件的 MIME 结构、字符集、主题编码和「无外部资源」已在本机 mailpit 上实际收信确认。真实邮件客户端、真实邮件服务商、聊天应用、浏览器中的报告页面、真实数据和真实时序（U1–U8）未验证。官网 `guide/reports.md` 的验证状态因此写「未验证」；维护者完成 U1–U4 后可以改写。
