# App 基础（第 4 期计划 2/4）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在 `/mobile` 建立 OmniViewPlus 手机 App 的地基：Expo 工程与两种构建渠道、功能开关表、接口客户端与 SSE 客户端、多服务端与令牌存储、主题与玻璃封装、基础组件库、国际化、添加服务端与登录流程、原生标签栏外壳。完成后可以在安卓模拟器（以及有 Mac 时的 iOS 模拟器）上扫码或手动添加一个服务端并进入带四个标签的主界面。

**Architecture:** 路由文件（`mobile/app`）只做页面编排，全部逻辑放在 `mobile/src` 的小模块里并以纯函数加依赖注入的方式实现，使它们能在 Jest 里脱离原生环境测试。渠道由 `OVP_CHANNEL` 经 `app.config.ts` 写入 `extra.channel`，界面只读 `src/config/features.ts`。每个服务端一条 `HubRecord`（存 AsyncStorage）加一份令牌（存 `expo-secure-store`）；`apiForHub()` 为每个服务端提供带 Bearer 令牌的客户端，401 时立即清除该服务端的登录状态。玻璃效果只在 `src/ui/Glass.tsx` 一处接触 `expo-glass-effect` 与 `expo-blur`。

**Tech Stack:** Expo SDK 58（React Native 0.88.2、React 19.3.0、TypeScript 6.0）、Expo Router 58（`expo-router/native-tabs`）、`expo-glass-effect`、`expo-blur`、`expo-secure-store`、`expo-camera`、`expo-localization`、zustand 5、TanStack Query 5、i18next 27 + react-i18next 18、`openapi-typescript` 7、Jest 30 + `jest-expo` + React Native Testing Library 14、ESLint 9 + `eslint-config-expo`、pnpm 10。

## Global Constraints

- 仓库 `tsix2019/omniviewplus`；许可证 Apache-2.0，源文件不加许可证头。
- 包名：iOS `com.tsix2019.omniviewplus`，安卓 `com.tsix2019.omniviewplus`。
- 构建渠道：环境变量 `OVP_CHANNEL`（`direct` 默认 | `store`）经 `app.config.ts` 写入 `extra.channel`，运行时只读。
- `mobile/src/config/features.ts` 是功能开关的**唯一来源**；界面代码只读 `features.*`，不直接判断渠道。
- `direct` 的安卓清单声明 `REQUEST_INSTALL_PACKAGES`，`store` 不声明。
- 需要开发构建（`expo prebuild` + 原生构建），不支持 Expo Go。不依赖 Expo 账号或 EAS 云构建。
- 不假设有 Apple 开发者账号：所有步骤都能用安卓构建和 iOS 模拟器构建完成；需要 Mac 的步骤会单独标出。
- Node 22 LTS（Expo SDK 58 要求 `^22.13.0`），pnpm 10（本计划固定 `pnpm@10.34.9`）。
- 语言：代码标识符、注释、提交信息用英文；界面文案中英双语（`zh-CN`、`en`），全部走语言包，源码中不出现硬编码中文。
- 提交规范：约定式提交（`feat:`、`fix:`、`docs:`、`test:`、`chore:`）。
- 接口约定（第 1 期规格第 11 节）：前缀 `/api/v1`；错误格式 `{"error": {"code": "not_found", "message": "…"}}`；属性名 snake_case；时间为 Unix 毫秒整数；`proto/openapi.yaml` 是接口的唯一来源。
- 手机令牌 `ovp_mob_<43 字符>` 用 `Authorization: Bearer` 发送；小组件令牌 `ovp_wgt_<43 字符>`。令牌只存安全存储，按服务端分别存放。
- 所有查询缓存键带服务端 ID。
- SSE 只在 App 处于前台时保持；进入后台即断开。
- 证书：只信任系统证书库，App 不提供「忽略证书错误」开关。
- 无障碍：所有可点击元素有无障碍标签；支持动态字体；颜色之外另有图标或文字区分级别。
- 本计划只动 `/mobile`（以及任务 0 按规格要求回写的第 4 期规格第 2 节）；不写 Go 代码，不做数据页面、推送、小组件、检查更新、关于页、CI。

**本计划固定的版本（2026-12-10 从 npm 与官方文档核对）**

| 包 | 版本 | 包 | 版本 |
|---|---|---|---|
| `expo` | `~58.1.2` | `react` | `19.3.0` |
| `react-native` | `0.88.2` | `typescript` | `~6.0.3` |
| `expo-router` | `~58.0.35` | `expo-constants` | `~58.0.16` |
| `expo-glass-effect` | `~58.0.6` | `expo-blur` | `~58.0.6` |
| `expo-secure-store` | `~58.0.4` | `expo-camera` | `~58.0.14` |
| `expo-localization` | `~58.0.5` | `expo-device` | `~58.0.5` |
| `expo-build-properties` | `~58.0.12` | `expo-dev-client` | `~58.0.22` |
| `expo-linking` | `~58.0.17` | `expo-status-bar` | `~58.0.6` |
| `expo-system-ui` | `~58.0.7` | `expo-symbols` | `~58.0.5` |
| `react-native-screens` | `~4.31.0` | `react-native-safe-area-context` | `~5.11.1` |
| `react-native-gesture-handler` | `~3.3.0` | `react-native-reanimated` | `4.7.1` |
| `react-native-worklets` | `0.13.0` | `@react-native-async-storage/async-storage` | `2.2.0` |
| `zustand` | `5.1.0` | `@tanstack/react-query` | `5.108.7` |
| `i18next` | `27.2.11` | `react-i18next` | `18.0.3` |
| `jest` | `30.5.2` | `jest-expo` | `~58.0.16` |
| `@testing-library/react-native` | `14.1.1` | `test-renderer` | `1.3.0` |
| `@react-native/jest-preset` | `0.88.2` | `@types/jest` | `30.0.0` |
| `eslint` | `9.39.5` | `eslint-config-expo` | `~58.0.4` |
| `@types/react` | `~19.3.0` | `@types/node` | `22.20.7` |
| `openapi-typescript`（经 `pnpm dlx`） | `7.13.0` | 其生成时用的 `typescript` | `5.9.3` |

**已核对的库事实（实现时不要凭记忆改写）**

| 事实 | 来源 |
|---|---|
| Expo SDK 58 于 2026-10-15 发布，React Native 0.88，Node 要求 `^22.13.0 \|\| ^24.3.0 \|\| ^26.0.0`；原生标签栏在 SDK 58 转为稳定 | https://expo.dev/changelog/sdk-58 |
| 原生标签栏导入路径为 `expo-router/native-tabs`（SDK 54–57 为 `expo-router/unstable-native-tabs`）；用复合组件 `NativeTabs.Trigger`、`NativeTabs.Trigger.Icon`（属性 `sf`、`md`，都接受字符串或 `{default, selected}`）、`NativeTabs.Trigger.Label`、`NativeTabs.Trigger.Badge`；`NativeTabs` 有 `tintColor`、`minimizeBehavior`（iOS 26+：`automatic`/`never`/`onScrollDown`/`onScrollUp`）；`Trigger` 有 `name`、`hidden`；安卓最多 5 个标签；动态改 `hidden` 会重挂导航器 | https://docs.expo.dev/versions/latest/sdk/router-native-tabs/ 、https://docs.expo.dev/router/advanced/native-tabs/ |
| `Stack` 的选项名：`headerLargeTitleEnabled`、`headerTransparent`、`headerShadowVisible`、`headerTintColor`、`headerTitleStyle`、`headerStyle`、`contentStyle`、`headerShown`、`title` | https://docs.expo.dev/router/advanced/stack/ |
| `expo-glass-effect` 导出 `GlassView`（`glassEffectStyle`: `'regular'`/`'clear'`/`'none'`，`isInteractive`，`tintColor`，`colorScheme`）、`GlassContainer`（`spacing`）、`isLiquidGlassAvailable()`、`isGlassEffectAPIAvailable()`（仅 iOS）；`GlassView` 只在 iOS 26+ 生效，其他平台退化为普通 `View`；`isLiquidGlassAvailable()` 不反映「降低透明度」，需另查 `AccessibilityInfo.isReduceTransparencyEnabled()` | https://docs.expo.dev/versions/latest/sdk/glass-effect/ |
| `expo-blur`：`BlurView` 属性 `intensity`（1–100，默认 50）、`tint`（含 `systemMaterialLight`、`systemMaterialDark` 等）；安卓属性 `blurMethod`（`'none'` 默认 / `'dimezisBlurView'` / `'dimezisBlurViewSdk31Plus'`）、`blurTarget`（指向 `BlurTargetView` 的 ref，安卓做真模糊时必须提供）；圆角要用 `overflow: 'hidden'` | https://docs.expo.dev/versions/latest/sdk/blur-view/ |
| `AccessibilityInfo.isReduceTransparencyEnabled()` 与事件 `reduceTransparencyChanged` 仅 iOS | https://reactnative.dev/docs/accessibilityinfo |
| `expo-secure-store`：`getItemAsync`/`setItemAsync`/`deleteItemAsync(key, options?)`；键只能含字母数字和 `.`、`-`、`_`；选项 `keychainAccessible`（常量 `AFTER_FIRST_UNLOCK` 等）、`requireAuthentication`；值建议小于 2048 字节 | https://docs.expo.dev/versions/latest/sdk/securestore/ |
| `expo-camera`：`<CameraView barcodeScannerSettings={{ barcodeTypes: ['qr'] }} onBarcodeScanned={(r) => …} />`，结果字段 `data: string`、`type: string`；`useCameraPermissions()` 返回 `[permission \| null, requestPermission, getPermission]`；插件选项 `cameraPermission`、`recordAudioAndroid` | https://docs.expo.dev/versions/latest/sdk/camera/ |
| `expo/fetch`：`import { fetch } from 'expo/fetch'`，`response.body.getReader()` 可流式读取；SDK 58 在原生端全局 `fetch` 已是它；`TextDecoder`（Hermes 自带）与 `ReadableStream` 全平台可用 | https://docs.expo.dev/versions/latest/sdk/expo/ |
| `expo/fetch` 长连接的已知问题：流提前取消时可能抛「not in a state that permits close」（#49720），所以取消读取器时必须吞掉异常；不要对流式响应调用 `text()` | https://github.com/expo/expo/issues/49720 、https://github.com/expo/expo/issues/50213 |
| `expo-localization`：`getLocales()` 返回非空数组，元素含 `languageTag`、`languageCode`；插件选项 `supportedLocales` 可分 `ios`/`android` | https://docs.expo.dev/versions/latest/sdk/localization/ |
| `expo-build-properties`：`android.usesCleartextTraffic`（安卓 9 起默认 `false`） | https://docs.expo.dev/versions/latest/sdk/build-properties/ |
| 应用配置：`android.permissions`（加入清单）、`android.blockedPermissions`（从最终清单移除）、`scheme`、`extra`（运行时经 `Constants.expoConfig.extra` 读取） | https://docs.expo.dev/versions/latest/config/app/ |
| 单元测试：SDK 58 需要 Jest 30；`preset: 'jest-expo'`；配合 `@testing-library/react-native` 14 | https://docs.expo.dev/develop/unit-testing/ |
| React Native Testing Library 14：`render`、`fireEvent`、`renderHook`、`act`、`rerender`、`unmount` 全部返回 Promise，必须 `await`；需要同装 `test-renderer`；匹配器（`toBeOnTheScreen`、`toBeDisabled` 等）导入即自动注册 | https://oss.callstack.com/react-native-testing-library/docs/start/migration-v14 |
| i18next 27：`fallbackLng` 默认变为 `false`（必须显式设置）；`initImmediate` 已改名 `initAsync`；`compatibilityJSON` 已移除；搭配 react-i18next 18 | https://www.i18next.com/misc/migration-guide |
| ESLint：SDK 53 起默认 Flat config，`require('eslint-config-expo/flat')` | https://docs.expo.dev/guides/using-eslint/ |
| pnpm：SDK 54 起支持隔离安装；出问题时改用 hoisted。本计划直接用 hoisted（见「规格澄清」） | https://docs.expo.dev/guides/monorepos/ |

---

## 文件结构

本计划创建的全部文件（都在 `mobile/` 下，除非另注）。「任务」列是创建它的任务。

| 文件 | 职责 | 任务 |
|---|---|---|
| `package.json`、`.npmrc`、`tsconfig.json`、`.gitignore` | 工程、脚本、依赖、Jest 配置 | 1 |
| `eslint.config.js` | Lint 规则（含禁止 JSX 里的字面量文案） | 1 |
| `jest.setup.ts` | 全部原生模块的测试替身 | 1 |
| `app.config.ts` | 应用配置；任务 2 加入渠道逻辑 | 1、2 |
| `app/_layout.tsx` | 根布局；任务 14 换成带 Provider 的最终版 | 1、14 |
| `app/index.tsx` | 启动分发；任务 14 换成最终版 | 1、14 |
| `src/config/features.ts` | 渠道与功能开关表（唯一来源） | 2 |
| `scripts/check-manifest.mjs` | 两种渠道各 prebuild 一次并检查安卓清单 | 2 |
| `scripts/gen-api.mjs` | 由 `../proto/openapi.yaml` 生成 `src/api/schema.d.ts`，`--check` 校验未过期 | 3 |
| `src/api/schema.d.ts` | 生成的接口类型（入库） | 3 |
| `src/api/types.ts` | 常用 schema 的别名 | 3 |
| `src/api/errors.ts` | `ApiError` | 4 |
| `src/api/errorKey.ts` | 错误 → 语言包键 | 4 |
| `src/api/client.ts` | fetch 封装：基地址、Bearer、超时、错误映射、401 回调 | 4 |
| `src/api/mobileAuth.ts` | 配对、登录、退出三个接口与响应解析 | 4 |
| `src/api/sse.ts` | SSE 文本解析器 | 5 |
| `src/api/stream.ts` | 带重连的 SSE 连接 | 5 |
| `src/api/sseTransport.ts` | 基于 `expo/fetch` 的默认传输 | 5 |
| `src/stores/secureTokens.ts` | 令牌在安全存储中的读写 | 6 |
| `src/stores/hubs.ts` | 多服务端列表、当前选择、令牌缓存 | 6 |
| `src/stores/prefs.ts` | 非机密偏好（外观、语言） | 6 |
| `src/stores/hydration.ts` | `useStoresHydrated()` | 6 |
| `src/api/query.ts` | `queryClient`、`hubQueryKey()` | 7 |
| `src/api/session.ts` | `apiForHub()`、`publicApi()`、`useApi()`；服务端被移除或退出时清缓存 | 7 |
| `src/api/useHubStream.ts` | 前台才连接的 SSE Hook | 7 |
| `src/i18n/zh-CN.json`、`src/i18n/en.json`、`src/i18n/index.ts` | 语言包与初始化 | 8 |
| `src/theme/tokens.ts`、`src/theme/ThemeProvider.tsx` | 颜色、间距、圆角、字体；深浅色 | 9 |
| `src/test/render.tsx` | 测试用 `renderWithProviders()` | 9 |
| `src/ui/Glass.tsx` | 玻璃封装（唯一接触玻璃与模糊模块的地方） | 10 |
| `src/ui/AppText.tsx`、`Screen.tsx`、`Card.tsx`、`Button.tsx`、`TextField.tsx`、`ListRow.tsx`、`StatTile.tsx` | 基础组件（一） | 11 |
| `src/ui/SegmentedControl.tsx`、`Banner.tsx`、`EmptyState.tsx`、`ErrorState.tsx`、`Skeleton.tsx`、`StatusDot.tsx`、`SeverityBadge.tsx`、`index.ts` | 基础组件（二）与统一出口 | 12 |
| `src/connect/url.ts`、`pairingUri.ts`、`device.ts`、`actions.ts`、`errors.ts` | 添加服务端的纯逻辑 | 13 |
| `src/navigation/routes.ts`、`stackColors.ts` | 路由名常量与启动分发规则、导航栏配色 | 14 |
| `app/_layout.tsx`、`app/index.tsx`（最终版） | 根布局（Provider、语言、主题）、启动分发 | 14 |
| `app/pair.tsx` | `ovp://pair?...` 深链入口 | 14 |
| `app/connect/_layout.tsx`、`app/connect/index.tsx` | 添加服务端的栈与首页路由 | 14 |
| `src/screens/connect/ConnectHome.tsx` | 添加服务端首页 | 14 |
| `src/connect/InsecureConfirm.tsx` | 明文传输警告与确认勾选 | 15 |
| `src/screens/connect/ScanScreen.tsx`、`ManualScreen.tsx`、`PairScreen.tsx` | 扫码、手动输入、配对确认三个页面 | 15 |
| `app/connect/scan.tsx`、`manual.tsx`、`pair.tsx` | 上面三个页面的路由文件（只做转出） | 15 |
| `src/navigation/tabs.ts`、`TabStack.tsx` | 标签定义表、标签内的栈 | 16 |
| `app/(tabs)/_layout.tsx` | 原生标签栏 | 16 |
| `app/(tabs)/overview/`、`alerts/`、`attention/`、`settings/` 下各一个 `_layout.tsx` 与 `index.tsx` | 四个标签的栈与占位页路由 | 16 |
| `src/screens/tabs/OverviewPlaceholder.tsx`、`AlertsPlaceholder.tsx`、`AttentionPlaceholder.tsx`、`SettingsPlaceholder.tsx` | 四个占位页（真实的 `EmptyState`；总览另显示实时连接状态） | 16 |

测试文件放在被测模块旁的 `__tests__/` 目录。路由文件（`app/`）只转出 `src/screens/` 里的页面组件，页面测试放在 `src/screens/**/__tests__/`，`app/` 里不放测试。

所有命令默认在 `mobile/` 目录下执行；`git` 命令在仓库根目录执行。

---

### Task 0: 复核前提

本任务不写产品代码，只确认环境与上游接口，并按第 4 期规格开头的要求把核对结论回写到规格第 2 节。任何一步的结果与「期望」不符，都**停下来报告**，不要自行改用别的版本。

**Files:**
- Modify: `docs/superpowers/specs/2026-12-10-phase-4-mobile-spec.md`（只在第 2 节末尾追加一个小节）

**Interfaces:**
- Consumes: 第 4 期计划 1 已合并的服务端（`proto/openapi.yaml` 含手机接口；`ovp-hub` 可运行）。
- Produces: 一个在本机 4399 端口运行、已创建管理员的开发服务端；确认过的工具链版本。后续任务的手工验证都用它。

- [ ] **Step 1: 确认服务端的手机接口已存在**

在仓库根目录运行：

```bash
grep -n "/api/v1/mobile/pair/complete:\|/api/v1/mobile/login:\|/api/v1/mobile/self:\|/api/v1/stream:\|/api/v1/me:" proto/openapi.yaml
```

Expected: 5 行输出，每个路径各一行。缺少 `/api/v1/mobile/*` 说明第 4 期计划 1 还没合并，停止。

- [ ] **Step 2: 记录配对与登录接口的实际形状**

```bash
grep -n -A 40 "/api/v1/mobile/pair/complete:" proto/openapi.yaml
grep -n -A 40 "/api/v1/mobile/login:" proto/openapi.yaml
```

对照下面这张表。表中内容取自第 4 期计划 1（`docs/superpowers/plans/2026-12-10-p4-01-hub-mobile-relay.md`）的 OpenAPI 增量与「给 App 计划的接口摘要」：

| 项 | 第 4 期计划 1 的定义（本计划按此实现） |
|---|---|
| 配对请求体 `MobilePairCompleteRequest` | `{code, name (1–64), platform: ios\|android, app_version? (≤32)}`，`additionalProperties: false` |
| 登录请求体 `MobileLoginRequest` | `{username, password, totp?, name, platform, app_version?}`，`additionalProperties: false`；`totp` 也可填恢复码 |
| 配对码 | 8 位**数字**（`MobilePairStart.code` 的 pattern `^[0-9]{8}$`）；服务端忽略空格与连字符；二维码 `ovp://pair?u=<URL 编码的地址>&c=<8 位数字>` |
| 成功响应 `MobileSession` | `{token, widget_token, device_id, user, hub}`；`token` 匹配 `^ovp_mob_[A-Za-z0-9_-]{43}$`，`widget_token` 匹配 `^ovp_wgt_[A-Za-z0-9_-]{43}$`；`device_id` 为整数 |
| `user`（`MobileUser`） | `{id, username, role: viewer\|operator\|admin}` |
| `hub`（`MobileHubInfo`） | `{id, name, version, push_available}`；`id` 是 32 位十六进制字符串（推送 `data.hub` 与它相同）；`name` 是 `public_url` 的主机名，没有时为本机主机名，再没有时为 `OmniViewPlus` |
| 配对错误码 | 400 `bad_request`；401 `invalid_pair_code`（错误、过期、已用或因 5 次输错作废）；403 `password_change_required`；409 `too_many_devices`（该用户已有 20 台手机）、`setup_required`；429 `rate_limited`（带 `Retry-After`） |
| 登录错误码 | 400 `bad_request`；401 `invalid_credentials`、`totp_required`、`invalid_totp`；403 `password_login_disabled`（密码登录仅限管理员）、`password_change_required`；409 `too_many_devices`、`setup_required`；429 `locked`（带 `Retry-After`） |

`parseMobileSession`（任务 4）读取 `token`、`widget_token`、`user.{id,username,role}`、`hub.{id,name,version}`；`device_id` 与 `hub.push_available` 本计划不使用，被宽松忽略（第 4 期计划 4 需要推送状态时从 `PUT /api/v1/mobile/push` 的 `MobilePushStatus` 取）。实际 `proto/openapi.yaml` 与上表有任何不符时停止并报告：请求体字段对应任务 4 的 `src/api/mobileAuth.ts`，错误码对应任务 13 的 `src/connect/errors.ts`，配对码格式对应任务 13 的 `normalizePairCode`。

- [ ] **Step 3: 确认 Node 与 pnpm**

```bash
node -v
corepack enable
corepack prepare pnpm@10.34.9 --activate
pnpm -v
```

Expected: `node -v` 输出 `v22.13.0` 或更高的 22.x；`pnpm -v` 输出 `10.34.9`。Node 是 24.x（≥24.3）也能工作，但项目约定是 22 LTS，CI 以 22 为准。

- [ ] **Step 4: 确认 Expo SDK 仍是 58**

```bash
npm view expo dist-tags.latest
npm view expo@58.1.2 version
```

Expected: 第一条输出以 `58.` 开头；第二条输出 `58.1.2`。如果最新版已经是 59 或更高，停止并报告：本计划的版本表与 API 结论只对 SDK 58 核对过。

- [ ] **Step 5: 确认原生工具链**

安卓（Windows、macOS、Linux 都可以）：

```bash
java -version
adb --version
```

Expected: JDK 17；`adb` 能运行。还需要一个 API 31 以上的安卓模拟器（Android Studio → Device Manager）。

iOS（**只有 Mac 能做**，没有 Mac 时跳过，本计划所有 iOS 步骤都会标注）：

```bash
xcodebuild -version
```

Expected: Xcode 27 或 SDK 58 更新日志要求的版本（SDK 58 用 iOS 27 SDK 构建）。iOS 模拟器构建不需要 Apple 开发者账号。

- [ ] **Step 6: 启动本地服务端并创建管理员**

在仓库根目录另开一个终端：

```bash
go run -tags nowebui ./hub/cmd/ovp-hub serve --data-dir ./.dev-data --listen :4399
```

再开一个终端：

```bash
curl -s http://localhost:4399/healthz
curl -s -X POST http://localhost:4399/api/v1/setup -H "Content-Type: application/json" -d '{"username":"admin","password":"dev-password-123"}'
```

Expected: 第一条输出 `{"status":"ok"}`；第二条输出一个含 `"username":"admin"` 的用户对象（数据目录里已有用户时输出 `already_initialized`，也可以）。`.dev-data/` 不要提交。

模拟器访问这台服务端的地址：安卓模拟器用 `http://10.0.2.2:4399`，iOS 模拟器用 `http://localhost:4399`，真机用电脑的局域网 IP。

- [ ] **Step 7: 用 curl 走通一次手机登录**

```bash
curl -s -X POST http://localhost:4399/api/v1/mobile/login -H "Content-Type: application/json" -d '{"username":"admin","password":"dev-password-123","name":"curl","platform":"android","app_version":"0.0.0"}'
```

Expected: JSON 中含 `"token":"ovp_mob_`、`"widget_token":"ovp_wgt_`、`"user"`、`"hub"`。把 `hub` 对象的字段名与 Step 2 的表核对一次。

- [ ] **Step 8: 把核对结论回写到规格第 2 节**

第 4 期规格要求每份计划的第一个任务这样做。在 `docs/superpowers/specs/2026-12-10-phase-4-mobile-spec.md` 第 2 节末尾（「需要开发构建…」那一段之后、第 3 节标题之前）追加：

```markdown
### 2.1 开工核对结论（计划 2，Expo SDK 58）

- SDK：Expo 58（React Native 0.88.2、React 19.3.0、TypeScript 6.0），Node `^22.13.0`，Jest 30。
- 原生标签栏已稳定，导入路径 `expo-router/native-tabs`，用 `NativeTabs.Trigger` 及其 `.Icon`（`sf`、`md`）、`.Label`、`.Badge`。
- `expo-glass-effect`：`GlassView`、`GlassContainer`、`isLiquidGlassAvailable()`、`isGlassEffectAPIAvailable()`；「降低透明度」要另用 `AccessibilityInfo.isReduceTransparencyEnabled()` 判断（仅 iOS）。
- `expo-blur` 的安卓模糊自 SDK 55 起稳定，需要 `BlurTargetView` 与 `blurMethod="dimezisBlurViewSdk31Plus"`。
- 实时：采用 `expo/fetch` 流式读取（SDK 58 原生端的全局 `fetch` 即是它），未引入 `react-native-sse`。
- 路由：总览位于 `/overview`（`app/(tabs)/overview/`），因为 `app/index.tsx` 与 `app/(tabs)/index.tsx` 会争用同一路径 `/`；每个标签是一个目录，内含自己的栈以获得原生大标题头部。
- 包管理：`/mobile` 是独立的 pnpm 工程（`node-linker=hoisted`），接口类型由 `mobile/scripts/gen-api.mjs` 生成。
```

- [ ] **Step 9: Commit**

```bash
git add docs/superpowers/specs/2026-12-10-phase-4-mobile-spec.md
git commit -m "docs: record verified Expo SDK 58 facts in the phase 4 spec"
```

---

### Task 1: 工程骨架与工具链

建立 `/mobile`：依赖、TypeScript 严格模式、Jest、ESLint、全部原生模块的测试替身、基础的 `app.config.ts`（先不含渠道逻辑）和能启动的最小路由。

**Files:**
- Create: `mobile/package.json`、`mobile/.npmrc`、`mobile/tsconfig.json`、`mobile/.gitignore`、`mobile/eslint.config.js`、`mobile/jest.setup.ts`、`mobile/app.config.ts`、`mobile/app/_layout.tsx`、`mobile/app/index.tsx`
- Test: `mobile/src/config/__tests__/appConfig.test.ts`

**Interfaces:**
- Consumes: 无。
- Produces:
  - 脚本：`pnpm typecheck`、`pnpm lint`、`pnpm test`（后续任务追加 `gen:api`、`check:api`、`check:manifest`）。
  - 路径别名 `@/…` → `mobile/src/…`（TypeScript、Metro、Jest 三处一致）。
  - `app.config.ts` 默认导出 `({ config }: ConfigContext) => ExpoConfig`。
  - `jest.setup.ts` 为这些模块提供替身，后续任务的测试直接依赖它们：
    - `@react-native-async-storage/async-storage`：官方内存替身。
    - `expo-secure-store`：内存实现的 `getItemAsync`/`setItemAsync`/`deleteItemAsync`，常量 `AFTER_FIRST_UNLOCK`，外加测试专用的 `__reset()`。
    - `expo-constants`：`default.expoConfig = { name: 'OmniViewPlus', version: '0.0.0-test', extra: { channel: 'direct' } }`。
    - `expo-localization`：`getLocales()` 返回 `[{ languageTag: 'en-US', languageCode: 'en' }]`（`jest.fn`，可改返回值）。
    - `expo-device`：`modelName: 'Test Phone'`、`deviceName: 'Test Device'`。
    - `expo-glass-effect`：`GlassView`、`GlassContainer` 渲染为 `View`；`isLiquidGlassAvailable`、`isGlassEffectAPIAvailable` 是返回 `false` 的 `jest.fn`。
    - `expo-blur`：`BlurView`、`BlurTargetView` 渲染为 `View`。
    - `expo-camera`：`CameraView` 渲染为 `testID="camera-view"` 的 `View` 并透传全部属性；`useCameraPermissions` 是返回 `[{ granted: true, canAskAgain: true, status: 'granted' }, jest.fn(), jest.fn()]` 的 `jest.fn`。
    - `expo/fetch`：`fetch` 是 `jest.fn`。

- [ ] **Step 1: 写 `package.json`**

创建 `mobile/package.json`：

```json
{
  "name": "omniviewplus-mobile",
  "version": "0.0.0",
  "private": true,
  "main": "expo-router/entry",
  "packageManager": "pnpm@10.34.9",
  "engines": {
    "node": ">=22.13.0"
  },
  "scripts": {
    "start": "expo start --dev-client",
    "android": "expo run:android",
    "ios": "expo run:ios",
    "typecheck": "tsc --noEmit",
    "lint": "eslint .",
    "test": "jest"
  },
  "dependencies": {
    "@react-native-async-storage/async-storage": "2.2.0",
    "@tanstack/react-query": "5.108.7",
    "expo": "~58.1.2",
    "expo-blur": "~58.0.6",
    "expo-build-properties": "~58.0.12",
    "expo-camera": "~58.0.14",
    "expo-constants": "~58.0.16",
    "expo-dev-client": "~58.0.22",
    "expo-device": "~58.0.5",
    "expo-glass-effect": "~58.0.6",
    "expo-linking": "~58.0.17",
    "expo-localization": "~58.0.5",
    "expo-router": "~58.0.35",
    "expo-secure-store": "~58.0.4",
    "expo-status-bar": "~58.0.6",
    "expo-symbols": "~58.0.5",
    "expo-system-ui": "~58.0.7",
    "i18next": "27.2.11",
    "react": "19.3.0",
    "react-i18next": "18.0.3",
    "react-native": "0.88.2",
    "react-native-gesture-handler": "~3.3.0",
    "react-native-reanimated": "4.7.1",
    "react-native-safe-area-context": "~5.11.1",
    "react-native-screens": "~4.31.0",
    "react-native-worklets": "0.13.0",
    "zustand": "5.1.0"
  },
  "devDependencies": {
    "@react-native/jest-preset": "0.88.2",
    "@testing-library/react-native": "14.1.1",
    "@types/jest": "30.0.0",
    "@types/node": "22.20.7",
    "@types/react": "~19.3.0",
    "eslint": "9.39.5",
    "eslint-config-expo": "~58.0.4",
    "jest": "30.5.2",
    "jest-expo": "~58.0.16",
    "test-renderer": "1.3.0",
    "typescript": "~6.0.3"
  },
  "jest": {
    "preset": "jest-expo",
    "setupFilesAfterEnv": [
      "<rootDir>/jest.setup.ts"
    ],
    "moduleNameMapper": {
      "^@/(.*)$": "<rootDir>/src/$1"
    },
    "testPathIgnorePatterns": [
      "/node_modules/",
      "<rootDir>/android/",
      "<rootDir>/ios/"
    ],
    "modulePathIgnorePatterns": [
      "<rootDir>/android/",
      "<rootDir>/ios/"
    ],
    "clearMocks": true
  }
}
```

- [ ] **Step 2: 写 `.npmrc`、`tsconfig.json`、`.gitignore`**

创建 `mobile/.npmrc`：

```ini
node-linker=hoisted
```

创建 `mobile/tsconfig.json`：

```json
{
  "extends": "expo/tsconfig.base",
  "compilerOptions": {
    "strict": true,
    "resolveJsonModule": true,
    "types": ["jest", "node"],
    "paths": {
      "@/*": ["./src/*"]
    }
  },
  "include": ["**/*.ts", "**/*.tsx", ".expo/types/**/*.ts", "expo-env.d.ts"],
  "exclude": ["node_modules", "android", "ios"]
}
```

创建 `mobile/.gitignore`：

```gitignore
node_modules/
.expo/
android/
ios/
dist/
coverage/
expo-env.d.ts
*.tsbuildinfo
```

`android/` 与 `ios/` 由 `expo prebuild` 生成，不入库。

- [ ] **Step 3: 安装依赖并让 Expo 核对版本**

Run:

```bash
pnpm install
npx expo install --check
```

Expected: `pnpm install` 成功并生成 `pnpm-lock.yaml`（可能有 `react-dom`、`react-native-web`、`@expo/ui` 等可选 peer 的警告，忽略）；第二条输出 `Dependencies are up to date`。如果它列出某个包「should be updated」，说明 SDK 58 出了补丁版本：按它给出的版本号修改 `package.json` 里对应的那一行，重新 `pnpm install`，并在提交说明里记下改了哪个包。

- [ ] **Step 4: 写 ESLint 配置**

创建 `mobile/eslint.config.js`：

```js
const { defineConfig } = require('eslint/config');
const expoConfig = require('eslint-config-expo/flat');

module.exports = defineConfig([
  expoConfig,
  {
    ignores: ['node_modules/*', 'android/*', 'ios/*', '.expo/*', 'dist/*', 'coverage/*', 'src/api/schema.d.ts'],
  },
  {
    // User-visible text must come from the language packs.
    files: ['app/**/*.tsx', 'src/**/*.tsx'],
    ignores: ['**/__tests__/**', 'src/test/**'],
    rules: {
      'react/jsx-no-literals': ['error', { noStrings: false, ignoreProps: true }],
    },
  },
  {
    files: ['jest.setup.ts', '**/__tests__/**'],
    rules: {
      '@typescript-eslint/no-require-imports': 'off',
    },
  },
]);
```

- [ ] **Step 5: 写测试替身**

创建 `mobile/jest.setup.ts`：

```ts
// Test doubles for every native module the app uses. Tests rely on these
// shapes; change them only together with the tests that use them.

jest.mock('@react-native-async-storage/async-storage', () =>
  require('@react-native-async-storage/async-storage/jest/async-storage-mock'),
);

jest.mock('expo-secure-store', () => {
  const mem = new Map<string, string>();
  return {
    AFTER_FIRST_UNLOCK: 'AFTER_FIRST_UNLOCK',
    WHEN_UNLOCKED: 'WHEN_UNLOCKED',
    getItemAsync: jest.fn(async (key: string) => mem.get(key) ?? null),
    setItemAsync: jest.fn(async (key: string, value: string) => {
      mem.set(key, value);
    }),
    deleteItemAsync: jest.fn(async (key: string) => {
      mem.delete(key);
    }),
    __reset: () => mem.clear(),
  };
});

jest.mock('expo-constants', () => ({
  __esModule: true,
  default: {
    expoConfig: { name: 'OmniViewPlus', version: '0.0.0-test', extra: { channel: 'direct' } },
  },
}));

jest.mock('expo-localization', () => ({
  getLocales: jest.fn(() => [{ languageTag: 'en-US', languageCode: 'en' }]),
}));

jest.mock('expo-device', () => ({
  modelName: 'Test Phone',
  deviceName: 'Test Device',
}));

jest.mock('expo-glass-effect', () => {
  const React = require('react');
  const { View } = require('react-native');
  return {
    GlassView: (props: Record<string, unknown>) => React.createElement(View, props),
    GlassContainer: (props: Record<string, unknown>) => React.createElement(View, props),
    isLiquidGlassAvailable: jest.fn(() => false),
    isGlassEffectAPIAvailable: jest.fn(() => false),
  };
});

jest.mock('expo-blur', () => {
  const React = require('react');
  const { View } = require('react-native');
  return {
    BlurView: (props: Record<string, unknown>) => React.createElement(View, props),
    BlurTargetView: (props: Record<string, unknown>) => React.createElement(View, props),
  };
});

jest.mock('expo-camera', () => {
  const React = require('react');
  const { View } = require('react-native');
  return {
    CameraView: (props: Record<string, unknown>) =>
      React.createElement(View, { testID: 'camera-view', ...props }),
    useCameraPermissions: jest.fn(() => [
      { granted: true, canAskAgain: true, status: 'granted' },
      jest.fn(),
      jest.fn(),
    ]),
  };
});

jest.mock('expo/fetch', () => ({
  fetch: jest.fn(),
}));
```

- [ ] **Step 6: 写失败的测试**

创建 `mobile/src/config/__tests__/appConfig.test.ts`：

```ts
import type { ExpoConfig } from 'expo/config';

import createConfig from '../../../app.config';

function load(env: Record<string, string | undefined> = {}): ExpoConfig {
  const saved: Record<string, string | undefined> = {};
  for (const [key, value] of Object.entries(env)) {
    saved[key] = process.env[key];
    if (value === undefined) delete process.env[key];
    else process.env[key] = value;
  }
  try {
    return createConfig({ config: { name: '', slug: '' } } as never);
  } finally {
    for (const [key, value] of Object.entries(saved)) {
      if (value === undefined) delete process.env[key];
      else process.env[key] = value;
    }
  }
}

describe('app.config', () => {
  it('uses the project identifiers', () => {
    const config = load();
    expect(config.name).toBe('OmniViewPlus');
    expect(config.slug).toBe('omniviewplus');
    expect(config.scheme).toBe('ovp');
    expect(config.ios?.bundleIdentifier).toBe('com.tsix2019.omniviewplus');
    expect(config.android?.package).toBe('com.tsix2019.omniviewplus');
    expect(config.userInterfaceStyle).toBe('automatic');
  });

  it('takes the version from OVP_VERSION', () => {
    expect(load({ OVP_VERSION: undefined }).version).toBe('0.0.0');
    expect(load({ OVP_VERSION: '1.2.3' }).version).toBe('1.2.3');
  });

  it('registers the config plugins the app depends on', () => {
    const names = (load().plugins ?? []).map((p) => (Array.isArray(p) ? p[0] : p));
    expect(names).toEqual(
      expect.arrayContaining([
        'expo-router',
        'expo-secure-store',
        'expo-camera',
        'expo-localization',
        'expo-build-properties',
      ]),
    );
  });

  it('allows plain http hubs on both platforms', () => {
    const config = load();
    const build = (config.plugins ?? []).find((p) => Array.isArray(p) && p[0] === 'expo-build-properties');
    expect(build).toEqual(['expo-build-properties', { android: { usesCleartextTraffic: true } }]);
    expect(config.ios?.infoPlist?.NSAppTransportSecurity).toEqual({ NSAllowsArbitraryLoads: true });
  });
});
```

- [ ] **Step 7: 运行测试，确认失败**

Run: `pnpm exec jest src/config/__tests__/appConfig.test.ts`

Expected: FAIL，报 `Cannot find module '../../../app.config' from 'src/config/__tests__/appConfig.test.ts'`。

- [ ] **Step 8: 写 `app.config.ts`**

创建 `mobile/app.config.ts`：

```ts
import type { ConfigContext, ExpoConfig } from 'expo/config';

const APP_ID = 'com.tsix2019.omniviewplus';

export default ({ config }: ConfigContext): ExpoConfig => ({
  ...config,
  name: 'OmniViewPlus',
  slug: 'omniviewplus',
  version: process.env.OVP_VERSION ?? '0.0.0',
  scheme: 'ovp',
  orientation: 'default',
  userInterfaceStyle: 'automatic',
  platforms: ['ios', 'android'],
  ios: {
    bundleIdentifier: APP_ID,
    supportsTablet: true,
    infoPlist: {
      // Self-hosted hubs are often reached over plain http on a LAN. The app
      // warns and asks for confirmation before using such an address.
      NSAppTransportSecurity: { NSAllowsArbitraryLoads: true },
      ITSAppUsesNonExemptEncryption: false,
    },
  },
  android: {
    package: APP_ID,
  },
  plugins: [
    'expo-router',
    'expo-secure-store',
    [
      'expo-camera',
      {
        cameraPermission: 'Allow $(PRODUCT_NAME) to use the camera to scan the pairing QR code.',
        recordAudioAndroid: false,
      },
    ],
    ['expo-localization', { supportedLocales: { ios: ['en', 'zh-Hans'], android: ['en', 'zh-CN'] } }],
    ['expo-build-properties', { android: { usesCleartextTraffic: true } }],
  ],
  extra: {},
});
```

- [ ] **Step 9: 运行测试，确认通过**

Run: `pnpm exec jest src/config/__tests__/appConfig.test.ts`

Expected: PASS，4 个用例通过。

- [ ] **Step 10: 写最小路由**

创建 `mobile/app/_layout.tsx`：

```tsx
import { Stack } from 'expo-router';

export default function RootLayout() {
  return <Stack screenOptions={{ headerShown: false }} />;
}
```

创建 `mobile/app/index.tsx`：

```tsx
import { View } from 'react-native';

export default function Index() {
  return <View style={{ flex: 1 }} />;
}
```

（任务 14 会把这两个文件换成最终版本。）

- [ ] **Step 11: 类型检查与 Lint**

Run:

```bash
pnpm typecheck
pnpm lint
```

Expected: 两条命令都无输出错误、退出码 0。

- [ ] **Step 12: 确认 prebuild 能生成原生工程**

Run: `npx expo prebuild --platform android --clean --no-install`

Expected: 输出以 `Finished prebuild` 结束，生成 `mobile/android/`（已被 `.gitignore` 忽略）。`mobile/android/app/src/main/AndroidManifest.xml` 里有 `package` 或 `namespace` 为 `com.tsix2019.omniviewplus` 的应用，且含 `android.permission.CAMERA`。

有 Mac 时再运行 `npx expo prebuild --platform ios --clean --no-install`，期望同样以 `Finished prebuild` 结束。没有 Mac 时跳过。

- [ ] **Step 13: Commit**

```bash
git add mobile/package.json mobile/pnpm-lock.yaml mobile/.npmrc mobile/tsconfig.json mobile/.gitignore mobile/eslint.config.js mobile/jest.setup.ts mobile/app.config.ts mobile/app mobile/src/config/__tests__/appConfig.test.ts
git commit -m "feat(mobile): scaffold the Expo SDK 58 project with strict TypeScript, Jest and ESLint"
```

---

### Task 2: 构建渠道与功能开关

`OVP_CHANNEL` → `extra.channel` 与安卓权限；`src/config/features.ts` 是界面读取功能开关的唯一位置；一个脚本对两种渠道各 prebuild 一次并检查清单。

**Files:**
- Modify: `mobile/app.config.ts`（整个文件替换）
- Modify: `mobile/package.json`（`scripts` 增加一行）
- Create: `mobile/src/config/features.ts`、`mobile/scripts/check-manifest.mjs`
- Test: `mobile/src/config/__tests__/channel.test.ts`、`mobile/src/config/__tests__/features.test.ts`

**Interfaces:**
- Consumes: 任务 1 的 `app.config.ts`（默认导出 `({ config }: ConfigContext) => ExpoConfig`）；`jest.setup.ts` 里 `expo-constants` 的替身（`extra.channel` 为 `'direct'`）。
- Produces:
  - `app.config.ts` 追加具名导出 `resolveChannel(raw: string | undefined): 'direct' | 'store'`（未设置或空串 → `'direct'`；其他非法值抛错）。配置里 `extra.channel` 为渠道名；`direct` 时 `android.permissions` 含 `android.permission.REQUEST_INSTALL_PACKAGES`，`store` 时该权限出现在 `android.blockedPermissions`。
  - `src/config/features.ts`：

    ```ts
    export type Channel = 'direct' | 'store';
    export interface Features {
      inAppUpdate: boolean;
      donateLinks: boolean;
      contactAuthor: boolean;
      push: boolean;
      widgets: boolean;
    }
    export function featuresFor(c: Channel): Features;
    export const channel: Channel;     // from Constants.expoConfig.extra.channel
    export const features: Features;   // featuresFor(channel)
    ```
  - 脚本 `pnpm check:manifest`。

- [ ] **Step 1: 写失败的测试（渠道配置）**

创建 `mobile/src/config/__tests__/channel.test.ts`：

```ts
import type { ExpoConfig } from 'expo/config';

import createConfig, { resolveChannel } from '../../../app.config';

const INSTALL = 'android.permission.REQUEST_INSTALL_PACKAGES';

function load(channel: string | undefined): ExpoConfig {
  const saved = process.env.OVP_CHANNEL;
  if (channel === undefined) delete process.env.OVP_CHANNEL;
  else process.env.OVP_CHANNEL = channel;
  try {
    return createConfig({ config: { name: '', slug: '' } } as never);
  } finally {
    if (saved === undefined) delete process.env.OVP_CHANNEL;
    else process.env.OVP_CHANNEL = saved;
  }
}

describe('resolveChannel', () => {
  it('defaults to direct', () => {
    expect(resolveChannel(undefined)).toBe('direct');
    expect(resolveChannel('')).toBe('direct');
    expect(resolveChannel('direct')).toBe('direct');
  });

  it('accepts store', () => {
    expect(resolveChannel('store')).toBe('store');
  });

  it('rejects anything else', () => {
    expect(() => resolveChannel('Store')).toThrow('OVP_CHANNEL must be "direct" or "store"');
    expect(() => resolveChannel('beta')).toThrow('OVP_CHANNEL must be "direct" or "store"');
  });
});

describe('channel in the app config', () => {
  it('direct declares REQUEST_INSTALL_PACKAGES', () => {
    for (const value of [undefined, 'direct']) {
      const config = load(value);
      expect(config.extra?.channel).toBe('direct');
      expect(config.android?.permissions).toContain(INSTALL);
      expect(config.android?.blockedPermissions ?? []).not.toContain(INSTALL);
    }
  });

  it('store blocks REQUEST_INSTALL_PACKAGES', () => {
    const config = load('store');
    expect(config.extra?.channel).toBe('store');
    expect(config.android?.permissions ?? []).not.toContain(INSTALL);
    expect(config.android?.blockedPermissions).toContain(INSTALL);
  });

  it('both channels share the application id', () => {
    expect(load('store').android?.package).toBe(load('direct').android?.package);
    expect(load('store').ios?.bundleIdentifier).toBe(load('direct').ios?.bundleIdentifier);
  });
});
```

- [ ] **Step 2: 写失败的测试（功能表）**

创建 `mobile/src/config/__tests__/features.test.ts`：

```ts
import type * as FeaturesModule from '../features';

function loadWithChannel(value: unknown): typeof FeaturesModule {
  let mod!: typeof FeaturesModule;
  jest.isolateModules(() => {
    jest.doMock('expo-constants', () => ({
      __esModule: true,
      default: { expoConfig: { extra: { channel: value } } },
    }));
    mod = require('../features');
  });
  return mod;
}

describe('feature table', () => {
  it('direct has everything on', () => {
    const { channel, features } = loadWithChannel('direct');
    expect(channel).toBe('direct');
    expect(features).toEqual({
      inAppUpdate: true,
      donateLinks: true,
      contactAuthor: true,
      push: true,
      widgets: true,
    });
  });

  it('store hides self-update and donation links only', () => {
    const { channel, features } = loadWithChannel('store');
    expect(channel).toBe('store');
    expect(features).toEqual({
      inAppUpdate: false,
      donateLinks: false,
      contactAuthor: true,
      push: true,
      widgets: true,
    });
  });

  it('falls back to direct when the channel is missing or unknown', () => {
    expect(loadWithChannel(undefined).channel).toBe('direct');
    expect(loadWithChannel('beta').channel).toBe('direct');
  });

  it('featuresFor returns the row of the table', () => {
    const { featuresFor } = loadWithChannel('direct');
    expect(featuresFor('store').inAppUpdate).toBe(false);
    expect(featuresFor('direct').inAppUpdate).toBe(true);
  });
});
```

- [ ] **Step 3: 运行测试，确认失败**

Run: `pnpm exec jest src/config`

Expected: `channel.test.ts` 失败（`resolveChannel is not a function`，以及 `extra.channel` 为 `undefined`）；`features.test.ts` 失败（`Cannot find module '../features'`）；`appConfig.test.ts` 仍然通过。

- [ ] **Step 4: 替换 `app.config.ts`**

把 `mobile/app.config.ts` 整个替换为：

```ts
import type { ConfigContext, ExpoConfig } from 'expo/config';

const APP_ID = 'com.tsix2019.omniviewplus';
const INSTALL_PERMISSION = 'android.permission.REQUEST_INSTALL_PACKAGES';

type Channel = 'direct' | 'store';

// OVP_CHANNEL selects the build channel. It is baked into the build
// (extra.channel) and cannot change at run time.
export function resolveChannel(raw: string | undefined): Channel {
  if (raw === undefined || raw === '' || raw === 'direct') return 'direct';
  if (raw === 'store') return 'store';
  throw new Error(`OVP_CHANNEL must be "direct" or "store", got "${raw}"`);
}

export default ({ config }: ConfigContext): ExpoConfig => {
  const channel = resolveChannel(process.env.OVP_CHANNEL);
  return {
    ...config,
    name: 'OmniViewPlus',
    slug: 'omniviewplus',
    version: process.env.OVP_VERSION ?? '0.0.0',
    scheme: 'ovp',
    orientation: 'default',
    userInterfaceStyle: 'automatic',
    platforms: ['ios', 'android'],
    ios: {
      bundleIdentifier: APP_ID,
      supportsTablet: true,
      infoPlist: {
        // Self-hosted hubs are often reached over plain http on a LAN. The app
        // warns and asks for confirmation before using such an address.
        NSAppTransportSecurity: { NSAllowsArbitraryLoads: true },
        ITSAppUsesNonExemptEncryption: false,
      },
    },
    android: {
      package: APP_ID,
      // Only the direct channel can install a downloaded APK. The store
      // channel also blocks the permission so no library can merge it in.
      permissions: channel === 'direct' ? [INSTALL_PERMISSION] : [],
      blockedPermissions: channel === 'store' ? [INSTALL_PERMISSION] : [],
    },
    plugins: [
      'expo-router',
      'expo-secure-store',
      [
        'expo-camera',
        {
          cameraPermission: 'Allow $(PRODUCT_NAME) to use the camera to scan the pairing QR code.',
          recordAudioAndroid: false,
        },
      ],
      ['expo-localization', { supportedLocales: { ios: ['en', 'zh-Hans'], android: ['en', 'zh-CN'] } }],
      ['expo-build-properties', { android: { usesCleartextTraffic: true } }],
    ],
    extra: { channel },
  };
};
```

- [ ] **Step 5: 写 `features.ts`**

创建 `mobile/src/config/features.ts`：

```ts
import Constants from 'expo-constants';

export type Channel = 'direct' | 'store';

export interface Features {
  /** Check for updates in the app and download the installer. */
  inAppUpdate: boolean;
  /** Sponsor / donation links to external sites. */
  donateLinks: boolean;
  contactAuthor: boolean;
  push: boolean;
  widgets: boolean;
}

// The single source of truth for channel differences. Screens read
// `features.*`; they never compare `channel` themselves.
const table: Record<Channel, Features> = {
  direct: { inAppUpdate: true, donateLinks: true, contactAuthor: true, push: true, widgets: true },
  store: { inAppUpdate: false, donateLinks: false, contactAuthor: true, push: true, widgets: true },
};

export function featuresFor(c: Channel): Features {
  return table[c];
}

function readChannel(): Channel {
  const raw: unknown = Constants.expoConfig?.extra?.channel;
  return raw === 'store' ? 'store' : 'direct';
}

export const channel: Channel = readChannel();
export const features: Features = featuresFor(channel);
```

- [ ] **Step 6: 运行测试，确认通过**

Run: `pnpm exec jest src/config`

Expected: PASS，三个测试文件全部通过。

- [ ] **Step 7: 写清单检查脚本**

创建 `mobile/scripts/check-manifest.mjs`：

```js
// Prebuilds the Android project once per channel and checks that
// REQUEST_INSTALL_PACKAGES is declared for "direct" and absent for "store".
// The direct channel runs last so the generated android/ directory is left
// in the default state.
import { execSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const manifest = join(root, 'android', 'app', 'src', 'main', 'AndroidManifest.xml');
const PERMISSION = 'android.permission.REQUEST_INSTALL_PACKAGES';

// Permissions the manifest really declares. A <uses-permission> carrying
// tools:node="remove" is a removal marker, not a declaration.
function declaredPermissions(xml) {
  const names = [];
  for (const match of xml.matchAll(/<uses-permission\b[^>]*>/g)) {
    const tag = match[0];
    const name = /android:name="([^"]+)"/.exec(tag)?.[1];
    if (name && !/tools:node="remove"/.test(tag)) names.push(name);
  }
  return names;
}

function prebuild(channel) {
  execSync('npx expo prebuild --platform android --clean --no-install', {
    cwd: root,
    stdio: 'inherit',
    env: { ...process.env, OVP_CHANNEL: channel, CI: '1', EXPO_NO_GIT_STATUS: '1' },
  });
  return declaredPermissions(readFileSync(manifest, 'utf8'));
}

let failed = false;

const store = prebuild('store');
if (store.includes(PERMISSION)) {
  console.error(`FAIL store: the manifest declares ${PERMISSION}`);
  failed = true;
} else {
  console.log(`ok store: ${PERMISSION} is not declared`);
}

const direct = prebuild('direct');
if (direct.includes(PERMISSION)) {
  console.log(`ok direct: ${PERMISSION} is declared`);
} else {
  console.error(`FAIL direct: the manifest does not declare ${PERMISSION}`);
  failed = true;
}

process.exit(failed ? 1 : 0);
```

在 `mobile/package.json` 的 `scripts` 里追加一行（放在 `"test": "jest"` 之后，注意给上一行补逗号）：

```json
    "check:manifest": "node scripts/check-manifest.mjs"
```

- [ ] **Step 8: 运行清单检查**

Run: `pnpm check:manifest`

Expected: 两次 prebuild 各以 `Finished prebuild` 结束，最后两行是：

```
ok store: android.permission.REQUEST_INSTALL_PACKAGES is not declared
ok direct: android.permission.REQUEST_INSTALL_PACKAGES is declared
```

退出码 0。

- [ ] **Step 9: 类型检查、Lint、提交**

Run: `pnpm typecheck && pnpm lint`

Expected: 无错误。

```bash
git add mobile/app.config.ts mobile/package.json mobile/src/config mobile/scripts/check-manifest.mjs
git commit -m "feat(mobile): add build channels and the feature table"
```

---

### Task 3: 接口类型生成

由仓库根的 `proto/openapi.yaml` 生成 `src/api/schema.d.ts`（入库），并提供常用类型的别名。`openapi-typescript` 7.13.0 的 peer 依赖是 TypeScript 5，而工程用 TypeScript 6，所以生成器不装进工程，而是用 `pnpm dlx` 带着它自己的 TypeScript 5.9.3 运行。

**Files:**
- Create: `mobile/scripts/gen-api.mjs`、`mobile/src/api/schema.d.ts`（生成）、`mobile/src/api/types.ts`
- Modify: `mobile/package.json`（`scripts` 增加两行）
- Test: `mobile/src/api/__tests__/types.test.ts`

**Interfaces:**
- Consumes: 仓库根的 `proto/openapi.yaml`（OpenAPI 3.0.3；`components.schemas` 里有 `Error`、`Role`、`Severity`、`User`、`Me`、`Overview`、`OverviewSummary`、`DeviceSummary`、`Device`、`DeviceDetail`、`About`、`StreamDeviceStatus`、`StreamDeviceSummary`、`StreamMetrics`，以及第 4 期计划 1 加入的手机结构 `MobilePairCompleteRequest`、`MobileLoginRequest`、`MobileSession`、`MobileUser`、`MobileHubInfo`、`MobilePushRequest`、`MobilePushStatus`、`MobileSummary`、`MobileDevice`、`MobileDeviceList`）。
- Produces:
  - 脚本 `pnpm gen:api`（重新生成）与 `pnpm check:api`（生成到临时目录并与入库文件比较，不一致则退出码 1）。
  - `src/api/schema.d.ts` 导出 `paths`、`components`（`openapi-typescript` 的标准输出）。
  - `src/api/types.ts`：

    ```ts
    export type Schemas = components['schemas'];
    export type ErrorBody = Schemas['Error'];
    export type Role = Schemas['Role'];           // 'viewer' | 'operator' | 'admin'
    export type Severity = Schemas['Severity'];   // 'info' | 'warning' | 'critical'
    export type User = Schemas['User'];
    export type Me = Schemas['Me'];
    export type Overview = Schemas['Overview'];
    export type OverviewSummary = Schemas['OverviewSummary'];
    export type DeviceSummary = Schemas['DeviceSummary'];
    export type Device = Schemas['Device'];
    export type DeviceDetail = Schemas['DeviceDetail'];
    export type About = Schemas['About'];
    export type StreamDeviceStatus = Schemas['StreamDeviceStatus'];
    export type StreamDeviceSummary = Schemas['StreamDeviceSummary'];
    export type StreamMetrics = Schemas['StreamMetrics'];
    // Mobile schemas from phase 4 plan 1. The "Body" suffix keeps them apart from the
    // app-side types of the same idea in src/api/mobileAuth.ts.
    export type MobilePairCompleteBody = Schemas['MobilePairCompleteRequest'];
    export type MobileLoginBody = Schemas['MobileLoginRequest'];
    export type MobileSessionBody = Schemas['MobileSession'];   // {token, widget_token, device_id, user, hub}
    export type MobileUser = Schemas['MobileUser'];
    export type MobileHubInfo = Schemas['MobileHubInfo'];       // {id (32 hex), name, version, push_available}
    export type MobilePushRequest = Schemas['MobilePushRequest'];
    export type MobilePushStatus = Schemas['MobilePushStatus'];
    export type MobileSummary = Schemas['MobileSummary'];
    export type MobileDevice = Schemas['MobileDevice'];
    export type MobileDeviceList = Schemas['MobileDeviceList'];
    ```

- [ ] **Step 1: 写失败的类型测试**

创建 `mobile/src/api/__tests__/types.test.ts`：

```ts
import type {
  ErrorBody,
  MobileLoginBody,
  MobilePairCompleteBody,
  MobileSessionBody,
  Role,
  Severity,
  StreamDeviceStatus,
  User,
} from '../types';

// The assertions here are mostly compile-time: `pnpm typecheck` fails if the
// generated schema loses one of these shapes.
describe('generated API types', () => {
  it('exposes the role and severity unions', () => {
    const roles: Role[] = ['viewer', 'operator', 'admin'];
    const severities: Severity[] = ['info', 'warning', 'critical'];
    expect(roles).toHaveLength(3);
    expect(severities).toHaveLength(3);
  });

  it('exposes the user, error and stream shapes', () => {
    const user: Pick<User, 'id' | 'username' | 'role'> = { id: 1, username: 'admin', role: 'admin' };
    const error: ErrorBody = { error: { code: 'not_found', message: 'no such device' } };
    const status: StreamDeviceStatus = { id: 1, online: true, last_seen: 1790000000000 };
    expect(user.role).toBe('admin');
    expect(error.error.code).toBe('not_found');
    expect(status.online).toBe(true);
  });

  it('exposes the mobile pairing and login shapes of phase 4 plan 1', () => {
    const pair: MobilePairCompleteBody = { code: '12345678', name: 'Test Phone', platform: 'android', app_version: '0.0.0' };
    const login: MobileLoginBody = { username: 'admin', password: 'pw', totp: '123456', name: 'Test Phone', platform: 'ios' };
    const session: MobileSessionBody = {
      token: 'ovp_mob_' + 'a'.repeat(43),
      widget_token: 'ovp_wgt_' + 'b'.repeat(43),
      device_id: 7,
      user: { id: 1, username: 'admin', role: 'admin' },
      hub: { id: 'f'.repeat(32), name: 'hub.example.com', version: '1.4.0', push_available: false },
    };
    expect(pair.platform).toBe('android');
    expect(login.platform).toBe('ios');
    expect(session.hub.id).toHaveLength(32);
  });
});
```

- [ ] **Step 2: 运行类型检查，确认失败**

Run: `pnpm typecheck`

Expected: FAIL，`src/api/__tests__/types.test.ts` 报 `error TS2307: Cannot find module '../types' or its corresponding type declarations.`

- [ ] **Step 3: 写生成脚本**

创建 `mobile/scripts/gen-api.mjs`：

```js
// Generates src/api/schema.d.ts from ../proto/openapi.yaml.
//   node scripts/gen-api.mjs           write the file
//   node scripts/gen-api.mjs --check   fail if the committed file is stale
//
// openapi-typescript 7 needs TypeScript 5 while the app uses TypeScript 6,
// so the generator runs through "pnpm dlx" with its own compiler.
import { execSync } from 'node:child_process';
import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const GENERATOR = 'openapi-typescript@7.13.0';
const GENERATOR_TYPESCRIPT = 'typescript@5.9.3';

const root = join(dirname(fileURLToPath(import.meta.url)), '..');
const spec = join(root, '..', 'proto', 'openapi.yaml');
const target = join(root, 'src', 'api', 'schema.d.ts');
const check = process.argv.includes('--check');

function generate(out) {
  execSync(
    `pnpm --package=${GENERATOR} --package=${GENERATOR_TYPESCRIPT} dlx openapi-typescript "${spec}" -o "${out}"`,
    { cwd: root, stdio: 'inherit' },
  );
}

function read(file) {
  return readFileSync(file, 'utf8').replace(/\r\n/g, '\n');
}

if (!existsSync(spec)) {
  console.error(`gen-api: ${spec} does not exist`);
  process.exitCode = 1;
} else if (!check) {
  generate(target);
} else {
  const dir = mkdtempSync(join(tmpdir(), 'ovp-gen-api-'));
  try {
    const fresh = join(dir, 'schema.d.ts');
    generate(fresh);
    if (!existsSync(target) || read(target) !== read(fresh)) {
      console.error('gen-api: src/api/schema.d.ts is out of date; run "pnpm gen:api" and commit the result');
      process.exitCode = 1;
    } else {
      console.log('gen-api: src/api/schema.d.ts is up to date');
    }
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}
```

在 `mobile/package.json` 的 `scripts` 里追加两行：

```json
    "gen:api": "node scripts/gen-api.mjs",
    "check:api": "node scripts/gen-api.mjs --check"
```

- [ ] **Step 4: 生成类型**

Run: `pnpm gen:api`

Expected: `openapi-typescript` 打印一行类似 `🚀 ../proto/openapi.yaml → src/api/schema.d.ts [NNms]`，生成 `mobile/src/api/schema.d.ts`，文件里有 `export interface paths` 和 `export interface components`，并能搜到 `"/api/v1/mobile/pair/complete"`。

- [ ] **Step 5: 写类型别名**

创建 `mobile/src/api/types.ts`：

```ts
import type { components } from './schema';

// Aliases for the schemas the app uses most. Add more here as screens need
// them; never hand-write a type that exists in the schema.
export type Schemas = components['schemas'];

export type ErrorBody = Schemas['Error'];
export type Role = Schemas['Role'];
export type Severity = Schemas['Severity'];
export type User = Schemas['User'];
export type Me = Schemas['Me'];
export type Overview = Schemas['Overview'];
export type OverviewSummary = Schemas['OverviewSummary'];
export type DeviceSummary = Schemas['DeviceSummary'];
export type Device = Schemas['Device'];
export type DeviceDetail = Schemas['DeviceDetail'];
export type About = Schemas['About'];
export type StreamDeviceStatus = Schemas['StreamDeviceStatus'];
export type StreamDeviceSummary = Schemas['StreamDeviceSummary'];
export type StreamMetrics = Schemas['StreamMetrics'];

// Mobile schemas from phase 4 plan 1. The "Body" suffix keeps them apart from the
// app-side types of the same idea in src/api/mobileAuth.ts.
export type MobilePairCompleteBody = Schemas['MobilePairCompleteRequest'];
export type MobileLoginBody = Schemas['MobileLoginRequest'];
export type MobileSessionBody = Schemas['MobileSession'];
export type MobileUser = Schemas['MobileUser'];
export type MobileHubInfo = Schemas['MobileHubInfo'];
export type MobilePushRequest = Schemas['MobilePushRequest'];
export type MobilePushStatus = Schemas['MobilePushStatus'];
export type MobileSummary = Schemas['MobileSummary'];
export type MobileDevice = Schemas['MobileDevice'];
export type MobileDeviceList = Schemas['MobileDeviceList'];
```

- [ ] **Step 6: 验证通过**

Run:

```bash
pnpm typecheck
pnpm exec jest src/api/__tests__/types.test.ts
pnpm check:api
```

Expected: 类型检查无错误；测试 PASS（3 个用例）；最后一条输出 `gen-api: src/api/schema.d.ts is up to date`。

- [ ] **Step 7: Commit**

```bash
git add mobile/scripts/gen-api.mjs mobile/package.json mobile/src/api/schema.d.ts mobile/src/api/types.ts mobile/src/api/__tests__/types.test.ts
git commit -m "feat(mobile): generate API types from proto/openapi.yaml"
```

---

### Task 4: 接口客户端与错误映射

一个不依赖任何全局状态的 fetch 封装（基地址、Bearer 令牌、超时、统一错误、401 回调），错误到语言包键的映射，以及配对、登录、退出三个手机接口。

**Files:**
- Create: `mobile/src/api/errors.ts`、`mobile/src/api/errorKey.ts`、`mobile/src/api/client.ts`、`mobile/src/api/mobileAuth.ts`
- Test: `mobile/src/api/__tests__/client.test.ts`、`mobile/src/api/__tests__/errorKey.test.ts`、`mobile/src/api/__tests__/mobileAuth.test.ts`

**Interfaces:**
- Consumes: 任务 3 的 `Role`（`'viewer' | 'operator' | 'admin'`）、`MobilePairCompleteBody`、`MobileLoginBody`（生成的 `MobilePairCompleteRequest`、`MobileLoginRequest` 结构），都从 `@/api/types` 导入。响应 `MobileSession` 的字段见任务 0 Step 2 的表（`device_id`、`hub.push_available` 本计划不读）。服务端约定：错误体 `{"error": {"code": string, "message": string}}`；429 `locked` 带 `Retry-After`（秒）；204 无响应体。
- Produces:
  - `src/api/errors.ts`：

    ```ts
    export type ApiErrorKind = 'http' | 'network' | 'timeout' | 'aborted' | 'bad_response';
    export interface ApiErrorInit { kind: ApiErrorKind; status?: number; code?: string; message?: string; retryAfter?: number | null }
    export class ApiError extends Error {
      readonly kind: ApiErrorKind;
      readonly status: number;            // 0 when there was no HTTP response
      readonly code: string;              // server code, or http_<status>, network_error, timeout, aborted, bad_response
      readonly retryAfter: number | null; // seconds
      constructor(init: ApiErrorInit);
    }
    export function isApiError(e: unknown): e is ApiError;
    ```
  - `src/api/errorKey.ts`：`apiErrorKey(err: unknown): string`（返回语言包键，如 `errors.network`）；`hasErrorCodeKey(code: string): boolean`；`API_ERROR_KEYS: readonly string[]`（它可能返回的全部键，供语言包测试核对）。
  - `src/api/client.ts`：

    ```ts
    export interface HttpResponse { status: number; headers: { get(name: string): string | null }; text(): Promise<string> }
    export interface HttpRequestInit { method: string; headers: Record<string, string>; body?: string; signal?: AbortSignal }
    export type FetchLike = (url: string, init: HttpRequestInit) => Promise<HttpResponse>;
    export type QueryValue = string | number | boolean | null | undefined | readonly (string | number)[];
    export type Query = Record<string, QueryValue>;
    export interface RequestOptions { query?: Query; body?: unknown; signal?: AbortSignal; auth?: boolean; timeoutMs?: number }
    export interface ApiClientOptions {
      baseUrl: string;
      getToken?: () => string | null | Promise<string | null>;
      onUnauthorized?: () => void;      // called when a request that carried a token gets 401
      fetchImpl?: FetchLike;            // default: the global fetch
      timeoutMs?: number;               // default 15000
    }
    export interface ApiClient {
      readonly baseUrl: string;
      url(path: string, query?: Query): string;
      request<T>(method: string, path: string, options?: RequestOptions): Promise<T>;
      get<T>(path: string, options?: Omit<RequestOptions, 'body'>): Promise<T>;
      post<T>(path: string, body?: unknown, options?: Omit<RequestOptions, 'body'>): Promise<T>;
      put<T>(path: string, body?: unknown, options?: Omit<RequestOptions, 'body'>): Promise<T>;
      patch<T>(path: string, body?: unknown, options?: Omit<RequestOptions, 'body'>): Promise<T>;
      delete<T>(path: string, options?: Omit<RequestOptions, 'body'>): Promise<T>;
    }
    export function trimBaseUrl(url: string): string;
    export function buildUrl(baseUrl: string, path: string, query?: Query): string;
    export function createApiClient(options: ApiClientOptions): ApiClient;
    ```
  - `src/api/mobileAuth.ts`：

    ```ts
    export type MobilePlatform = 'ios' | 'android';
    export interface MobileDeviceInfo { name: string; platform: MobilePlatform; app_version: string }
    export interface PairCompleteRequest extends MobileDeviceInfo { code: string }
    export interface MobileLoginRequest extends MobileDeviceInfo { username: string; password: string; totp?: string }
    export interface MobileSession {
      token: string;
      widgetToken: string;
      user: { id: number; username: string; role: Role };
      hub: { instanceId: string | null; name: string | null; version: string | null };
    }
    export function parseMobileSession(raw: unknown): MobileSession;   // throws ApiError kind 'bad_response'
    export function pairComplete(api: ApiClient, request: PairCompleteRequest): Promise<MobileSession>;
    export function mobileLogin(api: ApiClient, request: MobileLoginRequest): Promise<MobileSession>;
    export function mobileSignOut(api: ApiClient): Promise<void>;      // DELETE /api/v1/mobile/self
    ```

- [ ] **Step 1: 写失败的测试（客户端）**

创建 `mobile/src/api/__tests__/client.test.ts`：

```ts
import { buildUrl, createApiClient, trimBaseUrl, type FetchLike, type HttpRequestInit, type HttpResponse } from '../client';
import { ApiError } from '../errors';

function fakeResponse(status: number, body?: unknown, headers: Record<string, string> = {}): HttpResponse {
  const lower: Record<string, string> = {};
  for (const [key, value] of Object.entries(headers)) lower[key.toLowerCase()] = value;
  return {
    status,
    headers: { get: (name) => lower[name.toLowerCase()] ?? null },
    text: async () => (body === undefined ? '' : typeof body === 'string' ? body : JSON.stringify(body)),
  };
}

function recorder(response: HttpResponse) {
  const calls: { url: string; init: HttpRequestInit }[] = [];
  const fetchImpl: FetchLike = async (url, init) => {
    calls.push({ url, init });
    return response;
  };
  return { calls, fetchImpl };
}

describe('buildUrl', () => {
  it('joins the base and the path and drops trailing slashes', () => {
    expect(trimBaseUrl('https://hub.example.com///')).toBe('https://hub.example.com');
    expect(buildUrl('https://hub.example.com/', '/api/v1/me')).toBe('https://hub.example.com/api/v1/me');
    expect(buildUrl('https://hub.example.com/ovp', 'api/v1/me')).toBe('https://hub.example.com/ovp/api/v1/me');
  });

  it('encodes the query, repeats arrays and skips empty values', () => {
    expect(
      buildUrl('http://h', '/x', { metric: ['cpu', 'mem'], label: '', from: 5, skip: undefined, none: null, ok: true }),
    ).toBe('http://h/x?metric=cpu&metric=mem&label=&from=5&ok=true');
    expect(buildUrl('http://h', '/x', { topics: 'overview,device:12' })).toBe('http://h/x?topics=overview%2Cdevice%3A12');
  });
});

describe('createApiClient', () => {
  afterEach(() => {
    jest.useRealTimers();
  });

  it('sends the bearer token and returns the parsed body', async () => {
    const { calls, fetchImpl } = recorder(fakeResponse(200, { user: { id: 1 } }));
    const api = createApiClient({ baseUrl: 'https://hub.example.com/', getToken: async () => 'ovp_mob_abc', fetchImpl });

    const body = await api.get<{ user: { id: number } }>('/api/v1/me', { query: { a: 1 } });

    expect(body).toEqual({ user: { id: 1 } });
    expect(calls).toHaveLength(1);
    expect(calls[0].url).toBe('https://hub.example.com/api/v1/me?a=1');
    expect(calls[0].init.method).toBe('GET');
    expect(calls[0].init.headers).toEqual({ Accept: 'application/json', Authorization: 'Bearer ovp_mob_abc' });
    expect(calls[0].init.body).toBeUndefined();
  });

  it('sends no Authorization header without a token or with auth: false', async () => {
    const { calls, fetchImpl } = recorder(fakeResponse(200, {}));
    await createApiClient({ baseUrl: 'http://h', getToken: () => null, fetchImpl }).get('/a');
    await createApiClient({ baseUrl: 'http://h', getToken: () => 'ovp_mob_abc', fetchImpl }).get('/b', { auth: false });
    await createApiClient({ baseUrl: 'http://h', fetchImpl }).get('/c');
    for (const call of calls) expect(call.init.headers.Authorization).toBeUndefined();
  });

  it('serializes a JSON body', async () => {
    const { calls, fetchImpl } = recorder(fakeResponse(200, { ok: true }));
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    await api.post('/api/v1/mobile/login', { username: 'a', password: 'b' }, { auth: false });
    expect(calls[0].init.method).toBe('POST');
    expect(calls[0].init.headers['Content-Type']).toBe('application/json');
    expect(calls[0].init.body).toBe('{"username":"a","password":"b"}');
  });

  it('returns undefined for 204', async () => {
    const { calls, fetchImpl } = recorder(fakeResponse(204));
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    await expect(api.delete('/api/v1/mobile/self')).resolves.toBeUndefined();
    expect(calls[0].init.method).toBe('DELETE');
  });

  it('maps a server error to ApiError', async () => {
    const { fetchImpl } = recorder(fakeResponse(404, { error: { code: 'not_found', message: 'no such device' } }));
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    const err = await api.get('/api/v1/devices/9').catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect(err).toMatchObject({ kind: 'http', status: 404, code: 'not_found', message: 'no such device', retryAfter: null });
  });

  it('uses http_<status> when the error body is not the hub format', async () => {
    const { fetchImpl } = recorder(fakeResponse(502, '<html>bad gateway</html>'));
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    await expect(api.get('/x')).rejects.toMatchObject({ kind: 'http', status: 502, code: 'http_502' });
  });

  it('reads Retry-After', async () => {
    const { fetchImpl } = recorder(
      fakeResponse(429, { error: { code: 'locked', message: 'too many attempts' } }, { 'Retry-After': '120' }),
    );
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    await expect(api.post('/api/v1/mobile/login', {}, { auth: false })).rejects.toMatchObject({
      code: 'locked',
      status: 429,
      retryAfter: 120,
    });
  });

  it('calls onUnauthorized only when a token was sent', async () => {
    const { fetchImpl } = recorder(fakeResponse(401, { error: { code: 'unauthorized', message: 'sign in' } }));
    const onUnauthorized = jest.fn();

    const withToken = createApiClient({ baseUrl: 'http://h', getToken: () => 'ovp_mob_abc', onUnauthorized, fetchImpl });
    await expect(withToken.get('/api/v1/me')).rejects.toMatchObject({ status: 401, code: 'unauthorized' });
    expect(onUnauthorized).toHaveBeenCalledTimes(1);

    await expect(withToken.post('/api/v1/mobile/login', {}, { auth: false })).rejects.toMatchObject({ status: 401 });
    const noToken = createApiClient({ baseUrl: 'http://h', getToken: () => null, onUnauthorized, fetchImpl });
    await expect(noToken.get('/api/v1/me')).rejects.toMatchObject({ status: 401 });
    expect(onUnauthorized).toHaveBeenCalledTimes(1);
  });

  it('reports a network failure', async () => {
    const fetchImpl: FetchLike = async () => {
      throw new TypeError('Network request failed');
    };
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    await expect(api.get('/x')).rejects.toMatchObject({ kind: 'network', status: 0, code: 'network_error' });
  });

  it('reports a 2xx body that is not JSON', async () => {
    const { fetchImpl } = recorder(fakeResponse(200, '<!doctype html>'));
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    await expect(api.get('/x')).rejects.toMatchObject({ kind: 'bad_response', code: 'bad_response' });
  });

  it('times out', async () => {
    jest.useFakeTimers();
    const fetchImpl: FetchLike = (_url, init) =>
      new Promise<HttpResponse>((_resolve, reject) => {
        init.signal?.addEventListener('abort', () => reject(new Error('aborted')));
      });
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl, timeoutMs: 5000 });
    const outcome = api.get('/x').catch((e: unknown) => e);
    await jest.advanceTimersByTimeAsync(5000);
    expect(await outcome).toMatchObject({ kind: 'timeout', code: 'timeout' });
  });

  it('reports a caller abort', async () => {
    const fetchImpl: FetchLike = (_url, init) =>
      new Promise<HttpResponse>((_resolve, reject) => {
        init.signal?.addEventListener('abort', () => reject(new Error('aborted')));
      });
    const api = createApiClient({ baseUrl: 'http://h', fetchImpl });
    const controller = new AbortController();
    const outcome = api.get('/x', { signal: controller.signal }).catch((e: unknown) => e);
    await Promise.resolve();
    controller.abort();
    expect(await outcome).toMatchObject({ kind: 'aborted', code: 'aborted' });
  });
});
```

- [ ] **Step 2: 写失败的测试（错误键）**

创建 `mobile/src/api/__tests__/errorKey.test.ts`：

```ts
import { API_ERROR_KEYS, apiErrorKey, hasErrorCodeKey } from '../errorKey';
import { ApiError } from '../errors';

describe('apiErrorKey', () => {
  it('maps transport failures', () => {
    expect(apiErrorKey(new ApiError({ kind: 'network' }))).toBe('errors.network');
    expect(apiErrorKey(new ApiError({ kind: 'timeout' }))).toBe('errors.timeout');
    expect(apiErrorKey(new ApiError({ kind: 'aborted' }))).toBe('errors.aborted');
    expect(apiErrorKey(new ApiError({ kind: 'bad_response' }))).toBe('errors.badResponse');
  });

  it('maps known server codes', () => {
    const cases: [number, string, string][] = [
      [401, 'invalid_credentials', 'errors.invalidCredentials'],
      [401, 'totp_required', 'errors.totpRequired'],
      [401, 'invalid_totp', 'errors.invalidTotp'],
      [429, 'locked', 'errors.locked'],
      [409, 'setup_required', 'errors.setupRequired'],
      [403, 'password_change_required', 'errors.passwordChangeRequired'],
      [429, 'too_many_streams', 'errors.tooManyStreams'],
      [401, 'unauthorized', 'errors.unauthorized'],
      [403, 'forbidden', 'errors.forbidden'],
      [404, 'not_found', 'errors.notFound'],
      [500, 'internal', 'errors.server'],
    ];
    for (const [status, code, key] of cases) {
      expect(apiErrorKey(new ApiError({ kind: 'http', status, code }))).toBe(key);
    }
  });

  it('falls back on the status for unknown codes', () => {
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 401, code: 'x' }))).toBe('errors.unauthorized');
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 403, code: 'x' }))).toBe('errors.forbidden');
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 404, code: 'x' }))).toBe('errors.notFound');
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 429, code: 'x' }))).toBe('errors.rateLimited');
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 503, code: 'x' }))).toBe('errors.server');
    expect(apiErrorKey(new ApiError({ kind: 'http', status: 418, code: 'x' }))).toBe('errors.unknown');
  });

  it('handles values that are not ApiError', () => {
    expect(apiErrorKey(new Error('boom'))).toBe('errors.unknown');
    expect(apiErrorKey(undefined)).toBe('errors.unknown');
  });

  it('lists every key it can return', () => {
    expect(hasErrorCodeKey('locked')).toBe(true);
    expect(hasErrorCodeKey('nope')).toBe(false);
    expect(API_ERROR_KEYS).toContain('errors.unknown');
    expect(API_ERROR_KEYS).toContain('errors.locked');
    expect(new Set(API_ERROR_KEYS).size).toBe(API_ERROR_KEYS.length);
  });
});
```

- [ ] **Step 3: 写失败的测试（手机接口）**

创建 `mobile/src/api/__tests__/mobileAuth.test.ts`：

```ts
import { createApiClient, type FetchLike, type HttpRequestInit } from '../client';
import { mobileLogin, mobileSignOut, pairComplete, parseMobileSession } from '../mobileAuth';

const SESSION = {
  token: 'ovp_mob_' + 'a'.repeat(43),
  widget_token: 'ovp_wgt_' + 'b'.repeat(43),
  user: { id: 7, username: 'admin', role: 'admin', locale: '', totp_enabled: false },
  hub: { id: 'hub-123', name: 'Home', version: '0.4.0' },
};

function apiReturning(status: number, body: unknown) {
  const calls: { url: string; init: HttpRequestInit }[] = [];
  const fetchImpl: FetchLike = async (url, init) => {
    calls.push({ url, init });
    return {
      status,
      headers: { get: () => null },
      text: async () => (body === undefined ? '' : JSON.stringify(body)),
    };
  };
  return { calls, api: createApiClient({ baseUrl: 'https://hub.example.com', getToken: () => 'ovp_mob_old', fetchImpl }) };
}

describe('parseMobileSession', () => {
  it('reads the documented shape', () => {
    expect(parseMobileSession(SESSION)).toEqual({
      token: SESSION.token,
      widgetToken: SESSION.widget_token,
      user: { id: 7, username: 'admin', role: 'admin' },
      hub: { instanceId: 'hub-123', name: 'Home', version: '0.4.0' },
    });
  });

  it('tolerates a missing or partial hub object', () => {
    expect(parseMobileSession({ ...SESSION, hub: undefined }).hub).toEqual({ instanceId: null, name: null, version: null });
    expect(parseMobileSession({ ...SESSION, hub: { id: 42 } }).hub).toEqual({ instanceId: '42', name: null, version: null });
  });

  it('rejects anything else', () => {
    const bad: unknown[] = [
      null,
      'ok',
      {},
      { ...SESSION, token: 'ovp_pat_x' },
      { ...SESSION, widget_token: '' },
      { ...SESSION, user: { id: '7', username: 'admin', role: 'admin' } },
      { ...SESSION, user: { id: 7, username: 'admin', role: 'root' } },
    ];
    for (const value of bad) {
      expect(() => parseMobileSession(value)).toThrow(expect.objectContaining({ kind: 'bad_response' }));
    }
  });
});

describe('mobile auth calls', () => {
  it('pairComplete posts the code without a token', async () => {
    const { api, calls } = apiReturning(200, SESSION);
    const session = await pairComplete(api, { code: 'ABCD1234', name: 'Pixel 9', platform: 'android', app_version: '0.4.0' });
    expect(session.user.username).toBe('admin');
    expect(calls[0].url).toBe('https://hub.example.com/api/v1/mobile/pair/complete');
    expect(calls[0].init.method).toBe('POST');
    expect(calls[0].init.headers.Authorization).toBeUndefined();
    expect(JSON.parse(calls[0].init.body ?? '')).toEqual({
      code: 'ABCD1234',
      name: 'Pixel 9',
      platform: 'android',
      app_version: '0.4.0',
    });
  });

  it('mobileLogin posts the credentials without a token', async () => {
    const { api, calls } = apiReturning(200, SESSION);
    await mobileLogin(api, {
      username: 'admin',
      password: 'pw',
      totp: '123456',
      name: 'iPhone 17',
      platform: 'ios',
      app_version: '0.4.0',
    });
    expect(calls[0].url).toBe('https://hub.example.com/api/v1/mobile/login');
    expect(calls[0].init.headers.Authorization).toBeUndefined();
    expect(JSON.parse(calls[0].init.body ?? '')).toEqual({
      username: 'admin',
      password: 'pw',
      totp: '123456',
      name: 'iPhone 17',
      platform: 'ios',
      app_version: '0.4.0',
    });
  });

  it('mobileSignOut deletes the device with its token', async () => {
    const { api, calls } = apiReturning(204, undefined);
    await mobileSignOut(api);
    expect(calls[0].url).toBe('https://hub.example.com/api/v1/mobile/self');
    expect(calls[0].init.method).toBe('DELETE');
    expect(calls[0].init.headers.Authorization).toBe('Bearer ovp_mob_old');
  });
});
```

- [ ] **Step 4: 运行测试，确认失败**

Run: `pnpm exec jest src/api/__tests__/client.test.ts src/api/__tests__/errorKey.test.ts src/api/__tests__/mobileAuth.test.ts`

Expected: 三个文件都 FAIL，原因是 `Cannot find module '../client'`、`'../errorKey'`、`'../mobileAuth'`。

- [ ] **Step 5: 写 `errors.ts`**

创建 `mobile/src/api/errors.ts`：

```ts
export type ApiErrorKind = 'http' | 'network' | 'timeout' | 'aborted' | 'bad_response';

export interface ApiErrorInit {
  kind: ApiErrorKind;
  status?: number;
  code?: string;
  message?: string;
  retryAfter?: number | null;
}

const DEFAULT_CODES: Record<Exclude<ApiErrorKind, 'http'>, string> = {
  network: 'network_error',
  timeout: 'timeout',
  aborted: 'aborted',
  bad_response: 'bad_response',
};

/** The only error type the API layer throws. */
export class ApiError extends Error {
  readonly kind: ApiErrorKind;
  /** HTTP status, or 0 when there was no HTTP response. */
  readonly status: number;
  /** Server error code, or http_<status>, network_error, timeout, aborted, bad_response. */
  readonly code: string;
  /** Seconds from the Retry-After header, when the server sent one. */
  readonly retryAfter: number | null;

  constructor(init: ApiErrorInit) {
    const status = init.status ?? 0;
    const code = init.code ?? (init.kind === 'http' ? `http_${status}` : DEFAULT_CODES[init.kind]);
    super(init.message ?? code);
    Object.setPrototypeOf(this, ApiError.prototype);
    this.name = 'ApiError';
    this.kind = init.kind;
    this.status = status;
    this.code = code;
    this.retryAfter = init.retryAfter ?? null;
  }
}

export function isApiError(e: unknown): e is ApiError {
  return e instanceof ApiError;
}
```

- [ ] **Step 6: 写 `errorKey.ts`**

创建 `mobile/src/api/errorKey.ts`：

```ts
import { isApiError } from './errors';

const CODE_KEYS: Record<string, string> = {
  unauthorized: 'errors.unauthorized',
  forbidden: 'errors.forbidden',
  not_found: 'errors.notFound',
  invalid_credentials: 'errors.invalidCredentials',
  totp_required: 'errors.totpRequired',
  invalid_totp: 'errors.invalidTotp',
  locked: 'errors.locked',
  setup_required: 'errors.setupRequired',
  password_change_required: 'errors.passwordChangeRequired',
  too_many_streams: 'errors.tooManyStreams',
  internal: 'errors.server',
};

const OTHER_KEYS = [
  'errors.unknown',
  'errors.network',
  'errors.timeout',
  'errors.aborted',
  'errors.badResponse',
  'errors.rateLimited',
];

/** Every language-pack key apiErrorKey can return. */
export const API_ERROR_KEYS: readonly string[] = [...new Set([...Object.values(CODE_KEYS), ...OTHER_KEYS])];

export function hasErrorCodeKey(code: string): boolean {
  return Object.prototype.hasOwnProperty.call(CODE_KEYS, code);
}

/** Maps any thrown value to the language-pack key of a message for the user. */
export function apiErrorKey(err: unknown): string {
  if (!isApiError(err)) return 'errors.unknown';
  switch (err.kind) {
    case 'network':
      return 'errors.network';
    case 'timeout':
      return 'errors.timeout';
    case 'aborted':
      return 'errors.aborted';
    case 'bad_response':
      return 'errors.badResponse';
    case 'http':
      break;
  }
  if (hasErrorCodeKey(err.code)) return CODE_KEYS[err.code];
  if (err.status === 401) return 'errors.unauthorized';
  if (err.status === 403) return 'errors.forbidden';
  if (err.status === 404) return 'errors.notFound';
  if (err.status === 429) return 'errors.rateLimited';
  if (err.status >= 500) return 'errors.server';
  return 'errors.unknown';
}
```

- [ ] **Step 7: 写 `client.ts`**

创建 `mobile/src/api/client.ts`：

```ts
import { ApiError } from './errors';

export interface HttpResponse {
  status: number;
  headers: { get(name: string): string | null };
  text(): Promise<string>;
}

export interface HttpRequestInit {
  method: string;
  headers: Record<string, string>;
  body?: string;
  signal?: AbortSignal;
}

export type FetchLike = (url: string, init: HttpRequestInit) => Promise<HttpResponse>;

export type QueryValue = string | number | boolean | null | undefined | readonly (string | number)[];
export type Query = Record<string, QueryValue>;

export interface RequestOptions {
  query?: Query;
  body?: unknown;
  signal?: AbortSignal;
  /** Send the bearer token. Default true. */
  auth?: boolean;
  timeoutMs?: number;
}

export interface ApiClientOptions {
  baseUrl: string;
  getToken?: () => string | null | Promise<string | null>;
  /** Called when a request that carried a token is answered with 401. */
  onUnauthorized?: () => void;
  /** Default: the global fetch (expo/fetch on native since SDK 58). */
  fetchImpl?: FetchLike;
  /** Default 15000. */
  timeoutMs?: number;
}

export interface ApiClient {
  readonly baseUrl: string;
  url(path: string, query?: Query): string;
  request<T>(method: string, path: string, options?: RequestOptions): Promise<T>;
  get<T>(path: string, options?: Omit<RequestOptions, 'body'>): Promise<T>;
  post<T>(path: string, body?: unknown, options?: Omit<RequestOptions, 'body'>): Promise<T>;
  put<T>(path: string, body?: unknown, options?: Omit<RequestOptions, 'body'>): Promise<T>;
  patch<T>(path: string, body?: unknown, options?: Omit<RequestOptions, 'body'>): Promise<T>;
  delete<T>(path: string, options?: Omit<RequestOptions, 'body'>): Promise<T>;
}

const DEFAULT_TIMEOUT_MS = 15000;

export function trimBaseUrl(url: string): string {
  return url.replace(/\/+$/, '');
}

export function buildUrl(baseUrl: string, path: string, query?: Query): string {
  const base = trimBaseUrl(baseUrl);
  const suffix = path.startsWith('/') ? path : `/${path}`;
  const parts: string[] = [];
  if (query) {
    for (const [key, value] of Object.entries(query)) {
      if (value === undefined || value === null) continue;
      const values: readonly unknown[] = Array.isArray(value) ? value : [value];
      for (const item of values) parts.push(`${encodeURIComponent(key)}=${encodeURIComponent(String(item))}`);
    }
  }
  return parts.length > 0 ? `${base}${suffix}?${parts.join('&')}` : `${base}${suffix}`;
}

// Looked up at call time so tests can replace the global.
const defaultFetch: FetchLike = (url, init) => fetch(url, init);

function readErrorBody(data: unknown): { code: string; message: string } | null {
  if (typeof data !== 'object' || data === null) return null;
  const error = (data as { error?: unknown }).error;
  if (typeof error !== 'object' || error === null) return null;
  const { code, message } = error as { code?: unknown; message?: unknown };
  if (typeof code !== 'string') return null;
  return { code, message: typeof message === 'string' ? message : code };
}

function readRetryAfter(response: HttpResponse): number | null {
  const seconds = Number(response.headers.get('Retry-After'));
  return Number.isFinite(seconds) && seconds > 0 ? seconds : null;
}

export function createApiClient(options: ApiClientOptions): ApiClient {
  const baseUrl = trimBaseUrl(options.baseUrl);
  const fetchImpl = options.fetchImpl ?? defaultFetch;

  async function request<T>(method: string, path: string, opts: RequestOptions = {}): Promise<T> {
    const headers: Record<string, string> = { Accept: 'application/json' };
    let sentToken = false;
    if (opts.auth !== false && options.getToken) {
      const token = await options.getToken();
      if (token) {
        headers.Authorization = `Bearer ${token}`;
        sentToken = true;
      }
    }
    let body: string | undefined;
    if (opts.body !== undefined) {
      headers['Content-Type'] = 'application/json';
      body = JSON.stringify(opts.body);
    }

    const controller = new AbortController();
    let timedOut = false;
    const timer = setTimeout(() => {
      timedOut = true;
      controller.abort();
    }, opts.timeoutMs ?? options.timeoutMs ?? DEFAULT_TIMEOUT_MS);
    const onCallerAbort = () => controller.abort();
    if (opts.signal?.aborted) controller.abort();
    else opts.signal?.addEventListener('abort', onCallerAbort);

    let status: number;
    let retryAfter: number | null;
    let text: string;
    try {
      const response = await fetchImpl(buildUrl(baseUrl, path, opts.query), {
        method,
        headers,
        body,
        signal: controller.signal,
      });
      status = response.status;
      retryAfter = readRetryAfter(response);
      text = status === 204 ? '' : await response.text();
    } catch (cause) {
      if (timedOut) throw new ApiError({ kind: 'timeout' });
      if (opts.signal?.aborted) throw new ApiError({ kind: 'aborted' });
      throw new ApiError({ kind: 'network', message: cause instanceof Error ? cause.message : String(cause) });
    } finally {
      clearTimeout(timer);
      opts.signal?.removeEventListener('abort', onCallerAbort);
    }

    let data: unknown;
    let parsed = true;
    if (text !== '') {
      try {
        data = JSON.parse(text);
      } catch {
        parsed = false;
      }
    }

    if (status >= 200 && status < 300) {
      if (!parsed) throw new ApiError({ kind: 'bad_response', status, message: 'the response is not JSON' });
      return data as T;
    }

    const error = readErrorBody(data);
    if (status === 401 && sentToken) options.onUnauthorized?.();
    throw new ApiError({ kind: 'http', status, code: error?.code, message: error?.message, retryAfter });
  }

  return {
    baseUrl,
    url: (path, query) => buildUrl(baseUrl, path, query),
    request,
    get: (path, opts) => request('GET', path, opts),
    post: (path, body, opts) => request('POST', path, { ...opts, body }),
    put: (path, body, opts) => request('PUT', path, { ...opts, body }),
    patch: (path, body, opts) => request('PATCH', path, { ...opts, body }),
    delete: (path, opts) => request('DELETE', path, opts),
  };
}
```

- [ ] **Step 8: 写 `mobileAuth.ts`**

创建 `mobile/src/api/mobileAuth.ts`：

```ts
import type { ApiClient } from './client';
import { ApiError } from './errors';
import type { MobileLoginBody, MobilePairCompleteBody, Role } from './types';

export type MobilePlatform = 'ios' | 'android';

export interface MobileDeviceInfo {
  /** Shown in the panel's device list, e.g. "iPhone 17". */
  name: string;
  platform: MobilePlatform;
  app_version: string;
}

export interface PairCompleteRequest extends MobileDeviceInfo {
  code: string;
}

export interface MobileLoginRequest extends MobileDeviceInfo {
  username: string;
  password: string;
  totp?: string;
}

export interface MobileSession {
  token: string;
  widgetToken: string;
  user: { id: number; username: string; role: Role };
  hub: { instanceId: string | null; name: string | null; version: string | null };
}

const ROLES: readonly Role[] = ['viewer', 'operator', 'admin'];

function bad(): ApiError {
  return new ApiError({ kind: 'bad_response', message: 'unexpected pairing response' });
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null;
}

/**
 * Validates the body of POST /mobile/pair/complete and POST /mobile/login:
 * {token, widget_token, user, hub}. The hub object is read leniently.
 */
export function parseMobileSession(raw: unknown): MobileSession {
  if (!isRecord(raw)) throw bad();
  const { token, widget_token: widgetToken, user, hub } = raw;
  if (typeof token !== 'string' || !token.startsWith('ovp_mob_')) throw bad();
  if (typeof widgetToken !== 'string' || !widgetToken.startsWith('ovp_wgt_')) throw bad();
  if (!isRecord(user)) throw bad();
  const { id, username, role } = user;
  if (typeof id !== 'number' || typeof username !== 'string') throw bad();
  if (typeof role !== 'string' || !ROLES.includes(role as Role)) throw bad();

  const hubInfo = isRecord(hub) ? hub : {};
  const hubId = hubInfo.id;
  return {
    token,
    widgetToken,
    user: { id, username, role: role as Role },
    hub: {
      instanceId: typeof hubId === 'string' || typeof hubId === 'number' ? String(hubId) : null,
      name: typeof hubInfo.name === 'string' && hubInfo.name !== '' ? hubInfo.name : null,
      version: typeof hubInfo.version === 'string' && hubInfo.version !== '' ? hubInfo.version : null,
    },
  };
}

export async function pairComplete(api: ApiClient, request: PairCompleteRequest): Promise<MobileSession> {
  // Typed against the generated schema so a renamed field fails `pnpm typecheck`.
  const body: MobilePairCompleteBody = request;
  return parseMobileSession(await api.post<unknown>('/api/v1/mobile/pair/complete', body, { auth: false }));
}

export async function mobileLogin(api: ApiClient, request: MobileLoginRequest): Promise<MobileSession> {
  const body: MobileLoginBody = request;
  return parseMobileSession(await api.post<unknown>('/api/v1/mobile/login', body, { auth: false }));
}

/** Revokes this device on the hub ("sign out" in the app). */
export async function mobileSignOut(api: ApiClient): Promise<void> {
  await api.delete<void>('/api/v1/mobile/self');
}
```

- [ ] **Step 9: 运行测试，确认通过**

Run: `pnpm exec jest src/api`

Expected: PASS，`client.test.ts`、`errorKey.test.ts`、`mobileAuth.test.ts`、`types.test.ts` 全部通过。

- [ ] **Step 10: 类型检查、Lint、提交**

Run: `pnpm typecheck && pnpm lint`

Expected: 无错误。

```bash
git add mobile/src/api
git commit -m "feat(mobile): add the API client, error mapping and mobile auth calls"
```

---

### Task 5: SSE 客户端

React Native 没有 `EventSource`。SDK 58 的 `expo/fetch` 支持流式读取响应体，所以这里用它加一个自写的 SSE 解析器，外面包一层带指数退避的重连。传输层可注入，测试里用脚本化的假传输。

**Files:**
- Create: `mobile/src/api/sse.ts`、`mobile/src/api/stream.ts`、`mobile/src/api/sseTransport.ts`
- Test: `mobile/src/api/__tests__/sse.test.ts`、`mobile/src/api/__tests__/stream.test.ts`

**Interfaces:**
- Consumes: `jest.setup.ts` 里 `expo/fetch` 的替身。服务端行为（第 1 期规格第 12 节）：`GET /api/v1/stream?topics=…`，`text/event-stream`，开头发注释 `: ok`，每 20 秒发 `: keep-alive`，事件为 `event: <name>` + `data: <json>`；401 表示令牌失效；`429 too_many_streams` 表示连接数超限。
- Produces:
  - `src/api/sse.ts`：

    ```ts
    export interface SseMessage { event: string; data: string; id: string | null }  // event defaults to 'message'
    export interface SseParser { push(chunk: string): void }
    export function createSseParser(onMessage: (message: SseMessage) => void): SseParser;
    ```
  - `src/api/stream.ts`：

    ```ts
    export type StreamState = 'connecting' | 'open' | 'reconnecting' | 'closed';
    export interface StreamEvent { event: string; data: unknown }   // data is the parsed JSON, or the raw string if it is not JSON
    export interface StreamReader { read(): Promise<{ done: boolean; value?: Uint8Array }>; cancel(): Promise<void> }
    export interface StreamResponse { status: number; body: { getReader(): StreamReader } | null }
    export type StreamTransport = (url: string, init: { headers: Record<string, string>; signal: AbortSignal }) => Promise<StreamResponse>;
    export interface HubStreamOptions {
      url: string;
      getToken: () => string | null | Promise<string | null>;
      onEvent: (event: StreamEvent) => void;
      onState?: (state: StreamState) => void;
      onUnauthorized?: () => void;
      transport?: StreamTransport;                     // default: fetchTransport (expo/fetch)
      backoff?: { baseMs: number; maxMs: number };     // default 1000 / 30000
      idleTimeoutMs?: number;                          // default 45000
      random?: () => number;                           // default Math.random
    }
    export interface HubStream { close(): void }
    export function reconnectDelay(attempt: number, baseMs: number, maxMs: number, random: number): number;
    export function openHubStream(options: HubStreamOptions): HubStream;
    ```
  - `src/api/sseTransport.ts`：`export const fetchTransport: StreamTransport`。
  - 行为：断线后按 `min(maxMs, baseMs × 2^(attempt−1)) × (0.5 + random × 0.5)` 等待再连，连上后 `attempt` 归零；状态码 400、401、403、404 不重连（401 另外调用 `onUnauthorized`）；其余非 200（含 429、5xx）与网络错误都会重连；超过 `idleTimeoutMs` 没有收到任何字节（含保活注释）视为断线；`close()` 后不再有任何回调之外的动作，最终状态为 `closed`。

- [ ] **Step 1: 写失败的测试（解析器）**

创建 `mobile/src/api/__tests__/sse.test.ts`：

```ts
import { createSseParser, type SseMessage } from '../sse';

function collect() {
  const messages: SseMessage[] = [];
  const parser = createSseParser((m) => messages.push(m));
  return { messages, parser };
}

describe('createSseParser', () => {
  it('parses an event with a name and data', () => {
    const { messages, parser } = collect();
    parser.push('event: device.status\ndata: {"id":1}\n\n');
    expect(messages).toEqual([{ event: 'device.status', data: '{"id":1}', id: null }]);
  });

  it('defaults the event name to message and joins data lines', () => {
    const { messages, parser } = collect();
    parser.push('data: a\ndata: b\n\n');
    expect(messages).toEqual([{ event: 'message', data: 'a\nb', id: null }]);
  });

  it('ignores comments and does not dispatch without data', () => {
    const { messages, parser } = collect();
    parser.push(': ok\n\n: keep-alive\n\nevent: ping\n\n');
    expect(messages).toEqual([]);
  });

  it('handles chunks that split lines and CRLF pairs', () => {
    const { messages, parser } = collect();
    parser.push('event: al');
    parser.push('ert.fired\r');
    parser.push('\ndata: {"id"');
    parser.push(':9}\r\n\r');
    expect(messages).toEqual([]);
    parser.push('\n');
    expect(messages).toEqual([{ event: 'alert.fired', data: '{"id":9}', id: null }]);
  });

  it('keeps the last id and resets the event name after each message', () => {
    const { messages, parser } = collect();
    parser.push('id: 7\nevent: a\ndata: 1\n\ndata: 2\n\n');
    expect(messages).toEqual([
      { event: 'a', data: '1', id: '7' },
      { event: 'message', data: '2', id: '7' },
    ]);
  });

  it('strips one leading space only and accepts fields without a colon', () => {
    const { messages, parser } = collect();
    parser.push('data:  two spaces\n\ndata\n\n');
    expect(messages).toEqual([
      { event: 'message', data: ' two spaces', id: null },
      { event: 'message', data: '', id: null },
    ]);
  });
});
```

- [ ] **Step 2: 写失败的测试（连接与重连）**

创建 `mobile/src/api/__tests__/stream.test.ts`：

```ts
import { openHubStream, reconnectDelay, type StreamEvent, type StreamState, type StreamTransport } from '../stream';

interface Script {
  /** 0 means the transport itself rejects (network down). */
  status: number;
  chunks?: string[];
  /** After the chunks: 'close' ends the body, 'hang' waits until aborted. */
  end?: 'close' | 'hang';
}

const encoder = new TextEncoder();

function scripted(scripts: Script[]) {
  const calls: { url: string; headers: Record<string, string> }[] = [];
  const transport: StreamTransport = async (url, init) => {
    calls.push({ url, headers: init.headers });
    const script = scripts[Math.min(calls.length - 1, scripts.length - 1)];
    if (script.status === 0) throw new Error('network down');
    if (script.status !== 200) return { status: script.status, body: null };
    const queue = [...(script.chunks ?? [])];
    return {
      status: 200,
      body: {
        getReader: () => ({
          read: () => {
            const next = queue.shift();
            if (next !== undefined) return Promise.resolve({ done: false, value: encoder.encode(next) });
            if (script.end === 'hang') {
              return new Promise<{ done: boolean; value?: Uint8Array }>((_resolve, reject) => {
                init.signal.addEventListener('abort', () => reject(new Error('aborted')));
              });
            }
            return Promise.resolve({ done: true });
          },
          cancel: () => Promise.resolve(),
        }),
      },
    };
  };
  return { calls, transport };
}

function open(scripts: Script[], extra: { idleTimeoutMs?: number } = {}) {
  const { calls, transport } = scripted(scripts);
  const events: StreamEvent[] = [];
  const states: StreamState[] = [];
  const onUnauthorized = jest.fn();
  const stream = openHubStream({
    url: 'http://hub/api/v1/stream?topics=overview',
    getToken: () => 'ovp_mob_abc',
    onEvent: (e) => events.push(e),
    onState: (s) => states.push(s),
    onUnauthorized,
    transport,
    random: () => 1,
    ...extra,
  });
  return { calls, events, states, onUnauthorized, stream };
}

const flush = () => jest.advanceTimersByTimeAsync(0);

describe('reconnectDelay', () => {
  it('doubles up to the cap and applies jitter', () => {
    expect(reconnectDelay(1, 1000, 30000, 1)).toBe(1000);
    expect(reconnectDelay(2, 1000, 30000, 1)).toBe(2000);
    expect(reconnectDelay(3, 1000, 30000, 1)).toBe(4000);
    expect(reconnectDelay(10, 1000, 30000, 1)).toBe(30000);
    expect(reconnectDelay(1, 1000, 30000, 0)).toBe(500);
  });
});

describe('openHubStream', () => {
  beforeEach(() => {
    jest.useFakeTimers();
  });

  afterEach(() => {
    jest.useRealTimers();
  });

  it('sends the token and delivers parsed events', async () => {
    const s = open([
      {
        status: 200,
        chunks: [': ok\n\n', 'event: device.status\ndata: {"id":1,"online":true,"last_seen":5}\n\n', 'data: plain\n\n'],
        end: 'hang',
      },
    ]);
    await flush();
    expect(s.calls).toHaveLength(1);
    expect(s.calls[0].url).toBe('http://hub/api/v1/stream?topics=overview');
    expect(s.calls[0].headers).toEqual({
      Accept: 'text/event-stream',
      'Cache-Control': 'no-cache',
      Authorization: 'Bearer ovp_mob_abc',
    });
    expect(s.events).toEqual([
      { event: 'device.status', data: { id: 1, online: true, last_seen: 5 } },
      { event: 'message', data: 'plain' },
    ]);
    expect(s.states).toEqual(['connecting', 'open']);

    s.stream.close();
    await flush();
    expect(s.states).toEqual(['connecting', 'open', 'closed']);
  });

  it('reconnects after the server closes the stream', async () => {
    const s = open([
      { status: 200, chunks: ['data: 1\n\n'], end: 'close' },
      { status: 200, chunks: ['data: 2\n\n'], end: 'hang' },
    ]);
    await flush();
    expect(s.calls).toHaveLength(1);
    expect(s.states).toEqual(['connecting', 'open', 'reconnecting']);

    await jest.advanceTimersByTimeAsync(999);
    expect(s.calls).toHaveLength(1);
    await jest.advanceTimersByTimeAsync(1);
    expect(s.calls).toHaveLength(2);
    expect(s.events).toEqual([
      { event: 'message', data: 1 },
      { event: 'message', data: 2 },
    ]);
    expect(s.states).toEqual(['connecting', 'open', 'reconnecting', 'open']);
    s.stream.close();
    await flush();
  });

  it('backs off exponentially while the network is down', async () => {
    const s = open([{ status: 0 }]);
    await flush();
    expect(s.calls).toHaveLength(1);
    await jest.advanceTimersByTimeAsync(1000);
    expect(s.calls).toHaveLength(2);
    await jest.advanceTimersByTimeAsync(1999);
    expect(s.calls).toHaveLength(2);
    await jest.advanceTimersByTimeAsync(1);
    expect(s.calls).toHaveLength(3);
    await jest.advanceTimersByTimeAsync(4000);
    expect(s.calls).toHaveLength(4);
    expect(s.states).toEqual(['connecting', 'reconnecting']);
    s.stream.close();
    await flush();
  });

  it('retries 429 and 5xx', async () => {
    const s = open([{ status: 429 }, { status: 503 }, { status: 200, end: 'hang' }]);
    await flush();
    await jest.advanceTimersByTimeAsync(1000);
    await jest.advanceTimersByTimeAsync(2000);
    expect(s.calls).toHaveLength(3);
    expect(s.states[s.states.length - 1]).toBe('open');
    s.stream.close();
    await flush();
  });

  it('stops on 401 and reports it', async () => {
    const s = open([{ status: 401 }]);
    await flush();
    await jest.advanceTimersByTimeAsync(60000);
    expect(s.calls).toHaveLength(1);
    expect(s.onUnauthorized).toHaveBeenCalledTimes(1);
    expect(s.states).toEqual(['connecting', 'closed']);
  });

  it('stops on 403 and 404 without reporting unauthorized', async () => {
    for (const status of [403, 404]) {
      const s = open([{ status }]);
      await flush();
      await jest.advanceTimersByTimeAsync(60000);
      expect(s.calls).toHaveLength(1);
      expect(s.onUnauthorized).not.toHaveBeenCalled();
      expect(s.states).toEqual(['connecting', 'closed']);
    }
  });

  it('treats silence longer than the idle timeout as a drop', async () => {
    const s = open(
      [
        { status: 200, chunks: [': ok\n\n'], end: 'hang' },
        { status: 200, end: 'hang' },
      ],
      { idleTimeoutMs: 45000 },
    );
    await flush();
    expect(s.states).toEqual(['connecting', 'open']);
    await jest.advanceTimersByTimeAsync(45000);
    expect(s.states).toEqual(['connecting', 'open', 'reconnecting']);
    await jest.advanceTimersByTimeAsync(1000);
    expect(s.calls).toHaveLength(2);
    s.stream.close();
    await flush();
  });

  it('does nothing after close', async () => {
    const s = open([{ status: 0 }]);
    await flush();
    s.stream.close();
    s.stream.close();
    await jest.advanceTimersByTimeAsync(120000);
    expect(s.calls).toHaveLength(1);
    expect(s.states[s.states.length - 1]).toBe('closed');
  });
});
```

- [ ] **Step 3: 运行测试，确认失败**

Run: `pnpm exec jest src/api/__tests__/sse.test.ts src/api/__tests__/stream.test.ts`

Expected: FAIL，`Cannot find module '../sse'` 与 `Cannot find module '../stream'`。

- [ ] **Step 4: 写解析器**

创建 `mobile/src/api/sse.ts`：

```ts
export interface SseMessage {
  /** Event name; "message" when the server sent none. */
  event: string;
  data: string;
  id: string | null;
}

export interface SseParser {
  push(chunk: string): void;
}

/**
 * Incremental parser for text/event-stream. Feed it decoded text in chunks of
 * any size; it calls onMessage once per complete event.
 */
export function createSseParser(onMessage: (message: SseMessage) => void): SseParser {
  let buffer = '';
  let event = '';
  let data: string[] = [];
  let id: string | null = null;

  function line(text: string): void {
    if (text === '') {
      if (data.length > 0) onMessage({ event: event || 'message', data: data.join('\n'), id });
      event = '';
      data = [];
      return;
    }
    if (text.startsWith(':')) return;
    const colon = text.indexOf(':');
    const field = colon === -1 ? text : text.slice(0, colon);
    let value = colon === -1 ? '' : text.slice(colon + 1);
    if (value.startsWith(' ')) value = value.slice(1);
    if (field === 'event') event = value;
    else if (field === 'data') data.push(value);
    else if (field === 'id') id = value;
  }

  return {
    push(chunk) {
      buffer += chunk;
      let start = 0;
      let i = 0;
      while (i < buffer.length) {
        const ch = buffer[i];
        if (ch === '\n') {
          line(buffer.slice(start, i));
          start = i + 1;
        } else if (ch === '\r') {
          // A CR at the very end may be the first half of CRLF: wait for more.
          if (i + 1 === buffer.length) break;
          line(buffer.slice(start, i));
          if (buffer[i + 1] === '\n') i += 1;
          start = i + 1;
        }
        i += 1;
      }
      buffer = buffer.slice(start);
    },
  };
}
```

- [ ] **Step 5: 写默认传输**

创建 `mobile/src/api/sseTransport.ts`：

```ts
import { fetch as expoFetch } from 'expo/fetch';

import type { StreamResponse, StreamTransport } from './stream';

/** Streams the response body with expo/fetch (WinterCG fetch with a readable body). */
export const fetchTransport: StreamTransport = async (url, init) => {
  const response = await expoFetch(url, { method: 'GET', headers: init.headers, signal: init.signal });
  return { status: response.status, body: response.body as unknown as StreamResponse['body'] };
};
```

- [ ] **Step 6: 写连接与重连**

创建 `mobile/src/api/stream.ts`：

```ts
import { createSseParser } from './sse';
import { fetchTransport } from './sseTransport';

export type StreamState = 'connecting' | 'open' | 'reconnecting' | 'closed';

export interface StreamEvent {
  event: string;
  /** Parsed JSON, or the raw string when the data is not JSON. */
  data: unknown;
}

export interface StreamReader {
  read(): Promise<{ done: boolean; value?: Uint8Array }>;
  cancel(): Promise<void>;
}

export interface StreamResponse {
  status: number;
  body: { getReader(): StreamReader } | null;
}

export type StreamTransport = (
  url: string,
  init: { headers: Record<string, string>; signal: AbortSignal },
) => Promise<StreamResponse>;

export interface HubStreamOptions {
  url: string;
  getToken: () => string | null | Promise<string | null>;
  onEvent: (event: StreamEvent) => void;
  onState?: (state: StreamState) => void;
  /** The hub answered 401: the token was revoked. The stream stops. */
  onUnauthorized?: () => void;
  transport?: StreamTransport;
  /** Default { baseMs: 1000, maxMs: 30000 }. */
  backoff?: { baseMs: number; maxMs: number };
  /** The hub sends a keep-alive comment every 20 s. Default 45000. */
  idleTimeoutMs?: number;
  random?: () => number;
}

export interface HubStream {
  close(): void;
}

// The request itself is wrong or not allowed; retrying cannot help.
const FATAL_STATUS = new Set([400, 401, 403, 404]);

export function reconnectDelay(attempt: number, baseMs: number, maxMs: number, random: number): number {
  const exponential = Math.min(maxMs, baseMs * 2 ** (attempt - 1));
  return Math.round(exponential * (0.5 + random * 0.5));
}

export function openHubStream(options: HubStreamOptions): HubStream {
  const transport = options.transport ?? fetchTransport;
  const baseMs = options.backoff?.baseMs ?? 1000;
  const maxMs = options.backoff?.maxMs ?? 30000;
  const idleMs = options.idleTimeoutMs ?? 45000;
  const random = options.random ?? Math.random;

  let closed = false;
  let state: StreamState | null = null;
  let controller: AbortController | null = null;
  let sleepTimer: ReturnType<typeof setTimeout> | null = null;
  let wake: (() => void) | null = null;

  function setState(next: StreamState): void {
    if (state === next) return;
    state = next;
    options.onState?.(next);
  }

  function sleep(ms: number): Promise<void> {
    return new Promise((resolve) => {
      wake = resolve;
      sleepTimer = setTimeout(resolve, ms);
    });
  }

  async function pump(reader: StreamReader, current: AbortController): Promise<void> {
    const decoder = new TextDecoder();
    const parser = createSseParser((message) => {
      let data: unknown = message.data;
      try {
        data = JSON.parse(message.data);
      } catch {
        // Not JSON: hand over the raw string.
      }
      if (!closed) options.onEvent({ event: message.event, data });
    });
    let idle: ReturnType<typeof setTimeout> | null = null;
    const arm = () => {
      if (idle) clearTimeout(idle);
      idle = setTimeout(() => current.abort(), idleMs);
    };
    arm();
    try {
      for (;;) {
        const { done, value } = await reader.read();
        if (done) return;
        arm();
        if (value) parser.push(decoder.decode(value, { stream: true }));
      }
    } finally {
      if (idle) clearTimeout(idle);
      try {
        // expo/fetch may throw here when the stream is already torn down.
        void reader.cancel().catch(() => undefined);
      } catch {
        // Ignore: the connection is gone either way.
      }
    }
  }

  async function run(): Promise<void> {
    let attempt = 0;
    while (!closed) {
      setState(attempt === 0 ? 'connecting' : 'reconnecting');
      const current = new AbortController();
      controller = current;
      let fatal = false;
      try {
        const token = await options.getToken();
        const headers: Record<string, string> = { Accept: 'text/event-stream', 'Cache-Control': 'no-cache' };
        if (token) headers.Authorization = `Bearer ${token}`;
        const response = await transport(options.url, { headers, signal: current.signal });
        if (response.status === 401) {
          fatal = true;
          if (!closed) options.onUnauthorized?.();
        } else if (FATAL_STATUS.has(response.status)) {
          fatal = true;
        } else if (response.status === 200 && response.body) {
          attempt = 0;
          setState('open');
          await pump(response.body.getReader(), current);
        }
      } catch {
        // Network error, abort or idle timeout: retry below.
      }
      controller = null;
      current.abort();
      if (closed || fatal) break;
      attempt += 1;
      setState('reconnecting');
      await sleep(reconnectDelay(attempt, baseMs, maxMs, random()));
    }
    setState('closed');
  }

  void run();

  return {
    close() {
      if (closed) return;
      closed = true;
      controller?.abort();
      if (sleepTimer) clearTimeout(sleepTimer);
      wake?.();
    },
  };
}
```

- [ ] **Step 7: 运行测试，确认通过**

Run: `pnpm exec jest src/api/__tests__/sse.test.ts src/api/__tests__/stream.test.ts`

Expected: PASS，两个文件全部通过。

- [ ] **Step 8: 类型检查、Lint、提交**

Run: `pnpm typecheck && pnpm lint`

Expected: 无错误。

```bash
git add mobile/src/api/sse.ts mobile/src/api/stream.ts mobile/src/api/sseTransport.ts mobile/src/api/__tests__/sse.test.ts mobile/src/api/__tests__/stream.test.ts
git commit -m "feat(mobile): add the SSE parser and a reconnecting hub stream"
```

（`expo/fetch` 在真机上的流式读取在任务 16 用真实服务端验证。）

---

### Task 6: 多服务端与偏好存储

令牌进 `expo-secure-store`，服务端列表与偏好进 AsyncStorage（zustand `persist`）。同一地址重复添加会替换原记录；收到 401 时记录保留但标记为已退出、令牌立即删除。

**Files:**
- Create: `mobile/src/stores/secureTokens.ts`、`mobile/src/stores/hubs.ts`、`mobile/src/stores/prefs.ts`、`mobile/src/stores/hydration.ts`
- Test: `mobile/src/stores/__tests__/secureTokens.test.ts`、`mobile/src/stores/__tests__/hubs.test.ts`、`mobile/src/stores/__tests__/prefs.test.ts`

**Interfaces:**
- Consumes: `Role`（`@/api/types`，`'viewer' | 'operator' | 'admin'`）；`jest.setup.ts` 里 `expo-secure-store`（内存实现，带 `__reset()`）与 AsyncStorage 的替身。
- Produces:
  - `src/stores/secureTokens.ts`：

    ```ts
    export interface HubTokens { token: string; widgetToken: string }
    export function tokenKey(hubId: string): string;                       // `ovp.hub.${hubId}`
    export function saveTokens(hubId: string, tokens: HubTokens): Promise<void>;
    export function loadTokens(hubId: string): Promise<HubTokens | null>;
    export function deleteTokens(hubId: string): Promise<void>;
    ```
  - `src/stores/hubs.ts`：

    ```ts
    export interface HubUser { id: number; username: string; role: Role }
    export interface HubRecord {
      id: string;                 // local id: letters and digits only; used in cache keys and the secure-store key
      baseUrl: string;            // normalized, no trailing slash
      name: string;               // hub name from the server, or the host
      instanceId: string | null;  // the hub's own id (matches data.hub in push payloads)
      version: string | null;
      user: HubUser;
      addedAt: number;            // Unix ms
      signedOut: boolean;         // true after a 401: tokens are gone, the user must add the hub again
    }
    export interface NewHub {
      baseUrl: string; name: string | null; instanceId: string | null; version: string | null;
      user: HubUser; tokens: HubTokens;
    }
    export interface HubsState {
      hubs: HubRecord[];
      activeHubId: string | null;
      addHub(input: NewHub): Promise<HubRecord>;      // same baseUrl replaces the record (id kept); becomes active
      removeHub(id: string): Promise<void>;           // deletes tokens; picks another active hub
      signOutHub(id: string): Promise<void>;          // marks signedOut synchronously, then deletes tokens
      setActiveHub(id: string): void;                 // ignored for unknown ids
      updateHub(id: string, patch: Partial<Pick<HubRecord, 'name' | 'instanceId' | 'version' | 'user'>>): void;
    }
    export const useHubs: UseBoundStore<…HubsState…>;  // zustand store, persisted under AsyncStorage key 'ovp.hubs.v1'
    export function selectActiveHub(state: Pick<HubsState, 'hubs' | 'activeHubId'>): HubRecord | null;
    export function useActiveHub(): HubRecord | null;
    export function getHubTokens(hubId: string): Promise<HubTokens | null>;   // memory cache, then secure storage
    export function getHubToken(hubId: string): Promise<string | null>;       // the ovp_mob_ token
    export function __resetHubsForTests(): void;
    ```
  - `src/stores/prefs.ts`：

    ```ts
    export type ThemeMode = 'system' | 'light' | 'dark';
    export type LanguagePref = 'system' | 'zh-CN' | 'en';
    export interface PrefsState {
      themeMode: ThemeMode;          // default 'system'
      language: LanguagePref;        // default 'system'
      setThemeMode(mode: ThemeMode): void;
      setLanguage(language: LanguagePref): void;
    }
    export const usePrefs: UseBoundStore<…PrefsState…>;   // persisted under 'ovp.prefs.v1'
    export function __resetPrefsForTests(): void;
    ```
  - `src/stores/hydration.ts`：`useStoresHydrated(): boolean`（两个 store 都从 AsyncStorage 读完后为 `true`）。

- [ ] **Step 1: 写失败的测试（安全存储）**

创建 `mobile/src/stores/__tests__/secureTokens.test.ts`：

```ts
import * as SecureStore from 'expo-secure-store';

import { deleteTokens, loadTokens, saveTokens, tokenKey } from '../secureTokens';

const TOKENS = { token: 'ovp_mob_' + 'a'.repeat(43), widgetToken: 'ovp_wgt_' + 'b'.repeat(43) };

beforeEach(() => {
  (jest.requireMock('expo-secure-store') as { __reset(): void }).__reset();
});

describe('secureTokens', () => {
  it('uses keys that SecureStore accepts', () => {
    expect(tokenKey('h1abc')).toBe('ovp.hub.h1abc');
    expect(tokenKey('h1abc')).toMatch(/^[A-Za-z0-9._-]+$/);
  });

  it('round-trips both tokens', async () => {
    await saveTokens('h1', TOKENS);
    expect(await loadTokens('h1')).toEqual(TOKENS);
    expect(await loadTokens('h2')).toBeNull();
  });

  it('keeps the entry readable after the first unlock', async () => {
    await saveTokens('h1', TOKENS);
    expect(SecureStore.setItemAsync).toHaveBeenCalledWith('ovp.hub.h1', JSON.stringify(TOKENS), {
      keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK,
    });
  });

  it('returns null for a corrupted entry', async () => {
    await SecureStore.setItemAsync('ovp.hub.h1', 'not json');
    expect(await loadTokens('h1')).toBeNull();
    await SecureStore.setItemAsync('ovp.hub.h1', JSON.stringify({ token: 1 }));
    expect(await loadTokens('h1')).toBeNull();
  });

  it('deletes', async () => {
    await saveTokens('h1', TOKENS);
    await deleteTokens('h1');
    expect(await loadTokens('h1')).toBeNull();
  });
});
```

- [ ] **Step 2: 写失败的测试（服务端列表）**

创建 `mobile/src/stores/__tests__/hubs.test.ts`：

```ts
import AsyncStorage from '@react-native-async-storage/async-storage';

import { __resetHubsForTests, getHubToken, getHubTokens, selectActiveHub, useHubs, type NewHub } from '../hubs';
import { loadTokens, saveTokens } from '../secureTokens';

function newHub(baseUrl: string, suffix = 'a'): NewHub {
  return {
    baseUrl,
    name: null,
    instanceId: 'inst-1',
    version: '0.4.0',
    user: { id: 1, username: 'admin', role: 'admin' },
    tokens: { token: 'ovp_mob_' + suffix.repeat(43), widgetToken: 'ovp_wgt_' + suffix.repeat(43) },
  };
}

beforeEach(async () => {
  __resetHubsForTests();
  await AsyncStorage.clear();
  (jest.requireMock('expo-secure-store') as { __reset(): void }).__reset();
});

describe('hubs store', () => {
  it('adds a hub, makes it active and keeps the tokens out of AsyncStorage', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));

    expect(hub.id).toMatch(/^[A-Za-z0-9]+$/);
    expect(hub.name).toBe('mon.example.com');
    expect(hub.signedOut).toBe(false);
    expect(useHubs.getState().activeHubId).toBe(hub.id);
    expect(selectActiveHub(useHubs.getState())).toEqual(hub);

    expect(await getHubToken(hub.id)).toBe('ovp_mob_' + 'a'.repeat(43));
    expect(await loadTokens(hub.id)).toEqual(newHub('x').tokens);

    const persisted = (await AsyncStorage.getItem('ovp.hubs.v1')) ?? '';
    expect(persisted).toContain('https://mon.example.com');
    expect(persisted).not.toContain('ovp_mob_');
    expect(persisted).not.toContain('ovp_wgt_');
  });

  it('uses the server name when there is one', async () => {
    const hub = await useHubs.getState().addHub({ ...newHub('https://mon.example.com'), name: 'Home' });
    expect(hub.name).toBe('Home');
  });

  it('replaces the record when the same address is added again', async () => {
    const first = await useHubs.getState().addHub(newHub('https://mon.example.com', 'a'));
    await useHubs.getState().signOutHub(first.id);
    const second = await useHubs.getState().addHub(newHub('https://mon.example.com', 'b'));

    expect(second.id).toBe(first.id);
    expect(second.addedAt).toBe(first.addedAt);
    expect(second.signedOut).toBe(false);
    expect(useHubs.getState().hubs).toHaveLength(1);
    expect(await getHubToken(first.id)).toBe('ovp_mob_' + 'b'.repeat(43));
  });

  it('switches the active hub', async () => {
    const a = await useHubs.getState().addHub(newHub('https://a.example.com'));
    const b = await useHubs.getState().addHub(newHub('https://b.example.com'));
    expect(useHubs.getState().activeHubId).toBe(b.id);
    useHubs.getState().setActiveHub(a.id);
    expect(useHubs.getState().activeHubId).toBe(a.id);
    useHubs.getState().setActiveHub('missing');
    expect(useHubs.getState().activeHubId).toBe(a.id);
  });

  it('removes a hub, deletes its tokens and picks another active hub', async () => {
    const a = await useHubs.getState().addHub(newHub('https://a.example.com'));
    const b = await useHubs.getState().addHub(newHub('https://b.example.com'));
    await useHubs.getState().removeHub(b.id);

    expect(useHubs.getState().hubs.map((h) => h.id)).toEqual([a.id]);
    expect(useHubs.getState().activeHubId).toBe(a.id);
    expect(await getHubTokens(b.id)).toBeNull();

    await useHubs.getState().removeHub(a.id);
    expect(useHubs.getState().activeHubId).toBeNull();
  });

  it('signs a hub out: the record stays, the tokens go', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    const pending = useHubs.getState().signOutHub(hub.id);
    // The flag flips before the secure-store call finishes.
    expect(useHubs.getState().hubs[0].signedOut).toBe(true);
    await pending;

    expect(useHubs.getState().hubs).toHaveLength(1);
    expect(useHubs.getState().activeHubId).toBe(hub.id);
    expect(await getHubToken(hub.id)).toBeNull();
    expect(await loadTokens(hub.id)).toBeNull();
  });

  it('updates hub details', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    useHubs.getState().updateHub(hub.id, { name: 'Lab', version: '0.5.0' });
    expect(useHubs.getState().hubs[0]).toMatchObject({ name: 'Lab', version: '0.5.0', baseUrl: 'https://mon.example.com' });
  });

  it('loads tokens from secure storage when they are not cached', async () => {
    await saveTokens('hx', { token: 'ovp_mob_x', widgetToken: 'ovp_wgt_x' });
    expect(await getHubToken('hx')).toBe('ovp_mob_x');
    expect(await getHubToken('nope')).toBeNull();
  });
});
```

- [ ] **Step 3: 写失败的测试（偏好与水合）**

创建 `mobile/src/stores/__tests__/prefs.test.ts`：

```ts
import AsyncStorage from '@react-native-async-storage/async-storage';
import { renderHook, waitFor } from '@testing-library/react-native';

import { useStoresHydrated } from '../hydration';
import { __resetPrefsForTests, usePrefs } from '../prefs';

beforeEach(async () => {
  __resetPrefsForTests();
  await AsyncStorage.clear();
});

describe('prefs store', () => {
  it('defaults to following the system', () => {
    expect(usePrefs.getState().themeMode).toBe('system');
    expect(usePrefs.getState().language).toBe('system');
  });

  it('persists changes', async () => {
    usePrefs.getState().setThemeMode('dark');
    usePrefs.getState().setLanguage('zh-CN');
    expect(usePrefs.getState()).toMatchObject({ themeMode: 'dark', language: 'zh-CN' });

    const persisted = JSON.parse((await AsyncStorage.getItem('ovp.prefs.v1')) ?? '{}');
    expect(persisted.state).toEqual({ themeMode: 'dark', language: 'zh-CN' });
  });
});

describe('useStoresHydrated', () => {
  it('becomes true once both stores have read AsyncStorage', async () => {
    const { result } = await renderHook(() => useStoresHydrated());
    await waitFor(() => expect(result.current).toBe(true));
  });
});
```

- [ ] **Step 4: 运行测试，确认失败**

Run: `pnpm exec jest src/stores`

Expected: 三个文件都 FAIL（`Cannot find module '../secureTokens'`、`'../hubs'`、`'../prefs'`）。

- [ ] **Step 5: 写 `secureTokens.ts`**

创建 `mobile/src/stores/secureTokens.ts`：

```ts
import * as SecureStore from 'expo-secure-store';

export interface HubTokens {
  /** ovp_mob_… — acts as the user. */
  token: string;
  /** ovp_wgt_… — may only read the mobile summary. */
  widgetToken: string;
}

// Readable after the first unlock so background work (widgets, push handling)
// can use the tokens while the phone is locked.
const OPTIONS: SecureStore.SecureStoreOptions = {
  keychainAccessible: SecureStore.AFTER_FIRST_UNLOCK,
};

/** SecureStore keys may only contain letters, digits, ".", "-" and "_". */
export function tokenKey(hubId: string): string {
  return `ovp.hub.${hubId}`;
}

export async function saveTokens(hubId: string, tokens: HubTokens): Promise<void> {
  await SecureStore.setItemAsync(tokenKey(hubId), JSON.stringify(tokens), OPTIONS);
}

export async function loadTokens(hubId: string): Promise<HubTokens | null> {
  const raw = await SecureStore.getItemAsync(tokenKey(hubId), OPTIONS);
  if (!raw) return null;
  try {
    const value = JSON.parse(raw) as { token?: unknown; widgetToken?: unknown };
    if (typeof value.token === 'string' && typeof value.widgetToken === 'string') {
      return { token: value.token, widgetToken: value.widgetToken };
    }
  } catch {
    // Corrupted entry: treat it as missing.
  }
  return null;
}

export async function deleteTokens(hubId: string): Promise<void> {
  await SecureStore.deleteItemAsync(tokenKey(hubId), OPTIONS);
}
```

- [ ] **Step 6: 写 `hubs.ts`**

创建 `mobile/src/stores/hubs.ts`：

```ts
import AsyncStorage from '@react-native-async-storage/async-storage';
import { create } from 'zustand';
import { createJSONStorage, persist } from 'zustand/middleware';

import type { Role } from '@/api/types';

import { deleteTokens, loadTokens, saveTokens, type HubTokens } from './secureTokens';

export interface HubUser {
  id: number;
  username: string;
  role: Role;
}

export interface HubRecord {
  /** Local id (letters and digits). Used in query keys and the secure-store key. */
  id: string;
  /** Normalized base URL without a trailing slash. */
  baseUrl: string;
  name: string;
  /** The hub's own instance id; push payloads carry it as data.hub. */
  instanceId: string | null;
  version: string | null;
  user: HubUser;
  addedAt: number;
  /** True after the hub answered 401: the tokens are gone and the user must add it again. */
  signedOut: boolean;
}

export interface NewHub {
  baseUrl: string;
  name: string | null;
  instanceId: string | null;
  version: string | null;
  user: HubUser;
  tokens: HubTokens;
}

export interface HubsState {
  hubs: HubRecord[];
  activeHubId: string | null;
  addHub(input: NewHub): Promise<HubRecord>;
  removeHub(id: string): Promise<void>;
  signOutHub(id: string): Promise<void>;
  setActiveHub(id: string): void;
  updateHub(id: string, patch: Partial<Pick<HubRecord, 'name' | 'instanceId' | 'version' | 'user'>>): void;
}

// Tokens live in secure storage; this is only a per-process cache.
const tokenCache = new Map<string, HubTokens>();

function newId(): string {
  return `h${Date.now().toString(36)}${Math.floor(Math.random() * 0xffffff).toString(36)}`;
}

function hostOf(baseUrl: string): string {
  return baseUrl.replace(/^https?:\/\//, '').replace(/\/.*$/, '');
}

export const useHubs = create<HubsState>()(
  persist(
    (set, get) => ({
      hubs: [],
      activeHubId: null,

      async addHub(input) {
        const existing = get().hubs.find((h) => h.baseUrl === input.baseUrl);
        const record: HubRecord = {
          id: existing?.id ?? newId(),
          baseUrl: input.baseUrl,
          name: input.name ?? hostOf(input.baseUrl),
          instanceId: input.instanceId,
          version: input.version,
          user: input.user,
          addedAt: existing?.addedAt ?? Date.now(),
          signedOut: false,
        };
        await saveTokens(record.id, input.tokens);
        tokenCache.set(record.id, input.tokens);
        set((state) => ({
          hubs: existing ? state.hubs.map((h) => (h.id === record.id ? record : h)) : [...state.hubs, record],
          activeHubId: record.id,
        }));
        return record;
      },

      async removeHub(id) {
        tokenCache.delete(id);
        set((state) => {
          const hubs = state.hubs.filter((h) => h.id !== id);
          const next = hubs.find((h) => !h.signedOut) ?? hubs[0] ?? null;
          return { hubs, activeHubId: state.activeHubId === id ? (next?.id ?? null) : state.activeHubId };
        });
        await deleteTokens(id);
      },

      async signOutHub(id) {
        if (!get().hubs.some((h) => h.id === id && !h.signedOut)) return;
        tokenCache.delete(id);
        set((state) => ({ hubs: state.hubs.map((h) => (h.id === id ? { ...h, signedOut: true } : h)) }));
        await deleteTokens(id);
      },

      setActiveHub(id) {
        if (get().hubs.some((h) => h.id === id)) set({ activeHubId: id });
      },

      updateHub(id, patch) {
        set((state) => ({ hubs: state.hubs.map((h) => (h.id === id ? { ...h, ...patch } : h)) }));
      },
    }),
    {
      name: 'ovp.hubs.v1',
      version: 1,
      storage: createJSONStorage(() => AsyncStorage),
      partialize: (state) => ({ hubs: state.hubs, activeHubId: state.activeHubId }),
    },
  ),
);

export function selectActiveHub(state: Pick<HubsState, 'hubs' | 'activeHubId'>): HubRecord | null {
  return state.hubs.find((h) => h.id === state.activeHubId) ?? null;
}

export function useActiveHub(): HubRecord | null {
  return useHubs(selectActiveHub);
}

export async function getHubTokens(hubId: string): Promise<HubTokens | null> {
  const cached = tokenCache.get(hubId);
  if (cached) return cached;
  const loaded = await loadTokens(hubId);
  if (loaded) tokenCache.set(hubId, loaded);
  return loaded;
}

export async function getHubToken(hubId: string): Promise<string | null> {
  return (await getHubTokens(hubId))?.token ?? null;
}

export function __resetHubsForTests(): void {
  tokenCache.clear();
  useHubs.setState({ hubs: [], activeHubId: null });
}
```

- [ ] **Step 7: 写 `prefs.ts` 与 `hydration.ts`**

创建 `mobile/src/stores/prefs.ts`：

```ts
import AsyncStorage from '@react-native-async-storage/async-storage';
import { create } from 'zustand';
import { createJSONStorage, persist } from 'zustand/middleware';

export type ThemeMode = 'system' | 'light' | 'dark';
export type LanguagePref = 'system' | 'zh-CN' | 'en';

export interface PrefsState {
  themeMode: ThemeMode;
  language: LanguagePref;
  setThemeMode(mode: ThemeMode): void;
  setLanguage(language: LanguagePref): void;
}

// Non-secret preferences. Later plans add fields here; zustand merges the
// persisted object over the defaults, so new fields need no migration.
export const usePrefs = create<PrefsState>()(
  persist(
    (set) => ({
      themeMode: 'system',
      language: 'system',
      setThemeMode: (themeMode) => set({ themeMode }),
      setLanguage: (language) => set({ language }),
    }),
    {
      name: 'ovp.prefs.v1',
      version: 1,
      storage: createJSONStorage(() => AsyncStorage),
      partialize: (state) => ({ themeMode: state.themeMode, language: state.language }),
    },
  ),
);

export function __resetPrefsForTests(): void {
  usePrefs.setState({ themeMode: 'system', language: 'system' });
}
```

创建 `mobile/src/stores/hydration.ts`：

```ts
import { useEffect, useState } from 'react';

import { useHubs } from './hubs';
import { usePrefs } from './prefs';

function allHydrated(): boolean {
  return useHubs.persist.hasHydrated() && usePrefs.persist.hasHydrated();
}

/** True once the persisted stores have been read from AsyncStorage. */
export function useStoresHydrated(): boolean {
  const [ready, setReady] = useState(allHydrated);

  useEffect(() => {
    const check = () => setReady(allHydrated());
    const offHubs = useHubs.persist.onFinishHydration(check);
    const offPrefs = usePrefs.persist.onFinishHydration(check);
    check();
    return () => {
      offHubs();
      offPrefs();
    };
  }, []);

  return ready;
}
```

- [ ] **Step 8: 运行测试，确认通过**

Run: `pnpm exec jest src/stores`

Expected: PASS，三个文件全部通过。

- [ ] **Step 9: 类型检查、Lint、提交**

Run: `pnpm typecheck && pnpm lint`

Expected: 无错误。

```bash
git add mobile/src/stores
git commit -m "feat(mobile): add the multi-hub store, secure token storage and preferences"
```

---

### Task 7: 会话粘合：按服务端的客户端、查询缓存键、前台 SSE Hook

把任务 4–6 接在一起：`apiForHub()` 给出带该服务端令牌的客户端，401 时让该服务端退出登录；查询缓存键统一带服务端 ID，服务端被移除或退出时清掉它的缓存；`useHubStream()` 只在前台保持 SSE。

**Files:**
- Create: `mobile/src/api/query.ts`、`mobile/src/api/session.ts`、`mobile/src/api/useHubStream.ts`
- Test: `mobile/src/api/__tests__/session.test.ts`、`mobile/src/api/__tests__/useHubStream.test.ts`

**Interfaces:**
- Consumes:
  - `@/api/client`：`createApiClient(options: { baseUrl: string; getToken?: () => string | null | Promise<string | null>; onUnauthorized?: () => void }): ApiClient`、`buildUrl(baseUrl: string, path: string, query?: Record<string, …>): string`、类型 `ApiClient`（有 `baseUrl`、`get<T>(path, options?)` 等）。
  - `@/api/errors`：`isApiError(e): e is ApiError`（`ApiError` 有 `kind: 'http' | 'network' | 'timeout' | 'aborted' | 'bad_response'` 与 `status: number`）。
  - `@/api/stream`：`openHubStream(options: { url: string; getToken: () => Promise<string | null>; onEvent: (e: StreamEvent) => void; onState?: (s: StreamState) => void; onUnauthorized?: () => void }): { close(): void }`；类型 `StreamEvent = { event: string; data: unknown }`、`StreamState = 'connecting' | 'open' | 'reconnecting' | 'closed'`。
  - `@/stores/hubs`：`useHubs`（zustand；`getState().signOutHub(id): Promise<void>`、`subscribe((state, prev) => void)`）、`useActiveHub(): HubRecord | null`、`getHubToken(hubId): Promise<string | null>`、类型 `HubRecord`（`id`、`baseUrl`、`signedOut`）。
- Produces:
  - `src/api/query.ts`：`queryClient: QueryClient`（`staleTime` 10 秒；4xx 不重试，其余最多重试 2 次）；`hubQueryKey(hubId: string, ...parts: readonly unknown[]): readonly unknown[]`（返回 `['hub', hubId, ...parts]`）。
  - `src/api/session.ts`：`apiForHub(hub: Pick<HubRecord, 'id' | 'baseUrl'>): ApiClient`（按服务端缓存实例）；`publicApi(baseUrl: string): ApiClient`（不带令牌）；`useApi(): ApiClient | null`（当前服务端；没有或已退出时为 `null`）。导入该模块即注册对 `useHubs` 的订阅：某服务端被移除或变为 `signedOut` 时，丢弃它的客户端并 `removeQueries({ queryKey: ['hub', id] })`。
  - `src/api/useHubStream.ts`：`streamUrl(baseUrl: string, topics: readonly string[]): string`；`useHubStream(topics: readonly string[], onEvent: (event: StreamEvent) => void): StreamState`。

- [ ] **Step 1: 写失败的测试（会话）**

创建 `mobile/src/api/__tests__/session.test.ts`：

```ts
import AsyncStorage from '@react-native-async-storage/async-storage';
import { renderHook } from '@testing-library/react-native';

import { __resetHubsForTests, getHubToken, useHubs, type NewHub } from '@/stores/hubs';

import { hubQueryKey, queryClient } from '../query';
import { apiForHub, publicApi, useApi } from '../session';

const fetchMock = jest.fn();

function respond(status: number, body?: unknown) {
  return {
    status,
    headers: { get: () => null },
    text: async () => (body === undefined ? '' : JSON.stringify(body)),
  };
}

function newHub(baseUrl: string): NewHub {
  return {
    baseUrl,
    name: null,
    instanceId: null,
    version: null,
    user: { id: 1, username: 'admin', role: 'admin' },
    tokens: { token: 'ovp_mob_token', widgetToken: 'ovp_wgt_token' },
  };
}

beforeEach(async () => {
  __resetHubsForTests();
  await AsyncStorage.clear();
  (jest.requireMock('expo-secure-store') as { __reset(): void }).__reset();
  queryClient.clear();
  fetchMock.mockReset();
  (globalThis as { fetch: unknown }).fetch = fetchMock;
});

describe('hubQueryKey', () => {
  it('prefixes every key with the hub id', () => {
    expect(hubQueryKey('h1', 'overview')).toEqual(['hub', 'h1', 'overview']);
    expect(hubQueryKey('h1', 'device', 12, { range: '1h' })).toEqual(['hub', 'h1', 'device', 12, { range: '1h' }]);
  });
});

describe('apiForHub', () => {
  it('sends the hub token to the hub address', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    fetchMock.mockResolvedValue(respond(200, { ok: true }));

    await apiForHub(hub).get('/api/v1/me');

    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe('https://mon.example.com/api/v1/me');
    expect(init.headers.Authorization).toBe('Bearer ovp_mob_token');
  });

  it('reuses the client of a hub', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    expect(apiForHub(hub)).toBe(apiForHub(hub));
    expect(apiForHub({ id: hub.id, baseUrl: 'https://other.example.com' })).not.toBe(apiForHub(hub));
  });

  it('signs the hub out on 401 and drops its cached data only', async () => {
    const a = await useHubs.getState().addHub(newHub('https://a.example.com'));
    const b = await useHubs.getState().addHub(newHub('https://b.example.com'));
    queryClient.setQueryData(hubQueryKey(a.id, 'overview'), { n: 1 });
    queryClient.setQueryData(hubQueryKey(b.id, 'overview'), { n: 2 });
    fetchMock.mockResolvedValue(respond(401, { error: { code: 'unauthorized', message: 'revoked' } }));

    await expect(apiForHub(a).get('/api/v1/me')).rejects.toMatchObject({ status: 401, code: 'unauthorized' });

    const record = useHubs.getState().hubs.find((h) => h.id === a.id);
    expect(record?.signedOut).toBe(true);
    expect(await getHubToken(a.id)).toBeNull();
    expect(queryClient.getQueryData(hubQueryKey(a.id, 'overview'))).toBeUndefined();
    expect(queryClient.getQueryData(hubQueryKey(b.id, 'overview'))).toEqual({ n: 2 });
  });

  it('drops cached data when a hub is removed', async () => {
    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    queryClient.setQueryData(hubQueryKey(hub.id, 'overview'), { n: 1 });
    await useHubs.getState().removeHub(hub.id);
    expect(queryClient.getQueryData(hubQueryKey(hub.id, 'overview'))).toBeUndefined();
  });
});

describe('publicApi', () => {
  it('sends no token', async () => {
    fetchMock.mockResolvedValue(respond(200, {}));
    await publicApi('https://mon.example.com/').post('/api/v1/mobile/login', { username: 'a' });
    const [url, init] = fetchMock.mock.calls[0];
    expect(url).toBe('https://mon.example.com/api/v1/mobile/login');
    expect(init.headers.Authorization).toBeUndefined();
  });
});

describe('useApi', () => {
  it('is null without a usable hub and a client otherwise', async () => {
    const empty = await renderHook(() => useApi());
    expect(empty.result.current).toBeNull();
    await empty.unmount();

    const hub = await useHubs.getState().addHub(newHub('https://mon.example.com'));
    const active = await renderHook(() => useApi());
    expect(active.result.current?.baseUrl).toBe('https://mon.example.com');
    await active.unmount();

    await useHubs.getState().signOutHub(hub.id);
    const signedOut = await renderHook(() => useApi());
    expect(signedOut.result.current).toBeNull();
  });
});
```

- [ ] **Step 2: 写失败的测试（前台 SSE Hook）**

创建 `mobile/src/api/__tests__/useHubStream.test.ts`：

```ts
import AsyncStorage from '@react-native-async-storage/async-storage';
import { act, renderHook } from '@testing-library/react-native';
import { AppState, type AppStateStatus } from 'react-native';

import { __resetHubsForTests, useHubs } from '@/stores/hubs';

import { openHubStream } from '../stream';
import { streamUrl, useHubStream } from '../useHubStream';

jest.mock('../stream', () => ({
  openHubStream: jest.fn(),
}));

const openMock = openHubStream as jest.Mock;
const closeMock = jest.fn();
let appStateListener: ((next: AppStateStatus) => void) | null = null;

beforeEach(async () => {
  __resetHubsForTests();
  await AsyncStorage.clear();
  (jest.requireMock('expo-secure-store') as { __reset(): void }).__reset();
  openMock.mockReset();
  openMock.mockReturnValue({ close: closeMock });
  appStateListener = null;
  Object.defineProperty(AppState, 'currentState', { value: 'active', configurable: true, writable: true });
  jest.spyOn(AppState, 'addEventListener').mockImplementation((_type, listener) => {
    appStateListener = listener as (next: AppStateStatus) => void;
    return { remove: jest.fn() } as never;
  });
});

afterEach(() => {
  jest.restoreAllMocks();
});

async function addHub() {
  return useHubs.getState().addHub({
    baseUrl: 'https://mon.example.com',
    name: null,
    instanceId: null,
    version: null,
    user: { id: 1, username: 'admin', role: 'admin' },
    tokens: { token: 'ovp_mob_token', widgetToken: 'ovp_wgt_token' },
  });
}

describe('streamUrl', () => {
  it('joins the topics', () => {
    expect(streamUrl('https://mon.example.com', ['overview', 'device:12'])).toBe(
      'https://mon.example.com/api/v1/stream?topics=overview%2Cdevice%3A12',
    );
  });
});

describe('useHubStream', () => {
  it('does not connect without a hub or without topics', async () => {
    await renderHook(() => useHubStream(['overview'], jest.fn()));
    expect(openMock).not.toHaveBeenCalled();

    await addHub();
    await renderHook(() => useHubStream([], jest.fn()));
    expect(openMock).not.toHaveBeenCalled();
  });

  it('connects in the foreground with the hub token', async () => {
    await addHub();
    const onEvent = jest.fn();
    await renderHook(() => useHubStream(['overview', 'alerts'], onEvent));

    expect(openMock).toHaveBeenCalledTimes(1);
    const options = openMock.mock.calls[0][0];
    expect(options.url).toBe('https://mon.example.com/api/v1/stream?topics=overview%2Calerts');
    expect(await options.getToken()).toBe('ovp_mob_token');

    options.onEvent({ event: 'device.status', data: { id: 1 } });
    expect(onEvent).toHaveBeenCalledWith({ event: 'device.status', data: { id: 1 } });
  });

  it('disconnects in the background and reconnects in the foreground', async () => {
    await addHub();
    await renderHook(() => useHubStream(['overview'], jest.fn()));
    expect(openMock).toHaveBeenCalledTimes(1);

    await act(async () => appStateListener?.('inactive'));
    expect(closeMock).not.toHaveBeenCalled();

    await act(async () => appStateListener?.('background'));
    expect(closeMock).toHaveBeenCalledTimes(1);

    await act(async () => appStateListener?.('active'));
    expect(openMock).toHaveBeenCalledTimes(2);
  });

  it('closes on unmount', async () => {
    await addHub();
    const view = await renderHook(() => useHubStream(['overview'], jest.fn()));
    await view.unmount();
    expect(closeMock).toHaveBeenCalledTimes(1);
  });

  it('signs the hub out when the stream reports 401', async () => {
    const hub = await addHub();
    await renderHook(() => useHubStream(['overview'], jest.fn()));
    await act(async () => openMock.mock.calls[0][0].onUnauthorized());
    expect(useHubs.getState().hubs.find((h) => h.id === hub.id)?.signedOut).toBe(true);
  });

  it('reports the connection state', async () => {
    await addHub();
    const view = await renderHook(() => useHubStream(['overview'], jest.fn()));
    expect(view.result.current).toBe('closed');
    await act(async () => openMock.mock.calls[0][0].onState('open'));
    expect(view.result.current).toBe('open');
  });
});
```

- [ ] **Step 3: 运行测试，确认失败**

Run: `pnpm exec jest src/api/__tests__/session.test.ts src/api/__tests__/useHubStream.test.ts`

Expected: FAIL，`Cannot find module '../query'` 与 `Cannot find module '../useHubStream'`。

- [ ] **Step 4: 写 `query.ts`**

创建 `mobile/src/api/query.ts`：

```ts
import { QueryClient } from '@tanstack/react-query';

import { isApiError } from './errors';

export const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 10_000,
      // A 4xx answer will not change by asking again.
      retry: (failureCount, error) => {
        if (isApiError(error) && error.kind === 'http' && error.status < 500) return false;
        return failureCount < 2;
      },
    },
  },
});

/** Every query key starts with the hub it belongs to, so hubs never share cached data. */
export function hubQueryKey(hubId: string, ...parts: readonly unknown[]): readonly unknown[] {
  return ['hub', hubId, ...parts];
}
```

- [ ] **Step 5: 写 `session.ts`**

创建 `mobile/src/api/session.ts`：

```ts
import { useMemo } from 'react';

import { getHubToken, useActiveHub, useHubs, type HubRecord } from '@/stores/hubs';

import { createApiClient, type ApiClient } from './client';
import { queryClient } from './query';

const clients = new Map<string, { baseUrl: string; client: ApiClient }>();

/** The API client of a hub: bearer token attached, 401 signs the hub out. */
export function apiForHub(hub: Pick<HubRecord, 'id' | 'baseUrl'>): ApiClient {
  const cached = clients.get(hub.id);
  if (cached && cached.baseUrl === hub.baseUrl) return cached.client;
  const client = createApiClient({
    baseUrl: hub.baseUrl,
    getToken: () => getHubToken(hub.id),
    onUnauthorized: () => {
      void useHubs.getState().signOutHub(hub.id);
    },
  });
  clients.set(hub.id, { baseUrl: hub.baseUrl, client });
  return client;
}

/** A client without a token, for pairing and login against a hub that is not added yet. */
export function publicApi(baseUrl: string): ApiClient {
  return createApiClient({ baseUrl });
}

/** The client of the active hub; null when there is none or it is signed out. */
export function useApi(): ApiClient | null {
  const hub = useActiveHub();
  return useMemo(() => (hub && !hub.signedOut ? apiForHub(hub) : null), [hub]);
}

// When a hub goes away (removed or signed out) forget its client and cached data.
useHubs.subscribe((state, previous) => {
  for (const old of previous.hubs) {
    const now = state.hubs.find((h) => h.id === old.id);
    if (!now || (now.signedOut && !old.signedOut)) {
      clients.delete(old.id);
      queryClient.removeQueries({ queryKey: ['hub', old.id] });
    }
  }
});
```

- [ ] **Step 6: 写 `useHubStream.ts`**

创建 `mobile/src/api/useHubStream.ts`：

```ts
import { useEffect, useRef, useState } from 'react';
import { AppState } from 'react-native';

import { getHubToken, useActiveHub, useHubs } from '@/stores/hubs';

import { buildUrl } from './client';
import { openHubStream, type HubStream, type StreamEvent, type StreamState } from './stream';

export function streamUrl(baseUrl: string, topics: readonly string[]): string {
  return buildUrl(baseUrl, '/api/v1/stream', { topics: topics.join(',') });
}

/**
 * Subscribes to SSE topics of the active hub. The connection exists only
 * while the app is in the foreground; it is closed when the app goes to the
 * background and reopened when it returns.
 */
export function useHubStream(topics: readonly string[], onEvent: (event: StreamEvent) => void): StreamState {
  const hub = useActiveHub();
  const hubId = hub && !hub.signedOut ? hub.id : null;
  const baseUrl = hub?.baseUrl ?? null;
  const topicKey = topics.join(',');
  const [state, setState] = useState<StreamState>('closed');

  const handler = useRef(onEvent);
  useEffect(() => {
    handler.current = onEvent;
  });

  useEffect(() => {
    if (!hubId || !baseUrl || topicKey === '') return;

    let stream: HubStream | null = null;
    const open = () => {
      if (stream) return;
      stream = openHubStream({
        url: streamUrl(baseUrl, topicKey.split(',')),
        getToken: () => getHubToken(hubId),
        onEvent: (event) => handler.current(event),
        onState: setState,
        onUnauthorized: () => {
          void useHubs.getState().signOutHub(hubId);
        },
      });
    };
    const close = () => {
      stream?.close();
      stream = null;
    };

    if (AppState.currentState === 'active') open();
    const subscription = AppState.addEventListener('change', (next) => {
      if (next === 'active') open();
      else if (next === 'background') close();
    });
    return () => {
      subscription.remove();
      close();
    };
  }, [hubId, baseUrl, topicKey]);

  return hubId && topicKey !== '' ? state : 'closed';
}
```

- [ ] **Step 7: 运行测试，确认通过**

Run: `pnpm exec jest src/api`

Expected: PASS，`src/api/__tests__` 下全部文件通过。

- [ ] **Step 8: 类型检查、Lint、提交**

Run: `pnpm typecheck && pnpm lint`

Expected: 无错误。

```bash
git add mobile/src/api/query.ts mobile/src/api/session.ts mobile/src/api/useHubStream.ts mobile/src/api/__tests__/session.test.ts mobile/src/api/__tests__/useHubStream.test.ts
git commit -m "feat(mobile): wire per-hub API clients, query keys and the foreground stream hook"
```

---

### Task 8: 国际化

`zh-CN` 与 `en` 两个语言包（本计划用到的全部文案都在这里），i18next 初始化，以及三道防线：键一致性测试、源码里不得出现硬编码中文、代码里用到的键必须存在。

**键的命名约定（后续计划必须遵守）：** 单一命名空间（i18next 默认的 `translation`）；键为 `<区域>.<名称>`，两段都是 lowerCamelCase；区域对应页面或功能（`common`、`tabs`、`errors`、`connect`、`overview`、`alerts`、`attention`、`settings`、`severity`、`status`）；插值用 `{{name}}`。新页面新增自己的区域，不往别人的区域里塞。

**Files:**
- Create: `mobile/src/i18n/en.json`、`mobile/src/i18n/zh-CN.json`、`mobile/src/i18n/index.ts`
- Test: `mobile/src/i18n/__tests__/parity.test.ts`、`mobile/src/i18n/__tests__/i18n.test.ts`、`mobile/src/i18n/__tests__/sources.test.ts`

**Interfaces:**
- Consumes: `LanguagePref`（`'system' | 'zh-CN' | 'en'`，`@/stores/prefs`）；`API_ERROR_KEYS: readonly string[]`（`@/api/errorKey`）；`jest.setup.ts` 里 `expo-localization` 的替身（`getLocales` 是 `jest.fn`，默认返回英文）。
- Produces `src/i18n/index.ts`：

  ```ts
  export type Language = 'zh-CN' | 'en';
  export const LANGUAGES: readonly Language[];                 // ['zh-CN', 'en']
  export function detectLanguage(locales: readonly { languageCode: string | null }[]): Language;  // first locale "zh" → zh-CN, otherwise en
  export function resolveLanguage(pref: LanguagePref): Language;
  export function initI18n(pref: LanguagePref): typeof i18n;   // initializes once (synchronously); later calls do nothing
  export function applyLanguage(pref: LanguagePref): Promise<void>;
  export default i18n;                                          // the i18next instance
  ```
  组件里用 `react-i18next` 的 `useTranslation()` 取 `t`。

- [ ] **Step 1: 写失败的测试（键一致性）**

创建 `mobile/src/i18n/__tests__/parity.test.ts`：

```ts
import en from '../en.json';
import zhCN from '../zh-CN.json';

type Tree = { [key: string]: string | Tree };

function flatten(tree: Tree, prefix = ''): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [key, value] of Object.entries(tree)) {
    const path = prefix ? `${prefix}.${key}` : key;
    if (typeof value === 'string') out[path] = value;
    else Object.assign(out, flatten(value, path));
  }
  return out;
}

function placeholders(text: string): string[] {
  return [...text.matchAll(/\{\{\s*(\w+)\s*\}\}/g)].map((m) => m[1]).sort();
}

const enFlat = flatten(en);
const zhFlat = flatten(zhCN);

describe('language packs', () => {
  it('have exactly the same keys', () => {
    expect(Object.keys(zhFlat).sort()).toEqual(Object.keys(enFlat).sort());
  });

  it('have no empty strings', () => {
    for (const [key, value] of [...Object.entries(enFlat), ...Object.entries(zhFlat)]) {
      expect([key, value.trim() === '']).toEqual([key, false]);
    }
  });

  it('use the same placeholders in both languages', () => {
    for (const key of Object.keys(enFlat)) {
      expect([key, placeholders(zhFlat[key] ?? '')]).toEqual([key, placeholders(enFlat[key])]);
    }
  });

  it('name keys as area.name in lowerCamelCase', () => {
    for (const key of Object.keys(enFlat)) {
      expect(key).toMatch(/^[a-z][A-Za-z0-9]*\.[a-z][A-Za-z0-9]*$/);
    }
  });
});
```

- [ ] **Step 2: 写失败的测试（初始化与切换）**

创建 `mobile/src/i18n/__tests__/i18n.test.ts`：

```ts
import { getLocales } from 'expo-localization';

import { API_ERROR_KEYS } from '@/api/errorKey';

import i18n, { applyLanguage, detectLanguage, initI18n, LANGUAGES, resolveLanguage } from '../index';

describe('language selection', () => {
  it('maps the first system locale', () => {
    expect(detectLanguage([{ languageCode: 'zh' }, { languageCode: 'en' }])).toBe('zh-CN');
    expect(detectLanguage([{ languageCode: 'en' }, { languageCode: 'zh' }])).toBe('en');
    expect(detectLanguage([{ languageCode: 'fr' }])).toBe('en');
    expect(detectLanguage([{ languageCode: null }])).toBe('en');
  });

  it('resolves the preference', () => {
    expect(LANGUAGES).toEqual(['zh-CN', 'en']);
    expect(resolveLanguage('zh-CN')).toBe('zh-CN');
    expect(resolveLanguage('en')).toBe('en');
    (getLocales as jest.Mock).mockReturnValueOnce([{ languageTag: 'zh-Hans-CN', languageCode: 'zh' }]);
    expect(resolveLanguage('system')).toBe('zh-CN');
    expect(resolveLanguage('system')).toBe('en');
  });
});

describe('i18n instance', () => {
  it('initializes once and switches language', async () => {
    initI18n('en');
    expect(i18n.isInitialized).toBe(true);
    expect(i18n.t('tabs.overview')).toBe('Overview');

    initI18n('zh-CN');
    expect(i18n.language).toBe('en');

    await applyLanguage('zh-CN');
    expect(i18n.t('tabs.overview')).toBe('总览');
    expect(i18n.t('connect.reauthMessage', { name: 'Home' })).toContain('Home');

    await applyLanguage('en');
    expect(i18n.t('tabs.overview')).toBe('Overview');
  });

  it('has a message for every API error key in both languages', () => {
    initI18n('en');
    for (const key of API_ERROR_KEYS) {
      expect([key, i18n.exists(key, { lng: 'en' })]).toEqual([key, true]);
      expect([key, i18n.exists(key, { lng: 'zh-CN' })]).toEqual([key, true]);
    }
  });
});
```

- [ ] **Step 3: 写失败的测试（源码扫描）**

创建 `mobile/src/i18n/__tests__/sources.test.ts`：

```ts
import { readdirSync, readFileSync } from 'node:fs';
import { join, relative } from 'node:path';

import en from '../en.json';

const ROOT = join(__dirname, '..', '..', '..');
const I18N_DIR = join(ROOT, 'src', 'i18n');
// CJK ideographs, CJK punctuation and full-width forms.
const CJK = /[　-〿㐀-䶿一-鿿＀-￯]/;

function sourceFiles(dir: string, out: string[] = []): string[] {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) {
      if (entry.name === 'node_modules' || entry.name === '__tests__' || full === I18N_DIR) continue;
      sourceFiles(full, out);
    } else if (/\.(ts|tsx)$/.test(entry.name) && !entry.name.endsWith('.d.ts')) {
      out.push(full);
    }
  }
  return out;
}

const files = [...sourceFiles(join(ROOT, 'app')), ...sourceFiles(join(ROOT, 'src'))];

function has(key: string): boolean {
  let node: unknown = en;
  for (const part of key.split('.')) {
    if (typeof node !== 'object' || node === null || !(part in node)) return false;
    node = (node as Record<string, unknown>)[part];
  }
  return typeof node === 'string';
}

describe('source files', () => {
  it('contain no hard-coded CJK text (use the language packs)', () => {
    const offenders: string[] = [];
    for (const file of files) {
      readFileSync(file, 'utf8')
        .split('\n')
        .forEach((line, index) => {
          if (CJK.test(line)) offenders.push(`${relative(ROOT, file)}:${index + 1}`);
        });
    }
    expect(offenders).toEqual([]);
  });

  it('only use language-pack keys that exist', () => {
    const missing: string[] = [];
    // t('area.name') calls, and 'errors.name' literals returned by the error mappers.
    const patterns = [/\bt\(\s*'([A-Za-z0-9_.]+)'/g, /'(errors\.[A-Za-z0-9]+)'/g];
    for (const file of files) {
      const text = readFileSync(file, 'utf8');
      for (const pattern of patterns) {
        for (const match of text.matchAll(pattern)) {
          if (!has(match[1])) missing.push(`${relative(ROOT, file)}: ${match[1]}`);
        }
      }
    }
    expect(missing).toEqual([]);
  });
});
```

- [ ] **Step 4: 运行测试，确认失败**

Run: `pnpm exec jest src/i18n`

Expected: 三个文件都 FAIL（`Cannot find module '../en.json'`、`'../index'`）。

- [ ] **Step 5: 写英文语言包**

创建 `mobile/src/i18n/en.json`：

```json
{
  "common": {
    "appName": "OmniViewPlus",
    "retry": "Try again",
    "cancel": "Cancel",
    "back": "Back",
    "errorTitle": "Something went wrong",
    "loading": "Loading…"
  },
  "tabs": {
    "overview": "Overview",
    "alerts": "Alerts",
    "attention": "Attention",
    "settings": "Settings"
  },
  "severity": {
    "info": "Info",
    "warning": "Warning",
    "critical": "Critical"
  },
  "status": {
    "online": "Online",
    "offline": "Offline",
    "unknown": "Unknown"
  },
  "errors": {
    "unknown": "Something went wrong. Try again.",
    "network": "Cannot reach the server. Check the address and your network. If the server does not use HTTPS, enter the full address starting with http://.",
    "timeout": "The server took too long to respond.",
    "aborted": "The request was cancelled.",
    "badResponse": "The server sent a response the app does not understand.",
    "unauthorized": "You are signed out of this server. Add it again to continue.",
    "forbidden": "Your account is not allowed to do this.",
    "notFound": "Not found.",
    "rateLimited": "Too many attempts. Wait a moment and try again.",
    "server": "The server reported an error. Try again later.",
    "invalidCredentials": "Wrong user name or password.",
    "totpRequired": "Enter your two-step verification code.",
    "invalidTotp": "The verification code is not correct.",
    "locked": "Too many failed sign-in attempts. Try again in 15 minutes.",
    "setupRequired": "This server has not been set up yet. Open its web panel first.",
    "passwordChangeRequired": "Change your password in the web panel before signing in here.",
    "tooManyStreams": "This account has too many live connections open.",
    "pairCodeInvalid": "The pairing code is wrong or has expired. Create a new one in the web panel.",
    "tooManyDevices": "This account already has the maximum of 20 phones. Revoke one in the web panel (Account → Mobile devices) and try again.",
    "passwordLoginDisabled": "Password sign-in is disabled on this server. Pair with a code from the web panel instead.",
    "hubTooOld": "This server does not support the mobile app yet. Update the server first.",
    "notHub": "This address does not look like an OmniViewPlus server."
  },
  "connect": {
    "subtitle": "Add your OmniViewPlus server to get started.",
    "scan": "Scan the pairing QR code",
    "manual": "Enter the address manually",
    "oidcHint": "In the web panel open Account → Mobile devices → Add a phone to show the QR code. Accounts that sign in with single sign-on must pair by QR code.",
    "reauthTitle": "Signed out",
    "reauthMessage": "This phone was signed out of {{name}}. Add the server again to continue.",
    "scanTitle": "Scan QR code",
    "scanHint": "Point the camera at the pairing QR code shown in the web panel.",
    "scanInvalid": "This is not an OmniViewPlus pairing code.",
    "cameraDeniedTitle": "Camera access is needed",
    "cameraDeniedMessage": "The camera is only used to scan the pairing QR code. You can also enter the address manually.",
    "cameraGrant": "Allow camera access",
    "cameraOpenSettings": "Open system settings",
    "manualTitle": "Add a server",
    "urlLabel": "Server address",
    "urlHelper": "For example https://mon.example.com or http://192.168.1.10:4399. Without a scheme, https is used.",
    "urlRequired": "Enter the server address.",
    "urlInvalid": "This is not a valid address.",
    "modeLabel": "How to sign in",
    "modeCode": "Use a pairing code",
    "modePassword": "Use a password",
    "codeLabel": "Pairing code",
    "codeHelper": "The 8-digit code shown under the QR code in the web panel. It is valid for 5 minutes.",
    "codeInvalid": "The pairing code has 8 digits.",
    "usernameLabel": "User name",
    "passwordLabel": "Password",
    "totpLabel": "Two-step verification code",
    "required": "This field is required.",
    "submitPair": "Pair",
    "submitLogin": "Sign in",
    "insecureTitle": "Unencrypted connection",
    "insecureMessage": "This address uses http. Your sign-in details and monitoring data can be read by anyone on the network path. Use https if you can.",
    "insecureConfirm": "I understand, continue without encryption",
    "pairTitle": "Pair this phone",
    "pairServer": "Server",
    "pairInvalidTitle": "Invalid pairing link",
    "pairInvalidMessage": "The link is incomplete. Scan the QR code again or enter the address manually."
  },
  "overview": {
    "placeholderTitle": "Connected to {{hub}}",
    "placeholderMessage": "Signed in as {{user}}. Devices will be listed here.",
    "liveLabel": "Live updates",
    "liveConnecting": "Connecting…",
    "liveOpen": "Connected",
    "liveReconnecting": "Reconnecting…",
    "liveClosed": "Not connected",
    "liveEvents": "{{n}} live events received"
  },
  "alerts": {
    "placeholderTitle": "Alerts",
    "placeholderMessage": "Firing and past alerts will be listed here."
  },
  "attention": {
    "placeholderTitle": "Needs attention",
    "placeholderMessage": "Items the server flags for attention will be listed here."
  },
  "settings": {
    "placeholderTitle": "Settings",
    "placeholderMessage": "Servers, notifications, appearance and language will be managed here.",
    "addHub": "Add a server"
  }
}
```

- [ ] **Step 6: 写中文语言包**

创建 `mobile/src/i18n/zh-CN.json`：

```json
{
  "common": {
    "appName": "OmniViewPlus",
    "retry": "重试",
    "cancel": "取消",
    "back": "返回",
    "errorTitle": "出错了",
    "loading": "正在加载…"
  },
  "tabs": {
    "overview": "总览",
    "alerts": "告警",
    "attention": "关注",
    "settings": "设置"
  },
  "severity": {
    "info": "提示",
    "warning": "警告",
    "critical": "严重"
  },
  "status": {
    "online": "在线",
    "offline": "离线",
    "unknown": "未知"
  },
  "errors": {
    "unknown": "出错了，请重试。",
    "network": "无法连接服务端。请检查地址和网络；如果服务端没有启用 HTTPS，请输入以 http:// 开头的完整地址。",
    "timeout": "服务端响应超时。",
    "aborted": "请求已取消。",
    "badResponse": "服务端返回了无法识别的内容。",
    "unauthorized": "已退出该服务端，请重新添加。",
    "forbidden": "当前账号没有权限执行此操作。",
    "notFound": "未找到。",
    "rateLimited": "尝试过于频繁，请稍后再试。",
    "server": "服务端出错，请稍后再试。",
    "invalidCredentials": "用户名或密码错误。",
    "totpRequired": "请输入两步验证码。",
    "invalidTotp": "验证码不正确。",
    "locked": "登录失败次数过多，请 15 分钟后再试。",
    "setupRequired": "该服务端尚未完成初始化，请先打开它的网页面板。",
    "passwordChangeRequired": "请先在网页面板修改密码，再在这里登录。",
    "tooManyStreams": "该账号的实时连接数已达上限。",
    "pairCodeInvalid": "配对码错误或已过期，请在网页面板重新生成。",
    "tooManyDevices": "该账号的手机已达上限（20 台）。请在网页面板「账号 → 手机设备」中吊销一台后再试。",
    "passwordLoginDisabled": "该服务端已禁用密码登录，请改用网页面板上的配对码配对。",
    "hubTooOld": "该服务端还不支持手机 App，请先升级服务端。",
    "notHub": "这个地址不像是 OmniViewPlus 服务端。"
  },
  "connect": {
    "subtitle": "添加你的 OmniViewPlus 服务端即可开始使用。",
    "scan": "扫描配对二维码",
    "manual": "手动输入地址",
    "oidcHint": "在网页面板打开「账号 → 手机设备 → 添加手机」即可显示二维码。使用单点登录的账号只能通过扫码配对。",
    "reauthTitle": "已退出登录",
    "reauthMessage": "这台手机已在 {{name}} 退出登录，请重新添加该服务端。",
    "scanTitle": "扫描二维码",
    "scanHint": "将相机对准网页面板上显示的配对二维码。",
    "scanInvalid": "这不是 OmniViewPlus 的配对二维码。",
    "cameraDeniedTitle": "需要相机权限",
    "cameraDeniedMessage": "相机只用于扫描配对二维码。你也可以手动输入地址。",
    "cameraGrant": "允许使用相机",
    "cameraOpenSettings": "打开系统设置",
    "manualTitle": "添加服务端",
    "urlLabel": "服务端地址",
    "urlHelper": "例如 https://mon.example.com 或 http://192.168.1.10:4399。未写协议时按 https 连接。",
    "urlRequired": "请输入服务端地址。",
    "urlInvalid": "地址格式不正确。",
    "modeLabel": "登录方式",
    "modeCode": "使用配对码",
    "modePassword": "使用账号密码",
    "codeLabel": "配对码",
    "codeHelper": "网页面板二维码下方的 8 位数字配对码，5 分钟内有效。",
    "codeInvalid": "配对码为 8 位数字。",
    "usernameLabel": "用户名",
    "passwordLabel": "密码",
    "totpLabel": "两步验证码",
    "required": "此项必填。",
    "submitPair": "配对",
    "submitLogin": "登录",
    "insecureTitle": "连接未加密",
    "insecureMessage": "该地址使用 http，登录信息和监控数据可能被网络路径上的任何人读取。条件允许时请使用 https。",
    "insecureConfirm": "我已了解风险，仍然继续",
    "pairTitle": "配对这台手机",
    "pairServer": "服务端",
    "pairInvalidTitle": "配对链接无效",
    "pairInvalidMessage": "链接不完整。请重新扫描二维码，或手动输入地址。"
  },
  "overview": {
    "placeholderTitle": "已连接到 {{hub}}",
    "placeholderMessage": "当前以 {{user}} 身份登录。设备将显示在这里。",
    "liveLabel": "实时更新",
    "liveConnecting": "正在连接…",
    "liveOpen": "已连接",
    "liveReconnecting": "正在重新连接…",
    "liveClosed": "未连接",
    "liveEvents": "已收到 {{n}} 条实时事件"
  },
  "alerts": {
    "placeholderTitle": "告警",
    "placeholderMessage": "进行中和历史告警将显示在这里。"
  },
  "attention": {
    "placeholderTitle": "需要关注",
    "placeholderMessage": "服务端标记为需要关注的条目将显示在这里。"
  },
  "settings": {
    "placeholderTitle": "设置",
    "placeholderMessage": "服务端、通知、外观和语言将在这里管理。",
    "addHub": "添加服务端"
  }
}
```

- [ ] **Step 7: 写初始化模块**

创建 `mobile/src/i18n/index.ts`：

```ts
import { getLocales } from 'expo-localization';
import i18n from 'i18next';
import { initReactI18next } from 'react-i18next';

import type { LanguagePref } from '@/stores/prefs';

import en from './en.json';
import zhCN from './zh-CN.json';

export type Language = 'zh-CN' | 'en';

export const LANGUAGES: readonly Language[] = ['zh-CN', 'en'];

const resources = {
  en: { translation: en },
  'zh-CN': { translation: zhCN },
};

/** The first system locale decides: any Chinese locale gets zh-CN, everything else English. */
export function detectLanguage(locales: readonly { languageCode: string | null }[]): Language {
  return locales[0]?.languageCode === 'zh' ? 'zh-CN' : 'en';
}

export function resolveLanguage(pref: LanguagePref): Language {
  return pref === 'system' ? detectLanguage(getLocales()) : pref;
}

/** Initializes i18next once, synchronously. Later calls do nothing; use applyLanguage to switch. */
export function initI18n(pref: LanguagePref): typeof i18n {
  if (i18n.isInitialized) return i18n;
  void i18n.use(initReactI18next).init({
    resources,
    lng: resolveLanguage(pref),
    fallbackLng: 'en',
    initAsync: false,
    interpolation: { escapeValue: false },
    react: { useSuspense: false },
  });
  return i18n;
}

export async function applyLanguage(pref: LanguagePref): Promise<void> {
  const language = resolveLanguage(pref);
  if (i18n.language !== language) await i18n.changeLanguage(language);
}

export default i18n;
```

- [ ] **Step 8: 运行测试，确认通过**

Run: `pnpm exec jest src/i18n`

Expected: PASS，三个文件全部通过。

- [ ] **Step 9: 类型检查、Lint、提交**

Run: `pnpm typecheck && pnpm lint`

Expected: 无错误。

```bash
git add mobile/src/i18n
git commit -m "feat(mobile): add zh-CN and en language packs with parity and source checks"
```

---

### Task 9: 主题

颜色、间距、圆角、字号四组令牌，深浅两套配色（对比度由测试保证），`ThemeProvider` 按偏好（跟随系统/浅色/深色）选择配色并让原生头部与标签栏跟随，以及后续所有界面测试共用的 `renderWithProviders()`。

**Files:**
- Create: `mobile/src/theme/tokens.ts`、`mobile/src/theme/ThemeProvider.tsx`、`mobile/src/test/render.tsx`
- Test: `mobile/src/theme/__tests__/tokens.test.ts`、`mobile/src/theme/__tests__/ThemeProvider.test.tsx`

**Interfaces:**
- Consumes:
  - `@/stores/prefs`：`usePrefs`（zustand；字段 `themeMode: ThemeMode`，动作 `setThemeMode(mode)`）、`__resetPrefsForTests()`、类型 `ThemeMode = 'system' | 'light' | 'dark'`。
  - `@/api/types`：类型 `Severity = 'info' | 'warning' | 'critical'`。
  - `@/i18n`：默认导出 i18next 实例、`initI18n(pref)`、类型 `Language = 'zh-CN' | 'en'`。
  - `react-native` 的 `Appearance.setColorScheme('light' | 'dark' | 'auto')`（`'auto'` 表示取消覆盖、跟随系统；`'unspecified'` 已弃用。来源：https://reactnative.dev/docs/appearance ）。
- Produces:
  - `src/theme/tokens.ts`：

    ```ts
    export type ColorScheme = 'light' | 'dark';
    export interface Palette {
      background: string; surface: string; surfaceTranslucent: string; surfaceMuted: string;
      border: string; highlight: string;
      text: string; textSecondary: string; textTertiary: string;
      tint: string; onTint: string; danger: string; onDanger: string;
      warning: string; success: string; info: string;
      online: string; offline: string; unknown: string; overlay: string;
    }
    export const palettes: Record<ColorScheme, Palette>;
    export const spacing: { xxs: 2; xs: 4; sm: 8; md: 12; lg: 16; xl: 24; xxl: 32 };
    export const radius: { sm: 8; md: 12; lg: 20; pill: 999 };
    export type FontWeight = '400' | '500' | '600' | '700';
    export type TextVariant = 'largeTitle' | 'title' | 'headline' | 'body' | 'callout' | 'subhead' | 'footnote' | 'caption';
    export const typography: Record<TextVariant, { fontSize: number; lineHeight: number; fontWeight: FontWeight }>;
    export interface Theme { scheme: ColorScheme; colors: Palette; spacing: typeof spacing; radius: typeof radius; typography: typeof typography }
    export function makeTheme(scheme: ColorScheme): Theme;
    export function severityColor(colors: Palette, severity: Severity): string;   // info→info, warning→warning, critical→danger
    ```
  - `src/theme/ThemeProvider.tsx`：

    ```ts
    export function resolveScheme(mode: ThemeMode, system: string | null | undefined): ColorScheme;
    export const nativeScheme: { set(value: 'light' | 'dark' | 'auto'): void };   // wraps Appearance.setColorScheme; tests spy on it
    export function syncNativeColorScheme(mode: ThemeMode): void;                 // 'system' → 'auto'
    export interface ThemeProviderProps { children: ReactNode; mode?: ThemeMode } // mode overrides usePrefs().themeMode
    export function ThemeProvider(props: ThemeProviderProps): JSX.Element;
    export function useTheme(): Theme;                                            // light theme outside a provider
    ```
  - `src/test/render.tsx`（只给测试用）：`renderWithProviders(ui: ReactElement, options?: { scheme?: ColorScheme; language?: Language; queryClient?: QueryClient })`，返回 RNTL 的 `render()` 结果（Promise）。它套上 `SafeAreaProvider`（固定尺寸 390×844、上 47 下 34 的安全区）、`QueryClientProvider`（不重试）、`ThemeProvider mode={scheme ?? 'light'}`，并把 i18n 切到 `language ?? 'en'`。

- [ ] **Step 1: 写失败的测试（令牌）**

创建 `mobile/src/theme/__tests__/tokens.test.ts`：

```ts
import { makeTheme, palettes, radius, severityColor, spacing, typography, type ColorScheme } from '../tokens';

function luminance(hex: string): number {
  const n = Number.parseInt(hex.slice(1), 16);
  const [r, g, b] = [(n >> 16) & 255, (n >> 8) & 255, n & 255].map((v) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function contrast(a: string, b: string): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const SCHEMES: ColorScheme[] = ['light', 'dark'];

describe('palettes', () => {
  it.each(SCHEMES)('%s: body text is easy to read', (scheme) => {
    const p = palettes[scheme];
    expect(contrast(p.text, p.background)).toBeGreaterThanOrEqual(7);
    expect(contrast(p.text, p.surface)).toBeGreaterThanOrEqual(7);
    expect(contrast(p.textSecondary, p.surface)).toBeGreaterThanOrEqual(4.5);
    expect(contrast(p.textSecondary, p.background)).toBeGreaterThanOrEqual(4.5);
  });

  it.each(SCHEMES)('%s: text on filled buttons meets WCAG AA', (scheme) => {
    const p = palettes[scheme];
    expect(contrast(p.onTint, p.tint)).toBeGreaterThanOrEqual(4.5);
    expect(contrast(p.onDanger, p.danger)).toBeGreaterThanOrEqual(4.5);
  });

  it.each(SCHEMES)('%s: status colors are readable as text on surfaces', (scheme) => {
    const p = palettes[scheme];
    for (const key of ['tint', 'danger', 'warning', 'success', 'info', 'online', 'offline', 'unknown'] as const) {
      expect([key, contrast(p[key], p.surface) >= 4.5]).toEqual([key, true]);
      expect([key, contrast(p[key], p.background) >= 4.5]).toEqual([key, true]);
    }
  });

  it('both schemes define the same colors', () => {
    expect(Object.keys(palettes.dark).sort()).toEqual(Object.keys(palettes.light).sort());
  });
});

describe('scales', () => {
  it('grow monotonically', () => {
    const steps = [spacing.xxs, spacing.xs, spacing.sm, spacing.md, spacing.lg, spacing.xl, spacing.xxl];
    expect([...steps].sort((a, b) => a - b)).toEqual(steps);
    expect(radius.sm).toBeLessThan(radius.md);
    expect(radius.md).toBeLessThan(radius.lg);
    expect(typography.largeTitle.fontSize).toBeGreaterThan(typography.body.fontSize);
    expect(typography.body.fontSize).toBeGreaterThan(typography.caption.fontSize);
  });
});

describe('makeTheme', () => {
  it('picks the palette of the scheme', () => {
    expect(makeTheme('dark').colors).toBe(palettes.dark);
    expect(makeTheme('light').scheme).toBe('light');
  });

  it('maps severities to colors', () => {
    const p = palettes.light;
    expect(severityColor(p, 'info')).toBe(p.info);
    expect(severityColor(p, 'warning')).toBe(p.warning);
    expect(severityColor(p, 'critical')).toBe(p.danger);
  });
});
```

- [ ] **Step 2: 写失败的测试（Provider）**

创建 `mobile/src/theme/__tests__/ThemeProvider.test.tsx`：

```tsx
import AsyncStorage from '@react-native-async-storage/async-storage';
import { act, render, screen } from '@testing-library/react-native';
import { Text } from 'react-native';

import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';

import { nativeScheme, resolveScheme, ThemeProvider, useTheme } from '../ThemeProvider';
import { palettes } from '../tokens';

function Probe() {
  const theme = useTheme();
  return <Text testID="probe">{`${theme.scheme} ${theme.colors.background}`}</Text>;
}

let setScheme: jest.SpyInstance;

beforeEach(async () => {
  __resetPrefsForTests();
  await AsyncStorage.clear();
  setScheme = jest.spyOn(nativeScheme, 'set').mockImplementation(() => {});
});

afterEach(() => {
  setScheme.mockRestore();
});

describe('resolveScheme', () => {
  it('follows the system only in system mode', () => {
    expect(resolveScheme('system', 'dark')).toBe('dark');
    expect(resolveScheme('system', 'light')).toBe('light');
    expect(resolveScheme('system', null)).toBe('light');
    expect(resolveScheme('system', undefined)).toBe('light');
    expect(resolveScheme('light', 'dark')).toBe('light');
    expect(resolveScheme('dark', 'light')).toBe('dark');
  });
});

describe('ThemeProvider', () => {
  it('uses the explicit mode', async () => {
    await render(
      <ThemeProvider mode="dark">
        <Probe />
      </ThemeProvider>,
    );
    expect(screen.getByTestId('probe')).toHaveTextContent(`dark ${palettes.dark.background}`);
    expect(setScheme).toHaveBeenCalledWith('dark');
  });

  it('follows the stored preference and tells the native side', async () => {
    await render(
      <ThemeProvider>
        <Probe />
      </ThemeProvider>,
    );
    expect(setScheme).toHaveBeenLastCalledWith('auto');

    await act(async () => {
      usePrefs.getState().setThemeMode('dark');
    });
    expect(screen.getByTestId('probe')).toHaveTextContent(`dark ${palettes.dark.background}`);
    expect(setScheme).toHaveBeenLastCalledWith('dark');

    await act(async () => {
      usePrefs.getState().setThemeMode('light');
    });
    expect(screen.getByTestId('probe')).toHaveTextContent(`light ${palettes.light.background}`);
    expect(setScheme).toHaveBeenLastCalledWith('light');
  });

  it('defaults to light outside a provider', async () => {
    await render(<Probe />);
    expect(screen.getByTestId('probe')).toHaveTextContent(`light ${palettes.light.background}`);
  });
});
```

- [ ] **Step 3: 运行测试，确认失败**

Run: `pnpm exec jest src/theme`

Expected: 两个文件都 FAIL，`Cannot find module '../tokens'` 与 `Cannot find module '../ThemeProvider'`。

- [ ] **Step 4: 写 `tokens.ts`**

创建 `mobile/src/theme/tokens.ts`：

```ts
import type { Severity } from '@/api/types';

export type ColorScheme = 'light' | 'dark';

export interface Palette {
  /** Screen background (grouped style). */
  background: string;
  /** Opaque card surface. */
  surface: string;
  /** Card surface laid over a blur or another surface. */
  surfaceTranslucent: string;
  /** Inputs, secondary buttons, skeletons. */
  surfaceMuted: string;
  border: string;
  /** The 1px highlight stroke of glass surfaces on Android. */
  highlight: string;
  text: string;
  textSecondary: string;
  textTertiary: string;
  tint: string;
  onTint: string;
  danger: string;
  onDanger: string;
  warning: string;
  success: string;
  info: string;
  online: string;
  offline: string;
  unknown: string;
  overlay: string;
}

// Contrast ratios are checked by src/theme/__tests__/tokens.test.ts.
export const palettes: Record<ColorScheme, Palette> = {
  light: {
    background: '#F2F2F7',
    surface: '#FFFFFF',
    surfaceTranslucent: 'rgba(255,255,255,0.72)',
    surfaceMuted: '#E5E5EA',
    border: '#D1D1D6',
    highlight: 'rgba(255,255,255,0.9)',
    text: '#000000',
    textSecondary: '#5C5C61',
    textTertiary: '#8A8A8E',
    tint: '#0A64D8',
    onTint: '#FFFFFF',
    danger: '#C4001A',
    onDanger: '#FFFFFF',
    warning: '#A34A00',
    success: '#1B7A30',
    info: '#0A64D8',
    online: '#1B7A30',
    offline: '#C4001A',
    unknown: '#6E6E73',
    overlay: 'rgba(0,0,0,0.4)',
  },
  dark: {
    background: '#000000',
    surface: '#1C1C1E',
    surfaceTranslucent: 'rgba(44,44,46,0.72)',
    surfaceMuted: '#2C2C2E',
    border: '#38383A',
    highlight: 'rgba(255,255,255,0.14)',
    text: '#FFFFFF',
    textSecondary: '#AEAEB2',
    textTertiary: '#8E8E93',
    tint: '#4BA3FF',
    onTint: '#000000',
    danger: '#FF6B63',
    onDanger: '#000000',
    warning: '#FFB340',
    success: '#32D74B',
    info: '#4BA3FF',
    online: '#32D74B',
    offline: '#FF6B63',
    unknown: '#98989D',
    overlay: 'rgba(0,0,0,0.6)',
  },
};

export const spacing = { xxs: 2, xs: 4, sm: 8, md: 12, lg: 16, xl: 24, xxl: 32 } as const;

export const radius = { sm: 8, md: 12, lg: 20, pill: 999 } as const;

export type FontWeight = '400' | '500' | '600' | '700';

export type TextVariant = 'largeTitle' | 'title' | 'headline' | 'body' | 'callout' | 'subhead' | 'footnote' | 'caption';

// Sizes follow the iOS default Dynamic Type sizes. React Native scales them
// with the system font size because Text keeps allowFontScaling on.
export const typography: Record<TextVariant, { fontSize: number; lineHeight: number; fontWeight: FontWeight }> = {
  largeTitle: { fontSize: 34, lineHeight: 41, fontWeight: '700' },
  title: { fontSize: 22, lineHeight: 28, fontWeight: '700' },
  headline: { fontSize: 17, lineHeight: 22, fontWeight: '600' },
  body: { fontSize: 17, lineHeight: 22, fontWeight: '400' },
  callout: { fontSize: 16, lineHeight: 21, fontWeight: '400' },
  subhead: { fontSize: 15, lineHeight: 20, fontWeight: '400' },
  footnote: { fontSize: 13, lineHeight: 18, fontWeight: '400' },
  caption: { fontSize: 12, lineHeight: 16, fontWeight: '400' },
};

export interface Theme {
  scheme: ColorScheme;
  colors: Palette;
  spacing: typeof spacing;
  radius: typeof radius;
  typography: typeof typography;
}

const themes: Record<ColorScheme, Theme> = {
  light: { scheme: 'light', colors: palettes.light, spacing, radius, typography },
  dark: { scheme: 'dark', colors: palettes.dark, spacing, radius, typography },
};

export function makeTheme(scheme: ColorScheme): Theme {
  return themes[scheme];
}

export function severityColor(colors: Palette, severity: Severity): string {
  switch (severity) {
    case 'critical':
      return colors.danger;
    case 'warning':
      return colors.warning;
    default:
      return colors.info;
  }
}
```

- [ ] **Step 5: 写 `ThemeProvider.tsx`**

创建 `mobile/src/theme/ThemeProvider.tsx`：

```tsx
import { createContext, useContext, useEffect, type ReactNode } from 'react';
import { Appearance, useColorScheme } from 'react-native';

import { usePrefs, type ThemeMode } from '@/stores/prefs';

import { makeTheme, type ColorScheme, type Theme } from './tokens';

export function resolveScheme(mode: ThemeMode, system: string | null | undefined): ColorScheme {
  if (mode === 'light' || mode === 'dark') return mode;
  return system === 'dark' ? 'dark' : 'light';
}

/** Indirection so tests can observe the native call. */
export const nativeScheme = {
  set(value: 'light' | 'dark' | 'auto'): void {
    Appearance.setColorScheme(value);
  },
};

/** Makes native UI (headers, the tab bar, alerts) follow the in-app choice. */
export function syncNativeColorScheme(mode: ThemeMode): void {
  try {
    nativeScheme.set(mode === 'system' ? 'auto' : mode);
  } catch {
    // No native Appearance module (unit tests); nothing to sync.
  }
}

const ThemeContext = createContext<Theme>(makeTheme('light'));

export interface ThemeProviderProps {
  children: ReactNode;
  /** Overrides the stored preference (tests, previews). */
  mode?: ThemeMode;
}

export function ThemeProvider({ children, mode }: ThemeProviderProps) {
  const preferred = usePrefs((state) => state.themeMode);
  const effective = mode ?? preferred;
  const system = useColorScheme();
  const theme = makeTheme(resolveScheme(effective, system));

  useEffect(() => {
    syncNativeColorScheme(effective);
  }, [effective]);

  return <ThemeContext.Provider value={theme}>{children}</ThemeContext.Provider>;
}

export function useTheme(): Theme {
  return useContext(ThemeContext);
}
```

`makeTheme` 返回预先建好的两个对象之一，所以 `theme` 在配色不变时引用不变，不需要 `useMemo`。

- [ ] **Step 6: 运行测试，确认通过**

Run: `pnpm exec jest src/theme`

Expected: PASS，两个文件全部通过。

- [ ] **Step 7: 写测试渲染助手**

创建 `mobile/src/test/render.tsx`：

```tsx
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render } from '@testing-library/react-native';
import type { ReactElement } from 'react';
import { SafeAreaProvider } from 'react-native-safe-area-context';

import i18n, { initI18n, type Language } from '@/i18n';
import { ThemeProvider } from '@/theme/ThemeProvider';
import type { ColorScheme } from '@/theme/tokens';

// A fixed phone-sized window so SafeAreaProvider renders immediately.
const METRICS = {
  frame: { x: 0, y: 0, width: 390, height: 844 },
  insets: { top: 47, left: 0, right: 0, bottom: 34 },
};

export interface RenderWithProvidersOptions {
  scheme?: ColorScheme;
  language?: Language;
  queryClient?: QueryClient;
}

/** Renders `ui` inside the same providers the app's root layout uses. */
export async function renderWithProviders(
  ui: ReactElement,
  options: RenderWithProvidersOptions = {},
): Promise<Awaited<ReturnType<typeof render>>> {
  initI18n('en');
  await i18n.changeLanguage(options.language ?? 'en');
  const client = options.queryClient ?? new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <SafeAreaProvider initialMetrics={METRICS}>
      <QueryClientProvider client={client}>
        <ThemeProvider mode={options.scheme ?? 'light'}>{ui}</ThemeProvider>
      </QueryClientProvider>
    </SafeAreaProvider>,
  );
}
```

它不是测试文件（不在 `__tests__/` 下、不以 `.test.` 结尾），Jest 不会把它当成测试运行；ESLint 配置已对 `src/test/**` 关闭字面量文案规则。

- [ ] **Step 8: 类型检查、Lint、提交**

Run: `pnpm typecheck && pnpm lint && pnpm exec jest src/theme`

Expected: 无错误，测试 PASS。

```bash
git add mobile/src/theme mobile/src/test
git commit -m "feat(mobile): add theme tokens, the theme provider and a test render helper"
```

---

### Task 10: 玻璃封装

`src/ui/Glass.tsx` 是全工程唯一导入 `expo-glass-effect` 与 `expo-blur` 的文件。规格 7.1 的四种环境对应四种模式，选择逻辑是纯函数，单独测试。

| 环境 | 模式 | 渲染 |
|---|---|---|
| 系统开启「降低透明度」（只有 iOS 能检测到） | `opaque` | 不透明 `surface` |
| iOS ≥ 26，且 `isGlassEffectAPIAvailable()` 与 `isLiquidGlassAvailable()` 都为真 | `liquid` | `GlassView`（`glassEffectStyle="regular"`），相邻元素用 `GlassGroup`（`GlassContainer`） |
| iOS < 26（或液态玻璃不可用） | `blur` | `BlurView`，`tint` 为 `systemMaterialLight`/`systemMaterialDark` |
| 安卓 API ≥ 31（安卓 12+） | `material` | 半透明 `surfaceTranslucent` + 1px `highlight` 描边；给了 `blurTarget` 时改为 `BlurView`（`blurMethod="dimezisBlurViewSdk31Plus"`）加同样的描边 |
| 安卓 API < 31、其他平台 | `opaque` | 不透明 `surface` |

安卓上的真模糊需要被模糊的内容包在 `BlurTargetView` 里（https://docs.expo.dev/versions/latest/sdk/blur-view/ ），所以本文件另导出 `GlassBackdrop`（即 `BlurTargetView`），浮层需要真模糊时由页面把背景内容包进去并把 ref 传给 `Glass`。卡片等普通元素不需要。

**Files:**
- Create: `mobile/src/ui/Glass.tsx`
- Test: `mobile/src/ui/__tests__/Glass.test.tsx`

**Interfaces:**
- Consumes:
  - `@/theme/ThemeProvider`：`useTheme(): Theme`（`scheme`、`colors.surface`、`colors.surfaceTranslucent`、`colors.highlight`、`radius.lg`）。
  - `@/theme/tokens`：`palettes`（测试用）。
  - `@/test/render`：`renderWithProviders(ui, { scheme? })`。
  - `expo-glass-effect`：`GlassView`（`glassEffectStyle`、`isInteractive`、`tintColor`、`colorScheme: 'auto'|'light'|'dark'`）、`GlassContainer`（`spacing`）、`isLiquidGlassAvailable()`、`isGlassEffectAPIAvailable()`（仅 iOS）。官方提示：`GlassView` 及其父元素的 `opacity` 不要小于 1（https://docs.expo.dev/versions/latest/sdk/glass-effect/ ）。
  - `expo-blur`：`BlurView`（`intensity`、`tint`、`blurMethod`、`blurTarget`）、`BlurTargetView`；圆角需 `overflow: 'hidden'`。
  - `jest.setup.ts` 的替身：`GlassView`/`GlassContainer`/`BlurView`/`BlurTargetView` 都渲染为透传全部属性的 `View`。
- Produces（`src/ui/Glass.tsx`）：

  ```ts
  export type GlassMode = 'liquid' | 'blur' | 'material' | 'opaque';
  export interface GlassEnv { os: string; version: number; liquidGlass: boolean; reduceTransparency: boolean }
  export function glassModeFor(env: GlassEnv): GlassMode;
  export function osMajorVersion(version: string | number): number;   // '26.1' → 26, 34 → 34, '' → 0
  export function liquidGlassSupported(): boolean;                     // cached; false off iOS
  export function useReduceTransparency(): boolean;                    // iOS setting; always false on Android
  export function useGlassMode(): GlassMode;
  export interface GlassProps extends ViewProps {
    children?: ReactNode;
    radius?: number;            // default theme.radius.lg
    interactive?: boolean;      // liquid only (GlassView isInteractive); default false
    tintColor?: ColorValue;     // liquid only
    blurTarget?: <BlurView 的 blurTarget 属性类型>;   // Android true blur
    intensity?: number;         // blur intensity, default 70
    mode?: GlassMode;           // override the detected mode
  }
  export function Glass(props: GlassProps): JSX.Element;
  export interface GlassGroupProps { children: ReactNode; spacing?: number; style?: StyleProp<ViewStyle>; testID?: string; mode?: GlassMode }
  export function GlassGroup(props: GlassGroupProps): JSX.Element;    // GlassContainer in liquid mode, View otherwise
  export const GlassBackdrop: typeof BlurTargetView;
  ```

- [ ] **Step 1: 写失败的测试**

创建 `mobile/src/ui/__tests__/Glass.test.tsx`：

```tsx
import { screen, waitFor } from '@testing-library/react-native';
import { createRef } from 'react';
import { AccessibilityInfo, Text, View } from 'react-native';

import { renderWithProviders } from '@/test/render';
import { palettes } from '@/theme/tokens';

import { Glass, GlassGroup, glassModeFor, osMajorVersion, type GlassProps } from '../Glass';

describe('glassModeFor', () => {
  const base = { liquidGlass: false, reduceTransparency: false };

  it('uses liquid glass only on iOS 26+ when it is available', () => {
    expect(glassModeFor({ ...base, os: 'ios', version: 26, liquidGlass: true })).toBe('liquid');
    expect(glassModeFor({ ...base, os: 'ios', version: 27, liquidGlass: true })).toBe('liquid');
    expect(glassModeFor({ ...base, os: 'ios', version: 26, liquidGlass: false })).toBe('blur');
    expect(glassModeFor({ ...base, os: 'ios', version: 18, liquidGlass: true })).toBe('blur');
  });

  it('uses a translucent material on Android 12+ and an opaque surface below', () => {
    expect(glassModeFor({ ...base, os: 'android', version: 31 })).toBe('material');
    expect(glassModeFor({ ...base, os: 'android', version: 35 })).toBe('material');
    expect(glassModeFor({ ...base, os: 'android', version: 30 })).toBe('opaque');
  });

  it('is opaque when transparency is reduced or on other platforms', () => {
    expect(glassModeFor({ os: 'ios', version: 26, liquidGlass: true, reduceTransparency: true })).toBe('opaque');
    expect(glassModeFor({ os: 'android', version: 35, liquidGlass: false, reduceTransparency: true })).toBe('opaque');
    expect(glassModeFor({ ...base, os: 'web', version: 0 })).toBe('opaque');
  });
});

describe('osMajorVersion', () => {
  it('reads iOS strings and Android API levels', () => {
    expect(osMajorVersion('26.1')).toBe(26);
    expect(osMajorVersion('18')).toBe(18);
    expect(osMajorVersion(34)).toBe(34);
    expect(osMajorVersion('')).toBe(0);
  });
});

describe('Glass', () => {
  it('renders a GlassView in liquid mode', async () => {
    await renderWithProviders(
      <Glass mode="liquid" testID="g" interactive>
        <Text>inside</Text>
      </Glass>,
    );
    const glass = screen.getByTestId('g');
    expect(glass).toHaveProp('glassEffectStyle', 'regular');
    expect(glass).toHaveProp('isInteractive', true);
    expect(glass).toHaveProp('colorScheme', 'light');
    expect(screen.getByText('inside')).toBeOnTheScreen();
  });

  it('renders a system material blur in blur mode', async () => {
    await renderWithProviders(<Glass mode="blur" testID="g" />, { scheme: 'dark' });
    expect(screen.getByTestId('g')).toHaveProp('tint', 'systemMaterialDark');
    expect(screen.getByTestId('g')).toHaveStyle({ overflow: 'hidden' });
  });

  it('renders a translucent surface with a highlight on Android without a blur target', async () => {
    await renderWithProviders(<Glass mode="material" testID="g" />);
    const glass = screen.getByTestId('g');
    expect(glass).toHaveStyle({
      backgroundColor: palettes.light.surfaceTranslucent,
      borderWidth: 1,
      borderColor: palettes.light.highlight,
    });
    expect(glass).not.toHaveProp('blurMethod');
  });

  it('blurs the backdrop on Android when a blur target is given', async () => {
    // The exact ref type belongs to expo-blur; the test only needs a ref object.
    const target = createRef<View>() as unknown as NonNullable<GlassProps['blurTarget']>;
    await renderWithProviders(<Glass mode="material" testID="g" blurTarget={target} />);
    expect(screen.getByTestId('g')).toHaveProp('blurMethod', 'dimezisBlurViewSdk31Plus');
  });

  it('renders an opaque surface in opaque mode', async () => {
    await renderWithProviders(<Glass mode="opaque" testID="g" />);
    expect(screen.getByTestId('g')).toHaveStyle({ backgroundColor: palettes.light.surface });
  });

  it('becomes opaque when the system reduces transparency', async () => {
    const spy = jest.spyOn(AccessibilityInfo, 'isReduceTransparencyEnabled').mockResolvedValue(true);
    await renderWithProviders(<Glass testID="g" />);
    await waitFor(() => expect(screen.getByTestId('g')).toHaveStyle({ backgroundColor: palettes.light.surface }));
    spy.mockRestore();
  });
});

describe('GlassGroup', () => {
  it('uses GlassContainer only in liquid mode', async () => {
    await renderWithProviders(
      <GlassGroup mode="liquid" spacing={12} testID="group">
        <Text>a</Text>
      </GlassGroup>,
    );
    expect(screen.getByTestId('group')).toHaveProp('spacing', 12);
  });

  it('is a plain view otherwise', async () => {
    await renderWithProviders(
      <GlassGroup mode="opaque" spacing={12} testID="group">
        <Text>a</Text>
      </GlassGroup>,
    );
    expect(screen.getByTestId('group')).not.toHaveProp('spacing');
  });
});
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `pnpm exec jest src/ui/__tests__/Glass.test.tsx`

Expected: FAIL，`Cannot find module '../Glass'`。

- [ ] **Step 3: 写 `Glass.tsx`**

创建 `mobile/src/ui/Glass.tsx`：

```tsx
// The only file that imports expo-glass-effect and expo-blur. Screens use
// <Glass>, <GlassGroup> and <GlassBackdrop> instead (phase 4 spec 7.1).
import { BlurTargetView, BlurView } from 'expo-blur';
import { GlassContainer, GlassView, isGlassEffectAPIAvailable, isLiquidGlassAvailable } from 'expo-glass-effect';
import { useEffect, useState, type ComponentProps, type ReactNode } from 'react';
import {
  AccessibilityInfo,
  Platform,
  StyleSheet,
  View,
  type ColorValue,
  type StyleProp,
  type ViewProps,
  type ViewStyle,
} from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

export type GlassMode = 'liquid' | 'blur' | 'material' | 'opaque';

export interface GlassEnv {
  os: string;
  /** iOS major version, or the Android API level. */
  version: number;
  liquidGlass: boolean;
  reduceTransparency: boolean;
}

export function glassModeFor(env: GlassEnv): GlassMode {
  if (env.reduceTransparency) return 'opaque';
  if (env.os === 'ios') return env.version >= 26 && env.liquidGlass ? 'liquid' : 'blur';
  if (env.os === 'android') return env.version >= 31 ? 'material' : 'opaque';
  return 'opaque';
}

export function osMajorVersion(version: string | number): number {
  if (typeof version === 'number') return version;
  const major = Number.parseInt(version, 10);
  return Number.isFinite(major) ? major : 0;
}

let liquidCache: boolean | null = null;

/** Liquid Glass can be used: iOS 26+, the runtime API exists and the app is built for it. */
export function liquidGlassSupported(): boolean {
  if (liquidCache === null) {
    try {
      // isGlassEffectAPIAvailable guards against iOS 26 betas that lack the API.
      liquidCache = Platform.OS === 'ios' && isGlassEffectAPIAvailable() && isLiquidGlassAvailable();
    } catch {
      liquidCache = false;
    }
  }
  return liquidCache;
}

/** The iOS "Reduce Transparency" setting. React Native reports false on Android. */
export function useReduceTransparency(): boolean {
  const [enabled, setEnabled] = useState(false);
  useEffect(() => {
    let alive = true;
    AccessibilityInfo.isReduceTransparencyEnabled()
      .then((value) => {
        if (alive) setEnabled(value);
      })
      .catch(() => {});
    const subscription = AccessibilityInfo.addEventListener('reduceTransparencyChanged', setEnabled);
    return () => {
      alive = false;
      subscription.remove();
    };
  }, []);
  return enabled;
}

export function useGlassMode(): GlassMode {
  const reduceTransparency = useReduceTransparency();
  return glassModeFor({
    os: Platform.OS,
    version: osMajorVersion(Platform.Version),
    liquidGlass: liquidGlassSupported(),
    reduceTransparency,
  });
}

export interface GlassProps extends ViewProps {
  children?: ReactNode;
  /** Corner radius. Default: theme.radius.lg. */
  radius?: number;
  /** Liquid mode: react to touches (GlassView isInteractive). */
  interactive?: boolean;
  /** Liquid mode: tint of the glass. */
  tintColor?: ColorValue;
  /** Android: ref of a <GlassBackdrop> whose content is blurred behind this surface. */
  blurTarget?: ComponentProps<typeof BlurView>['blurTarget'];
  /** Blur intensity 1–100. Default 70. */
  intensity?: number;
  /** Overrides the detected mode. */
  mode?: GlassMode;
}

export function Glass({
  children,
  radius,
  interactive = false,
  tintColor,
  blurTarget,
  intensity = 70,
  mode,
  style,
  ...rest
}: GlassProps) {
  const theme = useTheme();
  const detected = useGlassMode();
  const effective = mode ?? detected;
  const shape: ViewStyle = { borderRadius: radius ?? theme.radius.lg };
  const tint = theme.scheme === 'dark' ? 'systemMaterialDark' : 'systemMaterialLight';
  const stroke: ViewStyle = { borderWidth: 1, borderColor: theme.colors.highlight };

  switch (effective) {
    case 'liquid':
      return (
        <GlassView
          {...rest}
          glassEffectStyle="regular"
          isInteractive={interactive}
          tintColor={tintColor}
          colorScheme={theme.scheme}
          style={[shape, style]}
        >
          {children}
        </GlassView>
      );
    case 'blur':
      return (
        <BlurView {...rest} intensity={intensity} tint={tint} style={[shape, styles.clip, style]}>
          {children}
        </BlurView>
      );
    case 'material':
      if (blurTarget) {
        return (
          <BlurView
            {...rest}
            intensity={intensity}
            tint={tint}
            blurMethod="dimezisBlurViewSdk31Plus"
            blurTarget={blurTarget}
            style={[shape, styles.clip, stroke, style]}
          >
            {children}
          </BlurView>
        );
      }
      return (
        <View {...rest} style={[shape, { backgroundColor: theme.colors.surfaceTranslucent }, stroke, style]}>
          {children}
        </View>
      );
    default:
      return (
        <View {...rest} style={[shape, { backgroundColor: theme.colors.surface }, style]}>
          {children}
        </View>
      );
  }
}

export interface GlassGroupProps {
  children: ReactNode;
  /** Liquid mode: distance at which neighbouring glass shapes merge. */
  spacing?: number;
  style?: StyleProp<ViewStyle>;
  testID?: string;
  mode?: GlassMode;
}

export function GlassGroup({ children, spacing, style, testID, mode }: GlassGroupProps) {
  const detected = useGlassMode();
  if ((mode ?? detected) === 'liquid') {
    return (
      <GlassContainer spacing={spacing} style={style} testID={testID}>
        {children}
      </GlassContainer>
    );
  }
  return (
    <View style={style} testID={testID}>
      {children}
    </View>
  );
}

/** Wrap content that floating <Glass blurTarget={ref}> surfaces should blur on Android. */
export const GlassBackdrop = BlurTargetView;

const styles = StyleSheet.create({
  clip: { overflow: 'hidden' },
});
```

- [ ] **Step 4: 运行测试，确认通过**

Run: `pnpm exec jest src/ui/__tests__/Glass.test.tsx`

Expected: PASS，12 个用例通过。

- [ ] **Step 5: 确认封装边界**

Run（在 `mobile/` 下）：

```bash
grep -rln "expo-glass-effect\|expo-blur" app src --include=*.ts --include=*.tsx
```

Expected: 只输出一行 `src/ui/Glass.tsx`。后续计划加文件后也必须如此（`jest.setup.ts` 在 `app`、`src` 之外，不计）。

- [ ] **Step 6: 类型检查、Lint、提交**

Run: `pnpm typecheck && pnpm lint`

Expected: 无错误。

```bash
git add mobile/src/ui/Glass.tsx mobile/src/ui/__tests__/Glass.test.tsx
git commit -m "feat(mobile): add the Glass wrapper with liquid glass, blur and opaque fallbacks"
```

---

### Task 11: 基础组件（一）：文字、页面、卡片、按钮、输入框、列表行、数字块

**Files:**
- Create: `mobile/src/ui/AppText.tsx`、`mobile/src/ui/Screen.tsx`、`mobile/src/ui/Card.tsx`、`mobile/src/ui/Button.tsx`、`mobile/src/ui/TextField.tsx`、`mobile/src/ui/ListRow.tsx`、`mobile/src/ui/StatTile.tsx`
- Test: `mobile/src/ui/__tests__/basics.test.tsx`

**Interfaces:**
- Consumes:
  - `@/theme/ThemeProvider`：`useTheme(): Theme`；`@/theme/tokens`：类型 `Palette`、`TextVariant`、`FontWeight`，`palettes`（测试用）。
  - `@/ui/Glass`：`Glass`（`mode?: GlassMode`、`radius?`、`style?`、`testID?`、其余 `ViewProps`）。
  - `@/test/render`：`renderWithProviders(ui, { scheme? })`。
  - `react-native-safe-area-context`：`useSafeAreaInsets()`（Expo Router 在根部自带 `SafeAreaProvider`）。
- Produces（每个组件一个文件，具名导出）：

  ```ts
  // AppText.tsx
  export type TextTone = 'primary' | 'secondary' | 'tertiary' | 'tint' | 'onTint' | 'onDanger' | 'danger' | 'warning' | 'success';
  export interface AppTextProps extends TextProps { variant?: TextVariant /* 'body' */; tone?: TextTone /* 'primary' */; weight?: FontWeight; align?: 'auto' | 'left' | 'center' | 'right' }
  export function AppText(props: AppTextProps): JSX.Element;

  // Screen.tsx
  export interface ScreenProps {
    children: ReactNode;
    scroll?: boolean;        // default true (ScrollView with contentInsetAdjustmentBehavior="automatic")
    padded?: boolean;        // default true
    bottomInset?: boolean;   // default true: Android adds the bottom safe area; pass false inside tabs
    refreshing?: boolean;    // default false
    onRefresh?: () => void;  // adds pull-to-refresh
    testID?: string;
  }
  export function Screen(props: ScreenProps): JSX.Element;

  // Card.tsx — glass by default; pressable cards must have an accessibility label
  interface CardBase { children: ReactNode; padded?: boolean /* true */; glass?: boolean /* true */; style?: StyleProp<ViewStyle>; testID?: string }
  export type CardProps =
    | (CardBase & { onPress?: undefined; accessibilityLabel?: string; accessibilityHint?: undefined })
    | (CardBase & { onPress: () => void; accessibilityLabel: string; accessibilityHint?: string });
  export function Card(props: CardProps): JSX.Element;

  // Button.tsx
  export type ButtonVariant = 'primary' | 'secondary' | 'plain' | 'destructive';
  export interface ButtonProps { label: string; onPress: () => void; variant?: ButtonVariant /* 'primary' */; disabled?: boolean; loading?: boolean; accessibilityHint?: string; testID?: string }
  export function Button(props: ButtonProps): JSX.Element;   // role button, name = label, min height 50

  // TextField.tsx
  export interface TextFieldProps extends Omit<TextInputProps, 'style' | 'placeholderTextColor' | 'editable' | 'accessibilityLabel'> {
    label: string; helper?: string; error?: string | null; disabled?: boolean;
  }
  export function TextField(props: TextFieldProps): JSX.Element;   // the TextInput's accessibilityLabel is `label`

  // ListRow.tsx
  export interface ListRowProps {
    title: string; subtitle?: string; value?: string; leading?: ReactNode; trailing?: ReactNode;
    onPress?: () => void; chevron?: boolean /* default: onPress given */; destructive?: boolean;
    accessibilityLabel?: string /* default: "title, subtitle, value" */; accessibilityHint?: string; testID?: string;
  }
  export function ListRow(props: ListRowProps): JSX.Element;

  // StatTile.tsx
  export type StatTone = 'default' | 'success' | 'warning' | 'danger';
  export interface StatTileProps { label: string; value: string | number; tone?: StatTone; caption?: string; onPress?: () => void; accessibilityHint?: string; testID?: string }
  export function StatTile(props: StatTileProps): JSX.Element;   // accessibility label "label, value[, caption]"
  ```

- [ ] **Step 1: 写失败的测试**

创建 `mobile/src/ui/__tests__/basics.test.tsx`：

```tsx
import { fireEvent, screen } from '@testing-library/react-native';
import { Text } from 'react-native';

import { renderWithProviders } from '@/test/render';
import { palettes } from '@/theme/tokens';

import { AppText } from '../AppText';
import { Button } from '../Button';
import { Card } from '../Card';
import { ListRow } from '../ListRow';
import { Screen } from '../Screen';
import { StatTile } from '../StatTile';
import { TextField } from '../TextField';

describe('AppText', () => {
  it('applies the tone color and the variant size', async () => {
    await renderWithProviders(
      <AppText tone="danger" variant="title">
        boom
      </AppText>,
      { scheme: 'dark' },
    );
    expect(screen.getByText('boom')).toHaveStyle({ color: palettes.dark.danger, fontSize: 22, fontWeight: '700' });
  });
});

describe('Screen', () => {
  it('scrolls by default and uses the background color', async () => {
    await renderWithProviders(
      <Screen testID="s">
        <Text>body</Text>
      </Screen>,
    );
    expect(screen.getByText('body')).toBeOnTheScreen();
    expect(screen.getByTestId('s')).toHaveStyle({ backgroundColor: palettes.light.background });
  });

  it('can render without scrolling', async () => {
    await renderWithProviders(
      <Screen testID="s" scroll={false} padded={false}>
        <Text>still</Text>
      </Screen>,
    );
    expect(screen.getByTestId('s')).toHaveStyle({ flex: 1, padding: 0 });
  });
});

describe('Card', () => {
  it('is a labelled group when static', async () => {
    await renderWithProviders(
      <Card accessibilityLabel="Status" testID="c">
        <Text>12 online</Text>
      </Card>,
    );
    expect(screen.getByLabelText('Status')).toBeOnTheScreen();
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('is a button when it has onPress', async () => {
    const onPress = jest.fn();
    await renderWithProviders(
      <Card onPress={onPress} accessibilityLabel="Open nas">
        <Text>nas</Text>
      </Card>,
    );
    await fireEvent.press(screen.getByRole('button', { name: 'Open nas' }));
    expect(onPress).toHaveBeenCalledTimes(1);
  });
});

describe('Button', () => {
  it('calls onPress', async () => {
    const onPress = jest.fn();
    await renderWithProviders(<Button label="Pair" onPress={onPress} />);
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(onPress).toHaveBeenCalledTimes(1);
  });

  it('does nothing while disabled', async () => {
    const onPress = jest.fn();
    await renderWithProviders(<Button label="Pair" onPress={onPress} disabled />);
    const button = screen.getByRole('button', { name: 'Pair' });
    expect(button).toBeDisabled();
    await fireEvent.press(button);
    expect(onPress).not.toHaveBeenCalled();
  });

  it('is busy and disabled while loading', async () => {
    await renderWithProviders(<Button label="Sign in" onPress={jest.fn()} loading />);
    const button = screen.getByRole('button', { name: 'Sign in' });
    expect(button).toBeBusy();
    expect(button).toBeDisabled();
  });
});

describe('TextField', () => {
  it('labels the input and reports changes', async () => {
    const onChangeText = jest.fn();
    await renderWithProviders(<TextField label="Server address" helper="For example" onChangeText={onChangeText} />);
    await fireEvent.changeText(screen.getByLabelText('Server address'), 'hub.example.com');
    expect(onChangeText).toHaveBeenCalledWith('hub.example.com');
    expect(screen.getByText('For example')).toBeOnTheScreen();
  });

  it('shows the error instead of the helper', async () => {
    await renderWithProviders(<TextField label="Server address" helper="For example" error="Enter the server address." />);
    expect(screen.getByText('Enter the server address.')).toBeOnTheScreen();
    expect(screen.queryByText('For example')).toBeNull();
  });
});

describe('ListRow', () => {
  it('builds its accessibility label and shows a chevron when pressable', async () => {
    const onPress = jest.fn();
    await renderWithProviders(<ListRow title="Home" subtitle="https://h" value="2" onPress={onPress} />);
    await fireEvent.press(screen.getByRole('button', { name: 'Home, https://h, 2' }));
    expect(onPress).toHaveBeenCalledTimes(1);
    expect(screen.getByText('\u203A')).toBeOnTheScreen();
  });

  it('is not a button without onPress', async () => {
    await renderWithProviders(<ListRow title="Version" value="1.4.0" />);
    expect(screen.queryByRole('button')).toBeNull();
    expect(screen.getByLabelText('Version, 1.4.0')).toBeOnTheScreen();
    expect(screen.queryByText('\u203A')).toBeNull();
  });
});

describe('StatTile', () => {
  it('reads label and value together', async () => {
    await renderWithProviders(<StatTile label="Online" value={12} tone="success" />);
    expect(screen.getByLabelText('Online, 12')).toBeOnTheScreen();
    expect(screen.getByText('12')).toHaveStyle({ color: palettes.light.success });
  });

  it('is a button when it has onPress', async () => {
    const onPress = jest.fn();
    await renderWithProviders(<StatTile label="Offline" value={0} tone="danger" onPress={onPress} />);
    await fireEvent.press(screen.getByRole('button', { name: 'Offline, 0' }));
    expect(onPress).toHaveBeenCalledTimes(1);
  });
});
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `pnpm exec jest src/ui/__tests__/basics.test.tsx`

Expected: FAIL，`Cannot find module '../AppText'`。

- [ ] **Step 3: 写 `AppText.tsx`**

创建 `mobile/src/ui/AppText.tsx`：

```tsx
import { Text, type TextProps } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';
import type { FontWeight, Palette, TextVariant } from '@/theme/tokens';

export type TextTone =
  | 'primary'
  | 'secondary'
  | 'tertiary'
  | 'tint'
  | 'onTint'
  | 'onDanger'
  | 'danger'
  | 'warning'
  | 'success';

const TONE_COLORS: Record<TextTone, keyof Palette> = {
  primary: 'text',
  secondary: 'textSecondary',
  tertiary: 'textTertiary',
  tint: 'tint',
  onTint: 'onTint',
  onDanger: 'onDanger',
  danger: 'danger',
  warning: 'warning',
  success: 'success',
};

export interface AppTextProps extends TextProps {
  variant?: TextVariant;
  tone?: TextTone;
  weight?: FontWeight;
  align?: 'auto' | 'left' | 'center' | 'right';
}

/** Text in the app's type scale. Font scaling stays on (Dynamic Type / font size setting). */
export function AppText({ variant = 'body', tone = 'primary', weight, align, style, ...rest }: AppTextProps) {
  const { colors, typography } = useTheme();
  const type = typography[variant];
  return (
    <Text
      {...rest}
      style={[
        {
          color: colors[TONE_COLORS[tone]],
          fontSize: type.fontSize,
          lineHeight: type.lineHeight,
          fontWeight: weight ?? type.fontWeight,
          textAlign: align,
        },
        style,
      ]}
    />
  );
}
```

- [ ] **Step 4: 写 `Screen.tsx`**

创建 `mobile/src/ui/Screen.tsx`：

```tsx
import type { ReactNode } from 'react';
import { Platform, RefreshControl, ScrollView, StyleSheet, View, type ViewStyle } from 'react-native';
import { useSafeAreaInsets } from 'react-native-safe-area-context';

import { useTheme } from '@/theme/ThemeProvider';

export interface ScreenProps {
  children: ReactNode;
  scroll?: boolean;
  padded?: boolean;
  /** Android draws edge to edge: add the bottom safe area. Pass false inside tabs. */
  bottomInset?: boolean;
  refreshing?: boolean;
  onRefresh?: () => void;
  testID?: string;
}

export function Screen({
  children,
  scroll = true,
  padded = true,
  bottomInset = true,
  refreshing = false,
  onRefresh,
  testID,
}: ScreenProps) {
  const { colors, spacing } = useTheme();
  const insets = useSafeAreaInsets();
  // On iOS contentInsetAdjustmentBehavior="automatic" already handles the safe area.
  const extraBottom = bottomInset && Platform.OS === 'android' ? insets.bottom : 0;
  const content: ViewStyle = {
    padding: padded ? spacing.lg : 0,
    paddingBottom: (padded ? spacing.xl : 0) + extraBottom,
    gap: spacing.md,
  };

  if (!scroll) {
    return (
      <View testID={testID} style={[styles.fill, { backgroundColor: colors.background }, content]}>
        {children}
      </View>
    );
  }

  return (
    <ScrollView
      testID={testID}
      style={[styles.fill, { backgroundColor: colors.background }]}
      contentContainerStyle={content}
      contentInsetAdjustmentBehavior="automatic"
      keyboardShouldPersistTaps="handled"
      automaticallyAdjustKeyboardInsets
      refreshControl={
        onRefresh ? (
          <RefreshControl
            refreshing={refreshing}
            onRefresh={onRefresh}
            tintColor={colors.textSecondary}
            colors={[colors.tint]}
          />
        ) : undefined
      }
    >
      {children}
    </ScrollView>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1 },
});
```

- [ ] **Step 5: 写 `Card.tsx`**

创建 `mobile/src/ui/Card.tsx`：

```tsx
import type { ReactNode } from 'react';
import { Pressable, type StyleProp, type ViewStyle } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { Glass } from './Glass';

interface CardBase {
  children: ReactNode;
  padded?: boolean;
  /** false: always an opaque surface (dense lists, skeletons). */
  glass?: boolean;
  style?: StyleProp<ViewStyle>;
  testID?: string;
}

interface StaticCard extends CardBase {
  onPress?: undefined;
  /** When given, the card is read as one element with this label. */
  accessibilityLabel?: string;
  accessibilityHint?: undefined;
}

interface PressableCard extends CardBase {
  onPress: () => void;
  accessibilityLabel: string;
  accessibilityHint?: string;
}

export type CardProps = StaticCard | PressableCard;

export function Card(props: CardProps) {
  const { children, padded = true, glass = true, style, testID } = props;
  const { spacing, radius } = useTheme();
  const surfaceStyle = [padded && { padding: spacing.lg }, style];
  const mode = glass ? undefined : 'opaque';

  if (props.onPress === undefined) {
    const labelled = props.accessibilityLabel !== undefined;
    return (
      <Glass
        mode={mode}
        radius={radius.lg}
        testID={testID}
        accessible={labelled ? true : undefined}
        accessibilityLabel={props.accessibilityLabel}
        style={surfaceStyle}
      >
        {children}
      </Glass>
    );
  }

  return (
    <Pressable
      onPress={props.onPress}
      accessibilityRole="button"
      accessibilityLabel={props.accessibilityLabel}
      accessibilityHint={props.accessibilityHint}
      testID={testID}
      // Scale instead of opacity: glass must not sit under a parent with opacity < 1.
      style={({ pressed }) => ({ transform: [{ scale: pressed ? 0.98 : 1 }] })}
    >
      <Glass mode={mode} radius={radius.lg} style={surfaceStyle}>
        {children}
      </Glass>
    </Pressable>
  );
}
```

- [ ] **Step 6: 写 `Button.tsx`**

创建 `mobile/src/ui/Button.tsx`：

```tsx
import { ActivityIndicator, Pressable } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText } from './AppText';

export type ButtonVariant = 'primary' | 'secondary' | 'plain' | 'destructive';

export interface ButtonProps {
  label: string;
  onPress: () => void;
  variant?: ButtonVariant;
  disabled?: boolean;
  /** Shows a spinner; the button is disabled and reported as busy. */
  loading?: boolean;
  accessibilityHint?: string;
  testID?: string;
}

interface Look {
  background: 'tint' | 'surfaceMuted' | 'danger' | null;
  text: 'onTint' | 'tint' | 'onDanger';
}

const LOOKS: Record<ButtonVariant, Look> = {
  primary: { background: 'tint', text: 'onTint' },
  secondary: { background: 'surfaceMuted', text: 'tint' },
  plain: { background: null, text: 'tint' },
  destructive: { background: 'danger', text: 'onDanger' },
};

export function Button({
  label,
  onPress,
  variant = 'primary',
  disabled = false,
  loading = false,
  accessibilityHint,
  testID,
}: ButtonProps) {
  const { colors, radius, spacing } = useTheme();
  const look = LOOKS[variant];
  const inactive = disabled || loading;

  return (
    <Pressable
      onPress={onPress}
      disabled={inactive}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityHint={accessibilityHint}
      accessibilityState={{ disabled: inactive, busy: loading }}
      testID={testID}
      style={({ pressed }) => ({
        minHeight: 50,
        borderRadius: radius.md,
        backgroundColor: look.background ? colors[look.background] : 'transparent',
        flexDirection: 'row',
        alignItems: 'center',
        justifyContent: 'center',
        gap: spacing.sm,
        paddingHorizontal: spacing.lg,
        paddingVertical: spacing.sm,
        opacity: inactive ? 0.5 : pressed ? 0.8 : 1,
      })}
    >
      {loading ? <ActivityIndicator color={colors[look.text]} /> : null}
      <AppText variant="headline" tone={look.text} align="center">
        {label}
      </AppText>
    </Pressable>
  );
}
```

- [ ] **Step 7: 写 `TextField.tsx`**

创建 `mobile/src/ui/TextField.tsx`：

```tsx
import { useState } from 'react';
import { TextInput, View, type TextInputProps } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText } from './AppText';

export interface TextFieldProps
  extends Omit<TextInputProps, 'style' | 'placeholderTextColor' | 'editable' | 'accessibilityLabel'> {
  label: string;
  helper?: string;
  error?: string | null;
  disabled?: boolean;
}

export function TextField({ label, helper, error, disabled = false, onFocus, onBlur, ...input }: TextFieldProps) {
  const { colors, radius, spacing, typography } = useTheme();
  const [focused, setFocused] = useState(false);
  const borderColor = error ? colors.danger : focused ? colors.tint : colors.border;

  return (
    <View style={{ gap: spacing.xs }}>
      {/* The input carries the label for screen readers; hide the visual copy. */}
      <AppText variant="subhead" tone="secondary" accessibilityElementsHidden importantForAccessibility="no">
        {label}
      </AppText>
      <TextInput
        {...input}
        editable={!disabled}
        accessibilityLabel={label}
        accessibilityHint={error ?? helper}
        accessibilityState={{ disabled }}
        placeholderTextColor={colors.textTertiary}
        onFocus={(event) => {
          setFocused(true);
          onFocus?.(event);
        }}
        onBlur={(event) => {
          setFocused(false);
          onBlur?.(event);
        }}
        style={{
          minHeight: 48,
          borderRadius: radius.md,
          borderWidth: error ? 2 : 1,
          borderColor,
          backgroundColor: colors.surface,
          color: colors.text,
          paddingHorizontal: spacing.md,
          paddingVertical: spacing.sm,
          fontSize: typography.body.fontSize,
          opacity: disabled ? 0.5 : 1,
        }}
      />
      {error ? (
        <View style={{ flexDirection: 'row', gap: spacing.xs }}>
          <AppText variant="footnote" tone="danger" accessible={false} importantForAccessibility="no">
            {'\u26A0\uFE0E'}
          </AppText>
          <AppText variant="footnote" tone="danger" accessibilityLiveRegion="polite" style={{ flex: 1 }}>
            {error}
          </AppText>
        </View>
      ) : helper ? (
        <AppText variant="footnote" tone="secondary">
          {helper}
        </AppText>
      ) : null}
    </View>
  );
}
```

- [ ] **Step 8: 写 `ListRow.tsx`**

创建 `mobile/src/ui/ListRow.tsx`：

```tsx
import type { ReactNode } from 'react';
import { Pressable, View, type ViewStyle } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText } from './AppText';

export interface ListRowProps {
  title: string;
  subtitle?: string;
  value?: string;
  leading?: ReactNode;
  /** Interactive trailing content (a switch) keeps its own accessibility. */
  trailing?: ReactNode;
  onPress?: () => void;
  chevron?: boolean;
  destructive?: boolean;
  accessibilityLabel?: string;
  accessibilityHint?: string;
  testID?: string;
}

export function ListRow({
  title,
  subtitle,
  value,
  leading,
  trailing,
  onPress,
  chevron,
  destructive = false,
  accessibilityLabel,
  accessibilityHint,
  testID,
}: ListRowProps) {
  const { spacing } = useTheme();
  const showChevron = chevron ?? onPress !== undefined;
  const label = accessibilityLabel ?? [title, subtitle, value].filter((part): part is string => !!part).join(', ');
  const rowStyle: ViewStyle = {
    flexDirection: 'row',
    alignItems: 'center',
    gap: spacing.md,
    minHeight: 48,
    paddingVertical: spacing.sm,
  };

  const body = (
    <>
      {leading}
      <View style={{ flex: 1, gap: spacing.xxs }}>
        <AppText variant="body" tone={destructive ? 'danger' : 'primary'}>
          {title}
        </AppText>
        {subtitle ? (
          <AppText variant="footnote" tone="secondary">
            {subtitle}
          </AppText>
        ) : null}
      </View>
      {value ? (
        <AppText variant="body" tone="secondary" style={{ flexShrink: 1 }} numberOfLines={1}>
          {value}
        </AppText>
      ) : null}
      {trailing}
      {showChevron ? (
        <AppText variant="headline" tone="tertiary" accessible={false} importantForAccessibility="no">
          {'\u203A'}
        </AppText>
      ) : null}
    </>
  );

  if (!onPress) {
    return (
      <View
        testID={testID}
        style={rowStyle}
        accessible={trailing === undefined}
        accessibilityLabel={trailing === undefined ? label : undefined}
      >
        {body}
      </View>
    );
  }

  return (
    <Pressable
      testID={testID}
      onPress={onPress}
      accessibilityRole="button"
      accessibilityLabel={label}
      accessibilityHint={accessibilityHint}
      style={({ pressed }) => [rowStyle, { opacity: pressed ? 0.6 : 1 }]}
    >
      {body}
    </Pressable>
  );
}
```

- [ ] **Step 9: 写 `StatTile.tsx`**

创建 `mobile/src/ui/StatTile.tsx`：

```tsx
import { View } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText, type TextTone } from './AppText';
import { Card } from './Card';

export type StatTone = 'default' | 'success' | 'warning' | 'danger';

export interface StatTileProps {
  label: string;
  value: string | number;
  tone?: StatTone;
  caption?: string;
  onPress?: () => void;
  accessibilityHint?: string;
  testID?: string;
}

const TONES: Record<StatTone, TextTone> = {
  default: 'primary',
  success: 'success',
  warning: 'warning',
  danger: 'danger',
};

export function StatTile({ label, value, tone = 'default', caption, onPress, accessibilityHint, testID }: StatTileProps) {
  const { spacing } = useTheme();
  const shown = String(value);
  const a11y = [label, shown, caption].filter((part): part is string => !!part).join(', ');
  const body = (
    <View style={{ gap: spacing.xxs }}>
      <AppText variant="title" tone={TONES[tone]} numberOfLines={1}>
        {shown}
      </AppText>
      <AppText variant="footnote" tone="secondary" numberOfLines={2}>
        {label}
      </AppText>
      {caption ? (
        <AppText variant="caption" tone="tertiary" numberOfLines={1}>
          {caption}
        </AppText>
      ) : null}
    </View>
  );

  if (onPress) {
    return (
      <Card onPress={onPress} accessibilityLabel={a11y} accessibilityHint={accessibilityHint} testID={testID} style={{ flex: 1 }}>
        {body}
      </Card>
    );
  }
  return (
    <Card accessibilityLabel={a11y} testID={testID} style={{ flex: 1 }}>
      {body}
    </Card>
  );
}
```

- [ ] **Step 10: 运行测试，确认通过**

Run: `pnpm exec jest src/ui/__tests__/basics.test.tsx`

Expected: PASS，14 个用例通过。

- [ ] **Step 11: 类型检查、Lint、提交**

Run: `pnpm typecheck && pnpm lint`

Expected: 无错误（`react/jsx-no-literals` 不报错：所有字符都放在 `{'…'}` 表达式里或来自属性）。

```bash
git add mobile/src/ui
git commit -m "feat(mobile): add base UI components (text, screen, card, button, field, row, stat tile)"
```

---

### Task 12: 基础组件（二）：分段控件、横幅、空状态、错误状态、骨架、状态点、级别徽章与统一出口

**Files:**
- Create: `mobile/src/ui/SegmentedControl.tsx`、`mobile/src/ui/Banner.tsx`、`mobile/src/ui/EmptyState.tsx`、`mobile/src/ui/ErrorState.tsx`、`mobile/src/ui/Skeleton.tsx`、`mobile/src/ui/StatusDot.tsx`、`mobile/src/ui/SeverityBadge.tsx`、`mobile/src/ui/index.ts`
- Test: `mobile/src/ui/__tests__/feedback.test.tsx`

**Interfaces:**
- Consumes:
  - 任务 11 的 `AppText`（`variant`、`tone`、`weight`、`align`）、`Button`（`label`、`onPress`、`variant`）、`Card`（`glass`、`children`）。
  - `@/theme/ThemeProvider`：`useTheme()`；`@/theme/tokens`：`severityColor(colors, severity)`、类型 `Palette`。
  - `@/api/errorKey`：`apiErrorKey(err: unknown): string`；`@/api/errors`：`ApiError`（测试用）；`@/api/types`：类型 `Severity`。
  - `react-i18next`：`useTranslation()`；语言包键 `common.errorTitle`、`common.retry`、`common.loading`、`status.online|offline|unknown`、`severity.info|warning|critical`、`errors.*`。
- Produces：

  ```ts
  // SegmentedControl.tsx — a radio group; the selected segment is also bold and outlined
  export interface SegmentOption<T extends string> { value: T; label: string }
  export interface SegmentedControlProps<T extends string> { options: readonly SegmentOption<T>[]; value: T; onChange: (value: T) => void; accessibilityLabel: string; testID?: string }
  export function SegmentedControl<T extends string>(props: SegmentedControlProps<T>): JSX.Element;

  // Banner.tsx — an icon glyph per tone besides the color
  export type BannerTone = 'info' | 'success' | 'warning' | 'danger';
  export interface BannerProps { tone: BannerTone; title: string; message?: string; actionLabel?: string; onAction?: () => void; testID?: string }
  export function Banner(props: BannerProps): JSX.Element;

  // EmptyState.tsx
  export interface EmptyStateProps { title: string; message?: string; icon?: ReactNode; actionLabel?: string; onAction?: () => void; testID?: string }
  export function EmptyState(props: EmptyStateProps): JSX.Element;

  // ErrorState.tsx — message from apiErrorKey(error); "Try again" when onRetry is given
  export interface ErrorStateProps { error: unknown; onRetry?: () => void; title?: string; testID?: string }
  export function ErrorState(props: ErrorStateProps): JSX.Element;

  // Skeleton.tsx
  export interface SkeletonProps { width?: DimensionValue /* '100%' */; height?: number /* 16 */; radius?: number; style?: StyleProp<ViewStyle>; testID?: string }
  export function Skeleton(props: SkeletonProps): JSX.Element;
  export interface SkeletonListProps { rows?: number /* 3 */; testID?: string }
  export function SkeletonList(props: SkeletonListProps): JSX.Element;   // one busy element labelled common.loading

  // StatusDot.tsx — online: filled dot, offline: ring, unknown: dash
  export type DeviceStatus = 'online' | 'offline' | 'unknown';
  export interface StatusDotProps { status: DeviceStatus; showLabel?: boolean; size?: number /* 10 */; testID?: string }
  export function StatusDot(props: StatusDotProps): JSX.Element;

  // SeverityBadge.tsx — outlined pill with glyph + translated label
  export interface SeverityBadgeProps { severity: Severity; testID?: string }
  export function SeverityBadge(props: SeverityBadgeProps): JSX.Element;
  ```
  - `src/ui/index.ts` 重新导出 `AppText`、`Screen`、`Card`、`Button`、`TextField`、`ListRow`、`StatTile`、`SegmentedControl`、`Banner`、`EmptyState`、`ErrorState`、`Skeleton`、`SkeletonList`、`StatusDot`、`SeverityBadge`、`Glass`、`GlassGroup`、`GlassBackdrop`、`useGlassMode` 及其类型。页面一律从 `@/ui` 导入。

- [ ] **Step 1: 写失败的测试**

创建 `mobile/src/ui/__tests__/feedback.test.tsx`：

```tsx
import { fireEvent, screen } from '@testing-library/react-native';

import { ApiError } from '@/api/errors';
import { renderWithProviders } from '@/test/render';

import * as ui from '../index';
import {
  Banner,
  EmptyState,
  ErrorState,
  SegmentedControl,
  SeverityBadge,
  SkeletonList,
  StatusDot,
} from '../index';

describe('SegmentedControl', () => {
  const options = [
    { value: 'code', label: 'Pairing code' },
    { value: 'password', label: 'Password' },
  ] as const;

  it('marks the selected option and reports changes', async () => {
    const onChange = jest.fn();
    await renderWithProviders(
      <SegmentedControl options={options} value="code" onChange={onChange} accessibilityLabel="How to sign in" />,
    );
    expect(screen.getByRole('radio', { name: 'Pairing code' })).toBeChecked();
    expect(screen.getByRole('radio', { name: 'Password' })).not.toBeChecked();

    await fireEvent.press(screen.getByRole('radio', { name: 'Password' }));
    expect(onChange).toHaveBeenCalledWith('password');

    await fireEvent.press(screen.getByRole('radio', { name: 'Pairing code' }));
    expect(onChange).toHaveBeenCalledTimes(1);
  });
});

describe('Banner', () => {
  it('shows title, message and an action', async () => {
    const onAction = jest.fn();
    await renderWithProviders(
      <Banner tone="warning" title="Unencrypted connection" message="Use https." actionLabel="Learn more" onAction={onAction} />,
    );
    expect(screen.getByText('Unencrypted connection')).toBeOnTheScreen();
    expect(screen.getByText('Use https.')).toBeOnTheScreen();
    expect(screen.getByText('\u26A0\uFE0E')).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: 'Learn more' }));
    expect(onAction).toHaveBeenCalledTimes(1);
  });
});

describe('EmptyState', () => {
  it('shows a header and an optional action', async () => {
    const onAction = jest.fn();
    await renderWithProviders(<EmptyState title="Alerts" message="Nothing yet." actionLabel="Add" onAction={onAction} />);
    expect(screen.getByRole('header', { name: 'Alerts' })).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: 'Add' }));
    expect(onAction).toHaveBeenCalledTimes(1);
  });

  it('has no button without an action', async () => {
    await renderWithProviders(<EmptyState title="Alerts" />);
    expect(screen.queryByRole('button')).toBeNull();
  });
});

describe('ErrorState', () => {
  it('explains the error and retries', async () => {
    const onRetry = jest.fn();
    await renderWithProviders(<ErrorState error={new ApiError({ kind: 'network' })} onRetry={onRetry} />);
    expect(screen.getByText('Something went wrong')).toBeOnTheScreen();
    expect(screen.getByText(/Cannot reach the server/)).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: 'Try again' }));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it('speaks Chinese when the app does', async () => {
    await renderWithProviders(<ErrorState error={new Error('x')} onRetry={jest.fn()} />, { language: 'zh-CN' });
    expect(screen.getByText('出错了')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: '重试' })).toBeOnTheScreen();
  });
});

describe('SkeletonList', () => {
  it('is one busy element for screen readers', async () => {
    await renderWithProviders(<SkeletonList rows={2} />);
    expect(screen.getByLabelText('Loading…')).toBeBusy();
  });
});

describe('StatusDot', () => {
  it('is labelled with the status', async () => {
    await renderWithProviders(<StatusDot status="offline" />);
    expect(screen.getByLabelText('Offline')).toBeOnTheScreen();
    expect(screen.queryByText('Offline')).toBeNull();
  });

  it('can show the label as text', async () => {
    await renderWithProviders(<StatusDot status="online" showLabel />);
    expect(screen.getByText('Online')).toBeOnTheScreen();
  });
});

describe('SeverityBadge', () => {
  it('shows the translated level', async () => {
    await renderWithProviders(<SeverityBadge severity="critical" />);
    expect(screen.getByLabelText('Critical')).toBeOnTheScreen();
  });

  it('uses the Chinese label', async () => {
    await renderWithProviders(<SeverityBadge severity="critical" />, { language: 'zh-CN' });
    expect(screen.getByText('严重')).toBeOnTheScreen();
  });
});

describe('ui index', () => {
  it('exports every component', () => {
    for (const name of [
      'AppText',
      'Screen',
      'Card',
      'Button',
      'TextField',
      'ListRow',
      'StatTile',
      'SegmentedControl',
      'Banner',
      'EmptyState',
      'ErrorState',
      'Skeleton',
      'SkeletonList',
      'StatusDot',
      'SeverityBadge',
      'Glass',
      'GlassGroup',
      'GlassBackdrop',
      'useGlassMode',
    ]) {
      expect([name, typeof (ui as Record<string, unknown>)[name]]).not.toEqual([name, 'undefined']);
    }
  });
});
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `pnpm exec jest src/ui/__tests__/feedback.test.tsx`

Expected: FAIL，`Cannot find module '../index'`。

- [ ] **Step 3: 写 `SegmentedControl.tsx`**

创建 `mobile/src/ui/SegmentedControl.tsx`：

```tsx
import { Pressable, View } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText } from './AppText';

export interface SegmentOption<T extends string> {
  value: T;
  label: string;
}

export interface SegmentedControlProps<T extends string> {
  options: readonly SegmentOption<T>[];
  value: T;
  onChange: (value: T) => void;
  accessibilityLabel: string;
  testID?: string;
}

export function SegmentedControl<T extends string>({
  options,
  value,
  onChange,
  accessibilityLabel,
  testID,
}: SegmentedControlProps<T>) {
  const { colors, radius, spacing } = useTheme();
  return (
    <View
      testID={testID}
      accessibilityRole="radiogroup"
      accessibilityLabel={accessibilityLabel}
      style={{
        flexDirection: 'row',
        backgroundColor: colors.surfaceMuted,
        borderRadius: radius.md,
        padding: spacing.xxs,
        gap: spacing.xxs,
      }}
    >
      {options.map((option) => {
        const selected = option.value === value;
        return (
          <Pressable
            key={option.value}
            accessibilityRole="radio"
            accessibilityState={{ checked: selected }}
            accessibilityLabel={option.label}
            onPress={() => {
              if (!selected) onChange(option.value);
            }}
            style={{
              flex: 1,
              minHeight: 40,
              alignItems: 'center',
              justifyContent: 'center',
              paddingHorizontal: spacing.sm,
              borderRadius: radius.sm,
              backgroundColor: selected ? colors.surface : 'transparent',
              borderWidth: selected ? 1 : 0,
              borderColor: colors.border,
            }}
          >
            <AppText variant="subhead" weight={selected ? '600' : '400'} tone={selected ? 'primary' : 'secondary'}>
              {option.label}
            </AppText>
          </Pressable>
        );
      })}
    </View>
  );
}
```

- [ ] **Step 4: 写 `Banner.tsx`、`EmptyState.tsx`、`ErrorState.tsx`**

创建 `mobile/src/ui/Banner.tsx`：

```tsx
import { View } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';
import type { Palette } from '@/theme/tokens';

import { AppText, type TextTone } from './AppText';
import { Button } from './Button';

export type BannerTone = 'info' | 'success' | 'warning' | 'danger';

export interface BannerProps {
  tone: BannerTone;
  title: string;
  message?: string;
  actionLabel?: string;
  onAction?: () => void;
  testID?: string;
}

// A glyph per tone so the level never depends on color alone. U+FE0E asks for
// the text (not emoji) presentation.
const GLYPHS: Record<BannerTone, string> = {
  info: '\u2139\uFE0E',
  success: '\u2713',
  warning: '\u26A0\uFE0E',
  danger: '\u2715',
};

const ACCENTS: Record<BannerTone, keyof Palette> = {
  info: 'info',
  success: 'success',
  warning: 'warning',
  danger: 'danger',
};

const GLYPH_TONES: Record<BannerTone, TextTone> = {
  info: 'tint',
  success: 'success',
  warning: 'warning',
  danger: 'danger',
};

export function Banner({ tone, title, message, actionLabel, onAction, testID }: BannerProps) {
  const { colors, radius, spacing } = useTheme();
  const urgent = tone === 'warning' || tone === 'danger';
  return (
    <View
      testID={testID}
      accessibilityLiveRegion={urgent ? 'polite' : 'none'}
      style={{
        flexDirection: 'row',
        gap: spacing.md,
        padding: spacing.md,
        borderRadius: radius.md,
        borderWidth: 1,
        borderColor: colors[ACCENTS[tone]],
        backgroundColor: colors.surface,
      }}
    >
      <AppText variant="headline" tone={GLYPH_TONES[tone]} accessible={false} importantForAccessibility="no">
        {GLYPHS[tone]}
      </AppText>
      <View style={{ flex: 1, gap: spacing.xs }}>
        <AppText variant="headline">{title}</AppText>
        {message ? (
          <AppText variant="subhead" tone="secondary">
            {message}
          </AppText>
        ) : null}
        {actionLabel && onAction ? <Button variant="plain" label={actionLabel} onPress={onAction} /> : null}
      </View>
    </View>
  );
}
```

创建 `mobile/src/ui/EmptyState.tsx`：

```tsx
import type { ReactNode } from 'react';
import { View } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText } from './AppText';
import { Button } from './Button';

export interface EmptyStateProps {
  title: string;
  message?: string;
  icon?: ReactNode;
  actionLabel?: string;
  onAction?: () => void;
  testID?: string;
}

export function EmptyState({ title, message, icon, actionLabel, onAction, testID }: EmptyStateProps) {
  const { spacing } = useTheme();
  return (
    <View
      testID={testID}
      style={{
        alignItems: 'center',
        justifyContent: 'center',
        gap: spacing.md,
        paddingVertical: spacing.xxl,
        paddingHorizontal: spacing.lg,
      }}
    >
      {icon}
      <AppText variant="title" align="center" accessibilityRole="header">
        {title}
      </AppText>
      {message ? (
        <AppText variant="body" tone="secondary" align="center">
          {message}
        </AppText>
      ) : null}
      {actionLabel && onAction ? (
        <View style={{ alignSelf: 'stretch' }}>
          <Button label={actionLabel} onPress={onAction} />
        </View>
      ) : null}
    </View>
  );
}
```

创建 `mobile/src/ui/ErrorState.tsx`：

```tsx
import { useTranslation } from 'react-i18next';

import { apiErrorKey } from '@/api/errorKey';

import { AppText } from './AppText';
import { EmptyState } from './EmptyState';

export interface ErrorStateProps {
  error: unknown;
  onRetry?: () => void;
  title?: string;
  testID?: string;
}

export function ErrorState({ error, onRetry, title, testID }: ErrorStateProps) {
  const { t } = useTranslation();
  return (
    <EmptyState
      testID={testID}
      icon={
        <AppText variant="largeTitle" tone="danger" accessible={false} importantForAccessibility="no">
          {'\u26A0\uFE0E'}
        </AppText>
      }
      title={title ?? t('common.errorTitle')}
      message={t(apiErrorKey(error))}
      actionLabel={onRetry ? t('common.retry') : undefined}
      onAction={onRetry}
    />
  );
}
```

- [ ] **Step 5: 写 `Skeleton.tsx`、`StatusDot.tsx`、`SeverityBadge.tsx`**

创建 `mobile/src/ui/Skeleton.tsx`：

```tsx
import { useTranslation } from 'react-i18next';
import { View, type DimensionValue, type StyleProp, type ViewStyle } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { Card } from './Card';

export interface SkeletonProps {
  width?: DimensionValue;
  height?: number;
  radius?: number;
  style?: StyleProp<ViewStyle>;
  testID?: string;
}

/** A static placeholder block (no animation, so "reduce motion" needs no special case). */
export function Skeleton({ width = '100%', height = 16, radius, style, testID }: SkeletonProps) {
  const theme = useTheme();
  return (
    <View
      testID={testID}
      accessible={false}
      importantForAccessibility="no-hide-descendants"
      style={[{ width, height, borderRadius: radius ?? theme.radius.sm, backgroundColor: theme.colors.surfaceMuted }, style]}
    />
  );
}

export interface SkeletonListProps {
  rows?: number;
  testID?: string;
}

export function SkeletonList({ rows = 3, testID }: SkeletonListProps) {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  return (
    <View
      testID={testID}
      accessible
      accessibilityLabel={t('common.loading')}
      accessibilityState={{ busy: true }}
      style={{ gap: spacing.md }}
    >
      {Array.from({ length: rows }, (_, index) => (
        <Card key={index} glass={false}>
          <View style={{ gap: spacing.sm }}>
            <Skeleton width="60%" height={18} />
            <Skeleton height={14} />
            <Skeleton width="40%" height={14} />
          </View>
        </Card>
      ))}
    </View>
  );
}
```

创建 `mobile/src/ui/StatusDot.tsx`：

```tsx
import { useTranslation } from 'react-i18next';
import { View, type ViewStyle } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';

import { AppText } from './AppText';

export type DeviceStatus = 'online' | 'offline' | 'unknown';

export interface StatusDotProps {
  status: DeviceStatus;
  showLabel?: boolean;
  size?: number;
  testID?: string;
}

const STATUS_KEYS: Record<DeviceStatus, string> = {
  online: 'status.online',
  offline: 'status.offline',
  unknown: 'status.unknown',
};

export function StatusDot({ status, showLabel = false, size = 10, testID }: StatusDotProps) {
  const { t } = useTranslation();
  const { colors, spacing } = useTheme();
  const color = colors[status];
  const label = t(STATUS_KEYS[status]);
  // The shape differs as well as the color: filled dot, ring, dash.
  const shape: ViewStyle =
    status === 'online'
      ? { width: size, height: size, borderRadius: size / 2, backgroundColor: color }
      : status === 'offline'
        ? { width: size, height: size, borderRadius: size / 2, borderWidth: 2, borderColor: color }
        : { width: size, height: 2, borderRadius: 1, backgroundColor: color };

  return (
    <View
      testID={testID}
      accessible
      accessibilityLabel={label}
      style={{ flexDirection: 'row', alignItems: 'center', gap: spacing.xs }}
    >
      <View style={shape} />
      {showLabel ? (
        <AppText variant="footnote" tone="secondary">
          {label}
        </AppText>
      ) : null}
    </View>
  );
}
```

创建 `mobile/src/ui/SeverityBadge.tsx`：

```tsx
import { useTranslation } from 'react-i18next';
import { View } from 'react-native';

import type { Severity } from '@/api/types';
import { useTheme } from '@/theme/ThemeProvider';
import { severityColor } from '@/theme/tokens';

import { AppText } from './AppText';

export interface SeverityBadgeProps {
  severity: Severity;
  testID?: string;
}

const SEVERITY_KEYS: Record<Severity, string> = {
  info: 'severity.info',
  warning: 'severity.warning',
  critical: 'severity.critical',
};

const GLYPHS: Record<Severity, string> = {
  info: '\u2139\uFE0E',
  warning: '\u26A0\uFE0E',
  critical: '\u203C\uFE0E',
};

export function SeverityBadge({ severity, testID }: SeverityBadgeProps) {
  const { t } = useTranslation();
  const { colors, radius, spacing } = useTheme();
  const color = severityColor(colors, severity);
  const label = t(SEVERITY_KEYS[severity]);
  return (
    <View
      testID={testID}
      accessible
      accessibilityLabel={label}
      style={{
        flexDirection: 'row',
        alignItems: 'center',
        alignSelf: 'flex-start',
        gap: spacing.xxs,
        paddingHorizontal: spacing.sm,
        paddingVertical: spacing.xxs,
        borderRadius: radius.pill,
        borderWidth: 1,
        borderColor: color,
      }}
    >
      <AppText variant="caption" weight="700" style={{ color }}>
        {GLYPHS[severity]}
      </AppText>
      <AppText variant="caption" weight="600" style={{ color }}>
        {label}
      </AppText>
    </View>
  );
}
```

- [ ] **Step 6: 写统一出口**

创建 `mobile/src/ui/index.ts`：

```ts
export * from './AppText';
export * from './Banner';
export * from './Button';
export * from './Card';
export * from './EmptyState';
export * from './ErrorState';
export * from './Glass';
export * from './ListRow';
export * from './Screen';
export * from './SegmentedControl';
export * from './SeverityBadge';
export * from './Skeleton';
export * from './StatTile';
export * from './StatusDot';
export * from './TextField';
```

- [ ] **Step 7: 运行测试，确认通过**

Run: `pnpm exec jest src/ui`

Expected: PASS，`Glass.test.tsx`、`basics.test.tsx`、`feedback.test.tsx` 全部通过（`feedback.test.tsx` 12 个用例）。

- [ ] **Step 8: 类型检查、Lint、提交**

Run: `pnpm typecheck && pnpm lint && pnpm exec jest src/i18n`

Expected: 无错误；`src/i18n/__tests__/sources.test.ts` 仍通过（新组件里没有中文，用到的键都在语言包里）。

```bash
git add mobile/src/ui
git commit -m "feat(mobile): add feedback components and the ui barrel export"
```

---

### Task 13: 添加服务端的纯逻辑

地址规范化（未写协议时按 `https`）、配对二维码与深链解析、本机信息、「配对/登录 → 存入服务端列表」两个动作、以及把各种失败翻译成语言包键。全部是纯函数或依赖注入，不碰界面。

**Files:**
- Create: `mobile/src/connect/url.ts`、`mobile/src/connect/pairingUri.ts`、`mobile/src/connect/device.ts`、`mobile/src/connect/actions.ts`、`mobile/src/connect/errors.ts`
- Test: `mobile/src/connect/__tests__/url.test.ts`、`mobile/src/connect/__tests__/pairingUri.test.ts`、`mobile/src/connect/__tests__/device.test.ts`、`mobile/src/connect/__tests__/actions.test.ts`、`mobile/src/connect/__tests__/errors.test.ts`

**Interfaces:**
- Consumes:
  - `@/api/client`：`createApiClient({ baseUrl, fetchImpl })`、类型 `ApiClient`、`FetchLike`、`HttpRequestInit`（测试用）。
  - `@/api/mobileAuth`：`pairComplete(api, { code, name, platform, app_version })`、`mobileLogin(api, { username, password, totp?, name, platform, app_version })`（都返回 `MobileSession { token, widgetToken, user, hub: { instanceId, name, version } }`），类型 `MobileDeviceInfo`、`MobilePlatform`。
  - `@/api/session`：`publicApi(baseUrl): ApiClient`（不带令牌）。
  - `@/api/errors`：`ApiError`、`isApiError`；`@/api/errorKey`：`apiErrorKey(err)`。
  - `@/stores/hubs`：`useHubs`（`getState().addHub(input: NewHub): Promise<HubRecord>`；`persist.hasHydrated()`、`persist.onFinishHydration(cb)` 返回取消函数）、`getHubTokens(id)`、`__resetHubsForTests()`、类型 `NewHub`、`HubRecord`。
  - `expo-device`（`modelName`、`deviceName`）、`expo-constants`（`expoConfig.version`），替身见 `jest.setup.ts`。
  - 服务端错误码（第 4 期计划 1 的 OpenAPI 与「给 App 计划的接口摘要」，任务 0 Step 2 已核对）：配对 400 `bad_request`、401 `invalid_pair_code`、403 `password_change_required`、409 `too_many_devices`/`setup_required`、429 `rate_limited`；登录 400 `bad_request`、401 `invalid_credentials`/`totp_required`/`invalid_totp`、403 `password_login_disabled`/`password_change_required`、409 `too_many_devices`/`setup_required`、429 `locked`。配对码为 8 位数字。
- Produces:

  ```ts
  // url.ts
  export type HubUrlCheck = { ok: true; url: string; insecure: boolean } | { ok: false; reason: 'empty' | 'invalid' };
  export function normalizeHubUrl(input: string): HubUrlCheck;
  // scheme defaults to https; only http/https; host lower-cased; port 1–65535; path kept, trailing slashes dropped;
  // no user info, query or fragment. insecure === (scheme is http)

  // pairingUri.ts
  export interface PairingTarget { baseUrl: string; code: string; insecure: boolean }
  export function normalizePairCode(input: string): string | null;     // drops spaces and '-', needs exactly 8 digits
  export function pairingFromParams(params: { u?: string | string[]; c?: string | string[] }): PairingTarget | null;
  export function parsePairingUri(data: string): PairingTarget | null;  // ovp://pair?u=<url>&c=<code>

  // device.ts
  export function pickDeviceName(modelName: string | null | undefined, deviceName: string | null | undefined, platform: MobilePlatform): string;
  export function currentPlatform(): MobilePlatform;
  export function deviceInfo(): MobileDeviceInfo;   // { name: model name, platform, app_version: expoConfig.version }

  // actions.ts
  export interface ConnectDeps { api(baseUrl: string): ApiClient; addHub(input: NewHub): Promise<HubRecord>; device(): MobileDeviceInfo }
  export function whenHubsHydrated(): Promise<void>;
  export const defaultConnectDeps: ConnectDeps;     // publicApi, useHubs addHub after hydration, deviceInfo
  export function sessionToNewHub(baseUrl: string, session: MobileSession): NewHub;
  export function connectWithCode(baseUrl: string, code: string, deps?: ConnectDeps): Promise<HubRecord>;
  export interface PasswordCredentials { username: string; password: string; totp?: string }
  export function connectWithPassword(baseUrl: string, credentials: PasswordCredentials, deps?: ConnectDeps): Promise<HubRecord>;

  // errors.ts
  export type ConnectMode = 'pair' | 'login';
  export function connectErrorKey(err: unknown, mode: ConnectMode): string;   // a language-pack key
  export function needsTotp(err: unknown): boolean;                             // code === 'totp_required'
  ```

  `connectErrorKey` 的规则（按顺序）：

  | 条件 | 语言包键 |
  |---|---|
  | 不是 `ApiError` | `errors.unknown` |
  | `bad_response`（成功状态但不是 JSON，多半填成了别的网站） | `errors.notHub` |
  | `network`/`timeout`/`aborted` | 照 `apiErrorKey` |
  | 错误码 `invalid_pair_code` | `errors.pairCodeInvalid` |
  | 错误码 `too_many_devices`（配对与登录都可能） | `errors.tooManyDevices` |
  | 登录模式下错误码 `password_login_disabled` | `errors.passwordLoginDisabled` |
  | HTTP 404/405（服务端没有这个接口，即版本太旧；第 1 期服务端对未知 `/api/` 路径回 JSON 404 `not_found`） | `errors.hubTooOld` |
  | 其余（`invalid_credentials`、`totp_required`、`invalid_totp`、`locked`、`rate_limited`、`setup_required`、`password_change_required`、`bad_request`、5xx…） | 照 `apiErrorKey` |

- [ ] **Step 1: 确认服务端的错误码与配对码格式**

在仓库根目录：

```bash
grep -n "invalid_pair_code\|too_many_devices\|password_login_disabled" proto/openapi.yaml
grep -n -A 3 "MobilePairStart:" proto/openapi.yaml
```

Expected: 第一条至少 3 行（配对接口说明里有 `invalid_pair_code` 与 `too_many_devices`，登录接口说明里有 `password_login_disabled` 与 `too_many_devices`）；第二条输出里 `code` 的 pattern 为 `^[0-9]{8}$`。不符时停止并报告（需要同步改 Step 9 的 `CONNECT_CODES` 与 Step 7 的 `normalizePairCode`）。

- [ ] **Step 2: 写失败的测试（地址）**

创建 `mobile/src/connect/__tests__/url.test.ts`：

```ts
import { normalizeHubUrl } from '../url';

describe('normalizeHubUrl', () => {
  it('reports empty input', () => {
    expect(normalizeHubUrl('')).toEqual({ ok: false, reason: 'empty' });
    expect(normalizeHubUrl('   ')).toEqual({ ok: false, reason: 'empty' });
  });

  it('defaults to https and drops trailing slashes', () => {
    expect(normalizeHubUrl('mon.example.com')).toEqual({ ok: true, url: 'https://mon.example.com', insecure: false });
    expect(normalizeHubUrl(' https://mon.example.com/// ')).toEqual({
      ok: true,
      url: 'https://mon.example.com',
      insecure: false,
    });
    expect(normalizeHubUrl('localhost:4399')).toEqual({ ok: true, url: 'https://localhost:4399', insecure: false });
  });

  it('flags plain http as insecure', () => {
    expect(normalizeHubUrl('HTTP://192.168.1.10:4399/')).toEqual({
      ok: true,
      url: 'http://192.168.1.10:4399',
      insecure: true,
    });
    expect(normalizeHubUrl('http://[::1]:4399')).toEqual({ ok: true, url: 'http://[::1]:4399', insecure: true });
  });

  it('lower-cases the host but keeps the path', () => {
    expect(normalizeHubUrl('https://Example.COM/OVP/')).toEqual({ ok: true, url: 'https://example.com/OVP', insecure: false });
  });

  it.each([
    'ftp://example.com',
    'https://',
    'https://exa mple.com',
    'https://example.com:0',
    'https://example.com:99999',
    'https://example.com:',
    'https://example.com?x=1',
    'https://example.com/a?x=1',
    'https://example.com/#top',
    'https://user@example.com',
    'https://-bad.example.com',
    'https://[::1',
  ])('rejects %s', (input) => {
    expect(normalizeHubUrl(input)).toEqual({ ok: false, reason: 'invalid' });
  });
});
```

- [ ] **Step 3: 写失败的测试（配对链接与本机信息）**

创建 `mobile/src/connect/__tests__/pairingUri.test.ts`：

```ts
import { normalizePairCode, pairingFromParams, parsePairingUri } from '../pairingUri';

describe('normalizePairCode', () => {
  it('accepts 8 digits, ignoring spaces and dashes', () => {
    expect(normalizePairCode('12345678')).toBe('12345678');
    expect(normalizePairCode(' 1234-5678 ')).toBe('12345678');
    expect(normalizePairCode('1234 5678')).toBe('12345678');
  });

  it('rejects anything else', () => {
    expect(normalizePairCode('1234567')).toBeNull();
    expect(normalizePairCode('123456789')).toBeNull();
    expect(normalizePairCode('1234567x')).toBeNull();
    expect(normalizePairCode('ABCD5678')).toBeNull();
    expect(normalizePairCode('')).toBeNull();
  });
});

describe('parsePairingUri', () => {
  it('reads the address and the code', () => {
    expect(parsePairingUri('ovp://pair?u=https%3A%2F%2Fhub.example.com%2F&c=12345678')).toEqual({
      baseUrl: 'https://hub.example.com',
      code: '12345678',
      insecure: false,
    });
  });

  it('marks http addresses and accepts any parameter order and case of the scheme', () => {
    expect(parsePairingUri('OVP://pair?c=12345678&u=http%3A%2F%2F192.168.1.10%3A4399')).toEqual({
      baseUrl: 'http://192.168.1.10:4399',
      code: '12345678',
      insecure: true,
    });
  });

  it.each([
    'https://hub.example.com',
    'ovp://pair',
    'ovp://pair?u=https%3A%2F%2Fhub.example.com',
    'ovp://pair?c=12345678',
    'ovp://pair?u=https%3A%2F%2Fhub.example.com&c=1234',
    'ovp://pair?u=ftp%3A%2F%2Fhub.example.com&c=12345678',
    'ovp://pair?u=%E0%A4%A&c=12345678',
    'ovp://other?u=https%3A%2F%2Fhub.example.com&c=12345678',
  ])('rejects %s', (data) => {
    expect(parsePairingUri(data)).toBeNull();
  });
});

describe('pairingFromParams', () => {
  it('reads router params, taking the first of repeated values', () => {
    expect(pairingFromParams({ u: ['https://hub.example.com', 'https://evil.example.com'], c: '12345678' })).toEqual({
      baseUrl: 'https://hub.example.com',
      code: '12345678',
      insecure: false,
    });
    expect(pairingFromParams({ u: 'https://hub.example.com' })).toBeNull();
  });
});
```

创建 `mobile/src/connect/__tests__/device.test.ts`：

```ts
import { Platform } from 'react-native';

import { currentPlatform, deviceInfo, pickDeviceName } from '../device';

describe('pickDeviceName', () => {
  it('prefers the model name', () => {
    expect(pickDeviceName('iPhone 17', "Ann's iPhone", 'ios')).toBe('iPhone 17');
    expect(pickDeviceName(null, 'Pixel 9', 'android')).toBe('Pixel 9');
    expect(pickDeviceName('  ', undefined, 'android')).toBe('Android');
    expect(pickDeviceName(null, null, 'ios')).toBe('iPhone');
  });

  it('keeps names short', () => {
    expect(pickDeviceName('x'.repeat(100), null, 'ios')).toHaveLength(64);
  });
});

describe('deviceInfo', () => {
  it('describes this phone for the hub', () => {
    expect(deviceInfo()).toEqual({
      name: 'Test Phone',
      platform: Platform.OS === 'ios' ? 'ios' : 'android',
      app_version: '0.0.0-test',
    });
    expect(currentPlatform()).toBe(deviceInfo().platform);
  });
});
```

- [ ] **Step 4: 写失败的测试（动作）**

创建 `mobile/src/connect/__tests__/actions.test.ts`：

```ts
import AsyncStorage from '@react-native-async-storage/async-storage';

import { createApiClient, type FetchLike, type HttpRequestInit } from '@/api/client';
import { ApiError } from '@/api/errors';
import { __resetHubsForTests, getHubTokens, useHubs } from '@/stores/hubs';

import { connectWithCode, connectWithPassword, defaultConnectDeps, type ConnectDeps } from '../actions';

const TOKEN = 'ovp_mob_' + 'a'.repeat(43);
const WIDGET = 'ovp_wgt_' + 'b'.repeat(43);
const SESSION = {
  token: TOKEN,
  widget_token: WIDGET,
  device_id: 7,
  user: { id: 1, username: 'admin', role: 'admin' },
  hub: { id: '0123456789abcdef0123456789abcdef', name: 'Home', version: '1.4.0', push_available: false },
};

function fakeHub(status: number, body: unknown) {
  const calls: { url: string; init: HttpRequestInit }[] = [];
  const fetchImpl: FetchLike = async (url, init) => {
    calls.push({ url, init });
    return { status, headers: { get: () => null }, text: async () => JSON.stringify(body) };
  };
  const deps: ConnectDeps = {
    ...defaultConnectDeps,
    api: (baseUrl) => createApiClient({ baseUrl, fetchImpl }),
    device: () => ({ name: 'Test Phone', platform: 'android', app_version: '0.0.0-test' }),
  };
  return { calls, deps };
}

beforeEach(async () => {
  __resetHubsForTests();
  await AsyncStorage.clear();
  (jest.requireMock('expo-secure-store') as { __reset(): void }).__reset();
});

describe('connectWithCode', () => {
  it('pairs without a token and stores the hub as the active one', async () => {
    const { calls, deps } = fakeHub(200, SESSION);

    const hub = await connectWithCode('https://hub.example.com', '12345678', deps);

    expect(calls).toHaveLength(1);
    expect(calls[0].url).toBe('https://hub.example.com/api/v1/mobile/pair/complete');
    expect(calls[0].init.method).toBe('POST');
    expect(calls[0].init.headers.Authorization).toBeUndefined();
    expect(JSON.parse(calls[0].init.body ?? '')).toEqual({
      name: 'Test Phone',
      platform: 'android',
      app_version: '0.0.0-test',
      code: '12345678',
    });
    expect(hub).toMatchObject({
      baseUrl: 'https://hub.example.com',
      name: 'Home',
      instanceId: '0123456789abcdef0123456789abcdef',
      version: '1.4.0',
      user: { id: 1, username: 'admin', role: 'admin' },
      signedOut: false,
    });
    expect(useHubs.getState().activeHubId).toBe(hub.id);
    expect(await getHubTokens(hub.id)).toEqual({ token: TOKEN, widgetToken: WIDGET });
  });

  it('adds nothing when pairing fails', async () => {
    const { deps } = fakeHub(401, { error: { code: 'invalid_pair_code', message: 'the pairing code is wrong or has expired' } });
    await expect(connectWithCode('https://hub.example.com', '12345678', deps)).rejects.toBeInstanceOf(ApiError);
    expect(useHubs.getState().hubs).toEqual([]);
  });
});

describe('connectWithPassword', () => {
  it('sends the credentials and leaves out an empty code', async () => {
    const { calls, deps } = fakeHub(200, SESSION);

    await connectWithPassword('http://10.0.2.2:4399', { username: 'admin', password: 'pw', totp: '  ' }, deps);

    expect(calls[0].url).toBe('http://10.0.2.2:4399/api/v1/mobile/login');
    expect(JSON.parse(calls[0].init.body ?? '')).toEqual({
      name: 'Test Phone',
      platform: 'android',
      app_version: '0.0.0-test',
      username: 'admin',
      password: 'pw',
    });
  });

  it('sends a trimmed TOTP code', async () => {
    const { calls, deps } = fakeHub(200, SESSION);
    await connectWithPassword('https://hub.example.com', { username: 'admin', password: 'pw', totp: ' 123456 ' }, deps);
    expect(JSON.parse(calls[0].init.body ?? '')).toMatchObject({ totp: '123456' });
  });

  it('passes the server error through', async () => {
    const { deps } = fakeHub(401, { error: { code: 'totp_required', message: 'code needed' } });
    await expect(
      connectWithPassword('https://hub.example.com', { username: 'admin', password: 'pw' }, deps),
    ).rejects.toMatchObject({ kind: 'http', status: 401, code: 'totp_required' });
    expect(useHubs.getState().hubs).toEqual([]);
  });
});
```

- [ ] **Step 5: 写失败的测试（错误翻译）**

创建 `mobile/src/connect/__tests__/errors.test.ts`：

```ts
import { ApiError } from '@/api/errors';

import { connectErrorKey, needsTotp } from '../errors';

function http(status: number, code?: string): ApiError {
  return new ApiError({ kind: 'http', status, code });
}

describe('connectErrorKey', () => {
  it('handles transport problems', () => {
    expect(connectErrorKey(new Error('boom'), 'login')).toBe('errors.unknown');
    expect(connectErrorKey(new ApiError({ kind: 'network' }), 'login')).toBe('errors.network');
    expect(connectErrorKey(new ApiError({ kind: 'timeout' }), 'pair')).toBe('errors.timeout');
    expect(connectErrorKey(new ApiError({ kind: 'bad_response', status: 200 }), 'pair')).toBe('errors.notHub');
  });

  it('recognizes hubs without the mobile API', () => {
    expect(connectErrorKey(http(404, 'not_found'), 'login')).toBe('errors.hubTooOld');
    expect(connectErrorKey(http(404, 'not_found'), 'pair')).toBe('errors.hubTooOld');
    expect(connectErrorKey(http(405), 'pair')).toBe('errors.hubTooOld');
  });

  it('explains login failures', () => {
    expect(connectErrorKey(http(401, 'invalid_credentials'), 'login')).toBe('errors.invalidCredentials');
    expect(connectErrorKey(http(401, 'totp_required'), 'login')).toBe('errors.totpRequired');
    expect(connectErrorKey(http(401, 'invalid_totp'), 'login')).toBe('errors.invalidTotp');
    expect(connectErrorKey(http(429, 'locked'), 'login')).toBe('errors.locked');
    expect(connectErrorKey(http(403, 'password_change_required'), 'login')).toBe('errors.passwordChangeRequired');
    expect(connectErrorKey(http(500, 'internal'), 'login')).toBe('errors.server');
  });

  it('explains pairing failures', () => {
    expect(connectErrorKey(http(401, 'invalid_pair_code'), 'pair')).toBe('errors.pairCodeInvalid');
    expect(connectErrorKey(http(403, 'password_change_required'), 'pair')).toBe('errors.passwordChangeRequired');
    expect(connectErrorKey(http(409, 'setup_required'), 'pair')).toBe('errors.setupRequired');
    expect(connectErrorKey(http(429, 'rate_limited'), 'pair')).toBe('errors.rateLimited');
    expect(connectErrorKey(http(400, 'bad_request'), 'pair')).toBe('errors.unknown');
    expect(connectErrorKey(http(503), 'pair')).toBe('errors.server');
  });

  it('explains the 20-phone limit in both modes', () => {
    expect(connectErrorKey(http(409, 'too_many_devices'), 'pair')).toBe('errors.tooManyDevices');
    expect(connectErrorKey(http(409, 'too_many_devices'), 'login')).toBe('errors.tooManyDevices');
  });

  it('explains that password sign-in is disabled', () => {
    expect(connectErrorKey(http(403, 'password_login_disabled'), 'login')).toBe('errors.passwordLoginDisabled');
  });
});

describe('needsTotp', () => {
  it('is true only for totp_required', () => {
    expect(needsTotp(http(401, 'totp_required'))).toBe(true);
    expect(needsTotp(http(401, 'invalid_totp'))).toBe(false);
    expect(needsTotp(new Error('totp_required'))).toBe(false);
  });
});
```

- [ ] **Step 6: 运行测试，确认失败**

Run: `pnpm exec jest src/connect`

Expected: 五个文件都 FAIL，报 `Cannot find module '../url'`、`'../pairingUri'`、`'../device'`、`'../actions'`、`'../errors'`。

- [ ] **Step 7: 写 `url.ts` 与 `pairingUri.ts`**

创建 `mobile/src/connect/url.ts`：

```ts
export type HubUrlCheck = { ok: true; url: string; insecure: boolean } | { ok: false; reason: 'empty' | 'invalid' };

const SCHEME = /^([a-z][a-z0-9+.-]*):\/\//i;
const HOST = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$/;
const IPV6 = /^\[[0-9a-f:.]+\]$/;
const PATH = /^(\/[^\s?#]*)?$/;

const INVALID: HubUrlCheck = { ok: false, reason: 'invalid' };

function validPort(port: string): boolean {
  if (!/^\d{1,5}$/.test(port)) return false;
  const value = Number(port);
  return value >= 1 && value <= 65535;
}

function validAuthority(authority: string): boolean {
  if (authority.startsWith('[')) {
    const end = authority.indexOf(']');
    if (end === -1 || !IPV6.test(authority.slice(0, end + 1))) return false;
    const rest = authority.slice(end + 1);
    return rest === '' || (rest.startsWith(':') && validPort(rest.slice(1)));
  }
  const colon = authority.indexOf(':');
  const host = colon === -1 ? authority : authority.slice(0, colon);
  return HOST.test(host) && (colon === -1 || validPort(authority.slice(colon + 1)));
}

/**
 * Turns what the user typed (or what a QR code carried) into a hub base URL.
 * Without a scheme https is assumed; plain http is allowed but flagged so the
 * UI can warn and ask for confirmation.
 */
export function normalizeHubUrl(input: string): HubUrlCheck {
  const trimmed = input.trim();
  if (trimmed === '') return { ok: false, reason: 'empty' };

  const scheme = SCHEME.exec(trimmed);
  const protocol = scheme ? scheme[1].toLowerCase() : 'https';
  if (protocol !== 'http' && protocol !== 'https') return INVALID;

  const rest = scheme ? trimmed.slice(scheme[0].length) : trimmed;
  const slash = rest.indexOf('/');
  const authority = (slash === -1 ? rest : rest.slice(0, slash)).toLowerCase();
  const path = slash === -1 ? '' : rest.slice(slash);
  if (!validAuthority(authority) || !PATH.test(path)) return INVALID;

  return {
    ok: true,
    url: `${protocol}://${authority}${path}`.replace(/\/+$/, ''),
    insecure: protocol === 'http',
  };
}
```

创建 `mobile/src/connect/pairingUri.ts`：

```ts
import { normalizeHubUrl } from './url';

export interface PairingTarget {
  baseUrl: string;
  code: string;
  insecure: boolean;
}

/** The hub's one-time code: 8 digits (MobilePairStart.code). Spaces and dashes are ignored. */
export function normalizePairCode(input: string): string | null {
  const code = input.replace(/[\s-]/g, '');
  return /^[0-9]{8}$/.test(code) ? code : null;
}

function first(value: string | string[] | undefined): string | undefined {
  return Array.isArray(value) ? value[0] : value;
}

/** Reads `u` (hub address) and `c` (pairing code), as in ovp://pair?u=…&c=… (phase 4 spec 4.3). */
export function pairingFromParams(params: { u?: string | string[]; c?: string | string[] }): PairingTarget | null {
  const rawUrl = first(params.u);
  const rawCode = first(params.c);
  if (!rawUrl || !rawCode) return null;
  const url = normalizeHubUrl(rawUrl);
  const code = normalizePairCode(rawCode);
  if (!url.ok || code === null) return null;
  return { baseUrl: url.url, code, insecure: url.insecure };
}

/** Parses the text of a scanned QR code. */
export function parsePairingUri(data: string): PairingTarget | null {
  const match = /^ovp:\/\/pair\/?\?(.*)$/i.exec(data.trim());
  if (!match) return null;
  const params: Record<string, string> = {};
  for (const part of match[1].split('&')) {
    const eq = part.indexOf('=');
    if (eq <= 0) continue;
    const key = part.slice(0, eq);
    if (key in params) continue;
    try {
      params[key] = decodeURIComponent(part.slice(eq + 1).replace(/\+/g, ' '));
    } catch {
      return null;
    }
  }
  return pairingFromParams(params);
}
```

- [ ] **Step 8: 写 `device.ts` 与 `actions.ts`**

创建 `mobile/src/connect/device.ts`：

```ts
import Constants from 'expo-constants';
import * as Device from 'expo-device';
import { Platform } from 'react-native';

import type { MobileDeviceInfo, MobilePlatform } from '@/api/mobileAuth';

const MAX_NAME = 64;

/** The name shown in the web panel's device list, e.g. "iPhone 17". */
export function pickDeviceName(
  modelName: string | null | undefined,
  deviceName: string | null | undefined,
  platform: MobilePlatform,
): string {
  const name = (modelName ?? '').trim() || (deviceName ?? '').trim() || (platform === 'ios' ? 'iPhone' : 'Android');
  return name.slice(0, MAX_NAME);
}

export function currentPlatform(): MobilePlatform {
  return Platform.OS === 'ios' ? 'ios' : 'android';
}

export function deviceInfo(): MobileDeviceInfo {
  const platform = currentPlatform();
  return {
    name: pickDeviceName(Device.modelName, Device.deviceName, platform),
    platform,
    app_version: Constants.expoConfig?.version ?? '0.0.0',
  };
}
```

创建 `mobile/src/connect/actions.ts`：

```ts
import type { ApiClient } from '@/api/client';
import { mobileLogin, pairComplete, type MobileDeviceInfo, type MobileSession } from '@/api/mobileAuth';
import { publicApi } from '@/api/session';
import { useHubs, type HubRecord, type NewHub } from '@/stores/hubs';

import { deviceInfo } from './device';

export interface ConnectDeps {
  api(baseUrl: string): ApiClient;
  addHub(input: NewHub): Promise<HubRecord>;
  device(): MobileDeviceInfo;
}

/**
 * Resolves once the persisted hub list has been read. Adding a hub before
 * that would be overwritten when hydration finishes (a deep link can open
 * the pairing screen before the start screen has waited for it).
 */
export function whenHubsHydrated(): Promise<void> {
  if (useHubs.persist.hasHydrated()) return Promise.resolve();
  return new Promise((resolve) => {
    const off = useHubs.persist.onFinishHydration(() => {
      off();
      resolve();
    });
  });
}

export const defaultConnectDeps: ConnectDeps = {
  api: publicApi,
  addHub: async (input) => {
    await whenHubsHydrated();
    return useHubs.getState().addHub(input);
  },
  device: deviceInfo,
};

export function sessionToNewHub(baseUrl: string, session: MobileSession): NewHub {
  return {
    baseUrl,
    name: session.hub.name,
    instanceId: session.hub.instanceId,
    version: session.hub.version,
    user: session.user,
    tokens: { token: session.token, widgetToken: session.widgetToken },
  };
}

/** Pairs with a one-time code from the web panel and makes the hub active. */
export async function connectWithCode(
  baseUrl: string,
  code: string,
  deps: ConnectDeps = defaultConnectDeps,
): Promise<HubRecord> {
  const session = await pairComplete(deps.api(baseUrl), { ...deps.device(), code });
  return deps.addHub(sessionToNewHub(baseUrl, session));
}

export interface PasswordCredentials {
  username: string;
  password: string;
  totp?: string;
}

/** Signs in with user name and password (plus TOTP when the account has it) and makes the hub active. */
export async function connectWithPassword(
  baseUrl: string,
  credentials: PasswordCredentials,
  deps: ConnectDeps = defaultConnectDeps,
): Promise<HubRecord> {
  const totp = credentials.totp?.trim();
  const session = await mobileLogin(deps.api(baseUrl), {
    ...deps.device(),
    username: credentials.username,
    password: credentials.password,
    ...(totp ? { totp } : {}),
  });
  return deps.addHub(sessionToNewHub(baseUrl, session));
}
```

- [ ] **Step 9: 写 `errors.ts`**

创建 `mobile/src/connect/errors.ts`：

```ts
import { apiErrorKey } from '@/api/errorKey';
import { isApiError } from '@/api/errors';

export type ConnectMode = 'pair' | 'login';

// Codes only POST /api/v1/mobile/pair/complete and /mobile/login return
// (phase 4 plan 1). Everything else goes through apiErrorKey.
const CONNECT_CODES: Record<string, string> = {
  invalid_pair_code: 'errors.pairCodeInvalid',
  too_many_devices: 'errors.tooManyDevices',
};

/** The language-pack key explaining why adding a hub failed. */
export function connectErrorKey(err: unknown, mode: ConnectMode): string {
  if (!isApiError(err)) return 'errors.unknown';
  if (err.kind === 'bad_response') return 'errors.notHub';
  if (err.kind !== 'http') return apiErrorKey(err);
  if (Object.prototype.hasOwnProperty.call(CONNECT_CODES, err.code)) return CONNECT_CODES[err.code];
  // Password sign-in is limited to administrators on this hub: pair with a code instead.
  if (mode === 'login' && err.code === 'password_login_disabled') return 'errors.passwordLoginDisabled';
  // The hub has no such route: it predates the mobile API.
  if (err.status === 404 || err.status === 405) return 'errors.hubTooOld';
  return apiErrorKey(err);
}

/** The password was right but the account needs a TOTP code. */
export function needsTotp(err: unknown): boolean {
  return isApiError(err) && err.code === 'totp_required';
}
```

- [ ] **Step 10: 运行测试，确认通过**

Run: `pnpm exec jest src/connect src/i18n`

Expected: PASS。`src/connect` 五个文件全部通过；`src/i18n/__tests__/sources.test.ts` 也通过（`errors.ts` 里返回的 `'errors.notHub'`、`'errors.hubTooOld'`、`'errors.pairCodeInvalid'`、`'errors.tooManyDevices'`、`'errors.passwordLoginDisabled'`、`'errors.unknown'` 都在任务 8 的两个语言包里）。

- [ ] **Step 11: 类型检查、Lint、提交**

Run: `pnpm typecheck && pnpm lint`

Expected: 无错误。

```bash
git add mobile/src/connect
git commit -m "feat(mobile): add hub address, pairing link and sign-in logic"
```

---

### Task 14: 导航骨架、根布局、启动分发与添加服务端首页

**路由约定**（本计划与后续 App 计划共用）：

| 路径 | 文件 | 说明 |
|---|---|---|
| `/` | `app/index.tsx` | 启动分发：等存储读完，有可用的当前服务端 → `/overview`，否则 → `/connect` |
| `/connect` | `app/connect/index.tsx` | 添加服务端首页（任务 14） |
| `/connect/scan`、`/connect/manual`、`/connect/pair?u=&c=` | `app/connect/*.tsx` | 扫码、手动输入、配对确认（任务 15） |
| `/pair?u=&c=` | `app/pair.tsx` | `ovp://pair?…` 深链入口，转到 `/connect/pair` |
| `/overview`、`/alerts`、`/attention`、`/settings` | `app/(tabs)/<名>/index.tsx` | 四个标签（任务 16） |

根布局是一个不显示头部的 `Stack`；`connect` 与每个标签目录各有自己的 `Stack`，用系统原生头部（首页大标题）。

**Files:**
- Create: `mobile/src/navigation/routes.ts`、`mobile/src/navigation/stackColors.ts`、`mobile/src/screens/connect/ConnectHome.tsx`、`mobile/app/pair.tsx`、`mobile/app/connect/_layout.tsx`、`mobile/app/connect/index.tsx`
- Modify: `mobile/app/_layout.tsx`、`mobile/app/index.tsx`（任务 1 的占位版，整文件替换）
- Test: `mobile/src/navigation/__tests__/routes.test.ts`、`mobile/src/navigation/__tests__/stackColors.test.ts`、`mobile/src/screens/connect/__tests__/ConnectHome.test.tsx`

**Interfaces:**
- Consumes:
  - `@/stores/hubs`：`useHubs`（`hubs`、`activeHubId`、`setActiveHub(id)`；`setState` 测试用）、`useActiveHub()`、`__resetHubsForTests()`、类型 `HubRecord`、`HubsState`。
  - `@/stores/hydration`：`useStoresHydrated(): boolean`；`@/stores/prefs`：`usePrefs`（`language`）。
  - `@/i18n`：`initI18n(pref)`、`applyLanguage(pref)`；`@/api/query`：`queryClient`；`@/api/session`（导入即注册「服务端移除或退出时清缓存」）。
  - `@/theme/ThemeProvider`：`ThemeProvider`、`useTheme()`；`@/theme/tokens`：类型 `Palette`、`palettes`（测试用）。
  - `@/ui`：`Screen`、`AppText`、`Button`、`Banner`。
  - `@/test/render`：`renderWithProviders(ui, { language? })`。
  - `expo-router`：`Stack`（`screenOptions`、`Stack.Screen` 的 `name`/`options`）、`Redirect`（`href`）、`router`（`push`、`replace`、`dismissTo`；`dismissTo(href)` 退栈到 `href`，栈里没有时替换当前页，来源 https://docs.expo.dev/versions/latest/sdk/router/ ）、`useLocalSearchParams()`（不带泛型时返回 `Record<string, string | string[]>`）。`expo-status-bar`：`StatusBar`（`style`）。
- Produces:

  ```ts
  // src/navigation/routes.ts
  export const routes: {
    start: '/'; connect: '/connect'; connectScan: '/connect/scan'; connectManual: '/connect/manual';
    connectPair: '/connect/pair'; overview: '/overview'; alerts: '/alerts'; attention: '/attention'; settings: '/settings';
  };
  export type RoutePath = (typeof routes)[keyof typeof routes];
  export function startRoute(state: Pick<HubsState, 'hubs' | 'activeHubId'>): '/overview' | '/connect';
  export function fallbackHub(state: Pick<HubsState, 'hubs' | 'activeHubId'>): HubRecord | null;  // active if signed in, else first signed-in hub
  export function pairHref(target: { baseUrl: string; code: string }): { pathname: '/connect/pair'; params: { u: string; c: string } };

  // src/navigation/stackColors.ts
  export type StackScreenOptions;                                  // the object form of <Stack screenOptions>
  export function stackScreenOptions(colors: Palette): StackScreenOptions;
  export function useStackScreenOptions(): StackScreenOptions;     // for the current theme
  ```
  - `src/screens/connect/ConnectHome.tsx`（默认导出）：副标题、「扫描配对二维码」（→ `/connect/scan`）、「手动输入地址」（→ `/connect/manual`）、单点登录提示；当前服务端已被退出时显示「已退出登录」横幅；存在可用服务端时显示「取消」（切回 `fallbackHub` 并 `dismissTo('/overview')`）。
  - 根布局：`QueryClientProvider` → `ThemeProvider` → `StatusBar` + 不显示头部的 `Stack`（`animation: 'fade'`，背景色随主题）；模块加载时 `initI18n(当前偏好)`，偏好里的语言变化时 `applyLanguage`。

- [ ] **Step 1: 写失败的测试（路由规则与导航栏配色）**

创建 `mobile/src/navigation/__tests__/routes.test.ts`：

```ts
import type { HubRecord } from '@/stores/hubs';

import { fallbackHub, pairHref, routes, startRoute } from '../routes';

function hub(id: string, signedOut = false): HubRecord {
  return {
    id,
    baseUrl: `https://${id}.example.com`,
    name: id,
    instanceId: null,
    version: null,
    user: { id: 1, username: 'admin', role: 'admin' },
    addedAt: 1,
    signedOut,
  };
}

describe('startRoute', () => {
  it('opens the tabs only for a usable active hub', () => {
    expect(startRoute({ hubs: [], activeHubId: null })).toBe(routes.connect);
    expect(startRoute({ hubs: [hub('a')], activeHubId: 'a' })).toBe(routes.overview);
    expect(startRoute({ hubs: [hub('a', true), hub('b')], activeHubId: 'a' })).toBe(routes.connect);
    expect(startRoute({ hubs: [hub('a')], activeHubId: 'gone' })).toBe(routes.connect);
  });
});

describe('fallbackHub', () => {
  it('prefers the active hub, then any signed-in hub', () => {
    const a = hub('a');
    const b = hub('b');
    expect(fallbackHub({ hubs: [a, b], activeHubId: 'b' })).toBe(b);
    expect(fallbackHub({ hubs: [hub('a', true), b], activeHubId: 'a' })).toBe(b);
    expect(fallbackHub({ hubs: [hub('a', true)], activeHubId: 'a' })).toBeNull();
    expect(fallbackHub({ hubs: [], activeHubId: null })).toBeNull();
  });
});

describe('pairHref', () => {
  it('passes the target as u and c', () => {
    expect(pairHref({ baseUrl: 'https://hub.example.com', code: '12345678' })).toEqual({
      pathname: '/connect/pair',
      params: { u: 'https://hub.example.com', c: '12345678' },
    });
  });
});
```

创建 `mobile/src/navigation/__tests__/stackColors.test.ts`：

```ts
import { palettes } from '@/theme/tokens';

import { stackScreenOptions } from '../stackColors';

describe('stackScreenOptions', () => {
  it('colors native headers from the palette', () => {
    expect(stackScreenOptions(palettes.dark)).toEqual({
      headerTintColor: palettes.dark.tint,
      headerTitleStyle: { color: palettes.dark.text },
      headerStyle: { backgroundColor: palettes.dark.background },
      headerShadowVisible: false,
      contentStyle: { backgroundColor: palettes.dark.background },
    });
  });
});
```

- [ ] **Step 2: 写失败的测试（添加服务端首页）**

创建 `mobile/src/screens/connect/__tests__/ConnectHome.test.tsx`：

```tsx
import { fireEvent, screen } from '@testing-library/react-native';

import { __resetHubsForTests, useHubs, type HubRecord } from '@/stores/hubs';
import { renderWithProviders } from '@/test/render';

import ConnectHome from '../ConnectHome';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
}));

const { router } = jest.requireMock('expo-router') as {
  router: Record<'push' | 'replace' | 'dismissTo' | 'back', jest.Mock>;
};

function hub(id: string, name: string, signedOut = false): HubRecord {
  return {
    id,
    baseUrl: `https://${id}.example.com`,
    name,
    instanceId: null,
    version: null,
    user: { id: 1, username: 'admin', role: 'admin' },
    addedAt: 1,
    signedOut,
  };
}

beforeEach(() => {
  __resetHubsForTests();
});

describe('ConnectHome', () => {
  it('offers scanning and manual entry', async () => {
    await renderWithProviders(<ConnectHome />);
    expect(screen.getByText('Add your OmniViewPlus server to get started.')).toBeOnTheScreen();
    expect(screen.getByText(/single sign-on must pair by QR code/)).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();

    await fireEvent.press(screen.getByRole('button', { name: 'Scan the pairing QR code' }));
    expect(router.push).toHaveBeenLastCalledWith('/connect/scan');

    await fireEvent.press(screen.getByRole('button', { name: 'Enter the address manually' }));
    expect(router.push).toHaveBeenLastCalledWith('/connect/manual');
  });

  it('explains that the active hub signed this phone out', async () => {
    useHubs.setState({ hubs: [hub('h1', 'Home', true)], activeHubId: 'h1' });
    await renderWithProviders(<ConnectHome />);
    expect(screen.getByText('Signed out')).toBeOnTheScreen();
    expect(screen.getByText('This phone was signed out of Home. Add the server again to continue.')).toBeOnTheScreen();
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull();
  });

  it('can switch back to another signed-in hub', async () => {
    useHubs.setState({ hubs: [hub('h1', 'Home', true), hub('h2', 'Office')], activeHubId: 'h1' });
    await renderWithProviders(<ConnectHome />);
    await fireEvent.press(screen.getByRole('button', { name: 'Cancel' }));
    expect(useHubs.getState().activeHubId).toBe('h2');
    expect(router.dismissTo).toHaveBeenCalledWith('/overview');
  });

  it('keeps a usable active hub when cancelling', async () => {
    useHubs.setState({ hubs: [hub('h1', 'Home'), hub('h2', 'Office')], activeHubId: 'h2' });
    await renderWithProviders(<ConnectHome />);
    await fireEvent.press(screen.getByRole('button', { name: 'Cancel' }));
    expect(useHubs.getState().activeHubId).toBe('h2');
  });

  it('is translated', async () => {
    await renderWithProviders(<ConnectHome />, { language: 'zh-CN' });
    expect(screen.getByRole('button', { name: '扫描配对二维码' })).toBeOnTheScreen();
  });
});
```

- [ ] **Step 3: 运行测试，确认失败**

Run: `pnpm exec jest src/navigation src/screens`

Expected: 三个文件都 FAIL，`Cannot find module '../routes'`、`'../stackColors'`、`'../ConnectHome'`。

- [ ] **Step 4: 写 `routes.ts` 与 `stackColors.ts`**

创建 `mobile/src/navigation/routes.ts`：

```ts
import type { HubRecord, HubsState } from '@/stores/hubs';

/** Route paths shared by all app plans. */
export const routes = {
  start: '/',
  connect: '/connect',
  connectScan: '/connect/scan',
  connectManual: '/connect/manual',
  connectPair: '/connect/pair',
  overview: '/overview',
  alerts: '/alerts',
  attention: '/attention',
  settings: '/settings',
} as const;

export type RoutePath = (typeof routes)[keyof typeof routes];

type HubList = Pick<HubsState, 'hubs' | 'activeHubId'>;

function activeOf(state: HubList): HubRecord | undefined {
  return state.hubs.find((h) => h.id === state.activeHubId);
}

/** Where the start screen goes once the stores are loaded. */
export function startRoute(state: HubList): typeof routes.overview | typeof routes.connect {
  const active = activeOf(state);
  return active && !active.signedOut ? routes.overview : routes.connect;
}

/** The hub to return to when the user leaves the add-hub flow. */
export function fallbackHub(state: HubList): HubRecord | null {
  const active = activeOf(state);
  if (active && !active.signedOut) return active;
  return state.hubs.find((h) => !h.signedOut) ?? null;
}

export function pairHref(target: { baseUrl: string; code: string }): {
  pathname: typeof routes.connectPair;
  params: { u: string; c: string };
} {
  return { pathname: routes.connectPair, params: { u: target.baseUrl, c: target.code } };
}
```

创建 `mobile/src/navigation/stackColors.ts`：

```ts
import type { Stack } from 'expo-router';
import { useMemo, type ComponentProps } from 'react';

import { useTheme } from '@/theme/ThemeProvider';
import type { Palette } from '@/theme/tokens';

type ScreenOptionsProp = NonNullable<ComponentProps<typeof Stack>['screenOptions']>;

/** The object form of <Stack screenOptions> (not the callback form). */
export type StackScreenOptions = Exclude<ScreenOptionsProp, (...args: never[]) => unknown>;

/** Native headers in the theme's colors. Large titles are switched on per screen. */
export function stackScreenOptions(colors: Palette): StackScreenOptions {
  return {
    headerTintColor: colors.tint,
    headerTitleStyle: { color: colors.text },
    headerStyle: { backgroundColor: colors.background },
    headerShadowVisible: false,
    contentStyle: { backgroundColor: colors.background },
  };
}

export function useStackScreenOptions(): StackScreenOptions {
  const { colors } = useTheme();
  return useMemo(() => stackScreenOptions(colors), [colors]);
}
```

- [ ] **Step 5: 写添加服务端首页**

创建 `mobile/src/screens/connect/ConnectHome.tsx`：

```tsx
import { router } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { fallbackHub, routes } from '@/navigation/routes';
import { useActiveHub, useHubs } from '@/stores/hubs';
import { AppText, Banner, Button, Screen } from '@/ui';

export default function ConnectHome() {
  const { t } = useTranslation();
  const active = useActiveHub();
  const fallback = useHubs(fallbackHub);

  return (
    <Screen>
      {active?.signedOut ? (
        <Banner
          tone="warning"
          title={t('connect.reauthTitle')}
          message={t('connect.reauthMessage', { name: active.name })}
        />
      ) : null}
      <AppText variant="body" tone="secondary">
        {t('connect.subtitle')}
      </AppText>
      <Button label={t('connect.scan')} onPress={() => router.push(routes.connectScan)} />
      <Button variant="secondary" label={t('connect.manual')} onPress={() => router.push(routes.connectManual)} />
      <AppText variant="footnote" tone="secondary">
        {t('connect.oidcHint')}
      </AppText>
      {fallback ? (
        <Button
          variant="plain"
          label={t('common.cancel')}
          onPress={() => {
            useHubs.getState().setActiveHub(fallback.id);
            router.dismissTo(routes.overview);
          }}
        />
      ) : null}
    </Screen>
  );
}
```

- [ ] **Step 6: 运行测试，确认通过**

Run: `pnpm exec jest src/navigation src/screens`

Expected: PASS，三个文件全部通过。

- [ ] **Step 7: 写根布局与启动分发（替换任务 1 的占位版）**

把 `mobile/app/_layout.tsx` 整个替换为：

```tsx
// Imported for its side effect: forget clients and cached data of removed or signed-out hubs.
import '@/api/session';

import { QueryClientProvider } from '@tanstack/react-query';
import { Stack } from 'expo-router';
import { StatusBar } from 'expo-status-bar';
import { useEffect } from 'react';

import { queryClient } from '@/api/query';
import { applyLanguage, initI18n } from '@/i18n';
import { usePrefs } from '@/stores/prefs';
import { ThemeProvider, useTheme } from '@/theme/ThemeProvider';

// Synchronous, so the first frame is already translated. The stored choice is
// applied by the effect below once the preferences have been read.
initI18n(usePrefs.getState().language);

function RootStack() {
  const { colors, scheme } = useTheme();
  return (
    <>
      <StatusBar style={scheme === 'dark' ? 'light' : 'dark'} />
      <Stack
        screenOptions={{
          headerShown: false,
          animation: 'fade',
          contentStyle: { backgroundColor: colors.background },
        }}
      />
    </>
  );
}

export default function RootLayout() {
  const language = usePrefs((state) => state.language);

  useEffect(() => {
    void applyLanguage(language);
  }, [language]);

  return (
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <RootStack />
      </ThemeProvider>
    </QueryClientProvider>
  );
}
```

把 `mobile/app/index.tsx` 整个替换为：

```tsx
import { Redirect } from 'expo-router';
import { View } from 'react-native';

import { startRoute } from '@/navigation/routes';
import { useHubs } from '@/stores/hubs';
import { useStoresHydrated } from '@/stores/hydration';
import { useTheme } from '@/theme/ThemeProvider';

/** Start screen: waits for the stored hubs, then opens the tabs or the add-hub flow. */
export default function Index() {
  const hydrated = useStoresHydrated();
  const target = useHubs(startRoute);
  const { colors } = useTheme();

  if (!hydrated) return <View style={{ flex: 1, backgroundColor: colors.background }} />;
  return <Redirect href={target} />;
}
```

- [ ] **Step 8: 写深链入口与 `connect` 栈**

创建 `mobile/app/pair.tsx`：

```tsx
import { Redirect, useLocalSearchParams } from 'expo-router';

import { routes } from '@/navigation/routes';

/** Entry for ovp://pair?u=…&c=… links. The pairing screen validates the values. */
export default function PairLink() {
  const { u, c } = useLocalSearchParams();
  const params: Record<string, string> = {};
  const url = Array.isArray(u) ? u[0] : u;
  const code = Array.isArray(c) ? c[0] : c;
  if (url) params.u = url;
  if (code) params.c = code;
  return <Redirect href={{ pathname: routes.connectPair, params }} />;
}
```

创建 `mobile/app/connect/_layout.tsx`（任务 15 会整文件替换，加上另外三个页面的标题）：

```tsx
import { Stack } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { useStackScreenOptions } from '@/navigation/stackColors';

export default function ConnectLayout() {
  const { t } = useTranslation();
  const screenOptions = useStackScreenOptions();
  return (
    <Stack screenOptions={screenOptions}>
      <Stack.Screen name="index" options={{ title: t('common.appName'), headerLargeTitleEnabled: true }} />
    </Stack>
  );
}
```

创建 `mobile/app/connect/index.tsx`：

```tsx
export { default } from '@/screens/connect/ConnectHome';
```

- [ ] **Step 9: 全部检查**

Run: `pnpm typecheck && pnpm lint && pnpm test`

Expected: 无错误，全部测试通过（含 `src/i18n/__tests__/sources.test.ts`：`app/` 下的新文件里没有中文，用到的键都存在）。

- [ ] **Step 10: 在安卓模拟器上冒烟**

先启动一个 API 31+ 的安卓模拟器，然后在 `mobile/` 下运行：

```bash
npx expo run:android
```

Expected: 首次会先 prebuild 再用 Gradle 构建（几分钟），装好后自动打开 App 并连上 Metro。屏幕上是大标题「OmniViewPlus」、说明文字、「Scan the pairing QR code」与「Enter the address manually」两个按钮（模拟器语言为中文时显示中文）。点按钮会显示 Expo Router 的「Unmatched Route」页面，这是预期的：那两个页面在任务 15 才创建。

有 Mac 时（**需要 Mac**，不需要 Apple 开发者账号）：`npx expo run:ios`，在 iOS 模拟器上看到同样的页面。没有 Mac 跳过。

- [ ] **Step 11: Commit**

```bash
git add mobile/app mobile/src/navigation mobile/src/screens
git commit -m "feat(mobile): add the root layout, start routing and the add-hub home screen"
```

---

### Task 15: 扫码、手动输入与配对确认

三个页面加一个「明文传输」确认组件。共同规则：`http://` 地址先显示警告，用户勾选「我已了解风险」后提交按钮才可用；成功后 `router.dismissTo('/overview')`；失败用 `connectErrorKey` 翻成一句话显示在红色横幅里。扫码与深链都只把用户带到配对确认页，**不会自动提交**——用户要先看到服务端地址再点「配对」。

**Files:**
- Create: `mobile/src/connect/InsecureConfirm.tsx`、`mobile/src/screens/connect/ScanScreen.tsx`、`mobile/src/screens/connect/ManualScreen.tsx`、`mobile/src/screens/connect/PairScreen.tsx`、`mobile/app/connect/scan.tsx`、`mobile/app/connect/manual.tsx`、`mobile/app/connect/pair.tsx`
- Modify: `mobile/app/connect/_layout.tsx`（整文件替换）
- Test: `mobile/src/connect/__tests__/InsecureConfirm.test.tsx`、`mobile/src/screens/connect/__tests__/ScanScreen.test.tsx`、`mobile/src/screens/connect/__tests__/ManualScreen.test.tsx`、`mobile/src/screens/connect/__tests__/PairScreen.test.tsx`

**Interfaces:**
- Consumes:
  - `@/connect/url`：`normalizeHubUrl(input) → { ok: true; url; insecure } | { ok: false; reason: 'empty' | 'invalid' }`。
  - `@/connect/pairingUri`：`normalizePairCode(input): string | null`、`pairingFromParams({ u?, c? }): PairingTarget | null`、`parsePairingUri(data): PairingTarget | null`（`PairingTarget = { baseUrl; code; insecure }`）。
  - `@/connect/actions`：`connectWithCode(baseUrl, code): Promise<HubRecord>`、`connectWithPassword(baseUrl, { username, password, totp? }): Promise<HubRecord>`（页面测试里整体替换为 `jest.fn`）。
  - `@/connect/errors`：`connectErrorKey(err, 'pair' | 'login'): string`、`needsTotp(err): boolean`。
  - `@/navigation/routes`：`routes`、`pairHref(target)`；`@/navigation/stackColors`：`useStackScreenOptions()`。
  - `@/ui`：`Screen`、`Card`、`ListRow`、`TextField`、`Button`、`Banner`、`EmptyState`、`SegmentedControl`、`SkeletonList`、`AppText`、`Glass`；`@/theme/ThemeProvider`：`useTheme()`。
  - `expo-camera`：`CameraView`（`facing="back"`、`barcodeScannerSettings={{ barcodeTypes: ['qr'] }}`、`onBarcodeScanned({ data })`）、`useCameraPermissions()` → `[permission | null, requestPermission, getPermission]`（`permission.granted`、`permission.canAskAgain`）；`react-native` 的 `Linking.openSettings()`。
  - `expo-router`：`router`（`replace`、`dismissTo`）、`useLocalSearchParams()`、`Stack`。
  - 语言包 `connect.*`、`common.errorTitle`、`errors.*`。
- Produces:
  - `src/connect/InsecureConfirm.tsx`：`export interface InsecureConfirmProps { value: boolean; onChange: (value: boolean) => void; testID?: string }`、`export function InsecureConfirm(props)`——警告横幅加一个 `accessibilityRole="checkbox"` 的勾选行（名称 `connect.insecureConfirm`）。
  - 三个页面组件（默认导出）：`ScanScreen`（`/connect/scan`）、`ManualScreen`（`/connect/manual`）、`PairScreen`（`/connect/pair?u=&c=`）。

- [ ] **Step 1: 写失败的测试（确认组件）**

创建 `mobile/src/connect/__tests__/InsecureConfirm.test.tsx`：

```tsx
import { fireEvent, screen } from '@testing-library/react-native';

import { renderWithProviders } from '@/test/render';

import { InsecureConfirm } from '../InsecureConfirm';

describe('InsecureConfirm', () => {
  it('warns and toggles the confirmation', async () => {
    const onChange = jest.fn();
    await renderWithProviders(<InsecureConfirm value={false} onChange={onChange} />);
    expect(screen.getByText('Unencrypted connection')).toBeOnTheScreen();
    const box = screen.getByRole('checkbox', { name: 'I understand, continue without encryption' });
    expect(box).not.toBeChecked();
    await fireEvent.press(box);
    expect(onChange).toHaveBeenCalledWith(true);
  });

  it('shows the checked state', async () => {
    await renderWithProviders(<InsecureConfirm value onChange={jest.fn()} />);
    expect(screen.getByRole('checkbox')).toBeChecked();
  });
});
```

- [ ] **Step 2: 写失败的测试（手动输入）**

创建 `mobile/src/screens/connect/__tests__/ManualScreen.test.tsx`：

```tsx
import { fireEvent, screen, waitFor } from '@testing-library/react-native';

import { ApiError } from '@/api/errors';
import { renderWithProviders } from '@/test/render';

import ManualScreen from '../ManualScreen';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
}));
jest.mock('@/connect/actions', () => ({
  connectWithCode: jest.fn(),
  connectWithPassword: jest.fn(),
}));

const { router } = jest.requireMock('expo-router') as { router: Record<'dismissTo', jest.Mock> };
const actions = jest.requireMock('@/connect/actions') as {
  connectWithCode: jest.Mock;
  connectWithPassword: jest.Mock;
};

const HUB = { id: 'h1' };

async function typeInto(label: string, text: string) {
  await fireEvent.changeText(screen.getByLabelText(label), text);
}

describe('ManualScreen', () => {
  it('requires an address', async () => {
    await renderWithProviders(<ManualScreen />);
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(screen.getByText('Enter the server address.')).toBeOnTheScreen();
    expect(actions.connectWithCode).not.toHaveBeenCalled();
  });

  it('checks the pairing code', async () => {
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await typeInto('Pairing code', '1234');
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(screen.getByText('The pairing code has 8 digits.')).toBeOnTheScreen();
    expect(actions.connectWithCode).not.toHaveBeenCalled();
  });

  it('pairs with a code and opens the tabs', async () => {
    actions.connectWithCode.mockResolvedValueOnce(HUB);
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com/');
    await typeInto('Pairing code', '1234-5678');
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    await waitFor(() => expect(router.dismissTo).toHaveBeenCalledWith('/overview'));
    expect(actions.connectWithCode).toHaveBeenCalledWith('https://hub.example.com', '12345678');
  });

  it('asks for confirmation before using http', async () => {
    actions.connectWithCode.mockResolvedValueOnce(HUB);
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'http://192.168.1.10:4399');
    await typeInto('Pairing code', '12345678');
    expect(screen.getByText('Unencrypted connection')).toBeOnTheScreen();
    expect(screen.getByRole('button', { name: 'Pair' })).toBeDisabled();

    await fireEvent.press(screen.getByRole('checkbox', { name: 'I understand, continue without encryption' }));
    expect(screen.getByRole('button', { name: 'Pair' })).toBeEnabled();

    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    await waitFor(() => expect(actions.connectWithCode).toHaveBeenCalledWith('http://192.168.1.10:4399', '12345678'));
  });

  it('requires user name and password', async () => {
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await fireEvent.press(screen.getByRole('radio', { name: 'Use a password' }));
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));
    expect(screen.getAllByText('This field is required.')).toHaveLength(2);
    expect(actions.connectWithPassword).not.toHaveBeenCalled();
  });

  it('signs in and asks for the TOTP code when the account needs it', async () => {
    actions.connectWithPassword
      .mockRejectedValueOnce(new ApiError({ kind: 'http', status: 401, code: 'totp_required' }))
      .mockResolvedValueOnce(HUB);
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await fireEvent.press(screen.getByRole('radio', { name: 'Use a password' }));
    await typeInto('User name', 'admin');
    await typeInto('Password', 'pw');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));

    expect(await screen.findByText('Enter your two-step verification code.')).toBeOnTheScreen();
    await typeInto('Two-step verification code', '123456');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));

    await waitFor(() => expect(router.dismissTo).toHaveBeenCalledWith('/overview'));
    expect(actions.connectWithPassword).toHaveBeenLastCalledWith('https://hub.example.com', {
      username: 'admin',
      password: 'pw',
      totp: '123456',
    });
  });

  it('shows why signing in failed', async () => {
    actions.connectWithPassword.mockRejectedValueOnce(
      new ApiError({ kind: 'http', status: 401, code: 'invalid_credentials' }),
    );
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await fireEvent.press(screen.getByRole('radio', { name: 'Use a password' }));
    await typeInto('User name', 'admin');
    await typeInto('Password', 'wrong');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByText('Wrong user name or password.')).toBeOnTheScreen();
    expect(router.dismissTo).not.toHaveBeenCalled();
  });

  it('explains hub-side limits on adding phones', async () => {
    actions.connectWithPassword.mockRejectedValueOnce(
      new ApiError({ kind: 'http', status: 403, code: 'password_login_disabled' }),
    );
    actions.connectWithCode.mockRejectedValueOnce(new ApiError({ kind: 'http', status: 409, code: 'too_many_devices' }));
    await renderWithProviders(<ManualScreen />);
    await typeInto('Server address', 'hub.example.com');
    await typeInto('Pairing code', '12345678');
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(await screen.findByText(/maximum of 20 phones/)).toBeOnTheScreen();

    await fireEvent.press(screen.getByRole('radio', { name: 'Use a password' }));
    await typeInto('User name', 'viewer');
    await typeInto('Password', 'pw');
    await fireEvent.press(screen.getByRole('button', { name: 'Sign in' }));
    expect(await screen.findByText(/Password sign-in is disabled on this server/)).toBeOnTheScreen();
  });
});
```

- [ ] **Step 3: 写失败的测试（配对确认与扫码）**

创建 `mobile/src/screens/connect/__tests__/PairScreen.test.tsx`：

```tsx
import { fireEvent, screen, waitFor } from '@testing-library/react-native';

import { ApiError } from '@/api/errors';
import { renderWithProviders } from '@/test/render';

import PairScreen from '../PairScreen';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
  useLocalSearchParams: jest.fn(() => ({})),
}));
jest.mock('@/connect/actions', () => ({
  connectWithCode: jest.fn(),
  connectWithPassword: jest.fn(),
}));

const expoRouter = jest.requireMock('expo-router') as {
  router: Record<'replace' | 'dismissTo', jest.Mock>;
  useLocalSearchParams: jest.Mock;
};
const actions = jest.requireMock('@/connect/actions') as { connectWithCode: jest.Mock };

describe('PairScreen', () => {
  it('shows the hub and pairs after the user confirms', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue({ u: 'https://hub.example.com', c: '12345678' });
    actions.connectWithCode.mockResolvedValueOnce({ id: 'h1' });
    await renderWithProviders(<PairScreen />);
    expect(screen.getByText('https://hub.example.com')).toBeOnTheScreen();
    expect(screen.getByText('12345678')).toBeOnTheScreen();
    expect(actions.connectWithCode).not.toHaveBeenCalled();

    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    await waitFor(() => expect(expoRouter.router.dismissTo).toHaveBeenCalledWith('/overview'));
    expect(actions.connectWithCode).toHaveBeenCalledWith('https://hub.example.com', '12345678');
  });

  it('needs confirmation for http', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue({ u: 'http://10.0.2.2:4399', c: '12345678' });
    await renderWithProviders(<PairScreen />);
    expect(screen.getByRole('button', { name: 'Pair' })).toBeDisabled();
    await fireEvent.press(screen.getByRole('checkbox'));
    expect(screen.getByRole('button', { name: 'Pair' })).toBeEnabled();
  });

  it('explains a failed pairing', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue({ u: 'https://hub.example.com', c: '12345678' });
    actions.connectWithCode.mockRejectedValueOnce(new ApiError({ kind: 'http', status: 401, code: 'invalid_pair_code' }));
    await renderWithProviders(<PairScreen />);
    await fireEvent.press(screen.getByRole('button', { name: 'Pair' }));
    expect(
      await screen.findByText('The pairing code is wrong or has expired. Create a new one in the web panel.'),
    ).toBeOnTheScreen();
  });

  it('rejects an incomplete link', async () => {
    expoRouter.useLocalSearchParams.mockReturnValue({ u: 'https://hub.example.com' });
    await renderWithProviders(<PairScreen />);
    expect(screen.getByText('Invalid pairing link')).toBeOnTheScreen();
    await fireEvent.press(screen.getByRole('button', { name: 'Enter the address manually' }));
    expect(expoRouter.router.replace).toHaveBeenCalledWith('/connect/manual');
  });
});
```

创建 `mobile/src/screens/connect/__tests__/ScanScreen.test.tsx`：

```tsx
import { fireEvent, screen } from '@testing-library/react-native';
import { useCameraPermissions } from 'expo-camera';
import { Linking } from 'react-native';

import { renderWithProviders } from '@/test/render';

import ScanScreen from '../ScanScreen';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
}));

const { router } = jest.requireMock('expo-router') as { router: Record<'replace', jest.Mock> };
const permissions = useCameraPermissions as jest.Mock;

const QR = 'ovp://pair?u=https%3A%2F%2Fhub.example.com&c=12345678';

function permission(granted: boolean, canAskAgain: boolean, request = jest.fn()) {
  permissions.mockImplementation(() => [
    { granted, canAskAgain, status: granted ? 'granted' : 'denied' },
    request,
    jest.fn(),
  ]);
  return request;
}

describe('ScanScreen', () => {
  it('opens the pairing screen for a pairing QR code, once', async () => {
    permission(true, true);
    await renderWithProviders(<ScanScreen />);
    const camera = screen.getByTestId('camera-view');
    expect(camera).toHaveProp('barcodeScannerSettings', { barcodeTypes: ['qr'] });

    await fireEvent(camera, 'barcodeScanned', { data: 'https://example.com', type: 'qr' });
    expect(await screen.findByText('This is not an OmniViewPlus pairing code.')).toBeOnTheScreen();
    expect(router.replace).not.toHaveBeenCalled();

    await fireEvent(screen.getByTestId('camera-view'), 'barcodeScanned', { data: QR, type: 'qr' });
    await fireEvent(screen.getByTestId('camera-view'), 'barcodeScanned', { data: QR, type: 'qr' });
    expect(router.replace).toHaveBeenCalledTimes(1);
    expect(router.replace).toHaveBeenCalledWith({
      pathname: '/connect/pair',
      params: { u: 'https://hub.example.com', c: '12345678' },
    });
  });

  it('asks for the camera when it may', async () => {
    const request = permission(false, true);
    await renderWithProviders(<ScanScreen />);
    expect(screen.getByText('Camera access is needed')).toBeOnTheScreen();
    expect(screen.queryByTestId('camera-view')).toBeNull();
    await fireEvent.press(screen.getByRole('button', { name: 'Allow camera access' }));
    expect(request).toHaveBeenCalledTimes(1);
    await fireEvent.press(screen.getByRole('button', { name: 'Enter the address manually' }));
    expect(router.replace).toHaveBeenCalledWith('/connect/manual');
  });

  it('sends the user to system settings when asking is no longer possible', async () => {
    permission(false, false);
    const openSettings = jest.spyOn(Linking, 'openSettings').mockResolvedValue(undefined);
    await renderWithProviders(<ScanScreen />);
    await fireEvent.press(screen.getByRole('button', { name: 'Open system settings' }));
    expect(openSettings).toHaveBeenCalledTimes(1);
    openSettings.mockRestore();
  });

  it('shows a loading state while the permission is unknown', async () => {
    permissions.mockImplementation(() => [null, jest.fn(), jest.fn()]);
    await renderWithProviders(<ScanScreen />);
    expect(screen.getByLabelText('Loading…')).toBeBusy();
  });
});
```

`jest.setup.ts` 里 `useCameraPermissions` 的默认实现是「已授权」；本文件每个用例都用 `mockImplementation` 显式设置，不依赖用例顺序。

- [ ] **Step 4: 运行测试，确认失败**

Run: `pnpm exec jest src/connect/__tests__/InsecureConfirm.test.tsx src/screens/connect`

Expected: 四个新文件 FAIL（`Cannot find module '../InsecureConfirm'`、`'../ManualScreen'`、`'../PairScreen'`、`'../ScanScreen'`）；`ConnectHome.test.tsx` 仍 PASS。

- [ ] **Step 5: 写 `InsecureConfirm.tsx`**

创建 `mobile/src/connect/InsecureConfirm.tsx`：

```tsx
import { useTranslation } from 'react-i18next';
import { Pressable, View } from 'react-native';

import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Banner } from '@/ui';

export interface InsecureConfirmProps {
  value: boolean;
  onChange: (value: boolean) => void;
  testID?: string;
}

/** Warning for plain-http hubs plus the "I understand" checkbox that unlocks submitting. */
export function InsecureConfirm({ value, onChange, testID }: InsecureConfirmProps) {
  const { t } = useTranslation();
  const { colors, radius, spacing } = useTheme();
  return (
    <View testID={testID} style={{ gap: spacing.sm }}>
      <Banner tone="warning" title={t('connect.insecureTitle')} message={t('connect.insecureMessage')} />
      <Pressable
        accessibilityRole="checkbox"
        accessibilityState={{ checked: value }}
        accessibilityLabel={t('connect.insecureConfirm')}
        onPress={() => onChange(!value)}
        style={{ flexDirection: 'row', alignItems: 'center', gap: spacing.md, minHeight: 44 }}
      >
        <View
          style={{
            width: 24,
            height: 24,
            borderRadius: radius.sm / 2,
            borderWidth: 2,
            borderColor: value ? colors.tint : colors.border,
            backgroundColor: value ? colors.tint : 'transparent',
            alignItems: 'center',
            justifyContent: 'center',
          }}
        >
          {value ? (
            <AppText variant="footnote" tone="onTint" weight="700">
              {'\u2713'}
            </AppText>
          ) : null}
        </View>
        <AppText variant="body" style={{ flex: 1 }}>
          {t('connect.insecureConfirm')}
        </AppText>
      </Pressable>
    </View>
  );
}
```

- [ ] **Step 6: 写手动输入页**

创建 `mobile/src/screens/connect/ManualScreen.tsx`：

```tsx
import { router } from 'expo-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { connectWithCode, connectWithPassword } from '@/connect/actions';
import { connectErrorKey, needsTotp } from '@/connect/errors';
import { InsecureConfirm } from '@/connect/InsecureConfirm';
import { normalizePairCode } from '@/connect/pairingUri';
import { normalizeHubUrl } from '@/connect/url';
import { routes } from '@/navigation/routes';
import { Banner, Button, Screen, SegmentedControl, TextField } from '@/ui';

type Mode = 'code' | 'password';
type Field = 'address' | 'code' | 'username' | 'password' | 'totp';

const URL_ERRORS = { empty: 'connect.urlRequired', invalid: 'connect.urlInvalid' } as const;

export default function ManualScreen() {
  const { t } = useTranslation();
  const [address, setAddress] = useState('');
  const [mode, setMode] = useState<Mode>('code');
  const [code, setCode] = useState('');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [totp, setTotp] = useState('');
  const [showTotp, setShowTotp] = useState(false);
  const [acknowledged, setAcknowledged] = useState(false);
  const [fieldErrors, setFieldErrors] = useState<Partial<Record<Field, string>>>({});
  const [errorKey, setErrorKey] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const checked = normalizeHubUrl(address);
  const insecure = checked.ok && checked.insecure;

  async function submit() {
    const errors: Partial<Record<Field, string>> = {};
    if (!checked.ok) errors.address = t(URL_ERRORS[checked.reason]);
    const pairCode = mode === 'code' ? normalizePairCode(code) : null;
    if (mode === 'code' && pairCode === null) errors.code = t('connect.codeInvalid');
    if (mode === 'password') {
      if (username.trim() === '') errors.username = t('connect.required');
      if (password === '') errors.password = t('connect.required');
      if (showTotp && totp.trim() === '') errors.totp = t('connect.required');
    }
    setFieldErrors(errors);
    setErrorKey(null);
    if (!checked.ok || Object.keys(errors).length > 0) return;

    setBusy(true);
    try {
      if (pairCode !== null) {
        await connectWithCode(checked.url, pairCode);
      } else {
        await connectWithPassword(checked.url, {
          username: username.trim(),
          password,
          ...(showTotp ? { totp: totp.trim() } : {}),
        });
      }
      router.dismissTo(routes.overview);
    } catch (err) {
      if (mode === 'password' && needsTotp(err)) setShowTotp(true);
      setErrorKey(connectErrorKey(err, mode === 'code' ? 'pair' : 'login'));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Screen>
      <TextField
        label={t('connect.urlLabel')}
        helper={t('connect.urlHelper')}
        error={fieldErrors.address}
        value={address}
        onChangeText={(text) => {
          setAddress(text);
          setAcknowledged(false);
        }}
        autoCapitalize="none"
        autoCorrect={false}
        keyboardType="url"
        textContentType="URL"
      />
      {insecure ? <InsecureConfirm value={acknowledged} onChange={setAcknowledged} /> : null}
      <SegmentedControl
        accessibilityLabel={t('connect.modeLabel')}
        value={mode}
        onChange={(next) => {
          setMode(next);
          setFieldErrors({});
          setErrorKey(null);
        }}
        options={[
          { value: 'code', label: t('connect.modeCode') },
          { value: 'password', label: t('connect.modePassword') },
        ]}
      />
      {mode === 'code' ? (
        <TextField
          label={t('connect.codeLabel')}
          helper={t('connect.codeHelper')}
          error={fieldErrors.code}
          value={code}
          onChangeText={setCode}
          keyboardType="number-pad"
          autoCorrect={false}
          maxLength={9}
        />
      ) : (
        <>
          <TextField
            label={t('connect.usernameLabel')}
            error={fieldErrors.username}
            value={username}
            onChangeText={setUsername}
            autoCapitalize="none"
            autoCorrect={false}
            autoComplete="username"
            textContentType="username"
          />
          <TextField
            label={t('connect.passwordLabel')}
            error={fieldErrors.password}
            value={password}
            onChangeText={setPassword}
            secureTextEntry
            autoComplete="current-password"
            textContentType="password"
          />
          {showTotp ? (
            <TextField
              label={t('connect.totpLabel')}
              error={fieldErrors.totp}
              value={totp}
              onChangeText={setTotp}
              keyboardType="number-pad"
              autoComplete="one-time-code"
              textContentType="oneTimeCode"
              maxLength={8}
            />
          ) : null}
        </>
      )}
      {errorKey ? <Banner tone="danger" title={t('common.errorTitle')} message={t(errorKey)} /> : null}
      <Button
        label={mode === 'code' ? t('connect.submitPair') : t('connect.submitLogin')}
        onPress={() => void submit()}
        loading={busy}
        disabled={insecure && !acknowledged}
      />
    </Screen>
  );
}
```

- [ ] **Step 7: 写配对确认页**

创建 `mobile/src/screens/connect/PairScreen.tsx`：

```tsx
import { router, useLocalSearchParams } from 'expo-router';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { connectWithCode } from '@/connect/actions';
import { connectErrorKey } from '@/connect/errors';
import { InsecureConfirm } from '@/connect/InsecureConfirm';
import { pairingFromParams } from '@/connect/pairingUri';
import { routes } from '@/navigation/routes';
import { Banner, Button, Card, EmptyState, ListRow, Screen } from '@/ui';

/** Confirms a pairing that came from a QR code or an ovp://pair link. */
export default function PairScreen() {
  const { t } = useTranslation();
  const params = useLocalSearchParams();
  const [acknowledged, setAcknowledged] = useState(false);
  const [errorKey, setErrorKey] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const target = pairingFromParams({ u: params.u, c: params.c });

  if (!target) {
    return (
      <Screen>
        <EmptyState
          title={t('connect.pairInvalidTitle')}
          message={t('connect.pairInvalidMessage')}
          actionLabel={t('connect.manual')}
          onAction={() => router.replace(routes.connectManual)}
        />
      </Screen>
    );
  }

  const { baseUrl, code, insecure } = target;

  async function pair() {
    setErrorKey(null);
    setBusy(true);
    try {
      await connectWithCode(baseUrl, code);
      router.dismissTo(routes.overview);
    } catch (err) {
      setErrorKey(connectErrorKey(err, 'pair'));
    } finally {
      setBusy(false);
    }
  }

  return (
    <Screen>
      <Card>
        <ListRow title={t('connect.pairServer')} subtitle={baseUrl} />
        <ListRow title={t('connect.codeLabel')} value={code} />
      </Card>
      {insecure ? <InsecureConfirm value={acknowledged} onChange={setAcknowledged} /> : null}
      {errorKey ? <Banner tone="danger" title={t('common.errorTitle')} message={t(errorKey)} /> : null}
      <Button
        label={t('connect.submitPair')}
        onPress={() => void pair()}
        loading={busy}
        disabled={insecure && !acknowledged}
      />
    </Screen>
  );
}
```

- [ ] **Step 8: 写扫码页**

创建 `mobile/src/screens/connect/ScanScreen.tsx`：

```tsx
import { CameraView, useCameraPermissions } from 'expo-camera';
import { router } from 'expo-router';
import { useCallback, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Linking, StyleSheet, View } from 'react-native';

import { parsePairingUri } from '@/connect/pairingUri';
import { pairHref, routes } from '@/navigation/routes';
import { useTheme } from '@/theme/ThemeProvider';
import { AppText, Button, EmptyState, Glass, Screen, SkeletonList } from '@/ui';

export default function ScanScreen() {
  const { t } = useTranslation();
  const { spacing } = useTheme();
  const [permission, requestPermission] = useCameraPermissions();
  const [invalid, setInvalid] = useState(false);
  const [done, setDone] = useState(false);
  // The scanner fires many times per second; the ref stops a second navigation
  // before the state update has removed the handler.
  const handled = useRef(false);

  const onScanned = useCallback(({ data }: { data: string }) => {
    if (handled.current) return;
    const target = parsePairingUri(data);
    if (!target) {
      setInvalid(true);
      return;
    }
    handled.current = true;
    setDone(true);
    router.replace(pairHref(target));
  }, []);

  const manual = () => router.replace(routes.connectManual);

  if (!permission) {
    return (
      <Screen>
        <SkeletonList rows={1} />
      </Screen>
    );
  }

  if (!permission.granted) {
    return (
      <Screen>
        <EmptyState
          title={t('connect.cameraDeniedTitle')}
          message={t('connect.cameraDeniedMessage')}
          actionLabel={permission.canAskAgain ? t('connect.cameraGrant') : t('connect.cameraOpenSettings')}
          onAction={() => {
            if (permission.canAskAgain) void requestPermission();
            else void Linking.openSettings();
          }}
        />
        <Button variant="secondary" label={t('connect.manual')} onPress={manual} />
      </Screen>
    );
  }

  return (
    <View style={styles.fill}>
      <CameraView
        style={styles.fill}
        facing="back"
        barcodeScannerSettings={{ barcodeTypes: ['qr'] }}
        onBarcodeScanned={done ? undefined : onScanned}
      />
      <View style={[styles.overlay, { left: spacing.lg, right: spacing.lg, bottom: spacing.xxl, gap: spacing.md }]}>
        <Glass style={{ padding: spacing.lg }}>
          <AppText variant="callout" tone={invalid ? 'warning' : 'primary'} accessibilityLiveRegion="polite">
            {invalid ? t('connect.scanInvalid') : t('connect.scanHint')}
          </AppText>
        </Glass>
        <Button variant="secondary" label={t('connect.manual')} onPress={manual} />
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1, backgroundColor: '#000000' },
  overlay: { position: 'absolute' },
});
```

- [ ] **Step 9: 写路由文件并替换 `connect` 布局**

创建 `mobile/app/connect/scan.tsx`：

```tsx
export { default } from '@/screens/connect/ScanScreen';
```

创建 `mobile/app/connect/manual.tsx`：

```tsx
export { default } from '@/screens/connect/ManualScreen';
```

创建 `mobile/app/connect/pair.tsx`：

```tsx
export { default } from '@/screens/connect/PairScreen';
```

把 `mobile/app/connect/_layout.tsx` 整个替换为：

```tsx
import { Stack } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { useStackScreenOptions } from '@/navigation/stackColors';

export default function ConnectLayout() {
  const { t } = useTranslation();
  const screenOptions = useStackScreenOptions();
  return (
    <Stack screenOptions={screenOptions}>
      <Stack.Screen name="index" options={{ title: t('common.appName'), headerLargeTitleEnabled: true }} />
      <Stack.Screen name="scan" options={{ title: t('connect.scanTitle') }} />
      <Stack.Screen name="manual" options={{ title: t('connect.manualTitle') }} />
      <Stack.Screen name="pair" options={{ title: t('connect.pairTitle') }} />
    </Stack>
  );
}
```

- [ ] **Step 10: 运行测试，确认通过**

Run: `pnpm exec jest src/connect src/screens src/i18n`

Expected: PASS。`InsecureConfirm.test.tsx` 2 个、`ManualScreen.test.tsx` 8 个、`PairScreen.test.tsx` 4 个、`ScanScreen.test.tsx` 4 个用例通过；语言包测试仍通过。

- [ ] **Step 11: 全部检查**

Run: `pnpm typecheck && pnpm lint && pnpm test`

Expected: 无错误，全部测试通过。

- [ ] **Step 12: 在安卓模拟器上看一遍页面**

Metro 仍在运行时按 `r` 重新加载（或重新 `npx expo run:android`）。

1. 点「Enter the address manually」：输入 `http://10.0.2.2:4399` 后出现黄色「Unencrypted connection」横幅与勾选行，「Pair」按钮变灰；勾选后可点。配对码填 `1234` 点「Pair」显示「The pairing code has 8 digits.」。
2. 返回，点「Scan the pairing QR code」：系统弹出相机权限请求；拒绝后显示「Camera access is needed」与「Allow camera access」；允许后显示相机画面和底部的玻璃提示条（安卓 12+ 为半透明表面加描边）。

真正完成一次配对要等任务 16 建好标签页（成功后跳转 `/overview`），放在任务 16 的端到端验证里做。

- [ ] **Step 13: Commit**

```bash
git add mobile/app/connect mobile/src/connect mobile/src/screens
git commit -m "feat(mobile): add QR scanning, manual sign-in and pairing confirmation screens"
```

---

### Task 16: 原生标签栏外壳、占位页与端到端验证

`app/(tabs)/_layout.tsx` 用 `expo-router/native-tabs`：iOS 是系统标签栏（iOS 26 上自动为液态玻璃，`minimizeBehavior="onScrollDown"` 让它在下滑时收缩），安卓是 react-native-screens 提供的 Material 底部导航（安卓最多 5 个标签）。每个标签是一个目录，里面一个 `Stack`（系统原生大标题头部）和一个占位页。占位页渲染真实的 `EmptyState`；总览占位页另外显示实时连接状态和收到的事件数，用来在真机上验证 SSE。当前服务端不可用（被移除或收到 401 被退出）时，标签布局立即跳回 `/connect`。

**Files:**
- Create: `mobile/src/navigation/tabs.ts`、`mobile/src/navigation/TabStack.tsx`、`mobile/app/(tabs)/_layout.tsx`、`mobile/app/(tabs)/overview/_layout.tsx`、`mobile/app/(tabs)/overview/index.tsx`、`mobile/app/(tabs)/alerts/_layout.tsx`、`mobile/app/(tabs)/alerts/index.tsx`、`mobile/app/(tabs)/attention/_layout.tsx`、`mobile/app/(tabs)/attention/index.tsx`、`mobile/app/(tabs)/settings/_layout.tsx`、`mobile/app/(tabs)/settings/index.tsx`、`mobile/src/screens/tabs/OverviewPlaceholder.tsx`、`mobile/src/screens/tabs/AlertsPlaceholder.tsx`、`mobile/src/screens/tabs/AttentionPlaceholder.tsx`、`mobile/src/screens/tabs/SettingsPlaceholder.tsx`
- Test: `mobile/src/navigation/__tests__/tabs.test.ts`、`mobile/src/screens/tabs/__tests__/placeholders.test.tsx`

**Interfaces:**
- Consumes:
  - `expo-router/native-tabs`：`NativeTabs`（`tintColor`、`backgroundColor`（iOS 26+ 无效）、`minimizeBehavior`）、`NativeTabs.Trigger`（`name`）、`NativeTabs.Trigger.Icon`（`sf`、`md`，均可为 `{ default, selected }`）、`NativeTabs.Trigger.Label`（子元素为文字）。来源：https://docs.expo.dev/versions/latest/sdk/router-native-tabs/ 。
  - `expo-router`：`Redirect`、`Stack`、`router.push`。
  - `@/navigation/routes`：`routes`；`@/navigation/stackColors`：`useStackScreenOptions()`。
  - `@/stores/hubs`：`useActiveHub()`（`name`、`user.username`、`signedOut`）、`useHubs.setState`、`__resetHubsForTests()`、类型 `HubRecord`。
  - `@/api/useHubStream`：`useHubStream(topics: readonly string[], onEvent: (event: StreamEvent) => void): StreamState`（`'connecting' | 'open' | 'reconnecting' | 'closed'`；测试里替换为 `jest.fn`）。SSE 主题 `overview`（第 1 期规格第 12 节）。
  - `@/ui`：`Screen`、`Card`、`ListRow`、`StatusDot`、`EmptyState`；`@/theme/ThemeProvider`：`useTheme()`。
  - 语言包 `tabs.*`、`overview.*`、`alerts.*`、`attention.*`、`settings.*`。
- Produces:
  - `src/navigation/tabs.ts`：`export const TAB_NAMES: readonly ['overview', 'alerts', 'attention', 'settings']`、`export type TabName = (typeof TAB_NAMES)[number]`。
  - `src/navigation/TabStack.tsx`：`export interface TabStackProps { title: string }`、`export function TabStack(props)`——一个只有 `index` 的 `Stack`，`index` 开大标题；后续计划在同一目录加页面时把 `Stack.Screen` 加到这里（见文末接口摘要）。
  - 路由 `/overview`、`/alerts`、`/attention`、`/settings`，各自默认导出 `src/screens/tabs/*Placeholder.tsx`（第 4 期计划 3 用真正的页面替换这四个路由文件的转出目标）。

- [ ] **Step 1: 写失败的测试**

创建 `mobile/src/navigation/__tests__/tabs.test.ts`：

```ts
import { existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

import en from '@/i18n/en.json';

import { TAB_NAMES } from '../tabs';

const TABS_DIR = join(__dirname, '..', '..', '..', 'app', '(tabs)');

describe('tabs', () => {
  it('fit the Android tab bar', () => {
    expect(TAB_NAMES).toEqual(['overview', 'alerts', 'attention', 'settings']);
    expect(TAB_NAMES.length).toBeLessThanOrEqual(5);
  });

  it('each have a stack and a screen', () => {
    for (const name of TAB_NAMES) {
      expect([name, existsSync(join(TABS_DIR, name, '_layout.tsx'))]).toEqual([name, true]);
      expect([name, existsSync(join(TABS_DIR, name, 'index.tsx'))]).toEqual([name, true]);
    }
  });

  it('each have a trigger with a translated label in the tab layout', () => {
    const layout = readFileSync(join(TABS_DIR, '_layout.tsx'), 'utf8');
    for (const name of TAB_NAMES) {
      expect(layout).toContain(`<NativeTabs.Trigger name="${name}">`);
      expect(layout).toContain(`t('tabs.${name}')`);
      expect((en.tabs as Record<string, string>)[name]).toBeTruthy();
    }
  });
});
```

创建 `mobile/src/screens/tabs/__tests__/placeholders.test.tsx`：

```tsx
import { act, fireEvent, screen } from '@testing-library/react-native';

import { __resetHubsForTests, useHubs, type HubRecord } from '@/stores/hubs';
import { renderWithProviders } from '@/test/render';

import AlertsPlaceholder from '../AlertsPlaceholder';
import AttentionPlaceholder from '../AttentionPlaceholder';
import OverviewPlaceholder from '../OverviewPlaceholder';
import SettingsPlaceholder from '../SettingsPlaceholder';

jest.mock('expo-router', () => ({
  router: { push: jest.fn(), replace: jest.fn(), dismissTo: jest.fn(), back: jest.fn() },
}));
jest.mock('@/api/useHubStream', () => ({
  useHubStream: jest.fn(() => 'open'),
}));

const { router } = jest.requireMock('expo-router') as { router: Record<'push', jest.Mock> };
const { useHubStream } = jest.requireMock('@/api/useHubStream') as { useHubStream: jest.Mock };

const HOME: HubRecord = {
  id: 'h1',
  baseUrl: 'https://home.example.com',
  name: 'Home',
  instanceId: 'inst-1',
  version: '1.4.0',
  user: { id: 1, username: 'admin', role: 'admin' },
  addedAt: 1,
  signedOut: false,
};

beforeEach(() => {
  __resetHubsForTests();
  useHubs.setState({ hubs: [HOME], activeHubId: 'h1' });
  useHubStream.mockImplementation(() => 'open');
});

describe('OverviewPlaceholder', () => {
  it('names the hub and the user', async () => {
    await renderWithProviders(<OverviewPlaceholder />);
    expect(screen.getByRole('header', { name: 'Connected to Home' })).toBeOnTheScreen();
    expect(screen.getByText('Signed in as admin. Devices will be listed here.')).toBeOnTheScreen();
  });

  it('shows the live connection and counts events', async () => {
    await renderWithProviders(<OverviewPlaceholder />);
    expect(useHubStream).toHaveBeenCalledWith(['overview'], expect.any(Function));
    expect(screen.getByText('Connected')).toBeOnTheScreen();
    expect(screen.getByText('0 live events received')).toBeOnTheScreen();

    const onEvent = useHubStream.mock.calls[useHubStream.mock.calls.length - 1][1] as (e: unknown) => void;
    await act(async () => {
      onEvent({ event: 'device.summary', data: { id: 1 } });
      onEvent({ event: 'device.status', data: { id: 1, online: true } });
    });
    expect(screen.getByText('2 live events received')).toBeOnTheScreen();
  });

  it('reports a reconnecting stream', async () => {
    useHubStream.mockImplementation(() => 'reconnecting');
    await renderWithProviders(<OverviewPlaceholder />);
    expect(screen.getByText('Reconnecting…')).toBeOnTheScreen();
  });
});

describe('other placeholders', () => {
  it('render real empty states', async () => {
    await renderWithProviders(<AlertsPlaceholder />);
    expect(screen.getByRole('header', { name: 'Alerts' })).toBeOnTheScreen();
    await screen.unmount();

    await renderWithProviders(<AttentionPlaceholder />, { language: 'zh-CN' });
    expect(screen.getByRole('header', { name: '需要关注' })).toBeOnTheScreen();
  });

  it('lets the user add another hub from settings', async () => {
    await renderWithProviders(<SettingsPlaceholder />);
    await fireEvent.press(screen.getByRole('button', { name: 'Add a server' }));
    expect(router.push).toHaveBeenCalledWith('/connect');
  });
});
```

- [ ] **Step 2: 运行测试，确认失败**

Run: `pnpm exec jest src/navigation/__tests__/tabs.test.ts src/screens/tabs`

Expected: 两个文件都 FAIL（`Cannot find module '../tabs'`、`'../AlertsPlaceholder'`）。

- [ ] **Step 3: 写标签定义与标签内的栈**

创建 `mobile/src/navigation/tabs.ts`：

```ts
/** Tab route names, in tab-bar order. Android shows at most five tabs. */
export const TAB_NAMES = ['overview', 'alerts', 'attention', 'settings'] as const;

export type TabName = (typeof TAB_NAMES)[number];
```

创建 `mobile/src/navigation/TabStack.tsx`：

```tsx
import { Stack } from 'expo-router';

import { useStackScreenOptions } from './stackColors';

export interface TabStackProps {
  /** Large title of the tab's first screen. */
  title: string;
}

/** The stack inside one tab: native header with a large title on the tab's index screen. */
export function TabStack({ title }: TabStackProps) {
  const screenOptions = useStackScreenOptions();
  return (
    <Stack screenOptions={screenOptions}>
      <Stack.Screen name="index" options={{ title, headerLargeTitleEnabled: true }} />
    </Stack>
  );
}
```

- [ ] **Step 4: 写四个占位页**

创建 `mobile/src/screens/tabs/OverviewPlaceholder.tsx`：

```tsx
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import type { StreamState } from '@/api/stream';
import { useHubStream } from '@/api/useHubStream';
import { useActiveHub } from '@/stores/hubs';
import { Card, EmptyState, ListRow, Screen, StatusDot, type DeviceStatus } from '@/ui';

const TOPICS = ['overview'] as const;

const LIVE_KEYS: Record<StreamState, string> = {
  connecting: 'overview.liveConnecting',
  open: 'overview.liveOpen',
  reconnecting: 'overview.liveReconnecting',
  closed: 'overview.liveClosed',
};

const LIVE_DOTS: Record<StreamState, DeviceStatus> = {
  connecting: 'unknown',
  open: 'online',
  reconnecting: 'unknown',
  closed: 'offline',
};

/** Stand-in until phase 4 plan 3 builds the overview. Also proves SSE works on a device. */
export default function OverviewPlaceholder() {
  const { t } = useTranslation();
  const hub = useActiveHub();
  const [events, setEvents] = useState(0);
  const state = useHubStream(TOPICS, () => setEvents((n) => n + 1));

  if (!hub) return null;

  return (
    <Screen bottomInset={false}>
      <Card>
        <ListRow
          title={t('overview.liveLabel')}
          value={t(LIVE_KEYS[state])}
          leading={<StatusDot status={LIVE_DOTS[state]} />}
        />
        <ListRow title={t('overview.liveEvents', { n: events })} />
      </Card>
      <EmptyState
        title={t('overview.placeholderTitle', { hub: hub.name })}
        message={t('overview.placeholderMessage', { user: hub.user.username })}
      />
    </Screen>
  );
}
```

创建 `mobile/src/screens/tabs/AlertsPlaceholder.tsx`：

```tsx
import { useTranslation } from 'react-i18next';

import { EmptyState, Screen } from '@/ui';

export default function AlertsPlaceholder() {
  const { t } = useTranslation();
  return (
    <Screen bottomInset={false}>
      <EmptyState title={t('alerts.placeholderTitle')} message={t('alerts.placeholderMessage')} />
    </Screen>
  );
}
```

创建 `mobile/src/screens/tabs/AttentionPlaceholder.tsx`：

```tsx
import { useTranslation } from 'react-i18next';

import { EmptyState, Screen } from '@/ui';

export default function AttentionPlaceholder() {
  const { t } = useTranslation();
  return (
    <Screen bottomInset={false}>
      <EmptyState title={t('attention.placeholderTitle')} message={t('attention.placeholderMessage')} />
    </Screen>
  );
}
```

创建 `mobile/src/screens/tabs/SettingsPlaceholder.tsx`：

```tsx
import { router } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { routes } from '@/navigation/routes';
import { EmptyState, Screen } from '@/ui';

export default function SettingsPlaceholder() {
  const { t } = useTranslation();
  return (
    <Screen bottomInset={false}>
      <EmptyState
        title={t('settings.placeholderTitle')}
        message={t('settings.placeholderMessage')}
        actionLabel={t('settings.addHub')}
        onAction={() => router.push(routes.connect)}
      />
    </Screen>
  );
}
```

- [ ] **Step 5: 写标签布局与每个标签的路由文件**

创建 `mobile/app/(tabs)/_layout.tsx`：

```tsx
import { Redirect } from 'expo-router';
import { NativeTabs } from 'expo-router/native-tabs';
import { useTranslation } from 'react-i18next';

import { routes } from '@/navigation/routes';
import { useActiveHub } from '@/stores/hubs';
import { useTheme } from '@/theme/ThemeProvider';

export default function TabsLayout() {
  const { t } = useTranslation();
  const { colors } = useTheme();
  const hub = useActiveHub();

  // A 401 anywhere signs the hub out (apiForHub / useHubStream); leave for the add-hub flow.
  if (!hub || hub.signedOut) return <Redirect href={routes.connect} />;

  return (
    <NativeTabs tintColor={colors.tint} backgroundColor={colors.surface} minimizeBehavior="onScrollDown">
      <NativeTabs.Trigger name="overview">
        <NativeTabs.Trigger.Icon sf={{ default: 'square.grid.2x2', selected: 'square.grid.2x2.fill' }} md="dashboard" />
        <NativeTabs.Trigger.Label>{t('tabs.overview')}</NativeTabs.Trigger.Label>
      </NativeTabs.Trigger>
      <NativeTabs.Trigger name="alerts">
        <NativeTabs.Trigger.Icon sf={{ default: 'bell', selected: 'bell.fill' }} md="notifications" />
        <NativeTabs.Trigger.Label>{t('tabs.alerts')}</NativeTabs.Trigger.Label>
      </NativeTabs.Trigger>
      <NativeTabs.Trigger name="attention">
        <NativeTabs.Trigger.Icon
          sf={{ default: 'exclamationmark.triangle', selected: 'exclamationmark.triangle.fill' }}
          md="warning"
        />
        <NativeTabs.Trigger.Label>{t('tabs.attention')}</NativeTabs.Trigger.Label>
      </NativeTabs.Trigger>
      <NativeTabs.Trigger name="settings">
        <NativeTabs.Trigger.Icon sf={{ default: 'gearshape', selected: 'gearshape.fill' }} md="settings" />
        <NativeTabs.Trigger.Label>{t('tabs.settings')}</NativeTabs.Trigger.Label>
      </NativeTabs.Trigger>
    </NativeTabs>
  );
}
```

`md` 是安卓的 Material Symbols 名称（`dashboard`、`notifications`、`warning`、`settings`），`sf` 是 SF Symbols 名称。`pnpm typecheck` 会按 `expo-router` 自带的类型检查这些名字；如果某个名字报「不可赋值」，到 https://fonts.google.com/icons （Material Symbols）或 Apple 的 SF Symbols 应用里换一个含义相同、类型接受的名字，不要用类型断言绕过。

创建 `mobile/app/(tabs)/overview/_layout.tsx`：

```tsx
import { useTranslation } from 'react-i18next';

import { TabStack } from '@/navigation/TabStack';

export default function OverviewLayout() {
  const { t } = useTranslation();
  return <TabStack title={t('tabs.overview')} />;
}
```

创建 `mobile/app/(tabs)/overview/index.tsx`：

```tsx
export { default } from '@/screens/tabs/OverviewPlaceholder';
```

创建 `mobile/app/(tabs)/alerts/_layout.tsx`：

```tsx
import { useTranslation } from 'react-i18next';

import { TabStack } from '@/navigation/TabStack';

export default function AlertsLayout() {
  const { t } = useTranslation();
  return <TabStack title={t('tabs.alerts')} />;
}
```

创建 `mobile/app/(tabs)/alerts/index.tsx`：

```tsx
export { default } from '@/screens/tabs/AlertsPlaceholder';
```

创建 `mobile/app/(tabs)/attention/_layout.tsx`：

```tsx
import { useTranslation } from 'react-i18next';

import { TabStack } from '@/navigation/TabStack';

export default function AttentionLayout() {
  const { t } = useTranslation();
  return <TabStack title={t('tabs.attention')} />;
}
```

创建 `mobile/app/(tabs)/attention/index.tsx`：

```tsx
export { default } from '@/screens/tabs/AttentionPlaceholder';
```

创建 `mobile/app/(tabs)/settings/_layout.tsx`：

```tsx
import { useTranslation } from 'react-i18next';

import { TabStack } from '@/navigation/TabStack';

export default function SettingsLayout() {
  const { t } = useTranslation();
  return <TabStack title={t('tabs.settings')} />;
}
```

创建 `mobile/app/(tabs)/settings/index.tsx`：

```tsx
export { default } from '@/screens/tabs/SettingsPlaceholder';
```

- [ ] **Step 6: 运行测试，确认通过**

Run: `pnpm exec jest src/navigation src/screens/tabs`

Expected: PASS。`tabs.test.ts` 3 个、`placeholders.test.tsx` 5 个用例通过。

- [ ] **Step 7: 全部自动检查**

Run:

```bash
pnpm typecheck
pnpm lint
pnpm test
pnpm check:api
pnpm check:manifest
```

Expected: 前三条无错误、全部测试通过；`check:api` 输出 `gen-api: src/api/schema.d.ts is up to date`；`check:manifest` 最后两行为 `ok store: …is not declared` 与 `ok direct: …is declared`。

- [ ] **Step 8: 用 curl 确认手机令牌能打开 SSE**

服务端按任务 0 Step 6 运行。在仓库根目录：

```bash
TOKEN=$(curl -s -X POST http://localhost:4399/api/v1/mobile/login -H "Content-Type: application/json" -d '{"username":"admin","password":"dev-password-123","name":"curl","platform":"android","app_version":"0.0.0"}' | sed -E 's/.*"token":"([^"]+)".*/\1/')
curl -s -N --max-time 3 -H "Authorization: Bearer $TOKEN" "http://localhost:4399/api/v1/stream?topics=overview"
```

Expected: 第二条命令先输出一行 `: ok`，3 秒后因 `--max-time` 退出（退出码 28，正常）。得到 401 说明服务端的流接口不接受手机令牌，停止并报告（这是第 4 期计划 1 的问题）。

- [ ] **Step 9: 安卓端到端验证（模拟器）**

1. 取一个配对码。在仓库根目录用 Cookie 会话调用配对接口（状态变更请求要带 `Content-Type: application/json`）：

   ```bash
   curl -s -c .dev-cookies -X POST http://localhost:4399/api/v1/auth/login -H "Content-Type: application/json" -H "Origin: http://localhost:4399" -d '{"username":"admin","password":"dev-password-123"}'
   curl -s -b .dev-cookies -X POST http://localhost:4399/api/v1/mobile/pair/start -H "Content-Type: application/json" -H "Origin: http://localhost:4399"
   ```

   Expected: 第二条输出 `{"code":"…","expires_at":…,"qr":"ovp://pair?u=…&c=…","hub_url":"…"}`，`code` 为 8 位数字。记下 `code`（5 分钟内有效）。`.dev-cookies` 不要提交，验证完删除。

2. 用深链模拟扫码（`qr` 里的地址是 `localhost`，模拟器要改用 `10.0.2.2`）。把 `<CODE>` 换成上一步的配对码：

   ```bash
   adb shell "am start -W -a android.intent.action.VIEW -d 'ovp://pair?u=http%3A%2F%2F10.0.2.2%3A4399&c=<CODE>' com.tsix2019.omniviewplus"
   ```

   Expected: App 打开「Pair this phone」页，显示 `http://10.0.2.2:4399` 与配对码、黄色明文传输警告，「Pair」按钮为灰色。勾选后点「Pair」，进入底部有四个标签（Overview、Alerts、Attention、Settings）的界面；总览页大标题「Overview」，卡片里「Live updates」为「Connected」（绿色实心点）——这证明 `expo/fetch` 的 SSE 在真实 React Native 运行时里可用。若有一台 Agent 在线，「live events received」的数字每几秒增加。网页面板（或 `curl -s -b .dev-cookies http://localhost:4399/api/v1/me/mobile-devices`）里出现一台名为模拟器型号的设备。

3. 前后台：按 Home 键再回到 App。Expected: 状态短暂显示「Connecting…」后回到「Connected」（后台时连接已断开）。

4. 账号密码登录与 http 提示：「Settings」→「Add a server」→「Enter the address manually」，地址填 `10.0.2.2:4399`（不写协议），选「Use a password」，填 `admin` / `dev-password-123`，点「Sign in」。Expected: 因为默认走 https，显示红色横幅「Cannot reach the server… enter the full address starting with http://」。把地址改成 `http://10.0.2.2:4399`，勾选警告后再「Sign in」，回到总览（同一地址的记录被替换，不会出现两条）。

5. TOTP（可选，需要先在网页面板为 `admin` 开启两步验证）：重复第 4 步。Expected: 第一次「Sign in」后出现「Two-step verification code」输入框和提示；填入验证器上的 6 位码后成功。

6. 吊销即退出：

   ```bash
   curl -s -b .dev-cookies http://localhost:4399/api/v1/me/mobile-devices
   curl -s -b .dev-cookies -X DELETE -H "Content-Type: application/json" -H "Origin: http://localhost:4399" http://localhost:4399/api/v1/me/mobile-devices/<ID>
   ```

   `<ID>` 取第一条输出里模拟器那台设备的 `id`。然后在 App 里按 Home 键再回来（SSE 重连会带着已失效的令牌）。Expected: App 立即回到添加服务端首页，顶部显示「Signed out」与「This phone was signed out of <服务端名>…」。

7. 语言与深色：模拟器「设置 → 系统 → 语言」把「中文（简体）」移到第一位，回到 App。Expected: 全部文字为中文（标签为「总览、告警、关注、设置」）。打开模拟器的深色主题，Expected: 背景变黑、文字变白，状态栏文字变浅色。

- [ ] **Step 10: iOS 验证（需要 Mac；不需要 Apple 开发者账号）**

没有 Mac 时跳过本步，在提交说明里注明「iOS 未在模拟器上验证」。

```bash
npx expo run:ios
```

1. 在 iOS 26 及以上的模拟器上：重复 Step 9 的第 1 步取配对码，然后

   ```bash
   xcrun simctl openurl booted "ovp://pair?u=http%3A%2F%2Flocalhost%3A4399&c=<CODE>"
   ```

   Expected: 进入配对页；配对成功后底部标签栏是液态玻璃，向下滚动时收缩；总览卡片是玻璃效果。
2. 模拟器「设置 → 辅助功能 → 显示与文字大小 → 降低透明度」打开后回到 App。Expected: 卡片变为不透明表面。
3. 若有 iOS 18 的模拟器运行时：卡片为系统材质模糊（`blur` 模式），标签栏为系统默认样式。

- [ ] **Step 11: Commit**

```bash
git add mobile/app mobile/src/navigation mobile/src/screens
git commit -m "feat(mobile): add the native tab shell with placeholder screens"
```

---

## 给后续 App 计划的接口摘要

第 4 期计划 3（页面、SSE 与离线缓存）和计划 4（推送、小组件、检查更新、关于、构建发布）直接使用下面这些名字。路径都相对 `mobile/`，导入一律用 `@/…` 别名。

**工程与脚本**

| 项 | 内容 |
|---|---|
| 脚本 | `pnpm typecheck`、`pnpm lint`、`pnpm test`、`pnpm gen:api`、`pnpm check:api`、`pnpm check:manifest`、`pnpm start`（dev client）、`pnpm android`、`pnpm ios` |
| 测试替身 | `jest.setup.ts`：AsyncStorage、`expo-secure-store`（带 `__reset()`）、`expo-constants`（`extra.channel: 'direct'`、`version: '0.0.0-test'`）、`expo-localization`、`expo-device`、`expo-glass-effect`、`expo-blur`、`expo-camera`（`CameraView` 的 `testID="camera-view"`）、`expo/fetch`。新增原生模块时在这里加替身 |
| 测试渲染 | `renderWithProviders(ui, { scheme?: 'light' \| 'dark', language?: 'zh-CN' \| 'en', queryClient? })`（`@/test/render`），返回 Promise |
| 路由页测试 | 页面组件放 `src/screens/**`，路由文件只 `export { default } from '@/screens/…'`；测试里 `jest.mock('expo-router', () => ({ router: {...jest.fn()}, useLocalSearchParams: jest.fn() }))` |

**配置与功能开关**（`@/config/features`）：`channel: 'direct' | 'store'`、`features: { inAppUpdate, donateLinks, contactAuthor, push, widgets }`、`featuresFor(channel)`。界面只读 `features.*`。`app.config.ts` 具名导出 `resolveChannel(raw)`；版本号来自 `OVP_VERSION`。

**接口层**

| 模块 | 导出 |
|---|---|
| `@/api/types` | `Schemas`、`ErrorBody`、`Role`、`Severity`、`User`、`Me`、`Overview`、`OverviewSummary`、`DeviceSummary`、`Device`、`DeviceDetail`、`About`、`StreamDeviceStatus`、`StreamDeviceSummary`、`StreamMetrics`；手机结构 `MobilePairCompleteBody`、`MobileLoginBody`、`MobileSessionBody`、`MobileUser`、`MobileHubInfo`、`MobilePushRequest`、`MobilePushStatus`、`MobileSummary`、`MobileDevice`、`MobileDeviceList`（新页面需要的 schema 在这里加别名，不手写类型） |
| `@/api/schema` | 生成的 `paths`、`components`（`pnpm gen:api`） |
| `@/api/errors` | `ApiError`（`kind`、`status`、`code`、`retryAfter`）、`isApiError` |
| `@/api/errorKey` | `apiErrorKey(err)` → 语言包键、`hasErrorCodeKey(code)`、`API_ERROR_KEYS` |
| `@/api/client` | `createApiClient(options)`、`ApiClient`（`get/post/put/patch/delete<T>(path, …)`、`url(path, query)`）、`buildUrl`、`trimBaseUrl` |
| `@/api/session` | `useApi(): ApiClient \| null`（当前服务端）、`apiForHub(hub)`、`publicApi(baseUrl)` |
| `@/api/query` | `queryClient`、`hubQueryKey(hubId, ...parts)`——**所有查询键必须用它**（服务端被移除或退出时按 `['hub', id]` 清缓存） |
| `@/api/useHubStream` | `useHubStream(topics, onEvent): StreamState`（只在前台连接）、`streamUrl(baseUrl, topics)` |
| `@/api/stream` | `openHubStream(options)`、`StreamEvent { event, data }`、`StreamState`、`reconnectDelay` |
| `@/api/mobileAuth` | `pairComplete`、`mobileLogin`、`mobileSignOut(api)`（`DELETE /api/v1/mobile/self`，设置页「退出登录」用）、`MobileSession`、`MobileDeviceInfo` |

**状态**

| 模块 | 导出 |
|---|---|
| `@/stores/hubs` | `useHubs`：`hubs: HubRecord[]`、`activeHubId`、`addHub(NewHub)`、`removeHub(id)`、`signOutHub(id)`、`setActiveHub(id)`、`updateHub(id, patch)`；`useActiveHub()`、`selectActiveHub(state)`、`getHubTokens(id)`（含 `widgetToken`，小组件用）、`getHubToken(id)`；`HubRecord { id, baseUrl, name, instanceId, version, user: { id, username, role }, addedAt, signedOut }`。推送载荷的 `data.hub` 与 `HubRecord.instanceId` 对应 |
| `@/stores/prefs` | `usePrefs`：`themeMode: 'system' \| 'light' \| 'dark'`、`language: 'system' \| 'zh-CN' \| 'en'`、`setThemeMode`、`setLanguage`。新偏好直接加字段（持久化合并默认值，无需迁移） |
| `@/stores/hydration` | `useStoresHydrated()` |
| `@/stores/secureTokens` | `saveTokens`、`loadTokens`、`deleteTokens`、`tokenKey(hubId)` = `ovp.hub.<id>` |

**主题与组件**（页面从 `@/ui` 导入组件，从 `@/theme/ThemeProvider` 取 `useTheme()`）

| 名字 | 主要属性 |
|---|---|
| `useTheme()` | `{ scheme, colors: Palette, spacing, radius, typography }`；`severityColor(colors, severity)`（`@/theme/tokens`） |
| `Glass` | `mode?`、`radius?`、`interactive?`、`tintColor?`、`blurTarget?`、`intensity?` + `ViewProps`；`GlassGroup`（`spacing?`）、`GlassBackdrop`、`useGlassMode()`。**只有 `src/ui/Glass.tsx` 可以导入 `expo-glass-effect`、`expo-blur`** |
| `AppText` | `variant?`（`largeTitle`…`caption`）、`tone?`、`weight?`、`align?` |
| `Screen` | `scroll?`、`padded?`、`bottomInset?`（标签页内传 `false`）、`refreshing?`、`onRefresh?` |
| `Card` | `children`、`padded?`、`glass?`、`style?`；可点时 `onPress` + 必填 `accessibilityLabel` |
| `Button` | `label`、`onPress`、`variant?`（`primary`/`secondary`/`plain`/`destructive`）、`disabled?`、`loading?` |
| `TextField` | `label`、`helper?`、`error?`、`disabled?` + `TextInputProps` |
| `ListRow` | `title`、`subtitle?`、`value?`、`leading?`、`trailing?`、`onPress?`、`chevron?`、`destructive?` |
| `StatTile` | `label`、`value`、`tone?`（`default`/`success`/`warning`/`danger`）、`caption?`、`onPress?` |
| `SegmentedControl<T>` | `options: { value, label }[]`、`value`、`onChange`、`accessibilityLabel` |
| `Banner` | `tone`（`info`/`success`/`warning`/`danger`）、`title`、`message?`、`actionLabel?`、`onAction?` |
| `EmptyState` / `ErrorState` | `title`、`message?`、`icon?`、`actionLabel?`、`onAction?` / `error`、`onRetry?`、`title?` |
| `Skeleton` / `SkeletonList` | `width?`、`height?`、`radius?` / `rows?` |
| `StatusDot` | `status: 'online' \| 'offline' \| 'unknown'`、`showLabel?`、`size?` |
| `SeverityBadge` | `severity: Severity` |

**国际化**：单一命名空间，键为 `<区域>.<名称>`（lowerCamelCase 两段，插值 `{{name}}`）。已有区域：`common`、`tabs`、`severity`、`status`、`errors`、`connect`、`overview`、`alerts`、`attention`、`settings`。新页面新建自己的区域（如 `device`、`probe`、`about`、`update`、`push`、`widget`），两种语言同时加；`parity.test.ts`、`sources.test.ts` 会拦下缺键、硬编码中文和不存在的 `t('…')` 键。切换语言用 `applyLanguage(pref)`（`@/i18n`），组件里用 `useTranslation()`。`overview.placeholder*`、`overview.live*`、`*.placeholderTitle/Message`、`settings.addHub` 属于占位页，计划 3 替换页面时可以删掉不再使用的键（两种语言一起删）。

**路由**（`@/navigation/routes` 的 `routes`）：`start '/'`、`connect '/connect'`、`connectScan`、`connectManual`、`connectPair`（`pairHref(target)`）、`overview '/overview'`、`alerts '/alerts'`、`attention '/attention'`、`settings '/settings'`；`startRoute(state)`、`fallbackHub(state)`。约定：

- 标签目录 `app/(tabs)/<tab>/` 各有自己的 `_layout.tsx`（`TabStack`）。标签内的子页面放进同一目录；该目录的 `_layout.tsx` 不再用 `TabStack`，改为直接渲染 `<Stack screenOptions={useStackScreenOptions()}>`，保留 `index` 的大标题并为每个子页面加一个 `Stack.Screen`。例：设置页的服务端管理、通知、关于放在 `app/(tabs)/settings/hubs.tsx`、`notifications.tsx`、`about.tsx`，路径即规格第 6 节的 `/settings/hubs` 等。
- 详情页按规格第 6 节放在根上：`app/device/[id].tsx`、`app/probe/[id].tsx`、`app/alert/[id].tsx`（压在标签栏之上，使用根 `Stack`；需要头部时在页面里用 `<Stack.Screen options={{ headerShown: true, title }} />`，配色取 `useStackScreenOptions()`，来自 `@/navigation/stackColors`）。
- 「关注」标签在服务端不支持时要隐藏：原生标签栏动态改 `hidden` 会重挂导航器，所以计划 3 应在进入 `(tabs)` 前（例如 `app/index.tsx` 或 `(tabs)/_layout.tsx` 渲染 `NativeTabs` 之前）按服务端探测一次并缓存结果，再决定是否渲染该 `Trigger`。
- 添加服务端成功后统一 `router.dismissTo('/overview')`；`(tabs)/_layout.tsx` 在当前服务端缺失或 `signedOut` 时重定向到 `/connect`。

---

## 规格澄清

1. **路由结构**（与规格第 6 节的文件名不同）：总览不是 `app/(tabs)/index.tsx` 而是 `app/(tabs)/overview/index.tsx`（路径 `/overview`），因为根上的 `app/index.tsx`（启动分发）与 `(tabs)/index.tsx` 会争用 `/`；每个标签是目录以便各自带原生大标题头部的栈。任务 0 已把这一条回写规格 2.1。规格的 `/settings/hubs.tsx` 等落在 `app/(tabs)/settings/` 下，URL 不变。
2. **页面组件位置**：路由文件只转出 `src/screens/**` 的组件，测试放 `src/screens/**/__tests__/`，`app/` 里只有路由。规格第 6 节没有 `src/screens`，这是为了能在 Jest 里脱离路由器测试页面。
3. **配对接口的形状与错误码**：以第 4 期计划 1 的 OpenAPI 与「给 App 计划的接口摘要」为准（任务 0 Step 2 的表）：请求体 `MobilePairCompleteRequest`、`MobileLoginRequest`；响应 `MobileSession {token, widget_token, device_id, user, hub: {id, name, version, push_available}}`，`hub.id` 是 32 位十六进制实例 ID（即推送的 `data.hub`，存为 `HubRecord.instanceId`）；`device_id` 与 `push_available` 本计划不使用。错误码有专门文案的：`invalid_pair_code` →「配对码错误或已过期」；`too_many_devices`（配对与登录都会返回，每个账号最多 20 台手机）→「手机已达上限，请在网页吊销一台」；登录的 `password_login_disabled`（该服务端只允许管理员用密码登录）→「已禁用密码登录，请改用配对码」。其余（`invalid_credentials`、`totp_required`、`invalid_totp`、`locked`、`rate_limited`、`setup_required`、`password_change_required`）沿用通用映射；404/405 视为服务端太旧。
4. **配对码格式**：第 4 期计划 1 规定为 8 位数字（`MobilePairStart.code` 的 pattern `^[0-9]{8}$`），服务端忽略空格与连字符。App 同样去掉空格与连字符后要求恰好 8 位数字，输入框用数字键盘。
5. **扫码与深链不自动提交**：规格 7.2 只说「扫描配对二维码」。为防止恶意二维码把手机悄悄配到别人的服务端，扫码和 `ovp://pair` 链接都先进确认页显示服务端地址，由用户点「配对」。
6. **未写协议的地址按 https**：规格未规定。连不上时的错误文案提示用户写出 `http://`。
7. **明文 http 的平台配置**：为允许局域网内的 http 服务端，任务 1 打开了 iOS ATS 的 `NSAllowsArbitraryLoads` 与安卓 `usesCleartextTraffic`；界面层对每个 http 地址显示警告并要求勾选确认（规格 7.2）。将来上架商店时 Apple 可能要求说明理由，届时再评估改为按域名例外。
8. **TOTP 的呈现**：规格写「用户名密码（含 TOTP）」。实现为：服务端返回 `totp_required` 后才出现验证码输入框（与网页面板一致），不预先显示。
9. **玻璃封装在安卓上的「expo-blur」**：规格 7.1 写安卓 12+ 用「expo-blur + 半透明表面色 + 1px 高光描边」。`expo-blur` 在安卓上做真模糊必须提供 `BlurTargetView`（https://docs.expo.dev/versions/latest/sdk/blur-view/ ），对卡片这类普通内容没有可模糊的背景，所以默认是半透明表面加描边（与 `blurMethod="none"` 的效果相同）；浮层需要真模糊时把背景包进 `GlassBackdrop` 并把 ref 传给 `Glass blurTarget`。
10. **「降低透明度」只在 iOS 可检测**：React Native 的 `AccessibilityInfo.isReduceTransparencyEnabled()` 仅 iOS 有意义，安卓的回退只按系统版本（<12 不透明）。
11. **深浅色**：除了 App 自己的配色，`ThemeProvider` 用 `Appearance.setColorScheme`（`'auto'` 表示跟随系统）让原生头部、标签栏、系统弹窗跟随 App 内的选择。
12. **实时通道**：用 `expo/fetch` 的流式读取（SDK 58 原生端的全局 `fetch` 即是它），没有引入规格第 2 节作为备选的 `react-native-sse`；任务 16 Step 8–9 在模拟器上实际验证。
13. **接口类型生成脚本**：规格第 2 节说「与网页共用生成脚本」，第 6 节又在 `/mobile/scripts` 下列了 `gen-api.mjs`。本计划按第 6 节在 App 内放自己的脚本；`openapi-typescript` 7 需要 TypeScript 5 而 App 用 TypeScript 6，所以经 `pnpm dlx` 带固定版本运行，不装进 App 依赖。
14. **pnpm 布局**：`/mobile` 是独立的 pnpm 工程并使用 `node-linker=hoisted`，避开 React Native 工具链对符号链接布局的已知问题（https://docs.expo.dev/guides/monorepos/ ）。
15. **本计划不做、留给后续计划的规格条目**：TanStack Query 的 AsyncStorage 持久化与「上次更新时间」（计划 3）；「关注」标签在 404 时隐藏（计划 3，见接口摘要）；生物识别解锁、外观与语言设置界面（计划 3）；「关于」页的两种渠道渲染测试、`src/config/meta.ts` 与 `gen-meta.mjs`、检查更新、联系作者、推送、小组件、Maestro 冒烟与 CI（计划 4）。总览占位页显示的「实时更新」状态只是为了验证 SSE，计划 3 用真正的总览替换。
16. **设备名称**：配对与登录时上报 `expo-device` 的 `modelName`（如「iPhone 17」，与规格 4.1 的示例一致），没有时退回 `deviceName`，再退回 `iPhone`/`Android`，最长 64 个字符。

---

## 自查

**规格覆盖**（第 4 期规格中属于本计划的部分）：

| 规格条目 | 任务 |
|---|---|
| 2 技术栈（Expo、Router 原生标签栏、玻璃、TanStack Query、`openapi-typescript`、SSE、安全存储、i18next + `expo-localization`、Jest + RNTL、包名、开发构建） | 0、1、3、5、6、7、8、10、16 |
| 2 「首个任务核对 SDK 并回写」 | 0（Step 8） |
| 3 渠道、`features.ts` 表、清单中的 `REQUEST_INSTALL_PACKAGES`、按渠道测试 | 2 |
| 4.2–4.3 令牌、配对、登录（含 TOTP、锁定）、退出接口 | 4、13、15 |
| 6 App 结构（`/app`、`/src/api`、`/config`、`/stores`、`/ui`、`/theme`、`/i18n`、`/scripts/gen-api.mjs`） | 1–16（差异见规格澄清 1、2） |
| 7.1 玻璃封装四种环境、原生标签栏、原生大标题头部 | 10、14、16 |
| 7.2 添加服务端（扫码、地址 + 用户名密码 + TOTP、http 警告并确认） | 13、15 |
| 7.3 多服务端令牌与查询键、SSE 只在前台、只信任系统证书、无障碍 | 6、7、11、12、15 |
| 13 接口客户端测试（令牌注入、401 退出该服务端、SSE 重连）、功能开关测试 | 2、4、5、7 |
| 14.3 液态玻璃与回退、降低透明度 | 10、16（Step 10） |
| 14.4 吊销后下一次请求即退出 | 7、16（Step 9 第 6 项） |
| 14.6 `store` 清单不含 `REQUEST_INSTALL_PACKAGES` | 2、16（Step 7） |
| 14.9 中英文切换、无硬编码文案 | 8、16（Step 9 第 7 项） |

**占位符扫描**：全文没有「待定」「类似任务 N」「补充校验」之类的占位；每个创建或替换的文件都给出了完整内容；修改早先任务的文件（`app/_layout.tsx`、`app/index.tsx`、`app/connect/_layout.tsx`、`package.json` 的脚本行）都给了整文件或完整的新增行。

**名字一致性**（跨任务核对过）：`renderWithProviders`（任务 9）在 10–16 的测试里同名使用；`useTheme`、`palettes`、`severityColor`；`Glass` 的 `mode` 值 `liquid/blur/material/opaque`；`connectWithCode(baseUrl, code)`、`connectWithPassword(baseUrl, { username, password, totp? })`、`connectErrorKey(err, 'pair' | 'login')`、`needsTotp`；`routes.*` 路径与 `app/` 目录一致；语言包新增的 `common.loading`、`connect.modeLabel`、`overview.live*` 已写入任务 8 的两个语言包，且 `connect.modeCode`/`modePassword` 改为「Use a pairing code / Use a password」，避免与输入框标签「Pairing code / Password」同名导致无障碍名称重复。

**已修正的问题**：

- 卡片按下时原本用透明度反馈，与 `expo-glass-effect` 的「父元素不透明度不得小于 1」冲突，改为缩放。
- 深链冷启动可能在存储读完之前就完成配对，随后的持久化恢复会覆盖新加的服务端；`defaultConnectDeps.addHub` 先 `whenHubsHydrated()`。
- 无障碍：静态 `ListRow` 带可交互的 `trailing` 时不再整体合并为一个元素，避免开关等控件被读屏跳过。
- 图标字形（⚠、ℹ、‼、✓、✕、›）在源码中一律写成 `\uXXXX` 转义（警告类字形后加 U+FE0E 文本样式选择符），避免不可见字符和表情样式。
- 与已完成的第 4 期计划 1 对齐：任务 0 Step 2 的表、任务 3 的手机结构别名（`MobileSessionBody` 等）与类型测试、任务 4 用生成的请求体类型约束 `pairComplete`/`mobileLogin`、任务 13 的配对码改为 8 位数字、`connectErrorKey` 为 `invalid_pair_code`、`too_many_devices`（两种模式）、`password_login_disabled`（登录模式）各给专门文案（语言包新增 `errors.tooManyDevices`、`errors.passwordLoginDisabled`），测试夹具按 `MobileSession` 的真实字段（`device_id`、32 位十六进制 `hub.id`、`push_available`）改写。
