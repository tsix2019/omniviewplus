# 第 4 期计划 1：服务端手机接口、app 渠道、网页「手机设备」、推送中继 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 `ovp-hub` 能配对和登录手机 App（手机令牌、小组件令牌、推送注册、摘要接口），新增 `app` 通知渠道把告警经推送中继发到手机，交付独立的推送中继程序 `ovp-relay`，并在网页面板的账号页加入「手机设备」管理与配对二维码。

**Architecture:** 手机相关路由集中在新包 `hub/mobile`，通过 `api.Server.Handle` / `HandlePublic` 注册，数据访问全部经 `hub/store` 的新方法（迁移 5 的 `mobile_devices` 表）。`ovp_mob_` 令牌在 `hub/auth` 里并入既有的 Bearer 认证，得到与所属用户相同的角色；`ovp_wgt_` 令牌**不**进入通用认证链，只有摘要接口自己认它，因此它在其他任何路由上都是无效凭据。`app` 渠道是 `hub/notify` 里一个带存储依赖的渠道实现，按每台手机的隐私设置构造最小载荷后 `POST <relay>/v1/push`。中继是同一 Go 模块下 `/relay` 目录里的无状态程序，只依赖标准库，APNs 与 FCM 两个发送器藏在 `Sender` 接口后面，测试用 `httptest` 假服务器。

**Tech Stack:** Go 1.26 标准库（`net/http`、`crypto/ecdsa`、`crypto/rsa`、`crypto/x509`、`log/slog`）；`modernc.org/sqlite`（经 `hub/store`）；`github.com/getkin/kin-openapi`（仅测试）；Vue 3 + TypeScript + Vitest；配对二维码复用第 1 期网页计划的 `web/src/components/QrCode.vue`（基于 `uqr@0.1.3`，MIT、零运行时依赖，第 1 期已加入依赖；本计划只核对，缺失时才补）。**Go 侧不新增依赖。**

**规格来源：** `docs/superpowers/specs/2026-12-10-phase-4-mobile-spec.md` 第 4、5、10、12、13、14 节；`docs/superpowers/specs/2026-12-10-phase-1-core-spec.md` 第 8.3、8.7、9.3、10、11、19–19.3 节。

**不在本计划：** `/mobile` 下的全部 App 代码（计划 2–4）；官网「手机 App」栏文档与 `PRIVACY.md`（计划 4）；实时活动的推送（见文末「规格澄清」第 14 条）。

## Global Constraints

- Go 模块 `github.com/tsix2019/omniviewplus`，仓库根目录单一模块；`go.mod` 为 `go 1.26`；`CGO_ENABLED=0`。
- Go 依赖白名单以第 1 期规格第 2 节为准，本计划**不新增 Go 依赖**。APNs 的 HTTP/2 用标准库 `net/http`（对 `https://` 自动协商 HTTP/2），JWT 用 `crypto/ecdsa`、`crypto/rsa` 自行签名，FCM 不引入 Google SDK。`github.com/getkin/kin-openapi` 只能出现在 `_test.go` 和 `hub/hubtest` 中。
- 前端依赖白名单以第 1 期规格第 2 节为准；其中的 `uqr`（TOTP 绑定与手机配对共用）已由第 1 期网页计划（`2026-12-10-p1-06-web.md` Task 1）加入 `web/package.json`，本计划不新增前端依赖（任务 15 只核对，缺失时才补）。不用 UI 组件库。
- 依赖方向：`hub/store` 不依赖其他 hub 包；`hub/notify` 依赖 `hub/store`、`hub/secret`；`hub/mobile` 依赖 `hub/api`、`hub/auth`、`hub/store`、`hub/ingest`、`proto/*`、`internal/*`；`hub/api` 不得依赖 `hub/mobile` 或 `hub/notify`。`relay/*` 只依赖标准库、`internal/clock`、`proto/meta`，**不得**导入任何 `hub/*` 或 `agent/*` 包。
- 所有写操作经 `store.Store.Write`（单一写协程）；读操作经 `store.Store.Reader()`。不要在 `Write` 的回调里再调 `Reader()` 或 `Write`。
- 时间一律为 Unix 毫秒整数（数据库与 JSON 都是）。JSON 字段名用 snake_case。
- 所有依赖时间的逻辑通过 `internal/clock.Clock` 注入；测试用 `clock.NewFake` 与 `Advance`，**不使用固定 `sleep`**。
- 错误响应格式 `{"error": {"code": "...", "message": "..."}}`；参数校验失败统一 400 `bad_request`。
- 令牌：`ovp_mob_<43 字符>` 与 `ovp_wgt_<43 字符>`，由 `ingest.NewToken` 生成，**库里只存 `ingest.HashToken` 的结果**，明文只在签发响应里出现一次。两种令牌没有到期时间，随设备行被删除（网页吊销、App 退出登录、用户被删除）或用户被禁用而立即失效。
- 配对码：8 位，5 分钟有效，只存内存，一次性。
- 默认推送中继地址 `meta.PushRelayURL` 的**默认值为空**；为空且渠道未填 `relay` 时，`app` 渠道校验失败。
- 中继：每请求最多 100 条消息，请求体上限 256KiB；不落盘；日志只含时间、提供方、结果、令牌哈希前 8 位，**任何情况下不得记录标题、正文、`data`**；限流为每个推送令牌每分钟 30 条、每个来源 IP 每分钟 600 条。
- 中继环境变量：`RELAY_LISTEN`（默认 `:8080`）、`APNS_KEY_FILE`、`APNS_KEY_ID`、`APNS_TEAM_ID`、`APNS_TOPIC`、`FCM_SERVICE_ACCOUNT_FILE`，另加可选的 `RELAY_TRUSTED_PROXIES`（「规格澄清」第 15 条）。App 包名（APNs topic 默认值）`com.tsix2019.omniviewplus`。
- 审计：成功的状态变更请求都留审计记录；`detail` 里不得出现令牌、配对码、推送令牌、密码。
- 代码标识符、注释、提交信息、日志用英文；提交信息遵循约定式提交；界面文案走语言包，`zh-CN.json` 与 `en.json` 的键必须完全一致。
- 每个新 REST 路由至少一个契约测试（响应符合 `proto/openapi.yaml`）和一个角色/凭据限制测试。路由测试用共享的 `hub/hubtest`，不另建同类装配包，不往 `hub/hubtest` 里加符号。
- Go 测试命令统一带 `-tags nowebui`（`relay/...` 不需要但带上无害）。

## 第三方接口依据

2026-12-10 查阅的官方文档。实现者如发现与下述不符，以官方文档为准并更新本节。

| 对象 | 文档 | 采用的要点 |
|---|---|---|
| APNs 请求 | <https://developer.apple.com/documentation/usernotifications/sending-notification-requests-to-apns> | 必须 HTTP/2 + TLS 1.2 及以上；生产 `https://api.push.apple.com:443`，开发 `https://api.sandbox.push.apple.com:443`；`POST /3/device/<十六进制设备令牌>`；请求头 `authorization: bearer <provider_token>`、`apns-topic`（包名，必填）、`apns-push-type`（`alert`）、`apns-priority`（`10` 立即）、`apns-expiration`（Unix 秒；`0` 表示只投递一次不存储）、`apns-collapse-id`（不超过 64 字节）；载荷是不压缩的 JSON，最大 4096 字节。 |
| APNs 令牌认证 | <https://developer.apple.com/documentation/usernotifications/establishing-a-token-based-connection-to-apns> | JWT 头 `{"alg":"ES256","kid":"<10 位 Key ID>"}`，声明 `{"iss":"<10 位 Team ID>","iat":<Unix 秒>}`；只支持 ES256；令牌刷新「不多于每 20 分钟一次、不少于每 60 分钟一次」；`iat` 超过一小时返回 `ExpiredProviderToken`（403）。 |
| APNs 响应 | <https://developer.apple.com/documentation/usernotifications/handling-notification-responses-from-apns> | 成功 200；错误体 `{"reason":"…"}`，410 时另有 `timestamp`；本计划用到的原因：`BadDeviceToken`（400）、`DeviceTokenNotForTopic`（400）、`Unregistered`（410）、`ExpiredToken`（410）、`ExpiredProviderToken`（403）、`TooManyRequests`（429）、`TooManyProviderTokenUpdates`（429）。文档明确不要重试 `BadDeviceToken`、`DeviceTokenNotForTopic`、`Unregistered`、`ExpiredToken`。 |
| APNs 载荷 | <https://developer.apple.com/documentation/usernotifications/generating-a-remote-notification> | `aps.alert` 为 `{title, body}`；`aps.sound`；`aps.thread-id`；`aps.category`；`aps.interruption-level` 取 `passive`、`active`、`time-sensitive`、`critical`；自定义键与 `aps` 平级，放在 `aps` 里面的自定义键会被忽略。 |
| FCM 发送 | <https://firebase.google.com/docs/reference/fcm/rest/v1/projects.messages/send>、<https://firebase.google.com/docs/cloud-messaging/send/v1-api> | `POST https://fcm.googleapis.com/v1/projects/<project_id>/messages:send`；请求头 `Authorization: Bearer <access_token>`、`Content-Type: application/json`；请求体 `{"message": {...}}`；成功返回 `{"name":"projects/<id>/messages/<mid>"}`；OAuth 范围 `https://www.googleapis.com/auth/firebase.messaging`。 |
| FCM 消息结构 | <https://firebase.google.com/docs/reference/fcm/rest/v1/projects.messages> | `message.token`、`message.notification.{title,body}`、`message.data`（字符串到字符串；保留键 `from`、`message_type` 以及 `google.`、`gcm.` 开头的键不可用）、`message.android.{collapse_key, priority(NORMAL\|HIGH), ttl("3600s" 形式), notification.{channel_id, tag}}`。**注意**：该页把 `token` 标为「Deprecated: Use `fid` instead」，过渡期两者都接受；本计划仍用 `token`（原生 SDK 给出的注册令牌），任务 0 复核时若 `token` 已被移除，按该页改用 `fid` 并把结论写回本节。同一设备同时最多 4 个不同的 `collapse_key`。 |
| FCM 错误 | <https://firebase.google.com/docs/reference/fcm/rest/v1/ErrorCode>、<https://firebase.google.com/docs/cloud-messaging/error-codes> | 错误体 `{"error":{"code":404,"message":"…","status":"NOT_FOUND","details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"UNREGISTERED"}]}}`；`UNREGISTERED`（404，令牌作废，应删除）、`INVALID_ARGUMENT`（400，含令牌格式错误，**不要**据此删令牌）、`SENDER_ID_MISMATCH`（403）、`QUOTA_EXCEEDED`（429）、`UNAVAILABLE`（503）、`INTERNAL`（500）、`THIRD_PARTY_AUTH_ERROR`（401）。 |
| Google 服务账号换令牌 | <https://developers.google.com/identity/protocols/oauth2/service-account>（HTTP/REST 一节） | JWT 头 `{"alg":"RS256","typ":"JWT","kid":"<private_key_id>"}`；声明 `iss`（服务账号邮箱）、`scope`、`aud`（固定 `https://oauth2.googleapis.com/token`）、`iat`、`exp`（最多 `iat` 后 1 小时）；RSASSA-PKCS1-v1_5 + SHA-256 签名；`POST https://oauth2.googleapis.com/token`，`Content-Type: application/x-www-form-urlencoded`，`grant_type=urn:ietf:params:oauth:grant-type:jwt-bearer`、`assertion=<JWT>`；响应 `access_token`、`expires_in`、`token_type`。 |
| 服务账号密钥文件 | <https://docs.cloud.google.com/iam/docs/keys-create-delete> | JSON 字段 `type`、`project_id`、`private_key_id`、`private_key`（PEM）、`client_email`、`client_id`、`auth_uri`、`token_uri` 等；本计划读取 `project_id`、`private_key_id`、`private_key`、`client_email`。 |
| GoReleaser 模板 | <https://goreleaser.com/customization/templates/> | 模板函数 `envOrDefault "NAME" "value"`：环境变量存在取其值，否则取默认值。 |
| `uqr` | <https://registry.npmjs.org/uqr/latest>、<https://github.com/unjs/uqr> | 0.1.3，MIT，无运行时依赖；`encode(text, options)` 返回 `{ data: boolean[][], version, size }`，选项含 `ecc`、`border`。第 1 期网页计划已固定此版本并用它实现 `QrCode.vue`，本计划直接复用该组件。 |

Expo 推送令牌格式不涉及：规格第 2 节规定 App 取**原生** APNs/FCM 令牌，不使用 Expo 推送服务，服务端与中继都只处理原生令牌。

## 文件结构

| 文件 | 动作 | 职责 | 任务 |
|---|---|---|---|
| `hub/store/migrations/0005_v05.sql` | 新建 | 迁移 5：`mobile_devices` 表 | 1 |
| `hub/store/mobile.go` / `mobile_test.go` | 新建 | `mobile_devices` 读写、推送目标查询、摘要用的告警与探测统计、服务端实例 ID | 1 |
| `hub/auth/mobile.go` / `mobile_test.go` | 新建 | 签发手机设备的两个令牌；`ovp_mob_`、`ovp_wgt_` 的认证；读取 Bearer | 2 |
| `hub/auth/service.go` | 修改 | `AuthenticateToken` 开头按前缀分流到手机令牌认证（整函数替换） | 2 |
| `hub/api/authsvc.go` / `authsvc_test.go` | 新建 | `(*Server).Auth()`（共用同一个认证服务与登录限流）、`(*Server).FireSecurity`、`api.WriteError` | 2 |
| `proto/openapi.yaml` | 修改（追加） | 8 条新路由、15 个新结构、`mobile` 标签、`app` 渠道类型 | 3 |
| `hub/mobile/pairing.go` / `pairing_test.go` | 新建 | 内存配对码表、按 IP 的滑动窗口限流 | 4 |
| `hub/mobile/mobile.go` | 新建 | `Service`、`Options`、`New`、`RegisterRoutes`、公开路由的错误输出、公共小工具 | 5 |
| `hub/mobile/routes_pair.go` / `routes_pair_test.go` | 新建 | 发起配对、完成配对、手机登录 | 5 |
| `hub/mobile/env_test.go` | 新建 | 本包测试共用的装配（在 `hubtest.Env` 上注册路由、Cookie 登录、带任意 Bearer 的请求与 OpenAPI 校验） | 5 |
| `hub/mobile/routes_devices.go` / `routes_devices_test.go` | 新建 | 推送注册、设备列表与吊销、退出登录 | 6 |
| `hub/mobile/summary.go` / `summary_test.go` | 新建 | `GET /api/v1/mobile/summary`、10 秒缓存、4KiB 上限、两种令牌的边界 | 7 |
| `hub/mobile/contract_test.go` | 新建 | 本包全部路由与 OpenAPI 的对照、匿名与角色扫表 | 7 |
| `proto/meta/meta.go` | 修改 | `var PushRelayURL = ""` | 8 |
| `hub/notify/notify.go` | 修改 | `Message` 增加 `AlertID` 字段（整类型替换） | 8 |
| `hub/alert/state.go`、`hub/alert/escalate.go` 及其测试 | 修改 | 构造消息时填入 `AlertID` | 8 |
| `hub/notify/app.go` / `app_test.go` | 新建 | `app` 渠道：选手机、隐私最小化、调中继、清理失效令牌 | 8 |
| `hub/cmd/ovp-hub/`（含 `// wire:alert` 的文件） | 修改 | 注册 `app` 渠道、装配 `hub/mobile` | 9 |
| `hub/notify/apptest/channel_routes_test.go` | 新建 | 只有测试的独立包：经渠道路由创建、测试发送 `app` 渠道 | 9 |
| `scripts/build.sh`、`.goreleaser.yaml`、`.github/workflows/release.yml` | 修改 | 注入 `meta.PushRelayURL` | 9 |
| `relay/message.go` / `message_test.go` | 新建 | 线上结构、常量、逐条校验 | 10 |
| `relay/limiter.go` / `limiter_test.go` | 新建 | 内存令牌桶 | 10 |
| `relay/server.go` / `server_test.go` | 新建 | `Sender` 接口、`POST /v1/push`、`GET /healthz`、来源 IP、脱敏日志 | 11 |
| `relay/jwt.go` / `jwt_test.go` | 新建 | ES256 / RS256 的 JWT 签名、PKCS#8 解析 | 12 |
| `relay/apns.go` / `apns_test.go` | 新建 | APNs 发送器 | 12 |
| `relay/fcm.go` / `fcm_test.go` | 新建 | FCM 发送器（含服务账号换取访问令牌） | 13 |
| `relay/config.go` / `config_test.go` | 新建 | 环境变量、按配置组装发送器 | 14 |
| `relay/cmd/ovp-relay/main.go` / `main_test.go` | 新建 | 入口、优雅退出 | 14 |
| `deploy/Dockerfile.relay`、`deploy/RELAY.md` | 新建 | 镜像与部署说明（中英） | 14 |
| `deploy/deploy_test.go` | 修改（追加） | `Dockerfile.relay` 与 `RELAY.md` 的一致性断言 | 14 |
| `web/package.json` | 核对（通常不修改） | 确认已有 `"uqr": "0.1.3"`（第 1 期网页计划加入）；只有缺失时才添加 | 15 |
| `web/src/models/mobilePairing.ts` / `.test.ts` | 新建 | 配对码格式化、倒计时、新设备判定、渠道配置转换（纯逻辑） | 15 |
| `web/src/components/QrCode.vue` | 复用（不修改） | 第 1 期网页计划 Task 23 建立的二维码组件，配对对话框直接使用 | 15、16 |
| `web/src/i18n/zh-CN.json`、`en.json` | 修改 | 新增顶层键 `mobileDevices`、`appChannel` | 15 |
| `web/src/components/mobile/MobileDevicesCard.vue` / `.test.ts` | 新建 | 「手机设备」区块 | 16 |
| `web/src/components/mobile/AppChannelFields.vue` / `.test.ts` | 新建 | `app` 渠道的表单字段 | 16 |
| 账号页视图、渠道表单（文件名在任务 0 记录） | 修改 | 挂载上面两个组件 | 16 |

---

### Task 0: 复核前提

本计划在第 1、2 期代码写出之前编写。动手前逐项确认下面的符号、文件与实际代码一致。**任何一项不一致：停下，先修订本计划中受影响的代码，再继续。** 不要边做边猜。把核对结论写进本任务的提交说明或 PR 描述。

**Files:** 无改动。

**Interfaces:**
- Consumes: 第 1 期规格第 19–19.3 节的全部签名；第 1 期计划 4、5 与第 2 期各计划已合入的代码。
- Produces: 一份核对结论；文末「接缝记录」表里各项的实际值。

- [ ] **Step 1: 模块、工具链、基线**

Run: `head -5 go.mod && go version`
Expected: 含 `module github.com/tsix2019/omniviewplus` 与 `go 1.26`；`go version` 不低于 1.26。

Run: `go build -tags nowebui ./... && go test -tags nowebui ./hub/... ./internal/... ./proto/...`
Expected: 全部 `ok`。基线不绿不得开始。

- [ ] **Step 2: 迁移文件**

Run: `ls hub/store/migrations/`
Expected: 恰好有编号 `0001_` 到 `0004_` 四个 `.sql` 文件（`0001_` 由第 1 期计划 3 命名，其余按约定为 `0002_v02.sql`、`0003_v03.sql`、`0004_v04.sql`）。迁移执行器要求编号连续（`loadMigrations` 检查 1..N），所以**第 2 期的迁移 2–4 必须已经合入**；缺任何一个都要先完成对应的第 2 期计划（见「规格澄清」第 1 条）。如果已经存在 `0005_`，说明别的计划占用了编号 5：停下，与协调者确认编号。

- [ ] **Step 3: `hub/store` 的符号**

逐条运行，每条都应命中：

```bash
grep -rn "func Open(ctx context.Context, path string, clk clock.Clock) (\*Store, error)" hub/store/
grep -rn "func (s \*Store) Write(ctx context.Context, fn func(tx \*sql.Tx) error) error" hub/store/
grep -rn "func (s \*Store) Reader() \*sql.DB" hub/store/
grep -rn "func (s \*Store) SchemaVersion(ctx context.Context) (int, error)" hub/store/
grep -rn "ErrNotFound = errors.New\|ErrConflict = errors.New" hub/store/
grep -rn "func conflictErr(err error) error" hub/store/
grep -rn "func affectedOrNotFound(res sql.Result, err error) error" hub/store/
grep -rn "func (s \*Store) CreateUser(ctx context.Context, username, passwordHash, role string, mustChange bool, nowMS int64) (int64, error)" hub/store/
grep -rn "func (s \*Store) UserByID(ctx context.Context, id int64) (\*User, error)" hub/store/
grep -rn "func (s \*Store) UpdateUserAdmin(ctx context.Context, id int64, role \*string, disabled \*bool) error" hub/store/
grep -rn "func (s \*Store) DeleteUser(ctx context.Context, id int64) error" hub/store/
grep -rn "func (s \*Store) SetUserLocale(ctx context.Context, id int64, locale string) error" hub/store/
grep -rn "func (s \*Store) GetSetting(ctx context.Context, key string) (string, bool, error)" hub/store/
grep -rn "func (s \*Store) SetSetting(ctx context.Context, key, value string) error" hub/store/
grep -rn "func (s \*Store) ListDevices(ctx context.Context) (\[\]Device, error)" hub/store/
grep -rn "func (s \*Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)" hub/store/
grep -rn "func (s \*Store) TouchDevice(id int64, tsMS int64)" hub/store/
grep -rn "func (s \*Store) AppendSamples(points \[\]SamplePoint)" hub/store/
grep -rn "func (s \*Store) Flush(ctx context.Context) error" hub/store/
grep -rn "func (s \*Store) LatestValue(deviceID int64, metric, label string) (Latest, bool)" hub/store/
grep -rn "func (s \*Store) LatestLabels(deviceID int64, metric string) \[\]Latest" hub/store/
grep -rn "func (s \*Store) ListAudit(ctx context.Context, beforeID int64, limit int) (\[\]AuditEntry, error)" hub/store/
grep -rn "func (s \*Store) PasswordLoginRestricted(ctx context.Context) (bool, error)" hub/store/   # phase 2 plan 5
grep -rn "type Latest struct" -A 5 hub/store/
grep -n "CPUUsage\|MemUsage\|DiskUsage" proto/metrics/*.go
grep -rn "func VersionText(binary string) string" proto/meta/
```

`PasswordLoginRestricted` 来自第 2 期计划 5（`oidc.enabled` 与 `oidc.disable_password_login` 同为真时只允许管理员用密码登录）；任务 5 的手机登录照同样的规则拒绝非管理员（403 `password_login_disabled`）。`store.Latest` 应为 `{Metric, Label string; TS int64; Value float64}`；`proto/metrics` 的三个常量应为 `"cpu.usage"`、`"mem.usage"`、`"disk.usage"`。

目视确认：`store.User{ID int64; Username, PasswordHash, Role string; TOTPSecretEnc []byte; MustChangePassword, Disabled bool; Locale string; CreatedAt int64}`；`store.Device{ID int64; Name string; LastSeen int64}`；`store.AuditEntry{Action, Target, Username, Detail string}`；`conflictErr` 把唯一约束冲突转成 `ErrConflict`、其他错误原样返回；`Store.Write` 把回调返回的错误原样（或 `%w` 包装）返回。

再确认这些列存在且语义未变（本计划的 store 方法直接写 SQL）：

```bash
grep -rn "resolved_at INTEGER" hub/store/migrations/     # alerts.resolved_at，NULL 表示进行中
grep -rn "last_ok INTEGER" hub/store/migrations/         # probes.last_ok
grep -rn "config_enc BLOB NOT NULL" hub/store/migrations/ # channels
grep -rn "locale TEXT NOT NULL DEFAULT ''" hub/store/migrations/
```

并确认 `alerts` 表里除 `device_id, key, kind, severity, title, detail, fired_at` 外的列都有默认值或可为空，`probes` 表里除 `device_id, name, kind, target, created_at` 外的列都有默认值或可为空（任务 1、7 的测试用这几列直接插入行）。第 2 期若给这两张表加了没有默认值的 NOT NULL 列，把它补进那两处测试的 `INSERT`。

- [ ] **Step 4: `hub/ingest`、`hub/auth`、`hub/api` 的符号**

```bash
grep -rn "func NewToken(prefix string) (plain string, hash string)" hub/ingest/
grep -rn "func HashToken(plain string) string" hub/ingest/
grep -rn "func (h \*Hub) Online(deviceID int64) bool" hub/ingest/
grep -rn "func NewService(st \*store.Store, box \*secret.Box, clk clock.Clock) \*Service" hub/auth/
grep -rn "func (s \*Service) AuthenticateToken(ctx context.Context, plain string) (\*Authenticated, error)" hub/auth/
grep -rn "func (s \*Service) Authenticate(r \*http.Request) (\*Authenticated, error)" hub/auth/
grep -rn "func (s \*Service) Login(ctx context.Context, username, password, code, ip, userAgent string) (\*LoginResult, error)" hub/auth/
grep -rn "func (s \*Service) CheckLogin(ctx context.Context, username, password, code, ip string) (\*store.User, error)" hub/auth/
grep -rn "func (s \*Service) Logout(ctx context.Context, id string) error" hub/auth/
grep -rn "func (s \*Service) principalOf(u \*store.User) Principal" hub/auth/
grep -rn "tokenTouchEvery" hub/auth/service.go
grep -rn "func WithPrincipal(" hub/auth/
grep -rn "func FromContext(ctx context.Context) (\*Principal, bool)" hub/auth/
grep -rn "func HashPasswordCost(pw string, iterations int) (string, error)" hub/auth/
grep -rn "func (s \*Server) Handle(pattern string, min auth.Role, h HandlerFunc)" hub/api/
grep -rn "func (s \*Server) HandlePublic(pattern string, h http.HandlerFunc)" hub/api/
grep -rn "func (s \*Server) Audit(r \*http.Request, action, target string, detail any)" hub/api/
grep -rn "func (s \*Server) Routes() \[\]Route" hub/api/
grep -rn "func WriteJSON(w http.ResponseWriter, status int, v any)" hub/api/
grep -rn "func Error(status int, code, message string) error" hub/api/
grep -rn "func DecodeJSON(r \*http.Request, v any) error" hub/api/
grep -rn "func IsHTTPS(r \*http.Request) bool" hub/api/
grep -n "auth \*auth.Service\|auth: \+auth.NewService" hub/api/server.go
grep -rn "func (s \*Server) fireSecurity(title, body string)" hub/api/
grep -rn "func writeError(w http.ResponseWriter, r \*http.Request, err error)" hub/api/
grep -rn "func (s \*Service) CreateAPIToken\|APITokenPrefix *=" hub/auth/
grep -n "func (s \*Service) AuthenticateToken" -A 33 hub/auth/service.go
```

最后一条的输出要与第 1 期计划 4 的 `AuthenticateToken` 逐行一致（检查前缀 `APITokenPrefix` → 按哈希查 `api_tokens` → 过期 → 用户不存在或被禁用 → 每 `tokenTouchEvery` 记一次使用时间 → `ViaToken`、`ReadOnly`）。任务 2 会整函数替换它，只在开头加一段分流；若实际函数已被别的计划改过，把那些改动保留进任务 2 给出的新函数里。

目视确认并记录：

1. `ingest.NewToken` 不校验前缀（任何前缀都返回 `<前缀><43 个 base64url 字符>`）。
2. `auth.Service` 的字段名为 `st`、`clk`，另有导出字段 `HashCost`、`Limiter`；`auth.Authenticated{Principal Principal; User *store.User; SessionID string; RenewedUntil time.Time}`；哨兵错误 `ErrUnauthenticated`、`ErrInvalidCredentials`、`ErrTOTPRequired`、`ErrInvalidTOTP`；`LockedError{Until time.Time; JustLocked bool}`；常量 `LoginLockout`。
3. `auth.WithPrincipal` 的签名是 `func WithPrincipal(ctx context.Context, p *Principal) context.Context`。
4. `auth.Service.Authenticate` 在请求带 `Authorization` 头时只走 `AuthenticateToken`；`AuthenticateToken` 对被禁用的用户返回 `ErrUnauthenticated`。
5. `api.Server` 里认证服务的字段名是 `auth`；`Handle` 注册的路由在处理器成功返回而未调用 `Audit` 时会自动补一条 `http.<method>` 审计；`Audit` 在没有主体的请求上（公开路由）也能写入（用户名为空）。
6. `Handle` 的包装链对「用令牌访问」（`Principal.ViaToken`）不做 CSRF 检查；`must_change_password` 用户除白名单外一律 403 `password_change_required`。
7. `api.Route{Pattern string; Min auth.Role; Public bool}`。

- [ ] **Step 5: `hub/notify`、`hub/alert`、装配点**

```bash
grep -n "type Message struct" -A 9 hub/notify/notify.go
grep -rn "func Register(c Channel)\|func Get(typ string) (Channel, bool)" hub/notify/
grep -rn "func decodeConfig(raw json.RawMessage, v any) error" hub/notify/
grep -rn "func postJSON(ctx context.Context, rawURL string, header http.Header, payload any) (status int, body \[\]byte, err error)" hub/notify/
grep -rn "errPermanent = errors.New" hub/notify/
grep -rn "func SeverityAtLeast(sev, min string) bool\|func ValidSeverity(s string) bool" hub/notify/
grep -rn "func (m Message) Subject() string" hub/notify/
grep -rn "EventTest\|EventSecurity" hub/notify/notify.go
grep -rn "notify.Message{" hub/ | grep -v _test
grep -rn "wire:alert" hub/cmd/ovp-hub/
grep -n "disp := notify.NewDispatcher\|disp.Security" hub/cmd/ovp-hub/*.go
grep -n "Version = \"dev\"" proto/meta/meta.go
grep -rn "func (e \*Engine) message(event string, a \*store.Alert, nowMS int64) notify.Message" hub/alert/
grep -rn "func (x \*escalator) message(c store.EscalationCandidate, now time.Time) notify.Message" hub/alert/
grep -n "func TestEscalatesOnceAfterDelay\|func TestFiredAlertAndMessageContent" hub/alert/*_test.go
```

目视确认并记录：

1. `notify.Message` 目前的字段是 `Event, Severity, Title, Body, Device, URL string; At time.Time`，还没有 `AlertID`。
2. `postJSON` 不把请求地址带进返回的错误文本（第 1 期计划 5 的要求）；它对非 2xx 状态**不**返回错误（状态码由调用方判断）。如果它对非 2xx 返回错误，任务 8 里 `status != 200` 的分支永远走不到，但行为仍然正确。
3. 分发器对渠道 `Send` 返回的错误按 2 秒、8 秒、30 秒重试，包装了 `errPermanent` 的错误不重试；每次发送有 10 秒超时。
4. 第 4 条 `grep` 列出的每一处 `notify.Message{…}` 构造点（第 1 期只有 `hub/alert` 里的 `(*Engine).message`，以及分发器的 `Test`、`Security`；第 2 期可能新增），任务 8 要在「手头有告警对象」的那些构造点填 `AlertID`。
5. `// wire:alert` 所在函数里分发器变量名是 `disp`，可用成员有 `a.st`、`a.clk`、`a.cfg.PublicURL`、`a.ing`、`a.api`。
6. `proto/meta/meta.go` 有一个 `var ( Version = "dev" … )` 块。

- [ ] **Step 6: `hub/hubtest` 与 `proto/openapi.yaml`**

```bash
go doc ./hub/hubtest
head -40 proto/openapi.yaml
grep -n "^tags:" -A 14 proto/openapi.yaml
grep -n "enum: \[feishu" proto/openapi.yaml
grep -n "^    ChannelConfig" proto/openapi.yaml
grep -n "^    User:\|^    Error:\|^    Role:" proto/openapi.yaml
grep -n "^  responses:" -A 3 proto/openapi.yaml
grep -n "^  parameters:" -A 3 proto/openapi.yaml
```

Expected：`go doc` 的输出含 `func New(t testing.TB, tweak ...func(*config.Config)) *Env`、`func (e *Env) Do(role auth.Role, method, path string, body any) *Response`、`DoRaw`、`UserID`、`Token`、`func (r *Response) JSON(v any)`、`ErrorCode`、`func SpecPath() string`，常量 `Anonymous`、`ReadOnly`、`Password`、`Origin`、`RemoteAddr`、`StartMS`，`Env` 的字段 `Server`、`Handler`、`Store`、`Clock`、`Config`。`openapi.yaml` 为 `openapi: 3.0.x`，路径写全（`/api/v1/...`），有 `components.responses.Error`、`components.parameters.Id`、`components.schemas.User`，渠道类型枚举出现两处（`Channel.type` 与 `ChannelInput.type`）。

确认 `hubtest.New` 创建的三个用户名为 `admin`、`operator`、`viewer`，密码都是 `hubtest.Password`，且 `Do` 以 `hubtest.RemoteAddr` 作为来源地址。

- [ ] **Step 7: 网页与构建脚本**

```bash
ls docs/superpowers/plans/ | grep "p1-06\|p2-06"
grep -n "export async function apiFetch\|export class ApiError" web/src/api/client.ts
grep -n "export function pushToast" web/src/components/toast.ts
grep -n "export function confirmAction" web/src/composables/useConfirm.ts
grep -n "export function mountOptions" web/src/test/mount.ts
grep -n "OidcLinkCard: true" web/src/views/AccountView.test.ts
grep -n "<GlassCard :title=\"t('account.tokens')\">" web/src/views/AccountView.vue
grep -n "const ALL_TYPES\|function changeType\|function buildConfig\|<NewChannelFields v-if" web/src/components/settings/ChannelDialog.vue
grep -n '"gen:api"\|"typecheck"\|"build"\|"lint"' web/package.json
grep -n '"uqr"\|qrcode\|"qr' web/package.json
grep -n "defineProps" web/src/components/QrCode.vue
grep -n "export function qr" web/src/models/qr.ts
grep -rn "totp\|otpauth" web/src/views --include=*.vue -il | head
grep -n "ldflags" -A 6 .goreleaser.yaml
grep -n "LDFLAGS=" scripts/build.sh
grep -n "TestHubDockerfile" deploy/deploy_test.go
```

确认并记录到文末「接缝记录」表：

1. 第 1 期网页（计划 p1-06）的模块直接使用，不经任何适配层：`@/api/client` 的 `apiFetch<T>(method, path, body?, opts?)`（非 2xx 抛 `ApiError`，204 得到 `undefined`；有 `body` 时带 `Content-Type: application/json`）与 `ApiError(status, code, message, retryAfter?)`；`@/components/toast` 的 `pushToast({ kind, message })`；`@/composables/useConfirm` 的 `confirmAction({ title, message, confirmLabel?, danger? }): Promise<boolean>`；默认导入的 `@/components/GlassCard.vue`（属性 `title?`，插槽 `default`、`actions`）与 `@/components/Dialog.vue`（属性 `open`、`title`，事件 `update:open`，插槽 `default`、`footer`，`role="dialog"`，关闭时不渲染）；测试用 `@/test/mount` 的 `mountOptions()`。第 1 期的 `web/package.json` 没有 `lint` 脚本，网页检查只有 `vitest`、`typecheck`、`build`。以上任一 `grep` 无输出：停下来，先执行第 1 期网页计划。
2. 第 2 期网页计划（p2-06）已执行：`AccountView.test.ts` 的挂载桩里已有 `OidcLinkCard: true`（p2-06 Task 22 Step 8），`ChannelDialog.vue` 已是 p2-06 Task 15 Step 8.2 的整文件版本（有 `const ALL_TYPES`、`changeType`、`buildConfig` 与 `<NewChannelFields v-if="isNewChannelType(state.type)" …>`）。任务 16 按这两个版本给出改动；不一致时停下来对照 p2-06。
3. 第 1 期网页计划（`2026-12-10-p1-06-web.md` Task 1、Task 23）已提供二维码：`web/package.json` 的 `dependencies` 有 `"uqr": "0.1.3"`；`web/src/components/QrCode.vue` 的属性为 `{ text: string; label: string; size?: number }`（默认 200，渲染 `role="img"` + `aria-label` 的内联 SVG，黑码白底）；`web/src/models/qr.ts` 导出 `qrMatrix`、`qrPath`。任务 15、16 直接复用 `@/components/QrCode.vue`，不另写二维码实现。若 `uqr` 缺失，任务 15 Step 1 会补上；若 `QrCode.vue` 缺失或属性不同，**停下来**，先按第 1 期网页计划 Task 23 补齐该组件（连同 `models/qr.ts` 与两个测试文件），不要在本计划里另造一套。
4. 语言包键一致性测试是 `web/src/i18n/i18n.test.ts`（p1-06 建立），以及 `mobileDevices`、`appChannel` 两个顶层键尚未被占用：`grep -n '^  "\(mobileDevices\|appChannel\)"' web/src/i18n/en.json` 应无输出。
5. `.goreleaser.yaml` 里服务端构建的 `ldflags` 列表位置，`scripts/build.sh` 里 `LDFLAGS=` 那一行。

- [ ] **Step 8: 名字冲突**

```bash
ls hub/mobile relay 2>/dev/null
grep -rn "type MobileDevice \|type PushTarget \|type MobilePush \|type SummaryAlert \|func scanMobileDevice\|ErrMobileDeviceLimit" hub/store/
grep -rn "MobileTokenPrefix\|WidgetTokenPrefix\|func (s \*Service) IssueMobile" hub/auth/
grep -rn "func (s \*Server) Auth()\|func (s \*Server) FireSecurity\|func WriteError" hub/api/
grep -rn "PushRelayURL" proto/ hub/
grep -rn "AlertID" hub/notify/
```

Expected: 全部没有输出。

- [ ] **Step 9: 外部文档抽查**

打开「第三方接口依据」表里 APNs 的三页与 FCM 的 `projects.messages` 页，核对表中要点仍然成立（特别是 FCM `message.token` 是否仍被接受、APNs 刷新令牌的 20/60 分钟规则）。有变化就先改表、再改任务 12、13 的代码与测试。

---

### Task 1: 迁移 5 与 `mobile_devices` 的存储方法

**Files:**
- Create: `hub/store/migrations/0005_v05.sql`
- Create: `hub/store/mobile.go`
- Test: `hub/store/mobile_test.go`

**Interfaces:**
- Consumes（`hub/store`，第 1 期）:
  - `func Open(ctx context.Context, path string, clk clock.Clock) (*Store, error)`、`(*Store).Close() error`
  - `func (s *Store) Write(ctx context.Context, fn func(tx *sql.Tx) error) error`（单一写协程；回调返回的错误原样返回）
  - `func (s *Store) Reader() *sql.DB`
  - `func (s *Store) SchemaVersion(ctx context.Context) (int, error)`
  - `var ErrNotFound`、`var ErrConflict`
  - `func conflictErr(err error) error`（唯一约束冲突 → `ErrConflict`）
  - `func affectedOrNotFound(res sql.Result, err error) error`（没有命中行 → `ErrNotFound`）
  - `func (s *Store) CreateUser(ctx context.Context, username, passwordHash, role string, mustChange bool, nowMS int64) (int64, error)`、`DeleteUser(ctx, id) error`、`UpdateUserAdmin(ctx, id, role *string, disabled *bool) error`、`SetUserLocale(ctx, id, locale) error`
  - `func (s *Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error)`
  - `func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error)`
  - `internal/clock`：`func NewFake(start time.Time) *Fake`
- Produces（`hub/store/mobile.go`）:

```go
const MaxMobileDevicesPerUser = 20
var ErrMobileDeviceLimit = errors.New("store: too many mobile devices")

type MobileDevice struct {
	ID              int64
	UserID          int64
	Name            string
	Platform        string // ios | android
	AppVersion      string
	PushProvider    string // "" | apns | fcm
	PushToken       string
	PushEnv         string // apns: production | sandbox; "" otherwise
	PushMinSeverity string // info | warning | critical
	PushPrivacy     string // full | generic
	LastSeen        int64
	CreatedAt       int64
}
type MobilePush struct{ Provider, Token, Env, MinSeverity, Privacy string }
type PushTarget struct {
	DeviceID, UserID                             int64
	UserRole, UserLocale                         string
	Provider, Token, Env, MinSeverity, Privacy   string
}
type SummaryAlert struct {
	ID       int64
	Severity string
	Title    string
	FiredAt  int64
}

func (s *Store) CreateMobileDevice(ctx context.Context, userID int64, name, platform, appVersion, tokenHash, widgetTokenHash string, nowMS int64) (int64, error)
func (s *Store) MobileDeviceByTokenHash(ctx context.Context, tokenHash string) (*MobileDevice, error)
func (s *Store) MobileDeviceByWidgetTokenHash(ctx context.Context, widgetTokenHash string) (*MobileDevice, error)
func (s *Store) ListMobileDevices(ctx context.Context, userID int64) ([]MobileDevice, error)
func (s *Store) DeleteMobileDevice(ctx context.Context, userID, id int64) error
func (s *Store) TouchMobileDevice(ctx context.Context, id, nowMS int64) error
func (s *Store) SetMobilePush(ctx context.Context, id int64, p MobilePush) error
func (s *Store) ClearMobilePush(ctx context.Context, provider, token string) error
func (s *Store) ListPushTargets(ctx context.Context, userIDs []int64) ([]PushTarget, error)
func (s *Store) MobileAlertSummary(ctx context.Context) (firing int, top *SummaryAlert, err error)
func (s *Store) CountFailingProbes(ctx context.Context) (int, error)
func (s *Store) HasEnabledChannelType(ctx context.Context, typ string) (bool, error)
func (s *Store) HubInstanceID(ctx context.Context) (string, error)
```

**行为要点**

- 两个令牌哈希只写不读：没有任何方法把 `token_hash`、`widget_token_hash` 读回 Go 结构。
- `CreateMobileDevice` 在同一个写事务里检查该用户已有的设备数，达到 `MaxMobileDevicesPerUser` 返回 `ErrMobileDeviceLimit`（规格没有上限；这是防止反复登录无限堆行，见「规格澄清」第 5 条）。令牌哈希重复返回 `ErrConflict`。
- `DeleteMobileDevice(ctx, userID, id)` 同时按 `user_id` 过滤：删别人的设备与删不存在的设备一样返回 `ErrNotFound`。
- `SetMobilePush`：`p.Token` 非空时，先把**其他行**上相同的 `push_token` 清空（同一台手机重新配对后旧行不再收推送，一条告警不会推两次），再更新本行。`p.Token` 为空表示注销：`push_provider`、`push_token`、`push_env` 置空，`push_min_severity`、`push_privacy` 仍按传入值保存。
- `ClearMobilePush(provider, token)`：中继报告令牌失效时用，按提供方加令牌匹配，可能命中 0 行，不算错误。
- `ListPushTargets(userIDs)`：返回已注册推送（`push_token <> ''`）且所属用户未被禁用的设备；`userIDs` 为空表示全部用户。附带用户的角色与语言（`app` 渠道用来决定安全事件发给谁、通用文案用哪种语言）。
- `MobileAlertSummary`：进行中告警总数，以及其中级别最高（`critical` > `warning` > 其他）、同级取 `fired_at` 最新、再同取 `id` 最大的一条；没有进行中告警时 `top` 为 `nil`。
- `CountFailingProbes`：`enabled = 1 AND last_ok = 0` 的探测数（`last_ok` 为 NULL 表示未知，不计）。
- `HasEnabledChannelType("app")`：是否存在已启用的该类型渠道（App 用它判断推送是否可用）。
- `HubInstanceID`：读 `settings` 的 `hub.instance_id`；不存在时生成 16 字节随机数的十六进制串并写入（`INSERT OR IGNORE` 后再读，两个并发调用得到同一个值）。它出现在推送的 `data.hub` 里，是不透明标识。

- [ ] **Step 1: 写失败的测试**

创建 `hub/store/mobile_test.go`：

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func openM5Store(t *testing.T) *Store {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func m5User(t *testing.T, st *Store, name, role string) int64 {
	t.Helper()
	id, err := st.CreateUser(context.Background(), name, "x", role, false, 1000)
	if err != nil {
		t.Fatalf("create user %s: %v", name, err)
	}
	return id
}

func m5Exec(t *testing.T, st *Store, query string, args ...any) {
	t.Helper()
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

// TestMigration5UpgradeKeepsData rewinds a database to schema version 4,
// reopens it and checks that migration 5 creates mobile_devices with exactly
// the columns of the spec without touching existing rows.
func TestMigration5UpgradeKeepsData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "ovp.db")
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))

	st, err := Open(ctx, path, clk)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	uid, err := st.CreateUser(ctx, "keeper", "x", "admin", false, 1)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("raw open: %v", err)
	}
	for _, q := range []string{`DROP TABLE IF EXISTS mobile_devices`, `PRAGMA user_version = 4`} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("raw close: %v", err)
	}

	st, err = Open(ctx, path, clk)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st.Close()

	if v, err := st.SchemaVersion(ctx); err != nil || v < 5 {
		t.Fatalf("schema version = %d, %v; want >= 5", v, err)
	}
	rows, err := st.Reader().QueryContext(ctx, `SELECT name FROM pragma_table_info('mobile_devices') ORDER BY cid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, c)
	}
	want := []string{"id", "user_id", "name", "platform", "app_version", "token_hash", "widget_token_hash",
		"push_provider", "push_token", "push_env", "push_min_severity", "push_privacy", "last_seen", "created_at"}
	if !reflect.DeepEqual(cols, want) {
		t.Fatalf("mobile_devices columns = %v\nwant %v", cols, want)
	}
	var name string
	if err := st.Reader().QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, uid).Scan(&name); err != nil || name != "keeper" {
		t.Fatalf("user row lost: %q, %v", name, err)
	}
}

func TestMobileDeviceLifecycle(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	alice := m5User(t, st, "alice", "operator")
	bob := m5User(t, st, "bob", "viewer")

	id, err := st.CreateMobileDevice(ctx, alice, "iPhone 17", "ios", "0.5.0", "hash-a", "whash-a", 5000)
	if err != nil {
		t.Fatalf("CreateMobileDevice: %v", err)
	}
	if _, err := st.CreateMobileDevice(ctx, bob, "dup", "android", "", "hash-a", "whash-x", 5000); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate token hash err = %v; want ErrConflict", err)
	}
	if _, err := st.CreateMobileDevice(ctx, bob, "dup", "android", "", "hash-y", "whash-a", 5000); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate widget hash err = %v; want ErrConflict", err)
	}
	if _, err := st.CreateMobileDevice(ctx, bob, "bad", "windows", "", "hash-z", "whash-z", 5000); err == nil {
		t.Fatal("platform outside ios|android was accepted")
	}

	d, err := st.MobileDeviceByTokenHash(ctx, "hash-a")
	want := &MobileDevice{ID: id, UserID: alice, Name: "iPhone 17", Platform: "ios", AppVersion: "0.5.0",
		PushMinSeverity: "warning", PushPrivacy: "full", LastSeen: 5000, CreatedAt: 5000}
	if err != nil || !reflect.DeepEqual(d, want) {
		t.Fatalf("MobileDeviceByTokenHash = %+v, %v\nwant %+v", d, err, want)
	}
	if w, err := st.MobileDeviceByWidgetTokenHash(ctx, "whash-a"); err != nil || w.ID != id {
		t.Fatalf("MobileDeviceByWidgetTokenHash = %+v, %v", w, err)
	}
	// The two hashes are not interchangeable.
	if _, err := st.MobileDeviceByTokenHash(ctx, "whash-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("widget hash used as token hash: err = %v; want ErrNotFound", err)
	}
	if _, err := st.MobileDeviceByWidgetTokenHash(ctx, "hash-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("token hash used as widget hash: err = %v; want ErrNotFound", err)
	}

	if err := st.TouchMobileDevice(ctx, id, 9000); err != nil {
		t.Fatal(err)
	}
	list, err := st.ListMobileDevices(ctx, alice)
	if err != nil || len(list) != 1 || list[0].LastSeen != 9000 {
		t.Fatalf("ListMobileDevices(alice) = %+v, %v", list, err)
	}
	if list, _ := st.ListMobileDevices(ctx, bob); len(list) != 0 {
		t.Fatalf("bob sees alice's phone: %+v", list)
	}

	// Only the owner can delete.
	if err := st.DeleteMobileDevice(ctx, bob, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete by another user err = %v; want ErrNotFound", err)
	}
	if err := st.DeleteMobileDevice(ctx, alice, id); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MobileDeviceByTokenHash(ctx, "hash-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete err = %v; want ErrNotFound", err)
	}
	if _, err := st.MobileDeviceByWidgetTokenHash(ctx, "whash-a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("widget token survived the delete: %v", err)
	}
	if err := st.DeleteMobileDevice(ctx, alice, id); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete err = %v; want ErrNotFound", err)
	}
}

func TestMobileDevicesFollowTheUser(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	uid := m5User(t, st, "gone", "viewer")
	if _, err := st.CreateMobileDevice(ctx, uid, "p", "android", "", "h1", "w1", 1); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteUser(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := st.MobileDeviceByTokenHash(ctx, "h1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("device survived its user: %v", err)
	}
}

func TestMobileDeviceLimitPerUser(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	uid := m5User(t, st, "many", "viewer")
	for i := 0; i < MaxMobileDevicesPerUser; i++ {
		if _, err := st.CreateMobileDevice(ctx, uid, "p", "android", "", fmt.Sprintf("h%d", i), fmt.Sprintf("w%d", i), 1); err != nil {
			t.Fatalf("device %d: %v", i, err)
		}
	}
	if _, err := st.CreateMobileDevice(ctx, uid, "p", "android", "", "h-over", "w-over", 1); !errors.Is(err, ErrMobileDeviceLimit) {
		t.Fatalf("err = %v; want ErrMobileDeviceLimit", err)
	}
	other := m5User(t, st, "other", "viewer")
	if _, err := st.CreateMobileDevice(ctx, other, "p", "android", "", "h-other", "w-other", 1); err != nil {
		t.Fatalf("the limit is per user: %v", err)
	}
}

func TestMobilePushRegistration(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	admin := m5User(t, st, "root", "admin")
	viewer := m5User(t, st, "eve", "viewer")
	if err := st.SetUserLocale(ctx, viewer, "zh-CN"); err != nil {
		t.Fatal(err)
	}
	a, _ := st.CreateMobileDevice(ctx, admin, "a", "ios", "", "ha", "wa", 1)
	b, _ := st.CreateMobileDevice(ctx, viewer, "b", "android", "", "hb", "wb", 1)
	c, _ := st.CreateMobileDevice(ctx, viewer, "c", "android", "", "hc", "wc", 1)

	if err := st.SetMobilePush(ctx, a, MobilePush{Provider: "apns", Token: "aa11", Env: "sandbox", MinSeverity: "critical", Privacy: "generic"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMobilePush(ctx, b, MobilePush{Provider: "fcm", Token: "tok-1", MinSeverity: "info", Privacy: "full"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetMobilePush(ctx, 9999, MobilePush{Provider: "fcm", Token: "x", MinSeverity: "info", Privacy: "full"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown device err = %v; want ErrNotFound", err)
	}
	if err := st.SetMobilePush(ctx, b, MobilePush{Provider: "pigeon", Token: "x", MinSeverity: "info", Privacy: "full"}); err == nil {
		t.Fatal("provider outside apns|fcm was accepted")
	}

	all, err := st.ListPushTargets(ctx, nil)
	want := []PushTarget{
		{DeviceID: a, UserID: admin, UserRole: "admin", UserLocale: "", Provider: "apns", Token: "aa11", Env: "sandbox", MinSeverity: "critical", Privacy: "generic"},
		{DeviceID: b, UserID: viewer, UserRole: "viewer", UserLocale: "zh-CN", Provider: "fcm", Token: "tok-1", Env: "", MinSeverity: "info", Privacy: "full"},
	}
	if err != nil || !reflect.DeepEqual(all, want) {
		t.Fatalf("ListPushTargets(nil) = %+v, %v\nwant %+v", all, err, want)
	}
	only, _ := st.ListPushTargets(ctx, []int64{viewer, 12345})
	if len(only) != 1 || only[0].DeviceID != b {
		t.Fatalf("ListPushTargets([viewer]) = %+v", only)
	}

	// The same push token registered by another row moves there.
	if err := st.SetMobilePush(ctx, c, MobilePush{Provider: "fcm", Token: "tok-1", MinSeverity: "warning", Privacy: "full"}); err != nil {
		t.Fatal(err)
	}
	only, _ = st.ListPushTargets(ctx, []int64{viewer})
	if len(only) != 1 || only[0].DeviceID != c {
		t.Fatalf("after re-registration targets = %+v; want only device c", only)
	}
	if d, _ := st.MobileDeviceByTokenHash(ctx, "hb"); d.PushToken != "" || d.PushProvider != "" {
		t.Fatalf("old row kept the push token: %+v", d)
	}

	// Disabled users receive nothing.
	disabled := true
	if err := st.UpdateUserAdmin(ctx, viewer, nil, &disabled); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.ListPushTargets(ctx, nil); len(got) != 1 || got[0].DeviceID != a {
		t.Fatalf("targets with a disabled user = %+v", got)
	}

	// Unregistering keeps the preferences.
	if err := st.SetMobilePush(ctx, a, MobilePush{MinSeverity: "critical", Privacy: "generic"}); err != nil {
		t.Fatal(err)
	}
	d, _ := st.MobileDeviceByTokenHash(ctx, "ha")
	if d.PushProvider != "" || d.PushToken != "" || d.PushEnv != "" || d.PushMinSeverity != "critical" || d.PushPrivacy != "generic" {
		t.Fatalf("after unregister: %+v", d)
	}

	// ClearMobilePush matches provider and token; a miss is not an error.
	_ = st.SetMobilePush(ctx, a, MobilePush{Provider: "apns", Token: "aa11", Env: "production", MinSeverity: "warning", Privacy: "full"})
	if err := st.ClearMobilePush(ctx, "fcm", "aa11"); err != nil {
		t.Fatal(err)
	}
	if d, _ := st.MobileDeviceByTokenHash(ctx, "ha"); d.PushToken != "aa11" {
		t.Fatal("ClearMobilePush ignored the provider")
	}
	if err := st.ClearMobilePush(ctx, "apns", "aa11"); err != nil {
		t.Fatal(err)
	}
	if d, _ := st.MobileDeviceByTokenHash(ctx, "ha"); d.PushToken != "" || d.PushProvider != "" || d.PushEnv != "" {
		t.Fatalf("after ClearMobilePush: %+v", d)
	}
}

func TestMobileSummaryQueries(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	dev, err := st.CreateDevice(ctx, "nas", "", "devhash", "")
	if err != nil {
		t.Fatal(err)
	}

	if n, top, err := st.MobileAlertSummary(ctx); err != nil || n != 0 || top != nil {
		t.Fatalf("empty MobileAlertSummary = %d, %+v, %v", n, top, err)
	}
	insert := `INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES(?,?,?,?,?,?,?,?)`
	m5Exec(t, st, insert, dev, "k1", "metric", "warning", "warm", "", 3000, nil)
	m5Exec(t, st, insert, dev, "k2", "offline", "critical", "older critical", "", 1000, nil)
	m5Exec(t, st, insert, dev, "k3", "metric", "critical", "newer critical", "", 2000, nil)
	m5Exec(t, st, insert, dev, "k4", "metric", "critical", "resolved critical", "", 9000, 9500)
	m5Exec(t, st, insert, dev, "k5", "metric", "info", "fyi", "", 8000, nil)
	n, top, err := st.MobileAlertSummary(ctx)
	if err != nil || n != 4 || top == nil || top.Title != "newer critical" || top.Severity != "critical" || top.FiredAt != 2000 || top.ID == 0 {
		t.Fatalf("MobileAlertSummary = %d, %+v, %v", n, top, err)
	}

	probe := `INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, created_at) VALUES(?,?,?,?,?,?,?)`
	m5Exec(t, st, probe, dev, "up", "tcp", "127.0.0.1:1", 1, 1, 1)
	m5Exec(t, st, probe, dev, "down", "tcp", "127.0.0.1:2", 1, 0, 1)
	m5Exec(t, st, probe, dev, "down but disabled", "tcp", "127.0.0.1:3", 0, 0, 1)
	m5Exec(t, st, probe, dev, "unknown", "tcp", "127.0.0.1:4", 1, nil, 1)
	if n, err := st.CountFailingProbes(ctx); err != nil || n != 1 {
		t.Fatalf("CountFailingProbes = %d, %v; want 1", n, err)
	}

	if ok, err := st.HasEnabledChannelType(ctx, "app"); err != nil || ok {
		t.Fatalf("HasEnabledChannelType on an empty table = %v, %v", ok, err)
	}
	channel := `INSERT INTO channels(name, type, config_enc, enabled, created_at) VALUES(?,?,?,?,?)`
	m5Exec(t, st, channel, "phones off", "app", []byte{1}, 0, 1)
	m5Exec(t, st, channel, "chat", "ntfy", []byte{1}, 1, 1)
	if ok, _ := st.HasEnabledChannelType(ctx, "app"); ok {
		t.Fatal("a disabled app channel counted as enabled")
	}
	m5Exec(t, st, channel, "phones", "app", []byte{1}, 1, 1)
	if ok, _ := st.HasEnabledChannelType(ctx, "app"); !ok {
		t.Fatal("the enabled app channel was not found")
	}
}

func TestHubInstanceIDIsStable(t *testing.T) {
	st := openM5Store(t)
	ctx := context.Background()
	first, err := st.HubInstanceID(ctx)
	if err != nil || len(first) != 32 {
		t.Fatalf("HubInstanceID = %q, %v; want 32 hex characters", first, err)
	}
	second, err := st.HubInstanceID(ctx)
	if err != nil || second != first {
		t.Fatalf("second call = %q, %v; want %q", second, err, first)
	}
	if v, ok, _ := st.GetSetting(ctx, "hub.instance_id"); !ok || v != first {
		t.Fatalf("settings row = %q, %v", v, ok)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/store/ -run 'TestMigration5|TestMobile|TestHubInstanceID' -v`
Expected: 编译失败，输出含 `undefined: MobileDevice`、`st.CreateMobileDevice undefined`。

- [ ] **Step 3: 写迁移**

创建 `hub/store/migrations/0005_v05.sql`：

```sql
-- Phase 4: phones paired with the hub. The two token hashes belong to the
-- ovp_mob_ (full) and ovp_wgt_ (summary only) tokens of the device; deleting
-- the row revokes both. channels.type gains the value 'app'; that column has
-- no CHECK constraint, so the channels table is left alone.
CREATE TABLE mobile_devices (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  platform TEXT NOT NULL CHECK (platform IN ('ios','android')),
  app_version TEXT NOT NULL DEFAULT '',
  token_hash TEXT NOT NULL UNIQUE,
  widget_token_hash TEXT NOT NULL UNIQUE,
  push_provider TEXT NOT NULL DEFAULT '' CHECK (push_provider IN ('','apns','fcm')),
  push_token TEXT NOT NULL DEFAULT '',
  push_env TEXT NOT NULL DEFAULT '',
  push_min_severity TEXT NOT NULL DEFAULT 'warning',
  push_privacy TEXT NOT NULL DEFAULT 'full' CHECK (push_privacy IN ('full','generic')),
  last_seen INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
```

迁移执行器按文件名自动发现它（`//go:embed migrations/*.sql`），不需要登记。

- [ ] **Step 4: 写存储方法**

创建 `hub/store/mobile.go`：

```go
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
)

// MaxMobileDevicesPerUser bounds how many phones one user can have paired.
const MaxMobileDevicesPerUser = 20

// ErrMobileDeviceLimit is returned by CreateMobileDevice when the user
// already has MaxMobileDevicesPerUser phones.
var ErrMobileDeviceLimit = errors.New("store: too many mobile devices")

const settingHubInstanceID = "hub.instance_id"

// MobileDevice is one row of mobile_devices. The token hashes are write-only
// and never read back.
type MobileDevice struct {
	ID              int64
	UserID          int64
	Name            string
	Platform        string // ios | android
	AppVersion      string
	PushProvider    string // "" | apns | fcm
	PushToken       string
	PushEnv         string // apns: production | sandbox; "" otherwise
	PushMinSeverity string // info | warning | critical
	PushPrivacy     string // full | generic
	LastSeen        int64
	CreatedAt       int64
}

// MobilePush is the push registration of a phone. An empty Token unregisters.
type MobilePush struct{ Provider, Token, Env, MinSeverity, Privacy string }

// PushTarget is a phone that can receive pushes, with what the app channel
// needs to know about its owner.
type PushTarget struct {
	DeviceID, UserID                           int64
	UserRole, UserLocale                       string
	Provider, Token, Env, MinSeverity, Privacy string
}

// SummaryAlert is the firing alert shown on the phone's widget.
type SummaryAlert struct {
	ID       int64
	Severity string
	Title    string
	FiredAt  int64
}

const mobileCols = `id, user_id, name, platform, app_version, push_provider, push_token, push_env,
	push_min_severity, push_privacy, last_seen, created_at`

func scanMobileDevice(row interface{ Scan(dest ...any) error }) (*MobileDevice, error) {
	var d MobileDevice
	err := row.Scan(&d.ID, &d.UserID, &d.Name, &d.Platform, &d.AppVersion, &d.PushProvider, &d.PushToken, &d.PushEnv,
		&d.PushMinSeverity, &d.PushPrivacy, &d.LastSeen, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// CreateMobileDevice inserts a phone for the user. Only the hashes of its two
// tokens are stored. It returns ErrMobileDeviceLimit when the user already has
// MaxMobileDevicesPerUser phones and ErrConflict on a duplicate hash.
func (s *Store) CreateMobileDevice(ctx context.Context, userID int64, name, platform, appVersion, tokenHash, widgetTokenHash string, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mobile_devices WHERE user_id = ?`, userID).Scan(&n); err != nil {
			return err
		}
		if n >= MaxMobileDevicesPerUser {
			return ErrMobileDeviceLimit
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO mobile_devices
			(user_id, name, platform, app_version, token_hash, widget_token_hash, last_seen, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			userID, name, platform, appVersion, tokenHash, widgetTokenHash, nowMS, nowMS)
		if err != nil {
			return conflictErr(err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// MobileDeviceByTokenHash finds a phone by the hash of its ovp_mob_ token.
func (s *Store) MobileDeviceByTokenHash(ctx context.Context, tokenHash string) (*MobileDevice, error) {
	return scanMobileDevice(s.Reader().QueryRowContext(ctx,
		`SELECT `+mobileCols+` FROM mobile_devices WHERE token_hash = ?`, tokenHash))
}

// MobileDeviceByWidgetTokenHash finds a phone by the hash of its ovp_wgt_ token.
func (s *Store) MobileDeviceByWidgetTokenHash(ctx context.Context, widgetTokenHash string) (*MobileDevice, error) {
	return scanMobileDevice(s.Reader().QueryRowContext(ctx,
		`SELECT `+mobileCols+` FROM mobile_devices WHERE widget_token_hash = ?`, widgetTokenHash))
}

// ListMobileDevices returns the user's phones, oldest first.
func (s *Store) ListMobileDevices(ctx context.Context, userID int64) ([]MobileDevice, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT `+mobileCols+` FROM mobile_devices WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MobileDevice
	for rows.Next() {
		d, err := scanMobileDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// DeleteMobileDevice removes one of the user's phones, which revokes both of
// its tokens. A phone of another user is reported as ErrNotFound.
func (s *Store) DeleteMobileDevice(ctx context.Context, userID, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`DELETE FROM mobile_devices WHERE id = ? AND user_id = ?`, id, userID))
	})
}

// TouchMobileDevice records that the phone was just seen.
func (s *Store) TouchMobileDevice(ctx context.Context, id, nowMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE mobile_devices SET last_seen = ? WHERE id = ?`, nowMS, id)
		return err
	})
}

// SetMobilePush stores the push registration of a phone. A non-empty token is
// first taken away from every other row, so one physical phone is never
// pushed to twice. An empty token unregisters but keeps the preferences.
func (s *Store) SetMobilePush(ctx context.Context, id int64, p MobilePush) error {
	if p.Token == "" {
		p.Provider, p.Env = "", ""
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		if p.Token != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE mobile_devices
				SET push_provider = '', push_token = '', push_env = ''
				WHERE push_token = ? AND id <> ?`, p.Token, id); err != nil {
				return err
			}
		}
		return affectedOrNotFound(tx.ExecContext(ctx, `UPDATE mobile_devices
			SET push_provider = ?, push_token = ?, push_env = ?, push_min_severity = ?, push_privacy = ?
			WHERE id = ?`, p.Provider, p.Token, p.Env, p.MinSeverity, p.Privacy, id))
	})
}

// ClearMobilePush drops a push token the relay reported as invalid.
func (s *Store) ClearMobilePush(ctx context.Context, provider, token string) error {
	if token == "" {
		return nil
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE mobile_devices
			SET push_provider = '', push_token = '', push_env = ''
			WHERE push_provider = ? AND push_token = ?`, provider, token)
		return err
	})
}

// ListPushTargets returns the phones with a push registration whose owner is
// not disabled. An empty userIDs means every user.
func (s *Store) ListPushTargets(ctx context.Context, userIDs []int64) ([]PushTarget, error) {
	query := `SELECT m.id, m.user_id, u.role, u.locale, m.push_provider, m.push_token, m.push_env,
			m.push_min_severity, m.push_privacy
		FROM mobile_devices m JOIN users u ON u.id = m.user_id
		WHERE m.push_token <> '' AND m.push_provider <> '' AND u.disabled = 0`
	var args []any
	if len(userIDs) > 0 {
		query += ` AND m.user_id IN (?` + strings.Repeat(`,?`, len(userIDs)-1) + `)`
		for _, id := range userIDs {
			args = append(args, id)
		}
	}
	rows, err := s.Reader().QueryContext(ctx, query+` ORDER BY m.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PushTarget
	for rows.Next() {
		var t PushTarget
		if err := rows.Scan(&t.DeviceID, &t.UserID, &t.UserRole, &t.UserLocale, &t.Provider, &t.Token, &t.Env,
			&t.MinSeverity, &t.Privacy); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// MobileAlertSummary returns the number of firing alerts and the one a widget
// should show: the highest severity, then the most recently fired.
func (s *Store) MobileAlertSummary(ctx context.Context) (firing int, top *SummaryAlert, err error) {
	if err := s.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM alerts WHERE resolved_at IS NULL`).Scan(&firing); err != nil {
		return 0, nil, err
	}
	if firing == 0 {
		return 0, nil, nil
	}
	var a SummaryAlert
	err = s.Reader().QueryRowContext(ctx, `SELECT id, severity, title, fired_at FROM alerts
		WHERE resolved_at IS NULL
		ORDER BY CASE severity WHEN 'critical' THEN 3 WHEN 'warning' THEN 2 ELSE 1 END DESC, fired_at DESC, id DESC
		LIMIT 1`).Scan(&a.ID, &a.Severity, &a.Title, &a.FiredAt)
	if errors.Is(err, sql.ErrNoRows) { // resolved between the two queries
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	return firing, &a, nil
}

// CountFailingProbes returns how many enabled probes failed their last check.
func (s *Store) CountFailingProbes(ctx context.Context) (int, error) {
	var n int
	err := s.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM probes WHERE enabled = 1 AND last_ok = 0`).Scan(&n)
	return n, err
}

// HasEnabledChannelType reports whether an enabled channel of the type exists.
func (s *Store) HasEnabledChannelType(ctx context.Context, typ string) (bool, error) {
	var n int
	err := s.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM channels WHERE type = ? AND enabled = 1`, typ).Scan(&n)
	return n > 0, err
}

// HubInstanceID returns the random identifier of this hub installation,
// creating it on first use. Pushes carry it so the app can tell which of its
// hubs an alert came from; it says nothing about the hub itself.
func (s *Store) HubInstanceID(ctx context.Context) (string, error) {
	if v, ok, err := s.GetSetting(ctx, settingHubInstanceID); err != nil || ok {
		return v, err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	candidate := hex.EncodeToString(raw)
	var id string
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO settings(key, value) VALUES (?, ?)`, settingHubInstanceID, candidate); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, settingHubInstanceID).Scan(&id)
	})
	return id, err
}
```

- [ ] **Step 5: 运行，确认通过**

Run: `go test -tags nowebui ./hub/store/ -run 'TestMigration5|TestMobile|TestHubInstanceID' -v`
Expected: 7 个测试全部 `PASS`，末行 `ok  	github.com/tsix2019/omniviewplus/hub/store`。

Run: `go test -tags nowebui ./hub/store/`
Expected: `ok`。如果已有测试断言「最新迁移版本为 4」，把期望值改为 5。

- [ ] **Step 6: 提交**

```bash
git add hub/store/migrations/0005_v05.sql hub/store/mobile.go hub/store/mobile_test.go
git commit -m "feat(store): add migration 5 and mobile device storage"
```

---

### Task 2: 手机令牌与小组件令牌的签发和认证

**Files:**
- Create: `hub/auth/mobile.go`
- Modify: `hub/auth/service.go`（整函数替换 `AuthenticateToken`）
- Create: `hub/api/authsvc.go`
- Test: `hub/auth/mobile_test.go`、`hub/api/authsvc_test.go`

**Interfaces:**
- Consumes:
  - 任务 1（`hub/store`）：`CreateMobileDevice(ctx, userID int64, name, platform, appVersion, tokenHash, widgetTokenHash string, nowMS int64) (int64, error)`、`MobileDeviceByTokenHash(ctx, hash) (*MobileDevice, error)`、`MobileDeviceByWidgetTokenHash(ctx, hash) (*MobileDevice, error)`、`TouchMobileDevice(ctx, id, nowMS int64) error`、`DeleteMobileDevice(ctx, userID, id int64) error`、`MaxMobileDevicesPerUser`、`ErrMobileDeviceLimit`、`type MobileDevice`。
  - 第 1 期计划 3：`ingest.NewToken(prefix string) (plain, hash string)`、`ingest.HashToken(plain string) string`、`store.Open`、`store.ErrNotFound`、`store.ErrConflict`、`(*Store).CreateUser`、`UserByID`、`UpdateUserAdmin`；`secret.Open(dir, masterKey string) (*secret.Box, error)`。
  - 第 1 期计划 4（`hub/auth`）：`type Service struct{ HashCost int; Limiter *Limiter; st *store.Store; box *secret.Box; clk clock.Clock; … }`、`NewService`、`(*Service).principalOf(u *store.User) Principal`、`tokenTouchEvery`（1 分钟）、`APITokenPrefix`、`ErrUnauthenticated`、`type Authenticated struct{ Principal Principal; User *store.User; SessionID string; RenewedUntil time.Time }`、`type Principal struct{ UserID int64; Username string; Role Role; ViaToken, ReadOnly bool }`、`RoleOperator`、`(*Service).Authenticate(r *http.Request)`、`(*Service).CheckLogin(ctx, username, password, code, ip string) (*store.User, error)`、`LoginMaxFailures`（5）。
  - 第 1 期计划 4（`hub/api`）：`Server` 的未导出字段 `auth *auth.Service`、未导出方法 `fireSecurity(title, body string)`、未导出函数 `writeError(w, r, err)`；`(*Server).OnSecurity`、`HandlePublic`、`Error`；`hubtest.New`、`Do`、`DoRaw`、`hubtest.Anonymous`、`hubtest.Password`。
- Produces:

```go
// hub/auth
const MobileTokenPrefix = "ovp_mob_"
const WidgetTokenPrefix = "ovp_wgt_"
type MobileTokens struct{ DeviceID int64; Token, WidgetToken string }
func (s *Service) IssueMobile(ctx context.Context, userID int64, name, platform, appVersion string) (*MobileTokens, error)
func (s *Service) AuthenticateMobile(ctx context.Context, plain string) (*Authenticated, *store.MobileDevice, error)
func BearerToken(r *http.Request) string
// AuthenticateToken now also accepts ovp_mob_ tokens (never ovp_wgt_).

// hub/api
func (s *Server) Auth() *auth.Service
func (s *Server) FireSecurity(title, body string)
func WriteError(w http.ResponseWriter, r *http.Request, err error)
```

**行为要点**

- `IssueMobile` 生成两个令牌（各为「前缀 + 43 个 base64url 字符」），库里只存 `ingest.HashToken` 的结果，明文只在返回值里。超过每用户上限时原样返回 `store.ErrMobileDeviceLimit`。
- `AuthenticateMobile` 接受两种前缀：`ovp_mob_` 得到 `ViaToken=true, ReadOnly=false` 的所属用户主体；`ovp_wgt_` 得到 `ViaToken=true, ReadOnly=true` 的主体（只有摘要接口会调用它来认小组件令牌）。设备不存在（已吊销）、用户不存在或被禁用都返回 `ErrUnauthenticated`。距上次 `last_seen` 满 1 分钟（`tokenTouchEvery`）才写一次 `last_seen`。
- 通用 Bearer 认证链 `AuthenticateToken` 只多认 `ovp_mob_`；`ovp_wgt_` 落到原来的分支，因前缀不是 `ovp_pat_` 而得到 `ErrUnauthenticated`——这就是「小组件令牌在其他任何路由上都无效」的来源。
- `api.Server.Auth()` 返回服务器内部那一个 `auth.Service`，手机登录因此与 `POST /api/v1/auth/login` 共用同一份失败计数与锁定。`FireSecurity` 把安全事件交给 `OnSecurity` 注册的接收者（serve 里是通知分发器）。`WriteError` 与 `Handle` 渲染错误的方式完全相同，供 `HandlePublic` 注册的处理器使用。

- [ ] **Step 1: 写失败的测试（`hub/auth`）**

创建 `hub/auth/mobile_test.go`：

```go
package auth

import (
	"context"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type mobileFixture struct {
	svc *Service
	st  *store.Store
	clk *clock.Fake
	uid int64
}

func newMobileFixture(t *testing.T) *mobileFixture {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := store.Open(ctx, filepath.Join(dir, "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	box, err := secret.Open(dir, "")
	if err != nil {
		t.Fatalf("open secret box: %v", err)
	}
	uid, err := st.CreateUser(ctx, "pat", "x", "operator", false, 1)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	return &mobileFixture{svc: NewService(st, box, clk), st: st, clk: clk, uid: uid}
}

func TestIssueMobileStoresOnlyHashes(t *testing.T) {
	f := newMobileFixture(t)
	ctx := context.Background()
	toks, err := f.svc.IssueMobile(ctx, f.uid, "Pixel 9", "android", "0.5.0")
	if err != nil {
		t.Fatalf("IssueMobile: %v", err)
	}
	if !strings.HasPrefix(toks.Token, MobileTokenPrefix) || len(toks.Token) != len(MobileTokenPrefix)+43 {
		t.Fatalf("token = %q", toks.Token)
	}
	if !strings.HasPrefix(toks.WidgetToken, WidgetTokenPrefix) || len(toks.WidgetToken) != len(WidgetTokenPrefix)+43 {
		t.Fatalf("widget token = %q", toks.WidgetToken)
	}
	if toks.Token[len(MobileTokenPrefix):] == toks.WidgetToken[len(WidgetTokenPrefix):] {
		t.Fatal("the two tokens share their random part")
	}
	var tokHash, wgtHash string
	if err := f.st.Reader().QueryRowContext(ctx,
		`SELECT token_hash, widget_token_hash FROM mobile_devices WHERE id = ?`, toks.DeviceID).Scan(&tokHash, &wgtHash); err != nil {
		t.Fatal(err)
	}
	if tokHash != ingest.HashToken(toks.Token) || wgtHash != ingest.HashToken(toks.WidgetToken) {
		t.Fatalf("stored hashes %q, %q do not match the tokens", tokHash, wgtHash)
	}
	if strings.Contains(tokHash+wgtHash, "ovp_") {
		t.Fatal("a plaintext token reached the database")
	}
}

func TestMobileTokenActsAsTheUser(t *testing.T) {
	f := newMobileFixture(t)
	ctx := context.Background()
	toks, err := f.svc.IssueMobile(ctx, f.uid, "iPhone", "ios", "")
	if err != nil {
		t.Fatal(err)
	}

	a, err := f.svc.AuthenticateToken(ctx, toks.Token)
	if err != nil {
		t.Fatalf("AuthenticateToken(phone token): %v", err)
	}
	want := Principal{UserID: f.uid, Username: "pat", Role: RoleOperator, ViaToken: true}
	if a.Principal != want || a.User == nil || a.User.ID != f.uid || a.SessionID != "" {
		t.Fatalf("principal = %+v; want %+v", a.Principal, want)
	}

	req := httptest.NewRequest("GET", "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+toks.Token)
	if a, err := f.svc.Authenticate(req); err != nil || a.Principal.UserID != f.uid {
		t.Fatalf("Authenticate(Bearer phone token) = %+v, %v", a, err)
	}

	// The widget token is not a general credential.
	if _, err := f.svc.AuthenticateToken(ctx, toks.WidgetToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("AuthenticateToken(widget token) err = %v; want ErrUnauthenticated", err)
	}
	wa, dev, err := f.svc.AuthenticateMobile(ctx, toks.WidgetToken)
	if err != nil || !wa.Principal.ReadOnly || !wa.Principal.ViaToken || dev.ID != toks.DeviceID {
		t.Fatalf("AuthenticateMobile(widget) = %+v, %+v, %v", wa, dev, err)
	}
	ma, dev, err := f.svc.AuthenticateMobile(ctx, toks.Token)
	if err != nil || ma.Principal.ReadOnly || dev.ID != toks.DeviceID || dev.Platform != "ios" {
		t.Fatalf("AuthenticateMobile(phone) = %+v, %+v, %v", ma, dev, err)
	}

	for _, bad := range []string{"", "ovp_pat_x", MobileTokenPrefix + strings.Repeat("A", 43), WidgetTokenPrefix + strings.Repeat("B", 43)} {
		if _, _, err := f.svc.AuthenticateMobile(ctx, bad); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("AuthenticateMobile(%q) err = %v; want ErrUnauthenticated", bad, err)
		}
	}
}

func TestMobileTokensDieWithTheDeviceAndTheUser(t *testing.T) {
	f := newMobileFixture(t)
	ctx := context.Background()
	toks, err := f.svc.IssueMobile(ctx, f.uid, "a", "android", "")
	if err != nil {
		t.Fatal(err)
	}

	disabled, enabled := true, false
	if err := f.st.UpdateUserAdmin(ctx, f.uid, nil, &disabled); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{toks.Token, toks.WidgetToken} {
		if _, _, err := f.svc.AuthenticateMobile(ctx, tok); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("disabled user, %s…: err = %v", tok[:8], err)
		}
	}
	if err := f.st.UpdateUserAdmin(ctx, f.uid, nil, &enabled); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.AuthenticateMobile(ctx, toks.Token); err != nil {
		t.Fatalf("re-enabled user: %v", err)
	}

	if err := f.st.DeleteMobileDevice(ctx, f.uid, toks.DeviceID); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{toks.Token, toks.WidgetToken} {
		if _, _, err := f.svc.AuthenticateMobile(ctx, tok); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("revoked device, %s…: err = %v", tok[:8], err)
		}
	}
}

func TestMobileTokenTouchesLastSeenOncePerMinute(t *testing.T) {
	f := newMobileFixture(t)
	ctx := context.Background()
	start := f.clk.Now().UnixMilli()
	toks, err := f.svc.IssueMobile(ctx, f.uid, "a", "android", "")
	if err != nil {
		t.Fatal(err)
	}
	lastSeen := func() int64 {
		d, err := f.st.MobileDeviceByTokenHash(ctx, ingest.HashToken(toks.Token))
		if err != nil {
			t.Fatal(err)
		}
		return d.LastSeen
	}

	f.clk.Advance(30 * time.Second)
	if _, _, err := f.svc.AuthenticateMobile(ctx, toks.Token); err != nil {
		t.Fatal(err)
	}
	if got := lastSeen(); got != start {
		t.Fatalf("last_seen = %d after 30 s; want unchanged %d", got, start)
	}
	f.clk.Advance(31 * time.Second)
	if _, _, err := f.svc.AuthenticateMobile(ctx, toks.WidgetToken); err != nil {
		t.Fatal(err)
	}
	if got, now := lastSeen(), f.clk.Now().UnixMilli(); got != now {
		t.Fatalf("last_seen = %d after 61 s; want %d", got, now)
	}
}

func TestIssueMobileHonoursTheDeviceLimit(t *testing.T) {
	f := newMobileFixture(t)
	ctx := context.Background()
	for i := 0; i < store.MaxMobileDevicesPerUser; i++ {
		if _, err := f.svc.IssueMobile(ctx, f.uid, "p", "android", ""); err != nil {
			t.Fatalf("phone %d: %v", i, err)
		}
	}
	if _, err := f.svc.IssueMobile(ctx, f.uid, "p", "android", ""); !errors.Is(err, store.ErrMobileDeviceLimit) {
		t.Fatalf("err = %v; want store.ErrMobileDeviceLimit", err)
	}
}

func TestBearerToken(t *testing.T) {
	for header, want := range map[string]string{
		"":                     "",
		"Bearer ovp_mob_abc":   "ovp_mob_abc",
		"bearer  ovp_wgt_abc ": "ovp_wgt_abc",
		"Basic dXNlcjpwYXNz":   "",
		"Bearer":               "",
		"Token ovp_mob_abc":    "",
	} {
		req := httptest.NewRequest("GET", "/", nil)
		if header != "" {
			req.Header.Set("Authorization", header)
		}
		if got := BearerToken(req); got != want {
			t.Errorf("BearerToken(%q) = %q; want %q", header, got, want)
		}
	}
}
```

- [ ] **Step 2: 写失败的测试（`hub/api`）**

创建 `hub/api/authsvc_test.go`（外部测试包：`hub/hubtest` 导入了 `hub/api`，包内测试再导入它会形成循环）：

```go
package api_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestAuthIsTheServersOwnService(t *testing.T) {
	e := hubtest.New(t)
	a := e.Server.Auth()
	if a == nil || a != e.Server.Auth() {
		t.Fatal("Auth() must return the same non-nil service every time")
	}
	// Failures recorded through Auth() lock the web login too: one limiter.
	for i := 0; i < auth.LoginMaxFailures; i++ {
		if _, err := a.CheckLogin(context.Background(), "viewer", "wrong password", "", "192.0.2.1"); err == nil {
			t.Fatal("wrong password accepted")
		}
	}
	resp := e.Do(hubtest.Anonymous, "POST", "/api/v1/auth/login",
		map[string]string{"username": "viewer", "password": hubtest.Password})
	if resp.Status != http.StatusTooManyRequests || resp.ErrorCode() != "locked" {
		t.Fatalf("web login after %d failures through Auth(): %d %q", auth.LoginMaxFailures, resp.Status, resp.ErrorCode())
	}
}

func TestFireSecurityReachesTheReceiver(t *testing.T) {
	e := hubtest.New(t)
	var got []string
	e.Server.OnSecurity(func(title, body string) { got = append(got, title+"|"+body) })
	e.Server.FireSecurity("t", "b")
	if len(got) != 1 || got[0] != "t|b" {
		t.Fatalf("received %v", got)
	}
}

func TestWriteErrorMatchesHandle(t *testing.T) {
	e := hubtest.New(t)
	cases := map[string]struct {
		err    error
		status int
		code   string
	}{
		"/api/v1/test/teapot":   {api.Error(http.StatusTeapot, "teapot", "short and stout"), http.StatusTeapot, "teapot"},
		"/api/v1/test/notfound": {store.ErrNotFound, http.StatusNotFound, "not_found"},
		"/api/v1/test/conflict": {store.ErrConflict, http.StatusConflict, "conflict"},
		"/api/v1/test/boom":     {errors.New("boom"), http.StatusInternalServerError, "internal"},
	}
	for path, c := range cases {
		err := c.err
		e.Server.HandlePublic("GET "+path, func(w http.ResponseWriter, r *http.Request) { api.WriteError(w, r, err) })
	}
	for path, c := range cases {
		resp := e.DoRaw(hubtest.Anonymous, "GET", path, nil)
		if resp.Status != c.status || resp.ErrorCode() != c.code {
			t.Errorf("%s: %d %q; want %d %q", path, resp.Status, resp.ErrorCode(), c.status, c.code)
		}
	}
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test -tags nowebui ./hub/auth/ ./hub/api/ -run 'Mobile|BearerToken|TestAuthIsTheServersOwnService|TestFireSecurity|TestWriteErrorMatchesHandle'`
Expected: 两个包都编译失败，输出含 `undefined: MobileTokenPrefix`、`f.svc.IssueMobile undefined`、`e.Server.Auth undefined`、`undefined: api.WriteError`。

- [ ] **Step 4: 写 `hub/auth/mobile.go`**

```go
package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

const (
	// MobileTokenPrefix starts the token of a paired phone. It acts as the
	// phone's user, like an API token with the write scope.
	MobileTokenPrefix = "ovp_mob_"
	// WidgetTokenPrefix starts the read-only token the phone's home screen
	// widgets use. Only GET /api/v1/mobile/summary accepts it.
	WidgetTokenPrefix = "ovp_wgt_"
)

// MobileTokens are the plaintext tokens of a newly paired phone. They are
// returned once and never stored.
type MobileTokens struct {
	DeviceID    int64
	Token       string
	WidgetToken string
}

// IssueMobile registers a phone for the user and returns its two tokens.
// Only the hashes reach the database. It returns store.ErrMobileDeviceLimit
// when the user has too many phones.
func (s *Service) IssueMobile(ctx context.Context, userID int64, name, platform, appVersion string) (*MobileTokens, error) {
	tok, tokHash := ingest.NewToken(MobileTokenPrefix)
	wgt, wgtHash := ingest.NewToken(WidgetTokenPrefix)
	id, err := s.st.CreateMobileDevice(ctx, userID, name, platform, appVersion, tokHash, wgtHash, s.clk.Now().UnixMilli())
	if err != nil {
		return nil, err
	}
	return &MobileTokens{DeviceID: id, Token: tok, WidgetToken: wgt}, nil
}

// AuthenticateMobile resolves a phone token (ovp_mob_) or a widget token
// (ovp_wgt_) and returns the caller and the phone. A widget token yields a
// read-only principal. Revoked phones and disabled users get
// ErrUnauthenticated.
func (s *Service) AuthenticateMobile(ctx context.Context, plain string) (*Authenticated, *store.MobileDevice, error) {
	lookup := s.st.MobileDeviceByTokenHash
	widget := false
	switch {
	case strings.HasPrefix(plain, MobileTokenPrefix):
	case strings.HasPrefix(plain, WidgetTokenPrefix):
		lookup, widget = s.st.MobileDeviceByWidgetTokenHash, true
	default:
		return nil, nil, ErrUnauthenticated
	}
	dev, err := lookup(ctx, ingest.HashToken(plain))
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, nil, err
	}
	u, err := s.st.UserByID(ctx, dev.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, nil, err
	}
	if u.Disabled {
		return nil, nil, ErrUnauthenticated
	}
	now := s.clk.Now()
	if now.Sub(time.UnixMilli(dev.LastSeen)) >= tokenTouchEvery {
		if err := s.st.TouchMobileDevice(ctx, dev.ID, now.UnixMilli()); err == nil {
			dev.LastSeen = now.UnixMilli()
		}
	}
	p := s.principalOf(u)
	p.ViaToken = true
	p.ReadOnly = widget
	return &Authenticated{Principal: p, User: u}, dev, nil
}

// BearerToken returns the token of an "Authorization: Bearer <token>"
// header, or "" when there is none.
func BearerToken(r *http.Request) string {
	scheme, tok, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return ""
	}
	return strings.TrimSpace(tok)
}
```

- [ ] **Step 5: 替换 `AuthenticateToken`**

在 `hub/auth/service.go` 里把整个 `AuthenticateToken` 函数替换为下面的版本（只在开头加了手机令牌的分流，其余与第 1 期计划 4 相同；若任务 0 发现该函数已被别的计划改过，把那些改动保留在分流之后的部分）：

```go
// AuthenticateToken resolves a personal API token (ovp_pat_) or the token
// of a paired phone (ovp_mob_). Widget tokens (ovp_wgt_) are rejected here:
// only the mobile summary route accepts them, through AuthenticateMobile.
func (s *Service) AuthenticateToken(ctx context.Context, plain string) (*Authenticated, error) {
	if strings.HasPrefix(plain, MobileTokenPrefix) {
		a, _, err := s.AuthenticateMobile(ctx, plain)
		return a, err
	}
	if !strings.HasPrefix(plain, APITokenPrefix) {
		return nil, ErrUnauthenticated
	}
	tok, err := s.st.APITokenByHash(ctx, ingest.HashToken(plain))
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	now := s.clk.Now()
	if tok.ExpiresAt != nil && *tok.ExpiresAt <= now.UnixMilli() {
		return nil, ErrUnauthenticated
	}
	u, err := s.st.UserByID(ctx, tok.UserID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, err
	}
	if u.Disabled {
		return nil, ErrUnauthenticated
	}
	if tok.LastUsedAt == nil || now.Sub(time.UnixMilli(*tok.LastUsedAt)) >= tokenTouchEvery {
		_ = s.st.TouchAPIToken(ctx, tok.ID, now.UnixMilli())
	}
	p := s.principalOf(u)
	p.ViaToken = true
	p.ReadOnly = tok.Scope == "read"
	return &Authenticated{Principal: p, User: u}, nil
}
```

- [ ] **Step 6: 写 `hub/api/authsvc.go`**

```go
package api

import (
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// Auth returns the server's authentication service. Packages that register
// their own sign-in routes (the phone app) use it so that every sign-in path
// shares one failure counter and lockout.
func (s *Server) Auth() *auth.Service { return s.auth }

// FireSecurity hands a security event to the receiver registered with
// OnSecurity (the notification dispatcher in ovp-hub serve).
func (s *Server) FireSecurity(title, body string) { s.fireSecurity(title, body) }

// WriteError renders err exactly like Handle does: values built with Error
// as given, store.ErrNotFound and store.ErrConflict as 404 and 409, anything
// else as 500 "internal" with the details in the log only. Handlers
// registered with HandlePublic use it.
func WriteError(w http.ResponseWriter, r *http.Request, err error) { writeError(w, r, err) }
```

- [ ] **Step 7: 运行，确认通过**

Run: `go test -tags nowebui ./hub/auth/ ./hub/api/ -run 'Mobile|BearerToken|TestAuthIsTheServersOwnService|TestFireSecurity|TestWriteErrorMatchesHandle' -v`
Expected: `TestIssueMobileStoresOnlyHashes`、`TestMobileTokenActsAsTheUser`、`TestMobileTokensDieWithTheDeviceAndTheUser`、`TestMobileTokenTouchesLastSeenOncePerMinute`、`TestIssueMobileHonoursTheDeviceLimit`、`TestBearerToken`、`TestAuthIsTheServersOwnService`、`TestFireSecurityReachesTheReceiver`、`TestWriteErrorMatchesHandle` 全部 `PASS`。

Run: `go test -tags nowebui ./hub/...`
Expected: 全部 `ok`（第 1 期的 API 令牌测试不受影响）。

- [ ] **Step 8: 提交**

```bash
git add hub/auth/mobile.go hub/auth/mobile_test.go hub/auth/service.go hub/api/authsvc.go hub/api/authsvc_test.go
git commit -m "feat(auth): issue and authenticate phone and widget tokens"
```

---

### Task 3: OpenAPI 片段

**Files:**
- Modify: `proto/openapi.yaml`（追加路径、结构与标签；渠道类型枚举加 `app`）

**Interfaces:**
- Consumes: 第 1 期计划 4 的文件约定（OpenAPI 3.0.3；每个操作有唯一 `operationId` 和 `default` 错误响应；需要登录的操作写 `x-min-role`，公开操作写 `security: []` 且不写 `x-min-role`；属性名 snake_case；时间为 Unix 毫秒；可空写 `nullable: true`；列表为 `{items, next_cursor}`）；共享组件 `#/components/responses/Error`、`#/components/parameters/Id`、`#/components/schemas/Role`；第 1 期计划 5 与第 2 期在 `Channel.type`、`ChannelInput.type` 上的 `enum: [feishu, …]`。
- Produces: 下表 8 条路由与 15 个结构（任务 5–7 的处理器按它们返回；App 计划用 `openapi-typescript` 生成类型）。

| 方法与路径 | operationId | 凭据 | 成功 |
|---|---|---|---|
| `POST /api/v1/mobile/pair/start` | `startMobilePairing` | viewer，Cookie 会话 | 200 `MobilePairStart` |
| `POST /api/v1/mobile/pair/complete` | `completeMobilePairing` | 公开 | 200 `MobileSession` |
| `POST /api/v1/mobile/login` | `mobileLogin` | 公开 | 200 `MobileSession` |
| `PUT /api/v1/mobile/push` | `setMobilePush` | viewer，仅手机令牌 | 200 `MobilePushStatus` |
| `GET /api/v1/mobile/summary` | `getMobileSummary` | 公开登记，路由自行要求手机令牌或小组件令牌 | 200 `MobileSummary` |
| `DELETE /api/v1/mobile/self` | `signOutMobile` | viewer，仅手机令牌 | 204 |
| `GET /api/v1/me/mobile-devices` | `listMyMobileDevices` | viewer | 200 `MobileDeviceList` |
| `DELETE /api/v1/me/mobile-devices/{id}` | `revokeMyMobileDevice` | viewer，Cookie 会话 | 204 |

结构：`MobilePairStart`、`MobilePairCompleteRequest`、`MobileLoginRequest`、`MobileSession`、`MobileUser`、`MobileHubInfo`、`MobilePushRequest`、`MobilePushStatus`、`MobileSummary`、`MobileSummaryCounts`、`MobileSummaryDevice`、`MobileSummaryAlert`、`MobileDevice`、`MobileDeviceList`、`AppChannelConfig`。

- [ ] **Step 1: 追加标签**

在顶层 `tags:` 列表末尾追加一项（缩进与已有各项相同）：

```yaml
  - name: mobile
    description: Phone app pairing, sign-in, push registration and widget summary.
```

- [ ] **Step 2: 追加路径**

在顶层 `paths:` 映射末尾追加（缩进 2 个空格）：

```yaml
  /api/v1/mobile/pair/start:
    post:
      tags: [mobile]
      operationId: startMobilePairing
      summary: Start pairing a phone
      description: |
        Returns a one-time pairing code and the payload of the QR code the panel shows.
        The code has 8 digits, is valid for 5 minutes, is kept in memory only and works once;
        starting again replaces the caller's previous code.
        Needs a cookie session: API tokens and phone tokens get 403 `session_required`.
        Send `Content-Type: application/json` (an empty object as body is fine).
      x-min-role: viewer
      responses:
        "200":
          description: A new pairing code.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/MobilePairStart" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/mobile/pair/complete:
    post:
      tags: [mobile]
      operationId: completeMobilePairing
      summary: Exchange a pairing code for the phone's tokens
      description: |
        Public. At most 10 requests per minute per client address, otherwise 429 `rate_limited`
        with `Retry-After` (seconds).
        Errors: 400 `bad_request`; 401 `invalid_pair_code` (wrong, expired, already used, or voided
        because 5 wrong codes were tried while it was open); 403 `password_change_required`;
        409 `too_many_devices` (the user already has 20 phones).
        The tokens appear only in this response (`Cache-Control: no-store`).
      security: []
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/MobilePairCompleteRequest" }
      responses:
        "200":
          description: The phone is paired.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/MobileSession" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/mobile/login:
    post:
      tags: [mobile]
      operationId: mobileLogin
      summary: Sign a phone in with user name and password
      description: |
        Public. Uses the same failure counter and lockout as `POST /api/v1/auth/login` and creates
        no cookie session. Errors: 400 `bad_request`; 401 `invalid_credentials`, `totp_required`,
        `invalid_totp`; 429 `locked` with `Retry-After` (seconds); 403 `password_login_disabled`
        (password sign-in is limited to administrators; pair with a QR code instead) and
        `password_change_required`; 409 `too_many_devices`.
      security: []
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/MobileLoginRequest" }
      responses:
        "200":
          description: The phone is signed in.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/MobileSession" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/mobile/push:
    put:
      tags: [mobile]
      operationId: setMobilePush
      summary: Register or unregister the phone for push notifications
      description: |
        Only with the phone token (`Authorization: Bearer ovp_mob_…`); other credentials get
        403 `mobile_token_required`. An empty `token` unregisters and keeps the preferences.
        Registering a push token that another phone row holds moves it to this phone.
      x-min-role: viewer
      requestBody:
        required: true
        content:
          application/json:
            schema: { $ref: "#/components/schemas/MobilePushRequest" }
      responses:
        "200":
          description: The stored registration.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/MobilePushStatus" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/mobile/summary:
    get:
      tags: [mobile]
      operationId: getMobileSummary
      summary: Compact status for widgets
      description: |
        Send `Authorization: Bearer ovp_mob_…` or `Bearer ovp_wgt_…`. The route checks the token
        itself, so it carries no generic security requirement here; any other credential (API
        token, cookie session, none) gets 401 `unauthorized`. 403 `password_change_required` when
        the user must change the password first. The body is at most 4 KiB; the hub caches it
        for 10 seconds.
      security: []
      parameters:
        - name: devices
          in: query
          required: false
          description: Up to 4 comma-separated device ids whose CPU, memory and disk to include, e.g. `1,2`.
          schema: { type: string, pattern: "^[0-9]+(,[0-9]+){0,3}$" }
      responses:
        "200":
          description: The summary.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/MobileSummary" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/mobile/self:
    delete:
      tags: [mobile]
      operationId: signOutMobile
      summary: Sign this phone out (revokes its phone and widget tokens)
      description: Only with the phone token; other credentials get 403 `mobile_token_required`.
      x-min-role: viewer
      responses:
        "204":
          description: The phone is removed.
        default: { $ref: "#/components/responses/Error" }

  /api/v1/me/mobile-devices:
    get:
      tags: [mobile]
      operationId: listMyMobileDevices
      summary: The caller's paired phones
      x-min-role: viewer
      responses:
        "200":
          description: Every phone of the caller, oldest first. Not paginated; next_cursor is always null.
          content:
            application/json:
              schema: { $ref: "#/components/schemas/MobileDeviceList" }
        default: { $ref: "#/components/responses/Error" }

  /api/v1/me/mobile-devices/{id}:
    delete:
      tags: [mobile]
      operationId: revokeMyMobileDevice
      summary: Revoke one of the caller's phones
      description: |
        Both tokens of the phone stop working at once. Needs a cookie session (403
        `session_required` with a token). A phone of another user answers 404 `not_found`.
      x-min-role: viewer
      parameters:
        - $ref: "#/components/parameters/Id"
      responses:
        "204":
          description: Revoked.
        default: { $ref: "#/components/responses/Error" }
```

- [ ] **Step 3: 追加结构**

在 `components.schemas` 映射末尾追加（缩进 4 个空格）：

```yaml
    MobilePairStart:
      type: object
      required: [code, expires_at, qr, hub_url]
      properties:
        code: { type: string, pattern: "^[0-9]{8}$", description: The pairing code; show it as two groups of four. }
        expires_at: { type: integer, format: int64 }
        qr:
          type: string
          description: "Text of the QR code: ovp://pair?u=<url-encoded hub address>&c=<code>."
        hub_url: { type: string, description: The hub address in the QR code (public_url, or the address the panel was opened with). }

    MobilePairCompleteRequest:
      type: object
      additionalProperties: false
      required: [code, name, platform]
      properties:
        code: { type: string, description: The 8-digit code; spaces and dashes are ignored. }
        name: { type: string, minLength: 1, maxLength: 64, description: "Shown in the panel, e.g. \"iPhone 17\"." }
        platform: { type: string, enum: [ios, android] }
        app_version: { type: string, maxLength: 32 }

    MobileLoginRequest:
      type: object
      additionalProperties: false
      required: [username, password, name, platform]
      properties:
        username: { type: string }
        password: { type: string }
        totp: { type: string, description: TOTP or recovery code; required when the user has two-step verification. }
        name: { type: string, minLength: 1, maxLength: 64 }
        platform: { type: string, enum: [ios, android] }
        app_version: { type: string, maxLength: 32 }

    MobileSession:
      type: object
      required: [token, widget_token, device_id, user, hub]
      properties:
        token: { type: string, pattern: "^ovp_mob_[A-Za-z0-9_-]{43}$", description: Acts as the user. Store it in secure storage. }
        widget_token: { type: string, pattern: "^ovp_wgt_[A-Za-z0-9_-]{43}$", description: Only opens GET /api/v1/mobile/summary. }
        device_id: { type: integer, format: int64 }
        user: { $ref: "#/components/schemas/MobileUser" }
        hub: { $ref: "#/components/schemas/MobileHubInfo" }

    MobileUser:
      type: object
      required: [id, username, role]
      properties:
        id: { type: integer, format: int64 }
        username: { type: string }
        role: { $ref: "#/components/schemas/Role" }

    MobileHubInfo:
      type: object
      required: [id, name, version, push_available]
      properties:
        id: { type: string, description: Random instance id of this hub (32 hex digits). Pushes carry it as data.hub. }
        name: { type: string, description: Host name of public_url, else the host name of the hub machine. }
        version: { type: string }
        push_available: { type: boolean, description: True while an enabled notification channel of type app exists. }

    MobilePushRequest:
      type: object
      additionalProperties: false
      required: [provider, token, min_severity, privacy]
      properties:
        provider: { type: string, enum: ["", apns, fcm], description: Ignored when token is empty. }
        token: { type: string, maxLength: 4096, description: "Native push token: APNs device token in hex, or FCM registration token. Empty unregisters." }
        env: { type: string, enum: ["", production, sandbox], description: Required for apns; ignored for fcm. }
        min_severity: { type: string, enum: [info, warning, critical] }
        privacy: { type: string, enum: [full, generic], description: "generic: pushes say only \"OmniViewPlus\" / a fixed text and carry the alert id." }

    MobilePushStatus:
      type: object
      required: [registered, push_available]
      properties:
        registered: { type: boolean }
        push_available: { type: boolean, description: Same as MobileHubInfo.push_available. }

    MobileSummary:
      type: object
      required: [at, hub_name, counts, devices, top_alert]
      properties:
        at: { type: integer, format: int64, description: When the hub built this summary. }
        hub_name: { type: string }
        counts: { $ref: "#/components/schemas/MobileSummaryCounts" }
        devices:
          type: array
          maxItems: 4
          description: The requested devices that exist, in the requested order; empty without ?devices=.
          items: { $ref: "#/components/schemas/MobileSummaryDevice" }
        top_alert: { $ref: "#/components/schemas/MobileSummaryAlert" }

    MobileSummaryCounts:
      type: object
      required: [online, offline, firing, probes_down]
      properties:
        online: { type: integer }
        offline: { type: integer }
        firing: { type: integer }
        probes_down: { type: integer, description: Enabled probes whose last check failed. }

    MobileSummaryDevice:
      type: object
      required: [id, name, online, cpu, mem, disk_max]
      properties:
        id: { type: integer, format: int64 }
        name: { type: string }
        online: { type: boolean }
        cpu: { type: number, nullable: true, description: "cpu.usage in %; null when offline or unknown." }
        mem: { type: number, nullable: true, description: "mem.usage in %; null when offline or unknown." }
        disk_max: { type: number, nullable: true, description: "Highest disk.usage of all mount points in %; null when offline or unknown." }

    MobileSummaryAlert:
      type: object
      nullable: true
      description: The firing alert with the highest severity, newest first; null when nothing fires.
      required: [id, severity, title, fired_at]
      properties:
        id: { type: integer, format: int64 }
        severity: { type: string, enum: [info, warning, critical] }
        title: { type: string }
        fired_at: { type: integer, format: int64 }

    MobileDevice:
      type: object
      required: [id, name, platform, app_version, last_seen, created_at, push_enabled, push_provider, push_min_severity, push_privacy, current]
      properties:
        id: { type: integer, format: int64 }
        name: { type: string }
        platform: { type: string, enum: [ios, android] }
        app_version: { type: string }
        last_seen: { type: integer, format: int64 }
        created_at: { type: integer, format: int64 }
        push_enabled: { type: boolean }
        push_provider: { type: string, enum: ["", apns, fcm] }
        push_min_severity: { type: string, enum: [info, warning, critical] }
        push_privacy: { type: string, enum: [full, generic] }
        current: { type: boolean, description: True for the phone whose token made this request. }

    MobileDeviceList:
      type: object
      required: [items, next_cursor]
      properties:
        items:
          type: array
          items: { $ref: "#/components/schemas/MobileDevice" }
        next_cursor: { type: string, nullable: true }

    AppChannelConfig:
      type: object
      additionalProperties: false
      description: |
        config of a channel of type app. user_ids empty means every user. relay empty means the
        relay built into this hub; when the hub has none, saving the channel fails with 400
        bad_request ("push relay is not configured").
      properties:
        user_ids:
          type: array
          maxItems: 100
          items: { type: integer, format: int64, minimum: 1 }
        relay: { type: string, description: Base URL of a push relay, e.g. https://relay.example.com. }
```

- [ ] **Step 4: 渠道类型加 `app`**

`Channel.type` 与 `ChannelInput.type` 的枚举各是一行 `enum: [feishu, …]`。在两行的 `]` 前加上 `, app`：

```bash
sed -i '/enum: \[feishu/ s/\]$/, app]/' proto/openapi.yaml
grep -n "enum: \[feishu" proto/openapi.yaml
```

Expected: 恰好两行，都以 `, app]` 结尾。若某一行不以 `]` 结尾（枚举被写成多行列表），手工在该列表末尾加一项 `- app`。

- [ ] **Step 5: 校验文档**

Run: `go test ./proto/`
Expected: `ok`（`TestOpenAPIIsValid`、`TestOpenAPIOperationConventions` 等全部通过：新操作都有唯一 `operationId`、`default` 响应，且 `security: []` 与 `x-min-role` 二者居其一）。

Run: `go test -tags nowebui ./hub/...`
Expected: 全部 `ok`。

- [ ] **Step 6: 提交**

```bash
git add proto/openapi.yaml
git commit -m "docs(api): describe the phone app routes and the app channel"
```

---

### Task 4: 配对码表与按地址限流

**Files:**
- Create: `hub/mobile/pairing.go`
- Test: `hub/mobile/pairing_test.go`

**Interfaces:**
- Consumes: `internal/clock`：`Clock`（`Now()`）、`NewFake`、`(*Fake).Advance`。
- Produces（包 `mobile`，未导出，任务 5 使用）:

```go
const pairCodeTTL = 5 * time.Minute
const pairMaxFailures = 5
const pairMaxOpen = 1000
var errPairCode = errors.New("mobile: invalid pairing code")
var errTooManyCodes = errors.New("mobile: too many open pairing codes")
type pairing struct{ /* … */ }
func newPairing(clk clock.Clock) *pairing
func (p *pairing) start(userID int64) (code string, expires time.Time, err error)
func (p *pairing) complete(code string) (userID int64, err error)
func normalizeCode(s string) string
type windowLimiter struct{ /* … */ }
func newWindowLimiter(clk clock.Clock, limit int, window time.Duration) *windowLimiter
func (l *windowLimiter) allow(key string) (ok bool, retryAfter time.Duration)
```

**行为要点**

- 配对码是 8 位十进制数字（`crypto/rand`），5 分钟有效，只在内存里，用一次即删除。同一用户再次发起时，旧码立即作废。同时未用的码最多 1000 个（超过返回 `errTooManyCodes`），防止内存被撑大。
- 「配对码错误 5 次后作废」：一次失败的尝试无法知道攻击者想猜哪个码，所以**每一次失败都给当时所有未用的码各记一次**，记满 5 次的码作废（见「规格澄清」第 4 条）。这样任何一个码在有效期内最多被猜 5 次，8 位数字的猜中概率不超过 5×10⁻⁸。
- `normalizeCode` 去掉空格与连字符，结果不是 8 位数字时返回空串（空串永远不匹配，但照样算一次失败）。
- `windowLimiter` 是滑动窗口：窗口内（`now - hit < window`）已有 `limit` 次就拒绝，并返回最早一次离开窗口还要多久。拒绝的请求不计入次数。

- [ ] **Step 1: 写失败的测试**

创建 `hub/mobile/pairing_test.go`：

```go
package mobile

import (
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func newTestPairing() (*pairing, *clock.Fake) {
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	return newPairing(clk), clk
}

func TestPairCodeIsEightDigitsAndOneTime(t *testing.T) {
	p, clk := newTestPairing()
	code, exp, err := p.start(7)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9]{8}$`).MatchString(code) {
		t.Fatalf("code = %q", code)
	}
	if !exp.Equal(clk.Now().Add(5 * time.Minute)) {
		t.Fatalf("expires = %v", exp)
	}
	if uid, err := p.complete(code); err != nil || uid != 7 {
		t.Fatalf("complete = %d, %v", uid, err)
	}
	if _, err := p.complete(code); !errors.Is(err, errPairCode) {
		t.Fatalf("second use err = %v; want errPairCode", err)
	}
}

func TestPairStartReplacesTheUsersPreviousCode(t *testing.T) {
	p, _ := newTestPairing()
	first, _, _ := p.start(7)
	other, _, _ := p.start(8)
	second, _, _ := p.start(7)
	if _, err := p.complete(first); !errors.Is(err, errPairCode) {
		t.Fatalf("replaced code still works: %v", err)
	}
	if uid, err := p.complete(second); err != nil || uid != 7 {
		t.Fatalf("new code = %d, %v", uid, err)
	}
	if uid, err := p.complete(other); err != nil || uid != 8 {
		t.Fatalf("another user's code was touched: %d, %v", uid, err)
	}
}

func TestPairCodeExpires(t *testing.T) {
	p, clk := newTestPairing()
	early, _, _ := p.start(1)
	clk.Advance(5*time.Minute - time.Millisecond)
	if _, err := p.complete(early); err != nil {
		t.Fatalf("code refused just before expiry: %v", err)
	}
	late, _, _ := p.start(1)
	clk.Advance(5 * time.Minute)
	if _, err := p.complete(late); !errors.Is(err, errPairCode) {
		t.Fatalf("expired code err = %v; want errPairCode", err)
	}
}

func TestFiveFailuresVoidEveryOpenCode(t *testing.T) {
	p, _ := newTestPairing()
	code, _, _ := p.start(1)
	wrong := "00000000"
	if wrong == code {
		wrong = "11111111"
	}
	for i := 0; i < pairMaxFailures-1; i++ {
		if _, err := p.complete(wrong); !errors.Is(err, errPairCode) {
			t.Fatalf("wrong code accepted: %v", err)
		}
	}
	survivor, _, _ := p.start(2) // opened after four failures: it has a clean record
	if _, err := p.complete(""); !errors.Is(err, errPairCode) {
		t.Fatal("an empty code was accepted")
	}
	if _, err := p.complete(code); !errors.Is(err, errPairCode) {
		t.Fatalf("code survived %d failures: %v", pairMaxFailures, err)
	}
	if uid, err := p.complete(survivor); err != nil || uid != 2 {
		t.Fatalf("younger code = %d, %v", uid, err)
	}
}

func TestOpenCodesAreBounded(t *testing.T) {
	p, _ := newTestPairing()
	for i := 0; i < pairMaxOpen; i++ {
		if _, _, err := p.start(int64(i + 1)); err != nil {
			t.Fatalf("code %d: %v", i, err)
		}
	}
	if _, _, err := p.start(pairMaxOpen + 1); !errors.Is(err, errTooManyCodes) {
		t.Fatalf("err = %v; want errTooManyCodes", err)
	}
	if _, _, err := p.start(1); err != nil { // replacing an own code is still fine
		t.Fatalf("replacing: %v", err)
	}
}

func TestNormalizeCode(t *testing.T) {
	for in, want := range map[string]string{
		"12345678":   "12345678",
		"1234 5678":  "12345678",
		" 1234-5678": "12345678",
		"1234567":    "",
		"123456789":  "",
		"1234abcd":   "",
		"":           "",
	} {
		if got := normalizeCode(in); got != want {
			t.Errorf("normalizeCode(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestWindowLimiter(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	l := newWindowLimiter(clk, 10, time.Minute)
	for i := 0; i < 10; i++ {
		if ok, _ := l.allow("a"); !ok {
			t.Fatalf("hit %d refused", i+1)
		}
		clk.Advance(time.Second)
	}
	ok, retry := l.allow("a")
	if ok || retry != 50*time.Second {
		t.Fatalf("11th hit = %v, retry %v; want refused, 50s", ok, retry)
	}
	if ok, _ := l.allow("b"); !ok {
		t.Fatal("another key was limited")
	}
	clk.Advance(50 * time.Second) // the first hit leaves the window
	if ok, _ := l.allow("a"); !ok {
		t.Fatal("still refused after the oldest hit left the window")
	}
	if ok, _ := l.allow("a"); ok {
		t.Fatal("a refused hit must not free a slot")
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/mobile/ -run 'Pair|Code|WindowLimiter'`
Expected: 编译失败，输出含 `undefined: newPairing`、`undefined: newWindowLimiter`。

- [ ] **Step 3: 写实现**

创建 `hub/mobile/pairing.go`：

```go
package mobile

import (
	"crypto/rand"
	"errors"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	pairCodeTTL     = 5 * time.Minute
	pairMaxFailures = 5
	pairMaxOpen     = 1000
	pairCodeDigits  = 8
)

var (
	errPairCode     = errors.New("mobile: invalid pairing code")
	errTooManyCodes = errors.New("mobile: too many open pairing codes")
)

type pairEntry struct {
	userID   int64
	expires  time.Time
	failures int
}

// pairing holds the open pairing codes. They live in memory only: a restart
// voids them, which costs the user one more click.
type pairing struct {
	clk   clock.Clock
	mu    sync.Mutex
	codes map[string]*pairEntry
}

func newPairing(clk clock.Clock) *pairing {
	return &pairing{clk: clk, codes: map[string]*pairEntry{}}
}

// start issues a fresh code for the user and voids the user's previous one.
func (p *pairing) start(userID int64) (string, time.Time, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.clk.Now()
	p.sweep(now)
	for c, e := range p.codes {
		if e.userID == userID {
			delete(p.codes, c)
		}
	}
	if len(p.codes) >= pairMaxOpen {
		return "", time.Time{}, errTooManyCodes
	}
	for {
		code, err := randomDigits(pairCodeDigits)
		if err != nil {
			return "", time.Time{}, err
		}
		if _, taken := p.codes[code]; taken {
			continue
		}
		e := &pairEntry{userID: userID, expires: now.Add(pairCodeTTL)}
		p.codes[code] = e
		return code, e.expires, nil
	}
}

// complete consumes a code and returns its user. A miss counts as one failed
// attempt against every open code, and a code with pairMaxFailures failures
// is voided, so no code can be guessed at more than five times.
func (p *pairing) complete(code string) (int64, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sweep(p.clk.Now())
	if e, ok := p.codes[code]; ok && code != "" {
		delete(p.codes, code)
		return e.userID, nil
	}
	for c, e := range p.codes {
		e.failures++
		if e.failures >= pairMaxFailures {
			delete(p.codes, c)
		}
	}
	return 0, errPairCode
}

func (p *pairing) sweep(now time.Time) {
	for c, e := range p.codes {
		if !now.Before(e.expires) {
			delete(p.codes, c)
		}
	}
}

// normalizeCode drops spaces and dashes; anything but 8 digits becomes "".
func normalizeCode(s string) string {
	s = strings.NewReplacer(" ", "", "-", "").Replace(s)
	if len(s) != pairCodeDigits {
		return ""
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return ""
		}
	}
	return s
}

func randomDigits(n int) (string, error) {
	b := make([]byte, n)
	for i := range b {
		v, err := rand.Int(rand.Reader, big.NewInt(10))
		if err != nil {
			return "", err
		}
		b[i] = byte('0' + v.Int64())
	}
	return string(b), nil
}

// windowLimiter allows at most limit hits per key in any sliding window.
type windowLimiter struct {
	clk    clock.Clock
	limit  int
	window time.Duration

	mu   sync.Mutex
	hits map[string][]time.Time
}

func newWindowLimiter(clk clock.Clock, limit int, window time.Duration) *windowLimiter {
	return &windowLimiter{clk: clk, limit: limit, window: window, hits: map[string][]time.Time{}}
}

// allow records a hit for key. When the key already has limit hits in the
// window it refuses (without recording) and says when the oldest one leaves.
func (l *windowLimiter) allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clk.Now()
	if len(l.hits) > 10000 {
		for k := range l.hits {
			l.prune(k, now)
		}
	}
	l.prune(key, now)
	hits := l.hits[key]
	if len(hits) >= l.limit {
		return false, hits[0].Add(l.window).Sub(now)
	}
	l.hits[key] = append(hits, now)
	return true, 0
}

func (l *windowLimiter) prune(key string, now time.Time) {
	hits := l.hits[key]
	i := 0
	for i < len(hits) && now.Sub(hits[i]) >= l.window {
		i++
	}
	if i == len(hits) {
		delete(l.hits, key)
		return
	}
	l.hits[key] = hits[i:]
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/mobile/ -run 'Pair|Code|WindowLimiter' -v`
Expected: `TestPairCodeIsEightDigitsAndOneTime`、`TestPairStartReplacesTheUsersPreviousCode`、`TestPairCodeExpires`、`TestFiveFailuresVoidEveryOpenCode`、`TestOpenCodesAreBounded`、`TestNormalizeCode`、`TestWindowLimiter` 全部 `PASS`。

- [ ] **Step 5: 提交**

```bash
git add hub/mobile/pairing.go hub/mobile/pairing_test.go
git commit -m "feat(mobile): one-time pairing codes and a sliding window limiter"
```

---

### Task 5: `hub/mobile` 服务骨架、配对与手机登录

**Files:**
- Create: `hub/mobile/mobile.go`
- Create: `hub/mobile/routes_pair.go`
- Create: `hub/mobile/env_test.go`
- Test: `hub/mobile/routes_pair_test.go`

**Interfaces:**
- Consumes:
  - 任务 1：`store.MobileDevice`、`(*Store).ListMobileDevices`、`HubInstanceID(ctx) (string, error)`、`HasEnabledChannelType(ctx, typ) (bool, error)`、`store.ErrMobileDeviceLimit`、`store.MaxMobileDevicesPerUser`。
  - 任务 2：`auth.MobileTokenPrefix`、`auth.WidgetTokenPrefix`、`(*auth.Service).IssueMobile`、`AuthenticateMobile`、`auth.BearerToken`、`(*api.Server).Auth()`、`FireSecurity`、`api.WriteError`。
  - 任务 3：`MobilePairStart`、`MobilePairCompleteRequest`、`MobileLoginRequest`、`MobileSession` 等结构（`hubtest` 风格的校验按它们检查响应）。
  - 任务 4：`newPairing`、`(*pairing).start/complete`、`normalizeCode`、`errPairCode`、`errTooManyCodes`、`newWindowLimiter`、`(*windowLimiter).allow`。
  - 第 1 期计划 4：`(*api.Server).Handle(pattern, min auth.Role, h api.HandlerFunc)`、`HandlePublic(pattern, h http.HandlerFunc)`、`Audit(r, action, target, detail)`、`api.WriteJSON`、`api.Error`、`api.DecodeJSON`、`api.IsHTTPS`、`auth.FromContext`、`auth.WithPrincipal`、`auth.Principal`、`auth.Role`、`auth.RoleViewer`、`(*auth.Service).CheckLogin`、`*auth.LockedError{Until, JustLocked}`、`auth.ErrInvalidCredentials`、`ErrTOTPRequired`、`ErrInvalidTOTP`、`auth.LoginLockout`、`auth.LoginMaxFailures`、`auth.HashPasswordCost`；`validate.CleanString(s string, max int) string`；`meta.Version`。
  - 第 2 期计划 5：`(*store.Store).PasswordLoginRestricted(ctx) (bool, error)`。
  - 测试：`hubtest.New`、`(*hubtest.Env).Do`、`UserID`、`Token`、`Store`、`Clock`、`Config`、`Server`、`Handler`、`hubtest.SpecPath()`、`hubtest.Origin`、`hubtest.RemoteAddr`、`hubtest.Password`、`hubtest.StartMS`、`hubtest.Anonymous`；`(*store.Store).ListAudit(ctx, beforeID, limit) ([]store.AuditEntry, error)`（`AuditEntry{Action, Target, Username, Detail string}`）、`SetSetting`、`UpdateUserAdmin`、`CreateUser`。
- Produces（包 `mobile`）:

```go
type OnlineChecker interface{ Online(deviceID int64) bool }
type Options struct {
	Store     *store.Store
	Ingest    OnlineChecker // *ingest.Hub in ovp-hub; nil counts every device as offline
	Clock     clock.Clock
	PublicURL string        // config public_url; "" derives the address from the request
}
type Service struct{ /* … */ }
func New(o Options) *Service
func (s *Service) RegisterRoutes(srv *api.Server)

// unexported, used by tasks 6 and 7
var routeSets []func(s *Service, srv *api.Server)
func (s *Service) public(h api.HandlerFunc) http.HandlerFunc
func (s *Service) auditAs(r *http.Request, u *store.User, action, target string, detail any)
func (s *Service) hubInfo(ctx context.Context) (hubJSON, error)
func (s *Service) hubName() string
func badRequest(msg string) error
type cachedSummary struct{ built time.Time; body []byte }   // Service.cache map[string]cachedSummary, guarded by Service.cacheMu
// routes: POST /api/v1/mobile/pair/start, POST /api/v1/mobile/pair/complete, POST /api/v1/mobile/login
```

测试辅助（`env_test.go`，任务 6、7 复用）：

```go
type testEnv struct{ *hubtest.Env; svc *Service; t *testing.T }
func newTestEnv(t *testing.T, opts ...envOption) *testEnv
func withConfig(f func(*config.Config)) envOption
func withOnline(o OnlineChecker) envOption
type resp struct{ Status int; Header http.Header; Body []byte }
func (r *resp) JSON(v any); func (r *resp) ErrorCode() string; func (r *resp) mustStatus(code int) *resp
func (e *testEnv) anon(method, path string, body any) *resp
func (e *testEnv) bearer(token, method, path string, body any) *resp
func (e *testEnv) withCookie(c []*http.Cookie, method, path string, body any) *resp
func (e *testEnv) login(username string) []*http.Cookie
func (e *testEnv) pair(username, name, platform string) session
func (e *testEnv) audit() []store.AuditEntry
type session struct{ Token, WidgetToken string; DeviceID int64; User struct{…}; Hub struct{…} }
```

**行为要点**

| 路由 | 登记方式 | 行为 |
|---|---|---|
| `POST /api/v1/mobile/pair/start` | `Handle(viewer)` | 只接受 Cookie 会话（令牌 → 403 `session_required`）；生成配对码；`qr = "ovp://pair?u=" + url.QueryEscape(地址) + "&c=" + code`，地址取 `public_url`（去掉末尾 `/`），为空时取 `http(s)://<请求 Host>`（协议由 `api.IsHTTPS`）；审计 `mobile.pair_start`（不含配对码）；`Cache-Control: no-store`。未用的码超过 1000 个 → 429 `rate_limited`。 |
| `POST /api/v1/mobile/pair/complete` | `HandlePublic` | 先按来源地址限流（每分钟 10 次，超过 → 429 `rate_limited` + `Retry-After`）；再校验 `name`（去首尾空白、去控制字符后 1–64 字符）、`platform`（`ios`/`android`）、`app_version`（≤32 字符）——校验失败 400 且**不消耗**配对码；然后消耗配对码，失败、用户不存在或被禁用一律 401 `invalid_pair_code` 并审计 `mobile.pair_fail`；用户须改密 → 403 `password_change_required`；签发令牌（超过 20 台 → 409 `too_many_devices`），审计 `mobile.pair`（记在该用户名下，详情只有名称与平台）。 |
| `POST /api/v1/mobile/login` | `HandlePublic` | 先校验设备字段（失败 400，不计登录失败）；再 `CheckLogin`（与网页登录同一份限流与锁定），错误映射与第 1 期登录路由完全一致（`locked` 带 `Retry-After`，刚锁定时审计 `login.locked` 并 `FireSecurity`；`login.fail` 审计）；不建会话、不下发 Cookie；`PasswordLoginRestricted` 为真且不是管理员 → 403 `password_login_disabled`；须改密 → 403 `password_change_required`；签发令牌，审计 `mobile.login`。 |

两种成功响应都是 `MobileSession`，带 `Cache-Control: no-store`。`hub.name` 取 `public_url` 的主机名；没有 `public_url` 时取本机主机名；都拿不到时为 `OmniViewPlus`。

- [ ] **Step 1: 写测试装配**

创建 `hub/mobile/env_test.go`：

```go
package mobile

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// testEnv is a hubtest.Env with the phone routes registered. hubtest.Do
// always authenticates with the role's API token, so the helpers below send
// requests with any bearer token or with a cookie session instead, and check
// the responses against proto/openapi.yaml the same way Do does.
type testEnv struct {
	*hubtest.Env
	svc *Service
	t   *testing.T
}

type envOpts struct {
	tweak  []func(*config.Config)
	online OnlineChecker
}

type envOption func(*envOpts)

func withConfig(f func(*config.Config)) envOption {
	return func(o *envOpts) { o.tweak = append(o.tweak, f) }
}

func withOnline(c OnlineChecker) envOption {
	return func(o *envOpts) { o.online = c }
}

func newTestEnv(t *testing.T, opts ...envOption) *testEnv {
	t.Helper()
	var o envOpts
	for _, f := range opts {
		f(&o)
	}
	e := hubtest.New(t, o.tweak...)
	var online OnlineChecker = e.Ingest
	if o.online != nil {
		online = o.online
	}
	svc := New(Options{Store: e.Store, Ingest: online, Clock: e.Clock, PublicURL: e.Config.PublicURL})
	svc.RegisterRoutes(e.Server)
	return &testEnv{Env: e, svc: svc, t: t}
}

type resp struct {
	Status int
	Header http.Header
	Body   []byte
	t      *testing.T
}

func (r *resp) JSON(v any) {
	r.t.Helper()
	if err := json.Unmarshal(r.Body, v); err != nil {
		r.t.Fatalf("decode response (status %d): %v\nbody: %s", r.Status, err, r.Body)
	}
}

func (r *resp) ErrorCode() string {
	var b struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(r.Body, &b) != nil {
		return ""
	}
	return b.Error.Code
}

func (r *resp) mustStatus(code int) *resp {
	r.t.Helper()
	if r.Status != code {
		r.t.Fatalf("status %d; want %d\nbody: %s", r.Status, code, r.Body)
	}
	return r
}

func (e *testEnv) send(method, path string, body any, bearer string, cookies []*http.Cookie) *resp {
	e.t.Helper()
	var raw []byte
	switch b := body.(type) {
	case nil:
	case string:
		raw = []byte(b)
	default:
		var err error
		if raw, err = json.Marshal(body); err != nil {
			e.t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, hubtest.Origin+path, bytes.NewReader(raw))
	req.RemoteAddr = hubtest.RemoteAddr
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	if len(cookies) > 0 {
		req.Header.Set("Origin", hubtest.Origin)
	}
	rec := httptest.NewRecorder()
	e.Handler.ServeHTTP(rec, req)
	out := &resp{Status: rec.Code, Header: rec.Header(), Body: rec.Body.Bytes(), t: e.t}
	if err := checkSpec(req, out); err != nil {
		e.t.Errorf("%s %s answered %d: %v\nbody: %s", method, path, out.Status, err, out.Body)
	}
	return out
}

func (e *testEnv) anon(method, path string, body any) *resp { return e.send(method, path, body, "", nil) }

func (e *testEnv) bearer(token, method, path string, body any) *resp {
	return e.send(method, path, body, token, nil)
}

func (e *testEnv) withCookie(c []*http.Cookie, method, path string, body any) *resp {
	return e.send(method, path, body, "", c)
}

// login signs the user in with hubtest.Password and returns the session cookie.
func (e *testEnv) login(username string) []*http.Cookie {
	e.t.Helper()
	r := e.anon("POST", "/api/v1/auth/login", map[string]string{"username": username, "password": hubtest.Password})
	r.mustStatus(http.StatusOK)
	cookies := (&http.Response{Header: r.Header}).Cookies()
	if len(cookies) == 0 {
		e.t.Fatal("login set no cookie")
	}
	return cookies
}

type session struct {
	Token       string `json:"token"`
	WidgetToken string `json:"widget_token"`
	DeviceID    int64  `json:"device_id"`
	User        struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
		Role     string `json:"role"`
	} `json:"user"`
	Hub struct {
		ID            string `json:"id"`
		Name          string `json:"name"`
		Version       string `json:"version"`
		PushAvailable bool   `json:"push_available"`
	} `json:"hub"`
}

// pair runs the whole QR flow for the user and returns the phone's session.
// It moves the clock 6 s forward so that tests pairing many phones stay
// below the limit of 10 completions per minute.
func (e *testEnv) pair(username, name, platform string) session {
	e.t.Helper()
	var start struct {
		Code string `json:"code"`
	}
	e.withCookie(e.login(username), "POST", "/api/v1/mobile/pair/start", map[string]any{}).mustStatus(http.StatusOK).JSON(&start)
	var s session
	e.anon("POST", "/api/v1/mobile/pair/complete", map[string]string{
		"code": start.Code, "name": name, "platform": platform, "app_version": "0.5.0",
	}).mustStatus(http.StatusOK).JSON(&s)
	e.Clock.Advance(6 * time.Second)
	return s
}

func (e *testEnv) audit() []store.AuditEntry {
	e.t.Helper()
	entries, err := e.Store.ListAudit(context.Background(), 0, 200)
	if err != nil {
		e.t.Fatal(err)
	}
	return entries
}

// auditHas reports whether an entry with the action exists; it also fails
// the test when any entry mentions one of the secrets.
func (e *testEnv) auditHas(action string, secrets ...string) *store.AuditEntry {
	e.t.Helper()
	entries := e.audit()
	var found *store.AuditEntry
	for i, a := range entries {
		for _, s := range secrets {
			if s != "" && strings.Contains(a.Action+a.Target+a.Username+a.Detail, s) {
				e.t.Errorf("audit entry %+v contains a secret", a)
			}
		}
		if a.Action == action && found == nil {
			found = &entries[i]
		}
	}
	return found
}

var (
	specOnce sync.Once
	specDoc  *openapi3.T
	specErr  error
)

func checkSpec(req *http.Request, r *resp) error {
	specOnce.Do(func() { specDoc, specErr = openapi3.NewLoader().LoadFromFile(hubtest.SpecPath()) })
	if specErr != nil {
		return specErr
	}
	tmpl, item := specPath(specDoc, req.URL.Path)
	if item == nil {
		return fmt.Errorf("the path is not described in proto/openapi.yaml")
	}
	op := item.GetOperation(req.Method)
	if op == nil {
		return fmt.Errorf("%s %s is not described in proto/openapi.yaml", req.Method, tmpl)
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: req,
			Route:   &routers.Route{Spec: specDoc, Path: tmpl, PathItem: item, Method: req.Method, Operation: op},
		},
		Status:  r.Status,
		Header:  r.Header,
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	in.SetBodyBytes(r.Body)
	return openapi3filter.ValidateResponse(context.Background(), in)
}

// specPath finds the path template matching reqPath; literal segments win
// over {parameters} (the same rule as hubtest).
func specPath(d *openapi3.T, reqPath string) (string, *openapi3.PathItem) {
	want := strings.Split(reqPath, "/")
	best, bestLiteral := "", -1
	for tmpl := range d.Paths.Map() {
		parts := strings.Split(tmpl, "/")
		if len(parts) != len(want) {
			continue
		}
		literal, ok := 0, true
		for i, p := range parts {
			switch {
			case strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}"):
				ok = want[i] != ""
			case p == want[i]:
				literal++
			default:
				ok = false
			}
			if !ok {
				break
			}
		}
		if ok && literal > bestLiteral {
			best, bestLiteral = tmpl, literal
		}
	}
	if best == "" {
		return "", nil
	}
	return best, d.Paths.Value(best)
}
```

- [ ] **Step 2: 写失败的路由测试**

创建 `hub/mobile/routes_pair_test.go`：

```go
package mobile

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

var digits8 = regexp.MustCompile(`^[0-9]{8}$`)

type pairStart struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expires_at"`
	QR        string `json:"qr"`
	HubURL    string `json:"hub_url"`
}

func (e *testEnv) startPairing(username string) pairStart {
	e.t.Helper()
	var out pairStart
	e.withCookie(e.login(username), "POST", "/api/v1/mobile/pair/start", map[string]any{}).mustStatus(http.StatusOK).JSON(&out)
	return out
}

func completeBody(code string) map[string]string {
	return map[string]string{"code": code, "name": "Pixel 9", "platform": "android", "app_version": "0.5.0"}
}

func TestPairStartNeedsACookieSession(t *testing.T) {
	e := newTestEnv(t)
	if r := e.Do(auth.RoleViewer, "POST", "/api/v1/mobile/pair/start", map[string]any{}); r.Status != 403 || r.ErrorCode() != "session_required" {
		t.Fatalf("API token: %d %q; want 403 session_required", r.Status, r.ErrorCode())
	}
	if r := e.Do(hubtest.Anonymous, "POST", "/api/v1/mobile/pair/start", map[string]any{}); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("anonymous: %d %q; want 401 unauthorized", r.Status, r.ErrorCode())
	}
	phone := e.pair("viewer", "p", "ios")
	if r := e.bearer(phone.Token, "POST", "/api/v1/mobile/pair/start", map[string]any{}); r.Status != 403 || r.ErrorCode() != "session_required" {
		t.Fatalf("phone token: %d %q; want 403 session_required", r.Status, r.ErrorCode())
	}
}

func TestPairStartReturnsCodeAndQR(t *testing.T) {
	e := newTestEnv(t)
	r := e.withCookie(e.login("viewer"), "POST", "/api/v1/mobile/pair/start", map[string]any{}).mustStatus(http.StatusOK)
	var out pairStart
	r.JSON(&out)
	if !digits8.MatchString(out.Code) || out.ExpiresAt != hubtest.StartMS+5*60*1000 {
		t.Fatalf("pair start = %+v", out)
	}
	if out.HubURL != "http://hub.test" || out.QR != "ovp://pair?u=http%3A%2F%2Fhub.test&c="+out.Code {
		t.Fatalf("hub_url %q, qr %q", out.HubURL, out.QR)
	}
	if r.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", r.Header.Get("Cache-Control"))
	}
	if a := e.auditHas("mobile.pair_start", out.Code); a == nil || a.Username != "viewer" {
		t.Fatalf("audit entry = %+v", a)
	}

	pub := newTestEnv(t, withConfig(func(c *config.Config) { c.PublicURL = "https://mon.example.com/" }))
	got := pub.startPairing("admin")
	if got.HubURL != "https://mon.example.com" || got.QR != "ovp://pair?u=https%3A%2F%2Fmon.example.com&c="+got.Code {
		t.Fatalf("with public_url: %+v", got)
	}
}

func TestPairCompleteIssuesWorkingTokens(t *testing.T) {
	e := newTestEnv(t, withConfig(func(c *config.Config) { c.PublicURL = "https://mon.example.com" }))
	start := e.startPairing("operator")
	r := e.anon("POST", "/api/v1/mobile/pair/complete", map[string]string{
		"code": strings.Replace(start.Code, start.Code[:4], start.Code[:4]+" ", 1), "name": "  iPhone 17 ", "platform": "ios", "app_version": "0.5.0",
	}).mustStatus(http.StatusOK)
	if r.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", r.Header.Get("Cache-Control"))
	}
	var s session
	r.JSON(&s)
	if !strings.HasPrefix(s.Token, auth.MobileTokenPrefix) || !strings.HasPrefix(s.WidgetToken, auth.WidgetTokenPrefix) {
		t.Fatalf("tokens %q %q", s.Token, s.WidgetToken)
	}
	if s.User.ID != e.UserID(auth.RoleOperator) || s.User.Username != "operator" || s.User.Role != "operator" {
		t.Fatalf("user = %+v", s.User)
	}
	instance, _ := e.Store.HubInstanceID(context.Background())
	if s.Hub.ID != instance || len(instance) != 32 || s.Hub.Name != "mon.example.com" || s.Hub.Version != meta.Version || s.Hub.PushAvailable {
		t.Fatalf("hub = %+v (instance %q)", s.Hub, instance)
	}

	var me struct {
		User struct {
			Username string `json:"username"`
		} `json:"user"`
		ViaToken bool `json:"via_token"`
	}
	e.bearer(s.Token, "GET", "/api/v1/me", nil).mustStatus(http.StatusOK).JSON(&me)
	if me.User.Username != "operator" || !me.ViaToken {
		t.Fatalf("/me with the phone token = %+v", me)
	}

	devs, err := e.Store.ListMobileDevices(context.Background(), s.User.ID)
	if err != nil || len(devs) != 1 || devs[0].ID != s.DeviceID || devs[0].Name != "iPhone 17" || devs[0].Platform != "ios" || devs[0].AppVersion != "0.5.0" {
		t.Fatalf("stored phones = %+v, %v", devs, err)
	}
	a := e.auditHas("mobile.pair", start.Code, s.Token, s.WidgetToken)
	if a == nil || a.Username != "operator" || a.Target != "mobile_device:"+itoa(s.DeviceID) {
		t.Fatalf("audit entry = %+v", a)
	}
}

func TestPairCodeIsOneTimeAndExpires(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code)).mustStatus(http.StatusOK)
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code)); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("second use: %d %q", r.Status, r.ErrorCode())
	}
	if e.auditHas("mobile.pair_fail", start.Code) == nil {
		t.Fatal("the failed attempt was not audited")
	}

	late := e.startPairing("viewer")
	e.Clock.Advance(5 * time.Minute)
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(late.Code)); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("expired code: %d %q", r.Status, r.ErrorCode())
	}
}

func TestPairCodeVoidedAfterFiveWrongCodes(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	wrong := "00000000"
	if wrong == start.Code {
		wrong = "11111111"
	}
	for i := 0; i < 5; i++ {
		if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(wrong)); r.ErrorCode() != "invalid_pair_code" {
			t.Fatalf("wrong code %d: %d %q", i+1, r.Status, r.ErrorCode())
		}
	}
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code)); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("code after five failures: %d %q", r.Status, r.ErrorCode())
	}
}

func TestPairCompleteIsRateLimitedPerAddress(t *testing.T) {
	e := newTestEnv(t)
	for i := 0; i < 10; i++ {
		if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody("12345678")); r.Status != 401 {
			t.Fatalf("attempt %d: %d %q", i+1, r.Status, r.ErrorCode())
		}
	}
	r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody("12345678"))
	if r.Status != 429 || r.ErrorCode() != "rate_limited" || r.Header.Get("Retry-After") != "60" {
		t.Fatalf("11th attempt: %d %q Retry-After %q", r.Status, r.ErrorCode(), r.Header.Get("Retry-After"))
	}
	e.Clock.Advance(time.Minute)
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody("12345678")); r.Status != 401 {
		t.Fatalf("after a minute: %d %q", r.Status, r.ErrorCode())
	}
}

func TestPairCompleteValidatesBeforeUsingTheCode(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	for _, body := range []any{
		map[string]string{"code": start.Code, "name": "p", "platform": "windows"},
		map[string]string{"code": start.Code, "name": "   ", "platform": "ios"},
		map[string]string{"code": start.Code, "name": "p", "platform": "ios", "colour": "red"},
		"not json",
	} {
		if r := e.anon("POST", "/api/v1/mobile/pair/complete", body); r.Status != 400 || r.ErrorCode() != "bad_request" {
			t.Fatalf("body %v: %d %q; want 400 bad_request", body, r.Status, r.ErrorCode())
		}
	}
	e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code)).mustStatus(http.StatusOK)
}

func TestPairCompleteRefusesDisabledUsers(t *testing.T) {
	e := newTestEnv(t)
	start := e.startPairing("viewer")
	disabled := true
	if err := e.Store.UpdateUserAdmin(context.Background(), e.UserID(auth.RoleViewer), nil, &disabled); err != nil {
		t.Fatal(err)
	}
	if r := e.anon("POST", "/api/v1/mobile/pair/complete", completeBody(start.Code)); r.Status != 401 || r.ErrorCode() != "invalid_pair_code" {
		t.Fatalf("disabled user: %d %q", r.Status, r.ErrorCode())
	}
}

func loginBody(username, password string) map[string]string {
	return map[string]string{"username": username, "password": password, "name": "Pixel 9", "platform": "android", "app_version": "0.5.0"}
}

func TestMobileLoginIssuesTokensWithoutASession(t *testing.T) {
	e := newTestEnv(t)
	r := e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", hubtest.Password)).mustStatus(http.StatusOK)
	if r.Header.Get("Set-Cookie") != "" {
		t.Fatalf("phone login set a cookie: %q", r.Header.Get("Set-Cookie"))
	}
	var s session
	r.JSON(&s)
	if !strings.HasPrefix(s.Token, auth.MobileTokenPrefix) || s.User.Username != "viewer" {
		t.Fatalf("session = %+v", s)
	}
	var n int
	if err := e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM sessions WHERE user_id = ?`, s.User.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d cookie sessions after a phone login (%v); want 0", n, err)
	}
	if a := e.auditHas("mobile.login", s.Token, s.WidgetToken, hubtest.Password); a == nil || a.Username != "viewer" {
		t.Fatalf("audit entry = %+v", a)
	}

	if r := e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", "wrong password")); r.Status != 401 || r.ErrorCode() != "invalid_credentials" {
		t.Fatalf("wrong password: %d %q", r.Status, r.ErrorCode())
	}
	if e.auditHas("login.fail") == nil {
		t.Fatal("the failed phone login was not audited")
	}
}

func TestMobileLoginValidatesBeforeCountingFailures(t *testing.T) {
	e := newTestEnv(t)
	bad := loginBody("viewer", "wrong password")
	bad["platform"] = "symbian"
	for i := 0; i < auth.LoginMaxFailures+1; i++ {
		if r := e.anon("POST", "/api/v1/mobile/login", bad); r.Status != 400 || r.ErrorCode() != "bad_request" {
			t.Fatalf("attempt %d: %d %q", i+1, r.Status, r.ErrorCode())
		}
	}
	e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", hubtest.Password)).mustStatus(http.StatusOK)
}

func TestMobileLoginSharesTheWebLockout(t *testing.T) {
	e := newTestEnv(t)
	var security []string
	e.Server.OnSecurity(func(title, body string) { security = append(security, title) })
	for i := 1; i < auth.LoginMaxFailures; i++ {
		if r := e.anon("POST", "/api/v1/mobile/login", loginBody("operator", "wrong password")); r.ErrorCode() != "invalid_credentials" {
			t.Fatalf("failure %d: %d %q", i, r.Status, r.ErrorCode())
		}
	}
	r := e.anon("POST", "/api/v1/mobile/login", loginBody("operator", "wrong password"))
	if r.Status != 429 || r.ErrorCode() != "locked" || r.Header.Get("Retry-After") == "" {
		t.Fatalf("failure %d: %d %q Retry-After %q", auth.LoginMaxFailures, r.Status, r.ErrorCode(), r.Header.Get("Retry-After"))
	}
	if len(security) != 1 || e.auditHas("login.locked") == nil {
		t.Fatalf("security events %v; login.locked audited: %v", security, e.auditHas("login.locked") != nil)
	}
	web := e.anon("POST", "/api/v1/auth/login", map[string]string{"username": "operator", "password": hubtest.Password})
	if web.Status != 429 || web.ErrorCode() != "locked" {
		t.Fatalf("web login after the phone lockout: %d %q", web.Status, web.ErrorCode())
	}
}

func TestMobileLoginHonoursAccountRules(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	for k, v := range map[string]string{"oidc.enabled": "true", "oidc.disable_password_login": "true"} {
		if err := e.Store.SetSetting(ctx, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if r := e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", hubtest.Password)); r.Status != 403 || r.ErrorCode() != "password_login_disabled" {
		t.Fatalf("non-admin under the OIDC restriction: %d %q", r.Status, r.ErrorCode())
	}
	e.anon("POST", "/api/v1/mobile/login", loginBody("admin", hubtest.Password)).mustStatus(http.StatusOK)

	hash, err := auth.HashPasswordCost(hubtest.Password, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.CreateUser(ctx, "newbie", hash, "admin", true, hubtest.StartMS); err != nil {
		t.Fatal(err)
	}
	if r := e.anon("POST", "/api/v1/mobile/login", loginBody("newbie", hubtest.Password)); r.Status != 403 || r.ErrorCode() != "password_change_required" {
		t.Fatalf("must change password: %d %q", r.Status, r.ErrorCode())
	}
}

func TestTooManyPhones(t *testing.T) {
	e := newTestEnv(t)
	for i := 0; i < 20; i++ {
		e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", hubtest.Password)).mustStatus(http.StatusOK)
	}
	if r := e.anon("POST", "/api/v1/mobile/login", loginBody("viewer", hubtest.Password)); r.Status != 409 || r.ErrorCode() != "too_many_devices" {
		t.Fatalf("21st phone: %d %q", r.Status, r.ErrorCode())
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test -tags nowebui ./hub/mobile/`
Expected: 编译失败，输出含 `undefined: OnlineChecker`、`undefined: New`、`undefined: Options`。

- [ ] **Step 4: 写 `hub/mobile/mobile.go`**

```go
// Package mobile serves the phone app: pairing and sign-in, push
// registration, the panel's list of paired phones and the widget summary.
package mobile

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	completeLimitPerMinute = 10
	maxNameRunes           = 64
	maxAppVersionRunes     = 32
)

// OnlineChecker reports whether a device's agent is connected; *ingest.Hub
// implements it.
type OnlineChecker interface {
	Online(deviceID int64) bool
}

// Options configures the service.
type Options struct {
	Store     *store.Store
	Ingest    OnlineChecker // nil counts every device as offline
	Clock     clock.Clock
	PublicURL string // config public_url; "" derives the address from the request
}

// Service holds the phone routes and their in-memory state.
type Service struct {
	st        *store.Store
	online    OnlineChecker
	clk       clock.Clock
	publicURL string

	pair          *pairing
	completeLimit *windowLimiter

	srv  *api.Server
	auth *auth.Service

	cacheMu sync.Mutex
	cache   map[string]cachedSummary
}

// cachedSummary is one rendered summary body (summary.go).
type cachedSummary struct {
	built time.Time
	body  []byte
}

// routeSets lets each routes file add its routes from init().
var routeSets []func(s *Service, srv *api.Server)

// New builds the service. Call RegisterRoutes to serve it.
func New(o Options) *Service {
	return &Service{
		st:            o.Store,
		online:        o.Ingest,
		clk:           o.Clock,
		publicURL:     strings.TrimRight(strings.TrimSpace(o.PublicURL), "/"),
		pair:          newPairing(o.Clock),
		completeLimit: newWindowLimiter(o.Clock, completeLimitPerMinute, time.Minute),
		cache:         map[string]cachedSummary{},
	}
}

// RegisterRoutes adds every phone route to srv. Call it once.
func (s *Service) RegisterRoutes(srv *api.Server) {
	s.srv, s.auth = srv, srv.Auth()
	for _, register := range routeSets {
		register(s, srv)
	}
}

// public adapts a handler that returns errors to HandlePublic.
func (s *Service) public(h api.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			api.WriteError(w, r, err)
		}
	}
}

// auditAs writes an audit entry attributed to u. Public routes have no
// principal, so it is put into the request context for Audit to find.
func (s *Service) auditAs(r *http.Request, u *store.User, action, target string, detail any) {
	p := &auth.Principal{UserID: u.ID, Username: u.Username, Role: auth.Role(u.Role)}
	s.srv.Audit(r.WithContext(auth.WithPrincipal(r.Context(), p)), action, target, detail)
}

func badRequest(msg string) error { return api.Error(http.StatusBadRequest, "bad_request", msg) }

// clientIP is the host part of RemoteAddr, which the root middleware of
// ovp-hub has already rewritten according to trusted_proxies.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type deviceInfo struct{ name, platform, appVersion string }

func checkDevice(name, platform, appVersion string) (deviceInfo, error) {
	d := deviceInfo{
		name:       validate.CleanString(strings.TrimSpace(name), maxNameRunes),
		platform:   platform,
		appVersion: validate.CleanString(strings.TrimSpace(appVersion), maxAppVersionRunes),
	}
	if d.name == "" {
		return d, badRequest("name must be 1 to 64 characters")
	}
	if platform != "ios" && platform != "android" {
		return d, badRequest(`platform must be "ios" or "android"`)
	}
	return d, nil
}

// hubURL is the address a phone should use: public_url, or the address the
// browser used to open the panel.
func (s *Service) hubURL(r *http.Request) string {
	if s.publicURL != "" {
		return s.publicURL
	}
	scheme := "http"
	if api.IsHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// hubName is what the app shows for this hub until the user renames it.
func (s *Service) hubName() string {
	if u, err := url.Parse(s.publicURL); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	if h, err := os.Hostname(); err == nil {
		if h = validate.CleanString(h, maxNameRunes); h != "" {
			return h
		}
	}
	return "OmniViewPlus"
}

type hubJSON struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	PushAvailable bool   `json:"push_available"`
}

func (s *Service) hubInfo(ctx context.Context) (hubJSON, error) {
	id, err := s.st.HubInstanceID(ctx)
	if err != nil {
		return hubJSON{}, err
	}
	push, err := s.st.HasEnabledChannelType(ctx, "app")
	if err != nil {
		return hubJSON{}, err
	}
	return hubJSON{ID: id, Name: s.hubName(), Version: meta.Version, PushAvailable: push}, nil
}
```

- [ ] **Step 5: 写 `hub/mobile/routes_pair.go`**

```go
package mobile

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func init() { routeSets = append(routeSets, (*Service).registerPairRoutes) }

func (s *Service) registerPairRoutes(srv *api.Server) {
	srv.Handle("POST /api/v1/mobile/pair/start", auth.RoleViewer, s.handlePairStart)
	srv.HandlePublic("POST /api/v1/mobile/pair/complete", s.public(s.handlePairComplete))
	srv.HandlePublic("POST /api/v1/mobile/login", s.public(s.handleLogin))
}

type pairStartJSON struct {
	Code      string `json:"code"`
	ExpiresAt int64  `json:"expires_at"`
	QR        string `json:"qr"`
	HubURL    string `json:"hub_url"`
}

type userJSON struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

type sessionJSON struct {
	Token       string   `json:"token"`
	WidgetToken string   `json:"widget_token"`
	DeviceID    int64    `json:"device_id"`
	User        userJSON `json:"user"`
	Hub         hubJSON  `json:"hub"`
}

func errSessionRequired() error {
	return api.Error(http.StatusForbidden, "session_required", "this action needs a signed-in session, not a token")
}

func (s *Service) handlePairStart(w http.ResponseWriter, r *http.Request) error {
	p, _ := auth.FromContext(r.Context())
	if p.ViaToken {
		return errSessionRequired()
	}
	code, expires, err := s.pair.start(p.UserID)
	if errors.Is(err, errTooManyCodes) {
		return api.Error(http.StatusTooManyRequests, "rate_limited", "too many pairing codes are open; try again in a few minutes")
	}
	if err != nil {
		return err
	}
	hub := s.hubURL(r)
	s.srv.Audit(r, "mobile.pair_start", "user:"+strconv.FormatInt(p.UserID, 10), nil)
	w.Header().Set("Cache-Control", "no-store")
	api.WriteJSON(w, http.StatusOK, pairStartJSON{
		Code:      code,
		ExpiresAt: expires.UnixMilli(),
		QR:        "ovp://pair?u=" + url.QueryEscape(hub) + "&c=" + code,
		HubURL:    hub,
	})
	return nil
}

func (s *Service) handlePairComplete(w http.ResponseWriter, r *http.Request) error {
	if ok, retry := s.completeLimit.allow(clientIP(r)); !ok {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
		return api.Error(http.StatusTooManyRequests, "rate_limited", "too many pairing attempts; try again later")
	}
	var in struct {
		Code       string `json:"code"`
		Name       string `json:"name"`
		Platform   string `json:"platform"`
		AppVersion string `json:"app_version"`
	}
	if err := api.DecodeJSON(r, &in); err != nil {
		return err
	}
	d, err := checkDevice(in.Name, in.Platform, in.AppVersion)
	if err != nil {
		return err
	}
	invalid := api.Error(http.StatusUnauthorized, "invalid_pair_code", "the pairing code is wrong or has expired; create a new one in the web panel")
	uid, err := s.pair.complete(normalizeCode(in.Code))
	if err != nil {
		s.srv.Audit(r, "mobile.pair_fail", "mobile", map[string]any{"reason": "code"})
		return invalid
	}
	u, err := s.st.UserByID(r.Context(), uid)
	if errors.Is(err, store.ErrNotFound) || (err == nil && u.Disabled) {
		s.srv.Audit(r, "mobile.pair_fail", "user:"+strconv.FormatInt(uid, 10), map[string]any{"reason": "user"})
		return invalid
	}
	if err != nil {
		return err
	}
	if u.MustChangePassword {
		return api.Error(http.StatusForbidden, "password_change_required", "change your password in the web panel first")
	}
	return s.issue(w, r, u, d, "mobile.pair")
}

func (s *Service) handleLogin(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Username   string `json:"username"`
		Password   string `json:"password"`
		TOTP       string `json:"totp"`
		Name       string `json:"name"`
		Platform   string `json:"platform"`
		AppVersion string `json:"app_version"`
	}
	if err := api.DecodeJSON(r, &in); err != nil {
		return err
	}
	d, err := checkDevice(in.Name, in.Platform, in.AppVersion)
	if err != nil {
		return err
	}
	name := validate.CleanString(strings.TrimSpace(in.Username), 64)
	ip := clientIP(r)
	u, err := s.auth.CheckLogin(r.Context(), name, in.Password, in.TOTP, ip)

	var locked *auth.LockedError
	switch {
	case errors.As(err, &locked):
		retry := int(locked.Until.Sub(s.clk.Now()).Seconds())
		if retry < 1 {
			retry = 1
		}
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		if locked.JustLocked {
			minutes := int(auth.LoginLockout.Minutes())
			s.srv.Audit(r, "login.locked", "user:"+name, map[string]any{"minutes": minutes, "via": "mobile"})
			s.srv.FireSecurity("Login locked after repeated failures", fmt.Sprintf(
				"User name: %s\nAddress: %s\nLocked for %d minutes after %d failed sign-in attempts (phone app).",
				name, ip, minutes, auth.LoginMaxFailures))
		}
		return api.Error(http.StatusTooManyRequests, "locked", "too many failed sign-in attempts; try again later")
	case errors.Is(err, auth.ErrInvalidCredentials):
		s.srv.Audit(r, "login.fail", "user:"+name, map[string]any{"reason": "credentials", "via": "mobile"})
		return api.Error(http.StatusUnauthorized, "invalid_credentials", "wrong user name or password")
	case errors.Is(err, auth.ErrTOTPRequired):
		return api.Error(http.StatusUnauthorized, "totp_required", "enter the code from your authenticator app")
	case errors.Is(err, auth.ErrInvalidTOTP):
		s.srv.Audit(r, "login.fail", "user:"+name, map[string]any{"reason": "totp", "via": "mobile"})
		return api.Error(http.StatusUnauthorized, "invalid_totp", "wrong verification code")
	case err != nil:
		return err
	}

	restricted, err := s.st.PasswordLoginRestricted(r.Context())
	if err != nil {
		return err
	}
	if restricted && u.Role != string(auth.RoleAdmin) {
		return api.Error(http.StatusForbidden, "password_login_disabled",
			"password sign-in is limited to administrators; pair this phone with the QR code in the web panel")
	}
	if u.MustChangePassword {
		return api.Error(http.StatusForbidden, "password_change_required", "change your password in the web panel first")
	}
	return s.issue(w, r, u, d, "mobile.login")
}

// issue creates the phone, audits it and writes the session response.
func (s *Service) issue(w http.ResponseWriter, r *http.Request, u *store.User, d deviceInfo, action string) error {
	toks, err := s.auth.IssueMobile(r.Context(), u.ID, d.name, d.platform, d.appVersion)
	if errors.Is(err, store.ErrMobileDeviceLimit) {
		return api.Error(http.StatusConflict, "too_many_devices",
			fmt.Sprintf("a user can have at most %d phones; revoke one in the web panel", store.MaxMobileDevicesPerUser))
	}
	if err != nil {
		return err
	}
	hub, err := s.hubInfo(r.Context())
	if err != nil {
		return err
	}
	s.auditAs(r, u, action, "mobile_device:"+strconv.FormatInt(toks.DeviceID, 10),
		map[string]any{"name": d.name, "platform": d.platform})
	w.Header().Set("Cache-Control", "no-store")
	api.WriteJSON(w, http.StatusOK, sessionJSON{
		Token:       toks.Token,
		WidgetToken: toks.WidgetToken,
		DeviceID:    toks.DeviceID,
		User:        userJSON{ID: u.ID, Username: u.Username, Role: u.Role},
		Hub:         hub,
	})
	return nil
}
```

- [ ] **Step 6: 运行，确认通过**

Run: `go test -tags nowebui ./hub/mobile/ -v`
Expected: 任务 4 的 7 个测试与本任务的 `TestPairStartNeedsACookieSession`、`TestPairStartReturnsCodeAndQR`、`TestPairCompleteIssuesWorkingTokens`、`TestPairCodeIsOneTimeAndExpires`、`TestPairCodeVoidedAfterFiveWrongCodes`、`TestPairCompleteIsRateLimitedPerAddress`、`TestPairCompleteValidatesBeforeUsingTheCode`、`TestPairCompleteRefusesDisabledUsers`、`TestMobileLoginIssuesTokensWithoutASession`、`TestMobileLoginValidatesBeforeCountingFailures`、`TestMobileLoginSharesTheWebLockout`、`TestMobileLoginHonoursAccountRules`、`TestTooManyPhones` 全部 `PASS`，且没有 `violates proto/openapi.yaml` 之类的契约报错。

Run: `go vet -tags nowebui ./hub/mobile/`
Expected: 无输出。

- [ ] **Step 7: 提交**

```bash
git add hub/mobile/mobile.go hub/mobile/routes_pair.go hub/mobile/env_test.go hub/mobile/routes_pair_test.go
git commit -m "feat(mobile): pair phones by QR code and sign them in with a password"
```

---

### Task 6: 推送注册、手机列表、吊销与退出登录

**Files:**
- Create: `hub/mobile/routes_devices.go`
- Test: `hub/mobile/routes_devices_test.go`

**Interfaces:**
- Consumes:
  - 任务 1：`store.MobilePush{Provider, Token, Env, MinSeverity, Privacy string}`、`(*Store).SetMobilePush(ctx, id, p) error`、`ListMobileDevices(ctx, userID)`、`DeleteMobileDevice(ctx, userID, id) error`（别人的或不存在 → `ErrNotFound`）、`MobileDeviceByTokenHash`。
  - 任务 2：`auth.BearerToken`、`auth.MobileTokenPrefix`、`(*auth.Service).AuthenticateMobile`、`auth.ErrUnauthenticated`。
  - 任务 5：`routeSets`、`(*Service).auditAs`、`hubInfo`、`badRequest`、`errSessionRequired`；测试辅助 `newTestEnv`、`(*testEnv).pair`、`bearer`、`withCookie`、`login`、`auditHas`、`mustStatus`、`itoa`、`session`。
  - 第 1 期计划 4：`Handle`、`api.Error`、`api.DecodeJSON`、`api.WriteJSON`、`auth.FromContext`；`hubtest` 的 `Do`、`Token`、`UserID`、`hubtest.ReadOnly`。
- Produces: 路由 `PUT /api/v1/mobile/push`、`DELETE /api/v1/mobile/self`、`GET /api/v1/me/mobile-devices`、`DELETE /api/v1/me/mobile-devices/{id}`；包内 `(*Service).callingPhone(r) (*store.MobileDevice, error)`。

**行为要点**

- `PUT /api/v1/mobile/push` 与 `DELETE /api/v1/mobile/self` 只认手机令牌：通用认证链已经认过身份，处理器再看 `Authorization` 里是不是 `ovp_mob_`，不是就 403 `mobile_token_required`（API 令牌、Cookie 会话都不行；小组件令牌在通用认证链就是 401）。
- 推送注册校验（失败 400 `bad_request`）：`min_severity` ∈ `info|warning|critical`，`privacy` ∈ `full|generic`；`token` 非空时 `provider` ∈ `apns|fcm`；APNs 令牌是 32–200 位十六进制（存成小写），`env` 必须是 `production` 或 `sandbox`；FCM 令牌是 1–4096 个可见 ASCII 字符（不含空白），`env` 一律存空串。`token` 为空表示注销（`provider`、`env` 被忽略）。审计 `mobile.push`，详情只有 `registered`、`provider`、`min_severity`、`privacy`，**不含推送令牌**。
- `GET /api/v1/me/mobile-devices`：任何凭据都可以（手机令牌也可以），只列自己的；`current` 标出发出本请求的那台手机；`push_enabled` 表示已注册推送令牌。不返回推送令牌本身。
- `DELETE /api/v1/me/mobile-devices/{id}`：只接受 Cookie 会话（403 `session_required`）；只能删自己的（别人的 → 404）；审计 `mobile.revoke`。
- `DELETE /api/v1/mobile/self`：删除发出请求的手机本身，审计 `mobile.sign_out`。

- [ ] **Step 1: 写失败的测试**

创建 `hub/mobile/routes_devices_test.go`：

```go
package mobile

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/ingest"
)

const apnsToken = "AB12CD34EF56AB12CD34EF56AB12CD34EF56AB12CD34EF56AB12CD34EF56AB12"

type pushStatus struct {
	Registered    bool `json:"registered"`
	PushAvailable bool `json:"push_available"`
}

func pushBody(provider, token, env, minSev, privacy string) map[string]string {
	return map[string]string{"provider": provider, "token": token, "env": env, "min_severity": minSev, "privacy": privacy}
}

func TestPushRegistration(t *testing.T) {
	e := newTestEnv(t)
	ctx := context.Background()
	phone := e.pair("viewer", "iPhone", "ios")

	var st pushStatus
	e.bearer(phone.Token, "PUT", "/api/v1/mobile/push", pushBody("apns", apnsToken, "sandbox", "critical", "generic")).
		mustStatus(http.StatusOK).JSON(&st)
	if !st.Registered || st.PushAvailable {
		t.Fatalf("status = %+v", st)
	}
	d, err := e.Store.MobileDeviceByTokenHash(ctx, ingest.HashToken(phone.Token))
	if err != nil || d.PushProvider != "apns" || d.PushToken != strings.ToLower(apnsToken) || d.PushEnv != "sandbox" ||
		d.PushMinSeverity != "critical" || d.PushPrivacy != "generic" {
		t.Fatalf("stored = %+v, %v", d, err)
	}
	e.auditHas("mobile.push", apnsToken, strings.ToLower(apnsToken))

	// FCM ignores env; an enabled app channel makes push available.
	err = e.Store.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO channels(name, type, config_enc, enabled, created_at) VALUES('phones', 'app', x'01', 1, 1)`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	fcm := "dQw4w9WgXcQ:APA91bH-example_token-123"
	e.bearer(phone.Token, "PUT", "/api/v1/mobile/push", pushBody("fcm", fcm, "sandbox", "info", "full")).
		mustStatus(http.StatusOK).JSON(&st)
	if !st.Registered || !st.PushAvailable {
		t.Fatalf("status = %+v", st)
	}
	d, _ = e.Store.MobileDeviceByTokenHash(ctx, ingest.HashToken(phone.Token))
	if d.PushProvider != "fcm" || d.PushToken != fcm || d.PushEnv != "" {
		t.Fatalf("stored = %+v", d)
	}

	// An empty token unregisters and keeps the preferences.
	e.bearer(phone.Token, "PUT", "/api/v1/mobile/push", pushBody("", "", "", "warning", "full")).
		mustStatus(http.StatusOK).JSON(&st)
	d, _ = e.Store.MobileDeviceByTokenHash(ctx, ingest.HashToken(phone.Token))
	if st.Registered || d.PushToken != "" || d.PushProvider != "" || d.PushMinSeverity != "warning" {
		t.Fatalf("after unregister: %+v, %+v", st, d)
	}
}

func TestPushRegistrationValidation(t *testing.T) {
	e := newTestEnv(t)
	phone := e.pair("viewer", "p", "android")
	for name, body := range map[string]map[string]string{
		"apns not hex":       pushBody("apns", strings.Repeat("z", 64), "production", "warning", "full"),
		"apns too short":     pushBody("apns", "abcdef", "production", "warning", "full"),
		"apns without env":   pushBody("apns", apnsToken, "", "warning", "full"),
		"fcm with a space":   pushBody("fcm", "abc def", "", "warning", "full"),
		"fcm too long":       pushBody("fcm", strings.Repeat("a", 4097), "", "warning", "full"),
		"unknown provider":   pushBody("pigeon", "abc", "", "warning", "full"),
		"bad severity":       pushBody("fcm", "abc", "", "loud", "full"),
		"bad privacy":        pushBody("fcm", "abc", "", "warning", "secret"),
		"missing severity":   {"provider": "fcm", "token": "abc", "privacy": "full"},
	} {
		if r := e.bearer(phone.Token, "PUT", "/api/v1/mobile/push", body); r.Status != 400 || r.ErrorCode() != "bad_request" {
			t.Errorf("%s: %d %q; want 400 bad_request", name, r.Status, r.ErrorCode())
		}
	}
}

func TestPhoneOnlyRoutesWantThePhoneToken(t *testing.T) {
	e := newTestEnv(t)
	phone := e.pair("viewer", "p", "android")
	body := pushBody("fcm", "abc", "", "warning", "full")
	if r := e.Do(auth.RoleViewer, "PUT", "/api/v1/mobile/push", body); r.Status != 403 || r.ErrorCode() != "mobile_token_required" {
		t.Fatalf("API token on /mobile/push: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.withCookie(e.login("viewer"), "DELETE", "/api/v1/mobile/self", nil); r.Status != 403 || r.ErrorCode() != "mobile_token_required" {
		t.Fatalf("cookie on /mobile/self: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.bearer(phone.WidgetToken, "PUT", "/api/v1/mobile/push", body); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("widget token on /mobile/push: %d %q", r.Status, r.ErrorCode())
	}
}

func TestPhoneTokenHasTheUsersRole(t *testing.T) {
	e := newTestEnv(t)
	viewer := e.pair("viewer", "v", "android")
	operator := e.pair("operator", "o", "ios")
	newDevice := map[string]string{"name": "web-1"}
	if r := e.bearer(viewer.Token, "POST", "/api/v1/devices", newDevice); r.Status != 403 || r.ErrorCode() != "forbidden" {
		t.Fatalf("viewer phone creating a device: %d %q", r.Status, r.ErrorCode())
	}
	// No Origin header: phone tokens, like API tokens, skip the CSRF check.
	e.bearer(operator.Token, "POST", "/api/v1/devices", newDevice).mustStatus(http.StatusCreated)
	if r := e.bearer(operator.WidgetToken, "GET", "/api/v1/me", nil); r.Status != 401 {
		t.Fatalf("widget token on /me: %d %q", r.Status, r.ErrorCode())
	}
}

func TestListAndRevokePhones(t *testing.T) {
	e := newTestEnv(t)
	first := e.pair("viewer", "first", "android")
	second := e.pair("viewer", "second", "ios")
	other := e.pair("operator", "theirs", "ios")
	e.bearer(first.Token, "PUT", "/api/v1/mobile/push", pushBody("fcm", "tok-1", "", "warning", "full")).mustStatus(http.StatusOK)

	type device struct {
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		Platform    string `json:"platform"`
		PushEnabled bool   `json:"push_enabled"`
		Current     bool   `json:"current"`
	}
	var list struct {
		Items      []device `json:"items"`
		NextCursor *string  `json:"next_cursor"`
	}
	viewerCookie := e.login("viewer")
	e.withCookie(viewerCookie, "GET", "/api/v1/me/mobile-devices", nil).mustStatus(http.StatusOK).JSON(&list)
	if len(list.Items) != 2 || list.NextCursor != nil || list.Items[0].Name != "first" || !list.Items[0].PushEnabled ||
		list.Items[1].PushEnabled || list.Items[0].Current || list.Items[1].Current {
		t.Fatalf("cookie list = %+v", list)
	}
	if strings.Contains(string(e.withCookie(viewerCookie, "GET", "/api/v1/me/mobile-devices", nil).Body), "tok-1") {
		t.Fatal("the list leaks the push token")
	}
	e.bearer(second.Token, "GET", "/api/v1/me/mobile-devices", nil).mustStatus(http.StatusOK).JSON(&list)
	if list.Items[0].Current || !list.Items[1].Current {
		t.Fatalf("phone list = %+v; want the second phone marked current", list)
	}

	path := "/api/v1/me/mobile-devices/" + itoa(first.DeviceID)
	if r := e.Do(auth.RoleViewer, "DELETE", path, nil); r.Status != 403 || r.ErrorCode() != "session_required" {
		t.Fatalf("revoke with an API token: %d %q", r.Status, r.ErrorCode())
	}
	if r := e.withCookie(e.login("operator"), "DELETE", path, nil); r.Status != 404 || r.ErrorCode() != "not_found" {
		t.Fatalf("revoke another user's phone: %d %q", r.Status, r.ErrorCode())
	}
	e.withCookie(viewerCookie, "DELETE", path, nil).mustStatus(http.StatusNoContent)
	if r := e.bearer(first.Token, "GET", "/api/v1/me", nil); r.Status != 401 {
		t.Fatalf("revoked phone token: %d", r.Status)
	}
	if _, _, err := e.svc.auth.AuthenticateMobile(context.Background(), first.WidgetToken); err == nil {
		t.Fatal("revoked widget token still works")
	}
	e.bearer(other.Token, "GET", "/api/v1/me", nil).mustStatus(http.StatusOK)
	if a := e.auditHas("mobile.revoke", first.Token); a == nil || a.Username != "viewer" || a.Target != "mobile_device:"+itoa(first.DeviceID) {
		t.Fatalf("audit entry = %+v", a)
	}
	if r := e.withCookie(viewerCookie, "DELETE", path, nil); r.Status != 404 {
		t.Fatalf("second revoke: %d", r.Status)
	}
}

func TestSignOutRemovesThePhone(t *testing.T) {
	e := newTestEnv(t)
	phone := e.pair("viewer", "p", "android")
	e.bearer(phone.Token, "DELETE", "/api/v1/mobile/self", nil).mustStatus(http.StatusNoContent)
	if r := e.bearer(phone.Token, "GET", "/api/v1/me", nil); r.Status != 401 {
		t.Fatalf("token after sign-out: %d", r.Status)
	}
	devs, _ := e.Store.ListMobileDevices(context.Background(), e.UserID(auth.RoleViewer))
	if len(devs) != 0 {
		t.Fatalf("phones after sign-out: %+v", devs)
	}
	if e.auditHas("mobile.sign_out", phone.Token) == nil {
		t.Fatal("sign-out was not audited")
	}
}

func TestReadOnlyTokenCannotChangePhones(t *testing.T) {
	e := newTestEnv(t)
	if r := e.Do(hubtest.ReadOnly, "DELETE", "/api/v1/me/mobile-devices/1", nil); r.Status != 403 || r.ErrorCode() != "read_only_token" {
		t.Fatalf("read-only token: %d %q", r.Status, r.ErrorCode())
	}
	e.Do(hubtest.ReadOnly, "GET", "/api/v1/me/mobile-devices", nil)
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/mobile/ -run 'Push|PhoneOnly|PhoneToken|ListAndRevoke|SignOut|ReadOnlyToken'`
Expected: FAIL，例如 `status 404; want 200`（路由尚未注册，请求落到 `/api/` 的 JSON 404）。

- [ ] **Step 3: 写实现**

创建 `hub/mobile/routes_devices.go`：

```go
package mobile

import (
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func init() { routeSets = append(routeSets, (*Service).registerDeviceRoutes) }

func (s *Service) registerDeviceRoutes(srv *api.Server) {
	srv.Handle("PUT /api/v1/mobile/push", auth.RoleViewer, s.handlePush)
	srv.Handle("DELETE /api/v1/mobile/self", auth.RoleViewer, s.handleSignOut)
	srv.Handle("GET /api/v1/me/mobile-devices", auth.RoleViewer, s.handleListMine)
	srv.Handle("DELETE /api/v1/me/mobile-devices/{id}", auth.RoleViewer, s.handleRevoke)
}

var (
	apnsTokenRe = regexp.MustCompile(`^[0-9a-fA-F]{32,200}$`)
	fcmTokenRe  = regexp.MustCompile(`^[!-~]{1,4096}$`)
)

// callingPhone returns the phone whose ovp_mob_ token authenticated r.
func (s *Service) callingPhone(r *http.Request) (*store.MobileDevice, error) {
	tok := auth.BearerToken(r)
	if !strings.HasPrefix(tok, auth.MobileTokenPrefix) {
		return nil, api.Error(http.StatusForbidden, "mobile_token_required", "this route is for the phone app; send its ovp_mob_ token")
	}
	_, dev, err := s.auth.AuthenticateMobile(r.Context(), tok)
	if errors.Is(err, auth.ErrUnauthenticated) { // revoked a moment ago
		return nil, api.Error(http.StatusUnauthorized, "unauthorized", "sign in or send a valid API token")
	}
	return dev, err
}

type pushStatusJSON struct {
	Registered    bool `json:"registered"`
	PushAvailable bool `json:"push_available"`
}

func (s *Service) handlePush(w http.ResponseWriter, r *http.Request) error {
	dev, err := s.callingPhone(r)
	if err != nil {
		return err
	}
	var in struct {
		Provider    string `json:"provider"`
		Token       string `json:"token"`
		Env         string `json:"env"`
		MinSeverity string `json:"min_severity"`
		Privacy     string `json:"privacy"`
	}
	if err := api.DecodeJSON(r, &in); err != nil {
		return err
	}
	p := store.MobilePush{MinSeverity: in.MinSeverity, Privacy: in.Privacy}
	switch in.MinSeverity {
	case "info", "warning", "critical":
	default:
		return badRequest(`min_severity must be "info", "warning" or "critical"`)
	}
	if in.Privacy != "full" && in.Privacy != "generic" {
		return badRequest(`privacy must be "full" or "generic"`)
	}
	if in.Token != "" {
		switch in.Provider {
		case "apns":
			if !apnsTokenRe.MatchString(in.Token) {
				return badRequest("an APNs device token is 32 to 200 hexadecimal characters")
			}
			if in.Env != "production" && in.Env != "sandbox" {
				return badRequest(`env must be "production" or "sandbox" for apns`)
			}
			p.Provider, p.Token, p.Env = "apns", strings.ToLower(in.Token), in.Env
		case "fcm":
			if !fcmTokenRe.MatchString(in.Token) {
				return badRequest("an FCM registration token is 1 to 4096 printable characters without spaces")
			}
			p.Provider, p.Token = "fcm", in.Token
		default:
			return badRequest(`provider must be "apns" or "fcm"`)
		}
	}
	if err := s.st.SetMobilePush(r.Context(), dev.ID, p); err != nil {
		return err
	}
	s.srv.Audit(r, "mobile.push", "mobile_device:"+strconv.FormatInt(dev.ID, 10), map[string]any{
		"registered": p.Token != "", "provider": p.Provider, "min_severity": p.MinSeverity, "privacy": p.Privacy,
	})
	hub, err := s.hubInfo(r.Context())
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, pushStatusJSON{Registered: p.Token != "", PushAvailable: hub.PushAvailable})
	return nil
}

func (s *Service) handleSignOut(w http.ResponseWriter, r *http.Request) error {
	dev, err := s.callingPhone(r)
	if err != nil {
		return err
	}
	if err := s.st.DeleteMobileDevice(r.Context(), dev.UserID, dev.ID); err != nil {
		return err
	}
	s.srv.Audit(r, "mobile.sign_out", "mobile_device:"+strconv.FormatInt(dev.ID, 10), map[string]any{"name": dev.Name})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

type mobileDeviceJSON struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	Platform        string `json:"platform"`
	AppVersion      string `json:"app_version"`
	LastSeen        int64  `json:"last_seen"`
	CreatedAt       int64  `json:"created_at"`
	PushEnabled     bool   `json:"push_enabled"`
	PushProvider    string `json:"push_provider"`
	PushMinSeverity string `json:"push_min_severity"`
	PushPrivacy     string `json:"push_privacy"`
	Current         bool   `json:"current"`
}

type mobileDeviceList struct {
	Items      []mobileDeviceJSON `json:"items"`
	NextCursor *string            `json:"next_cursor"`
}

func (s *Service) handleListMine(w http.ResponseWriter, r *http.Request) error {
	p, _ := auth.FromContext(r.Context())
	var current int64
	if tok := auth.BearerToken(r); strings.HasPrefix(tok, auth.MobileTokenPrefix) {
		if _, dev, err := s.auth.AuthenticateMobile(r.Context(), tok); err == nil {
			current = dev.ID
		}
	}
	devs, err := s.st.ListMobileDevices(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	out := mobileDeviceList{Items: []mobileDeviceJSON{}}
	for _, d := range devs {
		out.Items = append(out.Items, mobileDeviceJSON{
			ID: d.ID, Name: d.Name, Platform: d.Platform, AppVersion: d.AppVersion,
			LastSeen: d.LastSeen, CreatedAt: d.CreatedAt,
			PushEnabled: d.PushToken != "", PushProvider: d.PushProvider,
			PushMinSeverity: d.PushMinSeverity, PushPrivacy: d.PushPrivacy,
			Current: d.ID == current,
		})
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (s *Service) handleRevoke(w http.ResponseWriter, r *http.Request) error {
	p, _ := auth.FromContext(r.Context())
	if p.ViaToken {
		return errSessionRequired()
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		return api.Error(http.StatusNotFound, "not_found", "not found")
	}
	if err := s.st.DeleteMobileDevice(r.Context(), p.UserID, id); err != nil {
		return err // store.ErrNotFound renders as 404
	}
	s.srv.Audit(r, "mobile.revoke", "mobile_device:"+strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/mobile/ -v`
Expected: 新增的 `TestPushRegistration`、`TestPushRegistrationValidation`、`TestPhoneOnlyRoutesWantThePhoneToken`、`TestPhoneTokenHasTheUsersRole`、`TestListAndRevokePhones`、`TestSignOutRemovesThePhone`、`TestReadOnlyTokenCannotChangePhones` 与之前的测试全部 `PASS`。

- [ ] **Step 5: 提交**

```bash
git add hub/mobile/routes_devices.go hub/mobile/routes_devices_test.go
git commit -m "feat(mobile): push registration, phone list, revoke and sign-out"
```

---

### Task 7: 摘要接口与本包的契约扫表

**Files:**
- Create: `hub/mobile/summary.go`
- Test: `hub/mobile/summary_test.go`、`hub/mobile/contract_test.go`

**Interfaces:**
- Consumes:
  - 任务 1：`(*Store).MobileAlertSummary(ctx) (firing int, top *SummaryAlert, err error)`、`CountFailingProbes(ctx) (int, error)`、`type SummaryAlert struct{ ID int64; Severity, Title string; FiredAt int64 }`。
  - 任务 2：`(*auth.Service).AuthenticateMobile`、`auth.BearerToken`、`auth.ErrUnauthenticated`。
  - 任务 5：`Service` 的字段 `st`、`online`、`clk`、`auth`、`cacheMu`、`cache map[string]cachedSummary`，`type cachedSummary struct{ built time.Time; body []byte }`，`routeSets`、`(*Service).public`、`hubName()`、`badRequest`、`maxNameRunes`；测试辅助 `newTestEnv`、`withOnline`、`withConfig`、`pair`、`bearer`、`withCookie`、`login`、`anon`、`mustStatus`、`itoa`。
  - 第 1 期：`(*Store).ListDevices(ctx) ([]store.Device, error)`（`Device{ID int64; Name string; …}`）、`LatestValue(deviceID int64, metric, label string) (store.Latest, bool)`、`LatestLabels(deviceID int64, metric string) []store.Latest`、`CreateDevice(ctx, name, group, tokenHash, fingerprint string) (int64, error)`、`AppendSamples([]store.SamplePoint)`、`Flush(ctx) error`、`store.SamplePoint{DeviceID int64; Metric, Label string; TS int64; Value float64}`；`proto/metrics` 的 `CPUUsage`、`MemUsage`、`DiskUsage`；`(*api.Server).Routes() []api.Route`（`Route{Pattern string; Min auth.Role; Public bool}`）；`hubtest.SpecPath()`、`hubtest.ReadOnly`、`hubtest.Anonymous`。
- Produces: 路由 `GET /api/v1/mobile/summary`（`HandlePublic` 登记，路由内自行认证）。

**行为要点**

- 认证：`Authorization: Bearer ovp_mob_…` 或 `ovp_wgt_…`，经 `AuthenticateMobile`；其他一切（API 令牌、Cookie、无凭据、已吊销）→ 401 `unauthorized`。用户须改密 → 403 `password_change_required`。
- `?devices=` 可选，逗号分隔的正整数 ID，最多 4 个，重复的只算一次；格式不对或超过 4 个 → 400 `bad_request`；不存在的 ID 直接略过。
- 计数：`online`/`offline` 按全部设备与 `OnlineChecker` 计算；`firing` 为进行中告警数；`probes_down` 为最近一次失败的已启用探测数。设备的 `cpu`、`mem` 取最新值，`disk_max` 取各挂载点 `disk.usage` 最新值的最大者，都保留 1 位小数；设备离线或没有数据时为 `null`。
- `top_alert`：级别最高、同级最新的进行中告警，标题截到 80 个字符；没有时为 `null`。名称截到 64 个字符。
- 响应体按「设备 ID 列表」缓存 10 秒（摘要内容与调用者无关，所有用户看到的设备与告警相同），带 `Cache-Control: private, max-age=10`。编码后超过 4096 字节时从末尾逐个去掉设备，仍超过再把告警标题截到 20 个字符（按上面的截断规则正常不会发生）。

- [ ] **Step 1: 写失败的测试**

创建 `hub/mobile/summary_test.go`：

```go
package mobile

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/store"
)

type fakeOnline map[int64]bool

func (f fakeOnline) Online(id int64) bool { return f[id] }

type summary struct {
	At      int64  `json:"at"`
	HubName string `json:"hub_name"`
	Counts  struct {
		Online     int `json:"online"`
		Offline    int `json:"offline"`
		Firing     int `json:"firing"`
		ProbesDown int `json:"probes_down"`
	} `json:"counts"`
	Devices []struct {
		ID      int64    `json:"id"`
		Name    string   `json:"name"`
		Online  bool     `json:"online"`
		CPU     *float64 `json:"cpu"`
		Mem     *float64 `json:"mem"`
		DiskMax *float64 `json:"disk_max"`
	} `json:"devices"`
	TopAlert *struct {
		ID       int64  `json:"id"`
		Severity string `json:"severity"`
		Title    string `json:"title"`
		FiredAt  int64  `json:"fired_at"`
	} `json:"top_alert"`
}

type summaryFixture struct {
	*testEnv
	phone   session
	nas, pi int64
}

func (e *testEnv) exec(query string, args ...any) {
	e.t.Helper()
	err := e.Store.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
	if err != nil {
		e.t.Fatalf("%s: %v", query, err)
	}
}

// fireAlert inserts a firing alert; dev nil stores NULL (an alert of a hub-run probe).
func (e *testEnv) fireAlert(dev any, key, severity, title string, firedAt int64) {
	e.exec(`INSERT INTO alerts(device_id, key, kind, severity, title, detail, fired_at) VALUES(?,?,?,?,?,?,?)`,
		dev, key, "metric", severity, title, "", firedAt)
}

func newSummaryFixture(t *testing.T) *summaryFixture {
	t.Helper()
	online := fakeOnline{}
	e := newTestEnv(t, withOnline(online), withConfig(func(c *config.Config) { c.PublicURL = "https://home.example.com" }))
	ctx := context.Background()
	nas, err := e.Store.CreateDevice(ctx, "nas", "", "hash-nas", "")
	if err != nil {
		t.Fatal(err)
	}
	pi, err := e.Store.CreateDevice(ctx, "pi", "", "hash-pi", "")
	if err != nil {
		t.Fatal(err)
	}
	online[nas] = true
	now := e.Clock.Now().UnixMilli()
	e.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: nas, Metric: "cpu.usage", TS: now, Value: 12.54},
		{DeviceID: nas, Metric: "mem.usage", TS: now, Value: 48.1},
		{DeviceID: nas, Metric: "disk.usage", Label: "/", TS: now, Value: 40},
		{DeviceID: nas, Metric: "disk.usage", Label: "/data", TS: now, Value: 71.04},
		{DeviceID: pi, Metric: "cpu.usage", TS: now, Value: 99},
	})
	if err := e.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	e.fireAlert(nas, "k1", "warning", "warm", now-5000)
	e.fireAlert(nas, "k2", "critical", "nas offline", now-1000)
	e.exec(`INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, created_at) VALUES(?,?,?,?,?,?,?)`,
		nas, "web", "tcp", "127.0.0.1:1", 1, 0, 1)
	return &summaryFixture{testEnv: e, phone: e.pair("viewer", "iPhone", "ios"), nas: nas, pi: pi}
}

func (f *summaryFixture) get(token, query string) (summary, *resp) {
	f.t.Helper()
	r := f.bearer(token, "GET", "/api/v1/mobile/summary"+query, nil).mustStatus(http.StatusOK)
	var s summary
	r.JSON(&s)
	return s, r
}

func TestSummaryContent(t *testing.T) {
	f := newSummaryFixture(t)
	s, r := f.get(f.phone.WidgetToken, "?devices="+itoa(f.nas)+","+itoa(f.pi))
	if r.Header.Get("Cache-Control") != "private, max-age=10" {
		t.Fatalf("Cache-Control = %q", r.Header.Get("Cache-Control"))
	}
	if s.At != f.Clock.Now().UnixMilli() || s.HubName != "home.example.com" {
		t.Fatalf("at %d, hub_name %q", s.At, s.HubName)
	}
	if c := s.Counts; c.Online != 1 || c.Offline != 1 || c.Firing != 2 || c.ProbesDown != 1 {
		t.Fatalf("counts = %+v", c)
	}
	if len(s.Devices) != 2 {
		t.Fatalf("devices = %+v", s.Devices)
	}
	nas, pi := s.Devices[0], s.Devices[1]
	if nas.ID != f.nas || nas.Name != "nas" || !nas.Online || nas.CPU == nil || *nas.CPU != 12.5 ||
		nas.Mem == nil || *nas.Mem != 48.1 || nas.DiskMax == nil || *nas.DiskMax != 71 {
		t.Fatalf("nas = %+v", nas)
	}
	if pi.ID != f.pi || pi.Online || pi.CPU != nil || pi.Mem != nil || pi.DiskMax != nil {
		t.Fatalf("offline pi = %+v; want nulls", pi)
	}
	if s.TopAlert == nil || s.TopAlert.Title != "nas offline" || s.TopAlert.Severity != "critical" {
		t.Fatalf("top_alert = %+v", s.TopAlert)
	}

	// The phone token works too; without ?devices= the list is empty, not null.
	s, r = f.get(f.phone.Token, "")
	if len(s.Devices) != 0 || !strings.Contains(string(r.Body), `"devices":[]`) {
		t.Fatalf("without ?devices=: %s", r.Body)
	}
}

func TestSummaryWithoutAlerts(t *testing.T) {
	e := newTestEnv(t)
	phone := e.pair("viewer", "p", "android")
	r := e.bearer(phone.WidgetToken, "GET", "/api/v1/mobile/summary", nil).mustStatus(http.StatusOK)
	if !strings.Contains(string(r.Body), `"top_alert":null`) {
		t.Fatalf("body = %s", r.Body)
	}
}

func TestSummaryIsCachedForTenSeconds(t *testing.T) {
	f := newSummaryFixture(t)
	first, _ := f.get(f.phone.WidgetToken, "")
	f.fireAlert(f.nas, "k3", "critical", "newer", f.Clock.Now().UnixMilli())
	f.Clock.Advance(9 * time.Second)
	cached, _ := f.get(f.phone.WidgetToken, "")
	if cached.At != first.At || cached.Counts.Firing != 2 {
		t.Fatalf("within 10 s: %+v; want the cached %+v", cached, first)
	}
	withDevice, _ := f.get(f.phone.WidgetToken, "?devices="+itoa(f.nas))
	if withDevice.Counts.Firing != 3 {
		t.Fatalf("another device list shares the cache entry: %+v", withDevice.Counts)
	}
	f.Clock.Advance(time.Second)
	fresh, _ := f.get(f.phone.WidgetToken, "")
	if fresh.At == first.At || fresh.Counts.Firing != 3 || fresh.TopAlert.Title != "newer" {
		t.Fatalf("after 10 s: %+v", fresh)
	}
}

func TestSummaryAcceptsOnlyPhoneTokens(t *testing.T) {
	f := newSummaryFixture(t)
	path := "/api/v1/mobile/summary"
	if r := f.anon("GET", path, nil); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("anonymous: %d %q", r.Status, r.ErrorCode())
	}
	if r := f.Do(auth.RoleAdmin, "GET", path, nil); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("API token: %d %q", r.Status, r.ErrorCode())
	}
	if r := f.withCookie(f.login("viewer"), "GET", path, nil); r.Status != 401 {
		t.Fatalf("cookie session: %d %q", r.Status, r.ErrorCode())
	}
	if r := f.bearer(auth.WidgetTokenPrefix+strings.Repeat("x", 43), "GET", path, nil); r.Status != 401 {
		t.Fatalf("made-up widget token: %d", r.Status)
	}
	// The widget token opens nothing else.
	for _, p := range []string{"/api/v1/me", "/api/v1/me/mobile-devices", "/api/v1/devices"} {
		if r := f.bearer(f.phone.WidgetToken, "GET", p, nil); r.Status != 401 {
			t.Errorf("widget token on %s: %d", p, r.Status)
		}
	}
	// Revoking the phone stops the widget at once.
	f.bearer(f.phone.Token, "DELETE", "/api/v1/mobile/self", nil).mustStatus(http.StatusNoContent)
	if r := f.bearer(f.phone.WidgetToken, "GET", path, nil); r.Status != 401 || r.ErrorCode() != "unauthorized" {
		t.Fatalf("widget token of a revoked phone: %d %q", r.Status, r.ErrorCode())
	}
}

func TestSummaryDevicesParameter(t *testing.T) {
	f := newSummaryFixture(t)
	for _, q := range []string{"1,2,3,4,5", "a", "0", "1,,2", "-1"} {
		if r := f.bearer(f.phone.WidgetToken, "GET", "/api/v1/mobile/summary?devices="+q, nil); r.Status != 400 || r.ErrorCode() != "bad_request" {
			t.Errorf("devices=%s: %d %q; want 400 bad_request", q, r.Status, r.ErrorCode())
		}
	}
	s, _ := f.get(f.phone.WidgetToken, "?devices=999,"+itoa(f.nas)+","+itoa(f.nas))
	if len(s.Devices) != 1 || s.Devices[0].ID != f.nas {
		t.Fatalf("unknown and repeated ids: %+v", s.Devices)
	}
}

func TestSummaryStaysUnderFourKiB(t *testing.T) {
	online := fakeOnline{}
	e := newTestEnv(t, withOnline(online))
	ctx := context.Background()
	var ids []string
	for i := 0; i < 4; i++ {
		id, err := e.Store.CreateDevice(ctx, strings.Repeat("监", 64)+itoa(int64(i)), "", "h"+itoa(int64(i)), "")
		if err != nil {
			t.Fatal(err)
		}
		online[id] = true
		ids = append(ids, itoa(id))
	}
	e.fireAlert(nil, "long", "critical", strings.Repeat("告", 500), e.Clock.Now().UnixMilli())
	phone := e.pair("viewer", "p", "ios")
	r := e.bearer(phone.WidgetToken, "GET", "/api/v1/mobile/summary?devices="+strings.Join(ids, ","), nil).mustStatus(http.StatusOK)
	if len(r.Body) > 4096 {
		t.Fatalf("summary is %d bytes", len(r.Body))
	}
	var s summary
	r.JSON(&s)
	if len(s.Devices) != 4 || utf8.RuneCountInString(s.TopAlert.Title) > 80 || utf8.RuneCountInString(s.Devices[0].Name) > 64 {
		t.Fatalf("truncation: %d devices, title %d runes, name %d runes",
			len(s.Devices), utf8.RuneCountInString(s.TopAlert.Title), utf8.RuneCountInString(s.Devices[0].Name))
	}
}
```

`fireAlert(nil, …)` 写入 `device_id` 为 NULL 的告警，依赖第 2 期把 `alerts.device_id` 改为可空（服务端探测的告警，规格 19.3 约定）。

创建 `hub/mobile/contract_test.go`：

```go
package mobile

import (
	"net/http"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

func isMobileRoute(pattern string) bool {
	_, path, _ := strings.Cut(pattern, " ")
	return strings.HasPrefix(path, "/api/v1/mobile/") || strings.HasPrefix(path, "/api/v1/me/mobile-devices")
}

// Every phone route is described, and the code and the description agree on
// who may call it (public vs x-min-role).
func TestMobileRoutesMatchOpenAPI(t *testing.T) {
	e := newTestEnv(t)
	doc, err := openapi3.NewLoader().LoadFromFile(hubtest.SpecPath())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range e.Server.Routes() {
		if !isMobileRoute(r.Pattern) {
			continue
		}
		n++
		method, path, _ := strings.Cut(r.Pattern, " ")
		item := doc.Paths.Value(path)
		if item == nil || item.GetOperation(method) == nil {
			t.Errorf("%s is not described in proto/openapi.yaml", r.Pattern)
			continue
		}
		op := item.GetOperation(method)
		public := op.Security != nil && len(*op.Security) == 0
		role, _ := op.Extensions["x-min-role"].(string)
		if public != r.Public || (!public && role != string(r.Min)) {
			t.Errorf("%s: code says public=%v min=%q, openapi.yaml says public=%v x-min-role=%q", r.Pattern, r.Public, r.Min, public, role)
		}
	}
	if n != 8 {
		t.Fatalf("%d phone routes registered; want 8", n)
	}
}

func TestMobileRoutesWithoutCredentials(t *testing.T) {
	e := newTestEnv(t)
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/mobile/pair/start"},
		{"PUT", "/api/v1/mobile/push"},
		{"DELETE", "/api/v1/mobile/self"},
		{"GET", "/api/v1/me/mobile-devices"},
		{"DELETE", "/api/v1/me/mobile-devices/1"},
		{"GET", "/api/v1/mobile/summary"},
	} {
		if r := e.Do(hubtest.Anonymous, c.method, c.path, map[string]any{}); r.Status != 401 || r.ErrorCode() != "unauthorized" {
			t.Errorf("anonymous %s %s: %d %q; want 401 unauthorized", c.method, c.path, r.Status, r.ErrorCode())
		}
	}
	// The two sign-in routes are public: an empty body is a validation error, not a 401.
	for _, p := range []string{"/api/v1/mobile/pair/complete", "/api/v1/mobile/login"} {
		if r := e.Do(hubtest.Anonymous, "POST", p, map[string]any{}); r.Status != 400 || r.ErrorCode() != "bad_request" {
			t.Errorf("anonymous POST %s: %d %q; want 400 bad_request", p, r.Status, r.ErrorCode())
		}
	}
}

func TestMobileRoutesAndTokenScopes(t *testing.T) {
	e := newTestEnv(t)
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/mobile/pair/start"},
		{"PUT", "/api/v1/mobile/push"},
		{"DELETE", "/api/v1/mobile/self"},
		{"DELETE", "/api/v1/me/mobile-devices/1"},
	} {
		if r := e.Do(hubtest.ReadOnly, c.method, c.path, map[string]any{}); r.Status != 403 || r.ErrorCode() != "read_only_token" {
			t.Errorf("read-only token %s %s: %d %q", c.method, c.path, r.Status, r.ErrorCode())
		}
	}
	// viewer is the lowest role of every phone route.
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin} {
		if r := e.Do(role, "GET", "/api/v1/me/mobile-devices", nil); r.Status != http.StatusOK {
			t.Errorf("%s: GET /me/mobile-devices = %d", role, r.Status)
		}
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test -tags nowebui ./hub/mobile/ -run 'Summary|MobileRoutes'`
Expected: FAIL：`TestMobileRoutesMatchOpenAPI` 报 `7 phone routes registered; want 8`，摘要测试报 `status 404; want 200`。

- [ ] **Step 3: 写实现**

创建 `hub/mobile/summary.go`：

```go
package mobile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	summaryTTL        = 10 * time.Second
	summaryMaxBytes   = 4096
	summaryMaxDevices = 4
	summaryTitleRunes = 80
)

func init() { routeSets = append(routeSets, (*Service).registerSummaryRoutes) }

// The summary accepts the widget token, which the generic authentication
// rejects, so it is registered as public and authenticates by itself.
func (s *Service) registerSummaryRoutes(srv *api.Server) {
	srv.HandlePublic("GET /api/v1/mobile/summary", s.public(s.handleSummary))
}

type summaryCounts struct {
	Online     int `json:"online"`
	Offline    int `json:"offline"`
	Firing     int `json:"firing"`
	ProbesDown int `json:"probes_down"`
}

type summaryDevice struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Online  bool     `json:"online"`
	CPU     *float64 `json:"cpu"`
	Mem     *float64 `json:"mem"`
	DiskMax *float64 `json:"disk_max"`
}

type summaryAlert struct {
	ID       int64  `json:"id"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	FiredAt  int64  `json:"fired_at"`
}

type summaryJSON struct {
	At       int64           `json:"at"`
	HubName  string          `json:"hub_name"`
	Counts   summaryCounts   `json:"counts"`
	Devices  []summaryDevice `json:"devices"`
	TopAlert *summaryAlert   `json:"top_alert"`
}

func (s *Service) handleSummary(w http.ResponseWriter, r *http.Request) error {
	a, _, err := s.auth.AuthenticateMobile(r.Context(), auth.BearerToken(r))
	if errors.Is(err, auth.ErrUnauthenticated) {
		return api.Error(http.StatusUnauthorized, "unauthorized", "send the phone or widget token of a paired phone")
	}
	if err != nil {
		return err
	}
	if a.User.MustChangePassword {
		return api.Error(http.StatusForbidden, "password_change_required", "change your password first")
	}
	ids, err := parseDeviceIDs(r.URL.Query().Get("devices"))
	if err != nil {
		return err
	}
	body, err := s.summaryBody(r.Context(), ids)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, max-age=10")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	return nil
}

func parseDeviceIDs(raw string) ([]int64, error) {
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	if len(parts) > summaryMaxDevices {
		return nil, badRequest("devices takes at most 4 ids")
	}
	var ids []int64
	seen := map[int64]bool{}
	for _, p := range parts {
		id, err := strconv.ParseInt(p, 10, 64)
		if err != nil || id <= 0 {
			return nil, badRequest("devices must be comma-separated device ids, e.g. 1,2")
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// summaryBody returns the encoded summary for the device list, from the
// cache when it is younger than summaryTTL.
func (s *Service) summaryBody(ctx context.Context, ids []int64) ([]byte, error) {
	key := fmt.Sprint(ids)
	now := s.clk.Now()
	s.cacheMu.Lock()
	if c, ok := s.cache[key]; ok && now.Sub(c.built) < summaryTTL {
		s.cacheMu.Unlock()
		return c.body, nil
	}
	s.cacheMu.Unlock()

	sum, err := s.buildSummary(ctx, ids, now)
	if err != nil {
		return nil, err
	}
	body, err := encodeSummary(sum)
	if err != nil {
		return nil, err
	}
	s.cacheMu.Lock()
	for k, c := range s.cache {
		if now.Sub(c.built) >= summaryTTL {
			delete(s.cache, k)
		}
	}
	s.cache[key] = cachedSummary{built: now, body: body}
	s.cacheMu.Unlock()
	return body, nil
}

func (s *Service) isOnline(id int64) bool { return s.online != nil && s.online.Online(id) }

func (s *Service) buildSummary(ctx context.Context, ids []int64, now time.Time) (summaryJSON, error) {
	out := summaryJSON{At: now.UnixMilli(), HubName: s.hubName(), Devices: []summaryDevice{}}
	devs, err := s.st.ListDevices(ctx)
	if err != nil {
		return out, err
	}
	names := make(map[int64]string, len(devs))
	for _, d := range devs {
		names[d.ID] = d.Name
		if s.isOnline(d.ID) {
			out.Counts.Online++
		} else {
			out.Counts.Offline++
		}
	}
	for _, id := range ids {
		name, ok := names[id]
		if !ok {
			continue
		}
		d := summaryDevice{ID: id, Name: validate.CleanString(name, maxNameRunes), Online: s.isOnline(id)}
		if d.Online {
			d.CPU = s.latest(id, metrics.CPUUsage)
			d.Mem = s.latest(id, metrics.MemUsage)
			d.DiskMax = s.diskMax(id)
		}
		out.Devices = append(out.Devices, d)
	}
	firing, top, err := s.st.MobileAlertSummary(ctx)
	if err != nil {
		return out, err
	}
	out.Counts.Firing = firing
	if top != nil {
		out.TopAlert = &summaryAlert{ID: top.ID, Severity: top.Severity,
			Title: validate.CleanString(top.Title, summaryTitleRunes), FiredAt: top.FiredAt}
	}
	if out.Counts.ProbesDown, err = s.st.CountFailingProbes(ctx); err != nil {
		return out, err
	}
	return out, nil
}

func round1(v float64) *float64 {
	r := math.Round(v*10) / 10
	return &r
}

func (s *Service) latest(id int64, metric string) *float64 {
	if l, ok := s.st.LatestValue(id, metric, ""); ok {
		return round1(l.Value)
	}
	return nil
}

func (s *Service) diskMax(id int64) *float64 {
	var best *float64
	for _, l := range s.st.LatestLabels(id, metrics.DiskUsage) {
		if best == nil || l.Value > *best {
			v := l.Value
			best = &v
		}
	}
	if best == nil {
		return nil
	}
	return round1(*best)
}

// encodeSummary marshals the summary and keeps it within summaryMaxBytes.
func encodeSummary(sum summaryJSON) ([]byte, error) {
	for {
		body, err := json.Marshal(sum)
		if err != nil || len(body) <= summaryMaxBytes {
			return body, err
		}
		switch {
		case len(sum.Devices) > 0:
			sum.Devices = sum.Devices[:len(sum.Devices)-1]
		case sum.TopAlert != nil && len(sum.TopAlert.Title) > 0:
			short := *sum.TopAlert
			short.Title = validate.CleanString(short.Title, 20)
			if short.Title == sum.TopAlert.Title {
				return body, nil
			}
			sum.TopAlert = &short
		default:
			return body, nil
		}
	}
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -tags nowebui ./hub/mobile/ -v`
Expected: `TestSummaryContent`、`TestSummaryWithoutAlerts`、`TestSummaryIsCachedForTenSeconds`、`TestSummaryAcceptsOnlyPhoneTokens`、`TestSummaryDevicesParameter`、`TestSummaryStaysUnderFourKiB`、`TestMobileRoutesMatchOpenAPI`、`TestMobileRoutesWithoutCredentials`、`TestMobileRoutesAndTokenScopes` 与前两个任务的测试全部 `PASS`。

Run: `go test -tags nowebui ./hub/... && go vet -tags nowebui ./hub/mobile/`
Expected: 全部 `ok`，`go vet` 无输出。

- [ ] **Step 5: 提交**

```bash
git add hub/mobile/summary.go hub/mobile/summary_test.go hub/mobile/contract_test.go
git commit -m "feat(mobile): widget summary with phone and widget token access"
```

---

### Task 8: `app` 通知渠道

**Files:**
- Modify: `proto/meta/meta.go`（文件末尾追加一个变量声明）
- Modify: `hub/notify/notify.go`（整类型替换 `Message`）
- Modify: `hub/alert/state.go`（整函数替换 `(*Engine).message`）、`hub/alert/escalate.go`（整函数替换 `(*escalator).message`）
- Modify: `hub/alert/engine_test.go`、`hub/alert/escalate_test.go`（期望值加 `AlertID`）
- Create: `hub/notify/app.go`
- Test: `hub/notify/app_test.go`

**Interfaces:**
- Consumes:
  - 任务 1：`(*store.Store).ListPushTargets(ctx, userIDs []int64) ([]store.PushTarget, error)`（只含已注册推送、用户未禁用的手机；`PushTarget{DeviceID, UserID int64; UserRole, UserLocale, Provider, Token, Env, MinSeverity, Privacy string}`）、`ClearMobilePush(ctx, provider, token string) error`、`HubInstanceID(ctx) (string, error)`、`CreateMobileDevice`、`SetMobilePush`、`store.MobilePush`。
  - 第 1 期计划 5（`hub/notify`）：`Message`、`Channel` 接口（`Type() string`、`Validate(config json.RawMessage) error`、`Send(ctx, config json.RawMessage, msg Message) error`）、`EventFired`、`EventResolved`、`EventTest`、`EventSecurity`、`(Message).Subject() string`、`SeverityAtLeast(sev, min string) bool`、`ValidSeverity(s string) bool`、`decodeConfig(raw, v) error`（拒绝未知字段）、`validateHTTPURL(field, s string) error`、`postJSON(ctx, url string, header http.Header, payload any) (int, []byte, error)`（错误里不带地址；非 2xx 不算错误）、`errPermanent`（分发器不重试包装了它的错误）。分发器对其他错误按 2、8、30 秒重试，每次发送 10 秒超时。
  - 第 1 期计划 5 与第 2 期计划 3（`hub/alert`）：`func (e *Engine) message(event string, a *store.Alert, nowMS int64) notify.Message`、`func (x *escalator) message(c store.EscalationCandidate, now time.Time) notify.Message`（`EscalationCandidate.AlertID int64`）。
- Produces:

```go
// proto/meta
var PushRelayURL = ""

// hub/notify
type Message struct{ Event, Severity, Title, Body, Device, URL string; At time.Time; AlertID int64 }
const AppType = "app"
type AppChannel struct{ /* … */ }
func NewAppChannel(st *store.Store, defaultRelay string) *AppChannel   // implements Channel
```

**行为要点**

- `notify.Message` 新增 `AlertID int64`（见 Step 1 的完整类型）。谁来填：告警引擎 `(*Engine).message` 对 `fired`、`resolved`、`repeat` 填 `a.ID`；第 2 期的升级器 `(*escalator).message` 对 `escalated` 填 `c.AlertID`；分发器不改消息，`Send` 把调用方给的 `Message` 原样排进每个渠道的队列，回退发送也用同一条消息，所以 `AlertID` 一路带到渠道；分发器自己构造的 `Test`、`Security` 消息不对应告警，`AlertID` 为 0。其他渠道忽略这个字段。第 5 期计划 2 若再给 `Message` 加字段（如 `HTML`），保留 `AlertID`。`app` 渠道用它生成 `data.alert_id` 与 `collapse_key`，App 据此从通知打开告警详情页。
- 配置 `{"user_ids": [], "relay": ""}`（严格解码）。`user_ids` 最多 100 个正整数且不重复，空表示全部用户。`relay` 为空时用 `defaultRelay`（`ovp-hub` 传 `meta.PushRelayURL`）；两者都为空 → 校验失败，错误文本以 `push relay is not configured` 开头（网页把它显示为「尚未配置推送中继」）。地址必须是 http(s)，末尾 `/` 去掉，请求发往 `<relay>/v1/push`。
- 选手机：`ListPushTargets(user_ids)`；`security` 事件只发给管理员的手机；`test` 事件发给全部选中的手机（不看最低级别）；其余事件（`fired`、`resolved`、`repeat`、第 2 期的 `escalated`）只发给 `SeverityAtLeast(msg.Severity, 手机的 push_min_severity)` 的手机。没有目标手机时什么也不发，返回 `nil`。
- 构造推送（中继接口第 5.2 节的一条 `message`）：
  - 共同：`provider`、`token`、`env`（APNs 缺省 `production`；FCM 为空）、`data = {"hub": <实例 ID>, "event": <msg.Event>}`，`msg.AlertID > 0` 时再加 `"alert_id": "<id>"` 并设 `collapse_key = "alert-<id>"`。
  - `privacy=full`：`title = msg.Subject()`（如 `[CRITICAL] Disk almost full: nas (/data)`）截到 120 个字符；`body` 为 `msg.Body`（为空时用 `msg.Device`）把连续空白压成一个空格后截到 180 个字符（按 Unicode 码点，截断时以 `…` 结尾、总长仍不超过 180）；`severity = msg.Severity`。
  - `privacy=generic`：`title = "OmniViewPlus"`；`body` 为「有新的告警」，用户语言为 `en` 时为 `You have a new alert`；**不带** `severity`；`data` 与 `collapse_key` 同上（不含标题、正文、设备名）。
- 每 100 条一批 `POST`。结果逐条处理：`ok` 计成功；`invalid_token` 调 `ClearMobilePush(provider, token)` 清掉那台手机的注册；其他计失败。记一行日志 `notify: app push`，只有数量，不含标题、正文、令牌。
- 返回值：没有一条成功且有失败（含中继不可达、非 200、响应条数不对）→ 返回错误，让分发器重试；有任何一条成功，或失败的只有 `invalid_token` → `nil`。配置无效 → 包装 `errPermanent` 的错误（不重试）。

- [ ] **Step 1: 加 `PushRelayURL` 与 `AlertID`**

在 `proto/meta/meta.go` 文件末尾追加：

```go

// PushRelayURL is the base URL of the push relay that notification channels
// of type "app" use when they do not name one. Release builds can set it with
//   -ldflags "-X github.com/tsix2019/omniviewplus/proto/meta.PushRelayURL=https://relay.example.com"
// It is empty by default: no relay is built in until the maintainer runs one.
var PushRelayURL = ""
```

在 `hub/notify/notify.go` 里把整个 `Message` 类型替换为（若任务 0 发现第 2 期给它加过别的字段，保留那些字段）：

```go
// Message is one notification, independent of any channel format.
type Message struct {
	Event    string // fired | resolved | repeat | test | security (phase 2 adds escalated)
	Severity string
	Title    string
	Body     string // plain text, may span lines
	Device   string
	URL      string // link into the panel; empty when public_url is empty
	At       time.Time
	AlertID  int64 // the alert this message is about; 0 for test and security messages
}
```

在 `hub/alert/state.go` 里把整个 `(*Engine).message` 替换为：

```go
// message builds the notification for an alert. At is always "now", because
// channel signatures are computed from it; the firing time goes into the body.
func (e *Engine) message(event string, a *store.Alert, nowMS int64) notify.Message {
	m := notify.Message{Event: event, Severity: a.Severity, Title: a.Title, Body: a.Detail, Device: a.DeviceName,
		At: time.UnixMilli(nowMS), AlertID: a.ID}
	switch event {
	case notify.EventResolved:
		lasted := (time.Duration(nowMS-a.FiredAt) * time.Millisecond).Round(time.Second)
		m.Body = fmt.Sprintf("Recovered after %s. %s", lasted, a.Detail)
	case notify.EventRepeat:
		m.Body = a.Detail + "\nFiring since " + time.UnixMilli(a.FiredAt).UTC().Format("2006-01-02 15:04:05") + " UTC"
	}
	if e.publicURL != "" {
		m.URL = strings.TrimRight(e.publicURL, "/") + "/devices/" + strconv.FormatInt(a.DeviceID, 10)
	}
	return m
}
```

（若任务 0 发现第 2 期改过这个函数的其他部分，只在 `notify.Message{…}` 字面量里加 `AlertID: a.ID`，其余保留现状。）

在 `hub/alert/escalate.go` 里把整个 `(*escalator).message` 替换为：

```go
func (x *escalator) message(c store.EscalationCandidate, now time.Time) notify.Message {
	firing := time.Duration(now.UnixMilli()-c.FiredAt) * time.Millisecond
	body := fmt.Sprintf("Firing for %s and not acknowledged.", firing.Round(time.Second))
	if c.Detail != "" {
		body = c.Detail + "\n" + body
	}
	link := ""
	if x.publicURL != "" {
		link = strings.TrimRight(x.publicURL, "/") + "/alerts"
	}
	return notify.Message{
		Event: "escalated", Severity: c.Severity, Title: c.Title,
		Body: body, Device: c.DeviceName, URL: link, At: now, AlertID: c.AlertID,
	}
}
```

更新两处期望值：`hub/alert/engine_test.go` 的 `TestFiredAlertAndMessageContent` 中，把 `want := notify.Message{…}` 语句换成

```go
	want := notify.Message{Event: notify.EventFired, Severity: "warning", Title: "Disk almost full: web-1 (/data)",
		Body: "disk.usage{/data} = 95.46 (threshold > 90)", Device: "web-1",
		URL: fmt.Sprintf("https://mon.example.com/devices/%d", dev), AlertID: a.ID}
```

`hub/alert/escalate_test.go` 的 `TestEscalatesOnceAfterDelay` 中，把 `want := notify.Message{…}` 语句换成

```go
	want := notify.Message{
		Event: "escalated", Severity: "critical", Title: "CPU high",
		Body:   "cpu.usage = 97 (> 90)\nFiring for 10m0s and not acknowledged.",
		Device: "web-1", URL: "https://mon.example.com/alerts", At: firedAt.Add(600 * time.Second),
		AlertID: a,
	}
```

Run: `go test -tags nowebui ./hub/alert/ ./hub/notify/ ./proto/...`
Expected: 全部 `ok`。若还有别的测试用 `==` 或 `reflect.DeepEqual` 比较整条 `notify.Message` 而失败（输出里 `got` 比 `want` 多一个 `AlertID:<n>`），按同样方式在那条 `want` 里补上对应告警的 ID，再运行到全部 `ok`。

- [ ] **Step 2: 写失败的测试**

创建 `hub/notify/app_test.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type appFixture struct {
	t     *testing.T
	ctx   context.Context
	st    *store.Store
	relay *httptest.Server
	ch    *AppChannel

	mu    sync.Mutex
	reqs  []relayRequest
	reply func(req relayRequest) (int, any)
}

func allOK(req relayRequest) (int, any) {
	res := make([]relayResult, len(req.Messages))
	for i := range res {
		res[i].OK = true
	}
	return http.StatusOK, relayResponse{Results: res}
}

func newAppFixture(t *testing.T) *appFixture {
	t.Helper()
	f := &appFixture{t: t, ctx: context.Background(), reply: allOK}
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	st, err := store.Open(f.ctx, filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	f.st = st
	f.relay = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/push" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			http.NotFound(w, r)
			return
		}
		var req relayRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		f.reqs = append(f.reqs, req)
		reply := f.reply
		f.mu.Unlock()
		status, body := reply(req)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(f.relay.Close)
	f.ch = NewAppChannel(st, "")
	return f
}

func (f *appFixture) config(userIDs ...int64) json.RawMessage {
	if userIDs == nil {
		userIDs = []int64{}
	}
	raw, _ := json.Marshal(map[string]any{"user_ids": userIDs, "relay": f.relay.URL + "/"})
	return raw
}

func (f *appFixture) user(name, role, locale string) int64 {
	f.t.Helper()
	id, err := f.st.CreateUser(f.ctx, name, "x", role, false, 1)
	if err != nil {
		f.t.Fatal(err)
	}
	if locale != "" {
		if err := f.st.SetUserLocale(f.ctx, id, locale); err != nil {
			f.t.Fatal(err)
		}
	}
	return id
}

func (f *appFixture) phone(uid int64, provider, token, env, minSev, privacy string) int64 {
	f.t.Helper()
	id, err := f.st.CreateMobileDevice(f.ctx, uid, "phone", "android", "", "h-"+token, "w-"+token, 1)
	if err != nil {
		f.t.Fatal(err)
	}
	if err := f.st.SetMobilePush(f.ctx, id, store.MobilePush{Provider: provider, Token: token, Env: env, MinSeverity: minSev, Privacy: privacy}); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// take returns the messages the relay received since the last call.
func (f *appFixture) take() (batches []int, msgs []relayMessage) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range f.reqs {
		batches = append(batches, len(r.Messages))
		msgs = append(msgs, r.Messages...)
	}
	f.reqs = nil
	return batches, msgs
}

func tokens(msgs []relayMessage) string {
	var out []string
	for _, m := range msgs {
		out = append(out, m.Token)
	}
	return strings.Join(out, ",")
}

var firedMsg = Message{Event: EventFired, Severity: "critical", Title: "Disk almost full: nas (/data)",
	Body: strings.Repeat("磁", 200), Device: "nas", AlertID: 9, At: time.Unix(1_790_000_000, 0)}

func TestAppValidate(t *testing.T) {
	f := newAppFixture(t)
	if err := f.ch.Validate(json.RawMessage(`{"user_ids":[],"relay":""}`)); err == nil || !strings.HasPrefix(err.Error(), "push relay is not configured") {
		t.Fatalf("no relay anywhere: err = %v", err)
	}
	withDefault := NewAppChannel(f.st, "https://relay.example.com")
	if err := withDefault.Validate(json.RawMessage(`{}`)); err != nil {
		t.Fatalf("built-in relay: %v", err)
	}
	if err := f.ch.Validate(f.config(1, 2)); err != nil {
		t.Fatalf("valid config: %v", err)
	}
	many := make([]int64, 101)
	for i := range many {
		many[i] = int64(i + 1)
	}
	for name, raw := range map[string]string{
		"ftp relay":     `{"relay":"ftp://relay.example.com"}`,
		"zero user id":  `{"user_ids":[0],"relay":"https://r.example.com"}`,
		"duplicate ids": `{"user_ids":[1,1],"relay":"https://r.example.com"}`,
		"unknown field": `{"relay":"https://r.example.com","topic":"x"}`,
		"too many ids":  string(f.config(many...)),
	} {
		if err := f.ch.Validate(json.RawMessage(raw)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := f.ch.Send(f.ctx, json.RawMessage(`{"relay":""}`), firedMsg); !errors.Is(err, errPermanent) {
		t.Fatalf("Send with an invalid config: err = %v; want errPermanent", err)
	}
	if f.ch.Type() != "app" || AppType != "app" {
		t.Fatal("type name")
	}
}

func TestAppFullAndGenericPayloads(t *testing.T) {
	f := newAppFixture(t)
	hub, _ := f.st.HubInstanceID(f.ctx)
	admin := f.user("root", "admin", "")
	alice := f.user("alice", "viewer", "zh-CN")
	bob := f.user("bob", "viewer", "en")
	f.phone(admin, "apns", "aa11", "sandbox", "warning", "full")
	f.phone(alice, "fcm", "alice-tok", "", "info", "generic")
	f.phone(bob, "apns", "bb22", "", "info", "generic")

	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Fatal(err)
	}
	_, msgs := f.take()
	if len(msgs) != 3 {
		t.Fatalf("sent %d messages; want 3", len(msgs))
	}
	full, zh, en := msgs[0], msgs[1], msgs[2]
	wantData := map[string]string{"alert_id": "9", "hub": hub, "event": "fired"}

	if full.Provider != "apns" || full.Token != "aa11" || full.Env != "sandbox" || full.Severity != "critical" ||
		full.Title != "[CRITICAL] Disk almost full: nas (/data)" || full.CollapseKey != "alert-9" || fmt.Sprint(full.Data) != fmt.Sprint(wantData) {
		t.Fatalf("full = %+v", full)
	}
	if utf8.RuneCountInString(full.Body) != 180 || !strings.HasSuffix(full.Body, "…") || !strings.HasPrefix(full.Body, "磁磁") {
		t.Fatalf("full body has %d runes: %q", utf8.RuneCountInString(full.Body), full.Body)
	}

	if zh.Title != "OmniViewPlus" || zh.Body != "有新的告警" || zh.Severity != "" || zh.Env != "" ||
		zh.CollapseKey != "alert-9" || fmt.Sprint(zh.Data) != fmt.Sprint(wantData) {
		t.Fatalf("generic zh-CN = %+v", zh)
	}
	if en.Body != "You have a new alert" || en.Env != "production" {
		t.Fatalf("generic en = %+v", en)
	}
	for _, m := range []relayMessage{zh, en} {
		raw, _ := json.Marshal(m)
		if strings.Contains(string(raw), "nas") || strings.Contains(string(raw), "Disk") || strings.Contains(string(raw), "磁") {
			t.Fatalf("generic push leaks alert content: %s", raw)
		}
	}

	// A message without an alert has no alert_id and no collapse key; an empty body falls back to the device.
	if err := f.ch.Send(f.ctx, f.config(admin), Message{Event: EventTest, Severity: "info", Title: "Test notification", Device: "hub"}); err != nil {
		t.Fatal(err)
	}
	_, msgs = f.take()
	if len(msgs) != 1 || msgs[0].CollapseKey != "" || msgs[0].Data["alert_id"] != "" || msgs[0].Body != "hub" || msgs[0].Data["event"] != "test" {
		t.Fatalf("test message = %+v", msgs)
	}
}

func TestAppChoosesPhones(t *testing.T) {
	f := newAppFixture(t)
	admin := f.user("root", "admin", "")
	viewer := f.user("eve", "viewer", "")
	operator := f.user("op", "operator", "")
	f.phone(admin, "fcm", "A", "", "warning", "full")
	f.phone(viewer, "fcm", "V", "", "critical", "full")
	f.phone(operator, "fcm", "O", "", "info", "full")

	send := func(cfg json.RawMessage, m Message) string {
		t.Helper()
		if err := f.ch.Send(f.ctx, cfg, m); err != nil {
			t.Fatal(err)
		}
		_, msgs := f.take()
		return tokens(msgs)
	}
	warning := Message{Event: EventFired, Severity: "warning", Title: "t", AlertID: 1}
	if got := send(f.config(), warning); got != "A,O" {
		t.Errorf("warning to everyone reached %q; want A,O", got)
	}
	critical := warning
	critical.Severity = "critical"
	if got := send(f.config(viewer), critical); got != "V" {
		t.Errorf("critical to the viewer reached %q; want V", got)
	}
	resolved := warning
	resolved.Event = EventResolved
	if got := send(f.config(), resolved); got != "A,O" {
		t.Errorf("resolved reached %q; want A,O", got)
	}
	if got := send(f.config(), Message{Event: EventSecurity, Severity: "critical", Title: "Login locked"}); got != "A" {
		t.Errorf("security event reached %q; want only the admin's phone", got)
	}
	if got := send(f.config(), Message{Event: EventTest, Severity: "info", Title: "Test"}); got != "A,V,O" {
		t.Errorf("test message reached %q; want every phone", got)
	}
	disabled := true
	if err := f.st.UpdateUserAdmin(f.ctx, operator, nil, &disabled); err != nil {
		t.Fatal(err)
	}
	if got := send(f.config(), warning); got != "A" {
		t.Errorf("with the operator disabled: %q; want A", got)
	}
	// Nothing to send: no request at all.
	if err := f.ch.Send(f.ctx, f.config(viewer), Message{Event: EventFired, Severity: "info", Title: "t"}); err != nil {
		t.Fatal(err)
	}
	if batches, _ := f.take(); len(batches) != 0 {
		t.Fatalf("requests without targets: %v", batches)
	}
}

func TestAppClearsInvalidTokens(t *testing.T) {
	f := newAppFixture(t)
	u := f.user("u", "viewer", "")
	f.phone(u, "apns", "dead01", "", "info", "full")
	f.phone(u, "fcm", "alive", "", "info", "full")
	f.reply = func(req relayRequest) (int, any) {
		return http.StatusOK, relayResponse{Results: []relayResult{{OK: false, Error: "invalid_token"}, {OK: true}}}
	}
	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Fatalf("Send = %v; want nil", err)
	}
	left, err := f.st.ListPushTargets(f.ctx, nil)
	if err != nil || len(left) != 1 || left[0].Token != "alive" {
		t.Fatalf("targets after cleanup = %+v, %v", left, err)
	}

	// Only invalid tokens: nothing to retry.
	f.reply = func(req relayRequest) (int, any) {
		return http.StatusOK, relayResponse{Results: []relayResult{{Error: "invalid_token"}}}
	}
	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Fatalf("only invalid tokens: %v", err)
	}
	if left, _ := f.st.ListPushTargets(f.ctx, nil); len(left) != 0 {
		t.Fatalf("targets = %+v; want none", left)
	}
}

func TestAppErrorsAreRetried(t *testing.T) {
	f := newAppFixture(t)
	u := f.user("u", "viewer", "")
	f.phone(u, "fcm", "one", "", "info", "full")
	f.phone(u, "fcm", "two", "", "info", "full")
	for name, reply := range map[string]func(relayRequest) (int, any){
		"http 503":        func(relayRequest) (int, any) { return http.StatusServiceUnavailable, map[string]string{"error": "down"} },
		"all rate limited": func(relayRequest) (int, any) {
			return http.StatusOK, relayResponse{Results: []relayResult{{Error: "rate_limited"}, {Error: "provider_error"}}}
		},
		"short result list": func(relayRequest) (int, any) { return http.StatusOK, relayResponse{Results: []relayResult{{OK: true}}} },
	} {
		f.reply = reply
		err := f.ch.Send(f.ctx, f.config(), firedMsg)
		if err == nil || errors.Is(err, errPermanent) {
			t.Errorf("%s: err = %v; want a retryable error", name, err)
		}
	}
	f.reply = func(relayRequest) (int, any) {
		return http.StatusOK, relayResponse{Results: []relayResult{{OK: true}, {Error: "provider_error"}}}
	}
	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Errorf("one delivered: err = %v; want nil", err)
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	raw, _ := json.Marshal(map[string]any{"relay": gone.URL})
	if err := f.ch.Send(f.ctx, raw, firedMsg); err == nil || errors.Is(err, errPermanent) {
		t.Errorf("unreachable relay: err = %v; want a retryable error", err)
	}
}

func TestAppSendsBatchesOfOneHundred(t *testing.T) {
	f := newAppFixture(t)
	for u := 0; u < 6; u++ {
		uid := f.user(fmt.Sprintf("u%d", u), "viewer", "")
		for p := 0; p < 17; p++ {
			f.phone(uid, "fcm", fmt.Sprintf("t-%d-%d", u, p), "", "info", "full")
		}
	}
	if err := f.ch.Send(f.ctx, f.config(), firedMsg); err != nil {
		t.Fatal(err)
	}
	if batches, _ := f.take(); fmt.Sprint(batches) != "[100 2]" {
		t.Fatalf("batches = %v; want [100 2]", batches)
	}
}

func TestAppUsesTheBuiltInRelay(t *testing.T) {
	f := newAppFixture(t)
	f.phone(f.user("u", "viewer", ""), "fcm", "tok", "", "info", "full")
	ch := NewAppChannel(f.st, f.relay.URL)
	if err := ch.Send(f.ctx, json.RawMessage(`{"user_ids":[]}`), firedMsg); err != nil {
		t.Fatal(err)
	}
	if _, msgs := f.take(); len(msgs) != 1 {
		t.Fatalf("built-in relay received %d messages", len(msgs))
	}
}
```

- [ ] **Step 3: 运行，确认失败**

Run: `go test -tags nowebui ./hub/notify/ -run App`
Expected: 编译失败，输出含 `undefined: relayRequest`、`undefined: NewAppChannel`、`undefined: AppType`。

- [ ] **Step 4: 写实现**

创建 `hub/notify/app.go`：

```go
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// AppType is the channel type of the phone app channel.
const AppType = "app"

const (
	appBatch       = 100 // the relay accepts at most 100 messages per request
	appTitleRunes  = 120
	appBodyRunes   = 180
	appMaxUserIDs  = 100
	appGenericZH   = "有新的告警"
	appGenericEN   = "You have a new alert"
	appGenericName = "OmniViewPlus"
)

type appConfig struct {
	UserIDs []int64 `json:"user_ids"`
	Relay   string  `json:"relay"`
}

// The wire format of POST <relay>/v1/push (spec phase 4, section 5.2).
type relayMessage struct {
	Provider    string            `json:"provider"`
	Token       string            `json:"token"`
	Env         string            `json:"env,omitempty"`
	Title       string            `json:"title"`
	Body        string            `json:"body"`
	Severity    string            `json:"severity,omitempty"`
	Data        map[string]string `json:"data"`
	CollapseKey string            `json:"collapse_key,omitempty"`
}

type relayRequest struct {
	Messages []relayMessage `json:"messages"`
}

type relayResult struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

type relayResponse struct {
	Results []relayResult `json:"results"`
}

// AppChannel pushes alerts to paired phones through the push relay. Unlike
// the other channels it needs the store: the phones and their push
// registrations live in mobile_devices. ovp-hub registers it at start-up.
type AppChannel struct {
	st           *store.Store
	defaultRelay string
}

// NewAppChannel returns the app channel. defaultRelay is used by channels
// whose config leaves relay empty (meta.PushRelayURL in ovp-hub).
func NewAppChannel(st *store.Store, defaultRelay string) *AppChannel {
	return &AppChannel{st: st, defaultRelay: strings.TrimSpace(defaultRelay)}
}

func (c *AppChannel) Type() string { return AppType }

func (c *AppChannel) Validate(raw json.RawMessage) error {
	_, _, err := c.decode(raw)
	return err
}

// decode checks the config and returns it with the relay base URL to use.
func (c *AppChannel) decode(raw json.RawMessage) (appConfig, string, error) {
	var cfg appConfig
	if err := decodeConfig(raw, &cfg); err != nil {
		return cfg, "", err
	}
	if len(cfg.UserIDs) > appMaxUserIDs {
		return cfg, "", fmt.Errorf("user_ids takes at most %d users", appMaxUserIDs)
	}
	seen := map[int64]bool{}
	for _, id := range cfg.UserIDs {
		if id <= 0 || seen[id] {
			return cfg, "", errors.New("user_ids must be distinct user ids")
		}
		seen[id] = true
	}
	relay := strings.TrimSpace(cfg.Relay)
	if relay == "" {
		relay = c.defaultRelay
	}
	if relay == "" {
		return cfg, "", errors.New("push relay is not configured: this hub has no built-in relay, so set relay to the address of a push relay, or use ntfy or Bark instead")
	}
	if err := validateHTTPURL("relay", relay); err != nil {
		return cfg, "", err
	}
	return cfg, strings.TrimRight(relay, "/"), nil
}

func (c *AppChannel) Send(ctx context.Context, raw json.RawMessage, msg Message) error {
	cfg, relay, err := c.decode(raw)
	if err != nil {
		return fmt.Errorf("%w: %v", errPermanent, err)
	}
	all, err := c.st.ListPushTargets(ctx, cfg.UserIDs)
	if err != nil {
		return err
	}
	targets := selectPhones(all, msg)
	if len(targets) == 0 {
		return nil
	}
	hub, err := c.st.HubInstanceID(ctx)
	if err != nil {
		return err
	}
	msgs := make([]relayMessage, len(targets))
	for i, t := range targets {
		msgs[i] = buildPush(t, msg, hub)
	}

	var delivered, invalid, failed int
	var lastErr error
	for start := 0; start < len(msgs); start += appBatch {
		end := min(start+appBatch, len(msgs))
		results, err := c.post(ctx, relay, msgs[start:end])
		if err != nil {
			failed += end - start
			lastErr = err
			continue
		}
		for i, r := range results {
			switch {
			case r.OK:
				delivered++
			case r.Error == "invalid_token":
				invalid++
				t := targets[start+i]
				if err := c.st.ClearMobilePush(ctx, t.Provider, t.Token); err != nil {
					slog.Warn("notify: app: clear push token", "device", t.DeviceID, "err", err)
				}
			default:
				failed++
			}
		}
	}
	slog.Info("notify: app push", "phones", len(targets), "delivered", delivered, "invalid_tokens", invalid, "failed", failed)
	if delivered == 0 && failed > 0 {
		if lastErr != nil {
			return lastErr
		}
		return fmt.Errorf("app: the relay delivered to none of %d phones", failed)
	}
	return nil
}

func (c *AppChannel) post(ctx context.Context, relay string, msgs []relayMessage) ([]relayResult, error) {
	status, body, err := postJSON(ctx, relay+"/v1/push", nil, relayRequest{Messages: msgs})
	if err != nil {
		return nil, fmt.Errorf("app: %w", err)
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("app: relay answered http %d", status)
	}
	var resp relayResponse
	if err := json.Unmarshal(body, &resp); err != nil || len(resp.Results) != len(msgs) {
		return nil, errors.New("app: unexpected relay response")
	}
	return resp.Results, nil
}

// selectPhones applies the per-phone filters: security events reach the
// administrators only, test messages every phone, everything else the
// phones whose minimum severity the message meets.
func selectPhones(all []store.PushTarget, msg Message) []store.PushTarget {
	var out []store.PushTarget
	for _, t := range all {
		switch msg.Event {
		case EventSecurity:
			if t.UserRole != "admin" {
				continue
			}
		case EventTest:
		default:
			if !SeverityAtLeast(msg.Severity, t.MinSeverity) {
				continue
			}
		}
		out = append(out, t)
	}
	return out
}

// buildPush makes the relay message for one phone. With privacy "generic"
// nothing about the alert leaves the hub except its id.
func buildPush(t store.PushTarget, msg Message, hub string) relayMessage {
	m := relayMessage{
		Provider: t.Provider,
		Token:    t.Token,
		Env:      t.Env,
		Data:     map[string]string{"hub": hub, "event": msg.Event},
	}
	if t.Provider == "apns" && m.Env == "" {
		m.Env = "production"
	}
	if msg.AlertID > 0 {
		id := strconv.FormatInt(msg.AlertID, 10)
		m.Data["alert_id"] = id
		m.CollapseKey = "alert-" + id
	}
	if t.Privacy == "generic" {
		m.Title = appGenericName
		m.Body = appGenericZH
		if t.UserLocale == "en" {
			m.Body = appGenericEN
		}
		return m
	}
	m.Title = truncateRunes(msg.Subject(), appTitleRunes)
	body := msg.Body
	if strings.TrimSpace(body) == "" {
		body = msg.Device
	}
	m.Body = truncateRunes(strings.Join(strings.Fields(body), " "), appBodyRunes)
	if ValidSeverity(msg.Severity) {
		m.Severity = msg.Severity
	}
	return m
}

// truncateRunes keeps at most max characters, ending in "…" when cut.
func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max-1]) + "…"
}
```

- [ ] **Step 5: 运行，确认通过**

Run: `go test -tags nowebui ./hub/notify/ -run App -v`
Expected: `TestAppValidate`、`TestAppFullAndGenericPayloads`、`TestAppChoosesPhones`、`TestAppClearsInvalidTokens`、`TestAppErrorsAreRetried`、`TestAppSendsBatchesOfOneHundred`、`TestAppUsesTheBuiltInRelay` 全部 `PASS`。

Run: `go test -tags nowebui ./hub/... ./proto/...`
Expected: 全部 `ok`。第 1 期 `TestRegistry` 之类断言「已注册渠道类型」的测试不受影响：`app` 渠道不在 `init()` 里注册，只在 `ovp-hub` 启动时注册（任务 9）。

- [ ] **Step 6: 提交**

```bash
git add proto/meta/meta.go hub/notify/notify.go hub/notify/app.go hub/notify/app_test.go hub/alert/state.go hub/alert/escalate.go hub/alert/engine_test.go hub/alert/escalate_test.go
git commit -m "feat(notify): app channel that pushes to paired phones through the relay"
```

---

### Task 9: 装配到 `ovp-hub`、渠道路由的端到端测试、发布时注入中继地址

**Files:**
- Modify: `hub/cmd/ovp-hub/` 下含 `// wire:alert` 标记的文件
- Create: `hub/notify/apptest/channel_routes_test.go`（只有测试的独立包，见下方说明）
- Modify: `scripts/build.sh`（整文件替换）、`.goreleaser.yaml`（`id: hub` 的 `ldflags` 列表）、`.github/workflows/release.yml`（「Build, sign and publish」一步）

**Interfaces:**
- Consumes:
  - 任务 5–7：`mobile.New(mobile.Options{Store, Ingest, Clock, PublicURL}) *mobile.Service`、`(*mobile.Service).RegisterRoutes(*api.Server)`。
  - 任务 8：`notify.NewAppChannel(st *store.Store, defaultRelay string) *notify.AppChannel`、`meta.PushRelayURL`。
  - 第 1 期计划 5：`notify.Register(c Channel)`、`notify.NewDispatcher(st, box, clk) *Dispatcher`、`(*Dispatcher).Close()`、`alert.NewEngine(st *store.Store, ing *ingest.Hub, n *notify.Dispatcher, bus *stream.Bus, clk clock.Clock, publicURL string) *Engine`、`(*Engine).RegisterRoutes(*api.Server)`；渠道路由 `POST /api/v1/channels`（201 `Channel`，校验失败 400 `bad_request`，消息为 `config: <Validate 的错误>`）、`POST /api/v1/channels/{id}/test`（200 `{ok, error?}`）。
  - 第 1 期规格 19.2 的装配约定：`// wire:alert` 所在函数可用 `a.st`、`a.clk`、`a.cfg.PublicURL`、`a.ing`、`a.api`；装配顺序 `api.New → notify.NewDispatcher → alert.NewEngine（RegisterRoutes）→ …`。
  - 第 1 期计划 1 的 `scripts/build.sh`、第 1 期计划 7 的 `.goreleaser.yaml` 与 `release.yml`。
- Produces: `ovp-hub serve` 提供全部手机路由并能创建 `app` 渠道；构建时环境变量 `OVP_PUSH_RELAY_URL` 注入 `meta.PushRelayURL`（发布工作流从仓库变量 `vars.OVP_PUSH_RELAY_URL` 取值，未设置时为空）。

`app` 渠道带着存储依赖，不能像其他渠道那样在 `init()` 里注册；它在 `ovp-hub` 启动时注册进全局渠道表。为了不让这次注册影响 `hub/notify`、`hub/alert` 里断言「已注册类型列表」的既有测试，端到端测试放在只有测试文件的独立目录 `hub/notify/apptest`，它有自己的测试二进制和渠道表。

- [ ] **Step 1: 定位装配点**

Run: `grep -rn "wire:alert\|alert.NewEngine\|RegisterRoutes(" hub/cmd/ovp-hub/`
Expected: 找到 `// wire:alert` 标记，以及第 1 期计划 5 在它附近加的 `alert.NewEngine(…)` 与 `….RegisterRoutes(a.api)`。

- [ ] **Step 2: 写失败的端到端测试**

创建 `hub/notify/apptest/channel_routes_test.go`：

```go
// Package apptest checks the app channel through the channel routes. It is a
// test-only package so that registering the app channel does not leak into
// the channel registry of the hub/notify and hub/alert tests.
package apptest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/alert"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func newEnv(t *testing.T, defaultRelay string) *hubtest.Env {
	t.Helper()
	e := hubtest.New(t)
	notify.Register(notify.NewAppChannel(e.Store, defaultRelay))
	disp := notify.NewDispatcher(e.Store, e.Secret, e.Clock)
	t.Cleanup(disp.Close)
	alert.NewEngine(e.Store, e.Ingest, disp, e.Bus, e.Clock, "").RegisterRoutes(e.Server)
	return e
}

func createApp(e *hubtest.Env, config string) *hubtest.Response {
	return e.Do(auth.RoleOperator, "POST", "/api/v1/channels", map[string]any{
		"name": "phones", "type": "app", "config": json.RawMessage(config),
	})
}

func TestAppChannelNeedsARelay(t *testing.T) {
	e := newEnv(t, "")
	r := createApp(e, `{"user_ids":[]}`)
	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	r.JSON(&body)
	if r.Status != http.StatusBadRequest || r.ErrorCode() != "bad_request" || !strings.Contains(body.Error.Message, "push relay is not configured") {
		t.Fatalf("app channel without a relay: %d %s", r.Status, r.Body)
	}
	if r := createApp(e, `{"user_ids":[],"relay":"https://relay.example.com"}`); r.Status != http.StatusCreated {
		t.Fatalf("app channel with a relay: %d %s", r.Status, r.Body)
	}
}

func TestAppChannelWithTheBuiltInRelay(t *testing.T) {
	e := newEnv(t, "https://relay.example.com")
	if r := createApp(e, `{}`); r.Status != http.StatusCreated {
		t.Fatalf("app channel using the built-in relay: %d %s", r.Status, r.Body)
	}
}

func TestAppChannelTestMessageReachesThePhone(t *testing.T) {
	var mu sync.Mutex
	var got []map[string]any
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []map[string]any `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		mu.Lock()
		got = append(got, req.Messages...)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"ok":true}]}`))
	}))
	defer relay.Close()

	e := newEnv(t, "")
	ctx := context.Background()
	uid := e.UserID(auth.RoleViewer)
	phone, err := e.Store.CreateMobileDevice(ctx, uid, "Pixel", "android", "0.5.0", "h1", "w1", hubtest.StartMS)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Store.SetMobilePush(ctx, phone, store.MobilePush{Provider: "fcm", Token: "fcm-token", MinSeverity: "critical", Privacy: "full"}); err != nil {
		t.Fatal(err)
	}

	r := createApp(e, `{"user_ids":[],"relay":"`+relay.URL+`"}`)
	if r.Status != http.StatusCreated {
		t.Fatalf("create: %d %s", r.Status, r.Body)
	}
	var ch struct {
		ID int64 `json:"id"`
	}
	r.JSON(&ch)
	var res struct {
		OK bool `json:"ok"`
	}
	e.Do(auth.RoleOperator, "POST", "/api/v1/channels/"+strconv.FormatInt(ch.ID, 10)+"/test", nil).JSON(&res)
	mu.Lock()
	defer mu.Unlock()
	if !res.OK || len(got) != 1 || got[0]["token"] != "fcm-token" || got[0]["title"] != "[TEST] Test notification" {
		t.Fatalf("test send ok=%v, relay received %v", res.OK, got)
	}
}
```

- [ ] **Step 3: 运行，确认测试通过（渠道代码已在任务 8 完成）**

Run: `go test -tags nowebui ./hub/notify/apptest/ -v`
Expected: `TestAppChannelNeedsARelay`、`TestAppChannelWithTheBuiltInRelay`、`TestAppChannelTestMessageReachesThePhone` 全部 `PASS`。这一步证明渠道路由、加密存储配置、测试发送与 `app` 渠道能串起来；接下来把同样的注册放进 `ovp-hub`。

- [ ] **Step 4: 装配**

在 `// wire:alert` 标记处、告警引擎的 `RegisterRoutes(a.api)` 语句之后加入：

```go
	// Phase 4: phones. The app channel needs the store, so it is registered
	// here and not from an init function like the other channel types.
	notify.Register(notify.NewAppChannel(a.st, meta.PushRelayURL))
	mobile.New(mobile.Options{Store: a.st, Ingest: a.ing, Clock: a.clk, PublicURL: a.cfg.PublicURL}).RegisterRoutes(a.api)
```

在该文件的 import 里加入 `"github.com/tsix2019/omniviewplus/hub/mobile"`；若还没有 `"github.com/tsix2019/omniviewplus/proto/meta"` 和 `"github.com/tsix2019/omniviewplus/hub/notify"`，一并加入。

Run: `go build -tags nowebui ./hub/cmd/ovp-hub && go vet -tags nowebui ./hub/cmd/ovp-hub`
Expected: 无输出。

- [ ] **Step 5: 冒烟**

在仓库根目录另开一个终端：

```bash
go run -tags nowebui ./hub/cmd/ovp-hub serve --data-dir ./.dev-data --listen :4399
```

再开一个终端：

```bash
curl -s -X POST http://localhost:4399/api/v1/setup -H "Content-Type: application/json" -d '{"username":"admin","password":"dev-password-123"}' >/dev/null
curl -s -X POST http://localhost:4399/api/v1/mobile/login -H "Content-Type: application/json" \
  -d '{"username":"admin","password":"dev-password-123","name":"curl","platform":"android","app_version":"0.0.0"}'
```

Expected: 一行 JSON，含 `"token":"ovp_mob_`、`"widget_token":"ovp_wgt_`、`"user":{"id":1,"username":"admin","role":"admin"}`、`"hub":{"id":"<32 位十六进制>"`、`"push_available":false`。

把输出里的 `widget_token` 填进下面的命令：

```bash
curl -s http://localhost:4399/api/v1/mobile/summary -H "Authorization: Bearer <widget_token>"
curl -s -o /dev/null -w "%{http_code}\n" http://localhost:4399/api/v1/me -H "Authorization: Bearer <widget_token>"
```

Expected: 第一条输出以 `{"at":` 开头、含 `"counts":{"online":0,"offline":0,"firing":0,"probes_down":0}`、`"top_alert":null`；第二条输出 `401`。停止服务端，删除 `./.dev-data`。

- [ ] **Step 6: 构建时注入中继地址**

把 `scripts/build.sh` 整个替换为（与第 1 期计划 1 的版本相比，只多了 `OVP_PUSH_RELAY_URL` 的说明和 `-X $META.PushRelayURL=…`）：

```sh
#!/bin/sh
# Compiles every package, then builds the ovp-hub and ovp-agent binaries into
# bin/ for the current GOOS/GOARCH.
#
# Environment:
#   VERSION, COMMIT, DATE   values injected into proto/meta (defaults: dev,
#                           the short git commit, today's UTC date)
#   OVP_BUILD_TAGS          Go build tags, for example "nowebui"
#   OVP_PUSH_RELAY_URL      base URL of the push relay built into ovp-hub
#                           (proto/meta.PushRelayURL; default empty: none)
set -eu
cd "$(dirname "$0")/.."

VERSION="${VERSION:-dev}"
COMMIT="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo none)}"
DATE="${DATE:-$(date -u +%Y-%m-%d)}"
TAGS="${OVP_BUILD_TAGS:-}"
PUSH_RELAY_URL="${OVP_PUSH_RELAY_URL:-}"
META=github.com/tsix2019/omniviewplus/proto/meta
LDFLAGS="-s -w -X $META.Version=$VERSION -X $META.Commit=$COMMIT -X $META.Date=$DATE -X $META.PushRelayURL=$PUSH_RELAY_URL"
EXE="$(go env GOEXE)"

export CGO_ENABLED=0

go build -tags "$TAGS" ./...

built=0
for dir in hub/cmd/ovp-hub agent/cmd/ovp-agent; do
  if ls "$dir"/*.go >/dev/null 2>&1; then
    name="$(basename "$dir")"
    go build -trimpath -tags "$TAGS" -ldflags "$LDFLAGS" -o "bin/$name$EXE" "./$dir"
    echo "built bin/$name$EXE"
    built=$((built + 1))
  fi
done
if [ "$built" -eq 0 ]; then
  echo "no command packages yet: compiled all packages, built no binaries"
fi
```

若任务 0 发现 `scripts/build.sh` 已被其他计划改过，保留那些改动，只加入 `OVP_PUSH_RELAY_URL` 的说明行、`PUSH_RELAY_URL=` 一行和 `LDFLAGS` 末尾的 `-X $META.PushRelayURL=$PUSH_RELAY_URL`。

在 `.goreleaser.yaml` 里把 `id: hub` 那一项的 `ldflags:` 列表整体替换为：

```yaml
    ldflags:
      - -s -w
      - -X github.com/tsix2019/omniviewplus/proto/meta.Version={{ .Version }}
      - -X github.com/tsix2019/omniviewplus/proto/meta.Commit={{ .ShortCommit }}
      - -X github.com/tsix2019/omniviewplus/proto/meta.Date={{ time "2006-01-02" }}
      - -X github.com/tsix2019/omniviewplus/proto/meta.PushRelayURL={{ envOrDefault "OVP_PUSH_RELAY_URL" "" }}
```

（`id: agent` 不变：采集端不发推送。）

在 `.github/workflows/release.yml` 里把「Build, sign and publish」这一步整体替换为：

```yaml
      # Builds every archive and image, writes SHA256SUMS, signs it with
      # relsign (see "signs" in .goreleaser.yaml), then publishes.
      # OVP_PUSH_RELAY_URL is a repository variable (Settings → Secrets and
      # variables → Actions → Variables); unset means no built-in push relay.
      - name: Build, sign and publish
        uses: goreleaser/goreleaser-action@v7
        with:
          distribution: goreleaser
          version: "~> v2"
          args: release --clean
        env:
          GITHUB_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          OVP_RELEASE_SIGNING_KEY: ${{ secrets.OVP_RELEASE_SIGNING_KEY }}
          OVP_PUSH_RELAY_URL: ${{ vars.OVP_PUSH_RELAY_URL }}
```

- [ ] **Step 7: 验证注入**

```bash
OVP_BUILD_TAGS=nowebui OVP_PUSH_RELAY_URL=https://relay.example.com sh scripts/build.sh
go version -m bin/ovp-hub | grep -o "meta.PushRelayURL=[^ \"]*"
OVP_BUILD_TAGS=nowebui sh scripts/build.sh
go version -m bin/ovp-hub | grep -o "meta.PushRelayURL=[^ \"]*"
goreleaser check
go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/release.yml
```

Expected: 第一次 `grep` 输出 `meta.PushRelayURL=https://relay.example.com`；第二次输出 `meta.PushRelayURL=`（空值）；Windows 上二进制名为 `bin/ovp-hub.exe`，相应替换。`goreleaser check` 输出含 `config is valid`（或 `1 configuration file(s) validated`）；`actionlint` 无输出。

- [ ] **Step 8: 全量回归并提交**

Run: `go test -tags nowebui ./...`
Expected: 全部 `ok` 或 `[no test files]`。

```bash
git add hub/cmd/ovp-hub hub/notify/apptest scripts/build.sh .goreleaser.yaml .github/workflows/release.yml
git commit -m "feat(hub): serve the phone routes and the app channel; inject the relay URL at release"
```

---

### Task 10: 中继的线上结构、逐条校验与令牌桶

**Files:**
- Create: `relay/message.go`、`relay/limiter.go`
- Test: `relay/message_test.go`、`relay/limiter_test.go`

**Interfaces:**
- Consumes: `internal/clock`（`Clock`、`NewFake`、`Advance`）。`relay` 只依赖标准库、`internal/clock`、`proto/meta`。
- Produces（包 `relay`，路径 `github.com/tsix2019/omniviewplus/relay`）:

```go
const MaxMessages = 100
const MaxBodyBytes = 256 << 10
const ProviderAPNs, ProviderFCM = "apns", "fcm"
const ResultInvalidToken, ResultRateLimited, ResultProviderError = "invalid_token", "rate_limited", "provider_error"
var ErrInvalidToken, ErrThrottled error
type Message struct{ Provider, Token, Env, Title, Body, Severity string; Data map[string]string; CollapseKey string }
type Request struct{ Messages []Message }
type Result struct{ OK bool; Error string }
type Response struct{ Results []Result }
type Sender interface{ Send(ctx context.Context, m *Message) error }
type ProviderError struct{ Status int; Reason string /* unexported cause */ }
func (e *ProviderError) Error() string
func (e *ProviderError) Unwrap() error
func NewProviderError(status int, reason string, cause error) *ProviderError
func (m *Message) Check() error
func TokenTag(token string) string
func ResultOf(err error) Result
type Limiter struct{ /* … */ }
func NewLimiter(clk clock.Clock, perMinute int) *Limiter
func (l *Limiter) Allow(key string) bool
func (l *Limiter) Len() int
```

**行为要点**

- JSON 字段与规格 5.2 一致：`provider`、`token`、`env`、`title`、`body`、`severity`、`data`、`collapse_key`；结果 `{"ok":true}` 或 `{"ok":false,"error":"…"}`。
- `Check` 逐条校验并补默认值：`provider` 只能是 `apns`/`fcm`；APNs 令牌 32–200 位十六进制、FCM 令牌 1–4096 个可见 ASCII 字符，不符 → `ErrInvalidToken`（中继据此回 `invalid_token`，服务端会清掉这个令牌）；APNs 的 `env` 空串补成 `production`，只能是 `production`/`sandbox`；`title` ≤256 字节、`body` ≤1024 字节且都是合法 UTF-8；`severity` ∈ 空、`info`、`warning`、`critical`；`data` 最多 8 个键，键匹配 `^[a-z][a-z0-9_]{0,31}$` 且不是 `from`、`message_type`、`aps`，值 ≤256 字节；`collapse_key` ≤64 字节。其他不合格 → 非 `ErrInvalidToken` 的错误（中继回 `provider_error`）。
- `TokenTag` 是令牌 SHA-256 的前 4 字节十六进制（8 个字符），日志里只出现它。
- `ProviderError` 表示 APNs/FCM 回的错误：`Reason` 是提供方的错误码（如 `BadDeviceToken`、`UNREGISTERED`），不含任何消息内容；`Unwrap` 返回 `ErrInvalidToken`、`ErrThrottled` 或 `nil`。
- `ResultOf`：`nil` → `{ok:true}`；`ErrInvalidToken` → `invalid_token`；`ErrThrottled` → `rate_limited`；其他 → `provider_error`。
- `Limiter` 是内存令牌桶：容量为每分钟配额，按 `配额/60` 每秒连续回填；`Allow` 取一个令牌，不够就拒绝。每分钟清理一次已经回满的桶（回满的桶与新桶等价），`Len` 给测试看桶数。

- [ ] **Step 1: 写失败的测试**

创建 `relay/message_test.go`：

```go
package relay

import (
	"errors"
	"strings"
	"testing"
)

const hexToken = "aabbccddeeff00112233445566778899aabbccddeeff00112233445566778899"

func valid() Message {
	return Message{Provider: ProviderAPNs, Token: hexToken, Title: "t", Body: "b", Severity: "critical",
		Data: map[string]string{"alert_id": "9", "hub": "abc", "event": "fired"}, CollapseKey: "alert-9"}
}

func TestCheckAcceptsAndDefaults(t *testing.T) {
	m := valid()
	if err := m.Check(); err != nil || m.Env != "production" {
		t.Fatalf("Check = %v, env %q", err, m.Env)
	}
	f := Message{Provider: ProviderFCM, Token: "dQw4w9WgXcQ:APA91bH-x_y", Title: "t", Body: "b"}
	if err := f.Check(); err != nil || f.Env != "" {
		t.Fatalf("fcm Check = %v, env %q", err, f.Env)
	}
}

func TestCheckRejects(t *testing.T) {
	invalidToken := map[string]func(*Message){
		"apns not hex":  func(m *Message) { m.Token = strings.Repeat("z", 64) },
		"apns short":    func(m *Message) { m.Token = "abcd" },
		"fcm space":     func(m *Message) { m.Provider, m.Token = ProviderFCM, "a b" },
		"fcm too long":  func(m *Message) { m.Provider, m.Token = ProviderFCM, strings.Repeat("a", 4097) },
		"empty token":   func(m *Message) { m.Token = "" },
	}
	for name, mutate := range invalidToken {
		m := valid()
		mutate(&m)
		if err := m.Check(); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: err = %v; want ErrInvalidToken", name, err)
		}
	}
	other := map[string]func(*Message){
		"provider":       func(m *Message) { m.Provider = "pigeon" },
		"env":            func(m *Message) { m.Env = "staging" },
		"title":          func(m *Message) { m.Title = strings.Repeat("x", 257) },
		"body":           func(m *Message) { m.Body = strings.Repeat("x", 1025) },
		"utf-8":          func(m *Message) { m.Body = "\xff" },
		"severity":       func(m *Message) { m.Severity = "loud" },
		"too many keys":  func(m *Message) { m.Data = map[string]string{"a": "", "b": "", "c": "", "d": "", "e": "", "f": "", "g": "", "h": "", "i": ""} },
		"key from":       func(m *Message) { m.Data = map[string]string{"from": "x"} },
		"key aps":        func(m *Message) { m.Data = map[string]string{"aps": "x"} },
		"key google.":    func(m *Message) { m.Data = map[string]string{"google.x": "x"} },
		"key uppercase":  func(m *Message) { m.Data = map[string]string{"Hub": "x"} },
		"long value":     func(m *Message) { m.Data = map[string]string{"hub": strings.Repeat("x", 257)} },
		"collapse key":   func(m *Message) { m.CollapseKey = strings.Repeat("x", 65) },
	}
	for name, mutate := range other {
		m := valid()
		mutate(&m)
		if err := m.Check(); err == nil || errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: err = %v; want a non-token error", name, err)
		}
	}
}

func TestResultOf(t *testing.T) {
	for _, c := range []struct {
		err  error
		want Result
	}{
		{nil, Result{OK: true}},
		{ErrInvalidToken, Result{Error: ResultInvalidToken}},
		{NewProviderError(410, "Unregistered", ErrInvalidToken), Result{Error: ResultInvalidToken}},
		{NewProviderError(429, "TooManyRequests", ErrThrottled), Result{Error: ResultRateLimited}},
		{NewProviderError(500, "InternalServerError", nil), Result{Error: ResultProviderError}},
		{errors.New("dial tcp: refused"), Result{Error: ResultProviderError}},
	} {
		if got := ResultOf(c.err); got != c.want {
			t.Errorf("ResultOf(%v) = %+v; want %+v", c.err, got, c.want)
		}
	}
	if s := NewProviderError(400, "BadDeviceToken", ErrInvalidToken).Error(); s != "provider answered 400 BadDeviceToken" {
		t.Errorf("Error() = %q", s)
	}
}

func TestTokenTag(t *testing.T) {
	a, b := TokenTag("token-a"), TokenTag("token-b")
	if len(a) != 8 || a == b || a != TokenTag("token-a") || strings.Contains(a, "token") {
		t.Fatalf("TokenTag = %q, %q", a, b)
	}
}
```

创建 `relay/limiter_test.go`：

```go
package relay

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestLimiterBurstAndRefill(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk, 30)
	for i := 0; i < 30; i++ {
		if !l.Allow("tok") {
			t.Fatalf("message %d refused", i+1)
		}
	}
	if l.Allow("tok") {
		t.Fatal("31st message in the same instant was allowed")
	}
	if !l.Allow("other") {
		t.Fatal("another key shares the bucket")
	}
	clk.Advance(1999 * time.Millisecond) // 30 per minute = one every 2 s
	if l.Allow("tok") {
		t.Fatal("allowed before a token refilled")
	}
	clk.Advance(time.Millisecond)
	if !l.Allow("tok") || l.Allow("tok") {
		t.Fatal("want exactly one token after 2 s")
	}
	clk.Advance(10 * time.Minute)
	for i := 0; i < 30; i++ {
		if !l.Allow("tok") {
			t.Fatalf("after a long pause, message %d refused", i+1)
		}
	}
	if l.Allow("tok") {
		t.Fatal("the bucket grew beyond its capacity")
	}
}

func TestLimiterForgetsFullBuckets(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_790_000_000, 0))
	l := NewLimiter(clk, 600)
	for i := 0; i < 100; i++ {
		l.Allow(string(rune('a' + i%26)) + string(rune('a'+i/26)))
	}
	if l.Len() != 100 {
		t.Fatalf("Len = %d; want 100", l.Len())
	}
	clk.Advance(2 * time.Minute)
	l.Allow("new")
	if l.Len() != 1 {
		t.Fatalf("Len after the sweep = %d; want 1", l.Len())
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./relay/`
Expected: 编译失败，输出含 `undefined: Message`、`undefined: NewLimiter`（目录里还没有非测试文件时也可能是 `no non-test Go files`）。

- [ ] **Step 3: 写 `relay/message.go`**

```go
// Package relay is the push relay: it receives minimal alert notifications
// from OmniViewPlus hubs and forwards them to APNs and FCM. It writes nothing
// to disk and never logs titles, bodies or data, only the provider, the
// result and the first 8 hex digits of the SHA-256 of the push token.
package relay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"unicode/utf8"
)

const (
	// MaxMessages is the most messages one request may carry.
	MaxMessages = 100
	// MaxBodyBytes caps the request body.
	MaxBodyBytes = 256 << 10

	ProviderAPNs = "apns"
	ProviderFCM  = "fcm"

	ResultInvalidToken  = "invalid_token"
	ResultRateLimited   = "rate_limited"
	ResultProviderError = "provider_error"

	maxTitleBytes    = 256
	maxBodyTextBytes = 1024
	maxDataKeys      = 8
	maxDataValue     = 256
	maxCollapseKey   = 64
)

var (
	// ErrInvalidToken means the push token will never work again; the hub
	// drops it.
	ErrInvalidToken = errors.New("relay: push token is invalid")
	// ErrThrottled means the provider asked to slow down for this token.
	ErrThrottled = errors.New("relay: provider throttled the message")

	errInvalidMessage = errors.New("relay: invalid message")

	apnsTokenRe = regexp.MustCompile(`^[0-9a-fA-F]{32,200}$`)
	fcmTokenRe  = regexp.MustCompile(`^[!-~]{1,4096}$`)
	dataKeyRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
)

// Message is one push, as a hub sends it.
type Message struct {
	Provider    string            `json:"provider"`
	Token       string            `json:"token"`
	Env         string            `json:"env"`
	Title       string            `json:"title"`
	Body        string            `json:"body"`
	Severity    string            `json:"severity"`
	Data        map[string]string `json:"data"`
	CollapseKey string            `json:"collapse_key"`
}

// Request is the body of POST /v1/push.
type Request struct {
	Messages []Message `json:"messages"`
}

// Result is the outcome of one message, in request order.
type Result struct {
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// Response is the body of a 200 answer to POST /v1/push.
type Response struct {
	Results []Result `json:"results"`
}

// Sender delivers messages of one provider.
type Sender interface {
	// Send delivers one checked message. It returns nil, an error wrapping
	// ErrInvalidToken or ErrThrottled, or any other error.
	Send(ctx context.Context, m *Message) error
}

// ProviderError is an error answer of APNs or FCM. Reason is the provider's
// error code; it never contains message content.
type ProviderError struct {
	Status int
	Reason string
	cause  error
}

// NewProviderError builds a ProviderError; cause is ErrInvalidToken,
// ErrThrottled or nil.
func NewProviderError(status int, reason string, cause error) *ProviderError {
	return &ProviderError{Status: status, Reason: reason, cause: cause}
}

func (e *ProviderError) Error() string { return fmt.Sprintf("provider answered %d %s", e.Status, e.Reason) }
func (e *ProviderError) Unwrap() error { return e.cause }

// Check validates m and fills in defaults. A malformed token yields
// ErrInvalidToken; any other problem a different error.
func (m *Message) Check() error {
	switch m.Provider {
	case ProviderAPNs:
		if !apnsTokenRe.MatchString(m.Token) {
			return ErrInvalidToken
		}
		if m.Env == "" {
			m.Env = "production"
		}
		if m.Env != "production" && m.Env != "sandbox" {
			return errInvalidMessage
		}
	case ProviderFCM:
		if !fcmTokenRe.MatchString(m.Token) {
			return ErrInvalidToken
		}
	default:
		return errInvalidMessage
	}
	if len(m.Title) > maxTitleBytes || len(m.Body) > maxBodyTextBytes || !utf8.ValidString(m.Title) || !utf8.ValidString(m.Body) {
		return errInvalidMessage
	}
	switch m.Severity {
	case "", "info", "warning", "critical":
	default:
		return errInvalidMessage
	}
	if len(m.Data) > maxDataKeys {
		return errInvalidMessage
	}
	for k, v := range m.Data {
		if !dataKeyRe.MatchString(k) || k == "from" || k == "message_type" || k == "aps" || len(v) > maxDataValue || !utf8.ValidString(v) {
			return errInvalidMessage
		}
	}
	if len(m.CollapseKey) > maxCollapseKey {
		return errInvalidMessage
	}
	return nil
}

// TokenTag is all the logs ever show of a push token: the first 8 hex
// digits of its SHA-256.
func TokenTag(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:4])
}

// ResultOf maps a Send error to the result reported to the hub.
func ResultOf(err error) Result {
	switch {
	case err == nil:
		return Result{OK: true}
	case errors.Is(err, ErrInvalidToken):
		return Result{Error: ResultInvalidToken}
	case errors.Is(err, ErrThrottled):
		return Result{Error: ResultRateLimited}
	default:
		return Result{Error: ResultProviderError}
	}
}
```

- [ ] **Step 4: 写 `relay/limiter.go`**

```go
package relay

import (
	"math"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// Limiter is an in-memory token bucket per key.
type Limiter struct {
	clk       clock.Clock
	capacity  float64
	perSecond float64

	mu        sync.Mutex
	buckets   map[string]*bucket
	lastSweep time.Time
}

type bucket struct {
	tokens float64
	at     time.Time
}

// NewLimiter allows perMinute events per key, in bursts of up to perMinute.
func NewLimiter(clk clock.Clock, perMinute int) *Limiter {
	return &Limiter{
		clk:       clk,
		capacity:  float64(perMinute),
		perSecond: float64(perMinute) / 60,
		buckets:   map[string]*bucket{},
		lastSweep: clk.Now(),
	}
}

// Allow takes one token from the key's bucket and reports whether there was one.
func (l *Limiter) Allow(key string) bool {
	now := l.clk.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastSweep) >= time.Minute {
		l.sweep(now)
	}
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.capacity, at: now}
		l.buckets[key] = b
	}
	level := l.level(b, now)
	if level < 1 {
		return false // a refused event costs nothing and leaves the bucket as it was
	}
	b.tokens, b.at = level-1, now
	return true
}

func (l *Limiter) level(b *bucket, now time.Time) float64 {
	return math.Min(l.capacity, b.tokens+now.Sub(b.at).Seconds()*l.perSecond)
}

// sweep drops the buckets that have refilled: they act like new ones.
func (l *Limiter) sweep(now time.Time) {
	for k, b := range l.buckets {
		if l.level(b, now) >= l.capacity {
			delete(l.buckets, k)
		}
	}
	l.lastSweep = now
}

// Len returns the number of buckets held.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}
```

- [ ] **Step 5: 运行，确认通过**

Run: `go test ./relay/ -v`
Expected: `TestCheckAcceptsAndDefaults`、`TestCheckRejects`、`TestResultOf`、`TestTokenTag`、`TestLimiterBurstAndRefill`、`TestLimiterForgetsFullBuckets` 全部 `PASS`。

- [ ] **Step 6: 提交**

```bash
git add relay/message.go relay/message_test.go relay/limiter.go relay/limiter_test.go
git commit -m "feat(relay): message format, validation and token buckets"
```

---

### Task 11: 中继的 HTTP 服务

**Files:**
- Create: `relay/server.go`
- Test: `relay/server_test.go`

**Interfaces:**
- Consumes: 任务 10 的全部导出名字；`internal/clock`；`proto/meta`（`Version`）。
- Produces:

```go
type Options struct {
	Senders        map[string]Sender // by provider; a missing provider answers provider_error
	Clock          clock.Clock
	Log            *slog.Logger      // nil discards
	TokenPerMinute int               // default 30
	IPPerMinute    int               // default 600
	TrustedProxies []netip.Prefix    // peers whose X-Forwarded-For is believed
	Workers        int               // concurrent sends per request, default 8
	SendTimeout    time.Duration     // per request, default 15 s
}
type Server struct{ /* … */ }
func NewServer(o Options) *Server
func (s *Server) Handler() http.Handler   // POST /v1/push, GET /healthz
```

**行为要点**

- `POST /v1/push`：请求体上限 256KiB（超过 → 413 `{"error":"too_large"}`）；严格解码（未知字段、非 JSON → 400 `{"error":"bad_request"}`）；0 条或超过 100 条 → 400。否则一律 200，`results` 与 `messages` 一一对应。
- 每条消息依次：`Check`（令牌格式不对 → `invalid_token`，其他 → `provider_error`）→ 来源地址的桶（每分钟 600 条）→ 该推送令牌的桶（每分钟 30 条，键是 `provider:` 加令牌 SHA-256 的十六进制）→ 对应提供方的 `Sender`（未配置 → `provider_error`）。限流命中 → `rate_limited`。地址桶先判断，地址被限时不消耗令牌桶。
- 来源地址：`RemoteAddr` 的主机；只有当它落在 `TrustedProxies` 里时，才从 `X-Forwarded-For` 从右往左取第一个不属于可信代理的地址。
- 发送并发（默认 8 路），整个请求共用一个 15 秒的超时。
- 每条消息一行日志 `push`：`provider`（只会是 `apns`、`fcm` 或 `unknown`，不回显请求里的任意字符串）、`result`、`token`（`TokenTag`）、可选的 `status` 与 `reason`（提供方错误码，或 `invalid`、`limited`、`not_configured`、`transport`）。**不写**标题、正文、`data`、`collapse_key`、令牌原文和底层错误文本（网络错误文本里含带令牌的 URL）。
- `GET /healthz`：`{"status":"ok","version":"…","providers":{"apns":bool,"fcm":bool}}`。

- [ ] **Step 1: 写失败的测试**

创建 `relay/server_test.go`：

```go
package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

type fakeSender struct {
	mu     sync.Mutex
	got    []Message
	errFor map[string]error // by token
}

func (f *fakeSender) Send(_ context.Context, m *Message) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, *m)
	return f.errFor[m.Token]
}

func (f *fakeSender) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.got)
}

type serverFixture struct {
	srv       *Server
	h         http.Handler
	clk       *clock.Fake
	log       *bytes.Buffer
	apns, fcm *fakeSender
}

func newServerFixture(tweak func(*Options)) *serverFixture {
	f := &serverFixture{
		clk:  clock.NewFake(time.Unix(1_790_000_000, 0)),
		log:  &bytes.Buffer{},
		apns: &fakeSender{errFor: map[string]error{}},
		fcm:  &fakeSender{errFor: map[string]error{}},
	}
	o := Options{
		Senders: map[string]Sender{ProviderAPNs: f.apns, ProviderFCM: f.fcm},
		Clock:   f.clk,
		Log:     slog.New(slog.NewJSONHandler(f.log, nil)),
	}
	if tweak != nil {
		tweak(&o)
	}
	f.srv = NewServer(o)
	f.h = f.srv.Handler()
	return f
}

func (f *serverFixture) push(t *testing.T, remote string, xff string, body any) (*httptest.ResponseRecorder, Response) {
	t.Helper()
	var raw []byte
	if s, ok := body.(string); ok {
		raw = []byte(s)
	} else {
		raw, _ = json.Marshal(body)
	}
	req := httptest.NewRequest("POST", "/v1/push", bytes.NewReader(raw))
	req.RemoteAddr = remote
	req.Header.Set("Content-Type", "application/json")
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	var resp Response
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v: %s", err, rec.Body)
		}
	}
	return rec, resp
}

func fcmMsg(token string) Message {
	return Message{Provider: ProviderFCM, Token: token, Title: "t", Body: "b", Severity: "warning",
		Data: map[string]string{"alert_id": "1", "hub": "h", "event": "fired"}}
}

func req(msgs ...Message) Request { return Request{Messages: msgs} }

func results(r Response) string {
	var out []string
	for _, x := range r.Results {
		if x.OK {
			out = append(out, "ok")
		} else {
			out = append(out, x.Error)
		}
	}
	return strings.Join(out, ",")
}

const peer = "192.0.2.10:5555"

func TestPushDispatchesByProvider(t *testing.T) {
	f := newServerFixture(nil)
	apns := Message{Provider: ProviderAPNs, Token: hexToken, Title: "t", Body: "b"}
	rec, resp := f.push(t, peer, "", req(apns, fcmMsg("f1")))
	if rec.Code != 200 || results(resp) != "ok,ok" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if f.apns.count() != 1 || f.fcm.count() != 1 || f.apns.got[0].Env != "production" {
		t.Fatalf("apns got %+v, fcm got %+v", f.apns.got, f.fcm.got)
	}
}

func TestResultsMapSenderErrors(t *testing.T) {
	f := newServerFixture(nil)
	f.fcm.errFor["inv"] = NewProviderError(404, "UNREGISTERED", ErrInvalidToken)
	f.fcm.errFor["slow"] = NewProviderError(429, "QUOTA_EXCEEDED", ErrThrottled)
	f.fcm.errFor["boom"] = errors.New("dial tcp 10.0.0.1:443: i/o timeout")
	_, resp := f.push(t, peer, "", req(fcmMsg("inv"), fcmMsg("slow"), fcmMsg("boom"), fcmMsg("a b")))
	if got := results(resp); got != "invalid_token,rate_limited,provider_error,invalid_token" {
		t.Fatalf("results = %s", got)
	}
	if f.fcm.count() != 3 {
		t.Fatalf("the malformed token reached the sender: %d sends", f.fcm.count())
	}
}

func TestUnconfiguredProvider(t *testing.T) {
	f := newServerFixture(func(o *Options) { delete(o.Senders, ProviderAPNs) })
	apns := Message{Provider: ProviderAPNs, Token: hexToken, Title: "t", Body: "b"}
	_, resp := f.push(t, peer, "", req(apns, fcmMsg("f1")))
	if got := results(resp); got != "provider_error,ok" {
		t.Fatalf("results = %s", got)
	}
	if !strings.Contains(f.log.String(), `"reason":"not_configured"`) {
		t.Fatalf("log = %s", f.log)
	}
}

func TestRequestEnvelope(t *testing.T) {
	f := newServerFixture(nil)
	many := make([]Message, MaxMessages+1)
	for i := range many {
		many[i] = fcmMsg(fmt.Sprintf("t%d", i))
	}
	big := fcmMsg("t")
	big.Title = strings.Repeat("x", MaxBodyBytes)
	for name, c := range map[string]struct {
		body any
		code int
	}{
		"empty":         {req(), 400},
		"too many":      {req(many...), 400},
		"unknown field": {`{"messages":[],"extra":1}`, 400},
		"not json":      {"hello", 400},
		"too large":     {req(big), 413},
	} {
		rec, _ := f.push(t, peer, "", c.body)
		if rec.Code != c.code {
			t.Errorf("%s: %d %s; want %d", name, rec.Code, rec.Body, c.code)
		}
	}
	if f.fcm.count() != 0 {
		t.Fatal("a rejected request reached the sender")
	}
	for _, c := range []struct {
		method, path string
		code         int
	}{{"GET", "/v1/push", 405}, {"POST", "/v2/push", 404}} {
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, httptest.NewRequest(c.method, c.path, nil))
		if rec.Code != c.code {
			t.Errorf("%s %s = %d; want %d", c.method, c.path, rec.Code, c.code)
		}
	}
}

func TestTokenRateLimit(t *testing.T) {
	f := newServerFixture(nil)
	msgs := make([]Message, 31)
	for i := range msgs {
		msgs[i] = fcmMsg("same")
	}
	_, resp := f.push(t, peer, "", req(msgs...))
	if got := results(resp); got != strings.Repeat("ok,", 30)+"rate_limited" {
		t.Fatalf("results = %s", got)
	}
	f.clk.Advance(2 * time.Second)
	if _, resp := f.push(t, peer, "", req(fcmMsg("same"), fcmMsg("same"))); results(resp) != "ok,rate_limited" {
		t.Fatalf("after 2 s: %s", results(resp))
	}
}

func TestAddressRateLimit(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	f := newServerFixture(func(o *Options) { o.IPPerMinute = 5; o.TrustedProxies = trusted })
	six := req(fcmMsg("a"), fcmMsg("b"), fcmMsg("c"), fcmMsg("d"), fcmMsg("e"), fcmMsg("f"))
	if _, resp := f.push(t, "10.0.0.2:1000", "198.51.100.7, 10.0.0.3", six); results(resp) != "ok,ok,ok,ok,ok,rate_limited" {
		t.Fatalf("behind the proxy: %s", results(resp))
	}
	if _, resp := f.push(t, "10.0.0.2:1000", "198.51.100.8", req(fcmMsg("g"))); results(resp) != "ok" {
		t.Fatalf("another client behind the proxy: %s", results(resp))
	}
	// An untrusted peer cannot pick its address with X-Forwarded-For.
	if _, resp := f.push(t, "203.0.113.1:1000", "198.51.100.7", req(fcmMsg("h"))); results(resp) != "ok" {
		t.Fatalf("untrusted peer: %s", results(resp))
	}
	for remote, want := range map[string]string{
		"203.0.113.1:1": "203.0.113.1",
		"10.0.0.2:1":    "10.0.0.2", // trusted, but no header
	} {
		r := httptest.NewRequest("POST", "/v1/push", nil)
		r.RemoteAddr = remote
		if got := f.srv.clientIP(r); got != want {
			t.Errorf("clientIP(%s) = %s; want %s", remote, got, want)
		}
	}
}

func TestLogsCarryNoContent(t *testing.T) {
	f := newServerFixture(nil)
	tok := "fcm-token-SECRET-TOKEN"
	f.fcm.errFor[tok] = NewProviderError(500, "INTERNAL", nil)
	m := fcmMsg(tok)
	m.Title, m.Body, m.CollapseKey = "SECRET-TITLE-7f3", "SECRET-BODY-9a1", "SECRET-CK"
	m.Data = map[string]string{"alert_id": "SECRET-DATA-55"}
	odd := fcmMsg("x")
	odd.Provider = "SECRET-PROVIDER"
	f.fcm.errFor["slow"] = errors.New("Post \"https://fcm.googleapis.com/v1/projects/p/messages:send\": SECRET-TRANSPORT")
	f.push(t, peer, "", req(m, odd, fcmMsg("slow")))
	log := f.log.String()
	if strings.Contains(log, "SECRET") {
		t.Fatalf("log leaks content:\n%s", log)
	}
	for _, want := range []string{`"token":"` + TokenTag(tok) + `"`, `"provider":"unknown"`, `"reason":"INTERNAL"`, `"reason":"transport"`, `"result":"provider_error"`} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %s:\n%s", want, log)
		}
	}
}

func TestHealthz(t *testing.T) {
	f := newServerFixture(func(o *Options) { delete(o.Senders, ProviderAPNs) })
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	var body struct {
		Status    string          `json:"status"`
		Version   string          `json:"version"`
		Providers map[string]bool `json:"providers"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 200 || body.Status != "ok" ||
		body.Version == "" || body.Providers["apns"] || !body.Providers["fcm"] {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./relay/ -run 'Push|Results|Unconfigured|Envelope|RateLimit|Logs|Healthz'`
Expected: 编译失败，输出含 `undefined: Options`、`undefined: NewServer`。

- [ ] **Step 3: 写实现**

创建 `relay/server.go`：

```go
package relay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

var errNotConfigured = errors.New("relay: provider not configured")

// Options configures a Server.
type Options struct {
	Senders        map[string]Sender // by provider; a missing provider answers provider_error
	Clock          clock.Clock
	Log            *slog.Logger   // nil discards
	TokenPerMinute int            // per push token, default 30
	IPPerMinute    int            // per client address, default 600
	TrustedProxies []netip.Prefix // peers whose X-Forwarded-For is believed
	Workers        int            // concurrent sends per request, default 8
	SendTimeout    time.Duration  // per request, default 15 s
}

// Server is the relay's HTTP API.
type Server struct {
	opt    Options
	tokens *Limiter
	ips    *Limiter
}

func NewServer(o Options) *Server {
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.Log == nil {
		o.Log = slog.New(slog.NewJSONHandler(io.Discard, nil))
	}
	if o.TokenPerMinute <= 0 {
		o.TokenPerMinute = 30
	}
	if o.IPPerMinute <= 0 {
		o.IPPerMinute = 600
	}
	if o.Workers <= 0 {
		o.Workers = 8
	}
	if o.SendTimeout <= 0 {
		o.SendTimeout = 15 * time.Second
	}
	return &Server{opt: o, tokens: NewLimiter(o.Clock, o.TokenPerMinute), ips: NewLimiter(o.Clock, o.IPPerMinute)}
}

// Handler serves POST /v1/push and GET /healthz.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/push", s.handlePush)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) handlePush(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var req Request
	if err := dec.Decode(&req); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "too_large"})
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})
		return
	}
	if len(req.Messages) == 0 || len(req.Messages) > MaxMessages {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad_request"})
		return
	}

	ip := s.clientIP(r)
	ctx, cancel := context.WithTimeout(r.Context(), s.opt.SendTimeout)
	defer cancel()
	results := make([]Result, len(req.Messages))
	sem := make(chan struct{}, s.opt.Workers)
	var wg sync.WaitGroup
	for i := range req.Messages {
		m := &req.Messages[i]
		if err := m.Check(); err != nil {
			results[i] = s.finish(m, err, "invalid")
			continue
		}
		if !s.ips.Allow(ip) || !s.tokens.Allow(m.Provider+":"+tokenKey(m.Token)) {
			results[i] = s.finish(m, ErrThrottled, "limited")
			continue
		}
		sender := s.opt.Senders[m.Provider]
		if sender == nil {
			results[i] = s.finish(m, errNotConfigured, "not_configured")
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, m *Message) {
			defer func() { <-sem; wg.Done() }()
			results[i] = s.finish(m, sender.Send(ctx, m), "")
		}(i, m)
	}
	wg.Wait()
	writeJSON(w, http.StatusOK, Response{Results: results})
}

func tokenKey(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// finish logs the outcome of one message and returns its result. Only fixed
// words, numbers and TokenTag reach the log.
func (s *Server) finish(m *Message, err error, stage string) Result {
	res := ResultOf(err)
	label := "ok"
	if !res.OK {
		label = res.Error
	}
	provider := m.Provider
	if provider != ProviderAPNs && provider != ProviderFCM {
		provider = "unknown"
	}
	attrs := []any{"provider", provider, "result", label, "token", TokenTag(m.Token)}
	var pe *ProviderError
	switch {
	case errors.As(err, &pe):
		attrs = append(attrs, "status", pe.Status, "reason", safeReason(pe.Reason))
	case stage != "":
		attrs = append(attrs, "reason", stage)
	case err != nil:
		attrs = append(attrs, "reason", "transport")
	}
	s.opt.Log.Info("push", attrs...)
	return res
}

// safeReason keeps provider error codes (letters, digits, underscores) and
// drops anything else.
func safeReason(reason string) string {
	if len(reason) > 64 {
		return "other"
	}
	for _, c := range reason {
		if !(c == '_' || c >= '0' && c <= '9' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z') {
			return "other"
		}
	}
	return reason
}

// clientIP is the peer address, or for a trusted proxy the right-most
// address of X-Forwarded-For that is not a trusted proxy itself.
func (s *Server) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	peer = peer.Unmap()
	if !s.trusted(peer) {
		return peer.String()
	}
	hops := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		a = a.Unmap()
		if !s.trusted(a) {
			return a.String()
		}
		peer = a
	}
	return peer.String()
}

func (s *Server) trusted(a netip.Addr) bool {
	for _, p := range s.opt.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"version": meta.Version,
		"providers": map[string]bool{
			ProviderAPNs: s.opt.Senders[ProviderAPNs] != nil,
			ProviderFCM:  s.opt.Senders[ProviderFCM] != nil,
		},
	})
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test -race ./relay/ -v`
Expected: 任务 10 的测试与 `TestPushDispatchesByProvider`、`TestResultsMapSenderErrors`、`TestUnconfiguredProvider`、`TestRequestEnvelope`、`TestTokenRateLimit`、`TestAddressRateLimit`、`TestLogsCarryNoContent`、`TestHealthz` 全部 `PASS`，`-race` 无报告。（`-race` 需要 cgo；Windows 上没有 C 编译器时去掉 `-race`。）

- [ ] **Step 5: 提交**

```bash
git add relay/server.go relay/server_test.go
git commit -m "feat(relay): push endpoint with rate limits and content-free logs"
```

---

### Task 12: JWT 签名与 APNs 发送器

**Files:**
- Create: `relay/jwt.go`、`relay/apns.go`
- Test: `relay/jwt_test.go`、`relay/apns_test.go`

**Interfaces:**
- Consumes: 任务 10：`Message`、`Sender`、`ErrInvalidToken`、`ErrThrottled`、`NewProviderError`、`ProviderError`；`internal/clock`。外部接口见「第三方接口依据」表中 APNs 三行（请求、令牌认证、响应）与 RFC 7515/7518（JWS 紧凑格式；ES256 签名为 `R‖S` 各 32 字节，<https://www.rfc-editor.org/rfc/rfc7518#section-3.4>；RS256 为 RSASSA-PKCS1-v1_5 + SHA-256，同 RFC 第 3.3 节）。Go 标准库 `net/http`：`Transport.ForceAttemptHTTP2` 为真时，即使设置了 `TLSClientConfig` 也协商 HTTP/2（<https://pkg.go.dev/net/http#Transport>）；`httptest.Server.EnableHTTP2` 在 `StartTLS` 前设置后，服务端与 `Server.Client()` 都用 HTTP/2（<https://pkg.go.dev/net/http/httptest#Server>）。
- Produces:

```go
func signES256(key *ecdsa.PrivateKey, header, claims any) (string, error)
func signRS256(key *rsa.PrivateKey, header, claims any) (string, error)
func ParseECPrivateKeyPEM(data []byte) (*ecdsa.PrivateKey, error)  // PKCS#8 "PRIVATE KEY", P-256 (.p8)
func ParseRSAPrivateKeyPEM(data []byte) (*rsa.PrivateKey, error)   // PKCS#8 "PRIVATE KEY"
func NewHTTP2Client() *http.Client

const APNsProductionURL = "https://api.push.apple.com"
const APNsSandboxURL = "https://api.sandbox.push.apple.com"
const DefaultAPNsTopic = "com.tsix2019.omniviewplus"
const APNsCategoryFired = "OVP_ALERT_FIRED"
type APNsConfig struct{ KeyID, TeamID, Topic string; Key *ecdsa.PrivateKey; Client *http.Client; ProductionURL, SandboxURL string }
type APNs struct{ /* … */ }
func NewAPNs(cfg APNsConfig, clk clock.Clock) *APNs   // implements Sender
```

**行为要点**

- 请求：`POST <base>/3/device/<小写十六进制令牌>`，`base` 按 `env` 取生产或沙盒地址；请求头 `authorization: bearer <JWT>`、`apns-topic: <Topic>`、`apns-push-type: alert`、`apns-priority`（`info` 为 `5`，其余 `10`）、`apns-expiration`（现在 + 1 小时，Unix 秒）、`apns-collapse-id`（有 `collapse_key` 时）、`content-type: application/json`。
- 载荷：`{"aps":{"alert":{"title","body"},"sound":"default","interruption-level":…,"thread-id":<data.hub>,"category":"OVP_ALERT_FIRED"}, <data 的各键与 aps 平级>}`。`interruption-level`：`critical` → `time-sensitive`（规格：不申请关键警报权限），`warning` 与空 → `active`，`info` → `passive`。`category` 只在 `data.event == "fired"` 且有 `alert_id` 时出现（App 用它挂「确认」按钮）。`thread-id` 让同一服务端的通知归组。超过 4096 字节 → `ProviderError{Reason: "PayloadTooLarge"}`，不发请求。
- 提供方令牌（JWT）：头 `{"alg":"ES256","kid":KeyID}`，声明 `{"iss":TeamID,"iat":<Unix 秒>}`；签发后 50 分钟内复用（Apple：不少于每 60 分钟、不多于每 20 分钟刷新一次）。收到 `ExpiredProviderToken`/`InvalidProviderToken` 时标记为陈旧，但仍要等令牌满 20 分钟才重签。
- 响应：200 → `nil`；错误体 `{"reason":"…"}`。`BadDeviceToken`、`DeviceTokenNotForTopic`、`Unregistered`、`ExpiredToken` 以及任何 410 → 包装 `ErrInvalidToken`；`TooManyRequests` → 包装 `ErrThrottled`；其他 → 不包装。网络错误一律返回固定文本 `apns: request failed`（底层错误里的 URL 含设备令牌）。

- [ ] **Step 1: 写失败的测试**

创建 `relay/jwt_test.go`：

```go
package relay

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
)

func pemPKCS8(t *testing.T, key any) []byte {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
}

func splitJWT(t *testing.T, tok string) (header, claims map[string]any, input string, sig []byte) {
	t.Helper()
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("not a compact JWS: %q", tok)
	}
	dec := func(s string) []byte {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			t.Fatalf("base64url: %v", err)
		}
		return b
	}
	if err := json.Unmarshal(dec(parts[0]), &header); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(dec(parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	return header, claims, parts[0] + "." + parts[1], dec(parts[2])
}

func verifyES256(t *testing.T, pub *ecdsa.PublicKey, tok string) (header, claims map[string]any) {
	t.Helper()
	header, claims, input, sig := splitJWT(t, tok)
	if len(sig) != 64 {
		t.Fatalf("ES256 signature is %d bytes; want 64 (R||S)", len(sig))
	}
	sum := sha256.Sum256([]byte(input))
	r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(pub, sum[:], r, s) {
		t.Fatal("ES256 signature does not verify")
	}
	return header, claims
}

func verifyRS256(t *testing.T, pub *rsa.PublicKey, tok string) (header, claims map[string]any) {
	t.Helper()
	header, claims, input, sig := splitJWT(t, tok)
	sum := sha256.Sum256([]byte(input))
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], sig); err != nil {
		t.Fatalf("RS256 signature does not verify: %v", err)
	}
	return header, claims
}

func TestES256RoundTrip(t *testing.T) {
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	parsed, err := ParseECPrivateKeyPEM(pemPKCS8(t, key))
	if err != nil || !parsed.Equal(key) {
		t.Fatalf("ParseECPrivateKeyPEM: %v", err)
	}
	tok, err := signES256(parsed, map[string]string{"alg": "ES256", "kid": "K"}, map[string]any{"iss": "T", "iat": 5})
	if err != nil {
		t.Fatal(err)
	}
	h, c := verifyES256(t, &key.PublicKey, tok)
	if h["alg"] != "ES256" || h["kid"] != "K" || c["iss"] != "T" || c["iat"] != float64(5) {
		t.Fatalf("header %v claims %v", h, c)
	}
}

func TestRS256RoundTrip(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	parsed, err := ParseRSAPrivateKeyPEM(pemPKCS8(t, key))
	if err != nil || !parsed.Equal(key) {
		t.Fatalf("ParseRSAPrivateKeyPEM: %v", err)
	}
	tok, err := signRS256(parsed, map[string]string{"alg": "RS256", "typ": "JWT"}, map[string]any{"iss": "a@b"})
	if err != nil {
		t.Fatal(err)
	}
	if _, c := verifyRS256(t, &key.PublicKey, tok); c["iss"] != "a@b" {
		t.Fatalf("claims %v", c)
	}
}

func TestKeyParsingRejectsTheWrongKind(t *testing.T) {
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	if _, err := ParseECPrivateKeyPEM(pemPKCS8(t, rk)); err == nil {
		t.Error("an RSA key was accepted as the APNs key")
	}
	if _, err := ParseECPrivateKeyPEM(pemPKCS8(t, p384)); err == nil {
		t.Error("a P-384 key was accepted for ES256")
	}
	if _, err := ParseRSAPrivateKeyPEM(pemPKCS8(t, ec)); err == nil {
		t.Error("an EC key was accepted as the service account key")
	}
	if _, err := ParseECPrivateKeyPEM([]byte("not pem")); err == nil {
		t.Error("garbage was accepted")
	}
}
```

创建 `relay/apns_test.go`：

```go
package relay

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

type apnsCall struct {
	proto  int
	path   string
	header http.Header
	body   map[string]any
}

type apnsFixture struct {
	a   *APNs
	clk *clock.Fake
	pub *ecdsa.PublicKey
	srv *httptest.Server

	mu     sync.Mutex
	calls  []apnsCall
	status int
	reason string
}

func newAPNsFixture(t *testing.T) *apnsFixture {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	f := &apnsFixture{clk: clock.NewFake(time.Unix(1_790_000_000, 0)), pub: &key.PublicKey, status: 200}
	f.srv = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		f.calls = append(f.calls, apnsCall{proto: r.ProtoMajor, path: r.URL.Path, header: r.Header.Clone(), body: body})
		status, reason := f.status, f.reason
		f.mu.Unlock()
		w.Header().Set("apns-id", "6C4DC1E6-0D9E-4AE2-9F11-8C1A2D7B2C3E")
		w.WriteHeader(status)
		if status != 200 {
			_, _ = w.Write([]byte(`{"reason":"` + reason + `"}`))
		}
	}))
	f.srv.EnableHTTP2 = true
	f.srv.StartTLS()
	t.Cleanup(f.srv.Close)
	f.a = NewAPNs(APNsConfig{
		KeyID: "KEYID12345", TeamID: "TEAMID1234", Topic: DefaultAPNsTopic, Key: key,
		Client: f.srv.Client(), ProductionURL: f.srv.URL, SandboxURL: f.srv.URL + "/sandbox",
	}, f.clk)
	return f
}

func (f *apnsFixture) respond(status int, reason string) {
	f.mu.Lock()
	f.status, f.reason = status, reason
	f.mu.Unlock()
}

func (f *apnsFixture) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *apnsFixture) last(t *testing.T) apnsCall {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		t.Fatal("APNs received nothing")
	}
	return f.calls[len(f.calls)-1]
}

func (f *apnsFixture) jwt(t *testing.T) string {
	t.Helper()
	auth := f.last(t).header.Get("Authorization")
	if !strings.HasPrefix(auth, "bearer ") {
		t.Fatalf("authorization = %q", auth)
	}
	return strings.TrimPrefix(auth, "bearer ")
}

func apnsMessage(severity string) *Message {
	return &Message{Provider: ProviderAPNs, Token: strings.ToUpper(hexToken), Env: "production", Title: "[CRITICAL] nas offline",
		Body: "No report for 120 s", Severity: severity, CollapseKey: "alert-9",
		Data: map[string]string{"alert_id": "9", "hub": "hub-1", "event": "fired"}}
}

func TestAPNsRequest(t *testing.T) {
	f := newAPNsFixture(t)
	if err := f.a.Send(context.Background(), apnsMessage("critical")); err != nil {
		t.Fatal(err)
	}
	c := f.last(t)
	if c.proto != 2 || c.path != "/3/device/"+hexToken {
		t.Fatalf("HTTP/%d %s", c.proto, c.path)
	}
	want := map[string]string{
		"Apns-Topic":       "com.tsix2019.omniviewplus",
		"Apns-Push-Type":   "alert",
		"Apns-Priority":    "10",
		"Apns-Expiration":  strconv.FormatInt(f.clk.Now().Add(time.Hour).Unix(), 10),
		"Apns-Collapse-Id": "alert-9",
		"Content-Type":     "application/json",
	}
	for k, v := range want {
		if got := c.header.Get(k); got != v {
			t.Errorf("%s = %q; want %q", k, got, v)
		}
	}
	h, claims := verifyES256(t, f.pub, f.jwt(t))
	if len(h) != 2 || h["alg"] != "ES256" || h["kid"] != "KEYID12345" ||
		len(claims) != 2 || claims["iss"] != "TEAMID1234" || claims["iat"] != float64(f.clk.Now().Unix()) {
		t.Fatalf("JWT header %v claims %v", h, claims)
	}
	aps, _ := c.body["aps"].(map[string]any)
	alert, _ := aps["alert"].(map[string]any)
	if alert["title"] != "[CRITICAL] nas offline" || alert["body"] != "No report for 120 s" || aps["sound"] != "default" ||
		aps["interruption-level"] != "time-sensitive" || aps["thread-id"] != "hub-1" || aps["category"] != APNsCategoryFired {
		t.Fatalf("aps = %v", aps)
	}
	if c.body["alert_id"] != "9" || c.body["hub"] != "hub-1" || c.body["event"] != "fired" || aps["alert_id"] != nil {
		t.Fatalf("custom keys must sit next to aps: %v", c.body)
	}
}

func TestAPNsSeverityAndEnvironment(t *testing.T) {
	f := newAPNsFixture(t)
	for sev, want := range map[string][2]string{"info": {"passive", "5"}, "warning": {"active", "10"}, "": {"active", "10"}} {
		m := apnsMessage(sev)
		m.Data["event"] = "resolved"
		if err := f.a.Send(context.Background(), m); err != nil {
			t.Fatal(err)
		}
		c := f.last(t)
		aps := c.body["aps"].(map[string]any)
		if aps["interruption-level"] != want[0] || c.header.Get("Apns-Priority") != want[1] || aps["category"] != nil {
			t.Errorf("severity %q: level %v, priority %q, category %v", sev, aps["interruption-level"], c.header.Get("Apns-Priority"), aps["category"])
		}
	}
	m := apnsMessage("warning")
	m.Env, m.CollapseKey = "sandbox", ""
	if err := f.a.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if c := f.last(t); c.path != "/sandbox/3/device/"+hexToken || c.header.Get("Apns-Collapse-Id") != "" {
		t.Fatalf("sandbox: %s, collapse %q", c.path, c.header.Get("Apns-Collapse-Id"))
	}
}

func TestAPNsErrors(t *testing.T) {
	f := newAPNsFixture(t)
	for _, c := range []struct {
		status    int
		reason    string
		invalid   bool
		throttled bool
	}{
		{400, "BadDeviceToken", true, false},
		{400, "DeviceTokenNotForTopic", true, false},
		{410, "Unregistered", true, false},
		{410, "ExpiredToken", true, false},
		{429, "TooManyRequests", false, true},
		{400, "BadCollapseId", false, false},
		{500, "InternalServerError", false, false},
	} {
		f.respond(c.status, c.reason)
		err := f.a.Send(context.Background(), apnsMessage("warning"))
		var pe *ProviderError
		if !errors.As(err, &pe) || pe.Status != c.status || pe.Reason != c.reason ||
			errors.Is(err, ErrInvalidToken) != c.invalid || errors.Is(err, ErrThrottled) != c.throttled {
			t.Errorf("%d %s: err = %v", c.status, c.reason, err)
		}
	}

	f.respond(200, "")
	big := apnsMessage("warning")
	big.Body = strings.Repeat("x", 5000)
	before := f.count()
	var pe *ProviderError
	if err := f.a.Send(context.Background(), big); !errors.As(err, &pe) || pe.Reason != "PayloadTooLarge" || f.count() != before {
		t.Fatalf("oversized payload: err = %v, %d requests", err, f.count()-before)
	}

	f.srv.Close()
	err := f.a.Send(context.Background(), apnsMessage("warning"))
	if err == nil || strings.Contains(strings.ToLower(err.Error()), hexToken) {
		t.Fatalf("transport error = %v; want an error without the device token", err)
	}
}

func TestAPNsProviderTokenLifetime(t *testing.T) {
	f := newAPNsFixture(t)
	send := func() string {
		t.Helper()
		_ = f.a.Send(context.Background(), apnsMessage("warning")) // the 403 below is expected
		return f.jwt(t)
	}
	first := send()
	if send() != first {
		t.Fatal("token not reused right away")
	}
	f.clk.Advance(49 * time.Minute)
	if send() != first {
		t.Fatal("token not reused after 49 minutes")
	}
	f.clk.Advance(2 * time.Minute)
	second := send()
	if second == first {
		t.Fatal("token not refreshed after 51 minutes")
	}
	if _, c := verifyES256(t, f.pub, second); c["iat"] != float64(f.clk.Now().Unix()) {
		t.Fatalf("iat = %v", c["iat"])
	}

	// APNs calls the token expired: refresh, but never within 20 minutes of the last one.
	f.clk.Advance(5 * time.Minute)
	f.respond(403, "ExpiredProviderToken")
	send()
	f.respond(200, "")
	if send() != second {
		t.Fatal("refreshed within 20 minutes")
	}
	f.clk.Advance(16 * time.Minute)
	if send() == second {
		t.Fatal("stale token kept after 21 minutes")
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./relay/ -run 'ES256|RS256|KeyParsing|APNs'`
Expected: 编译失败，输出含 `undefined: ParseECPrivateKeyPEM`、`undefined: NewAPNs`。

- [ ] **Step 3: 写 `relay/jwt.go`**

```go
package relay

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"time"
)

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func jwtInput(header, claims any) (string, error) {
	h, err := json.Marshal(header)
	if err != nil {
		return "", err
	}
	c, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	return b64(h) + "." + b64(c), nil
}

// signES256 returns a compact JWS signed with ES256. The signature is R||S,
// 32 bytes each (RFC 7518, section 3.4), not ASN.1.
func signES256(key *ecdsa.PrivateKey, header, claims any) (string, error) {
	input, err := jwtInput(header, claims)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(input))
	r, s, err := ecdsa.Sign(rand.Reader, key, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return input + "." + b64(sig), nil
}

// signRS256 returns a compact JWS signed with RSASSA-PKCS1-v1_5 and SHA-256.
func signRS256(key *rsa.PrivateKey, header, claims any) (string, error) {
	input, err := jwtInput(header, claims)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return input + "." + b64(sig), nil
}

func parsePKCS8PEM(data []byte) (any, error) {
	block, _ := pem.Decode(data)
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, errors.New("relay: expected a PEM block of type PRIVATE KEY (PKCS #8)")
	}
	return x509.ParsePKCS8PrivateKey(block.Bytes)
}

// ParseECPrivateKeyPEM reads an APNs authentication key (.p8): a PKCS #8
// P-256 private key.
func ParseECPrivateKeyPEM(data []byte) (*ecdsa.PrivateKey, error) {
	k, err := parsePKCS8PEM(data)
	if err != nil {
		return nil, err
	}
	ec, ok := k.(*ecdsa.PrivateKey)
	if !ok || ec.Curve != elliptic.P256() {
		return nil, errors.New("relay: the APNs key must be a P-256 EC key")
	}
	return ec, nil
}

// ParseRSAPrivateKeyPEM reads the private_key of a Google service account.
func ParseRSAPrivateKeyPEM(data []byte) (*rsa.PrivateKey, error) {
	k, err := parsePKCS8PEM(data)
	if err != nil {
		return nil, err
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("relay: the service account key must be an RSA key")
	}
	return rk, nil
}

// NewHTTP2Client returns a client that negotiates HTTP/2 over TLS 1.2 or
// later, as APNs requires.
func NewHTTP2Client() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.ForceAttemptHTTP2 = true
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	return &http.Client{Transport: tr, Timeout: 15 * time.Second}
}
```

- [ ] **Step 4: 写 `relay/apns.go`**

```go
package relay

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	APNsProductionURL = "https://api.push.apple.com"
	APNsSandboxURL    = "https://api.sandbox.push.apple.com"
	// DefaultAPNsTopic is the bundle id of the OmniViewPlus app.
	DefaultAPNsTopic = "com.tsix2019.omniviewplus"
	// APNsCategoryFired is the notification category of a fired alert; the
	// app registers an "acknowledge" action for it.
	APNsCategoryFired = "OVP_ALERT_FIRED"

	apnsTokenRefresh = 50 * time.Minute // Apple: at least every 60 minutes
	apnsTokenMinAge  = 20 * time.Minute // Apple: at most every 20 minutes
	apnsMaxPayload   = 4096
	apnsExpiry       = time.Hour
)

// APNsConfig configures the APNs sender.
type APNsConfig struct {
	KeyID  string // 10-character key id of the .p8 key
	TeamID string // 10-character team id
	Topic  string // bundle id; DefaultAPNsTopic when empty
	Key    *ecdsa.PrivateKey
	Client *http.Client // NewHTTP2Client() when nil

	ProductionURL, SandboxURL string // the Apple hosts when empty; tests point them elsewhere
}

// APNs sends alert notifications through the APNs provider API with
// token-based authentication.
type APNs struct {
	cfg APNsConfig
	clk clock.Clock

	mu     sync.Mutex
	jwt    string
	issued time.Time
	stale  bool
}

func NewAPNs(cfg APNsConfig, clk clock.Clock) *APNs {
	if cfg.Topic == "" {
		cfg.Topic = DefaultAPNsTopic
	}
	if cfg.Client == nil {
		cfg.Client = NewHTTP2Client()
	}
	if cfg.ProductionURL == "" {
		cfg.ProductionURL = APNsProductionURL
	}
	if cfg.SandboxURL == "" {
		cfg.SandboxURL = APNsSandboxURL
	}
	return &APNs{cfg: cfg, clk: clk}
}

// providerToken returns the current JWT, signing a new one when it is 50
// minutes old, or when APNs rejected it and it is at least 20 minutes old.
func (a *APNs) providerToken() (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.clk.Now()
	age := now.Sub(a.issued)
	if a.jwt != "" && age < apnsTokenRefresh && !(a.stale && age >= apnsTokenMinAge) {
		return a.jwt, nil
	}
	tok, err := signES256(a.cfg.Key,
		map[string]string{"alg": "ES256", "kid": a.cfg.KeyID},
		map[string]any{"iss": a.cfg.TeamID, "iat": now.Unix()})
	if err != nil {
		return "", err
	}
	a.jwt, a.issued, a.stale = tok, now, false
	return tok, nil
}

func (a *APNs) markStale() {
	a.mu.Lock()
	a.stale = true
	a.mu.Unlock()
}

func interruptionLevel(severity string) string {
	switch severity {
	case "critical":
		return "time-sensitive"
	case "info":
		return "passive"
	default:
		return "active"
	}
}

func apnsPayload(m *Message) ([]byte, error) {
	aps := map[string]any{
		"alert":              map[string]string{"title": m.Title, "body": m.Body},
		"sound":              "default",
		"interruption-level": interruptionLevel(m.Severity),
	}
	if hub := m.Data["hub"]; hub != "" {
		aps["thread-id"] = hub
	}
	if m.Data["event"] == "fired" && m.Data["alert_id"] != "" {
		aps["category"] = APNsCategoryFired
	}
	out := map[string]any{"aps": aps}
	for k, v := range m.Data { // custom keys sit next to aps
		out[k] = v
	}
	return json.Marshal(out)
}

func (a *APNs) Send(ctx context.Context, m *Message) error {
	payload, err := apnsPayload(m)
	if err != nil {
		return err
	}
	if len(payload) > apnsMaxPayload {
		return NewProviderError(0, "PayloadTooLarge", nil)
	}
	token, err := a.providerToken()
	if err != nil {
		return err
	}
	base := a.cfg.ProductionURL
	if m.Env == "sandbox" {
		base = a.cfg.SandboxURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/3/device/"+strings.ToLower(m.Token), bytes.NewReader(payload))
	if err != nil {
		return errors.New("apns: cannot build the request")
	}
	priority := "10"
	if m.Severity == "info" {
		priority = "5"
	}
	h := req.Header
	h.Set("Authorization", "bearer "+token)
	h.Set("Apns-Topic", a.cfg.Topic)
	h.Set("Apns-Push-Type", "alert")
	h.Set("Apns-Priority", priority)
	h.Set("Apns-Expiration", strconv.FormatInt(a.clk.Now().Add(apnsExpiry).Unix(), 10))
	if m.CollapseKey != "" {
		h.Set("Apns-Collapse-Id", m.CollapseKey)
	}
	h.Set("Content-Type", "application/json")

	resp, err := a.cfg.Client.Do(req)
	if err != nil {
		return errors.New("apns: request failed") // the error text would contain the URL, which holds the device token
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	var e struct {
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(body, &e)
	var cause error
	switch e.Reason {
	case "BadDeviceToken", "DeviceTokenNotForTopic", "Unregistered", "ExpiredToken":
		cause = ErrInvalidToken
	case "TooManyRequests":
		cause = ErrThrottled
	case "ExpiredProviderToken", "InvalidProviderToken":
		a.markStale()
	}
	if resp.StatusCode == http.StatusGone {
		cause = ErrInvalidToken
	}
	return NewProviderError(resp.StatusCode, e.Reason, cause)
}
```

- [ ] **Step 5: 运行，确认通过**

Run: `go test ./relay/ -v`
Expected: 新增的 `TestES256RoundTrip`、`TestRS256RoundTrip`、`TestKeyParsingRejectsTheWrongKind`、`TestAPNsRequest`、`TestAPNsSeverityAndEnvironment`、`TestAPNsErrors`、`TestAPNsProviderTokenLifetime` 与之前的测试全部 `PASS`。`TestAPNsRequest` 断言 `HTTP/2`：若输出 `HTTP/1 /3/device/…`，说明 `httptest` 的 `EnableHTTP2` 没在 `StartTLS` 之前设置。

- [ ] **Step 6: 提交**

```bash
git add relay/jwt.go relay/jwt_test.go relay/apns.go relay/apns_test.go
git commit -m "feat(relay): APNs sender with ES256 provider tokens over HTTP/2"
```

---

### Task 13: FCM 发送器（服务账号换取访问令牌）

**Files:**
- Create: `relay/fcm.go`
- Test: `relay/fcm_test.go`

**Interfaces:**
- Consumes: 任务 10：`Message`、`ErrInvalidToken`、`ErrThrottled`、`NewProviderError`、`ProviderError`；任务 12：`signRS256`、`ParseRSAPrivateKeyPEM`、`NewHTTP2Client`，测试辅助 `pemPKCS8`、`verifyRS256`；`internal/clock`。外部接口见「第三方接口依据」表中 FCM 三行、Google 服务账号换令牌与服务账号密钥文件两行。
- Produces:

```go
const FCMScope = "https://www.googleapis.com/auth/firebase.messaging"
const GoogleTokenURL = "https://oauth2.googleapis.com/token"
const FCMBaseURL = "https://fcm.googleapis.com"
const AndroidChannelAlerts = "ovp_alerts"
const AndroidChannelCritical = "ovp_critical"
type ServiceAccount struct{ Type, ProjectID, PrivateKeyID, PrivateKey, ClientEmail string }
func ParseServiceAccount(data []byte) (*ServiceAccount, *rsa.PrivateKey, error)
type FCMConfig struct{ Account *ServiceAccount; Key *rsa.PrivateKey; Client *http.Client; TokenURL, BaseURL string }
type FCM struct{ /* … */ }
func NewFCM(cfg FCMConfig, clk clock.Clock) *FCM   // implements Sender
```

**行为要点**

- 访问令牌：JWT 头 `{"alg":"RS256","typ":"JWT","kid":<private_key_id>}`，声明 `{"iss":<client_email>,"scope":FCMScope,"aud":"https://oauth2.googleapis.com/token","iat":<现在>,"exp":<现在+3600>}`；以 `application/x-www-form-urlencoded` 提交 `grant_type=urn:ietf:params:oauth:grant-type:jwt-bearer&assertion=<JWT>`；读 `access_token`、`expires_in`。到期前 5 分钟内重新获取；FCM 回 401 时丢弃缓存的访问令牌。换令牌失败 → `ProviderError{Reason: "oauth_token"}`。
- 发送：`POST <base>/v1/projects/<project_id>/messages:send`，`Authorization: Bearer <access_token>`，体 `{"message":{"token","notification":{"title","body"},"data":{…, "severity"},"android":{"collapse_key","priority","ttl":"3600s","notification":{"channel_id","tag"}}}}`。`priority`：`info` 为 `NORMAL`，其余 `HIGH`；`channel_id`：`critical` 为 `ovp_critical`，其余 `ovp_alerts`（App 计划按这两个 ID 建通知渠道）；`collapse_key` 与 `tag` 都取消息的 `collapse_key`（为空时省略）。`data` 复制消息的 `data`，非空 `severity` 另放一份。
- 错误：取 `error.details[]` 里 `@type` 为 `type.googleapis.com/google.firebase.fcm.v1.FcmError` 的 `errorCode`，没有时取 `error.status`。`UNREGISTERED`、`SENDER_ID_MISMATCH` → 包装 `ErrInvalidToken`；`QUOTA_EXCEEDED` → 包装 `ErrThrottled`；`INVALID_ARGUMENT` 等其他 → 不包装（官方说明不要据 `INVALID_ARGUMENT` 删令牌）。网络错误返回固定文本。

- [ ] **Step 1: 写失败的测试**

创建 `relay/fcm_test.go`：

```go
package relay

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

type fcmCall struct {
	auth string
	body map[string]any
}

type fcmFixture struct {
	f   *FCM
	clk *clock.Fake
	pub *rsa.PublicKey

	mu          sync.Mutex
	tokenCalls  []url.Values
	sends       []fcmCall
	tokenStatus int
	sendStatus  int
	sendBody    string
}

func serviceAccountJSON(t *testing.T, key any) []byte {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "proj-1", "private_key_id": "key-1",
		"private_key": string(pemPKCS8(t, key)), "client_email": "relay@proj-1.iam.gserviceaccount.com",
		"client_id": "1234", "token_uri": "https://oauth2.googleapis.com/token",
	})
	return raw
}

func newFCMFixture(t *testing.T) *fcmFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	sa, parsed, err := ParseServiceAccount(serviceAccountJSON(t, key))
	if err != nil {
		t.Fatal(err)
	}
	fx := &fcmFixture{clk: clock.NewFake(time.Unix(1_790_000_000, 0)), pub: &key.PublicKey, tokenStatus: 200, sendStatus: 200, sendBody: `{"name":"projects/proj-1/messages/0:1"}`}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
			http.Error(w, "content type", 400)
			return
		}
		_ = r.ParseForm()
		fx.mu.Lock()
		fx.tokenCalls = append(fx.tokenCalls, r.PostForm)
		n, status := len(fx.tokenCalls), fx.tokenStatus
		fx.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status == 200 {
			_, _ = w.Write([]byte(`{"access_token":"ya29.n` + strconv.Itoa(n) + `","expires_in":3600,"token_type":"Bearer"}`))
		} else {
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Invalid JWT Signature."}`))
		}
	})
	mux.HandleFunc("POST /v1/projects/proj-1/messages:send", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		fx.mu.Lock()
		fx.sends = append(fx.sends, fcmCall{auth: r.Header.Get("Authorization"), body: body})
		status, reply := fx.sendStatus, fx.sendBody
		fx.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	fx.f = NewFCM(FCMConfig{Account: sa, Key: parsed, Client: srv.Client(), TokenURL: srv.URL + "/token", BaseURL: srv.URL}, fx.clk)
	return fx
}

func (fx *fcmFixture) set(tokenStatus, sendStatus int, sendBody string) {
	fx.mu.Lock()
	fx.tokenStatus, fx.sendStatus, fx.sendBody = tokenStatus, sendStatus, sendBody
	fx.mu.Unlock()
}

func (fx *fcmFixture) tokenAt(i int) url.Values {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	return fx.tokenCalls[i]
}

func (fx *fcmFixture) sendAt(i int) fcmCall {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	return fx.sends[i]
}

func (fx *fcmFixture) counts() (tokens, sends int) {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	return len(fx.tokenCalls), len(fx.sends)
}

func fcmAlert(severity string) *Message {
	return &Message{Provider: ProviderFCM, Token: "dQw4w9WgXcQ:APA91b-token", Title: "[CRITICAL] nas offline", Body: "No report",
		Severity: severity, CollapseKey: "alert-9", Data: map[string]string{"alert_id": "9", "hub": "hub-1", "event": "fired"}}
}

func TestFCMRequest(t *testing.T) {
	fx := newFCMFixture(t)
	if err := fx.f.Send(context.Background(), fcmAlert("critical")); err != nil {
		t.Fatal(err)
	}
	form := fx.tokenAt(0)
	if form.Get("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" {
		t.Fatalf("grant_type = %q", form.Get("grant_type"))
	}
	h, c := verifyRS256(t, fx.pub, form.Get("assertion"))
	now := float64(fx.clk.Now().Unix())
	if h["alg"] != "RS256" || h["typ"] != "JWT" || h["kid"] != "key-1" {
		t.Fatalf("JWT header %v", h)
	}
	if c["iss"] != "relay@proj-1.iam.gserviceaccount.com" || c["scope"] != FCMScope || c["aud"] != GoogleTokenURL ||
		c["iat"] != now || c["exp"] != now+3600 {
		t.Fatalf("JWT claims %v", c)
	}

	call := fx.sendAt(0)
	if call.auth != "Bearer ya29.n1" {
		t.Fatalf("Authorization = %q", call.auth)
	}
	msg := call.body["message"].(map[string]any)
	n := msg["notification"].(map[string]any)
	data := msg["data"].(map[string]any)
	android := msg["android"].(map[string]any)
	an := android["notification"].(map[string]any)
	if msg["token"] != "dQw4w9WgXcQ:APA91b-token" || n["title"] != "[CRITICAL] nas offline" || n["body"] != "No report" {
		t.Fatalf("message = %v", msg)
	}
	if data["alert_id"] != "9" || data["hub"] != "hub-1" || data["event"] != "fired" || data["severity"] != "critical" {
		t.Fatalf("data = %v", data)
	}
	if android["priority"] != "HIGH" || android["ttl"] != "3600s" || android["collapse_key"] != "alert-9" ||
		an["channel_id"] != AndroidChannelCritical || an["tag"] != "alert-9" {
		t.Fatalf("android = %v", android)
	}
}

func TestFCMLowSeverity(t *testing.T) {
	fx := newFCMFixture(t)
	m := fcmAlert("info")
	m.CollapseKey = ""
	if err := fx.f.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	android := fx.sendAt(0).body["message"].(map[string]any)["android"].(map[string]any)
	an := android["notification"].(map[string]any)
	if android["priority"] != "NORMAL" || an["channel_id"] != AndroidChannelAlerts || android["collapse_key"] != nil || an["tag"] != nil {
		t.Fatalf("android = %v", android)
	}
}

func TestFCMAccessTokenIsCached(t *testing.T) {
	fx := newFCMFixture(t)
	ctx := context.Background()
	_ = fx.f.Send(ctx, fcmAlert("warning"))
	_ = fx.f.Send(ctx, fcmAlert("warning"))
	if tokens, sends := fx.counts(); tokens != 1 || sends != 2 {
		t.Fatalf("%d token calls for %d sends; want 1", tokens, sends)
	}
	fx.clk.Advance(54 * time.Minute)
	_ = fx.f.Send(ctx, fcmAlert("warning"))
	if tokens, _ := fx.counts(); tokens != 1 {
		t.Fatal("refreshed more than 5 minutes before expiry")
	}
	fx.clk.Advance(time.Minute)
	_ = fx.f.Send(ctx, fcmAlert("warning"))
	if tokens, _ := fx.counts(); tokens != 2 || fx.sendAt(3).auth != "Bearer ya29.n2" {
		t.Fatalf("token calls = %d, last auth %q", tokens, fx.sendAt(3).auth)
	}
}

func fcmError(code int, status, errorCode string) string {
	details := ""
	if errorCode != "" {
		details = `,"details":[{"@type":"type.googleapis.com/google.firebase.fcm.v1.FcmError","errorCode":"` + errorCode + `"}]`
	}
	return `{"error":{"code":` + strconv.Itoa(code) + `,"message":"m","status":"` + status + `"` + details + `}}`
}

func TestFCMErrors(t *testing.T) {
	fx := newFCMFixture(t)
	for _, c := range []struct {
		status            int
		body              string
		reason            string
		invalid, throttle bool
	}{
		{404, fcmError(404, "NOT_FOUND", "UNREGISTERED"), "UNREGISTERED", true, false},
		{403, fcmError(403, "PERMISSION_DENIED", "SENDER_ID_MISMATCH"), "SENDER_ID_MISMATCH", true, false},
		{400, fcmError(400, "INVALID_ARGUMENT", "INVALID_ARGUMENT"), "INVALID_ARGUMENT", false, false},
		{429, fcmError(429, "RESOURCE_EXHAUSTED", "QUOTA_EXCEEDED"), "QUOTA_EXCEEDED", false, true},
		{404, fcmError(404, "NOT_FOUND", ""), "NOT_FOUND", false, false},
		{503, fcmError(503, "UNAVAILABLE", "UNAVAILABLE"), "UNAVAILABLE", false, false},
	} {
		fx.set(200, c.status, c.body)
		err := fx.f.Send(context.Background(), fcmAlert("warning"))
		var pe *ProviderError
		if !errors.As(err, &pe) || pe.Status != c.status || pe.Reason != c.reason ||
			errors.Is(err, ErrInvalidToken) != c.invalid || errors.Is(err, ErrThrottled) != c.throttle {
			t.Errorf("%d %s: err = %v", c.status, c.reason, err)
		}
	}

	// 401 drops the cached access token.
	before, _ := fx.counts()
	fx.set(200, 401, fcmError(401, "UNAUTHENTICATED", "THIRD_PARTY_AUTH_ERROR"))
	_ = fx.f.Send(context.Background(), fcmAlert("warning"))
	fx.set(200, 200, `{"name":"x"}`)
	if err := fx.f.Send(context.Background(), fcmAlert("warning")); err != nil {
		t.Fatal(err)
	}
	if after, _ := fx.counts(); after != before+1 {
		t.Fatalf("token calls %d -> %d; want one more after a 401", before, after)
	}
}

func TestFCMTokenEndpointFailure(t *testing.T) {
	fx := newFCMFixture(t)
	fx.set(400, 200, `{"name":"x"}`)
	err := fx.f.Send(context.Background(), fcmAlert("warning"))
	var pe *ProviderError
	if !errors.As(err, &pe) || pe.Reason != "oauth_token" {
		t.Fatalf("err = %v", err)
	}
	if _, sends := fx.counts(); sends != 0 {
		t.Fatal("sent without an access token")
	}
}

func TestParseServiceAccount(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	sa, parsed, err := ParseServiceAccount(serviceAccountJSON(t, key))
	if err != nil || sa.ProjectID != "proj-1" || sa.ClientEmail != "relay@proj-1.iam.gserviceaccount.com" || sa.PrivateKeyID != "key-1" || !parsed.Equal(key) {
		t.Fatalf("ParseServiceAccount = %+v, %v", sa, err)
	}
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	var m map[string]string
	_ = json.Unmarshal(serviceAccountJSON(t, key), &m)
	for name, mutate := range map[string]func(map[string]string){
		"wrong type": func(m map[string]string) { m["type"] = "authorized_user" },
		"no project": func(m map[string]string) { delete(m, "project_id") },
		"no email":   func(m map[string]string) { delete(m, "client_email") },
		"EC key":     func(m map[string]string) { m["private_key"] = string(pemPKCS8(t, ec)) },
	} {
		c := map[string]string{}
		for k, v := range m {
			c[k] = v
		}
		mutate(c)
		raw, _ := json.Marshal(c)
		if _, _, err := ParseServiceAccount(raw); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, _, err := ParseServiceAccount([]byte("{")); err == nil {
		t.Error("broken JSON accepted")
	}
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./relay/ -run 'FCM|ServiceAccount'`
Expected: 编译失败，输出含 `undefined: ParseServiceAccount`、`undefined: NewFCM`。

- [ ] **Step 3: 写实现**

创建 `relay/fcm.go`：

```go
package relay

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	FCMScope       = "https://www.googleapis.com/auth/firebase.messaging"
	GoogleTokenURL = "https://oauth2.googleapis.com/token"
	FCMBaseURL     = "https://fcm.googleapis.com"
	// Android notification channels the app creates.
	AndroidChannelAlerts   = "ovp_alerts"
	AndroidChannelCritical = "ovp_critical"

	fcmTTL         = "3600s"
	fcmTokenMargin = 5 * time.Minute
	fcmErrorType   = "type.googleapis.com/google.firebase.fcm.v1.FcmError"
)

// ServiceAccount holds the fields of a Google service account key file
// that the relay uses.
type ServiceAccount struct {
	Type         string `json:"type"`
	ProjectID    string `json:"project_id"`
	PrivateKeyID string `json:"private_key_id"`
	PrivateKey   string `json:"private_key"`
	ClientEmail  string `json:"client_email"`
}

// ParseServiceAccount reads a service account key file (JSON).
func ParseServiceAccount(data []byte) (*ServiceAccount, *rsa.PrivateKey, error) {
	var sa ServiceAccount
	if err := json.Unmarshal(data, &sa); err != nil {
		return nil, nil, fmt.Errorf("relay: service account file: %w", err)
	}
	if sa.Type != "service_account" || sa.ProjectID == "" || sa.ClientEmail == "" || sa.PrivateKey == "" {
		return nil, nil, errors.New("relay: not a service account key file (type service_account, project_id, client_email and private_key are required)")
	}
	key, err := ParseRSAPrivateKeyPEM([]byte(sa.PrivateKey))
	if err != nil {
		return nil, nil, err
	}
	return &sa, key, nil
}

// FCMConfig configures the FCM sender.
type FCMConfig struct {
	Account *ServiceAccount
	Key     *rsa.PrivateKey
	Client  *http.Client // NewHTTP2Client() when nil

	TokenURL, BaseURL string // the Google hosts when empty; tests point them elsewhere
}

// FCM sends notifications through the FCM HTTP v1 API.
type FCM struct {
	cfg FCMConfig
	clk clock.Clock

	mu      sync.Mutex
	access  string
	expires time.Time
}

func NewFCM(cfg FCMConfig, clk clock.Clock) *FCM {
	if cfg.Client == nil {
		cfg.Client = NewHTTP2Client()
	}
	if cfg.TokenURL == "" {
		cfg.TokenURL = GoogleTokenURL
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = FCMBaseURL
	}
	return &FCM{cfg: cfg, clk: clk}
}

// accessToken returns an OAuth 2.0 access token, exchanging a fresh signed
// JWT for one when the cached token expires within five minutes.
func (f *FCM) accessToken(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.clk.Now()
	if f.access != "" && now.Before(f.expires.Add(-fcmTokenMargin)) {
		return f.access, nil
	}
	header := map[string]string{"alg": "RS256", "typ": "JWT"}
	if kid := f.cfg.Account.PrivateKeyID; kid != "" {
		header["kid"] = kid
	}
	iat := now.Unix()
	assertion, err := signRS256(f.cfg.Key, header, map[string]any{
		"iss": f.cfg.Account.ClientEmail, "scope": FCMScope, "aud": GoogleTokenURL, "iat": iat, "exp": iat + 3600,
	})
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, f.cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errors.New("fcm: cannot build the token request")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := f.cfg.Client.Do(req)
	if err != nil {
		return "", errors.New("fcm: token request failed")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	var tr struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal(body, &tr) != nil || tr.AccessToken == "" || tr.ExpiresIn <= 0 {
		return "", NewProviderError(resp.StatusCode, "oauth_token", nil)
	}
	f.access, f.expires = tr.AccessToken, now.Add(time.Duration(tr.ExpiresIn)*time.Second)
	return f.access, nil
}

func (f *FCM) dropAccess() {
	f.mu.Lock()
	f.access = ""
	f.mu.Unlock()
}

type fcmNotification struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type fcmAndroidNotification struct {
	ChannelID string `json:"channel_id"`
	Tag       string `json:"tag,omitempty"`
}

type fcmAndroid struct {
	CollapseKey  string                 `json:"collapse_key,omitempty"`
	Priority     string                 `json:"priority"`
	TTL          string                 `json:"ttl"`
	Notification fcmAndroidNotification `json:"notification"`
}

type fcmMessage struct {
	Token        string            `json:"token"`
	Notification fcmNotification   `json:"notification"`
	Data         map[string]string `json:"data,omitempty"`
	Android      fcmAndroid        `json:"android"`
}

func buildFCM(m *Message) fcmMessage {
	data := make(map[string]string, len(m.Data)+1)
	for k, v := range m.Data {
		data[k] = v
	}
	if m.Severity != "" {
		data["severity"] = m.Severity
	}
	priority, channel := "HIGH", AndroidChannelAlerts
	if m.Severity == "info" {
		priority = "NORMAL"
	}
	if m.Severity == "critical" {
		channel = AndroidChannelCritical
	}
	return fcmMessage{
		Token:        m.Token,
		Notification: fcmNotification{Title: m.Title, Body: m.Body},
		Data:         data,
		Android: fcmAndroid{
			CollapseKey:  m.CollapseKey,
			Priority:     priority,
			TTL:          fcmTTL,
			Notification: fcmAndroidNotification{ChannelID: channel, Tag: m.CollapseKey},
		},
	}
}

func (f *FCM) Send(ctx context.Context, m *Message) error {
	access, err := f.accessToken(ctx)
	if err != nil {
		return err
	}
	body, err := json.Marshal(map[string]fcmMessage{"message": buildFCM(m)})
	if err != nil {
		return err
	}
	endpoint := f.cfg.BaseURL + "/v1/projects/" + url.PathEscape(f.cfg.Account.ProjectID) + "/messages:send"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("fcm: cannot build the request")
	}
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.cfg.Client.Do(req)
	if err != nil {
		return errors.New("fcm: request failed")
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	if resp.StatusCode == http.StatusUnauthorized {
		f.dropAccess()
	}
	reason, cause := fcmReason(raw)
	return NewProviderError(resp.StatusCode, reason, cause)
}

// fcmReason extracts the FCM error code and maps it to the relay's errors.
func fcmReason(body []byte) (string, error) {
	var e struct {
		Error struct {
			Status  string `json:"status"`
			Details []struct {
				Type      string `json:"@type"`
				ErrorCode string `json:"errorCode"`
			} `json:"details"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &e)
	reason := e.Error.Status
	for _, d := range e.Error.Details {
		if d.Type == fcmErrorType && d.ErrorCode != "" {
			reason = d.ErrorCode
			break
		}
	}
	switch reason {
	case "UNREGISTERED", "SENDER_ID_MISMATCH":
		return reason, ErrInvalidToken
	case "QUOTA_EXCEEDED":
		return reason, ErrThrottled
	}
	return reason, nil
}
```

- [ ] **Step 4: 运行，确认通过**

Run: `go test ./relay/ -v`
Expected: `TestFCMRequest`、`TestFCMLowSeverity`、`TestFCMAccessTokenIsCached`、`TestFCMErrors`、`TestFCMTokenEndpointFailure`、`TestParseServiceAccount` 与之前的测试全部 `PASS`。

- [ ] **Step 5: 提交**

```bash
git add relay/fcm.go relay/fcm_test.go
git commit -m "feat(relay): FCM HTTP v1 sender with service account tokens"
```

---

### Task 14: 中继的配置、入口、镜像与部署说明

**Files:**
- Create: `relay/config.go`、`relay/cmd/ovp-relay/main.go`
- Test: `relay/config_test.go`、`relay/cmd/ovp-relay/main_test.go`
- Create: `deploy/Dockerfile.relay`、`deploy/RELAY.md`
- Modify: `deploy/deploy_test.go`（文件末尾追加两个测试函数）

**Interfaces:**
- Consumes: 任务 10–13 的 `NewServer`、`Options`、`Sender`、`NewAPNs`、`APNsConfig`、`DefaultAPNsTopic`、`ParseECPrivateKeyPEM`、`NewFCM`、`FCMConfig`、`ParseServiceAccount`、`ProviderAPNs`、`ProviderFCM`，测试辅助 `pemPKCS8`、`serviceAccountJSON`；`internal/clock.Real()`；`proto/meta`（`Version`、`VersionText(binary string) string`）；第 1 期计划 7 的 `deploy/deploy_test.go`（`read(t, name)`、`wantAll(t, file, content, parts...)`）。
- Produces:

```go
type Config struct {
	Listen                                        string // RELAY_LISTEN, default ":8080"
	APNsKeyFile, APNsKeyID, APNsTeamID, APNsTopic string // APNS_*; topic defaults to DefaultAPNsTopic
	FCMServiceAccountFile                         string // FCM_SERVICE_ACCOUNT_FILE
	TrustedProxies                                []netip.Prefix // RELAY_TRUSTED_PROXIES, comma-separated IPs or CIDRs
}
func LoadConfig(getenv func(string) string) (Config, error)
func (c Config) Senders(clk clock.Clock) (map[string]Sender, error)
```

可执行文件 `ovp-relay`：`ovp-relay`（运行）、`ovp-relay version`（打印 `meta.VersionText("ovp-relay")`）。日志为 JSON，写到标准错误。收到 SIGINT/SIGTERM 后 10 秒内优雅退出。

**行为要点**

- 规格 5.2 的六个环境变量照原样；另加可选的 `RELAY_TRUSTED_PROXIES`（见「规格澄清」第 15 条），未设置时只看直连地址。
- APNs：`APNS_KEY_FILE`、`APNS_KEY_ID`、`APNS_TEAM_ID` 三者要么都不设（APNs 不可用），要么都设（Key ID 与 Team ID 各 10 个字符，Apple 文档的格式）；只设了一部分 → 启动失败，避免以为配好了。FCM：设了 `FCM_SERVICE_ACCOUNT_FILE` 就启用。缺少某一提供方时，启动日志各记一行 `provider not configured`，该提供方的消息回 `provider_error`，另一提供方照常（规格 5.2）。
- 镜像从源码构建（只需 `go.mod`、`go.sum`、`internal/clock`、`proto/meta`、`relay`），以非 root 用户运行，监听 8080，自带健康检查。本期不在发布流程里推送中继镜像（见「规格澄清」第 19 条）。

- [ ] **Step 1: 写失败的测试**

创建 `relay/config_test.go`：

```go
package relay

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadConfigDefaults(t *testing.T) {
	c, err := LoadConfig(env(nil))
	if err != nil || c.Listen != ":8080" || c.APNsTopic != DefaultAPNsTopic || c.APNsKeyFile != "" || len(c.TrustedProxies) != 0 {
		t.Fatalf("defaults = %+v, %v", c, err)
	}
	s, err := c.Senders(clock.NewFake(time.Unix(0, 0)))
	if err != nil || len(s) != 0 {
		t.Fatalf("senders without credentials = %v, %v", s, err)
	}
}

func TestLoadConfigBuildsBothSenders(t *testing.T) {
	dir := t.TempDir()
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	p8 := filepath.Join(dir, "AuthKey_KEYID12345.p8")
	sa := filepath.Join(dir, "service-account.json")
	if err := os.WriteFile(p8, pemPKCS8(t, ec), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sa, serviceAccountJSON(t, rk), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := LoadConfig(env(map[string]string{
		"RELAY_LISTEN": "127.0.0.1:9000", "APNS_KEY_FILE": p8, "APNS_KEY_ID": "KEYID12345", "APNS_TEAM_ID": "TEAMID1234",
		"APNS_TOPIC": "org.example.ovp", "FCM_SERVICE_ACCOUNT_FILE": sa, "RELAY_TRUSTED_PROXIES": "10.0.0.0/8, 127.0.0.1",
	}))
	if err != nil || c.Listen != "127.0.0.1:9000" || c.APNsTopic != "org.example.ovp" || len(c.TrustedProxies) != 2 ||
		c.TrustedProxies[1].String() != "127.0.0.1/32" {
		t.Fatalf("config = %+v, %v", c, err)
	}
	s, err := c.Senders(clock.NewFake(time.Unix(0, 0)))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s[ProviderAPNs].(*APNs); !ok {
		t.Errorf("apns sender = %T", s[ProviderAPNs])
	}
	if _, ok := s[ProviderFCM].(*FCM); !ok {
		t.Errorf("fcm sender = %T", s[ProviderFCM])
	}
}

func TestLoadConfigRejectsHalfConfiguredAPNs(t *testing.T) {
	for name, m := range map[string]map[string]string{
		"key id only":     {"APNS_KEY_ID": "KEYID12345"},
		"no team":         {"APNS_KEY_FILE": "k.p8", "APNS_KEY_ID": "KEYID12345"},
		"short key id":    {"APNS_KEY_FILE": "k.p8", "APNS_KEY_ID": "K", "APNS_TEAM_ID": "TEAMID1234"},
		"bad proxy":       {"RELAY_TRUSTED_PROXIES": "10.0.0.0/33"},
		"bad proxy addr":  {"RELAY_TRUSTED_PROXIES": "proxy.local"},
	} {
		if _, err := LoadConfig(env(m)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestSendersReportUnreadableCredentials(t *testing.T) {
	dir := t.TempDir()
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	wrongKind := filepath.Join(dir, "rsa.p8")
	_ = os.WriteFile(wrongKind, pemPKCS8(t, rk), 0o600)
	for name, c := range map[string]Config{
		"missing p8":        {APNsKeyFile: filepath.Join(dir, "nope.p8"), APNsKeyID: "KEYID12345", APNsTeamID: "TEAMID1234"},
		"RSA key for APNs":  {APNsKeyFile: wrongKind, APNsKeyID: "KEYID12345", APNsTeamID: "TEAMID1234"},
		"missing FCM file":  {FCMServiceAccountFile: filepath.Join(dir, "nope.json")},
		"p8 as FCM account": {FCMServiceAccountFile: wrongKind},
	} {
		if _, err := c.Senders(clock.NewFake(time.Unix(0, 0))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
```

创建 `relay/cmd/ovp-relay/main_test.go`：

```go
package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestRunServesAndStops(t *testing.T) {
	vars := map[string]string{"RELAY_LISTEN": "127.0.0.1:0"}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	logs := &syncBuffer{}
	addr := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, func(k string) string { return vars[k] }, logs, func(a string) { addr <- a })
	}()

	var a string
	select {
	case a = <-addr:
	case err := <-done:
		t.Fatalf("run returned early: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("the relay did not start listening")
	}
	resp, err := http.Get("http://" + a + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("healthz = %d %s", resp.StatusCode, body)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("run = %v; want nil after shutdown", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("the relay did not stop")
	}
	if n := strings.Count(logs.String(), "provider not configured"); n != 2 {
		t.Fatalf("%d 'provider not configured' lines; want 2:\n%s", n, logs)
	}
}

func TestRunRejectsHalfConfiguredAPNs(t *testing.T) {
	vars := map[string]string{"RELAY_LISTEN": "127.0.0.1:0", "APNS_KEY_ID": "KEYID12345"}
	err := run(context.Background(), func(k string) string { return vars[k] }, io.Discard, nil)
	if err == nil || !strings.Contains(err.Error(), "APNS_KEY_FILE") {
		t.Fatalf("run = %v", err)
	}
}
```

在 `deploy/deploy_test.go` 末尾追加：

```go
func TestRelayDockerfile(t *testing.T) {
	wantAll(t, "Dockerfile.relay", read(t, "Dockerfile.relay"),
		"FROM golang:1.26-alpine AS build",
		"COPY relay ./relay",
		"go build -trimpath",
		"./relay/cmd/ovp-relay",
		"FROM alpine:",
		"ca-certificates",
		"USER 10001:10001",
		"EXPOSE 8080",
		"HEALTHCHECK",
		"http://127.0.0.1:8080/healthz",
		`ENTRYPOINT ["/usr/local/bin/ovp-relay"]`,
	)
}

func TestRelayDoc(t *testing.T) {
	wantAll(t, "RELAY.md", read(t, "RELAY.md"),
		"RELAY_LISTEN", "APNS_KEY_FILE", "APNS_KEY_ID", "APNS_TEAM_ID", "APNS_TOPIC",
		"FCM_SERVICE_ACCOUNT_FILE", "RELAY_TRUSTED_PROXIES", "OVP_PUSH_RELAY_URL",
		"docker build -f deploy/Dockerfile.relay", "POST /v1/push", "GET /healthz",
		"com.tsix2019.omniviewplus",
	)
}
```

- [ ] **Step 2: 运行，确认失败**

Run: `go test ./relay/... ./deploy/`
Expected: `relay` 编译失败（`undefined: LoadConfig`）；`relay/cmd/ovp-relay` 编译失败（`undefined: run`）；`deploy` 失败，输出含 `open Dockerfile.relay: no such file or directory`（Windows 上为 `The system cannot find the file specified.`）。

- [ ] **Step 3: 写 `relay/config.go`**

```go
package relay

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// Config is the relay configuration, read from the environment.
type Config struct {
	Listen                string
	APNsKeyFile           string
	APNsKeyID             string
	APNsTeamID            string
	APNsTopic             string
	FCMServiceAccountFile string
	TrustedProxies        []netip.Prefix
}

// LoadConfig reads RELAY_LISTEN, APNS_KEY_FILE, APNS_KEY_ID, APNS_TEAM_ID,
// APNS_TOPIC, FCM_SERVICE_ACCOUNT_FILE and RELAY_TRUSTED_PROXIES.
func LoadConfig(getenv func(string) string) (Config, error) {
	c := Config{
		Listen:                strings.TrimSpace(getenv("RELAY_LISTEN")),
		APNsKeyFile:           strings.TrimSpace(getenv("APNS_KEY_FILE")),
		APNsKeyID:             strings.TrimSpace(getenv("APNS_KEY_ID")),
		APNsTeamID:            strings.TrimSpace(getenv("APNS_TEAM_ID")),
		APNsTopic:             strings.TrimSpace(getenv("APNS_TOPIC")),
		FCMServiceAccountFile: strings.TrimSpace(getenv("FCM_SERVICE_ACCOUNT_FILE")),
	}
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.APNsTopic == "" {
		c.APNsTopic = DefaultAPNsTopic
	}
	for _, raw := range strings.Split(getenv("RELAY_TRUSTED_PROXIES"), ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if !strings.Contains(raw, "/") {
			a, err := netip.ParseAddr(raw)
			if err != nil {
				return c, fmt.Errorf("relay: RELAY_TRUSTED_PROXIES: %q is not an IP address or CIDR", raw)
			}
			c.TrustedProxies = append(c.TrustedProxies, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(raw)
		if err != nil {
			return c, fmt.Errorf("relay: RELAY_TRUSTED_PROXIES: %q is not an IP address or CIDR", raw)
		}
		c.TrustedProxies = append(c.TrustedProxies, p.Masked())
	}
	apns := c.APNsKeyFile != "" || c.APNsKeyID != "" || c.APNsTeamID != ""
	if apns && (c.APNsKeyFile == "" || len(c.APNsKeyID) != 10 || len(c.APNsTeamID) != 10) {
		return c, errors.New("relay: APNS_KEY_FILE, APNS_KEY_ID (10 characters) and APNS_TEAM_ID (10 characters) must be set together")
	}
	return c, nil
}

// Senders builds the configured providers. A provider without credentials
// is left out; its messages then fail with provider_error.
func (c Config) Senders(clk clock.Clock) (map[string]Sender, error) {
	out := map[string]Sender{}
	if c.APNsKeyFile != "" {
		data, err := os.ReadFile(c.APNsKeyFile)
		if err != nil {
			return nil, fmt.Errorf("relay: read APNS_KEY_FILE: %w", err)
		}
		key, err := ParseECPrivateKeyPEM(data)
		if err != nil {
			return nil, fmt.Errorf("relay: APNS_KEY_FILE: %w", err)
		}
		out[ProviderAPNs] = NewAPNs(APNsConfig{KeyID: c.APNsKeyID, TeamID: c.APNsTeamID, Topic: c.APNsTopic, Key: key}, clk)
	}
	if c.FCMServiceAccountFile != "" {
		data, err := os.ReadFile(c.FCMServiceAccountFile)
		if err != nil {
			return nil, fmt.Errorf("relay: read FCM_SERVICE_ACCOUNT_FILE: %w", err)
		}
		sa, key, err := ParseServiceAccount(data)
		if err != nil {
			return nil, fmt.Errorf("relay: FCM_SERVICE_ACCOUNT_FILE: %w", err)
		}
		out[ProviderFCM] = NewFCM(FCMConfig{Account: sa, Key: key}, clk)
	}
	return out, nil
}
```

- [ ] **Step 4: 写 `relay/cmd/ovp-relay/main.go`**

```go
// Command ovp-relay forwards OmniViewPlus alert notifications to APNs and
// FCM. Configuration comes from the environment; see deploy/RELAY.md.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
	"github.com/tsix2019/omniviewplus/relay"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "version" || os.Args[1] == "--version") {
		fmt.Println(meta.VersionText("ovp-relay"))
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Getenv, os.Stderr, nil); err != nil {
		fmt.Fprintln(os.Stderr, "ovp-relay:", err)
		os.Exit(1)
	}
}

// run serves until ctx is cancelled. ready, when not nil, receives the
// address the relay listens on.
func run(ctx context.Context, getenv func(string) string, logOut io.Writer, ready func(addr string)) error {
	log := slog.New(slog.NewJSONHandler(logOut, nil))
	cfg, err := relay.LoadConfig(getenv)
	if err != nil {
		return err
	}
	clk := clock.Real()
	senders, err := cfg.Senders(clk)
	if err != nil {
		return err
	}
	for _, p := range []string{relay.ProviderAPNs, relay.ProviderFCM} {
		if senders[p] == nil {
			log.Warn("provider not configured; its messages fail with provider_error", "provider", p)
		}
	}
	srv := relay.NewServer(relay.Options{Senders: senders, Clock: clk, Log: log, TrustedProxies: cfg.TrustedProxies})
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	hs := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	log.Info("listening", "addr", ln.Addr().String(), "version", meta.Version)
	if ready != nil {
		ready(ln.Addr().String())
	}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := hs.Shutdown(shutdown); err != nil {
		return err
	}
	if err := <-errc; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
```

- [ ] **Step 5: 写 `deploy/Dockerfile.relay`**

```dockerfile
# Push relay for the OmniViewPlus phone app. Build from the repository root:
#   docker build -f deploy/Dockerfile.relay --build-arg VERSION=0.5.0 -t ovp-relay .
# Configuration: see deploy/RELAY.md.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY internal/clock ./internal/clock
COPY proto/meta ./proto/meta
COPY relay ./relay
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X github.com/tsix2019/omniviewplus/proto/meta.Version=${VERSION}" \
    -o /out/ovp-relay ./relay/cmd/ovp-relay

FROM alpine:3
RUN apk add --no-cache ca-certificates
COPY --from=build /out/ovp-relay /usr/local/bin/ovp-relay
USER 10001:10001
ENV RELAY_LISTEN=:8080
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --retries=3 \
  CMD wget -qO- http://127.0.0.1:8080/healthz >/dev/null || exit 1
ENTRYPOINT ["/usr/local/bin/ovp-relay"]
```

- [ ] **Step 6: 写 `deploy/RELAY.md`**

````markdown
# OmniViewPlus 推送中继 / Push relay

[中文](#中文) · [English](#english)

## 中文

### 它是什么

iOS 的推送只能由持有 App 推送密钥的服务发往 APNs，自托管的 OmniViewPlus 服务端不能各自持有这把密钥，所以由项目维护者运行一个推送中继 `ovp-relay`。服务端的 `app` 通知渠道把告警整理成最小的推送消息发给中继，中继再转发给 APNs（iOS）和 FCM（安卓）。

中继不保存任何东西：不落盘，不写数据库。日志每条消息一行，只有时间、提供方（`apns`/`fcm`）、结果、推送令牌 SHA-256 的前 8 位十六进制和提供方的错误码，**不记录标题、正文和附加数据**。

### 接口

- `POST /v1/push`：`{"messages":[{"provider","token","env","title","body","severity","data","collapse_key"}]}`，每次最多 100 条，请求体不超过 256KiB；返回 `{"results":[{"ok":true} | {"ok":false,"error":"invalid_token"|"rate_limited"|"provider_error"}]}`，与 `messages` 一一对应。
- `GET /healthz`：`{"status":"ok","version":"…","providers":{"apns":true,"fcm":false}}`。
- 限流：每个推送令牌每分钟 30 条，每个来源地址每分钟 600 条（内存令牌桶，重启清零）。
- 中继本身不做身份校验，靠限流防滥用；它只能把通知发给已经安装 OmniViewPlus App 并授权通知的设备。

### 配置（环境变量）

| 变量 | 说明 |
|---|---|
| `RELAY_LISTEN` | 监听地址，默认 `:8080` |
| `APNS_KEY_FILE` | APNs 鉴权密钥 `.p8` 文件路径 |
| `APNS_KEY_ID` | 该密钥的 Key ID（10 个字符） |
| `APNS_TEAM_ID` | Apple 开发者团队 ID（10 个字符） |
| `APNS_TOPIC` | App 的包名，默认 `com.tsix2019.omniviewplus` |
| `FCM_SERVICE_ACCOUNT_FILE` | Firebase 项目服务账号的 JSON 密钥文件路径 |
| `RELAY_TRUSTED_PROXIES` | 可选。逗号分隔的反向代理地址或网段；只有来自这些地址的请求，才按 `X-Forwarded-For` 计算来源地址 |

APNs 的三个变量要么都设、要么都不设。缺少某一提供方的配置时，该提供方的消息返回 `provider_error`，另一提供方照常工作。

### 取得凭据

- **APNs**（需要付费的 Apple 开发者账号）：在 Apple Developer 网站的 Certificates, Identifiers & Profiles → Keys 中新建一个启用了 Apple Push Notifications service 的密钥，下载 `.p8` 文件（只能下载一次）并记下 Key ID；Team ID 在账号的 Membership 页面。参考 <https://developer.apple.com/documentation/usernotifications/establishing-a-token-based-connection-to-apns>。
- **FCM**（免费）：在 Firebase 控制台为安卓包名 `com.tsix2019.omniviewplus` 建项目，在「项目设置 → 服务账号」生成新的私钥（JSON 文件）。参考 <https://firebase.google.com/docs/cloud-messaging/send/v1-api>。

### 运行

```sh
docker build -f deploy/Dockerfile.relay --build-arg VERSION=0.5.0 -t ovp-relay .
docker run -d --name ovp-relay --restart unless-stopped -p 127.0.0.1:8080:8080 \
  -v /etc/ovp-relay:/secrets:ro \
  -e APNS_KEY_FILE=/secrets/AuthKey.p8 -e APNS_KEY_ID=ABCDE12345 -e APNS_TEAM_ID=FGHIJ67890 \
  -e FCM_SERVICE_ACCOUNT_FILE=/secrets/service-account.json \
  -e RELAY_TRUSTED_PROXIES=172.17.0.1 \
  ovp-relay
```

也可以 `go build ./relay/cmd/ovp-relay` 直接运行二进制。中继本身只说 HTTP，**对外必须由反向代理提供 HTTPS**（例如 Caddy、nginx），并把代理地址填进 `RELAY_TRUSTED_PROXIES`。密钥文件只给运行中继的用户读权限。

### 让服务端用上它

- 维护者发布：在 GitHub 仓库的 Settings → Secrets and variables → Actions → Variables 新建变量 `OVP_PUSH_RELAY_URL`（例如 `https://relay.example.com`），发布工作流会把它写进 `ovp-hub` 的内置默认中继地址。本地构建可用 `OVP_PUSH_RELAY_URL=https://relay.example.com sh scripts/build.sh`。
- 用户自行指定：在网页面板「通知渠道」新建 `app` 渠道时，在「推送中继地址」里填中继的地址。
- 内置地址为空、渠道里也没填时，`app` 渠道无法保存（提示「尚未配置推送中继」），请改用 ntfy、Bark 等渠道。

### 没有 Apple 开发者账号时

- iOS 的 `direct` 包只能由用户自行签名侧载；免费签名不含推送权限，所以 **iOS 侧载版没有原生推送**，App 会提示改用 Bark 或 ntfy。中继此时只配置 FCM 即可。
- 安卓推送需要 Firebase 项目的 `google-services.json`（打包进 App）与服务账号（交给中继）。未提供时安卓包不含 FCM，推送入口隐藏。

### 自己部署一套

代码开源，任何人都可以部署自己的中继，但推送令牌与 App 的签名和 Firebase 项目绑定：你需要用自己的 Apple/Google 凭据、自己的包名（同时修改 `APNS_TOPIC`）和自己的 `google-services.json` 构建 App，再让服务端指向你的中继。

## English

### What it is

iOS pushes must be sent to APNs by whoever holds the app's push key, which self-hosted hubs cannot each have. The maintainers therefore run a push relay, `ovp-relay`. The hub's `app` notification channel sends minimal push messages to the relay, which forwards them to APNs (iOS) and FCM (Android).

The relay keeps nothing: no disk, no database. It logs one line per message with the time, provider (`apns`/`fcm`), result, the first 8 hex digits of the SHA-256 of the push token and the provider's error code. **Titles, bodies and data are never logged.**

### API

- `POST /v1/push`: `{"messages":[{"provider","token","env","title","body","severity","data","collapse_key"}]}`, at most 100 messages and 256 KiB per request. Answers `{"results":[{"ok":true} | {"ok":false,"error":"invalid_token"|"rate_limited"|"provider_error"}]}` in request order.
- `GET /healthz`: `{"status":"ok","version":"…","providers":{"apns":true,"fcm":false}}`.
- Rate limits: 30 messages per minute per push token and 600 per minute per client address (in-memory token buckets, reset on restart).
- The relay does not authenticate callers; the rate limits guard it, and it can only reach devices that installed the OmniViewPlus app and allowed notifications.

### Configuration (environment)

| Variable | Meaning |
|---|---|
| `RELAY_LISTEN` | Listen address, default `:8080` |
| `APNS_KEY_FILE` | Path of the APNs authentication key (`.p8`) |
| `APNS_KEY_ID` | Its Key ID (10 characters) |
| `APNS_TEAM_ID` | Apple developer Team ID (10 characters) |
| `APNS_TOPIC` | App bundle id, default `com.tsix2019.omniviewplus` |
| `FCM_SERVICE_ACCOUNT_FILE` | Path of the Firebase service account JSON key |
| `RELAY_TRUSTED_PROXIES` | Optional. Comma-separated reverse proxy addresses or CIDRs whose `X-Forwarded-For` is believed |

Set all three APNs variables or none. A provider without credentials answers `provider_error`; the other keeps working.

### Credentials

- **APNs** (paid Apple Developer account): in Certificates, Identifiers & Profiles → Keys, create a key with Apple Push Notifications service enabled, download the `.p8` (only once) and note its Key ID; the Team ID is on the Membership page. See <https://developer.apple.com/documentation/usernotifications/establishing-a-token-based-connection-to-apns>.
- **FCM** (free): create a Firebase project for the Android package `com.tsix2019.omniviewplus` and generate a new private key under Project settings → Service accounts. See <https://firebase.google.com/docs/cloud-messaging/send/v1-api>.

### Running

```sh
docker build -f deploy/Dockerfile.relay --build-arg VERSION=0.5.0 -t ovp-relay .
docker run -d --name ovp-relay --restart unless-stopped -p 127.0.0.1:8080:8080 \
  -v /etc/ovp-relay:/secrets:ro \
  -e APNS_KEY_FILE=/secrets/AuthKey.p8 -e APNS_KEY_ID=ABCDE12345 -e APNS_TEAM_ID=FGHIJ67890 \
  -e FCM_SERVICE_ACCOUNT_FILE=/secrets/service-account.json \
  -e RELAY_TRUSTED_PROXIES=172.17.0.1 \
  ovp-relay
```

Or `go build ./relay/cmd/ovp-relay` and run the binary. The relay speaks plain HTTP: **put it behind a reverse proxy that terminates HTTPS** (Caddy, nginx, …) and list the proxy in `RELAY_TRUSTED_PROXIES`. Make the key files readable by the relay's user only.

### Pointing hubs at it

- Releases: create the repository variable `OVP_PUSH_RELAY_URL` (Settings → Secrets and variables → Actions → Variables), e.g. `https://relay.example.com`; the release workflow builds it into `ovp-hub` as the default relay. Local builds: `OVP_PUSH_RELAY_URL=https://relay.example.com sh scripts/build.sh`.
- Per channel: fill in "Push relay address" when creating an `app` channel in the web panel.
- With neither, the `app` channel cannot be saved ("push relay is not configured"); use ntfy, Bark or another channel instead.

### Without an Apple developer account

- The iOS `direct` build can only be self-signed and sideloaded; free signing has no push entitlement, so **the sideloaded iOS app gets no native push** and suggests Bark or ntfy. Configure FCM only.
- Android push needs a Firebase project: `google-services.json` in the app and the service account in the relay. Without them the Android build has no FCM and hides push settings.

### Running your own

The code is open source and anyone can run a relay, but push tokens are bound to the app's signing identity and Firebase project: build the app with your own Apple/Google credentials, your own bundle id (and `APNS_TOPIC`) and your own `google-services.json`, then point your hub at your relay.
````

- [ ] **Step 7: 运行，确认通过**

Run: `go test ./relay/... ./deploy/ -v`
Expected: `TestLoadConfigDefaults`、`TestLoadConfigBuildsBothSenders`、`TestLoadConfigRejectsHalfConfiguredAPNs`、`TestSendersReportUnreadableCredentials`、`TestRunServesAndStops`、`TestRunRejectsHalfConfiguredAPNs`、`TestRelayDockerfile`、`TestRelayDoc` 与之前的测试全部 `PASS`。

Run: `go list -deps ./relay/... | grep omniviewplus`
Expected: 只有 `github.com/tsix2019/omniviewplus/internal/clock`、`…/proto/meta`、`…/relay`、`…/relay/cmd/ovp-relay` 四行（中继不依赖任何 `hub/*`、`agent/*` 包）。

在装有 Docker 的机器上：

```bash
docker build -f deploy/Dockerfile.relay -t ovp-relay:dev .
docker run --rm -d -p 127.0.0.1:18080:8080 --name ovp-relay-test ovp-relay:dev
curl -s http://127.0.0.1:18080/healthz
docker logs ovp-relay-test 2>&1 | head -3
docker stop ovp-relay-test
```

Expected: `curl` 输出 `{"providers":{"apns":false,"fcm":false},"status":"ok","version":"dev"}`；日志前几行是两条 `provider not configured` 警告和一条 `listening`。`docker build` 若报缺少模块的 `go.sum` 条目，在 `COPY relay ./relay` 之前加一行 `RUN go mod download` 再构建，并在提交说明里注明。

- [ ] **Step 8: 提交**

```bash
git add relay/config.go relay/config_test.go relay/cmd/ovp-relay deploy/Dockerfile.relay deploy/RELAY.md deploy/deploy_test.go
git commit -m "feat(relay): ovp-relay command, container image and deployment guide"
```

---

### Task 15: 网页——配对的纯逻辑、确认二维码组件与语言包

**Files:**
- Verify（通常不修改）: `web/package.json`（确认已有 `uqr`，第 1 期网页计划加入；只有缺失时才添加）、`web/src/components/QrCode.vue`（第 1 期网页计划 Task 23，复用）
- Create: `web/src/models/mobilePairing.ts`
- Test: `web/src/models/mobilePairing.test.ts`
- Modify: `web/src/i18n/en.json`、`web/src/i18n/zh-CN.json`（新增顶层键 `mobileDevices`、`appChannel`）

**Interfaces:**
- Consumes: 第 1 期网页计划 Task 23 的 `@/components/QrCode.vue`（属性 `text: string`、`label: string`、`size?: number`，默认 200；渲染 `role="img"`、`aria-label=label`、宽高为 `size` 的内联 SVG，白色 `<rect fill="#fff">` 底加黑色 `<path fill="#000">`，不随深色主题变化）及其测试 `web/src/components/QrCode.test.ts`；该组件内部用 `uqr@0.1.3` 的 `encode`（<https://unpkg.com/uqr@0.1.3/dist/index.d.ts>、<https://github.com/unjs/uqr>），本计划不直接导入 `uqr`。第 1 期网页计划的 `@/test/mount` 的 `mountOptions()`、语言包键一致性测试 `web/src/i18n/i18n.test.ts`。任务 3 的 `MobileDevice`、`MobilePairStart`、`AppChannelConfig` 结构。
- Produces（任务 16 使用）:

```ts
// web/src/models/mobilePairing.ts
export const PAIR_TTL_MS = 300_000
export const PAIR_POLL_MS = 3000
export interface MobileDevice { id: number; name: string; platform: 'ios' | 'android'; app_version: string; last_seen: number; created_at: number; push_enabled: boolean; push_provider: '' | 'apns' | 'fcm'; push_min_severity: string; push_privacy: string; current: boolean }
export interface PairStart { code: string; expires_at: number; qr: string; hub_url: string }
export interface AppChannelConfig { user_ids: number[]; relay: string }
export function formatPairCode(code: string): string
export function secondsLeft(deadline: number, now: number): number
export function formatCountdown(seconds: number): string
export function newDeviceSince(before: readonly MobileDevice[], after: readonly MobileDevice[], since: number): MobileDevice | null
export function parseAppConfig(raw: unknown): AppChannelConfig
export function parseUserIds(text: string): number[] | null
export function formatUserIds(ids: readonly number[]): string
```

二维码组件不在本计划新建：任务 16 的配对对话框直接用第 1 期的 `@/components/QrCode.vue`（`<QrCode :text="pairing.qr" :label="…" :size="220" />`）。

**为什么不再加 `uqr`**：第 1 期规格第 2 节的依赖白名单已包含 `uqr`（TOTP 绑定与手机配对共用），第 1 期网页计划 Task 1 把它固定为 `0.1.3` 并在 Task 23 用它实现了可复用的 `QrCode.vue`。本计划只确认依赖与组件存在，避免出现第二套二维码实现。

- [ ] **Step 1: 确认 `uqr` 已是依赖（第 1 期网页计划加入），只有缺失时才添加**

Run: `grep -n '"uqr"' web/package.json && grep -n "defineProps<{ text: string; label: string; size?: number }>" web/src/components/QrCode.vue`
Expected: 两行输出，第一行为 `"uqr": "0.1.3",`。

只有第一条 `grep` 没有输出（`uqr` 缺失）时才运行：`pnpm --dir web add uqr@0.1.3 --save-exact`，然后 `pnpm --dir web why uqr` 应显示它没有子依赖；并在 Step 8 的 `git add` 里加上 `web/package.json web/pnpm-lock.yaml`。第二条 `grep` 没有输出（`QrCode.vue` 缺失或属性不同）时**停下来**，先按第 1 期网页计划 Task 23 补齐 `web/src/models/qr.ts`、`web/src/components/QrCode.vue` 及其测试，不要在本计划里另写。

Run: `pnpm --dir web exec vitest run src/components/QrCode.test.ts`
Expected: 通过（第 1 期的组件测试）。

- [ ] **Step 2: 写失败的测试**

创建 `web/src/models/mobilePairing.test.ts`：

```ts
import { describe, expect, it } from 'vitest'
import {
  formatCountdown,
  formatPairCode,
  formatUserIds,
  newDeviceSince,
  parseAppConfig,
  parseUserIds,
  secondsLeft,
  type MobileDevice,
} from './mobilePairing'

const phone = (id: number, createdAt: number): MobileDevice => ({
  id, name: `p${id}`, platform: 'android', app_version: '', last_seen: 0, created_at: createdAt,
  push_enabled: false, push_provider: '', push_min_severity: 'warning', push_privacy: 'full', current: false,
})

describe('pairing code and countdown', () => {
  it('groups the code in fours', () => {
    expect(formatPairCode('12345678')).toBe('1234 5678')
    expect(formatPairCode('123')).toBe('123')
  })
  it('counts down in whole seconds and never below zero', () => {
    expect(secondsLeft(10_000, 0)).toBe(10)
    expect(secondsLeft(10_000, 9_001)).toBe(1)
    expect(secondsLeft(10_000, 10_000)).toBe(0)
    expect(secondsLeft(10_000, 12_000)).toBe(0)
  })
  it('formats m:ss', () => {
    expect(formatCountdown(300)).toBe('5:00')
    expect(formatCountdown(65)).toBe('1:05')
    expect(formatCountdown(0)).toBe('0:00')
  })
})

describe('newDeviceSince', () => {
  it('finds the phone that appeared during pairing', () => {
    const before = [phone(1, 100)]
    expect(newDeviceSince(before, [phone(1, 100)], 500)).toBeNull()
    expect(newDeviceSince(before, [phone(1, 100), phone(2, 600)], 500)?.id).toBe(2)
    expect(newDeviceSince(before, [phone(1, 100), phone(3, 400)], 500)).toBeNull() // older than the code
  })
})

describe('app channel config', () => {
  it('fills in defaults', () => {
    expect(parseAppConfig(undefined)).toEqual({ user_ids: [], relay: '' })
    expect(parseAppConfig({ user_ids: [3, 'x', 1], relay: 'https://r' })).toEqual({ user_ids: [3, 1], relay: 'https://r' })
  })
  it('parses comma-separated user ids', () => {
    expect(parseUserIds('')).toEqual([])
    expect(parseUserIds(' 3, 1 ,3 ')).toEqual([1, 3])
    expect(parseUserIds('1, x')).toBeNull()
    expect(parseUserIds('0')).toBeNull()
    expect(formatUserIds([1, 3])).toBe('1, 3')
  })
})
```

（二维码的编码与渲染由第 1 期的 `web/src/models/qr.test.ts`、`web/src/components/QrCode.test.ts` 覆盖；配对链接能画成二维码由任务 16 的 `MobileDevicesCard.test.ts` 检查。）

- [ ] **Step 3: 运行，确认失败**

Run: `pnpm --dir web exec vitest run src/models/mobilePairing.test.ts`
Expected: FAIL，`Failed to resolve import "./mobilePairing"`。

- [ ] **Step 4: 写 `web/src/models/mobilePairing.ts`**

```ts
/** A pairing code lives five minutes on the hub. */
export const PAIR_TTL_MS = 300_000
/** How often the panel looks for the new phone while the QR code is shown. */
export const PAIR_POLL_MS = 3000

export interface MobileDevice {
  id: number
  name: string
  platform: 'ios' | 'android'
  app_version: string
  last_seen: number
  created_at: number
  push_enabled: boolean
  push_provider: '' | 'apns' | 'fcm'
  push_min_severity: string
  push_privacy: string
  current: boolean
}

export interface PairStart {
  code: string
  expires_at: number
  qr: string
  hub_url: string
}

export interface AppChannelConfig {
  user_ids: number[]
  relay: string
}

export function formatPairCode(code: string): string {
  return code.length === 8 ? `${code.slice(0, 4)} ${code.slice(4)}` : code
}

export function secondsLeft(deadline: number, now: number): number {
  return Math.max(0, Math.ceil((deadline - now) / 1000))
}

export function formatCountdown(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
}

/**
 * The phone that was not in `before` and was created at or after `since`
 * (hub time: expires_at minus PAIR_TTL_MS), or null.
 */
export function newDeviceSince(
  before: readonly MobileDevice[],
  after: readonly MobileDevice[],
  since: number,
): MobileDevice | null {
  const known = new Set(before.map((d) => d.id))
  return after.find((d) => !known.has(d.id) && d.created_at >= since) ?? null
}

export function parseAppConfig(raw: unknown): AppChannelConfig {
  const o = typeof raw === 'object' && raw !== null ? (raw as Record<string, unknown>) : {}
  const ids = Array.isArray(o.user_ids) ? o.user_ids.filter((v): v is number => Number.isInteger(v) && (v as number) > 0) : []
  return { user_ids: ids, relay: typeof o.relay === 'string' ? o.relay : '' }
}

/** "3, 1" -> [1, 3]; null when any part is not a positive integer. */
export function parseUserIds(text: string): number[] | null {
  const parts = text.split(',').map((p) => p.trim()).filter((p) => p !== '')
  const ids = new Set<number>()
  for (const p of parts) {
    if (!/^[0-9]+$/.test(p) || Number(p) <= 0) return null
    ids.add(Number(p))
  }
  return [...ids].sort((a, b) => a - b)
}

export function formatUserIds(ids: readonly number[]): string {
  return ids.join(', ')
}
```

- [ ] **Step 5: 确认 `mobilePairing.ts` 不再自带二维码实现**

配对二维码一律交给第 1 期的 `@/components/QrCode.vue`（任务 16 导入）；本计划不新建 `web/src/components/mobile/QrCode.vue`，`mobilePairing.ts` 也不导入 `uqr`。

Run: `grep -n "uqr\|qrMatrix\|qrPath" web/src/models/mobilePairing.ts; ls web/src/components/mobile/QrCode.vue 2>/dev/null || echo "no second QR component"`
Expected: 只有一行 `no second QR component`。

- [ ] **Step 6: 语言包**

在 `web/src/i18n/en.json` 的顶层对象里加入：

```json
  "mobileDevices": {
    "title": "Phones",
    "intro": "Phones paired with this hub through the OmniViewPlus app. Revoking a phone signs it out at once and its widgets stop updating.",
    "add": "Add phone",
    "empty": "No phones yet.",
    "columns": { "name": "Name", "platform": "Platform", "appVersion": "App version", "lastSeen": "Last seen", "push": "Push", "actions": "Actions" },
    "platform": { "ios": "iOS", "android": "Android" },
    "never": "Never",
    "pushOn": "On",
    "pushOff": "Off",
    "revoke": "Revoke",
    "revokeTitle": "Revoke phone",
    "revokeNamed": "Revoke {name}",
    "confirmRevoke": "Revoke \"{name}\"? The app on that phone is signed out at once.",
    "revoked": "Phone revoked.",
    "loadFailed": "Could not load your phones: {message}",
    "revokeFailed": "Could not revoke the phone: {message}",
    "pair": {
      "title": "Add a phone",
      "scan": "In the OmniViewPlus app, choose Add hub and scan this code.",
      "orCode": "Or enter the hub address and the pairing code in the app:",
      "qrLabel": "Pairing QR code",
      "address": "Hub address",
      "code": "Pairing code",
      "expiresIn": "Expires in {time}.",
      "waiting": "Waiting for the phone…",
      "expired": "This code has expired.",
      "renew": "New code",
      "close": "Close",
      "paired": "{name} is paired.",
      "startFailed": "Could not start pairing: {message}"
    }
  },
  "appChannel": {
    "typeName": "Phone app",
    "recipients": "Send to",
    "allUsers": "The phones of every user",
    "someUsers": "The phones of these users",
    "userIds": "User IDs, separated by commas",
    "userIdsInvalid": "Enter user IDs as numbers separated by commas.",
    "relay": "Push relay address",
    "relayPlaceholder": "https://relay.example.com",
    "relayHint": "Leave empty to use the relay built into this hub. When the hub has none, saving fails with \"push relay is not configured\": run a relay (see deploy/RELAY.md) or use ntfy or Bark instead.",
    "phoneSettings": "Each phone picks its own minimum severity and whether pushes show alert details, in the notification settings of the app."
  }
```

在 `web/src/i18n/zh-CN.json` 的顶层对象里加入（键与上面完全一致）：

```json
  "mobileDevices": {
    "title": "手机设备",
    "intro": "通过 OmniViewPlus App 与本服务端配对的手机。吊销后该手机立即退出登录，桌面小组件也不再更新。",
    "add": "添加手机",
    "empty": "还没有配对的手机。",
    "columns": { "name": "名称", "platform": "平台", "appVersion": "App 版本", "lastSeen": "最近在线", "push": "推送", "actions": "操作" },
    "platform": { "ios": "iOS", "android": "安卓" },
    "never": "从未",
    "pushOn": "已开启",
    "pushOff": "未开启",
    "revoke": "吊销",
    "revokeTitle": "吊销手机",
    "revokeNamed": "吊销 {name}",
    "confirmRevoke": "吊销「{name}」？该手机上的 App 会立即退出登录。",
    "revoked": "已吊销。",
    "loadFailed": "无法加载手机列表：{message}",
    "revokeFailed": "吊销失败：{message}",
    "pair": {
      "title": "添加手机",
      "scan": "在 OmniViewPlus App 里选择「添加服务端」并扫描此二维码。",
      "orCode": "也可以在 App 里输入服务端地址和配对码：",
      "qrLabel": "配对二维码",
      "address": "服务端地址",
      "code": "配对码",
      "expiresIn": "{time} 后过期。",
      "waiting": "正在等待手机…",
      "expired": "配对码已过期。",
      "renew": "重新生成",
      "close": "关闭",
      "paired": "「{name}」已配对。",
      "startFailed": "无法开始配对：{message}"
    }
  },
  "appChannel": {
    "typeName": "手机 App",
    "recipients": "发送给",
    "allUsers": "所有用户的手机",
    "someUsers": "以下用户的手机",
    "userIds": "用户 ID，用英文逗号分隔",
    "userIdsInvalid": "请填写用逗号分隔的数字用户 ID。",
    "relay": "推送中继地址",
    "relayPlaceholder": "https://relay.example.com",
    "relayHint": "留空则使用本服务端内置的中继。服务端没有内置中继时，保存会提示「尚未配置推送中继」（push relay is not configured）：请部署中继（见 deploy/RELAY.md），或改用 ntfy、Bark 等渠道。",
    "phoneSettings": "每台手机在 App 的通知设置里自行选择最低级别，以及推送是否显示告警详情。"
  }
```

（JSON 里相邻顶层键之间的逗号按插入位置补齐。vue-i18n 消息里不要出现 `|` 与 `@`，上面的文案都没有。）

- [ ] **Step 7: 运行，确认通过**

Run: `pnpm --dir web exec vitest run src/models/mobilePairing.test.ts src/components/QrCode.test.ts src/i18n`
Expected: 全部通过（含语言包键一致性测试与第 1 期的二维码组件测试）。

Run: `pnpm --dir web run typecheck`
Expected: 无错误。

- [ ] **Step 8: 提交**

```bash
git add web/src/models/mobilePairing.ts web/src/models/mobilePairing.test.ts web/src/i18n/en.json web/src/i18n/zh-CN.json
git commit -m "feat(web): pairing helpers and phone strings"
```

（锁文件若在仓库根目录而非 `web/` 下，按实际位置 `git add`。）

---

### Task 16: 网页——「手机设备」区块与 `app` 渠道表单

**Files:**
- Create: `web/src/components/mobile/MobileDevicesCard.vue`、`web/src/components/mobile/AppChannelFields.vue`
- Test: `web/src/components/mobile/MobileDevicesCard.test.ts`、`web/src/components/mobile/AppChannelFields.test.ts`
- Modify: `web/src/views/AccountView.vue`、`web/src/views/AccountView.test.ts`（p1-06 Task 23 建立，p2-06 Task 22 改过）
- Modify: `web/src/components/settings/ChannelDialog.vue`（p1-06 Task 21 建立，p2-06 Task 15 Step 8.2 整文件替换过）
- Modify: `web/src/i18n/en.json`、`web/src/i18n/zh-CN.json`（`channels.type.app`）
- Regenerate: `web/src/api/schema.d.ts`（任务 3 给 `Channel.type` 加了 `app`）

**Interfaces:**
- Consumes:
  - 任务 15：`PAIR_TTL_MS`、`PAIR_POLL_MS`、`MobileDevice`、`PairStart`、`AppChannelConfig`、`formatPairCode`、`secondsLeft`、`formatCountdown`、`newDeviceSince`、`parseAppConfig`、`parseUserIds`、`formatUserIds`；语言包键 `mobileDevices.*`、`appChannel.*`。
  - 第 1 期网页计划 Task 23：`@/components/QrCode.vue`（属性 `text: string`、`label: string`、`size?: number`，默认 200；`role="img"` + `aria-label` 的内联 SVG，黑码白底）。
  - 第 1 期网页计划（直接使用，无适配层）：`@/api/client` 的 `apiFetch<T>(method, path, body?)`（非 2xx 抛 `ApiError`，204 得到 `undefined`）与 `ApiError(status, code, message)`；`@/components/toast` 的 `pushToast({ kind, message })`；`@/composables/useConfirm` 的 `confirmAction({ title, message, confirmLabel?, danger? }): Promise<boolean>`；默认导入 `@/components/GlassCard.vue`（属性 `title?`，插槽 `actions`）、`@/components/Dialog.vue`（本地名 `AppDialog`；属性 `open`、`title`，事件 `update:open`，插槽 `default`、`footer`）；`@/test/mount` 的 `mountOptions()`；`pnpm --dir web run gen:api`；全局 CSS 类 `btn`、`btn--primary`、`btn--danger`、`btn--sm`、`muted`、`sr-only`、`stack`；第 2 期公共类 `p2-table`、`p2-field`、`p2-hint`、`input`。
  - 第 2 期网页计划 Task 15 的 `ChannelDialog.vue`：`state.type: ChannelType`、`newConfig`、`changeType(type)`、`buildConfig()`、`ALL_TYPES`、模板里的 `<NewChannelFields v-if="isNewChannelType(state.type)" …/>` 与随后的 `<template v-else>`；渠道类型的显示名一律取 `channels.type.<type>`（渠道列表、规则对话框、类型下拉框共用）。
  - 路由：`GET /api/v1/me/mobile-devices`、`POST /api/v1/mobile/pair/start`（需要 Cookie 会话，面板本来就是）、`DELETE /api/v1/me/mobile-devices/{id}`、`GET /api/v1/users`（仅管理员；其他角色 403）。
- Produces: 组件 `MobileDevicesCard`（无属性）；组件 `AppChannelFields`（`v-model` 为渠道的 `config` 对象，发出 `AppChannelConfig`）；`ChannelDialog` 可新建/编辑 `app` 渠道；语言包键 `channels.type.app`。

**行为要点**

- 「手机设备」区块：挂载时加载自己的手机；表格列为名称、平台、App 版本、最近在线（0 显示「从未」）、推送（已开启/未开启）、吊销按钮（浏览器确认后调用删除，成功后从表中去掉并提示）。
- 「添加手机」：调用 `pair/start`（请求体 `{}`，保证带 `Content-Type: application/json`），弹出对话框显示二维码、服务端地址、`1234 5678` 形式的配对码和倒计时（本地从 5:00 开始，避免浏览器与服务端的时钟差）。每 3 秒重新拉一次手机列表，发现「配对前不存在、且 `created_at` 不早于 `expires_at − 5 分钟`（服务端时间）」的新手机就关闭对话框、刷新列表并提示「「名称」已配对。」。倒计时到 0 显示「配对码已过期」与「重新生成」，并停止轮询。关闭对话框或离开页面时停止所有计时器。
- `app` 渠道字段：「发送给」单选（所有用户的手机／以下用户的手机）；选后者时，能列出用户（管理员）就显示勾选框，否则（`GET /api/v1/users` 被拒）显示逗号分隔的用户 ID 输入框，格式错误时提示且不更新；「推送中继地址」输入框（去首尾空白）与说明（留空用内置中继、没有内置中继时保存会提示「尚未配置推送中继」、可改用 ntfy/Bark）；一行说明「每台手机在 App 里自选最低级别与隐私模式」。

- [ ] **Step 1: 写失败的测试**

创建 `web/src/components/mobile/MobileDevicesCard.test.ts`：

```ts
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))
vi.mock('@/components/toast', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/components/toast')>()), pushToast: vi.fn() }))
vi.mock('@/composables/useConfirm', () => ({ confirmAction: vi.fn(async () => true) }))

import { ApiError, apiFetch } from '@/api/client'
import { pushToast } from '@/components/toast'
import { confirmAction } from '@/composables/useConfirm'
import { mountOptions } from '@/test/mount'
import type { MobileDevice } from '@/models/mobilePairing'
import MobileDevicesCard from './MobileDevicesCard.vue'

const T0 = 1_790_000_000_000

function phone(id: number, name: string, extra: Partial<MobileDevice> = {}): MobileDevice {
  return {
    id, name, platform: 'android', app_version: '0.5.0', last_seen: 0, created_at: T0 - 86_400_000,
    push_enabled: false, push_provider: '', push_min_severity: 'warning', push_privacy: 'full', current: false, ...extra,
  }
}

const start = { code: '12345678', expires_at: T0 + 300_000, qr: 'ovp://pair?u=http%3A%2F%2Fhub.test&c=12345678', hub_url: 'http://hub.test' }

function serve(list: { items: MobileDevice[] }) {
  vi.mocked(apiFetch).mockImplementation(async (method: string, path: string) => {
    if (method === 'GET' && path === '/api/v1/me/mobile-devices') return { items: list.items, next_cursor: null }
    if (method === 'POST' && path === '/api/v1/mobile/pair/start') return start
    if (method === 'DELETE') return undefined
    throw new Error(`unexpected ${method} ${path}`)
  })
}

function buttonByText(w: ReturnType<typeof mount>, text: string) {
  const b = w.findAll('button').find((x) => x.text() === text)
  if (!b) throw new Error(`no button "${text}"`)
  return b
}

beforeEach(() => {
  // Real setTimeout keeps flushPromises working; intervals and Date are faked.
  vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval', 'Date'] })
  vi.setSystemTime(new Date(T0))
})

afterEach(() => {
  vi.useRealTimers()
  vi.mocked(apiFetch).mockReset()
  vi.mocked(pushToast).mockReset()
  vi.mocked(confirmAction).mockReset()
  vi.mocked(confirmAction).mockImplementation(async () => true)
})

describe('MobileDevicesCard', () => {
  it('lists the phones', async () => {
    serve({ items: [phone(1, 'Pixel 9', { push_enabled: true }), phone(2, 'iPhone 17', { platform: 'ios', last_seen: T0 })] })
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    const text = w.text()
    for (const s of ['Phones', 'Pixel 9', 'iPhone 17', 'Android', 'iOS', 'On', 'Off', 'Never']) expect(text).toContain(s)
  })

  it('says when there are no phones', async () => {
    serve({ items: [] })
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    expect(w.text()).toContain('No phones yet.')
  })

  it('shows the QR code and closes when the phone appears', async () => {
    const list = { items: [] as MobileDevice[] }
    serve(list)
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('POST', '/api/v1/mobile/pair/start', {})
    expect(w.find('[role="dialog"]').exists()).toBe(true)
    expect(w.find('svg[role="img"]').attributes('aria-label')).toBe('Pairing QR code')
    expect(w.text()).toContain('1234 5678')
    expect(w.text()).toContain('http://hub.test')
    expect(w.text()).toContain('Expires in 5:00.')

    vi.advanceTimersByTime(1000)
    await flushPromises()
    expect(w.text()).toContain('Expires in 4:59.')

    list.items = [phone(3, 'Pixel 9', { created_at: T0 + 2000 })]
    vi.advanceTimersByTime(3000)
    await flushPromises()
    expect(w.find('[role="dialog"]').exists()).toBe(false)
    expect(pushToast).toHaveBeenCalledWith({ kind: 'success', message: 'Pixel 9 is paired.' })
    expect(w.text()).toContain('Pixel 9')
  })

  it('offers a new code when the old one expires', async () => {
    serve({ items: [] })
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    vi.advanceTimersByTime(300_000)
    await flushPromises()
    expect(w.text()).toContain('This code has expired.')
    const gets = vi.mocked(apiFetch).mock.calls.filter((c) => c[0] === 'GET').length
    vi.advanceTimersByTime(9000)
    await flushPromises()
    expect(vi.mocked(apiFetch).mock.calls.filter((c) => c[0] === 'GET').length).toBe(gets) // polling stopped
    await buttonByText(w, 'New code').trigger('click')
    await flushPromises()
    expect(vi.mocked(apiFetch).mock.calls.filter((c) => c[0] === 'POST').length).toBe(2)
    expect(w.text()).toContain('Expires in 5:00.')
  })

  it('revokes a phone after confirmation', async () => {
    serve({ items: [phone(1, 'Pixel 9'), phone(2, 'Old phone')] })
    vi.mocked(confirmAction).mockResolvedValueOnce(false)
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    const revokeOld = w.findAll('button').find((b) => b.attributes('aria-label') === 'Revoke Old phone')!
    await revokeOld.trigger('click')
    await flushPromises()
    expect(confirmAction).toHaveBeenCalledWith({
      title: 'Revoke phone',
      message: 'Revoke "Old phone"? The app on that phone is signed out at once.',
      confirmLabel: 'Revoke',
      danger: true,
    })
    expect(apiFetch).not.toHaveBeenCalledWith('DELETE', expect.anything())

    await revokeOld.trigger('click')
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('DELETE', '/api/v1/me/mobile-devices/2')
    expect(w.text()).not.toContain('Old phone')
    expect(pushToast).toHaveBeenCalledWith({ kind: 'success', message: 'Phone revoked.' })
  })

  it('reports a pairing that cannot start', async () => {
    serve({ items: [] })
    const w = mount(MobileDevicesCard, mountOptions())
    await flushPromises()
    vi.mocked(apiFetch).mockRejectedValueOnce(new ApiError(403, 'session_required', 'this action needs a signed-in session'))
    await buttonByText(w, 'Add phone').trigger('click')
    await flushPromises()
    expect(pushToast).toHaveBeenCalledWith({ kind: 'error', message: 'Could not start pairing: this action needs a signed-in session' })
    expect(w.find('[role="dialog"]').exists()).toBe(false)
  })
})
```

创建 `web/src/components/mobile/AppChannelFields.test.ts`：

```ts
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'

vi.mock('@/api/client', async (importOriginal) => ({ ...(await importOriginal<typeof import('@/api/client')>()), apiFetch: vi.fn() }))

import { ApiError, apiFetch } from '@/api/client'
import { mountOptions } from '@/test/mount'
import AppChannelFields from './AppChannelFields.vue'

afterEach(() => vi.mocked(apiFetch).mockReset())

function lastEmit(w: ReturnType<typeof mount>) {
  const events = w.emitted('update:modelValue') ?? []
  return events[events.length - 1]?.[0]
}

describe('AppChannelFields', () => {
  it('edits the relay address', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ items: [], next_cursor: null })
    const w = mount(AppChannelFields, { props: { modelValue: {} }, ...mountOptions() })
    await flushPromises()
    await w.get('input[type="url"]').setValue(' https://relay.example.com ')
    expect(lastEmit(w)).toEqual({ user_ids: [], relay: 'https://relay.example.com' })
    expect(w.text()).toContain('push relay is not configured')
    expect(w.text()).toContain('Each phone picks its own minimum severity')
  })

  it('lets an administrator pick users', async () => {
    vi.mocked(apiFetch).mockResolvedValue({ items: [{ id: 1, username: 'admin' }, { id: 2, username: 'eve' }], next_cursor: null })
    const w = mount(AppChannelFields, { props: { modelValue: { user_ids: [], relay: '' } }, ...mountOptions() })
    await flushPromises()
    expect(apiFetch).toHaveBeenCalledWith('GET', '/api/v1/users')
    await w.get('input[type="radio"][value="some"]').setValue(true)
    await w.get('input[type="checkbox"][value="2"]').setValue(true)
    expect(lastEmit(w)).toEqual({ user_ids: [2], relay: '' })
    await w.get('input[type="radio"][value="all"]').setValue(true)
    expect(lastEmit(w)).toEqual({ user_ids: [], relay: '' })
  })

  it('falls back to typing user ids when users cannot be listed', async () => {
    vi.mocked(apiFetch).mockRejectedValue(new ApiError(403, 'forbidden', 'this action needs the admin role'))
    const w = mount(AppChannelFields, { props: { modelValue: { user_ids: [4], relay: '' } }, ...mountOptions() })
    await flushPromises()
    const input = w.get('input[type="text"]')
    expect((input.element as HTMLInputElement).value).toBe('4')
    await input.setValue('3, 4')
    expect(lastEmit(w)).toEqual({ user_ids: [3, 4], relay: '' })
    const before = (w.emitted('update:modelValue') ?? []).length
    await input.setValue('3, x')
    expect(w.text()).toContain('Enter user IDs as numbers separated by commas.')
    expect((w.emitted('update:modelValue') ?? []).length).toBe(before)
  })
})
```

- [ ] **Step 2: 运行，确认失败**

Run: `pnpm --dir web exec vitest run src/components/mobile`
Expected: FAIL，`Failed to resolve import "./MobileDevicesCard.vue"` 与 `"./AppChannelFields.vue"`。

- [ ] **Step 3: 写 `web/src/components/mobile/MobileDevicesCard.vue`**

```vue
<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  PAIR_POLL_MS,
  PAIR_TTL_MS,
  formatCountdown,
  formatPairCode,
  newDeviceSince,
  secondsLeft,
  type MobileDevice,
  type PairStart,
} from '@/models/mobilePairing'
import { apiFetch } from '@/api/client'
import AppDialog from '@/components/Dialog.vue'
import GlassCard from '@/components/GlassCard.vue'
import QrCode from '@/components/QrCode.vue'
import { pushToast } from '@/components/toast'
import { confirmAction } from '@/composables/useConfirm'

const { t } = useI18n()

const devices = ref<MobileDevice[]>([])
const loaded = ref(false)
const pairing = ref<PairStart | null>(null)
const dialogOpen = ref(false)
const deadline = ref(0)
const now = ref(Date.now())
const remaining = computed(() => secondsLeft(deadline.value, now.value))

let since = 0
let before: MobileDevice[] = []
let tick: ReturnType<typeof setInterval> | undefined
let poll: ReturnType<typeof setInterval> | undefined

function errorText(err: unknown): string {
  return err instanceof Error ? err.message : String(err)
}

async function fetchDevices(): Promise<MobileDevice[]> {
  const res = await apiFetch<{ items: MobileDevice[] }>('GET', '/api/v1/me/mobile-devices')
  return res.items
}

async function refresh(): Promise<void> {
  try {
    devices.value = await fetchDevices()
  } catch (err) {
    pushToast({ kind: 'error', message: t('mobileDevices.loadFailed', { message: errorText(err) }) })
  } finally {
    loaded.value = true
  }
}

function stopPolling(): void {
  if (poll !== undefined) clearInterval(poll)
  poll = undefined
}

function stopTimers(): void {
  stopPolling()
  if (tick !== undefined) clearInterval(tick)
  tick = undefined
}

async function checkPaired(): Promise<void> {
  try {
    const list = await fetchDevices()
    devices.value = list
    const added = newDeviceSince(before, list, since)
    if (added) {
      closeDialog()
      pushToast({ kind: 'success', message: t('mobileDevices.pair.paired', { name: added.name }) })
    }
  } catch {
    // Keep polling; the next round tries again.
  }
}

async function startPairing(): Promise<void> {
  stopTimers()
  let start: PairStart
  try {
    // A body keeps Content-Type: application/json on this cookie-authenticated POST (CSRF rule).
    start = await apiFetch<PairStart>('POST', '/api/v1/mobile/pair/start', {})
  } catch (err) {
    pushToast({ kind: 'error', message: t('mobileDevices.pair.startFailed', { message: errorText(err) }) })
    return
  }
  pairing.value = start
  since = start.expires_at - PAIR_TTL_MS // hub time, comparable with created_at
  before = devices.value.slice()
  now.value = Date.now()
  deadline.value = now.value + PAIR_TTL_MS // local time, immune to clock skew
  dialogOpen.value = true
  tick = setInterval(() => {
    now.value = Date.now()
    if (remaining.value === 0) stopPolling()
  }, 1000)
  poll = setInterval(() => void checkPaired(), PAIR_POLL_MS)
}

function closeDialog(): void {
  stopTimers()
  dialogOpen.value = false
  pairing.value = null
}

function onDialogOpen(open: boolean): void {
  if (!open) closeDialog()
}

async function revoke(d: MobileDevice): Promise<void> {
  const ok = await confirmAction({
    title: t('mobileDevices.revokeTitle'),
    message: t('mobileDevices.confirmRevoke', { name: d.name }),
    confirmLabel: t('mobileDevices.revoke'),
    danger: true,
  })
  if (!ok) return
  try {
    await apiFetch<void>('DELETE', `/api/v1/me/mobile-devices/${d.id}`)
    devices.value = devices.value.filter((x) => x.id !== d.id)
    pushToast({ kind: 'success', message: t('mobileDevices.revoked') })
  } catch (err) {
    pushToast({ kind: 'error', message: t('mobileDevices.revokeFailed', { message: errorText(err) }) })
  }
}

function lastSeen(ms: number): string {
  return ms > 0 ? new Date(ms).toLocaleString() : t('mobileDevices.never')
}

onMounted(refresh)
onBeforeUnmount(stopTimers)
</script>

<template>
  <GlassCard>
    <section aria-labelledby="mobile-devices-title">
      <div class="page__head">
        <h2 id="mobile-devices-title">{{ t('mobileDevices.title') }}</h2>
        <button type="button" class="btn btn--primary" @click="startPairing">{{ t('mobileDevices.add') }}</button>
      </div>
      <p class="muted">{{ t('mobileDevices.intro') }}</p>
      <p v-if="loaded && devices.length === 0" class="muted">{{ t('mobileDevices.empty') }}</p>
      <table v-else-if="devices.length > 0" class="p2-table">
        <thead>
          <tr>
            <th scope="col">{{ t('mobileDevices.columns.name') }}</th>
            <th scope="col">{{ t('mobileDevices.columns.platform') }}</th>
            <th scope="col">{{ t('mobileDevices.columns.appVersion') }}</th>
            <th scope="col">{{ t('mobileDevices.columns.lastSeen') }}</th>
            <th scope="col">{{ t('mobileDevices.columns.push') }}</th>
            <th scope="col"><span class="sr-only">{{ t('mobileDevices.columns.actions') }}</span></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="d in devices" :key="d.id">
            <td>{{ d.name }}</td>
            <td>{{ t(`mobileDevices.platform.${d.platform}`) }}</td>
            <td>{{ d.app_version || '—' }}</td>
            <td>{{ lastSeen(d.last_seen) }}</td>
            <td>{{ d.push_enabled ? t('mobileDevices.pushOn') : t('mobileDevices.pushOff') }}</td>
            <td>
              <button
                type="button"
                class="btn btn--sm btn--danger"
                :aria-label="t('mobileDevices.revokeNamed', { name: d.name })"
                @click="revoke(d)"
              >
                {{ t('mobileDevices.revoke') }}
              </button>
            </td>
          </tr>
        </tbody>
      </table>
    </section>

    <AppDialog :open="dialogOpen" :title="t('mobileDevices.pair.title')" @update:open="onDialogOpen">
      <div v-if="pairing" class="mobile-pair">
        <template v-if="remaining > 0">
          <p>{{ t('mobileDevices.pair.scan') }}</p>
          <QrCode class="mobile-pair__qr" :text="pairing.qr" :label="t('mobileDevices.pair.qrLabel')" :size="220" />
          <p>{{ t('mobileDevices.pair.orCode') }}</p>
          <dl class="mobile-pair__facts">
            <dt>{{ t('mobileDevices.pair.address') }}</dt>
            <dd><code>{{ pairing.hub_url }}</code></dd>
            <dt>{{ t('mobileDevices.pair.code') }}</dt>
            <dd><code class="mobile-pair__code">{{ formatPairCode(pairing.code) }}</code></dd>
          </dl>
          <p class="muted" aria-live="polite">
            {{ t('mobileDevices.pair.expiresIn', { time: formatCountdown(remaining) }) }}
            {{ t('mobileDevices.pair.waiting') }}
          </p>
        </template>
        <p v-else>{{ t('mobileDevices.pair.expired') }}</p>
      </div>
      <template #footer>
        <button v-if="pairing && remaining === 0" type="button" class="btn btn--primary" @click="startPairing">
          {{ t('mobileDevices.pair.renew') }}
        </button>
        <button type="button" class="btn" @click="closeDialog">{{ t('mobileDevices.pair.close') }}</button>
      </template>
    </AppDialog>
  </GlassCard>
</template>

<style scoped>
.mobile-pair__qr {
  display: block;
  margin: 12px auto;
  border-radius: 8px;
}
.mobile-pair__facts {
  display: grid;
  grid-template-columns: max-content 1fr;
  gap: 4px 12px;
}
.mobile-pair__code {
  font-size: 1.4em;
  letter-spacing: 0.15em;
}
</style>
```

- [ ] **Step 4: 写 `web/src/components/mobile/AppChannelFields.vue`**

```vue
<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiFetch } from '@/api/client'
import { formatUserIds, parseAppConfig, parseUserIds, type AppChannelConfig } from '@/models/mobilePairing'

const props = defineProps<{ modelValue: unknown }>()
const emit = defineEmits<{ 'update:modelValue': [value: AppChannelConfig] }>()
const { t } = useI18n()

const cfg = computed(() => parseAppConfig(props.modelValue))
const mode = ref<'all' | 'some'>(cfg.value.user_ids.length > 0 ? 'some' : 'all')
const users = ref<{ id: number; username: string }[] | null>(null) // null: the caller may not list users
const usersLoaded = ref(false)
const idsText = ref(formatUserIds(cfg.value.user_ids))
const idsInvalid = ref(false)

onMounted(async () => {
  try {
    const res = await apiFetch<{ items: { id: number; username: string }[] }>('GET', '/api/v1/users')
    users.value = res.items
  } catch {
    users.value = null
  } finally {
    usersLoaded.value = true
  }
})

function update(patch: Partial<AppChannelConfig>): void {
  emit('update:modelValue', { ...cfg.value, ...patch })
}

function setMode(m: 'all' | 'some'): void {
  mode.value = m
  if (m === 'all') update({ user_ids: [] })
}

function toggle(id: number, on: boolean): void {
  const ids = new Set(cfg.value.user_ids)
  if (on) ids.add(id)
  else ids.delete(id)
  update({ user_ids: [...ids].sort((a, b) => a - b) })
}

function onIdsInput(text: string): void {
  idsText.value = text
  const ids = parseUserIds(text)
  idsInvalid.value = ids === null
  if (ids !== null) update({ user_ids: ids })
}

function onRelayInput(text: string): void {
  update({ relay: text.trim() })
}
</script>

<template>
  <div class="app-channel">
    <fieldset class="p2-field">
      <legend>{{ t('appChannel.recipients') }}</legend>
      <label>
        <input type="radio" name="app-recipients" value="all" :checked="mode === 'all'" @change="setMode('all')" />
        {{ t('appChannel.allUsers') }}
      </label>
      <label>
        <input type="radio" name="app-recipients" value="some" :checked="mode === 'some'" @change="setMode('some')" />
        {{ t('appChannel.someUsers') }}
      </label>
      <template v-if="mode === 'some' && usersLoaded">
        <div v-if="users">
          <label v-for="u in users" :key="u.id">
            <input
              type="checkbox"
              :value="String(u.id)"
              :checked="cfg.user_ids.includes(u.id)"
              @change="toggle(u.id, ($event.target as HTMLInputElement).checked)"
            />
            {{ u.username }}
          </label>
        </div>
        <label v-else class="p2-field">
          {{ t('appChannel.userIds') }}
          <input
            type="text"
            class="input"
            inputmode="numeric"
            :value="idsText"
            :aria-invalid="idsInvalid"
            @input="onIdsInput(($event.target as HTMLInputElement).value)"
          />
          <span v-if="idsInvalid" class="p2-hint" role="alert">{{ t('appChannel.userIdsInvalid') }}</span>
        </label>
      </template>
    </fieldset>

    <label class="p2-field">
      {{ t('appChannel.relay') }}
      <input
        type="url"
        class="input"
        :placeholder="t('appChannel.relayPlaceholder')"
        :value="cfg.relay"
        @input="onRelayInput(($event.target as HTMLInputElement).value)"
      />
      <span class="p2-hint">{{ t('appChannel.relayHint') }}</span>
    </label>
    <p class="muted">{{ t('appChannel.phoneSettings') }}</p>
  </div>
</template>
```

注意测试里 `mode` 初值：`{ user_ids: [4] }` 时为 `some`，所以用户 ID 输入框一挂载就可见。

- [ ] **Step 5: 运行组件测试，确认通过**

Run: `pnpm --dir web exec vitest run src/components/mobile src/components/QrCode.test.ts src/models/mobilePairing.test.ts`
Expected: `MobileDevicesCard` 的 6 个用例、`AppChannelFields` 的 3 个用例、第 1 期的 `QrCode` 组件测试与纯逻辑测试全部通过。

- [ ] **Step 6: 挂到账号页**

`web/src/views/AccountView.vue`（p1-06 Task 23；p2-06 Task 22 在「两步验证」与「API 令牌」之间加过 `<OidcLinkCard …/>`）：

1. `<script setup>` 里在 `import GlassCard from '@/components/GlassCard.vue'` 之后加一行：

```ts
import MobileDevicesCard from '@/components/mobile/MobileDevicesCard.vue'
```

2. 模板里「API 令牌」卡片（`<GlassCard :title="t('account.tokens')">` … 它的 `</GlassCard>`）之后、`<Dialog v-model:open="tokenDialog.open" :title="t('account.tokenAdd')">` 之前加：

```vue
    <MobileDevicesCard />
```

3. `web/src/views/AccountView.test.ts` 用按顺序排好的 `apiFetch` 替身（第一个 `mockResolvedValueOnce` 给 `GET /api/v1/me/tokens`），新卡片挂载时的 `GET /api/v1/me/mobile-devices` 会打乱顺序，所以给它加桩。把 p2-06 Task 22 改过的那一行

```ts
    const w = mount(AccountView, { global: { ...opts.global, plugins: [...opts.global.plugins, router], stubs: { ...opts.global.stubs, OidcLinkCard: true } } })
```

替换为：

```ts
    const w = mount(AccountView, {
      global: { ...opts.global, plugins: [...opts.global.plugins, router], stubs: { ...opts.global.stubs, OidcLinkCard: true, MobileDevicesCard: true } },
    })
```

Run: `pnpm --dir web exec vitest run src/views/AccountView.test.ts`
Expected: 通过。

- [ ] **Step 7: 挂到渠道对话框**

7.1 任务 3 给 `proto/openapi.yaml` 的渠道类型枚举加了 `app`，先重新生成网页的类型，让 `ChannelType`（`Schemas['Channel']['type']`）包含 `'app'`：

Run: `pnpm --dir web run gen:api && pnpm --dir web run check:api`
Expected: 打印 `gen-api: wrote src/api/schema.d.ts`；`check:api` 退出码 0。`grep -n "'app'" web/src/api/schema.d.ts` 至少命中一行。

7.2 `web/src/components/settings/ChannelDialog.vue`（p2-06 Task 15 Step 8.2 的版本）做下面几处改动，其余不动。

（1）在 `import NewChannelFields from '@/components/alerting/NewChannelFields.vue'` 之后加：

```ts
import AppChannelFields from '@/components/mobile/AppChannelFields.vue'
import { parseAppConfig, type AppChannelConfig } from '@/models/mobilePairing'
```

（2）把 `const ALL_TYPES: readonly ChannelType[] = [...CHANNEL_TYPES, ...NEW_CHANNEL_TYPES]` 这一行替换为：

```ts
// 'app' (phase 4) is configured by AppChannelFields; it has no phase 1 fields.
const ALL_TYPES: readonly ChannelType[] = [...CHANNEL_TYPES, ...NEW_CHANNEL_TYPES, 'app']
const EMPTY_APP_CONFIG: AppChannelConfig = { user_ids: [], relay: '' }
```

（3）在 `const newConfig = ref<Record<string, unknown>>({})` 之后加：

```ts
const appConfig = ref<AppChannelConfig>({ ...EMPTY_APP_CONFIG })
```

（4）把打开对话框时的 `watch(() => props.open, …)` 整块替换为：

```ts
watch(
  () => props.open,
  (open) => {
    if (!open) return
    const c = props.channel
    Object.assign(state, { name: c?.name ?? '', type: c?.type ?? 'feishu', enabled: c?.enabled ?? true, minSeverity: c?.min_severity ?? 'info' })
    config.value = c ? configToForm(c.type, c.config) : emptyChannelForm(state.type)
    newConfig.value = isNewChannelType(state.type) ? (c ? { ...c.config } : emptyConfig(state.type)) : {}
    appConfig.value = state.type === 'app' && c ? parseAppConfig(c.config) : { ...EMPTY_APP_CONFIG }
    tried.value = false
    error.value = ''
  },
  { immediate: true },
)
```

（5）把 `changeType` 与 `buildConfig` 两个函数整体替换为：

```ts
function changeType(type: ChannelType): void {
  state.type = type
  config.value = emptyChannelForm(type)
  newConfig.value = isNewChannelType(type) ? emptyConfig(type) : {}
  appConfig.value = { ...EMPTY_APP_CONFIG }
}

function buildConfig(): Record<string, unknown> {
  if (state.type === 'app') return { user_ids: [...appConfig.value.user_ids], relay: appConfig.value.relay }
  return isNewChannelType(state.type) ? normalizeConfig(state.type, newConfig.value) : formToConfig(state.type, config.value)
}
```

（6）模板里把

```vue
      <NewChannelFields v-if="isNewChannelType(state.type)" ref="newFields" v-model:config="newConfig" :type="state.type" />
```

替换为（随后的 `<template v-else>` 不变，它现在接在 `v-else-if` 之后）：

```vue
      <AppChannelFields v-if="state.type === 'app'" v-model="appConfig" />
      <NewChannelFields v-else-if="isNewChannelType(state.type)" ref="newFields" v-model:config="newConfig" :type="state.type" />
```

（`app` 不是 `isNewChannelType` 的类型，所以 `submit` 里的 `newOk` 为真；名称仍由 `validateChannelForm` 校验——p2-06 改过的 `fields(type)` 对没有登记的类型返回空数组，`app` 因此只校验名称。服务端对缺中继地址的校验结果经 `error` 显示在对话框里。）

7.3 渠道类型的显示名统一取 `channels.type.<type>`（渠道列表的「类型」列、规则对话框的渠道标签、上面的下拉框都用它），所以只需在语言包的 `channels.type` 对象里追加一项（前一项后面补逗号）。`web/src/i18n/en.json`：

```json
      "app": "Phone app"
```

`web/src/i18n/zh-CN.json`：

```json
      "app": "手机 App"
```

（与任务 15 的 `appChannel.typeName` 文字一致。）

Run: `pnpm --dir web exec vitest run src/components/settings src/views src/i18n && pnpm --dir web run typecheck`
Expected: 测试全部通过；类型检查无输出。

- [ ] **Step 8: 全量网页检查**

```bash
pnpm --dir web exec vitest run
pnpm --dir web run typecheck
pnpm --dir web run build
```

Expected: 测试全部通过；类型检查无错误；构建成功。（第 1 期网页没有 `lint` 脚本，不运行代码检查。）

- [ ] **Step 9: 手工验证**

按任务 9 Step 5 启动服务端（带网页：`go run ./hub/cmd/ovp-hub serve --data-dir ./.dev-data --listen :4399`，需先 `sh scripts/embed-web.sh`；或用网页的开发服务器代理到 4399），用浏览器登录面板：

1. 打开 `/account`，「手机设备」区块显示「还没有配对的手机。」。
2. 点「添加手机」：对话框里有二维码、服务端地址、`1234 5678` 形式的配对码和 `5:00` 起的倒计时。
3. 另开终端，用对话框里的配对码模拟手机：

```bash
curl -s -X POST http://localhost:4399/api/v1/mobile/pair/complete -H "Content-Type: application/json" \
  -d '{"code":"<配对码>","name":"curl phone","platform":"android","app_version":"0.0.0"}'
```

4. 3 秒内对话框自动关闭，提示「「curl phone」已配对。」，列表出现该手机。点「吊销」并确认，列表清空；用 curl 返回的 `token` 请求 `GET /api/v1/me` 得到 401。
5. 打开 `/settings/channels` 新建渠道，类型选「手机 App」，中继地址留空保存：提示含「push relay is not configured」（本地构建没有内置中继）；填 `https://relay.example.com` 后保存成功。
6. 切换语言为 English，以上文字都变为英文，没有遗漏的中文。

- [ ] **Step 10: 提交**

```bash
git add web/src/components/mobile web/src/views/AccountView.vue web/src/views/AccountView.test.ts web/src/components/settings/ChannelDialog.vue web/src/api/schema.d.ts web/src/i18n
git commit -m "feat(web): phone devices card with QR pairing and the app channel form"
```

---

## 规格对照

| 规格条目 | 任务 |
|---|---|
| 4.1 迁移 5 `mobile_devices`；`channels.type` 加 `app` | 1（表与存储方法）、3（OpenAPI 枚举） |
| 4.2 `ovp_mob_` 等同用户角色、`ViaToken`；`ovp_wgt_` 只开摘要；吊销同时失效 | 2、6（`TestPhoneTokenHasTheUsersRole`、`TestListAndRevokePhones`）、7（`TestSummaryAcceptsOnlyPhoneTokens`） |
| 4.3 配对（8 位、5 分钟、内存、一次性；每 IP 每分钟 10 次；错 5 次作废）、手机登录（沿用限流与锁定）、推送注册、设备列表与吊销、退出登录；OIDC 用户扫码配对 | 4、5、6 |
| 4.4 摘要接口（`devices` 最多 4 个、≤4KiB、缓存 10 秒） | 7 |
| 4.5 `app` 渠道（目标选择、两种隐私模式、正文 180 字符、调中继、清理失效令牌、无中继时校验失败） | 8、9 |
| 5.1 `meta.PushRelayURL` 默认空、`-ldflags` 注入 | 8、9 |
| 5.2 中继接口、限制、无状态与日志、限流、APNs、FCM、环境变量、单二进制 + Dockerfile + 文档 | 10–14 |
| 5.3 没有 Apple 开发者账号时 | 14（`RELAY.md`）；App 侧提示与小组件实测归计划 4 |
| 10 网页「手机设备」与 `app` 渠道类型 | 15、16 |
| 12 维护者前置条件 | 14（`RELAY.md` 的「取得凭据」「让服务端用上它」）、9（仓库变量 `OVP_PUSH_RELAY_URL`） |
| 13 服务端测试要求（配对码过期、重复使用、错误上限；两种令牌边界；吊销即失效；隐私模式与失效令牌清理；全部新路由契约与角色） | 4、5、6、7（`contract_test.go`）、8 |
| 13 中继测试要求（`httptest` 模拟 APNs、FCM，断言请求头、JWT 声明、载荷；限流；日志无标题正文） | 11、12、13 |
| 14 验收 4（吊销后下一次请求即退出、小组件需重新登录） | 6、7（服务端返回 401，App 侧处理归计划 2–4） |
| 14 验收 8（中继日志无标题正文） | 11（`TestLogsCarryNoContent`） |
| 14 验收 9（界面中英文） | 15、16 |
| 14 验收 1、2 的服务端部分（推送链路、关掉 `app` 渠道后 ntfy/Bark 仍可用） | 8、9；`app` 是普通渠道，关闭它不影响其他渠道（第 1 期分发器按渠道独立） |

## 接缝记录（任务 0 填写）

| 编号 | 内容 | 假定 | 实际 |
|---|---|---|---|
| W1 | 账号页视图文件 | `web/src/views/AccountView.vue`（p1-06 Task 23，已按 p1-06 正文确定） | |
| W2 | 渠道表单文件；类型可选项的写法；表单里类型与配置的表达式；新建时是否按类型预置默认配置 | `web/src/components/settings/ChannelDialog.vue`（p2-06 Task 15 Step 8.2 版本）：`ALL_TYPES` 类型字符串数组、`state.type`、`newConfig`/`config`，`watch(open)` 与 `changeType` 预置配置（已按 p1-06/p2-06 正文确定，任务 16 Step 7 给出改动） | |
| W3 | 渠道列表页显示类型名的位置 | `SettingsChannelsView.vue` 的「类型」列 `t(\`channels.type.${c.type}\`)`；规则对话框同一个键（已确定，任务 16 Step 7.3 只加语言包键） | |
| W4 | 语言包键一致性测试文件 | `web/src/i18n/i18n.test.ts` | |
| W5 | 网页脚本名（测试、类型检查、构建、生成类型） | `vitest`、`typecheck`、`build`、`gen:api`/`check:api`；没有 `lint` | |
| W6 | `// wire:alert` 所在文件与函数；`a.api`、`a.st`、`a.ing`、`a.clk`、`a.cfg` 可用 | 见第 1 期规格 19.2 | |
| W7 | `.goreleaser.yaml` 中 `id: hub` 的 `ldflags` 列表 | 第 1 期计划 7 的四行 | |
| W8 | `scripts/build.sh` 是否被其他计划改过 | 未改 | |
| W9 | `AuthenticateToken` 与第 1 期计划 4 的版本是否一致 | 一致 | |
| W10 | `notify.Message{` 的构造点与 `Message` 的字段 | `(*Engine).message`、`(*escalator).message`、分发器 `Test`/`Security`；字段同第 1 期 | |
| W11 | `apiFetch('DELETE', path)` 无请求体时是否仍带 `Content-Type: application/json`（CSRF 规则） | 第 1 期网页客户端会带 | |
| W12 | `alerts.device_id` 可为 NULL（第 2 期） | 可为 NULL | |
| W13 | `channels` 表除 `name, type, config_enc, enabled, created_at` 外的列都有默认值 | 是 | |
| W14 | `alert.NewEngine` 的签名 | `(st, ing, n, bus, clk, publicURL)` | |
| W15 | `(*store.Store).ListAudit(ctx, beforeID, limit)` 中 `beforeID = 0` 表示从最新一条开始 | 是 | |

## 规格澄清

1. **迁移编号与前置**：按共享约定，本计划的迁移文件是 `hub/store/migrations/0005_v05.sql`。迁移执行器要求版本连续，所以第 2 期的迁移 2（`0002_v02.sql`）、3（`0003_v03.sql`）、4（`0004_v04.sql`）必须先合入；任务 0 Step 2 检查。
2. **小组件令牌与路由登记**：`ovp_wgt_` 不进入通用 Bearer 认证链（否则它会被当成普通凭据，需要在每条路由上排除）。摘要路由因此用 `HandlePublic` 登记、在处理器里自行认证；按第 1 期约定「公开登记 ⇔ OpenAPI `security: []`」，它的 OpenAPI 操作写 `security: []`，并在 `description` 里写明需要哪种 Bearer。
3. **摘要只接受两种手机令牌**：规格写「手机令牌或小组件令牌」。API 令牌、Cookie 会话都返回 401 `unauthorized`。摘要内容与调用者无关（第 1 期所有用户看到同样的设备与告警），所以 10 秒缓存按「设备 ID 列表」在用户之间共享。
4. **「配对码错误 5 次后作废」**：一次失败尝试无法对应到某个码，所以每次失败都给当时所有未用的码各记一次，满 5 次的码作废。效果是任何码在有效期内最多被猜 5 次；代价是有人故意乱试时，正在配对的用户需要重新生成一次码。另设未用码总数上限 1000。
5. **每个用户最多 20 台手机**：规格没有上限；为防止反复登录无限堆积行，超过时 409 `too_many_devices`，提示到网页吊销旧手机。
6. **令牌寿命与凭据规则**：两种令牌没有到期时间，随设备行删除（网页吊销、App 退出登录、用户删除）或用户被禁用而立即失效。按第 1 期「凭据管理只接受 Cookie 会话」：`POST /mobile/pair/start`（规格已写明）与 `DELETE /me/mobile-devices/{id}` 要求 Cookie 会话（令牌 → 403 `session_required`）；`GET /me/mobile-devices` 任何凭据都可以，并用 `current` 标出发请求的手机。
7. **手机登录**：用第 1 期的 `auth.Service.CheckLogin`（与网页登录同一份限流、锁定、TOTP 与恢复码逻辑），不建 Cookie 会话；成功审计为 `mobile.login`（不是网页的 `login.success`）。遵守第 2 期的「密码登录仅限管理员」（403 `password_login_disabled`）；须改密的用户 403 `password_change_required`（他的令牌在任何路由上都会被拒，不如登录时就说清楚）。
8. **响应里规格没写全的字段**：`MobileSession` 另带 `device_id`；`hub` 为 `{id, name, version, push_available}`（`id` 是 32 位十六进制的实例 ID，与推送 `data.hub` 相同）；`user` 为 `{id, username, role}`。`pair/start` 另带 `hub_url`（二维码里的地址，供手动输入）。`hub.name` 与摘要的 `hub_name` 取 `public_url` 的主机名，没有时取本机主机名，再没有时为 `OmniViewPlus`（规格示例「家里」需要一个尚不存在的设置项；App 可在本地改名）。
9. **摘要的细节**：不带 `devices` 时 `devices` 为空数组；不存在的 ID 略过；离线设备的 `cpu`、`mem`、`disk_max` 为 `null`（与第 1 期总览一致），数值保留 1 位小数；`top_alert` 标题截到 80 字符；4KiB 通过截断名称与标题保证，超限时再从末尾去掉设备。
10. **`app` 渠道选手机的规则**：规格第 1 步只说「不低于其 `push_min_severity`」。补充：`security` 事件只发给管理员的手机（安全事件含用户名与地址，非管理员不应收到）；`test` 事件发给全部选中的手机（否则「测试」按钮对最低级别为 `warning` 的手机永远无效）。渠道自身的 `min_severity` 仍由第 1 期分发器先过滤。
11. **`generic` 隐私模式**：标题固定 `OmniViewPlus`；正文按手机所属用户的语言，`en` 为 `You have a new alert`，其余（含未设置）为规格原文「有新的告警」。不带 `severity`；`data` 除 `alert_id` 外还带 `hub` 与 `event`，App 需要它们来切换服务端、区分触发与恢复（规格 9）；这两个字段不含告警内容。
12. **正文摘要长度**：「最多 180 字符」按 Unicode 码点计，截断时以 `…` 结尾且总长不超过 180；先把连续空白压成一个空格。`full` 模式标题用 `Message.Subject()`（带 `[CRITICAL]`、`[RESOLVED]` 等标记），截到 120 字符。
13. **中继的逐条错误**：规格只给了三种结果。推送令牌格式不对 → `invalid_token`（服务端据此清掉它）；其他字段不合格或提供方未配置 → `provider_error`；整个请求不合格（非 JSON、未知字段、0 条或超过 100 条）→ 400 `{"error":"bad_request"}`，超过 256KiB → 413 `{"error":"too_large"}`，不逐条返回。APNs 的 `DeviceTokenNotForTopic` 与 FCM 的 `SENDER_ID_MISMATCH` 也算令牌失效（令牌属于另一个 App 或项目，对本中继永远无效）；FCM 的 `INVALID_ARGUMENT` 按官方说明不算。
14. **实时活动不在本计划**：iOS 实时活动由推送启动与结束（规格 9），需要 `liveactivity` 推送类型、`<bundle id>.push-type.liveactivity` 主题以及 App 上报的启动/更新令牌，中继与 `PUT /mobile/push` 都要扩展。规格第 15 节把实时活动划给计划 4；本计划的中继只发 `alert` 推送，计划 4 若实现实时活动，需要扩展中继的消息结构（例如新增 `kind`）与推送注册接口。
15. **中继的来源地址与限流单位**：「每个来源 IP 每分钟 600 条」按消息计（与「每个推送令牌每分钟 30 条」同一单位）。中继通常部署在 HTTPS 反向代理之后，否则所有请求都来自代理地址，所以另加可选环境变量 `RELAY_TRUSTED_PROXIES`：只有来自这些地址的请求才按 `X-Forwarded-For` 取客户端地址。
16. **推送载荷的约定（App 计划依赖）**：APNs `interruption-level` 为 `critical → time-sensitive`、`warning`/空 → `active`、`info → passive`，`info` 用 `apns-priority: 5`；`aps.category = OVP_ALERT_FIRED`（仅触发且有告警 ID 时）；`aps.thread-id = data.hub`；`apns-expiration` 为 1 小时；`apns-collapse-id`/FCM `collapse_key` 与 `tag` 为 `alert-<id>`，恢复通知会替换同一告警的触发通知。FCM 安卓通知渠道 ID：`ovp_critical`（critical）、`ovp_alerts`（其余）；`priority` 为 `HIGH`（info 为 `NORMAL`）；`ttl` 1 小时。
17. **中继不鉴权**：规格没有给 hub 与中继之间的凭据；任何自托管服务端都要能用它，所以不鉴权，只靠限流防滥用。中继只能把通知送到装了 OmniViewPlus App 且授权了通知的设备，滥用面有限。
18. **`push_available`**：定义为「存在已启用的 `app` 渠道」。启用的 `app` 渠道必然通过了「有中继地址」的校验，所以不再单独暴露「是否内置中继」。
19. **中继镜像不随发布推送**：规格要求交付 Dockerfile 与部署文档；本期中继只由维护者部署一份，镜像由部署者从源码构建，不加入 GoReleaser 与 ghcr.io 发布。
20. **网页如何知道「配对成功」**：规格写「配对成功后自动关闭」，没有给通知机制。网页在对话框打开期间每 3 秒拉一次手机列表，比较配对前的列表与 `created_at`（服务端时间：`expires_at − 5 分钟`）。倒计时用浏览器本地时钟从 5:00 开始，避免时钟差。
21. **小组件令牌失效的表现**：服务端对吊销或禁用后的小组件令牌返回 401 `unauthorized`；「请打开 App 重新登录」的界面归 App 计划。
22. **规格 5.3**：服务端与中继没有可做的差别。`RELAY.md` 写明 iOS 侧载版无原生推送、只配 FCM 也能运行；免费签名下小组件是否可用的实测归计划 4。
23. **Expo 推送令牌**：不使用。规格第 2 节规定 App 取原生 APNs/FCM 令牌，服务端只接受十六进制的 APNs 设备令牌与 FCM 注册令牌。形如 `ExponentPushToken[…]` 的 Expo 令牌不是十六进制，以 `apns` 上报会得到 400；以 `fcm` 上报能通过格式检查，但 FCM 会拒绝它（中继回 `provider_error` 或 `invalid_token`）。App 不得上报 Expo 令牌。
24. **`app` 渠道的注册时机**：它依赖存储，不能在 `init()` 里注册，由 `ovp-hub` 启动时注册；它的端到端测试放在只有测试的包 `hub/notify/apptest`，不影响其他包测试里的渠道表。
25. **`Message.AlertID`**：第 1 期的通知消息没有告警 ID，规格 4.5 要求推送带告警 ID。本计划给 `notify.Message` 加 `AlertID int64`，由告警引擎与升级器填入，分发器原样传递；其他渠道忽略它。
26. **配对时校验失败不消耗配对码**：`pair/complete` 先校验设备字段（400），再消耗配对码，这样 App 的一个格式错误不会白白浪费用户的配对码。

## 给 App 计划的接口摘要

所有路径相对服务端根地址；请求与响应都是 JSON（`Content-Type: application/json`）；错误体 `{"error":{"code":"…","message":"…"}}`；时间为 Unix 毫秒。结构名即 `proto/openapi.yaml` 的 `components.schemas` 名。

**令牌**

| 令牌 | 格式 | 用途 |
|---|---|---|
| 手机令牌 | `ovp_mob_` + 43 个 base64url 字符 | `Authorization: Bearer …`；等同所属用户的角色，可调用该角色能用的全部 `/api/v1` 接口（含 SSE `/api/v1/stream`）；无到期时间 |
| 小组件令牌 | `ovp_wgt_` + 43 个 base64url 字符 | 只能调用 `GET /api/v1/mobile/summary`；其他路由一律 401 |

两个令牌只在配对/登录响应里出现一次；吊销、退出登录、用户被禁用或删除后立即失效（下一次请求 401 `unauthorized`）。

**配对二维码**：`ovp://pair?u=<URL 编码的服务端地址>&c=<8 位数字>`。配对码 5 分钟有效、只能用一次；App 可去掉空格与连字符后提交。

**路由**

| 方法与路径 | 凭据 | 请求 | 成功 | 错误码 |
|---|---|---|---|---|
| `POST /api/v1/mobile/pair/complete` | 无 | `MobilePairCompleteRequest {code, name(1–64), platform: ios\|android, app_version?(≤32)}` | 200 `MobileSession` | 400 `bad_request`；401 `invalid_pair_code`；403 `password_change_required`；409 `too_many_devices`；409 `setup_required`；429 `rate_limited`（带 `Retry-After` 秒） |
| `POST /api/v1/mobile/login` | 无 | `MobileLoginRequest {username, password, totp?, name, platform, app_version?}` | 200 `MobileSession` | 400 `bad_request`；401 `invalid_credentials`、`totp_required`、`invalid_totp`；403 `password_login_disabled`、`password_change_required`；409 `too_many_devices`、`setup_required`；429 `locked`（带 `Retry-After`） |
| `PUT /api/v1/mobile/push` | 手机令牌 | `MobilePushRequest {provider: ""\|apns\|fcm, token, env: ""\|production\|sandbox, min_severity: info\|warning\|critical, privacy: full\|generic}`；`token` 为空即注销 | 200 `MobilePushStatus {registered, push_available}` | 400 `bad_request`；401 `unauthorized`；403 `mobile_token_required`、`password_change_required` |
| `GET /api/v1/mobile/summary?devices=1,2` | 手机令牌或小组件令牌 | `devices` 可选，最多 4 个 ID | 200 `MobileSummary {at, hub_name, counts{online, offline, firing, probes_down}, devices[{id, name, online, cpu\|null, mem\|null, disk_max\|null}], top_alert{id, severity, title, fired_at}\|null}`，≤4KiB，`Cache-Control: private, max-age=10` | 400 `bad_request`；401 `unauthorized`；403 `password_change_required` |
| `DELETE /api/v1/mobile/self` | 手机令牌 | 无（带 `Content-Type: application/json` 无害） | 204 | 401 `unauthorized`；403 `mobile_token_required` |
| `GET /api/v1/me/mobile-devices` | 手机令牌（或任何登录凭据） | 无 | 200 `MobileDeviceList {items: MobileDevice[], next_cursor: null}`；`MobileDevice {id, name, platform, app_version, last_seen, created_at, push_enabled, push_provider, push_min_severity, push_privacy, current}` | 401 `unauthorized` |
| `POST /api/v1/mobile/pair/start` | 仅网页 Cookie 会话 | `{}` | 200 `MobilePairStart {code, expires_at, qr, hub_url}` | App 不调用（令牌 → 403 `session_required`） |
| `DELETE /api/v1/me/mobile-devices/{id}` | 仅网页 Cookie 会话 | 无 | 204 | App 不调用（令牌 → 403 `session_required`） |

`MobileSession = {token, widget_token, device_id, user: MobileUser {id, username, role: viewer|operator|admin}, hub: MobileHubInfo {id, name, version, push_available}}`。`hub.id` 是 32 位十六进制字符串，与推送 `data.hub` 相同，App 用它把通知对应到已添加的服务端。

**与第 4 期计划 2 的对齐**：计划 2 的 `parseMobileSession` 读 `token`、`widget_token`、`user.{id,username,role}`、`hub.{id,name,version}`，与上表一致（`hub.id` 为字符串；额外的 `device_id`、`push_available` 被宽松忽略）。它的 `connectErrorKey` 在配对模式下把 404/405 以外的 4xx（除 `setup_required`、`password_change_required`、429）都显示为「配对码错误或已过期」：`invalid_pair_code`（401）正是这一类；但 409 `too_many_devices` 也会被归进去，登录模式下 403 `password_login_disabled` 会落到通用错误。建议计划 2/3 为 `too_many_devices`（「手机数量已达上限，请在网页吊销旧手机」）与 `password_login_disabled`（「请用网页上的二维码配对」）各加一条文案。

**推送（经中继送达 App 的内容）**

| 字段 | `privacy=full` | `privacy=generic` |
|---|---|---|
| 标题 | 告警标题加标记，如 `[CRITICAL] Disk almost full: nas (/data)`（≤120 字符） | `OmniViewPlus` |
| 正文 | 告警详情（≤180 字符） | `有新的告警`（用户语言为 `en` 时 `You have a new alert`） |
| `data.alert_id` | 告警 ID（字符串；测试与安全事件没有） | 同左 |
| `data.hub` | 服务端实例 ID | 同左 |
| `data.event` | `fired`、`resolved`、`repeat`、`escalated`、`test`、`security` | 同左 |
| `data.severity`（仅 FCM） | `info`、`warning`、`critical` | 无 |

- iOS（APNs）：`aps.alert.{title, body}`，`aps.sound = "default"`，`aps.interruption-level`（`critical` → `time-sensitive`，`warning` → `active`，`info` → `passive`；App 需要 Time Sensitive Notifications 能力），`aps.thread-id = <hub id>`，`aps.category = "OVP_ALERT_FIRED"`（仅 `fired` 且有告警 ID；App 为这个分类注册「确认」操作），`alert_id`、`hub`、`event` 与 `aps` 平级。`apns-collapse-id = alert-<id>`，恢复通知替换触发通知。
- 安卓（FCM）：`notification.{title, body}`；`data` 同上加 `severity`；`android.notification.channel_id` 为 `ovp_critical`（critical）或 `ovp_alerts`（其余），App 需在启动时创建这两个通知渠道；`android.collapse_key` 与 `notification.tag` 为 `alert-<id>`。
- 点击通知：按 `data.hub` 切换服务端，打开 `/alert/<alert_id>`；没有 `alert_id` 时打开告警列表。「确认」操作调用第 1 期的告警确认接口（手机令牌，operator 及以上）。
- 推送令牌失效（APNs `Unregistered`/`BadDeviceToken` 等，FCM `UNREGISTERED`）时服务端会清掉该手机的注册，`GET /me/mobile-devices` 的 `push_enabled` 变为 `false`；App 在令牌变化或前台时重新 `PUT /mobile/push` 即可恢复。
- 中继未部署或服务端没有启用的 `app` 渠道时 `push_available` 为 `false`，App 应提示改用 ntfy、Bark。

---

## 自检

1. **规格覆盖**：逐条对照了第 4 期规格第 4、5、10、12、13、14 节（见「规格对照」表）；第 9 节的推送载荷约定写在「给 App 计划的接口摘要」；实时活动明确划出（规格澄清 14）。没有遗漏的条目。
2. **占位符扫描**：全文没有 TBD、TODO、「类似任务 N」。仍需实施者填写的只有「接缝记录」表的「实际」列（核对用）；网页部分的文件名与表达式（W1–W3）已按第 1 期网页计划 p1-06 与第 2 期网页计划 p2-06 的正文写定（`AccountView.vue`、`ChannelDialog.vue` 的 `state.type`/`appConfig`、`channels.type.app`），网页直接使用第 1 期模块（`apiFetch`、`pushToast`、`confirmAction`、`Dialog.vue`、`GlassCard.vue`、`@/test/mount`），没有 `@/p2/seam` 适配层。
3. **类型与名字一致性**（检查后已在正文里修正）：
   - 迁移文件名统一为 `0005_v05.sql`（原稿为 `0005_mobile.sql`，已全文替换）。
   - `auth.Service` 的登录方法：任务 5 使用第 1 期计划 4 的 `CheckLogin`（只校验、不建会话），不再「先 `Login` 再 `Logout`」；任务 0 Step 4 增加了它的 grep。
   - 公开路由的错误渲染：`HandlePublic` 接收 `http.HandlerFunc`，任务 2 导出 `api.WriteError`，任务 5 的 `(*Service).public` 用它；`api.Error` 构造的错误因此能在公开路由上按原状态码输出。
   - 任务 1 的 `PushTarget`、`MobilePush`、`MobileDevice` 字段名与任务 6、8 的使用一致；`SummaryAlert` 与任务 7 一致；`HubInstanceID` 与任务 5、8 一致。
   - 任务 8 的线上结构 `relayMessage` 与任务 10 的 `relay.Message` JSON 字段名逐一对应（`provider`、`token`、`env`、`title`、`body`、`severity`、`data`、`collapse_key`），结果 `ok`/`error` 与 `invalid_token`/`rate_limited`/`provider_error` 一致。
   - 任务 15 的 `MobileDevice` TypeScript 接口与任务 3 的 `MobileDevice` 结构、任务 6 的 `mobileDeviceJSON` 字段一致。
   - 「规格澄清」的编号与正文引用一致：第 1 条（任务 0）、第 4 条（任务 4）、第 5 条（任务 1）、第 14 条（文首）、第 15 条与第 19 条（任务 14）。
4. **测试稳定性**（检查后已修正）：中继令牌桶在拒绝时不改写桶，避免浮点累加让 2 秒回填差一点点；APNs、FCM 假服务器的状态读写都经互斥锁，`-race` 下不报；网页组件测试只伪造 `setInterval`/`Date`，`flushPromises` 用到的 `setTimeout` 保持真实。
5. **安全检查**：令牌只存哈希（任务 1、2 测试断言）；审计详情不含令牌、配对码、推送令牌、密码（任务 5、6 的 `auditHas` 断言）；中继日志只含固定词、数字与令牌哈希前 8 位，提供方字段非 `apns`/`fcm` 时记为 `unknown`，网络错误文本（含带令牌的 URL）不入日志（任务 11 断言）；`app` 渠道与发送器的错误文本不含中继地址与设备令牌。
6. **依赖**：Go 侧未新增依赖（`relay` 只用标准库、`internal/clock`、`proto/meta`，任务 14 用 `go list -deps` 验证）；前端不新增依赖：`uqr@0.1.3` 已由第 1 期网页计划加入（任务 15 只核对，缺失时才补），配对二维码复用第 1 期的 `@/components/QrCode.vue`，没有第二套二维码实现。
