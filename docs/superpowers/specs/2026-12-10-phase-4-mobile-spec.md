# 第 4 期详细规格：手机 App

- 日期：2026-12-10
- 上位文档：[总体设计](2026-12-10-omniviewplus-design.md)（第 9、15 节）、[路线图](../../ROADMAP.md)
- 前置：[第 1 期](2026-12-10-phase-1-core-spec.md) 完成。「需要关注」页面和探测的扩展类型依赖[第 2 期](2026-12-10-phase-2-deep-monitoring-spec.md)；服务端未提供对应接口时，App 隐藏相关入口。
- **注意**：本文在代码写出之前编写。Expo 及其液态玻璃、小组件相关模块更新很快，每份实施计划的第一个任务必须核对当时的 Expo SDK 版本和这些模块的实际 API，并把结论写回本文第 2 节。

> 修订（2026-12-14）：开工前的用户决定和实施中做出的决定（P4-a–P4-v）见文末[附录 A](#附录-a实施中的决定p4-ap4-v)，正文中受影响的段落已按决定改写并注明编号。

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
| 路由 | Expo Router，原生标签栏（`expo-router/native-tabs`，SDK 58 起稳定；核对方式见 2.1） |
| 玻璃效果 | `expo-glass-effect`（`GlassView`、`GlassContainer`、`isLiquidGlassAvailable()`），回退 `expo-blur` |
| 数据 | TanStack Query + 持久化缓存（AsyncStorage 持久器） |
| 接口类型 | 由 `proto/openapi.yaml` 经 `openapi-typescript` 生成，与网页共用生成脚本 |
| 实时 | SSE（`expo/fetch` 流式读取；不可用时用 `react-native-sse`） |
| 图表 | `victory-native`（基于 Skia） |
| 安全存储 | `expo-secure-store`（令牌，`AFTER_FIRST_UNLOCK`）。令牌**不**加系统认证（`requireAuthentication`）；生物识别解锁是 App 层的锁屏遮罩，见 7.3（决定 P4-h，偏离本规格原写法） |
| 国际化 | `i18next` + `expo-localization`；语言包键与网页保持同一命名风格 |
| 小组件与实时活动 | `expo-widgets` |
| 推送 | `expo-notifications`（取原生 APNs/FCM 令牌，不使用 Expo 推送服务） |
| 测试 | Jest + React Native Testing Library；Maestro 做关键流程的界面冒烟 |
| 包名 | iOS `com.tsix2019.omniviewplus`，安卓 `com.tsix2019.omniviewplus` |

需要开发构建（`expo prebuild` + 原生构建），不支持 Expo Go。不依赖 Expo 账号或 EAS 云构建：CI 直接用 Gradle 与 xcodebuild。

### 2.1 开工核对结论（计划 2，Expo SDK 58，2026-12-13）

核对方式的标注：
- 「npm」：查 npm 注册表。
- 「类型」：装好依赖后，写临时代码交给 TypeScript 类型检查。
- 「源码」：阅读已安装包的源码。
- 「本机」：在本机实际运行命令。

凡是没在真机、模拟器或 Mac 上跑过的，一律标「未验证」。本机没有 Android SDK、模拟器和 Mac（用户决定 2：暂不做原生构建）。

- **SDK**：Expo 58（npm）。
  - 核对当天 npm 的 `latest` 是 `expo@58.1.3`。SDK 58.0.0 发布于 2026-09-29。
  - SDK 59 只在 `next` 标签上，`59.0.0` 发布于 2026-12-09，不足 4 周，按 P4-i 继续用 58。
  - 配套版本：React Native 0.88.2、React 19.3.0、TypeScript 6.0.3、Jest 30.5.2 + `jest-expo` 58。
  - Node 要求 `^22.13.0 || ^24.3.0 || ^26.0.0 || >=27.0.0`。本机用 Node 24.21.0，CI 用 22。
  - `npx expo install --check` 只要求一处改动：`expo-router` 改为 `~58.1.0`（计划写的是 `~58.0.35`）。改完后报告「Dependencies are up to date」。精确版本以 `mobile/package.json` 与 `mobile/pnpm-lock.yaml` 为准。
- **原生标签栏**：导入路径 `expo-router/native-tabs`（类型、源码）。
  - `expo-router@58.1.0` 仍保留 `expo-router/unstable-native-tabs` 作为别名。
  - 组件：`NativeTabs.Trigger` 及其 `.Icon`（`sf`、`md`，接受字符串或 `{default, selected}`）、`.Label`、`.Badge`。
  - `NativeTabs` 的属性：`tintColor`、`backgroundColor`、`minimizeBehavior`（`automatic`/`never`/`onScrollDown`/`onScrollUp`）。`Trigger` 的属性：`name`、`hidden`。
  - 计划 2 Task 16 的标签布局用到 `tintColor`、`backgroundColor`、`minimizeBehavior="onScrollDown"`，以及下列图标名，都通过了类型检查（类型）：
    - `sf`：`square.grid.2x2`、`bell`、`exclamationmark.triangle`、`gearshape`，选中时用对应的 `.fill`；
    - `md`：`dashboard`、`notifications`、`warning`、`settings`。
  - `expo export --platform android` 能把含标签页的 App 打成 Hermes 包（本机），说明 Metro 能解析 `expo-router/native-tabs` 和 `app/(tabs)` 的路由。
  - 未验证（无模拟器、无 Mac）：外观、图标在设备上的显示、iOS 26 的收缩行为、安卓最多 5 个标签的限制、动态 `hidden` 时导航器重挂。
- **玻璃效果**：`expo-glass-effect` 提供以下 API（类型）：
  - `GlassView`：`glassEffectStyle` 取 `regular`/`clear`/`none`，另有 `isInteractive`、`tintColor`、`colorScheme`。
  - `GlassContainer`：`spacing`。
  - `isLiquidGlassAvailable()`、`isGlassEffectAPIAvailable()`。
  - 液态玻璃效果和 iOS 18 回退：未验证（无 Mac）。
- **降低透明度**：要另用 `AccessibilityInfo.isReduceTransparencyEnabled()` 和 `reduceTransparencyChanged` 事件判断，类型标注为仅 iOS（类型）。运行时：未验证（无 Mac）。
- **安卓模糊**：`expo-blur` 需要 `BlurTargetView`、`blurTarget` 与 `blurMethod="dimezisBlurViewSdk31Plus"`（类型）。
  - `blurTarget` 的类型是 `RefObject<ComponentRef<typeof View> | null>`，所以 ref 要写成 `useRef<React.ComponentRef<typeof View>>(null)`。
  - 安卓上的模糊效果：未验证（无模拟器）。
- **外观覆盖**：`Appearance.setColorScheme('auto')` 取消覆盖（类型）。实际效果：未验证。
- **实时**：采用 `expo/fetch` 流式读取（`response.body.getReader()`，类型），不引入 `react-native-sse`。
  - SDK 58 原生端由 `expo/src/winter/runtime.native.ts` 把全局 `fetch` 换成 `expo/fetch`（源码）。
  - 同一文件还安装 `TextDecoderStream`；`ReadableStream` 由 Metro 注入。`TextDecoder` 本身依赖 Hermes，Expo 不补。
  - 所以 SSE 客户端自带增量 UTF-8 解码器（计划 2 预检 C3）。
  - Hermes 上的流式解码与长连接行为：未验证（无模拟器）。
  - 服务端一侧用本机开发服务端 curl 实测（本机，不是 App 在运行）：
    - 手机令牌能打开 `/api/v1/stream`，响应类型 `text/event-stream`，先发 `: ok`，20 秒后发 `: keep-alive`；
    - 吊销手机后，已打开的流在下一次保活时正常结束（约 21 秒），重连得到 `401`，所以 App 最迟一个保活周期加一次重连等待后退出（计划 2 预检 A6）；
    - 服务端停止时流立即断开，重启后同一令牌能重新连上。
  - 在 `overview` 和 `alerts` 两个主题里，只有告警事件带文字（标题含规则名和设备名），`overview` 事件只带设备 ID 和数字。（`device:<id>` 主题的 `metrics`、`probe` 事件也带文字，占位页不订阅它。）所以计划 2 的总览占位页同时订阅 `alerts` 并显示最新一条告警标题，用来在真机上检查中文与表情（未验证）。
- **安全存储**：`expo-secure-store` 的 `keychainAccessible: AFTER_FIRST_UNLOCK`、`requireAuthentication`，以及 `get/set/deleteItemAsync(key, options?)`（类型）。钥匙串的可访问级别与 `requireAuthentication` 的实际行为：未验证（无模拟器、无 Mac）。
- **相机**：`CameraView` 的 `barcodeScannerSettings`、`onBarcodeScanned`（结果含 `data`、`type`），以及 `useCameraPermissions()` 返回的三元组（类型）。扫码：未验证。
- **本地化**：`getLocales()` 返回的元素含 `languageTag`、`languageCode`，其中 `languageCode` 可能为 `null`（类型）。设备上的实际返回值和插件生成的语言资源在真机上的效果：未验证。
- **安卓构建配置**：`expo prebuild --platform android --clean --no-install` 在 Windows 上不需要 Android SDK 就能完成（本机）。
  - 生成的清单含 `android.permission.CAMERA`、`android:usesCleartextTraffic="true"` 和 `ovp` scheme。
  - `namespace`/`applicationId` 为 `com.tsix2019.omniviewplus`。
  - 编译与运行：未验证。
- **iOS 构建配置**：Windows 上的 Expo CLI 会跳过 iOS prebuild；在 Linux 容器（`node:24-bookworm-slim`）里可以完成（本机 Docker）。
  - 生成的 `Info.plist` 含 `NSAppTransportSecurity.NSAllowsArbitraryLoads = true`、`NSCameraUsageDescription`、URL scheme `ovp` 和 `CFBundleLocalizations`（`en`、`zh-Hans`）。
  - 部署目标为 iOS 16.4。
  - `expo-secure-store` 的配置插件会自动加入默认的 `NSFaceIDUsageDescription`（英文的「访问 Face ID 生物识别数据」说明）。计划 3 的生物识别锁屏若要自己的说明文字，需在插件选项 `faceIDPermission` 里设置。
  - `xcodebuild` 与模拟器：未验证（无 Mac）。
  - 上面的 `Info.plist` 结果之后，`app.config.ts` 只改过一次（计划 2 Task 2，`796aa66`）：加了安卓的 `permissions`/`blockedPermissions` 和 `extra.channel`，`ios` 区块与插件列表没有变化（忽略空白的 diff 可核对）。计划 2 Task 16 没有改 `app.config.ts`。所以没有重新生成 `Info.plist`，沿用上面的结果。
- **打包**：`/mobile` 是独立的 pnpm 工程，用 `node-linker=hoisted` 与 `packageManager: pnpm@10.34.9`，不需要 pnpm workspace。
  - `expo export --platform android` 能打出 Hermes 字节码包（本机），说明 Metro 和自动链接在这种布局下可用。
- **路由**：总览位于 `/overview`（`app/(tabs)/overview/`），因为 `app/index.tsx` 与 `app/(tabs)/index.tsx` 会争用同一路径 `/`。每个标签是一个目录，内含自己的栈，以获得原生大标题头部。（计划的设计决定，不是核对结果；实际路由在计划 2 的 Task 14–16 实现。Jest 用替身验证了：四个标签的顺序与标签名；每个标签的栈只有 `index`，开启大标题；当前服务端缺失或已退出时，标签布局重定向到 `/connect`。运行效果：未验证。真机与模拟器上的检查步骤见 `docs/verification/p4-app.md`。）
- **接口类型**：与网页共用 `web/scripts/gen-api.mjs`。为它加一个输出路径参数，复用网页锁定的 `openapi-typescript` 7.13.0。不另写生成器，也不用 `pnpm dlx`。（预检 A4/B2 的决定，计划 2 的 Task 3 实现；`check:api` 本机通过。）
- **服务端手机接口**（核对 `proto/openapi.yaml`，并用本机开发服务端 curl 实测）：
  - 配对请求 `MobilePairCompleteRequest`：`{code, key?, name (1–64), platform: ios|android, app_version? (≤32)}`，`additionalProperties: false`。
    - 实测 `name` 超长时返回 `400 bad_request`，所以要按码点截断后再发送。
  - 配对码与二维码：
    - 配对码是 8 位数字（`^[0-9]{8}$`），服务端忽略空格与连字符。
    - 二维码格式是 `ovp://pair?u=<URL 编码的地址>&c=<8 位数字>&k=<22 个 base64url 字符>`。`k` 是 128 位随机密钥，配对请求的 `key` 须匹配 `^[A-Za-z0-9_-]{22}$`。
    - 扫码时发 `key`；手动输入时不发。
    - `key` 错误时返回同样的 `401 invalid_pair_code`。不要在带 `key` 的请求失败后改用不带 `key` 重试。
    - 不记录、不保存、不显示 `key`。
    - 「输错 5 次作废」只针对手动输入；二维码在过期前一直可用。
    - 实测：带 `key` 配对成功；同一个码再用一次返回 `401 invalid_pair_code`。
  - 登录请求 `MobileLoginRequest`：`{username, password, totp?, name (1–64), platform, app_version? (≤32)}`，`additionalProperties: false`。`totp` 也可以填恢复码。
  - 成功响应 `MobileSession`：
    - 字段：`{token, widget_token, device_id, user: {id, username, role}, hub: {id, name, version, push_available}}`。
    - `token` 匹配 `^ovp_mob_[A-Za-z0-9_-]{43}$`，`widget_token` 匹配 `^ovp_wgt_[A-Za-z0-9_-]{43}$`。
    - `hub.id` 是 32 位十六进制字符串。`role` 取 `viewer`、`operator`、`admin`。
    - 实测的字段名与上述一致。
  - 错误码：
    - 配对：`400 bad_request`；`401 invalid_pair_code`；`403 password_change_required`；`409 too_many_devices`；`429 rate_limited`（带 `Retry-After`）。
    - 登录：`400 bad_request`；`401 invalid_credentials`、`totp_required`、`invalid_totp`；`403 password_login_disabled`、`password_change_required`；`409 too_many_devices`；`429 locked`（带 `Retry-After`）。
    - `409 setup_required` 来自全局规则：还没有用户时，`/api/v1` 下除 `/api/v1/setup` 外的接口都返回它。
    - `password_login_disabled` 的提示由 App 按错误码自己显示，因为服务端的文案提到 App 没有的单点登录。
  - 手机令牌不能调用只限 Cookie 会话的接口（如个人访问令牌、`pair/start`），会得到 `403 session_required`，意思是该操作只能在网页上做。
  - 摘要计数里，从未连接过的设备既不算在线也不算离线，所以 `online + offline` 不一定等于设备总数。
  - 单条告警 `GET /api/v1/alerts/{id}` 已存在（P4-f）。
  - 管理员接口 `/api/v1/users/{id}/mobile-devices` 也已存在，App 不使用。
- **开发服务端**：初始化（`POST /api/v1/setup`）必须带 `<data_dir>/setup-code` 里的 `setup_code`。数据目录和 Cookie 文件都放在仓库外的临时目录。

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
| `POST /api/v1/mobile/pair/start` | viewer（Cookie 会话） | 生成一次性配对码（8 位，5 分钟有效，只存内存）和一个 128 位随机密钥（只存哈希），返回 `{code, expires_at, qr}`；`qr` 为 `ovp://pair?u=<public_url 或当前地址>&c=<code>&k=<22 个 base64url 字符>`（决定 P4-e）。响应不缓存，密钥不进审计和日志 |
| `POST /api/v1/mobile/pair/complete` | 公开 | `{code, key?, name, platform, app_version?}` → `{token, widget_token, device_id, user, hub}`；每 IP 每分钟 10 次。扫码时带 `key`，手动输入时不带。「配对码错误 5 次后作废」**只针对手动输入**：每次不带 `key` 的错误都计入该码的次数；带 `key` 的请求按密钥的哈希比较，错了不计次、不作废，也不改按手动输入处理（决定 P4-e） |
| `POST /api/v1/mobile/login` | 公开 | `{username, password, totp?, name, platform, app_version?}` → 同上；沿用第 1 期的登录限流与锁定 |
| `PUT /api/v1/mobile/push` | 手机令牌 | `{provider, token, env, min_severity, privacy}`；`token` 为空表示注销推送 |
| `GET /api/v1/mobile/summary` | 手机令牌或小组件令牌 | 见 4.4 |
| `GET /api/v1/me/mobile-devices`、`DELETE /api/v1/me/mobile-devices/{id}` | viewer | 管理自己的手机 |
| `DELETE /api/v1/mobile/self` | 手机令牌 | App 内「退出登录」 |
| `GET /api/v1/users/{id}/mobile-devices`、`DELETE /api/v1/users/{id}/mobile-devices/{device_id}` | admin（吊销需 Cookie 会话） | 管理员查看、吊销任一用户的手机；App 不使用 |

错误码见第 2.1 节「服务端手机接口」。吊销、个人访问令牌、`pair/start` 等管理凭据的接口只接受 Cookie 会话，手机令牌得到 `403 session_required`；`PUT /mobile/push` 和 `DELETE /mobile/self` 只接受手机令牌本身。

使用 OIDC 登录的用户通过扫码配对添加手机（App 内不实现 OIDC 流程）。

### 4.4 摘要接口

`GET /api/v1/mobile/summary?devices=1,2`（`devices` 可选，最多 4 个）：

```json
{
  "at": 1790000000000,
  "hub_name": "家里",
  "counts": {"online": 12, "offline": 1, "firing": 2, "probes_down": 0},
  "devices": [{"id": 1, "name": "nas", "online": true, "status": "online", "cpu": 12.5, "mem": 48.1, "disk_max": 71.0}],
  "top_alert": {"id": 9, "severity": "critical", "title": "nas 离线", "fired_at": 1789999000000}
}
```

响应体不超过 4KiB，缓存 10 秒。

- `devices[].status` 与总览的三种状态相同：`online`、`offline`、`never`（从未连接过）。`online` 布尔值保留给只读它的旧代码。离线和从未连接的设备没有 `cpu`、`mem`、`disk_max`（为 `null`）。
- 从未连接过的设备在 `counts` 里既不算在线也不算离线。`devices` 里不存在的 ID 直接跳过。

### 4.5 `app` 通知渠道

配置：`{"user_ids": [], "relay": ""}`。`user_ids` 为空表示全部用户；`relay` 为空时用内置默认地址（见 5.1）。**只有管理员能设置或修改 `relay`**（新建和修改都如此），操作员不能把手机的推送令牌引到自己的服务器（决定 P4-d）。`relay` 不能带用户名、密码等凭据。删除用户时，该用户的 ID 与删除在同一个事务里，从所有 `app` 渠道的 `user_ids` 中移除，以免以后复用同一 ID 的新用户继承推送；移除后 `user_ids` 变空的渠道会被**停用**（空表示全部用户，留着启用会把范围扩大到所有人），审计 `user.delete` 的详情记下被改动和被停用的渠道数。`hub.push_available` 按用户计算：只有存在一个已启用、`user_ids` 为空或包含该用户、且中继地址可用的 `app` 渠道时才为真。发送时：

1. 选出目标用户名下已注册推送的手机，再按消息过滤：安全事件只发给管理员的手机；测试消息发给每台手机；其他消息只发给消息级别不低于其 `push_min_severity` 的手机。停用的用户不发。
2. 为每台手机构造推送。每条都带 `data.hub`（服务端实例 ID）和 `data.event`（事件类型）；有告警时另带 `data.alert_id` 和 `collapse_key`（`alert-<ID>`）。
   - `privacy=full`：标题、正文摘要（最多 180 字符）、级别。
   - `privacy=generic`：标题固定为「OmniViewPlus」，正文是固定的「有新的告警」或「You have a new alert」，语言取该用户在网页面板设置的语言（`users.locale`），没有设置（跟随浏览器）时用英文；不带告警的标题、正文和级别。
   - App 把标题和正文当纯文本显示，不打开其中的链接（决定 P4-d）。
3. `POST <relay>/v1/push`，每次最多 100 条。中继对某令牌返回 `invalid_token` 时，清空该手机的推送注册；其他错误保留令牌。只要有一台手机送达就算成功（失败的不重试，以免重复推给已送达的手机）；一台都没送达且有失败时，渠道报错，由分发器重试。中继以 400 或 413 拒绝请求时不重试（再发也一样）。
4. 选出的用户名下**没有任何**已注册推送的手机时，发送失败（不重试）：面板的「测试」显示原因；告警的所有目标渠道都失败时，分发器照常记入 `notify.failed` 审计，并改发给其他已启用的渠道。有手机、但全部被第 1 步的级别或管理员规则过滤掉时，算作成功，因为那是用户自己的设置。
5. 默认中继地址为空且渠道未填 `relay` 时，渠道校验失败并提示「尚未配置推送中继」（`push relay is not configured`）。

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

- 每请求最多 100 条消息；请求体上限 256KiB。请求体不合格回 `400 bad_request`，超过上限回 `413 too_large`。
- `data.alert_id` 与 `collapse_key` 只在消息关于某条告警时出现（测试消息和安全事件没有）。
- 无状态：不落盘、不记录标题与正文。每条消息的日志只含时间、提供方、结果、令牌 SHA-256 的前 8 位十六进制，以及提供方返回的 HTTP 状态和错误码 `reason`（只保留字母、数字和下划线）；被来源地址限流的消息不逐条记录，最多每秒一行 `push_limited` 计数。不记录 `data`、`collapse_key`、令牌本身和来源地址（细节见 `deploy/RELAY.md`「日志」）。
- 错误映射：APNs 的 `BadDeviceToken`、`Unregistered`、`ExpiredToken` 或任何 410，FCM 的 `UNREGISTERED`，以及格式不合格的令牌为 `invalid_token`；APNs `TooManyRequests`、FCM `QUOTA_EXCEEDED` 和中继自己的限流为 `rate_limited`；其他一切为 `provider_error`。其中 APNs 的 `DeviceTokenNotForTopic` 和 FCM 的 `SENDER_ID_MISMATCH` 说明中继配置有误（主题写错、服务账号属于别的 Firebase 项目），映射为 `provider_error` 而不是 `invalid_token`，否则一次配置失误会让所有服务端删掉所有手机的推送令牌（决定 P4-k）。
- 中继不鉴权、不保存状态，只靠限流防滥用；剩余风险（拿到推送令牌的人能经中继给那台手机发通知）写在 `deploy/RELAY.md` 和 `SECURITY.md`（决定 P4-d）。
- 限流：每个推送令牌每分钟 30 条、每个来源 IP 每分钟 600 条（内存令牌桶）。
- APNs：HTTP/2 + JWT（ES256，`.p8` 密钥），`apns-topic` 为包名；`critical` 级别使用 `interruption-level: time-sensitive`（不申请「关键警报」权限）。
- FCM：HTTP v1 接口，服务账号 JWT 换取访问令牌（用标准库实现，不引入 Google SDK）。
- 配置（环境变量）：`RELAY_LISTEN`（默认 `:8080`）、`APNS_KEY_FILE`、`APNS_KEY_ID`、`APNS_TEAM_ID`、`APNS_TOPIC`、`FCM_SERVICE_ACCOUNT_FILE`。缺少某一提供方的配置时，该提供方的消息返回 `provider_error`，另一提供方照常工作。
- 交付：Go 单二进制 + `deploy/Dockerfile.relay` + 部署文档。代码开源，他人可自行部署（需要自己的 Apple/Google 凭据并自行构建 App）。

### 5.3 没有 Apple 开发者账号时

- iOS 的 `direct` 包只能由用户自行签名侧载；免费签名不含推送权限，因此 **iOS 侧载版没有原生推送**，App 内明确提示并引导使用 Bark 或 ntfy。桌面小组件在免费签名下是否可用**未验证**，由实施计划安排实测并把结论写入文档。
- 安卓推送需要一个 Firebase 项目（免费）的 `google-services.json` 与服务账号；未提供时安卓包没有 Firebase 配置（库仍在包里，但不会启动），推送入口隐藏。带 FCM 的构建也只在用户打开推送之后才注册（决定 P4-u，见 7.3「证书」之后的一条）。
- v0.6.0 不准备任何推送条件（用户决定 3、决定 P4-c）：发布时中继地址为空，App 渠道默认不可用，App 在没有可用中继时隐藏推送入口。第 14 节的验收 1（被杀后 30 秒内收到推送）要等维护者有了 Firebase、Apple 账号和中继之后才能实测，在此之前标「未验证」。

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
- 离线缓存（计划 3 规格澄清 8，按 p4-03 预检 C3 与 Task 3 的评审修正）：
  - 存放：TanStack Query 的持久化缓存写在 AsyncStorage 的一个键 `ovp.queryCache.v1` 里，**不加密**，只留在本机。安卓设 `allowBackup="false"`，并由 App 自己的备份规则（`mobile/plugins/withAndroidDataRules.js`）把它连同服务端列表、偏好排除在云备份和安卓 12 及以上的设备间迁移之外；规则只放行共享偏好，其中又排除安全存储（`SecureStore`）和小组件的共享偏好文件 `expo.modules.widgets.xml`（小组件显示的服务端名称、设备名称和告警标题，同样只留在本机，p4-04 Task 8 `fe302c4`）。iOS 侧未另做处理（AsyncStorage 文件随 iOS 备份走，未验证）。
  - 内容：只存成功的轻量查询（总览、设备详情、设备的探测与最近告警、快照、告警列表与单条告警、需要关注、探测列表、`me`）。**不存**令牌（查询键只含本机的服务端 ID）、**不存**硬件清单（其中有 MAC 和公网 IP，离线时显示需要联网）、指标曲线、探测历史和状态页。总览和设备详情里的 `last_ip`（服务端看到的采集端地址，可能是公网地址）**不落盘**：写盘前清空（控制者决定 P4-m），内存里保留原值；从磁盘恢复的条目显示为空，下次取数后补回。
  - 归属：每条缓存记着取数时的服务端地址、实例 ID 和用户 ID，在数据到达时写上，渲染不会改动它。写盘、恢复时都核对它与该服务端当前登录的用户一致；服务端被退出、移除、换了用户或在同一地址重新安装（实例 ID 变化）时，内存和磁盘里它的缓存都立即清掉。
  - 期限：整体与每一条都最多保留 7 天（`gcTime` 同为 7 天）；App 版本或缓存格式变化时整体作废。读不出、不是合法 JSON 或形状不对的缓存直接丢弃，不写日志。存储值超过约 512K 字符时只保留最新的查询。
- SSE 只在 App 处于前台时保持；进入后台即断开。
- 生物识别：开启后，冷启动与后台超过 5 分钟后返回需要验证。实现方式（决定 P4-h，p4-03 预检 B5、C5、C6、E4；偏离第 2 节原写的「用安全存储的认证选项保护令牌」）：
  - **App 层锁屏遮罩**：根布局在所有页面之上画一层遮罩（`src/security/LockGate.tsx`），与页面在同一帧出现，冷启动时开启了锁的用户看不到一帧数据。遮罩下的页面对读屏隐藏、不接受触摸。令牌**不**加 `requireAuthentication`：SSE 重连、后台刷新和小组件都要在无人操作时读令牌，加了会反复弹验证或直接失败。（通知的「确认」按钮不在后台读令牌，它只打开 App，见第 9 节与决定 P4-s。）代价：遮罩只挡界面，不保护磁盘上的令牌与缓存（缓存规则见下一条）。
  - 验证用系统的生物识别，允许设备密码作为后备；生物识别在开启锁之后被删掉时，用设备密码仍能解锁。设备上既没有生物识别也没有锁屏密码时，锁保持锁定并提示先在系统设置里设置，**不会**因为无法验证而放行。失败、取消、次数过多都只显示原因和「解锁」按钮，不自动反复弹出。
  - 开启需要已录入生物识别并验证一次；关闭也需要验证一次（设备密码可用）。
  - 「锁是否开启」存两份（决定 P4-q）：偏好（AsyncStorage）和安全存储里的副本（`ovp.appLock.v1`）。启动时根布局等两者都读完才绘制；任一份为开启就按开启处理，所以偏好损坏或读不出（读成默认的关闭）不会关掉锁；副本读不出时只看偏好。开关先写副本再写偏好，副本写不进去时设置不变并提示；关闭只在验证成功后进行，并同时清掉两份。早于副本出现时开启的锁，启动时自动补写副本。
    - 读副本最多等 2.5 秒（复评 I-B）：安全存储卡住时不让 App 一直空白，超时后先按偏好决定；之后读到「开启」仍会立即锁定。读取只会把锁打开、不会关掉，关闭只经设置开关。读不出时（例如重启后尚未解锁设备就在后台启动），每次回到前台再读一次。
    - iOS 上副本用 `AFTER_FIRST_UNLOCK`（不是 `ThisDeviceOnly`），钥匙串条目在卸载重装后仍在，也会随 iCloud 恢复带到新设备：重装或恢复后的 App 可能在偏好为关闭时就处于锁定状态（与令牌一致，按 fail closed 处理）；开关显示为开启，验证后可以关掉。恢复到没有设锁屏密码的设备时，要先设好密码才能解锁（P4-o）。安卓卸载会清掉副本。
  - 进入后台立即遮挡（C5）：App 一离开前台（`inactive` 或 `background`）就盖上纯背景，回到前台再按 5 分钟规则决定是否要求验证。这层遮罩由 JS 在收到 `AppState` 变化后才画，系统可能先截图（安卓在 `onPause` 时就截取最近任务缩略图），所以另加原生保护（决定 P4-p）：
    - 只要 App 锁开启（不论当前是否已解锁），就用 `expo-screen-capture` 阻止截屏和录屏：安卓设 `FLAG_SECURE`（最近任务缩略图也是空白），iOS 阻止截屏并在任务切换器里用系统级模糊遮挡（`enableAppSwitcherProtectionAsync(1)`）。关闭锁时一并取消，不影响不用锁的人截屏。模块不可用时忽略，JS 遮罩照常生效。
    - 该模块为截屏监听带来的 `READ_EXTERNAL_STORAGE`、`READ_MEDIA_IMAGES` 两个权限，App 用不到，在两个渠道里都用 `blockedPermissions` 去掉（`pnpm check:manifest` 检查）；`DETECT_SCREEN_CAPTURE` 保留（模块在安卓 14 注册回调时需要，它不读取任何数据）。
    - 真机上的效果（截屏被拒、缩略图空白或模糊）：未验证。
  - 锁定期间遮罩下的页面照常取数和接收实时推送（不显示），但相机释放、不弹相机权限请求、不朗读读屏播报（`useAppObscured`、`announceUnlessLocked`），安卓返回键不改变遮罩下的导航。
  - 防时钟回拨（C6）：离开时同时记下系统时钟（`Date.now`）和单调时钟（`performance.now`，不随系统时间改动）。回来时以下任一情况都要求验证：任一时钟显示离开满 5 分钟；单调时钟倒退，或系统时钟倒退超过 10 秒；系统时钟走过的时间比单调时钟少 10 秒以上（系统时钟被往回拨了）。10 秒的容差用来忽略对时造成的小幅回调。设备一直醒着时，把系统时间往回拨不能延长免验证的时间。
  - **已知缺口（评审 I1）**：`performance.now` 在设备休眠时停走（RN 用 `steady_clock`：安卓 `CLOCK_MONOTONIC`、iOS `CLOCK_UPTIME_RAW`，都不计休眠）。离开期间设备休眠过时，把系统时间拨回到离开后 5 分钟以内、且往回拨的量不超过休眠时长加 10 秒，App 无法与一次短暂离开区分，会不经验证直接打开。前提是对方已经拿着**已解锁**的手机（解锁系统本身需要凭据，或者机主交出了手机、安卓智能解锁等）；能得到的也只是相当于离开不到 5 分钟（锁定超时）的免验证。彻底修复需要原生的计入休眠的时钟（安卓 `SystemClock.elapsedRealtime`、iOS `mach_continuous_time`），列为后续工作。
  - 冷启动时锁定；`ovp://pair` 等链接打开的页面在遮罩下等待，解锁后才能看到和操作（配对确认页本来就要用户点「配对」才发送）。
  - 未验证（无模拟器、真机、Mac）：面容/指纹与设备密码的实际流程、防截屏与任务切换器遮挡在真机上的效果、安全存储副本在真机上的读写、休眠加部分回拨的实际表现（按上面的分析预期会放行）。逐项步骤在 `docs/verification/p4-app.md` 第 17 节。
- 证书：不提供「忽略证书错误」开关。自签或内部 CA 签发证书的服务端，需要用户在系统层安装 CA（文档说明）。iOS 另需在「证书信任设置」里为它打开完全信任。
  - 安卓 7 起，App 只有在网络安全配置里声明才信任用户安装的 CA。原规格写「只信任系统证书库」，这样自托管的服务端在安卓上用不了自己的 CA，所以改为信任用户安装的 CA（决定 P4-t，d2b6985）：`mobile/plugins/withAndroidNetworkSecurity.js` 生成 `res/xml/ovp_network_security_config.xml`，只有一个 `<base-config>`，信任锚是 `system` 和 `user`，没有按域名的规则、证书固定或 `debug-overrides`；是否允许明文 HTTP 仍只由原来的 `usesCleartextTraffic` 决定，没有放宽。`pnpm check:manifest` 核对生成的清单和这个文件。
  - 风险（文档要写明）：这是整部手机的设置，不是按服务端的设置。手机上装的任何 CA，包括企业设备管理装的，都能解密 App 的全部 HTTPS 流量，令牌也在其中；服务端用公共 CA 签发的证书（例如 Let's Encrypt）也一样，因为信任列表对所有服务端都生效。用户只应安装自己掌控的 CA。
  - 插件不覆盖项目里已有的 `networkSecurityConfig`：清单里已有不是本插件写入的值时，`expo prebuild` 报错并给出说明，不悄悄替换（有单元测试）。
  - 在设备上的效果（自签证书能连、明文 HTTP 行为不变）未验证，见 `docs/verification/p4-app.md` 第 29 节。
- FCM 自动初始化（决定 P4-u）：安卓构建把 `firebase_messaging_auto_init_enabled` 设为 `false`（`mobile/plugins/withFcmAutoInitOff.js`）。只有用户在 App 里打开推送，才显式读取 FCM 令牌并向 Google 服务注册；没打开推送的用户，App 不会因为带了 Firebase 而连上 Google 服务。没有 `google-services.json` 的构建（v0.6.0 就是这样，决定 P4-c）没有 Firebase 配置，Firebase 永远不会启动；但 APK 里仍带着 Firebase Messaging 库，因为 `expo-notifications` 总会引入它（合并后的清单见 `docs/verification/p4-app.md` 第 21 节）。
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
- **通知分类**（决定 P4-s，收紧原来的写法）：`fired` 带「查看并确认」按钮（只在至少一个已登录服务端允许该用户确认告警时出现）；`resolved` 无操作。这个按钮**只打开 App**，从不在后台调用确认接口：App 解锁后向服务端取这条告警的真实内容，用户在告警页看清后再确认。原因是中继不鉴权（决定 P4-d），拿到推送令牌的人能伪造推送；如果按钮在后台直接确认，伪造的通知（显示攻击者写的文字）就能用该服务端的手机令牌确认掉另一条真实告警。
- **通知内容**：App 把推送的标题和正文当纯文本显示，不打开其中的链接（决定 P4-d）。
- **小组件**（三种，小/中尺寸）：
  - 状态总览：在线数、离线数、进行中告警数。
  - 设备：选定 1 台（小）或最多 4 台（中）设备的 CPU、内存、磁盘。
  - 告警：最高级别的进行中告警标题与数量。
  - 数据来自 `GET /mobile/summary`（用小组件令牌），App 进入前台和收到推送时刷新；后台刷新由设置「在后台更新小组件」（`Update widgets in the background`）控制，**默认关闭**：打开后系统大约每 15 分钟运行一次后台任务（实际间隔由系统决定）。后台任务只在需要时注册：该开关打开，或严重告警的常驻显示能显示（推送开着、常驻开关开着、已登录的服务端 `push_available` 为真）；两者都不满足时不注册，已有的注册会被注销。小组件显示数据时间；令牌失效时显示「请打开 App 重新登录」。
- **实时活动**（iOS）：出现 `critical` 级别告警时启动，显示服务端名称、告警标题、持续时长（通知内容为「通用」时不显示告警标题和服务端名称）；告警恢复时结束。需要中继与 APNs；条件不具备时该功能不出现。安卓对应为一条常驻通知。
- **本期实现的收窄（计划 4 定）**：中继与服务端本期不支持 Live Activity 推送，实时活动由 App 在进入前台或后台刷新时根据摘要数据启动和结束，而不是由推送远程启动；远程启动留作后续（需中继与接口增量）。中继发送的是 FCM 通知消息，安卓通知没有「确认」按钮（需要改为纯数据消息才能加，留作后续）。

## 10. 网页面板增量

`/account` 新增「手机设备」区块：「添加手机」按钮（弹出配对二维码与 8 位配对码，倒计时 5 分钟，配对成功后自动关闭）；已配对设备列表（名称、平台、App 版本、最近在线、是否已开启推送）；吊销按钮。`/settings/channels` 新增 `app` 渠道类型。

## 11. 构建与发布

- 工作流 `.github/workflows/mobile.yml`：
  - PR：类型检查、Lint、Jest；`expo prebuild` 两种渠道；安卓 `assembleDebug`。
  - 发布（`v*` 标签）：
    - 安卓 `direct`：先在没有机密的作业里构建**未签名**的 release APK（`OVP_ANDROID_UNSIGNED_RELEASE=1`），再由唯一持有密钥库的作业只用 `zipalign` 和 `apksigner` 签名；这个作业不运行 npm、Gradle 或 Expo 代码。签名后 APK 证书的 SHA-256 必须等于仓库里固定的值（`mobile/release-cert.sha256`，决定 P4-a），签名作业用的构建工具文件也按 SHA-256 固定（`mobile/android-build-tools.sha256`，决定 P4-v）。产物 `OmniViewPlus_<version>_android.apk`，其校验和在 `publish` 作业里并入 `SHA256SUMS` 后再签名。固定值全为零时（v0.6.0 在维护者建好密钥库之前就是这样）跳过手机构建并给出警告，服务端和采集端照常发布。
    - iOS `direct`：macOS 运行器上归档，不带推送和时效通知权限（决定 P4-b、P4-r），用 ad hoc 签名带上权限声明并核对，打包为 `OmniViewPlus_<version>_ios_unsigned.ipa`，用户再用自己的 Apple ID 重新签名；与安卓受同一个固定值控制。带推送的 iOS 包只在显式设置 `OVP_IOS_PUSH=1` 时由有付费账号和中继的人自己构建。
    - 两端 `store` 渠道：只构建验证，不上传。
- App 版本号与仓库发布版本一致；安卓 `versionCode` 由版本号计算（`主*10000 + 次*100 + 修订`）。
- 文档（官网「手机 App」栏，中英文）：安卓安装 APK；iOS 自行签名侧载的方法与限制（无原生推送）；从源码构建；配对步骤；推送的工作方式与隐私；自行部署中继。
- 根目录新增 `PRIVACY.md` 并在官网发布：App 不收集分析数据；检查更新只访问 GitHub；推送经中继转发的字段清单及「通用」隐私模式；联系邮箱。

## 12. 维护者前置条件

| 事项 | 没有时的后果 |
|---|---|
| 安卓签名密钥库（存为 GitHub Environment `release` 的机密，不是仓库机密），以及仓库里固定的 APK 证书 `mobile/release-cert.sha256`（决定 P4-a） | 发布不带 App（服务端和采集端照常发布）。要发布可升级的 APK，必须有 |
| 第一次发布之后，把签名作业用的构建工具哈希填进 `mobile/android-build-tools.sha256`（决定 P4-v） | 签名作业每次只打印哈希并警告，不校验 |
| 发布签名密钥（`OVP_RELEASE_SIGNING_KEY`，第 1 期），及其公钥（写进 `internal/ghrelease/pubkey.go`，再由 `pnpm --dir mobile gen:meta` 同步到 `mobile/src/config/meta.ts`）：**每次发布都必须** | 任何版本都发不出去：`release.yml` 先运行 `relsign check`，机密的公钥一半与 `pubkey.go` 里的公钥（现在是全零占位值）不一致就失败，服务端、采集端和 App 都受影响。在此之前 App 的检查更新也只显示发布页链接，不提供安装（失败即关闭） |
| Firebase 项目（`google-services.json` 与服务账号）：**可选**（决定 P4-c、P4-u） | 安卓无原生推送，推送入口隐藏 |
| 一台运行中继的服务器或容器平台：**可选**。项目不运行公共中继，部署方法见 `deploy/RELAY.md` | `app` 渠道不可用，改用 ntfy、Bark 等渠道 |
| Apple 开发者账号（推送密钥、签名）：**可选**，只有显式设置 `OVP_IOS_PUSH=1` 的自建 iOS 包才用得上（决定 P4-r） | iOS 只能侧载，无原生推送、无实时活动 |
| 将来上架：Apple 与 Google Play 开发者账号 | 不影响本期 |

这些步骤只有维护者能做，逐项说明在 `docs/maintainers/mobile.md`，发布前清单在 `docs/verification/v0.6.0-release-notes.md`。

## 13. 测试要求

- 功能开关：两种渠道的快照与清单断言（第 3 节）。
- 接口客户端：用模拟服务器测试令牌注入、401 时清除该服务端登录状态、SSE 重连。
- 更新：版本比较向量；验签通过、签名错误、校验和不符三种情况。
- 服务端：配对码过期、重复使用、错误次数上限；手机令牌与小组件令牌的权限边界；吊销后立即失效；`app` 渠道的隐私模式与失效令牌清理；全部新路由的契约与角色测试。
- 中继：用 `httptest` 模拟 APNs 与 FCM，断言请求头、JWT 声明、载荷；限流；日志中不出现标题与正文。
- Maestro 冒烟（安卓模拟器，CI 中运行）：手动登录 → 总览出现设备 → 打开设备详情 → 打开关于页。

## 14. 验收标准

1. 安卓：安装 APK → 扫码配对 → 30 秒内看到总览；触发一条告警后，App 被系统杀掉的情况下 30 秒内收到推送（需 Firebase 与中继）。**推送这一半未验证**：v0.6.0 不准备中继（决定 3），实测要等维护者具备 Firebase、Apple 账号和中继（`docs/verification/p4-relay.md`、`p4-app.md` 第 22 节）。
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

## 附录 A：实施中的决定（P4-a–P4-v）

第 4 期每个计划开工前，先对照实际代码做一次预检；遇到规格或计划无法照做、或有安全取舍的地方，由维护者做出决定，或按维护者「采纳推荐方案」的长期指示由主控做出决定。原始讨论记录在不入库的工作笔记中，这里逐条概括，作为唯一入库的出处；其他文档引用的 P4-* 编号都以本附录为准。「改动」指本规格中按该决定改写的位置；没有写「改动」的决定只影响计划、实现或文档。

### 开工前的用户决定（2026-12-13）

- **决定 1：版本号。** 第 4 期作为 **v0.6.0** 发布；示例和测试夹具里的版本号统一用 0.6.0，安卓 `versionCode` 为 600。App 只连接 v0.6.0 及以上的服务端（它们带有手机接口），所以不写对旧服务端的回退和「请升级服务端」之类的文案。
- **决定 2：暂不做原生构建。** 维护者本机不装 Android SDK、模拟器，也没有 Mac；本机只验证 JS 层（Jest、类型检查、Lint、只生成原生工程的 `expo prebuild`）以及服务端的 Go 测试和 curl 检查。CI 里的安卓、iOS 构建作业照写并用 actionlint 校验，但没有真正运行过，一律标「未验证」。凡是需要模拟器、真机、Maestro、Gradle 或 Xcode 的步骤，都写进实测清单（`docs/verification/p4-*.md`）由维护者以后实测。改动 §2.1。
- **决定 3：推送的外部条件先都不准备。** 中继、`app` 渠道和推送令牌管理的代码照做，只用本地的假 APNs、FCM 服务测试，从不连接真实服务。v0.6.0 发布时 `PushRelayURL` 为空，`app` 渠道默认不可用，App 在没有可用中继时隐藏推送入口；文档引导用户改用 ntfy、Bark 等自托管渠道或自建中继。验收标准「App 被杀后 30 秒内收到推送」标「未验证」，等维护者有了 Firebase、Apple 账号和中继再实测。改动 §5.3、§14。
- **决定 4：** 其余技术问题按预检的推荐处理，即下面的 P4-a–P4-j。

### 按预检推荐做出的决定

- **P4-a 手机发布物与发布流程。** 仿照第 3 期的 P3-v，仓库里固定期望的 APK 签名证书 SHA-256（`mobile/release-cert.sha256`）。全零时发布跳过手机构建并给出 `::warning::`，服务端和采集端照常发布；设置之后 APK 和 IPA 都是必需的，任一失败发布就保持草稿，APK 的证书必须等于固定值。手机发布物在 `publish` 作业里并入 `SHA256SUMS` 并重新签名，做法与 OpenWrt 文件相同。持有安卓签名密钥的作业不运行 npm、Gradle 等第三方代码。改动 §11、§12。
- **P4-b iOS IPA。** 受 P4-a 的同一个固定值控制。启用后，CI 用不含推送和时效通知权限的配置构建未签名的 IPA 并随发布上传，官网标「未验证」。改动 §11。
- **P4-c 维护者准备的外部条件。** v0.6.0 只需要安卓签名密钥库。推送和小组件的代码都在，没有可用中继或 FCM 时推送入口隐藏；Firebase、中继服务器、Apple 开发者账号以后再说。改动 §5.3、§12。
- **P4-d 中继防滥用。** 中继保持不鉴权、无状态，只靠限流。另外只有管理员能给 `app` 渠道设置自定义中继地址；App 把推送内容当纯文本显示，不打开其中的链接；文档写明剩余风险（拿到某台手机推送令牌的人能经中继给它发通知）。改动 §4.5、§5.2、§9。
- **P4-e 配对码。** 二维码另带一个 128 位随机密钥（`&k=…`，配对请求的 `key`），扫码配对不受「错 5 次作废」影响；8 位数字只用于手动输入，仍按原规则计次作废。App 的二维码解析同步修改。改动 §2.1、§4.3。
- **P4-f 单条告警接口。** 加上 `GET /api/v1/alerts/{id}`，复用存储层已有的查询，补 OpenAPI 条目和契约测试。App 的推送打开和告警详情直接请求单条告警。改动 §2.1。
- **P4-g 设备详情的新数据。** 只加只读的「路由器」区块，有 `wan.*` 等路由器指标时才显示，判断方式与网页的 `hasRouterMetrics` 相同。流量账本通过「在面板中打开」查看。
- **P4-h 生物识别。** 用 App 层的锁屏遮罩，令牌不加系统认证（`requireAuthentication`）；另外进入后台立即遮挡，并防时钟回拨。这是对第 2 节原写法的偏离。改动 §2、§7.3。
- **P4-i Expo SDK 版本。** 开工时查当前最新稳定 SDK：仍是 58 就照计划做；已有 59 及以上且发布超过 4 周，就改用最新版，并先重核计划中的版本表和库事实。实际结论：继续用 SDK 58。改动 §2.1。
- **P4-j 安卓、iOS 运行时。** 见决定 2。iOS 只做 prebuild 并核对 `Info.plist`，其余 iOS 项标「未验证（无 Mac）」。改动 §2.1。

### 实施中追加的决定（主控按推荐做出）

- **P4-k（2026-12-13）中继的错误映射。** APNs 的 `DeviceTokenNotForTopic` 和 FCM 的 `SENDER_ID_MISMATCH` 映射为 `provider_error`，不映射为 `invalid_token`：它们通常说明中继配置有误（主题写错、用了别的 Firebase 项目的服务账号），不是令牌失效；当作 `invalid_token` 的话，一次配置失误就会让所有服务端删掉所有手机的推送令牌。改动 §5.2。
- **P4-l（2026-12-13）SSE 重连。** 服务端返回 200 但内容类型不是 `text/event-stream`（常见于认证代理返回的登录页）时，按可重试的失败处理；连接保持打开满 30 秒（退避上限）之后才把退避计数归零，而不是「连上即归零」，以免代理或出错的事件处理导致每秒重连一次。
- **P4-m（2026-12-14）缓存不存 `last_ip`。** App 的磁盘缓存写盘前清空设备的 `last_ip`（远程采集端的 `last_ip` 通常就是它的公网 IP），内存里保留，下次请求补回；代价是离线时不能按 IP 搜索设备。改动 §7.3。
- **P4-n（2026-12-14）缓存不存探测配置。** 服务端只对 viewer 和只读令牌隐藏多步骤探测的请求头和请求体，operator 和 admin 的手机令牌能拿到明文（可能有 Authorization 等密钥），所以 App 写盘前清空探测的 `params`，内存里保留（App 本来也不显示它）。
- **P4-o（2026-12-14）App 锁 fail closed。** 设备上既没有生物识别也没有锁屏密码时，App 锁保持锁定，直到用户在系统里设置其中一种，不放行；开启 App 锁时设备没有可用的生物识别就拒绝开启。系统要求取消锁屏密码时先输入密码，所以机主不会被永久锁在外面。改动 §7.3。
- **P4-p（2026-12-14）防截屏。** 开启 App 锁时同时用 Expo 官方模块 `expo-screen-capture` 阻止截屏（安卓 `FLAG_SECURE`，iOS 任务切换器遮挡）；关闭 App 锁时不启用。这样多任务缩略图不再取决于 JS 遮罩是否来得及画出。改动 §7.3。
- **P4-q（2026-12-14）App 锁开关存两份。** 「App 锁是否开启」在安全存储里另存一份；偏好损坏或读不出时以更严格的为准，任一份为开启就按开启处理，落实 P4-o 的 fail closed。改动 §7.3。
- **P4-r（2026-12-14）iOS 默认免费签名配置；安卓屏蔽两项权限。** iOS 构建默认不带推送和时效通知权限，只有显式设置 `OVP_IOS_PUSH=1` 才加上，忘了设置时发出去的也是安全的那一种。安卓正式版屏蔽 `SYSTEM_ALERT_WINDOW` 和 `AD_ID`，App 用不到。改动 §11、§12。
- **P4-s（2026-12-14，收紧预检 E4）通知的「确认」只打开 App。** 中继不鉴权（P4-d），能拿到推送令牌的人可以伪造推送；如果通知上的「确认」在后台直接提交，伪造的通知（显示攻击者写的文字）会用对应服务端的手机令牌确认掉另一条真实告警。所以按钮只打开 App，解锁后 App 向服务端取这条告警的真实内容，用户在告警页看清再确认。改动 §7.3、§9。
- **P4-t（2026-12-14）安卓信任用户安装的 CA。** 通过网络安全配置信任用户自己安装的 CA，否则自签或内部 CA 的服务端在安卓 7 及以上用不了；只放开 CA 信任，明文 HTTP 规则不变。文档写明风险：手机上的任何 CA（包括企业设备管理装的）都能解密 App 的流量。改动 §7.3。
- **P4-u（2026-12-14）关闭 Firebase Messaging 自动初始化。** 安卓构建设 `firebase_messaging_auto_init_enabled=false`；只有用户在 App 里打开推送后才注册，没打开推送的用户不会因此连上 Google 服务。改动 §5.3、§7.3。
- **P4-v（2026-12-14）固定签名用的构建工具。** 签名作业用的安卓构建工具（apksigner 及其包装脚本、zipalign、`lib64/libc++.so`）按 SHA-256 固定在 `mobile/android-build-tools.sha256`。全零时发布打印这些文件的哈希并给出 `::warning::`；维护者在第一次发布后填进去，之后签名前用 `sha256sum -c` 校验，不一致就失败。改动 §11、§12。

### 第 4 期终审后的修正（2026-12-14）

终审发现的问题按推荐修正，不另编号；正文已按此改写。

- **`app` 渠道没有可推送的手机时报错。** 选出的用户名下没有任何已注册推送的手机时，发送以不重试的错误失败，面板的「测试」显示原因，告警照常进入 `notify.failed` 和其他渠道；有手机但都被用户自己的级别设置或「安全事件只发管理员」过滤掉时算成功。原来一律算成功，告警会无声地丢失。改动 §4.5。
- **通用推送正文的语言。** 用户在网页面板设为中文（`zh-CN`）时为「有新的告警」，其余情况（包括没有设置、跟随浏览器）为英文 `You have a new alert`。服务端不知道浏览器的语言，英文与面板的回退语言一致，也与同一服务端「完整」推送的英文标题一致。改动 §4.5。
- **中继的 400、413 不重试。** 再发也会被同样拒绝。服务端等中继回答的时间长于中继自己处理一个请求的时间（15 秒），以免服务端先放弃、中继仍然送达、分发器重试后重复推送。改动 §4.5。
- **删除用户时清理 `user_ids`。** 该用户的 ID 从所有 `app` 渠道的 `user_ids` 中移除（与删除用户在同一个事务里），以免 SQLite 复用同一 ID 后，新用户继承别人的推送。移除后 `user_ids` 变空的渠道被停用，因为空表示全部用户。修正前写入的旧配置里已经留下的 ID 不会被清扫。改动 §4.5。
- **`push_available` 按用户计算。** 只有存在一个已启用、`user_ids` 为空或包含该用户、且中继地址可用的 `app` 渠道时才为真。
- **配对码在检查通过后才消耗。** 账户一侧的拒绝（用户已停用或不存在，仍答 `invalid_pair_code`；「必须先改密码」；「手机数已达上限」）都在消耗配对码之前检查，失败不消耗配对码，也不计入输错次数；签发令牌后的步骤失败时，不留下没人持有令牌的手机记录。
- **小组件的后台刷新默认关闭，后台任务按需注册。** expo-widgets 没有接口能查出用户是否放了小组件，所以由偏好 `widgetBackgroundRefresh`（默认关）控制，设置里的名称是「Update widgets in the background」（中文「在后台更新小组件」）。开关打开或严重告警常驻能显示时才注册后台任务，否则注销（包括旧版本给所有安装注册的任务）。用户放了小组件后要自己打开开关，否则小组件只在打开 App 时更新。改动 §9。
- **请求一律拒绝重定向。** App 的所有请求都以 `redirect: 'error'` 发出，令牌不会跟着重定向发往别处；遇到重定向显示 `errors.redirected`（「服务端把请求重定向到了另一个地址」，请用户检查服务端地址）。放在会重定向的代理后面的服务端因此要填最终地址。真机上的报错方式未验证。
- **配对链接要替换另一个用户时先询问。** 扫码和 `ovp://pair` 链接配对成功后，如果同一服务端地址上已登录的是另一个用户，App 先问用户是否替换；选不替换时在服务端吊销这个新会话。服务端连不上时吊销失败，该会话留在网页面板的手机设备列表里，等用户自己吊销。手动输入配对码和密码登录不询问。
- **iOS 不带麦克风用途字符串。** `expo-camera` 以 `microphonePermission: false` 配置，`check:manifest` 核对 iOS 用途字符串恰好是相机和 Face ID。App Store 上传时是否仍报 ITMS-90683 未验证。
