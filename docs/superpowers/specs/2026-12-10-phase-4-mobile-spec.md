# 第 4 期详细规格：手机 App

- 日期：2026-12-10
- 上位文档：[总体设计](2026-12-10-omniviewplus-design.md)（第 9、15 节）、[路线图](../../ROADMAP.md)
- 前置：[第 1 期](2026-12-10-phase-1-core-spec.md) 完成。「需要关注」页面和探测的扩展类型依赖[第 2 期](2026-12-10-phase-2-deep-monitoring-spec.md)；服务端未提供对应接口时，App 隐藏相关入口。
- **注意**：本文在代码写出之前编写。Expo 及其液态玻璃、小组件相关模块更新很快，每份实施计划的第一个任务必须核对当时的 Expo SDK 版本和这些模块的实际 API，并把结论写回本文第 2 节。

## 1. 范围

- `/mobile`：Expo（React Native）App，iOS 与安卓。
- `/relay`：推送中继。
- 服务端：手机配对、手机令牌、推送注册、`app` 通知渠道、摘要接口。
- 网页面板：账号页的「手机设备」管理与配对二维码。
- 构建与发布：`direct` 与 `store` 两种渠道；**本期只发布 `direct`**，不上架商店。

## 2. 技术栈

| 项 | 选择 |
|---|---|
| 框架 | Expo（开工时的最新稳定 SDK）+ React Native 新架构 + TypeScript 严格模式 |
| 路由 | Expo Router，原生标签栏（`expo-router/unstable-native-tabs` 或其稳定后的路径） |
| 玻璃效果 | `expo-glass-effect`（`GlassView`、`GlassContainer`、`isLiquidGlassAvailable()`），回退 `expo-blur` |
| 数据 | TanStack Query + 持久化缓存（AsyncStorage 持久器） |
| 接口类型 | 由 `proto/openapi.yaml` 经 `openapi-typescript` 生成，与网页共用生成脚本 |
| 实时 | SSE（`expo/fetch` 流式读取；不可用时用 `react-native-sse`） |
| 图表 | `victory-native`（基于 Skia） |
| 安全存储 | `expo-secure-store`（令牌）；开启生物识别时用其认证选项保护 |
| 国际化 | `i18next` + `expo-localization`；语言包键与网页保持同一命名风格 |
| 小组件与实时活动 | `expo-widgets` |
| 推送 | `expo-notifications`（取原生 APNs/FCM 令牌，不使用 Expo 推送服务） |
| 测试 | Jest + React Native Testing Library；Maestro 做关键流程的界面冒烟 |
| 包名 | iOS `com.tsix2019.omniviewplus`，安卓 `com.tsix2019.omniviewplus` |

需要开发构建（`expo prebuild` + 原生构建），不支持 Expo Go。不依赖 Expo 账号或 EAS 云构建：CI 直接用 Gradle 与 xcodebuild。

## 3. 构建渠道与功能开关

构建时环境变量 `OVP_CHANNEL`（`direct` 默认 | `store`）经 `app.config.ts` 写入 `extra.channel`，运行时只读。

`mobile/src/config/features.ts` 是功能开关的**唯一来源**：

```ts
export type Channel = 'direct' | 'store';

export interface Features {
  inAppUpdate: boolean;      // 应用内检查更新并下载安装包
  donateLinks: boolean;      // 赞助/捐赠外链
  contactAuthor: boolean;
  push: boolean;
  widgets: boolean;
}

const table: Record<Channel, Features> = {
  direct: { inAppUpdate: true,  donateLinks: true,  contactAuthor: true, push: true, widgets: true },
  store:  { inAppUpdate: false, donateLinks: false, contactAuthor: true, push: true, widgets: true },
};

export const channel: Channel;      // 取自 Constants.expoConfig.extra.channel
export const features: Features;    // table[channel]
```

- 界面代码只读 `features.*`，不直接判断渠道。
- 原生层差异由 `app.config.ts` 按渠道生成：`direct` 的安卓清单声明 `REQUEST_INSTALL_PACKAGES`，`store` 不声明。
- `store` 渠道的「检查更新」改为「前往商店」按钮；商店链接为空时（尚未上架）隐藏该按钮。
- 测试：对两种渠道各渲染一次「关于」页，断言受限入口的有无；断言 `store` 渠道生成的安卓清单不含 `REQUEST_INSTALL_PACKAGES`。
- CI 对两种渠道都构建，保证 `store` 不腐化；只有 `direct` 的产物进入发布。

## 4. 服务端增量

### 4.1 数据库（迁移 5）

```sql
CREATE TABLE mobile_devices (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,                       -- 例如 "iPhone 17"
  platform TEXT NOT NULL CHECK (platform IN ('ios','android')),
  app_version TEXT NOT NULL DEFAULT '',
  token_hash TEXT NOT NULL UNIQUE,          -- ovp_mob_ 令牌
  widget_token_hash TEXT NOT NULL UNIQUE,   -- ovp_wgt_ 只读令牌
  push_provider TEXT NOT NULL DEFAULT '' CHECK (push_provider IN ('','apns','fcm')),
  push_token TEXT NOT NULL DEFAULT '',
  push_env TEXT NOT NULL DEFAULT '',        -- apns：production | sandbox
  push_min_severity TEXT NOT NULL DEFAULT 'warning',
  push_privacy TEXT NOT NULL DEFAULT 'full' CHECK (push_privacy IN ('full','generic')),
  last_seen INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
```

`channels.type` 新增 `app`（该列无 CHECK 约束，不需要重建表）。

### 4.2 令牌

| 令牌 | 权限 |
|---|---|
| `ovp_mob_<43 字符>` | 等同其所属用户的角色（可确认告警、创建静默等），`ViaToken=true` |
| `ovp_wgt_<43 字符>` | 只能访问 `GET /api/v1/mobile/summary` |

在网页「手机设备」中吊销一台设备会同时使两个令牌失效。

### 4.3 配对与登录

| 方法与路径 | 权限 | 说明 |
|---|---|---|
| `POST /api/v1/mobile/pair/start` | viewer（Cookie 会话） | 生成一次性配对码（8 位，5 分钟有效，只存内存），返回 `{code, expires_at, qr}`；`qr` 为 `ovp://pair?u=<public_url 或当前地址>&c=<code>` |
| `POST /api/v1/mobile/pair/complete` | 公开 | `{code, name, platform, app_version}` → `{token, widget_token, user, hub}`；每 IP 每分钟 10 次；配对码错误 5 次后作废 |
| `POST /api/v1/mobile/login` | 公开 | `{username, password, totp?, name, platform, app_version}` → 同上；沿用第 1 期的登录限流与锁定 |
| `PUT /api/v1/mobile/push` | 手机令牌 | `{provider, token, env, min_severity, privacy}`；`token` 为空表示注销推送 |
| `GET /api/v1/mobile/summary` | 手机令牌或小组件令牌 | 见 4.4 |
| `GET /api/v1/me/mobile-devices`、`DELETE /api/v1/me/mobile-devices/{id}` | viewer | 管理自己的手机 |
| `DELETE /api/v1/mobile/self` | 手机令牌 | App 内「退出登录」 |

使用 OIDC 登录的用户通过扫码配对添加手机（App 内不实现 OIDC 流程）。

### 4.4 摘要接口

`GET /api/v1/mobile/summary?devices=1,2`（`devices` 可选，最多 4 个）：

```json
{
  "at": 1790000000000,
  "hub_name": "家里",
  "counts": {"online": 12, "offline": 1, "firing": 2, "probes_down": 0},
  "devices": [{"id": 1, "name": "nas", "online": true, "cpu": 12.5, "mem": 48.1, "disk_max": 71.0}],
  "top_alert": {"id": 9, "severity": "critical", "title": "nas 离线", "fired_at": 1789999000000}
}
```

响应体不超过 4KiB，缓存 10 秒。

### 4.5 `app` 通知渠道

配置：`{"user_ids": [], "relay": ""}`。`user_ids` 为空表示全部用户；`relay` 为空时用内置默认地址（见 5.1）。发送时：

1. 选出目标用户名下已注册推送、且消息级别不低于其 `push_min_severity` 的手机。
2. 为每台手机构造推送：`privacy=full` 时带标题、正文摘要（最多 180 字符）、级别、告警 ID；`privacy=generic` 时标题固定为「OmniViewPlus」，正文为「有新的告警」，只带告警 ID。
3. `POST <relay>/v1/push`。中继返回某令牌已失效时，清空该手机的推送注册。
4. 默认中继地址为空且渠道未填 `relay` 时，渠道校验失败并提示「尚未配置推送中继」。

## 5. 推送中继（`/relay`）

### 5.1 定位

iOS 推送必须由持有 App 推送密钥的服务发往 APNs，自托管的服务端不能各自持有该密钥，因此由项目方运营一个中继。中继地址在构建服务端时经 `-ldflags` 注入 `meta.PushRelayURL`；**默认值为空**，维护者部署中继后在发布配置中填入。中继未部署期间，`app` 渠道不可用，App 内提示改用 ntfy、Bark 等渠道。

### 5.2 接口

```
POST /v1/push
{
  "messages": [{
    "provider": "apns" | "fcm",
    "token": "<原生推送令牌>",
    "env": "production" | "sandbox",
    "title": "…", "body": "…",
    "severity": "info" | "warning" | "critical",
    "data": {"alert_id": "9", "hub": "<服务端实例 ID>", "event": "fired"},
    "collapse_key": "alert-9"
  }]
}
→ 200 {"results": [{"ok": true} | {"ok": false, "error": "invalid_token" | "rate_limited" | "provider_error"}]}

GET /healthz
```

- 每请求最多 100 条消息；请求体上限 256KiB。
- 无状态：不落盘、不记录标题与正文；日志只含时间、提供方、结果、令牌的哈希前 8 位。
- 限流：每个推送令牌每分钟 30 条、每个来源 IP 每分钟 600 条（内存令牌桶）。
- APNs：HTTP/2 + JWT（ES256，`.p8` 密钥），`apns-topic` 为包名；`critical` 级别使用 `interruption-level: time-sensitive`（不申请「关键警报」权限）。
- FCM：HTTP v1 接口，服务账号 JWT 换取访问令牌（用标准库实现，不引入 Google SDK）。
- 配置（环境变量）：`RELAY_LISTEN`（默认 `:8080`）、`APNS_KEY_FILE`、`APNS_KEY_ID`、`APNS_TEAM_ID`、`APNS_TOPIC`、`FCM_SERVICE_ACCOUNT_FILE`。缺少某一提供方的配置时，该提供方的消息返回 `provider_error`，另一提供方照常工作。
- 交付：Go 单二进制 + `deploy/Dockerfile.relay` + 部署文档。代码开源，他人可自行部署（需要自己的 Apple/Google 凭据并自行构建 App）。

### 5.3 没有 Apple 开发者账号时

- iOS 的 `direct` 包只能由用户自行签名侧载；免费签名不含推送权限，因此 **iOS 侧载版没有原生推送**，App 内明确提示并引导使用 Bark 或 ntfy。桌面小组件在免费签名下是否可用**未验证**，由实施计划安排实测并把结论写入文档。
- 安卓推送需要一个 Firebase 项目（免费）的 `google-services.json` 与服务账号；未提供时安卓包不含 FCM，推送入口隐藏。

## 6. App 结构

```
/mobile
  app.config.ts            渠道、包名、权限、插件配置
  /app                     Expo Router 路由
    _layout.tsx
    index.tsx              启动分发：无服务端 → /connect；否则 → /(tabs)
    /connect               添加服务端：扫码、手动输入地址、登录
    /(tabs)
      _layout.tsx          原生标签栏：总览、告警、关注、设置
      index.tsx            总览
      alerts.tsx
      attention.tsx
      settings.tsx
    /device/[id].tsx       设备详情
    /probe/[id].tsx        探测详情
    /alert/[id].tsx        告警详情
    /settings/hubs.tsx     服务端管理
    /settings/notifications.tsx
    /settings/about.tsx
  /src
    /api        生成的类型、客户端、SSE
    /config     features.ts、meta.ts（仓库地址、邮箱，来自生成脚本）
    /stores     hubs（多服务端与当前选择）、prefs
    /ui         Glass.tsx、Card、StatTile、Sparkline、Chart、SeverityBadge、EmptyState…
    /theme      颜色、间距、字体；深浅色
    /i18n       zh-CN.json、en.json
    /push       注册、通知分类与点击跳转
    /update     检查更新、下载校验、安装
    /widgets    小组件与实时活动定义、共享数据写入
  /scripts      gen-api.mjs、gen-meta.mjs
```

`src/config/meta.ts` 由 `scripts/gen-meta.mjs` 从 `proto/meta/meta.go` 生成（仓库、问题反馈地址、官网、联系邮箱），CI 校验其与源一致。

## 7. 界面

### 7.1 玻璃封装（`src/ui/Glass.tsx`）

唯一封装点，页面不直接使用底层模块：

| 环境 | 实现 |
|---|---|
| iOS 26 及以上且 `isLiquidGlassAvailable()` 为真 | `GlassView`；相邻玻璃元素放入 `GlassContainer` |
| iOS 26 以下 | `expo-blur` 的系统材质模糊 |
| 安卓 12 及以上 | `expo-blur` + 半透明表面色 + 1px 高光描边 |
| 安卓 12 以下，或系统开启「降低透明度」 | 不透明表面色 |

标签栏：iOS 使用系统原生标签栏（iOS 26 上自动为液态玻璃，滚动时自动收缩）；安卓为 Material 3 底部导航。导航栏使用系统原生头部（大标题）。

### 7.2 页面

| 页面 | 内容 |
|---|---|
| 添加服务端 | 扫描网页面板上的配对二维码；或输入地址后用户名密码（含 TOTP）登录；`http://` 地址给出明文传输警告并要求确认 |
| 总览 | 当前服务端名称与切换；汇总数字（在线、离线、进行中告警、失败探测）；设备卡片列表（状态点、CPU/内存/磁盘条、上下行速率）；搜索；按分组筛选；下拉刷新；SSE 实时更新 |
| 设备详情 | 实时指标卡；曲线（范围 1 小时、24 小时、7 天、30 天）：CPU、内存、磁盘、网络；探测列表；最近告警；硬件摘要；不支持的指标显示「不支持」 |
| 告警 | 进行中/历史分段；按级别着色；左滑确认（operator 及以上）；点开显示详情并可跳到设备 |
| 关注 | 第 2 期的「需要关注」条目；服务端不支持（接口 404）时隐藏该标签 |
| 探测详情 | 状态、24 小时可用率、延迟曲线 |
| 设置 | 服务端管理（添加、切换、移除）、通知（开关、最低级别、隐私模式）、外观（跟随系统/浅色/深色）、语言、生物识别解锁、关于 |
| 关于 | App 版本与渠道、当前服务端版本、检查更新、联系作者、GitHub 仓库、问题反馈、官网、开源许可、隐私政策 |

App 不提供设备、规则、渠道、用户的配置界面（在网页面板完成）；每个设备详情页有「在面板中打开」链接。

### 7.3 行为

- 多服务端：令牌按服务端分别存于安全存储；所有查询缓存键带服务端 ID。
- 离线：启动时先显示缓存数据并标注「上次更新时间」；网络恢复后自动刷新。
- SSE 只在 App 处于前台时保持；进入后台即断开。
- 生物识别：开启后，冷启动与后台超过 5 分钟后返回需要验证。
- 证书：只信任系统证书库；自签证书的服务端需要用户在系统层安装 CA（文档说明），App 不提供「忽略证书错误」开关。
- 无障碍：所有可点击元素有无障碍标签；支持动态字体；颜色之外另有图标或文字区分级别。

## 8. 检查更新与联系作者

### 8.1 检查更新（`src/update`）

- 数据源：`https://api.github.com/repos/tsix2019/omniviewplus/releases/latest`；请求不带任何设备或用户信息。
- 自动检查：启动时若距上次检查超过 24 小时则检查一次；可在设置中关闭。手动：「关于」页的「检查更新」。
- 版本比较用与服务端一致的语义化版本规则（`src/update/semver.ts`，与 `internal/semver` 共用同一组测试向量）。
- `direct` 渠道：
  - 安卓：下载发布物 `OmniViewPlus_<version>_android.apk` → 下载 `SHA256SUMS` 与 `SHA256SUMS.sig` → 用内置 Ed25519 公钥（与服务端相同，`@noble/ed25519`）验签并校验 APK 的 SHA-256 → 调起系统安装器。校验失败则删除文件并报错，不提供「仍然安装」。
  - iOS：显示新版本与更新说明，按钮打开 Releases 页面。
- `store` 渠道：不执行下载；显示「前往商店」。
- 可设置下载镜像前缀（与服务端 `OVP_GITHUB_MIRROR` 同语义）。

### 8.2 联系作者

「联系作者」打开邮件客户端：收件人 `tsix2019@gmail.com`，主题 `[OmniViewPlus App] `，正文预填 App 版本、渠道、系统与版本、设备型号；不包含服务端地址、令牌或任何监控数据。设备上没有邮件客户端时改为复制邮箱到剪贴板并提示。

## 9. 推送、小组件、实时活动

- **推送注册**：用户在设置中开启通知 → 请求系统权限 → 取原生令牌 → `PUT /mobile/push`。令牌变化时自动重新注册。每个已添加的服务端分别注册。
- **通知点击**：按 `data.hub` 切换到对应服务端并打开 `/alert/<alert_id>`。
- **通知分类**：`fired` 带「确认」操作按钮（调用确认接口）；`resolved` 无操作。
- **小组件**（三种，小/中尺寸）：
  - 状态总览：在线数、离线数、进行中告警数。
  - 设备：选定 1 台（小）或最多 4 台（中）设备的 CPU、内存、磁盘。
  - 告警：最高级别的进行中告警标题与数量。
  - 数据来自 `GET /mobile/summary`（用小组件令牌），按系统允许的频率刷新（目标 15 分钟）；App 进入前台和收到推送时也刷新。小组件显示数据时间；令牌失效时显示「请打开 App 重新登录」。
- **实时活动**（iOS）：出现 `critical` 级别告警时启动，显示设备名、告警标题、持续时长；告警恢复时结束。需要中继与 APNs；条件不具备时该功能不出现。安卓对应为一条常驻通知。
- **本期实现的收窄（计划 4 定）**：中继与服务端本期不支持 Live Activity 推送，实时活动由 App 在进入前台或后台刷新时根据摘要数据启动和结束，而不是由推送远程启动；远程启动留作后续（需中继与接口增量）。中继发送的是 FCM 通知消息，安卓通知没有「确认」按钮（需要改为纯数据消息才能加，留作后续）。

## 10. 网页面板增量

`/account` 新增「手机设备」区块：「添加手机」按钮（弹出配对二维码与 8 位配对码，倒计时 5 分钟，配对成功后自动关闭）；已配对设备列表（名称、平台、App 版本、最近在线、是否已开启推送）；吊销按钮。`/settings/channels` 新增 `app` 渠道类型。

## 11. 构建与发布

- 工作流 `.github/workflows/mobile.yml`：
  - PR：类型检查、Lint、Jest；`expo prebuild` 两种渠道；安卓 `assembleDebug`。
  - 发布（`v*` 标签）：
    - 安卓 `direct`：`assembleRelease`，用仓库机密中的密钥库签名，产物 `OmniViewPlus_<version>_android.apk`，其校验和并入 `SHA256SUMS` 后再签名。
    - iOS `direct`：macOS 运行器上 `xcodebuild archive`（`CODE_SIGNING_ALLOWED=NO`），打包为未签名的 `OmniViewPlus_<version>_ios_unsigned.ipa`。
    - 两端 `store` 渠道：只构建验证，不上传。
- App 版本号与仓库发布版本一致；安卓 `versionCode` 由版本号计算（`主*10000 + 次*100 + 修订`）。
- 文档（官网「手机 App」栏，中英文）：安卓安装 APK；iOS 自行签名侧载的方法与限制（无原生推送）；从源码构建；配对步骤；推送的工作方式与隐私；自行部署中继。
- 根目录新增 `PRIVACY.md` 并在官网发布：App 不收集分析数据；检查更新只访问 GitHub；推送经中继转发的字段清单及「通用」隐私模式；联系邮箱。

## 12. 维护者前置条件

| 事项 | 没有时的后果 |
|---|---|
| 安卓签名密钥库（存为仓库机密） | 无法发布可升级的 APK（必须有） |
| Firebase 项目（`google-services.json` 与服务账号） | 安卓无原生推送 |
| 一台运行中继的服务器或容器平台 | `app` 渠道不可用 |
| Apple 开发者账号（推送密钥、签名） | iOS 只能侧载，无原生推送、无实时活动 |
| 将来上架：Apple 与 Google Play 开发者账号 | 不影响本期 |

## 13. 测试要求

- 功能开关：两种渠道的快照与清单断言（第 3 节）。
- 接口客户端：用模拟服务器测试令牌注入、401 时清除该服务端登录状态、SSE 重连。
- 更新：版本比较向量；验签通过、签名错误、校验和不符三种情况。
- 服务端：配对码过期、重复使用、错误次数上限；手机令牌与小组件令牌的权限边界；吊销后立即失效；`app` 渠道的隐私模式与失效令牌清理；全部新路由的契约与角色测试。
- 中继：用 `httptest` 模拟 APNs 与 FCM，断言请求头、JWT 声明、载荷；限流；日志中不出现标题与正文。
- Maestro 冒烟（安卓模拟器，CI 中运行）：手动登录 → 总览出现设备 → 打开设备详情 → 打开关于页。

## 14. 验收标准

1. 安卓：安装 APK → 扫码配对 → 30 秒内看到总览；触发一条告警后，App 被系统杀掉的情况下 30 秒内收到推送（需 Firebase 与中继）。
2. 关闭 `app` 渠道后，通过 ntfy 或 Bark 仍能在手机上收到告警。
3. iOS 26 设备上标签栏和卡片为系统液态玻璃；iOS 18 与安卓 12 设备上正常回退；开启「降低透明度」后为不透明表面。
4. 在网页吊销手机后，App 下一次请求即退出该服务端，小组件显示需要重新登录。
5. `direct` 安卓包能发现新版本、下载、校验并调起安装；被篡改的 APK 被拒绝。
6. `store` 渠道构建物中没有应用内更新入口、没有赞助链接，安卓清单不含 `REQUEST_INSTALL_PACKAGES`。
7. 「联系作者」生成的邮件收件人为 `tsix2019@gmail.com`，正文不含服务端地址或令牌。
8. 中继日志中找不到任何告警标题或正文。
9. 界面可在中英文之间切换，无遗漏的硬编码文案。

## 15. 实施计划拆分

| 序号 | 计划 | 依赖 |
|---|---|---|
| 1 | 服务端手机接口、`app` 渠道、网页「手机设备」、推送中继 | 第 1 期 |
| 2 | App 基础：工程、渠道与功能开关、接口客户端、主题与玻璃封装、国际化、添加服务端与登录、标签导航 | 1（接口） |
| 3 | App 页面：总览、设备详情、告警、关注、探测、设置；SSE 与离线缓存 | 2 |
| 4 | 推送、小组件、实时活动、检查更新、关于与联系、构建发布、文档与隐私政策 | 2、3 |
