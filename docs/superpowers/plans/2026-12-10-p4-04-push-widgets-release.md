# 推送、小组件、实时活动、检查更新、关于与联系、构建发布、文档与隐私政策（第 4 期计划 4/4）Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 在计划 2、3 完成的 App 上补齐推送（原生 APNs/FCM 令牌注册到各服务端、通知分类与「确认」操作、点击跳转）、三种桌面小组件与严重告警的实时活动/常驻通知、应用内检查更新（Ed25519 验签后才提供 APK）、「关于」页与联系作者、两种渠道的构建与 GitHub 发布流水线、Maestro 冒烟、官网「手机 App」文档与隐私政策，以及维护者前置条件清单。

**Architecture:** 新代码都是 `mobile/src` 下的小模块，逻辑写成依赖注入的纯函数，原生模块只在每个功能的一个 `default*Deps` 对象里接触，Jest 用 `jest.setup.ts` 里的替身。推送：`src/push` 负责能力判定、权限、令牌与 `PUT /api/v1/mobile/push`、通知渠道与分类、点击与「确认」；小组件：App 用小组件令牌拉 `GET /api/v1/mobile/summary`，把本地化好的 props 交给 `expo-widgets`（小组件自身不能联网，见「已核对的库事实」），触发点是前台、收到推送和 `expo-background-task` 的周期任务；平台差异只在 `src/widgets/registry.{ios,android}.ts` 两个文件里。检查更新只发一次 GitHub API 请求，安卓 `direct` 先验 `SHA256SUMS.sig` 再提供下载，下载后核对 SHA-256 才调起系统安装器。发布由 `release.yml` 调用新的可复用工作流 `mobile.yml` 构建 APK 与未签名 IPA，把它们的校验和并入 `SHA256SUMS` 后用 `relsign` 重新签名再上传。

**Tech Stack:** Expo SDK 58（React Native 0.88.2）、`expo-notifications`、`expo-widgets` + `@expo/ui`、`expo-background-task` + `expo-task-manager`、`expo-application`、`expo-crypto`、`expo-file-system`、`expo-intent-launcher`、`expo-clipboard`、`@noble/ed25519` 3 + `@noble/hashes` 2、Jest 30 + React Native Testing Library 14、Maestro 2.13、GitHub Actions、Go 1.26（只用于共享版本比较向量与发布签名）、VitePress（官网）。

## Global Constraints

- 仓库 `tsix2019/omniviewplus`；许可证 Apache-2.0；联系邮箱 `tsix2019@gmail.com`，Go 里只在 `proto/meta/meta.go` 定义，App 里只经生成的 `src/config/meta.ts` 引用。
- 包名：iOS `com.tsix2019.omniviewplus`，安卓 `com.tsix2019.omniviewplus`。
- 构建渠道：`OVP_CHANNEL`（`direct` 默认 | `store`）经 `app.config.ts` 写入 `extra.channel`，运行时只读；`src/config/features.ts` 是功能开关的**唯一来源**，界面代码只读 `features.*`，不直接判断渠道。
- `direct` 的安卓清单声明 `REQUEST_INSTALL_PACKAGES`，`store` 不声明；`store` 渠道没有应用内更新入口、没有赞助链接（验收 6）。**本期只发布 `direct`**。
- 需要开发构建（`expo prebuild` + 原生构建），不支持 Expo Go；**不依赖 Expo 账号或 EAS 云构建**：CI 直接用 Gradle 与 xcodebuild。
- 不假设有 Apple 开发者账号：所有自动化步骤用安卓构建与 iOS 模拟器/未签名构建完成；**需要 Mac** 的步骤单独标出，没有 Mac 时跳过。
- 推送取**原生** APNs/FCM 令牌，不使用 Expo 推送服务，不得上报 `ExponentPushToken[…]`。
- 检查更新：只请求 `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest`，请求头只有 `Accept` 与 `User-Agent: OmniViewPlus`，不带任何设备或用户信息；镜像前缀只作用于下载地址；预发布版本不提示。
- 下载的 APK 必须：`SHA256SUMS.sig` 用内置 Ed25519 公钥（与服务端 `internal/ghrelease/pubkey.go` 相同）验签通过 → APK 列在 `SHA256SUMS` 中 → SHA-256 一致；任何一步失败都删除文件并报错，不提供「仍然安装」。
- 「联系作者」：收件人 `tsix2019@gmail.com`，主题 `[OmniViewPlus App] `，正文只含 App 版本、渠道、系统与版本、设备型号；**不含服务端地址、令牌或任何监控数据**（验收 7）。
- 发布物命名：`OmniViewPlus_<version>_android.apk`、`OmniViewPlus_<version>_ios_unsigned.ipa`（`<version>` 不带 `v`）；App 版本号等于发布版本；安卓 `versionCode = 主*10000 + 次*100 + 修订`。
- 代码标识符、注释、提交信息用英文；界面文案中英双语、全部走语言包（键 `<区域>.<名称>`，两段 lowerCamelCase），源码中不出现中文；中文文档页用中文。
- 提交规范：约定式提交（`feat:`、`fix:`、`docs:`、`test:`、`ci:`、`build:`、`chore:`）。
- 所有命令默认在 `mobile/` 目录下执行；`git`、`go`、`site/` 与工作流相关命令在仓库根目录执行（步骤里会写明）。
- 测试文件放在被测模块旁的 `__tests__/`；路由文件（`app/`）只转出 `src/screens/` 里的组件。

**本计划新增的固定版本（2026-12-10 从 npm 与 Expo SDK 58 的 `bundledNativeModules.json` 核对）**

| 包 | 版本 | 包 | 版本 |
|---|---|---|---|
| `expo-notifications` | `~58.1.11` | `expo-widgets` | `~58.0.32` |
| `@expo/ui` | `~58.1.1` | `expo-background-task` | `~58.0.14` |
| `expo-task-manager` | `~58.0.15` | `expo-application` | `~58.1.2` |
| `expo-crypto` | `~58.0.9` | `expo-file-system` | `~58.0.17` |
| `expo-intent-launcher` | `~58.0.3` | `expo-clipboard` | `~58.0.4` |
| `@noble/ed25519` | `3.3.0` | `@noble/hashes` | `2.5.0` |
| Maestro CLI | `2.13.0` | Xcode（CI 运行器标签 `xcode-27`） | 27.x |
| `actions/checkout` | `@v7` | `actions/setup-node` | `@v7` |
| `actions/setup-java` | `@v6` | `pnpm/action-setup` | `@v6` |
| `actions/setup-go` | `@v7` | `android-actions/setup-android` | `@v4` |
| `reactivecircus/android-emulator-runner` | `@v2` | `actions/upload-artifact` | `@v7` |
| `actions/download-artifact` | `@v7`（任务 0 核对） | | |

**已核对的库事实（实现时不要凭记忆改写）**

| 事实 | 来源 |
|---|---|
| SDK 58 的 `bundledNativeModules.json` 含 `@expo/ui ~58.1.1`、`expo-widgets ~58.0.32`、`expo-notifications ~58.1.11`、`expo-background-task ~58.0.14`、`expo-task-manager ~58.0.15`、`expo-application ~58.1.2`、`expo-crypto ~58.0.9`、`expo-file-system ~58.0.17`、`expo-intent-launcher ~58.0.3`、`expo-clipboard ~58.0.4` | https://raw.githubusercontent.com/expo/expo/sdk-58/packages/expo/bundledNativeModules.json |
| `getDevicePushTokenAsync()` → `{ type: 'ios' \| 'android', data }`，`data` 是原生 APNs/FCM 令牌；`addPushTokenListener(listener)`；`getPermissionsAsync()`/`requestPermissionsAsync({ ios: { allowAlert, allowBadge, allowSound } })` 返回 `{ status, granted, canAskAgain, ios?: { status } }`；安卓 13+ 必须先 `setNotificationChannelAsync` 再请求令牌，权限弹窗才会出现 | https://docs.expo.dev/versions/v58.0.0/sdk/notifications/ |
| 安卓没有配置 `android.googleServicesFile` 时 prebuild 不失败，`getDevicePushTokenAsync` 以 “Unable to get Firebase Messaging instance” 拒绝；配置了但文件不存在时 prebuild 报 `Cannot copy google-services.json` | sdk-58 `packages/@expo/config-plugins/src/android/GoogleServices.ts`、`packages/expo-notifications/android/.../PushTokenModule.kt` |
| `expo-notifications` 插件选项：`icon`、`color`、`defaultChannel`、`sounds`、`mode`（`development` 默认 \| `production`，写入 `aps-environment`）、`enableRemoteNotifications`（默认 `true`，`false` 时不写 `aps-environment`）、`enableBackgroundRemoteNotifications` | sdk-58 `packages/expo-notifications/plugin/src/withNotifications.ts` |
| `Application.getIosPushNotificationServiceEnvironmentAsync()` → `'development' \| 'production' \| null`，读取内嵌描述文件的 `aps-environment`，没有描述文件（模拟器、免费签名不含推送）时为 `null` | https://docs.expo.dev/versions/v58.0.0/sdk/application/ |
| `setNotificationCategoryAsync(identifier, actions, options?)`；动作 `{ identifier, buttonTitle, options: { opensAppToForeground, isDestructive, isAuthenticationRequired } }`；分类 ID 不要含 `:` 或 `-` | 同上 notifications 文档 |
| 远程通知的触发器 `{ type: 'push', payload?: Record<string, unknown> /* iOS：完整 userInfo */, remoteMessage?: FirebaseRemoteMessage /* 安卓，含 data: Record<string,string> */ }`；iOS 的 `content.data` 只取 `userInfo.body`，与 `aps` 平级的自定义键要从 `trigger.payload` 读 | sdk-58 `packages/expo-notifications/src/Notifications.types.ts`、`ios/.../NotificationRecords.swift` |
| `NotificationContentInput` 有 `sticky`、`autoDismiss`、`categoryIdentifier`、`interruptionLevel`；`trigger: { channelId }`（`ChannelAwareTriggerInput`）表示立即发出并指定安卓渠道；`dismissNotificationAsync(identifier)` | 同上 `Notifications.types.ts`、notifications 文档 |
| `addNotificationResponseReceivedListener`、`getLastNotificationResponseAsync()`、`clearLastNotificationResponseAsync()`；`DEFAULT_ACTION_IDENTIFIER = 'expo.modules.notifications.actions.DEFAULT'`；`setNotificationHandler({ handleNotification: async () => ({ shouldShowBanner, shouldShowList, shouldPlaySound, shouldSetBadge }) })` | notifications 文档 |
| FCM「通知消息」在后台由系统直接显示，`onMessageReceived` 不被调用，所以安卓后台通知**没有**分类按钮 | https://firebase.google.com/docs/cloud-messaging/android/receive |
| `expo-widgets`：`createWidget(name, component, initialProps?)` 返回带 `updateSnapshot(props)`、`reload()`（两端）与 `updateTimeline`、`getTimeline`（仅 iOS）的对象；组件首行必须是 `'widget'` 指令，只能渲染 `@expo/ui/swift-ui`（iOS）或 `@expo/ui/jetpack-compose`（安卓）组件，**不能用 Hook、不能异步、不能联网、不能引用组件函数外声明的值**；iOS 17+ 根视图必须带 `containerBackground(color, 'widget')`；`createLiveActivity(name, layout)` → `start(props, url?)`、`getInstances()`，实例 `update(props)`、`end(policy, props?, contentDate?)`；插件选项 `groupIdentifier`、`enablePushNotifications`、`enableAndroid`、`widgets[].{name, displayName, description, ios.supportedFamilies, ios.initialLayout, android.{targetCellWidth, targetCellHeight, initialLayout} \| null}`；实时活动**不**写进 `widgets[]` | https://docs.expo.dev/versions/latest/sdk/widgets/（源：https://raw.githubusercontent.com/expo/expo/main/docs/pages/versions/v58.0.0/sdk/widgets.mdx） |
| 安卓小组件支持的 Compose 组件：`Box`、`Column`、`Row`、`Spacer`、`Text` 等；修饰符只有 `background`、`cornerRadius`、`fillMaxHeight`、`fillMaxSize`、`fillMaxWidth`、`height`、`padding`、`paddingAll`、`size`、`width`、`wrapContentHeight`、`wrapContentWidth`；`Text` 属性 `color`、`maxLines`、`style: { fontSize, fontWeight, typography }` | 同上；https://docs.expo.dev/versions/latest/sdk/ui/jetpack-compose/text/ |
| SwiftUI：`VStack`/`HStack` 有 `alignment`（`leading`/`center`/`trailing`）、`spacing`；`Spacer`；`Text` 的 `date` + `dateStyle`（`'timer'` 等）；修饰符 `font({ size, weight })`、`foregroundStyle(color)`、`padding({ all })`、`lineLimit(n)` | https://docs.expo.dev/versions/latest/sdk/ui/swift-ui/text/、sdk-58 `packages/expo-ui/src/swift-ui/VStack/index.tsx` |
| `expo-background-task`：`registerTaskAsync(name, { minimumInterval /* 分钟，最小 15 */ })`、`unregisterTaskAsync`、`getStatusAsync()`、`BackgroundTaskResult.Success/Failed`、`BackgroundTaskStatus.Available/Restricted`；任务须先 `TaskManager.defineTask`；iOS 模拟器不支持；包内有 `app.plugin.js` | sdk-58 `packages/expo-background-task/src/BackgroundTask.ts`、`BackgroundTask.types.ts`；https://docs.expo.dev/versions/latest/sdk/background-task/ |
| WidgetKit 每天约 40–70 次刷新预算，App 在前台时的刷新不计入；安卓 `updatePeriodMillis` 最短 30 分钟，WorkManager 周期任务最短 15 分钟 | https://developer.apple.com/documentation/widgetkit/keeping-a-widget-up-to-date 、https://developer.android.com/reference/android/appwidget/AppWidgetProviderInfo#updatePeriodMillis 、https://developer.android.com/reference/androidx/work/PeriodicWorkRequest |
| `expo-crypto`：`digest(CryptoDigestAlgorithm.SHA256, data: BufferSource): Promise<ArrayBuffer>` | https://docs.expo.dev/versions/latest/sdk/crypto/ |
| `expo-file-system`：`File.downloadFileAsync(url, destination: File \| Directory, { idempotent?, headers? })`（非 2xx 拒绝且不建文件）、`new File(Paths.cache, name)`、`file.bytes()`、`file.delete()`、`file.exists`、`file.contentUri`（仅安卓，可交给外部 App） | https://docs.expo.dev/versions/latest/sdk/filesystem/ |
| `expo-intent-launcher`：`startActivityAsync(action, { data, type, flags })`；没有 `VIEW` 常量，直接传 `'android.intent.action.VIEW'`；`ActivityAction.MANAGE_UNKNOWN_APP_SOURCES`；`FLAG_GRANT_READ_URI_PERMISSION = 1` | https://docs.expo.dev/versions/latest/sdk/intent-launcher/ 、https://developer.android.com/reference/android/content/Intent |
| `REQUEST_INSTALL_PACKAGES` 未获用户授权时，系统安装器自己弹出跳转设置的对话框 | https://developer.android.com/reference/android/content/pm/PackageManager#canRequestPackageInstalls() |
| `@noble/ed25519` 3.3.0（ESM，无依赖）：`verify(sig, msg, pub)` 同步，入参都是 `Uint8Array`；v3 必须设置 `ed.hashes.sha512`（同步）与 `ed.hashes.sha512Async`，否则抛 `hashes.sha512 not set`；验签不需要随机数 | https://github.com/paulmillr/noble-ed25519（README「React Native」「v2 to v3」节）、https://registry.npmjs.org/@noble/ed25519/latest |
| `@noble/hashes` 2.5.0 只有 ESM，导入路径必须带 `.js`：`import { sha256, sha512 } from '@noble/hashes/sha2.js'` | https://github.com/paulmillr/noble-hashes 、https://registry.npmjs.org/@noble/hashes/latest |
| `jest-expo` 58 的默认 `transformIgnorePatterns` 不含 `@noble`，需要在工程的 Jest 配置里加上 | https://raw.githubusercontent.com/expo/expo/sdk-58/packages/jest-expo/jest-preset.js 、https://docs.expo.dev/develop/unit-testing/ |
| `eas build --local` 也要求 Expo 账号登录，所以不用；无账号的路径是 `expo prebuild` + Gradle/Xcode | https://docs.expo.dev/build-reference/local-builds/ 、https://docs.expo.dev/guides/local-app-production/ |
| SDK 58 模板的 `android/app/build.gradle`：`signingConfigs { debug { … } }`，`release` 构建类型里是 `// see https://reactnative.dev/docs/signed-apk-android.` 下一行 `signingConfig signingConfigs.debug` | https://raw.githubusercontent.com/expo/expo/sdk-58/templates/expo-template-bare-minimum/android/app/build.gradle |
| 安卓 `versionCode` 最大 2100000000 | https://developer.android.com/studio/publish/versioning |
| GitHub 托管 macOS 运行器：`xcode-27` 标签提供 Xcode 27.0–27.2 与 iOS 27 SDK | https://github.com/actions/runner-images （`images/macos/xcode-27-arm64-Readme.md`） |
| `android-emulator-runner` 输入：`api-level`、`target`、`arch`、`script`、`disable-animations`；ubuntu 运行器需要先开 KVM 权限 | https://github.com/ReactiveCircus/android-emulator-runner |
| Maestro 2.13.0：安装 `export MAESTRO_VERSION=2.13.0; curl -fsSL "https://get.maestro.mobile.dev" \| bash`，装到 `$HOME/.maestro/bin`，需要 Java 17；流程文件 `appId:` + `---` + 命令；`launchApp: { clearState: true }`、`tapOn`、`inputText`、`assertVisible`、`extendedWaitUntil`；`maestro test -e KEY=value` 用 `${KEY}` 读取；React Native 的 `testID` 对应选择器 `id` | https://github.com/mobile-dev-inc/maestro/releases 、https://docs.maestro.dev/maestro-cli/how-to-install-maestro-cli 、https://docs.maestro.dev/platform-support/react-native |
| Apple 免费开发者（Personal Team）不能使用 Push Notifications 能力；官方能力表把 App Groups 列为可用，但社区报告免费团队签名时 App Groups 失败，**未验证**，由任务 16 实测 | https://developer.apple.com/help/account/reference/supported-capabilities-ios 、https://developer.apple.com/forums/thread/718388 |
| 实时活动的远程启动需要 `apns-push-type: liveactivity`、主题 `<bundle id>.push-type.liveactivity` 与 App 上报的 push-to-start 令牌 | https://developer.apple.com/documentation/activitykit/starting-and-updating-live-activities-with-activitykit-push-notifications |

**与服务端计划（第 4 期计划 1）的约定**（取自该计划「给 App 计划的接口摘要」与「规格澄清」16，必须逐字使用）：

| 项 | 值 |
|---|---|
| 推送注册 | `PUT /api/v1/mobile/push`，请求 `MobilePushRequest {provider: ""\|apns\|fcm, token, env: ""\|production\|sandbox, min_severity: info\|warning\|critical, privacy: full\|generic}`，`token` 为空即注销；响应 `MobilePushStatus {registered, push_available}`；只认手机令牌 |
| 摘要 | `GET /api/v1/mobile/summary?devices=1,2`（最多 4 个），手机令牌或小组件令牌；`MobileSummary {at, hub_name, counts{online, offline, firing, probes_down}, devices[{id, name, online, cpu\|null, mem\|null, disk_max\|null}], top_alert{id, severity, title, fired_at}\|null}`；令牌失效 401 `unauthorized` |
| 告警确认 | `POST /api/v1/alerts/{id}/ack`（第 1 期，operator 及以上） |
| 推送数据 | `alert_id`（字符串；测试与安全事件没有）、`hub`（32 位十六进制，等于配对时的 `hub.id`，即 `HubRecord.instanceId`）、`event`（`fired`、`resolved`、`repeat`、`escalated`、`test`、`security`）；FCM 另有 `data.severity` |
| iOS 载荷 | `aps.alert.{title, body}`，`aps.interruption-level`（`critical → time-sensitive`、`warning → active`、`info → passive`），`aps.thread-id = <hub id>`，`aps.category = "OVP_ALERT_FIRED"`（仅 `fired` 且有告警 ID），`alert_id`、`hub`、`event` 与 `aps` 平级 |
| 安卓载荷 | FCM 通知消息，`android.notification.channel_id` 为 `ovp_critical`（critical）或 `ovp_alerts`（其余），`collapse_key`/`tag` 为 `alert-<id>` |
| 时效通知 | 严重告警用 Time Sensitive Notifications（`com.apple.developer.usernotifications.time-sensitive`），不申请 Critical Alerts |
| 中继未配置 | `push_available: false`，App 提示改用 ntfy、Bark |
| 实时活动 | 服务端与中继**未实现** `liveactivity` 推送（该计划规格澄清 14），归本计划处理，见本计划「规格澄清」1 |

**与 App 页面计划（第 4 期计划 3）的约定**（取自该计划「给计划 4 的接口摘要」，必须逐字使用）：

| 项 | 名字 |
|---|---|
| 设置页扩展点 | `src/screens/settings/NotificationsRow.tsx`（具名 `NotificationsRow()`）、`src/screens/settings/NotificationsScreen.tsx`（默认导出）、`src/screens/settings/AboutRow.tsx`（具名 `AboutRow(): ReactElement \| null`）——本计划整文件替换这三个占位；`SettingsScreen.tsx` 不改 |
| 设置栈 | `app/(tabs)/settings/_layout.tsx` 已有 `index`（`tabs.settings`）、`hubs`（`hubs.title`）、`notifications`（`settings.notifications`）、`status-pages`（`statusPages.title`）；整文件替换时保留这四个 |
| 路由 | `@/navigation/links`：`screenRoutes.notifications = '/settings/notifications'`、`screenRoutes.about = '/settings/about'`、`alertHref(id): string`、`hubForInstance(state: Pick<HubsState, 'hubs'>, instanceId: string): HubRecord \| null`、`openAlertFromPush(instanceId, alertId): boolean`、`openDeviceFromPush(instanceId, deviceId): boolean`；`@/navigation/routes` 的 `routes.alerts` |
| 告警确认 | `ackAlert(api, id): Promise<Alert>`（`@/data/fetchers`）、`patchAlertCaches(queryClient, hubId, alert)`（`@/data/alerts`）、`canAck(role): boolean`（`@/data/alertsModel`） |
| 设备列表 | `useOverview()`（`@/data/overview`，当前服务端，`data.devices[].{id, name}`） |
| 组件 | `Section({ title, children, testID? })`（`@/components/Section`） |
| 偏好 | `usePrefs` 现有 `themeMode`、`language`、`biometricLock`；新增字段要整文件替换 `src/stores/prefs.ts`，同时改 `partialize`、`__resetPrefsForTests()` 与 `src/stores/__tests__/prefs.test.ts` |
| 前台 | 计划 3 已把 TanStack `focusManager` 接到 `AppState`；本计划另订阅 `AppState`，**不得**调用 `focusManager.setEventListener` |
| 令牌 | 生物识别是 App 层锁屏（`LockGate`），令牌没有 `requireAuthentication`，后台推送与小组件代码可以读取 |
| Maestro 标识 | `device-card-<id>`、`alert-row-<id>`、`freshness-banner`、`lock-gate`；设备详情页英文文案 `Open in the web panel` |
| 语言包 | 本计划只用自己的区域；计划 3 的 `settings.notificationsSoon*` 三个占位键随占位页一起删除 |
| 列表 | 列表接口最后一页 `next_cursor: null` |

---

## 文件结构

路径相对 `mobile/`，除非写明「仓库根」。「任务」列是创建或修改它的任务。

| 文件 | 职责 | 任务 |
|---|---|---|
| `package.json` | 新依赖、脚本 `check:meta`、`gen:meta`、`test:scripts`、Jest 的 `transformIgnorePatterns`（修改） | 1、2 |
| `app.config.ts` | 版本号与 `versionCode`、推送/小组件/后台任务插件、FCM 与免费签名开关、发布签名插件（整文件替换） | 1 |
| `plugins/withReleaseSigning.js` | 配置插件：按环境变量给安卓 release 构建加签名配置 | 1 |
| `jest.setup.ts` | 追加新原生模块的测试替身（修改：末尾追加） | 1 |
| `src/config/__tests__/nativeConfig.test.ts`、`plugins/__tests__/withReleaseSigning.test.js` | 上面两项的测试 | 1 |
| `scripts/gen-meta.mjs`、`scripts/gen-meta.test.mjs` | 由 `proto/meta/meta.go` 与 `internal/ghrelease/pubkey.go` 生成 `src/config/meta.ts`，`--check` 校验 | 2 |
| `src/config/meta.ts` | 生成的项目元信息与发布公钥（入库） | 2 |
| `src/config/links.ts` | 官网页面地址、商店地址（空）、赞助链接（空表） | 2 |
| 仓库根 `internal/semver/testdata/vectors.json`、`internal/semver/vectors_test.go` | Go 与 App 共用的版本比较向量 | 3 |
| `src/update/semver.ts` | 语义化版本比较（与 `internal/semver` 同规则） | 3 |
| `src/update/base64.ts`、`src/update/verify.ts` | Base64 解码、`SHA256SUMS` 解析、Ed25519 验签、摘要比对 | 4 |
| `src/update/release.ts` | GitHub 最新发布的请求与解析、镜像地址 | 4 |
| `src/stores/prefs.ts`、`src/stores/__tests__/prefs.test.ts` | 本计划的全部用户偏好（推送、检查更新、小组件设备）加进 `usePrefs`（整文件替换） | 5 |
| `src/update/store.ts` | 上次检查更新的结果（偏好在 `usePrefs`） | 5 |
| `src/update/check.ts`、`src/update/install.ts`、`src/update/useUpdater.ts` | 检查流程、安卓下载校验安装、页面用的 Hook | 5 |
| `src/stores/whenHydrated.ts` | 等任意持久化 store 读完 | 6 |
| `src/push/capability.ts`、`src/push/store.ts`、`src/push/nativeToken.ts`、`src/push/register.ts` | 推送能力判定、每个服务端的注册结果、原生令牌、注册与注销 | 6 |
| `src/push/constants.ts`、`src/push/setup.ts`、`src/push/payload.ts`、`src/push/response.ts` | 渠道与分类、前台展示、载荷解析、点击与「确认」 | 7 |
| `src/screens/OpenAlertScreen.tsx`、`app/open-alert.tsx` | 深链 `ovp://open-alert?hub=&alert=`：切换服务端并打开告警 | 7 |
| `src/widgets/types.ts`、`src/widgets/summary.ts`、`src/widgets/props.ts`、`src/widgets/labels.ts`、`src/widgets/refresh.ts`、`src/widgets/backgroundTask.ts`、`src/widgets/registry.ts` | 小组件数据、props、刷新与周期任务；平台无关的空注册表 | 8 |
| `src/widgets/ios/StatusWidget.tsx`、`DevicesWidget.tsx`、`AlertWidget.tsx`、`AlertActivity.tsx` | iOS 小组件与实时活动布局（SwiftUI） | 9 |
| `src/widgets/android/StatusWidget.tsx`、`DevicesWidget.tsx`、`AlertWidget.tsx` | 安卓小组件布局（Compose） | 9 |
| `src/widgets/registry.ios.ts`、`src/widgets/registry.android.ts` | 平台注册表：小组件句柄与「严重告警常驻」实现 | 9 |
| `src/services/register.ts`、`src/services/AppServices.tsx` | 模块级注册（通知处理器、后台任务）与运行期装配 | 10 |
| `app/_layout.tsx` | 根布局加载服务（修改） | 10 |
| `src/screens/settings/NotificationsRow.tsx`、`src/screens/settings/NotificationsScreen.tsx` | 计划 3 的两个扩展点：设置页的通知入口与通知设置页（整文件替换占位） | 11 |
| `src/screens/settings/WidgetSettingsScreen.tsx`、`app/(tabs)/settings/widgets.tsx` | 小组件设置（选设备） | 11 |
| `app/(tabs)/settings/_layout.tsx` | 设置栈：保留计划 3 的四个 `Stack.Screen`，任务 11 加 `widgets`、任务 12 加 `about`（整文件替换） | 11、12 |
| `src/about/contact.ts`、`src/about/links.ts` | 联系作者邮件、外链打开 | 12 |
| `src/screens/about/AboutScreen.tsx`、`app/(tabs)/settings/about.tsx`、`src/screens/settings/AboutRow.tsx` | 关于页及计划 3 的「关于」入口扩展点（整文件替换） | 12 |
| `src/i18n/en.json`、`src/i18n/zh-CN.json` | 新区域 `push`、`notifications`、`widgets`、`widget`、`update`、`about`（修改：追加顶层对象） | 6、7、8、11、12 |
| `maestro/smoke.yaml`、`scripts/e2e-hub.sh`、`scripts/e2e-android.sh` | Maestro 冒烟与它用的服务端、设备、模拟器脚本 | 13 |
| 仓库根 `.github/workflows/mobile.yml` | PR 检查、两种渠道构建、Maestro、发布构建（可复用） | 14 |
| 仓库根 `.github/workflows/release.yml` | 调用 `mobile.yml`，并入校验和、重签、上传（修改） | 14 |
| 仓库根 `site/guide/mobile-app.md`、`site/zh/guide/mobile-app.md`、`site/privacy.md`、`site/zh/privacy.md`、`site/.vitepress/locales/en.ts`、`zh.ts`（修改） | 官网「手机 App」与隐私政策 | 15 |
| 仓库根 `PRIVACY.md` | 隐私政策 | 15 |
| 仓库根 `docs/maintainers/mobile.md` | 维护者前置条件与发布前实机验收清单 | 16 |

---

### Task 0: 复核前提

本任务不写产品代码。逐项确认依赖的文件与名字，结果填进文末「接缝记录」表的「实际」列。**任何一项与期望不符都停下来报告**，不要自行改名。

**Files:**
- Modify: 本计划文件末尾的「接缝记录」表（只填「实际」列）

**Interfaces:**
- Consumes: 第 4 期计划 1–3 已合并；第 1 期计划 1、7、8 已合并。
- Produces: 填好的「接缝记录」（S1–S16），后续任务按「实际」列执行。

- [ ] **Step 1: 计划 2（App 基础）的符号**

在 `mobile/` 下运行：

```bash
grep -n "export const features\|export function featuresFor\|export const channel" src/config/features.ts
grep -n "export function resolveChannel" app.config.ts
grep -n "export function apiForHub\|export function useApi\|export function publicApi" src/api/session.ts
grep -n "export function hubQueryKey\|export const queryClient" src/api/query.ts
grep -n "export function createApiClient\|post<T>(path" src/api/client.ts
grep -n "export function getHubTokens\|export const useHubs\|instanceId: string | null\|signedOut: boolean" src/stores/hubs.ts
grep -n "export function whenHubsHydrated" src/connect/actions.ts
grep -n "export function useStackScreenOptions" src/navigation/stackColors.ts
grep -n "export function renderWithProviders" src/test/render.tsx
grep -n "export function apiErrorKey" src/api/errorKey.ts
grep -n "export function applyLanguage\|export function resolveLanguage" src/i18n/index.ts
grep -n "Banner\|ListRow\|SegmentedControl\|TextField\|Button\|Screen\|AppText\|Card" src/ui/index.ts
```

Expected: 每条命令至少一行输出。`HubRecord.instanceId` 是推送 `data.hub` 的对照字段，缺了停下。

- [ ] **Step 2: 计划 3（App 页面）的设置页、告警详情与关于入口**

```bash
ls app/\(tabs\)/settings/ app/alert/
grep -n "Stack.Screen" app/\(tabs\)/settings/_layout.tsx
cat app/\(tabs\)/settings/notifications.tsx
grep -n "export function NotificationsRow\|export function AboutRow\|export default function NotificationsScreen" src/screens/settings/*.tsx
grep -n "export const screenRoutes\|about: '/settings/about'\|export function hubForInstance\|export function openAlertFromPush\|export function alertHref" src/navigation/links.ts
grep -n "export const ackAlert" src/data/fetchers.ts
grep -n "export function patchAlertCaches" src/data/alerts.ts
grep -n "export function canAck" src/data/alertsModel.ts
grep -n "export function useOverview" src/data/overview.ts
grep -n "export function Section" src/components/Section.tsx
grep -n "biometricLock\|partialize" src/stores/prefs.ts
grep -n '"openInPanel": "Open in the web panel"\|"notificationsSoon' src/i18n/en.json
grep -rn 'testID={`device-card-' src/screens | head -2
cat app/_layout.tsx
```

Expected 与记录：
- S1：`settings/` 下有 `_layout.tsx`、`index.tsx`、`hubs.tsx`、`notifications.tsx`（内容 `export { default } from '@/screens/settings/NotificationsScreen';`）、`status-pages.tsx`，没有 `about.tsx`、`widgets.tsx`；`app/alert/[id].tsx` 存在（通知点击的目标，不存在就停下）。
- S2：设置栈恰好有 `index`、`hubs`、`notifications`、`status-pages` 四个 `Stack.Screen`（任务 11、12 整文件替换时保留它们；多出别的就一并保留并记下）。
- S3：三个扩展点、`screenRoutes`（含 `about`）、`hubForInstance`、`openAlertFromPush`、`alertHref`、`ackAlert`、`patchAlertCaches`、`canAck`、`useOverview`、`Section` 都能找到。
- S4：`prefs.ts` 有 `biometricLock` 与 `partialize`（任务 5 整文件替换，内容以计划 3 版本为底）；语言包有 `"openInPanel": "Open in the web panel"` 与三个 `notificationsSoon*` 键；总览卡片 `testID` 为 `` `device-card-${…}` ``。
- S5：`app/_layout.tsx` 当前的完整内容（计划 3 已加 `LockGate`；任务 10 在其上加两行导入与一个元素）。

- [ ] **Step 3: 服务端接口与推送约定**

在仓库根目录：

```bash
grep -n "/api/v1/mobile/push:\|/api/v1/mobile/summary:\|/api/v1/alerts/{id}/ack:" proto/openapi.yaml
grep -n "MobilePushRequest:\|MobilePushStatus:\|MobileSummary:\|MobileSummaryAlert:\|push_available" proto/openapi.yaml | head
grep -rn "OVP_ALERT_FIRED\|ovp_critical\|ovp_alerts\|time-sensitive" relay/ | head
grep -n "MobileSummary\|MobilePushStatus" mobile/src/api/schema.d.ts | head -4
```

Expected：三条路由都在；四个结构都在；中继代码里能找到 `OVP_ALERT_FIRED`、`ovp_critical`、`ovp_alerts`、`time-sensitive`（S6）；`mobile/src/api/schema.d.ts` 已含 `MobileSummary`（否则先在 `mobile/` 下 `pnpm gen:api`）。

- [ ] **Step 4: 第 1 期的发布与签名**

```bash
grep -n "const PublicKeyBase64" internal/ghrelease/pubkey.go
sed -n '/^const (/,/^)/p' proto/meta/meta.go
grep -n "func TestCompare\|func TestValid" internal/semver/semver_test.go
ls internal/semver/testdata 2>/dev/null
grep -n "wc -l\|relsign\|jobs:\|  release:\|needs:" .github/workflows/release.yml
go run ./internal/ghrelease/cmd/relsign 2>&1 | head -5
```

Expected 与记录：
- S7：`pubkey.go` 有一行 `const PublicKeyBase64 = "…"`。
- S8：`meta.go` 的常量块含 `Name`、`Repo`、`RepoURL`、`IssuesURL`、`SiteURL`、`ContactEmail`、`License`（第 1 期计划 1 的原文）。
- S9：`internal/semver/testdata` 不存在（任务 3 新建）。
- S10：`release.yml` 只有一个 job `release`，最后一步 `Verify the published signature` 里有 `test "$(wc -l < published/SHA256SUMS)" -eq N`；**记下 N**（第 1 期为 17，第 3 期可能改过）。
- S11：`relsign` 用法里有 `sign -in FILE -out FILE`。

- [ ] **Step 5: 官网**

```bash
grep -n "text: 'Using OmniViewPlus'\|text: '使用'" site/.vitepress/locales/en.ts site/.vitepress/locales/zh.ts
ls site/guide site/zh/guide
cd site && node scripts/check-docs.mjs; cd ..
```

Expected：S12：两种语言的侧边栏都有该分组；`check-docs` 输出 `check-docs: OK`。`site/guide/mobile-app.md`、`site/privacy.md` 不存在。

- [ ] **Step 6: 包版本与 Actions 版本**

```bash
npm view expo-notifications@58.1.11 version
npm view expo-widgets@58.0.32 version
npm view @expo/ui@58.1.1 version
npm view @noble/ed25519@3.3.0 version
npm view @noble/hashes@2.5.0 version
gh api repos/actions/download-artifact/releases/latest --jq .tag_name
gh api repos/mobile-dev-inc/maestro/releases/latest --jq .tag_name
```

Expected：前五条依次输出 `58.1.11`、`58.0.32`、`58.1.1`、`3.3.0`、`2.5.0`；第六条以 `v7.` 开头（S13；若是 `v8.`，任务 14 里 `actions/download-artifact@v7` 改为输出的主版本）；第七条 `cli-2.13.0` 或更新（S14；更新也继续用 2.13.0）。

- [ ] **Step 7: 原生工具链**

```bash
java -version
adb --version
xcodebuild -version   # 需要 Mac；没有 Mac 时跳过并在 S15 记「无 Mac」
```

Expected：JDK 17；`adb` 可运行；有 Mac 时 Xcode 27.x（S15）。

- [ ] **Step 8: 记录并提交**

把 S1–S15 填入文末「接缝记录」。S16 写「Task 0 完成于 <日期>」。

```bash
git add docs/superpowers/plans/2026-12-10-p4-04-push-widgets-release.md
git commit -m "docs: record the seams checked before the mobile push and release plan"
```

---

### Task 1: 依赖、原生配置与测试替身

装上本计划的全部依赖；`app.config.ts` 加入版本号与 `versionCode`、推送、小组件、后台任务、发布签名插件，以及 FCM 与「免费签名」两个开关；`jest.setup.ts` 为新原生模块加替身。

**Files:**
- Modify: `mobile/package.json`（依赖由命令写入；`jest` 块整体替换）
- Modify: `mobile/app.config.ts`（整文件替换）
- Modify: `mobile/eslint.config.js`（整文件替换）
- Modify: `mobile/.gitignore`（末尾追加一行）
- Modify: `mobile/jest.setup.ts`（末尾追加）
- Create: `mobile/plugins/withReleaseSigning.js`
- Test: `mobile/src/config/__tests__/nativeConfig.test.ts`、`mobile/plugins/__tests__/withReleaseSigning.test.js`

**Interfaces:**
- Consumes: 计划 2 的 `app.config.ts`（默认导出 `({ config }: ConfigContext) => ExpoConfig`、具名导出 `resolveChannel`）及其测试 `appConfig.test.ts`、`channel.test.ts`（必须继续通过）；`jest.setup.ts` 已有的替身。
- Produces:
  - `app.config.ts` 新增具名导出 `versionCodeFor(version: string): number`、`googleServicesFile(env?: NodeJS.ProcessEnv): string | null`；常量 `WIDGET_NAMES = ['OvpStatus', 'OvpDevices', 'OvpAlert'] as const`。
  - 运行期可读：`Constants.expoConfig.extra.fcm: boolean`（安卓包是否带 FCM）、`extra.personalTeam: boolean`。
  - 构建期环境变量：`OVP_VERSION`、`OVP_CHANNEL`、`OVP_GOOGLE_SERVICES_FILE`（默认 `mobile/google-services.json`，存在才启用 FCM）、`OVP_IOS_PERSONAL_TEAM=1`（去掉推送与时效通知能力，供免费签名自行构建）、`OVP_APS_ENV=production`（写入 `aps-environment`）、`OVP_ANDROID_KEYSTORE`、`OVP_ANDROID_KEYSTORE_PASSWORD`、`OVP_ANDROID_KEY_ALIAS`、`OVP_ANDROID_KEY_PASSWORD`（release 签名）。
  - `plugins/withReleaseSigning.js`：默认导出配置插件，具名 `applyReleaseSigning(src: string): string`。
  - 测试替身（后续任务直接依赖）：`expo-notifications`、`expo-application`、`expo-widgets`、`@expo/ui/swift-ui`、`@expo/ui/swift-ui/modifiers`、`@expo/ui/jetpack-compose`、`@expo/ui/jetpack-compose/modifiers`、`expo-task-manager`、`expo-background-task`、`expo-crypto`（`digest` 用 Node 真实计算 SHA-256）、`expo-file-system`、`expo-intent-launcher`、`expo-clipboard`。

- [ ] **Step 1: 安装依赖**

```bash
npx expo install expo-notifications expo-widgets @expo/ui expo-background-task expo-task-manager expo-application expo-crypto expo-file-system expo-intent-launcher expo-clipboard
pnpm add @noble/ed25519@3.3.0 @noble/hashes@2.5.0
npx expo install --check
```

Expected：`package.json` 的 `dependencies` 多出这些行（版本即「本计划新增的固定版本」表）：

```json
    "@expo/ui": "~58.1.1",
    "@noble/ed25519": "3.3.0",
    "@noble/hashes": "2.5.0",
    "expo-application": "~58.1.2",
    "expo-background-task": "~58.0.14",
    "expo-clipboard": "~58.0.4",
    "expo-crypto": "~58.0.9",
    "expo-file-system": "~58.0.17",
    "expo-intent-launcher": "~58.0.3",
    "expo-notifications": "~58.1.11",
    "expo-task-manager": "~58.0.15",
    "expo-widgets": "~58.0.32",
```

最后一条输出 `Dependencies are up to date`。若它要求更新某个包，按给出的版本改那一行并在提交说明里记下。

- [ ] **Step 2: 替换 Jest 配置块**

把 `mobile/package.json` 里整个 `"jest": { … }` 块替换为（只新增 `transformIgnorePatterns`，其余与计划 2 相同）：

```json
  "jest": {
    "preset": "jest-expo",
    "setupFilesAfterEnv": [
      "<rootDir>/jest.setup.ts"
    ],
    "moduleNameMapper": {
      "^@/(.*)$": "<rootDir>/src/$1"
    },
    "transformIgnorePatterns": [
      "node_modules/(?!((jest-)?react-native|@react-native(-community)?|expo(nent)?|@expo(nent)?/.*|@expo-google-fonts/.*|react-navigation|@react-navigation/.*|@sentry/react-native|native-base|react-native-svg|@noble/.*))"
    ],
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
```

`@noble/*` 只发布 ESM，不加这一条 Jest 会报 `SyntaxError: Cannot use import statement outside a module`。

- [ ] **Step 3: 写失败的测试（原生配置）**

创建 `mobile/src/config/__tests__/nativeConfig.test.ts`：

```ts
import { mkdtempSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

import type { ExpoConfig } from 'expo/config';

import createConfig, { googleServicesFile, versionCodeFor, WIDGET_NAMES } from '../../../app.config';

const KEYS = [
  'OVP_VERSION',
  'OVP_CHANNEL',
  'OVP_GOOGLE_SERVICES_FILE',
  'OVP_IOS_PERSONAL_TEAM',
  'OVP_APS_ENV',
] as const;

function load(env: Partial<Record<(typeof KEYS)[number], string>> = {}): ExpoConfig {
  const saved = KEYS.map((k) => [k, process.env[k]] as const);
  for (const k of KEYS) delete process.env[k];
  Object.assign(process.env, env);
  try {
    return createConfig({ config: { name: '', slug: '' } } as never);
  } finally {
    for (const [k, v] of saved) {
      if (v === undefined) delete process.env[k];
      else process.env[k] = v;
    }
  }
}

function plugin(config: ExpoConfig, name: string): Record<string, unknown> | undefined {
  for (const p of config.plugins ?? []) {
    if (Array.isArray(p) && p[0] === name) return p[1] as Record<string, unknown>;
  }
  return undefined;
}

function pluginNames(config: ExpoConfig): string[] {
  return (config.plugins ?? []).map((p) => (Array.isArray(p) ? (p[0] as string) : (p as string)));
}

describe('versionCodeFor', () => {
  it('is major*10000 + minor*100 + patch', () => {
    expect(versionCodeFor('1.2.3')).toBe(10203);
    expect(versionCodeFor('0.12.5')).toBe(1205);
    expect(versionCodeFor('1.2.3-rc.1')).toBe(10203);
  });

  it('is at least 1 so development builds stay installable', () => {
    expect(versionCodeFor('0.0.0')).toBe(1);
  });

  it('rejects versions it cannot encode', () => {
    expect(() => versionCodeFor('1.2')).toThrow('OVP_VERSION must look like 1.2.3');
    expect(() => versionCodeFor('1.100.0')).toThrow('minor and patch must be below 100');
  });
});

describe('native configuration', () => {
  it('derives the build numbers from OVP_VERSION', () => {
    const config = load({ OVP_VERSION: '1.2.3' });
    expect(config.version).toBe('1.2.3');
    expect(config.android?.versionCode).toBe(10203);
    expect(config.ios?.buildNumber).toBe('10203');
  });

  it('registers notifications without the Expo push service', () => {
    const config = load();
    expect(plugin(config, 'expo-notifications')).toEqual({
      color: '#2563EB',
      defaultChannel: 'ovp_alerts',
      enableRemoteNotifications: true,
      mode: 'development',
    });
    expect(plugin(load({ OVP_APS_ENV: 'production' }), 'expo-notifications')?.mode).toBe('production');
  });

  it('asks for time-sensitive notifications unless built for a free personal team', () => {
    expect(load().ios?.entitlements).toEqual({ 'com.apple.developer.usernotifications.time-sensitive': true });
    const free = load({ OVP_IOS_PERSONAL_TEAM: '1' });
    expect(free.ios?.entitlements).toEqual({});
    expect(plugin(free, 'expo-notifications')?.enableRemoteNotifications).toBe(false);
    expect(free.extra?.personalTeam).toBe(true);
  });

  it('declares three widgets on both platforms and no live-activity push', () => {
    const widgets = plugin(load(), 'expo-widgets') as {
      groupIdentifier: string;
      enableAndroid: boolean;
      enablePushNotifications: boolean;
      widgets: { name: string; ios: { supportedFamilies: string[]; initialLayout: string }; android: { initialLayout: string } }[];
    };
    expect(widgets.groupIdentifier).toBe('group.com.tsix2019.omniviewplus');
    expect(widgets.enableAndroid).toBe(true);
    expect(widgets.enablePushNotifications).toBe(false);
    expect(widgets.widgets.map((w) => w.name)).toEqual([...WIDGET_NAMES]);
    for (const w of widgets.widgets) {
      expect(w.ios.supportedFamilies).toEqual(['systemSmall', 'systemMedium']);
      expect(w.ios.initialLayout).toMatch(/^src\/widgets\/ios\/\w+\.tsx$/);
      expect(w.android.initialLayout).toMatch(/^src\/widgets\/android\/\w+\.tsx$/);
    }
  });

  it('adds the background task and release signing plugins', () => {
    expect(pluginNames(load())).toEqual(
      expect.arrayContaining(['expo-background-task', './plugins/withReleaseSigning']),
    );
  });

  it('enables FCM only when google-services.json exists', () => {
    const dir = mkdtempSync(join(tmpdir(), 'ovp-gs-'));
    const file = join(dir, 'google-services.json');
    writeFileSync(file, '{}');
    const withFcm = load({ OVP_GOOGLE_SERVICES_FILE: file });
    expect(withFcm.android?.googleServicesFile).toBe(file);
    expect(withFcm.extra?.fcm).toBe(true);

    const without = load();
    expect(without.android?.googleServicesFile).toBeUndefined();
    expect(without.extra?.fcm).toBe(false);
  });

  it('fails loudly when an explicit google-services.json path is missing', () => {
    expect(() => googleServicesFile({ OVP_GOOGLE_SERVICES_FILE: '/nonexistent/google-services.json' })).toThrow(
      'OVP_GOOGLE_SERVICES_FILE points to a missing file',
    );
  });
});
```

（「without」用例假定 `mobile/google-services.json` 不存在；本机放了真实文件时先临时移开再跑。）

- [ ] **Step 4: 写失败的测试（签名插件）**

创建 `mobile/plugins/__tests__/withReleaseSigning.test.js`：

```js
const { applyReleaseSigning } = require('../withReleaseSigning');

// The relevant part of templates/expo-template-bare-minimum/android/app/build.gradle (SDK 58).
const TEMPLATE = [
  '    signingConfigs {',
  '        debug {',
  "            storeFile file('debug.keystore')",
  "            storePassword 'android'",
  "            keyAlias 'androiddebugkey'",
  "            keyPassword 'android'",
  '        }',
  '    }',
  '    buildTypes {',
  '        debug {',
  '            signingConfig signingConfigs.debug',
  '        }',
  '        release {',
  '            // Caution! In production, you need to generate your own keystore file.',
  '            // see https://reactnative.dev/docs/signed-apk-android.',
  '            signingConfig signingConfigs.debug',
  "            def enableShrinkResources = findProperty('android.enableShrinkResourcesInReleaseBuilds') ?: 'false'",
  '        }',
  '    }',
  '',
].join('\n');

describe('applyReleaseSigning', () => {
  it('adds a release signing config read from the environment', () => {
    const out = applyReleaseSigning(TEMPLATE);
    expect(out).toContain("if (System.getenv('OVP_ANDROID_KEYSTORE')) {");
    expect(out).toContain("storeFile file(System.getenv('OVP_ANDROID_KEYSTORE'))");
    expect(out).toContain("storePassword System.getenv('OVP_ANDROID_KEYSTORE_PASSWORD')");
    expect(out).toContain("keyAlias System.getenv('OVP_ANDROID_KEY_ALIAS')");
    expect(out).toContain("keyPassword System.getenv('OVP_ANDROID_KEY_PASSWORD')");
    expect(out).toContain(
      "signingConfig System.getenv('OVP_ANDROID_KEYSTORE') ? signingConfigs.release : signingConfigs.debug",
    );
  });

  it('keeps debug builds on the debug key', () => {
    const out = applyReleaseSigning(TEMPLATE);
    expect(out).toContain('        debug {\n            signingConfig signingConfigs.debug\n        }');
  });

  it('is idempotent', () => {
    const once = applyReleaseSigning(TEMPLATE);
    expect(applyReleaseSigning(once)).toBe(once);
  });

  it('refuses a build.gradle it does not recognise', () => {
    expect(() => applyReleaseSigning('android {}')).toThrow('withReleaseSigning: signingConfigs block not found');
  });
});
```

- [ ] **Step 5: 运行测试，确认失败**

Run: `pnpm exec jest src/config plugins`

Expected：`nativeConfig.test.ts` FAIL（`versionCodeFor is not a function` 等）；`withReleaseSigning.test.js` FAIL（`Cannot find module '../withReleaseSigning'`）；`appConfig.test.ts`、`channel.test.ts`、`features.test.ts` 仍 PASS。

- [ ] **Step 6: 写签名插件**

创建 `mobile/plugins/withReleaseSigning.js`：

```js
// Config plugin: signs Android release builds with the keystore named by
// OVP_ANDROID_KEYSTORE (plus OVP_ANDROID_KEYSTORE_PASSWORD, OVP_ANDROID_KEY_ALIAS,
// OVP_ANDROID_KEY_PASSWORD). Without OVP_ANDROID_KEYSTORE the release build keeps
// the debug key, which is fine for CI checks and local testing but cannot
// upgrade an APK signed with the real key.
const { withAppBuildGradle } = require('expo/config-plugins');

const MARKER = '// ovp-release-signing';
const OPENING = '    signingConfigs {\n';
const RELEASE_LINE = /(\/\/ see https:\/\/reactnative\.dev\/docs\/signed-apk-android\.\n\s*)signingConfig signingConfigs\.debug/;

const RELEASE_CONFIG = [
  '    signingConfigs {',
  `        ${MARKER}`,
  "        if (System.getenv('OVP_ANDROID_KEYSTORE')) {",
  '            release {',
  "                storeFile file(System.getenv('OVP_ANDROID_KEYSTORE'))",
  "                storePassword System.getenv('OVP_ANDROID_KEYSTORE_PASSWORD')",
  "                keyAlias System.getenv('OVP_ANDROID_KEY_ALIAS')",
  "                keyPassword System.getenv('OVP_ANDROID_KEY_PASSWORD')",
  '            }',
  '        }',
  '',
].join('\n');

function applyReleaseSigning(src) {
  if (src.includes(MARKER)) return src;
  if (!src.includes(OPENING)) {
    throw new Error('withReleaseSigning: signingConfigs block not found in android/app/build.gradle');
  }
  if (!RELEASE_LINE.test(src)) {
    throw new Error('withReleaseSigning: the release build type does not use signingConfigs.debug as expected');
  }
  return src
    .replace(OPENING, RELEASE_CONFIG)
    .replace(
      RELEASE_LINE,
      "$1signingConfig System.getenv('OVP_ANDROID_KEYSTORE') ? signingConfigs.release : signingConfigs.debug",
    );
}

function withReleaseSigning(config) {
  return withAppBuildGradle(config, (mod) => {
    if (mod.modResults.language !== 'groovy') {
      throw new Error('withReleaseSigning: only a Groovy build.gradle is supported');
    }
    mod.modResults.contents = applyReleaseSigning(mod.modResults.contents);
    return mod;
  });
}

module.exports = withReleaseSigning;
module.exports.applyReleaseSigning = applyReleaseSigning;
```

- [ ] **Step 7: 替换 `app.config.ts`**

把 `mobile/app.config.ts` 整个替换为：

```ts
import { existsSync } from 'node:fs';
import { resolve } from 'node:path';

import type { ConfigContext, ExpoConfig } from 'expo/config';

const APP_ID = 'com.tsix2019.omniviewplus';
const INSTALL_PERMISSION = 'android.permission.REQUEST_INSTALL_PACKAGES';
const TIME_SENSITIVE = 'com.apple.developer.usernotifications.time-sensitive';

type Channel = 'direct' | 'store';

// OVP_CHANNEL selects the build channel. It is baked into the build
// (extra.channel) and cannot change at run time.
export function resolveChannel(raw: string | undefined): Channel {
  if (raw === undefined || raw === '' || raw === 'direct') return 'direct';
  if (raw === 'store') return 'store';
  throw new Error(`OVP_CHANNEL must be "direct" or "store", got "${raw}"`);
}

// Android versionCode = major*10000 + minor*100 + patch (at least 1).
export function versionCodeFor(version: string): number {
  const match = /^(\d+)\.(\d+)\.(\d+)(?:[-+].*)?$/.exec(version);
  if (!match) throw new Error(`OVP_VERSION must look like 1.2.3, got "${version}"`);
  const [major, minor, patch] = [Number(match[1]), Number(match[2]), Number(match[3])];
  if (minor > 99 || patch > 99) {
    throw new Error(`OVP_VERSION ${version}: minor and patch must be below 100 to fit the versionCode`);
  }
  return Math.max(major * 10000 + minor * 100 + patch, 1);
}

// FCM is compiled in only when a google-services.json is available. Without
// it the Android app has no native push and hides the push settings.
export function googleServicesFile(env: NodeJS.ProcessEnv = process.env): string | null {
  const explicit = env.OVP_GOOGLE_SERVICES_FILE;
  if (explicit) {
    if (!existsSync(explicit)) throw new Error(`OVP_GOOGLE_SERVICES_FILE points to a missing file: ${explicit}`);
    return explicit;
  }
  const fallback = resolve(__dirname, 'google-services.json');
  return existsSync(fallback) ? fallback : null;
}

export const WIDGET_NAMES = ['OvpStatus', 'OvpDevices', 'OvpAlert'] as const;

const WIDGET_FILES: Record<
  (typeof WIDGET_NAMES)[number],
  { file: string; displayName: string; description: string; cells: number }
> = {
  OvpStatus: {
    file: 'StatusWidget',
    displayName: 'OmniViewPlus status',
    description: 'Devices online and offline, and firing alerts.',
    cells: 2,
  },
  OvpDevices: {
    file: 'DevicesWidget',
    displayName: 'OmniViewPlus devices',
    description: 'CPU, memory and disk of the devices you choose.',
    cells: 4,
  },
  OvpAlert: {
    file: 'AlertWidget',
    displayName: 'OmniViewPlus alerts',
    description: 'The most severe firing alert.',
    cells: 2,
  },
};

const widgets = WIDGET_NAMES.map((name) => {
  const w = WIDGET_FILES[name];
  return {
    name,
    displayName: w.displayName,
    description: w.description,
    ios: {
      supportedFamilies: ['systemSmall', 'systemMedium'],
      initialLayout: `src/widgets/ios/${w.file}.tsx`,
    },
    android: {
      targetCellWidth: w.cells,
      targetCellHeight: 2,
      initialLayout: `src/widgets/android/${w.file}.tsx`,
    },
  };
});

export default ({ config }: ConfigContext): ExpoConfig => {
  const channel = resolveChannel(process.env.OVP_CHANNEL);
  const version = process.env.OVP_VERSION ?? '0.0.0';
  const buildNumber = versionCodeFor(version);
  const googleServices = googleServicesFile();
  // A free Apple "Personal Team" cannot sign push or time-sensitive
  // entitlements; OVP_IOS_PERSONAL_TEAM=1 leaves them out.
  const personalTeam = process.env.OVP_IOS_PERSONAL_TEAM === '1';
  const apsMode = process.env.OVP_APS_ENV === 'production' ? 'production' : 'development';

  return {
    ...config,
    name: 'OmniViewPlus',
    slug: 'omniviewplus',
    version,
    scheme: 'ovp',
    orientation: 'default',
    userInterfaceStyle: 'automatic',
    platforms: ['ios', 'android'],
    ios: {
      bundleIdentifier: APP_ID,
      buildNumber: String(buildNumber),
      supportsTablet: true,
      entitlements: personalTeam ? {} : { [TIME_SENSITIVE]: true },
      infoPlist: {
        // Self-hosted hubs are often reached over plain http on a LAN. The app
        // warns and asks for confirmation before using such an address.
        NSAppTransportSecurity: { NSAllowsArbitraryLoads: true },
        ITSAppUsesNonExemptEncryption: false,
      },
    },
    android: {
      package: APP_ID,
      versionCode: buildNumber,
      ...(googleServices ? { googleServicesFile: googleServices } : {}),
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
      [
        'expo-notifications',
        {
          color: '#2563EB',
          // Must match the channel ids the relay puts into FCM messages.
          defaultChannel: 'ovp_alerts',
          enableRemoteNotifications: !personalTeam,
          mode: apsMode,
        },
      ],
      [
        'expo-widgets',
        {
          groupIdentifier: `group.${APP_ID}`,
          enableAndroid: true,
          // Live Activities are started by the app itself; the relay sends no
          // liveactivity pushes (see the plan's spec clarifications).
          enablePushNotifications: false,
          widgets,
        },
      ],
      'expo-background-task',
      './plugins/withReleaseSigning',
    ],
    extra: { channel, fcm: googleServices !== null, personalTeam },
  };
};
```

- [ ] **Step 8: 放行配置插件与脚本里的 `require`，忽略本地 Firebase 文件**

把 `mobile/eslint.config.js` 整个替换为（只在最后一项的 `files` 里加了 `plugins/**`、`scripts/**`）：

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
    files: ['jest.setup.ts', '**/__tests__/**', 'plugins/**', 'scripts/**'],
    rules: {
      '@typescript-eslint/no-require-imports': 'off',
    },
  },
]);
```

在 `mobile/.gitignore` 末尾追加一行（Firebase 配置由 CI 从机密写入，不入库）：

```gitignore
google-services.json
```

- [ ] **Step 9: 运行测试，确认通过**

Run: `pnpm exec jest src/config plugins`

Expected：5 个测试文件全部 PASS（含计划 2 的 `appConfig.test.ts` 与 `channel.test.ts`）。

- [ ] **Step 10: 追加测试替身**

在 `mobile/jest.setup.ts` 末尾追加：

```ts
// ---- Plan 4: push, widgets, background work, updates ----

jest.mock('expo-notifications', () => ({
  DEFAULT_ACTION_IDENTIFIER: 'expo.modules.notifications.actions.DEFAULT',
  AndroidImportance: { UNKNOWN: 0, UNSPECIFIED: 1, NONE: 2, MIN: 3, LOW: 4, DEFAULT: 5, HIGH: 6, MAX: 7 },
  getPermissionsAsync: jest.fn(async () => ({ status: 'granted', granted: true, canAskAgain: true, expires: 'never' })),
  requestPermissionsAsync: jest.fn(async () => ({ status: 'granted', granted: true, canAskAgain: true, expires: 'never' })),
  getDevicePushTokenAsync: jest.fn(async () => ({ type: 'ios', data: 'ab'.repeat(32) })),
  addPushTokenListener: jest.fn(() => ({ remove: jest.fn() })),
  addNotificationReceivedListener: jest.fn(() => ({ remove: jest.fn() })),
  addNotificationResponseReceivedListener: jest.fn(() => ({ remove: jest.fn() })),
  getLastNotificationResponseAsync: jest.fn(async () => null),
  clearLastNotificationResponseAsync: jest.fn(async () => undefined),
  setNotificationHandler: jest.fn(),
  setNotificationChannelAsync: jest.fn(async () => null),
  setNotificationCategoryAsync: jest.fn(async () => null),
  scheduleNotificationAsync: jest.fn(async () => 'local-id'),
  dismissNotificationAsync: jest.fn(async () => undefined),
}));

jest.mock('expo-application', () => ({
  nativeApplicationVersion: '0.0.0-test',
  getIosPushNotificationServiceEnvironmentAsync: jest.fn(async () => 'production'),
}));

jest.mock('expo-widgets', () => ({
  createWidget: jest.fn((name: string) => ({
    name,
    updateSnapshot: jest.fn(),
    updateTimeline: jest.fn(),
    reload: jest.fn(),
  })),
  createLiveActivity: jest.fn((name: string) => ({
    name,
    start: jest.fn(() => ({
      getId: () => 'activity-1',
      update: jest.fn(async () => undefined),
      end: jest.fn(async () => undefined),
    })),
    getInstances: jest.fn(() => []),
  })),
  after: jest.fn((date: Date) => ({ after: date })),
  addUserInteractionListener: jest.fn(() => ({ remove: jest.fn() })),
}));

// Expo UI renders native views only; in tests every export is an empty
// component or a no-op modifier.
jest.mock('@expo/ui/swift-ui', () =>
  new Proxy({ __esModule: true }, { get: (t, k) => (k in t ? (t as Record<string | symbol, unknown>)[k] : () => null) }),
);
jest.mock('@expo/ui/swift-ui/modifiers', () =>
  new Proxy({ __esModule: true }, { get: (t, k) => (k in t ? (t as Record<string | symbol, unknown>)[k] : () => null) }),
);
jest.mock('@expo/ui/jetpack-compose', () =>
  new Proxy({ __esModule: true }, { get: (t, k) => (k in t ? (t as Record<string | symbol, unknown>)[k] : () => null) }),
);
jest.mock('@expo/ui/jetpack-compose/modifiers', () =>
  new Proxy({ __esModule: true }, { get: (t, k) => (k in t ? (t as Record<string | symbol, unknown>)[k] : () => null) }),
);

jest.mock('expo-task-manager', () => ({
  defineTask: jest.fn(),
  isTaskDefined: jest.fn(() => true),
  isTaskRegisteredAsync: jest.fn(async () => false),
}));

jest.mock('expo-background-task', () => ({
  BackgroundTaskResult: { Success: 1, Failed: 2 },
  BackgroundTaskStatus: { Restricted: 1, Available: 2 },
  getStatusAsync: jest.fn(async () => 2),
  registerTaskAsync: jest.fn(async () => undefined),
  unregisterTaskAsync: jest.fn(async () => undefined),
}));

jest.mock('expo-crypto', () => ({
  CryptoDigestAlgorithm: { SHA256: 'SHA-256' },
  digest: jest.fn(async (_algorithm: string, data: Uint8Array) => {
    const { createHash } = require('node:crypto');
    const out: Buffer = createHash('sha256').update(Buffer.from(data)).digest();
    return out.buffer.slice(out.byteOffset, out.byteOffset + out.byteLength);
  }),
}));

jest.mock('expo-file-system', () => {
  class File {
    uri: string;
    constructor(...parts: (string | { uri: string })[]) {
      this.uri = parts.map((p) => (typeof p === 'string' ? p : p.uri)).join('/');
    }
    get exists() {
      return false;
    }
    get contentUri() {
      return `content://test/${this.uri}`;
    }
    delete() {}
    async bytes() {
      return new Uint8Array();
    }
    static downloadFileAsync = jest.fn(async (_url: string, destination: unknown) => destination);
  }
  return { File, Paths: { cache: { uri: 'file:///cache' }, document: { uri: 'file:///document' } } };
});

jest.mock('expo-intent-launcher', () => ({
  ActivityAction: { MANAGE_UNKNOWN_APP_SOURCES: 'android.settings.MANAGE_UNKNOWN_APP_SOURCES' },
  startActivityAsync: jest.fn(async () => ({ resultCode: -1 })),
}));

jest.mock('expo-clipboard', () => ({
  setStringAsync: jest.fn(async () => true),
}));
```

- [ ] **Step 11: 全量检查**

Run:

```bash
pnpm typecheck
pnpm lint
pnpm test
```

Expected：三条命令都无错误；全部测试通过。

- [ ] **Step 12: 确认 prebuild 能生成原生工程**

```bash
npx expo prebuild --platform android --clean --no-install
grep -n "ovp-release-signing\|versionCode" android/app/build.gradle
grep -c "POST_NOTIFICATIONS" android/app/src/main/AndroidManifest.xml
pnpm check:manifest
```

Expected：prebuild 以 `Finished prebuild` 结束；`build.gradle` 里有 `// ovp-release-signing` 与 `versionCode 1`；清单含 `POST_NOTIFICATIONS`（计数 ≥1）；`check:manifest` 最后两行仍是 `ok store: …` 与 `ok direct: …`。若 `expo-widgets` 在 prebuild 时因 `src/widgets/android/*.tsx`、`src/widgets/ios/*.tsx` 不存在而报错，先在这六个路径各放一个只含 `export {};` 的文件（任务 9 写入真正内容），并在提交说明里记下。

有 Mac 时（**需要 Mac**）：`npx expo prebuild --platform ios --clean --no-install`，期望 `Finished prebuild`，且 `ios/OmniViewPlus/OmniViewPlus.entitlements` 含 `com.apple.developer.usernotifications.time-sensitive` 与 `aps-environment`。

- [ ] **Step 13: Commit**

```bash
git add mobile/package.json mobile/pnpm-lock.yaml mobile/app.config.ts mobile/eslint.config.js mobile/.gitignore mobile/jest.setup.ts mobile/plugins mobile/src/config/__tests__/nativeConfig.test.ts
git commit -m "build(mobile): add push, widget, background and update dependencies with native configuration"
```

---

### Task 2: 元信息生成与外链表

`src/config/meta.ts` 由 `scripts/gen-meta.mjs` 从 `proto/meta/meta.go`（仓库、问题反馈、官网、联系邮箱、许可证）与 `internal/ghrelease/pubkey.go`（发布公钥）生成并入库，`--check` 在 CI 里保证它不过期。`src/config/links.ts` 集中官网页面、发布页、商店地址与赞助链接。

**Files:**
- Create: `mobile/scripts/gen-meta.mjs`、`mobile/src/config/meta.ts`（生成）、`mobile/src/config/links.ts`
- Modify: `mobile/package.json`（`scripts` 追加三行）
- Test: `mobile/scripts/gen-meta.test.mjs`、`mobile/src/config/__tests__/links.test.ts`

**Interfaces:**
- Consumes: 仓库根 `proto/meta/meta.go` 的常量 `Name`、`Repo`、`RepoURL`、`IssuesURL`、`SiteURL`、`ContactEmail`、`License`；`internal/ghrelease/pubkey.go` 的 `const PublicKeyBase64 = "…"`（接缝 S7、S8）。
- Produces:
  - `@/config/meta`：`export const meta: { name; repo; repoUrl; issuesUrl; siteUrl; contactEmail; license; releasePublicKey }`（全部 `string`，`as const`）。
  - `@/config/links`：`STORE_URLS: { ios: string; android: string }`（本期都是 `''`）；`interface DonateLink { label: string; url: string }`；`DONATE_LINKS: readonly DonateLink[]`（本期为空，维护者在任务 16 填）；`type SiteLanguage = 'zh-CN' | 'en'`；`SITE_PAGES = { mobileApp: 'guide/mobile-app', privacy: 'privacy' }`；`sitePage(path, language): string`；`RELEASES_URL`；`LICENSE_URL`。
  - 脚本：`pnpm gen:meta`、`pnpm check:meta`、`pnpm test:scripts`。

- [ ] **Step 1: 写失败的测试（生成脚本）**

创建 `mobile/scripts/gen-meta.test.mjs`：

```js
import assert from 'node:assert/strict';
import { test } from 'node:test';

import { parseGoStrings, renderMeta } from './gen-meta.mjs';

const META_GO = `// Package meta holds project-wide identity constants and the build version.
package meta

import "fmt"

const (
\tName         = "OmniViewPlus"
\tRepo         = "tsix2019/omniviewplus"
\tRepoURL      = "https://github.com/tsix2019/omniviewplus"
\tIssuesURL    = "https://github.com/tsix2019/omniviewplus/issues"
\tSiteURL      = "https://tsix2019.github.io/omniviewplus/"
\tContactEmail = "tsix2019@gmail.com"
\tLicense      = "Apache-2.0"
)

var (
\tVersion = "dev"
)

func VersionText(binary string) string {
\treturn fmt.Sprintf("%s %s\\n", binary, Version)
}
`;

const PUBKEY_GO = `package ghrelease

// PublicKeyBase64 is the Ed25519 public key that every release's SHA256SUMS
// is signed with.
const PublicKeyBase64 = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
`;

test('parseGoStrings reads const and var string assignments', () => {
  const consts = parseGoStrings(META_GO);
  assert.equal(consts.ContactEmail, 'tsix2019@gmail.com');
  assert.equal(consts.Version, 'dev');
  assert.equal(parseGoStrings(PUBKEY_GO).PublicKeyBase64, 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=');
});

test('renderMeta writes every field and the public key', () => {
  const out = renderMeta(META_GO, PUBKEY_GO);
  assert.ok(out.startsWith('// Generated by scripts/gen-meta.mjs'));
  for (const line of [
    '  name: "OmniViewPlus",',
    '  repo: "tsix2019/omniviewplus",',
    '  repoUrl: "https://github.com/tsix2019/omniviewplus",',
    '  issuesUrl: "https://github.com/tsix2019/omniviewplus/issues",',
    '  siteUrl: "https://tsix2019.github.io/omniviewplus/",',
    '  contactEmail: "tsix2019@gmail.com",',
    '  license: "Apache-2.0",',
    '  releasePublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",',
    '} as const;',
  ]) {
    assert.ok(out.includes(line), `missing line: ${line}`);
  }
});

test('renderMeta names the missing constant', () => {
  assert.throws(() => renderMeta(META_GO.replace(/\tContactEmail.*\n/, ''), PUBKEY_GO), /ContactEmail not found in proto\/meta\/meta\.go/);
  assert.throws(() => renderMeta(META_GO, 'package ghrelease\n'), /PublicKeyBase64 not found/);
});
```

- [ ] **Step 2: 加脚本并确认测试失败**

在 `mobile/package.json` 的 `scripts` 末尾追加三行（给上一行补逗号）：

```json
    "gen:meta": "node scripts/gen-meta.mjs",
    "check:meta": "node scripts/gen-meta.mjs --check",
    "test:scripts": "node --test \"scripts/*.test.mjs\""
```

Run: `pnpm test:scripts`

Expected：FAIL，报 `Cannot find module` …`gen-meta.mjs`。

- [ ] **Step 3: 写生成脚本**

创建 `mobile/scripts/gen-meta.mjs`：

```js
// Generates src/config/meta.ts from the Go sources that own these values:
// proto/meta/meta.go (project identity and the contact email) and
// internal/ghrelease/pubkey.go (the public key that signs every SHA256SUMS).
// Usage: node scripts/gen-meta.mjs          write src/config/meta.ts
//        node scripts/gen-meta.mjs --check  exit 1 when the file is stale
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

const mobileDir = join(dirname(fileURLToPath(import.meta.url)), '..');
const repoDir = join(mobileDir, '..');
const OUTPUT = join(mobileDir, 'src', 'config', 'meta.ts');

// meta.ts key -> Go constant in proto/meta/meta.go
const FIELDS = [
  ['name', 'Name'],
  ['repo', 'Repo'],
  ['repoUrl', 'RepoURL'],
  ['issuesUrl', 'IssuesURL'],
  ['siteUrl', 'SiteURL'],
  ['contactEmail', 'ContactEmail'],
  ['license', 'License'],
];

/** Every `Name = "value"` (optionally after `const`) at the start of a line; the first wins. */
export function parseGoStrings(src) {
  const out = {};
  for (const m of src.matchAll(/^\s*(?:const\s+)?([A-Za-z_]\w*)\s*=\s*"((?:[^"\\]|\\.)*)"/gm)) {
    if (!(m[1] in out)) out[m[1]] = m[2];
  }
  return out;
}

export function renderMeta(metaGo, pubkeyGo) {
  const consts = parseGoStrings(metaGo);
  const lines = [];
  for (const [key, goName] of FIELDS) {
    if (consts[goName] === undefined) throw new Error(`gen-meta: ${goName} not found in proto/meta/meta.go`);
    lines.push(`  ${key}: ${JSON.stringify(consts[goName])},`);
  }
  const publicKey = parseGoStrings(pubkeyGo).PublicKeyBase64;
  if (publicKey === undefined) throw new Error('gen-meta: PublicKeyBase64 not found in internal/ghrelease/pubkey.go');
  lines.push(`  releasePublicKey: ${JSON.stringify(publicKey)},`);
  return [
    '// Generated by scripts/gen-meta.mjs from proto/meta/meta.go and',
    '// internal/ghrelease/pubkey.go. Do not edit by hand; run "pnpm gen:meta".',
    '',
    'export const meta = {',
    ...lines,
    '} as const;',
    '',
  ].join('\n');
}

function main(args) {
  const metaGo = readFileSync(join(repoDir, 'proto', 'meta', 'meta.go'), 'utf8');
  const pubkeyGo = readFileSync(join(repoDir, 'internal', 'ghrelease', 'pubkey.go'), 'utf8');
  const want = renderMeta(metaGo, pubkeyGo);
  if (args.includes('--check')) {
    let have = '';
    try {
      have = readFileSync(OUTPUT, 'utf8');
    } catch {
      // missing counts as stale
    }
    if (have !== want) {
      console.error('gen-meta: src/config/meta.ts is stale; run "pnpm gen:meta"');
      return 1;
    }
    console.log('gen-meta: src/config/meta.ts is up to date');
    return 0;
  }
  writeFileSync(OUTPUT, want);
  console.log('gen-meta: wrote src/config/meta.ts');
  return 0;
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  process.exit(main(process.argv.slice(2)));
}
```

- [ ] **Step 4: 运行脚本测试，确认通过；生成 `meta.ts`**

Run:

```bash
pnpm test:scripts
pnpm gen:meta
pnpm check:meta
cat src/config/meta.ts
```

Expected：`node --test` 报告 3 个测试全部 `ok`；`wrote src/config/meta.ts`；`is up to date`。文件内容（维护者生成真实发布密钥之前公钥是 32 个零字节）：

```ts
// Generated by scripts/gen-meta.mjs from proto/meta/meta.go and
// internal/ghrelease/pubkey.go. Do not edit by hand; run "pnpm gen:meta".

export const meta = {
  name: "OmniViewPlus",
  repo: "tsix2019/omniviewplus",
  repoUrl: "https://github.com/tsix2019/omniviewplus",
  issuesUrl: "https://github.com/tsix2019/omniviewplus/issues",
  siteUrl: "https://tsix2019.github.io/omniviewplus/",
  contactEmail: "tsix2019@gmail.com",
  license: "Apache-2.0",
  releasePublicKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=",
} as const;
```

- [ ] **Step 5: 写失败的测试（外链）**

创建 `mobile/src/config/__tests__/links.test.ts`：

```ts
import { DONATE_LINKS, LICENSE_URL, RELEASES_URL, SITE_PAGES, sitePage, STORE_URLS } from '../links';

describe('links', () => {
  it('builds site pages per language', () => {
    expect(sitePage(SITE_PAGES.privacy, 'en')).toBe('https://tsix2019.github.io/omniviewplus/privacy');
    expect(sitePage(SITE_PAGES.mobileApp, 'zh-CN')).toBe('https://tsix2019.github.io/omniviewplus/zh/guide/mobile-app');
  });

  it('points at the repository', () => {
    expect(RELEASES_URL).toBe('https://github.com/tsix2019/omniviewplus/releases');
    expect(LICENSE_URL).toBe('https://github.com/tsix2019/omniviewplus/blob/main/LICENSE');
  });

  it('has no store listing and only https donation links', () => {
    expect(STORE_URLS).toEqual({ ios: '', android: '' });
    for (const link of DONATE_LINKS) expect(link.url).toMatch(/^https:\/\//);
  });
});
```

Run: `pnpm exec jest src/config/__tests__/links.test.ts`

Expected：FAIL，`Cannot find module '../links'`。

- [ ] **Step 6: 写 `links.ts`**

创建 `mobile/src/config/links.ts`：

```ts
import { meta } from './meta';

/** Store listings. Empty until the app is published there; the about page then hides the button. */
export const STORE_URLS: { ios: string; android: string } = { ios: '', android: '' };

export interface DonateLink {
  /** A proper name shown as is, e.g. "GitHub Sponsors". */
  label: string;
  url: string;
}

/** Sponsor links, shown only where features.donateLinks is true. The maintainer fills this in. */
export const DONATE_LINKS: readonly DonateLink[] = [];

export type SiteLanguage = 'zh-CN' | 'en';

export const SITE_PAGES = {
  mobileApp: 'guide/mobile-app',
  privacy: 'privacy',
} as const;

/** A page of the documentation site in the given language (Chinese pages live under /zh/). */
export function sitePage(path: string, language: SiteLanguage): string {
  return `${meta.siteUrl}${language === 'zh-CN' ? 'zh/' : ''}${path}`;
}

export const RELEASES_URL = `${meta.repoUrl}/releases`;
export const LICENSE_URL = `${meta.repoUrl}/blob/main/LICENSE`;
```

- [ ] **Step 7: 运行测试，确认通过；类型检查与 Lint**

Run: `pnpm exec jest src/config && pnpm typecheck && pnpm lint`

Expected：全部 PASS，无错误。

- [ ] **Step 8: Commit**

```bash
git add mobile/scripts/gen-meta.mjs mobile/scripts/gen-meta.test.mjs mobile/src/config/meta.ts mobile/src/config/links.ts mobile/src/config/__tests__/links.test.ts mobile/package.json
git commit -m "feat(mobile): generate project metadata from the Go sources and add the link table"
```

---

### Task 3: 共用的版本比较向量与 `semver.ts`

规格 8.1 要求 App 的版本比较与 `internal/semver` 「共用同一组测试向量」。把第 1 期 `semver_test.go` 里的向量原样搬进 `internal/semver/testdata/vectors.json`，Go 与 TypeScript 各写一个读取它的测试；App 的实现逐行移植 Go 的规则。

**Files:**
- Create（仓库根）: `internal/semver/testdata/vectors.json`、`internal/semver/vectors_test.go`
- Create: `mobile/src/update/semver.ts`
- Test: `mobile/src/update/__tests__/semver.test.ts`

**Interfaces:**
- Consumes: 第 1 期 `internal/semver` 的 `Valid(s string) bool`、`Compare(a, b string) int`（规则：容忍一个前导 `v`；构建元数据不参与比较；预发布低于正式版；非法版本低于任何合法版本，两个非法相等）。
- Produces: `@/update/semver`：`valid(s: string): boolean`、`compare(a: string, b: string): -1 | 0 | 1`、`isPrerelease(s: string): boolean`。

- [ ] **Step 1: 写向量文件**

创建 `internal/semver/testdata/vectors.json`（内容与 `semver_test.go` 的三张表一致）：

```json
{
  "valid": [
    { "in": "0.1.0", "want": true },
    { "in": "v0.1.0", "want": true },
    { "in": "1.2.3", "want": true },
    { "in": "10.20.30", "want": true },
    { "in": "1.0.0-alpha", "want": true },
    { "in": "1.0.0-alpha.1", "want": true },
    { "in": "1.0.0-0.3.7", "want": true },
    { "in": "1.0.0-x.7.z.92", "want": true },
    { "in": "1.0.0-rc.1+build.5", "want": true },
    { "in": "1.0.0+20270115", "want": true },
    { "in": "1.0.0+001", "want": true },
    { "in": "99999999999999999999999.0.0", "want": true },
    { "in": "", "want": false },
    { "in": "v", "want": false },
    { "in": "dev", "want": false },
    { "in": "1", "want": false },
    { "in": "1.2", "want": false },
    { "in": "1.2.3.4", "want": false },
    { "in": "01.2.3", "want": false },
    { "in": "1.02.3", "want": false },
    { "in": "1.2.03", "want": false },
    { "in": "1.2.x", "want": false },
    { "in": "1.2.-3", "want": false },
    { "in": "1.2.3-", "want": false },
    { "in": "1.2.3-a..b", "want": false },
    { "in": "1.2.3-01", "want": false },
    { "in": "1.2.3-a_b", "want": false },
    { "in": "1.2.3+", "want": false },
    { "in": "1.2.3+a..b", "want": false },
    { "in": "vv1.2.3", "want": false },
    { "in": "V1.2.3", "want": false },
    { "in": " 1.2.3", "want": false },
    { "in": "1.2.3 ", "want": false }
  ],
  "compare": [
    { "a": "1.0.0", "b": "1.0.0", "want": 0 },
    { "a": "v1.0.0", "b": "1.0.0", "want": 0 },
    { "a": "1.0.0", "b": "v1.0.0", "want": 0 },
    { "a": "1.0.0+build.1", "b": "1.0.0+build.2", "want": 0 },
    { "a": "1.0.0-rc.1+a", "b": "1.0.0-rc.1+b", "want": 0 },
    { "a": "0.1.0", "b": "0.1.1", "want": -1 },
    { "a": "0.1.1", "b": "0.1.0", "want": 1 },
    { "a": "0.9.9", "b": "0.10.0", "want": -1 },
    { "a": "0.2.0", "b": "0.10.0", "want": -1 },
    { "a": "1.9.9", "b": "2.0.0", "want": -1 },
    { "a": "2.0.0", "b": "1.99.99", "want": 1 },
    { "a": "v0.1.1", "b": "v0.1.0", "want": 1 },
    { "a": "1.0.0-rc.1", "b": "1.0.0", "want": -1 },
    { "a": "1.0.0", "b": "1.0.0-rc.1", "want": 1 },
    { "a": "1.0.1-rc.1", "b": "1.0.0", "want": 1 },
    { "a": "99999999999999999999998.0.0", "b": "99999999999999999999999.0.0", "want": -1 },
    { "a": "dev", "b": "0.1.0", "want": -1 },
    { "a": "0.1.0", "b": "dev", "want": 1 },
    { "a": "dev", "b": "none", "want": 0 },
    { "a": "", "b": "", "want": 0 }
  ],
  "ordered": [
    "1.0.0-alpha",
    "1.0.0-alpha.1",
    "1.0.0-alpha.beta",
    "1.0.0-beta",
    "1.0.0-beta.2",
    "1.0.0-beta.11",
    "1.0.0-rc.1",
    "1.0.0"
  ]
}
```

- [ ] **Step 2: 写 Go 侧的向量测试并运行**

创建 `internal/semver/vectors_test.go`：

```go
package semver

import (
	"encoding/json"
	"os"
	"testing"
)

// vectors.json is shared with the mobile app (mobile/src/update/semver.ts),
// so both implementations are held to the same cases.
type vectorFile struct {
	Valid []struct {
		In   string `json:"in"`
		Want bool   `json:"want"`
	} `json:"valid"`
	Compare []struct {
		A    string `json:"a"`
		B    string `json:"b"`
		Want int    `json:"want"`
	} `json:"compare"`
	Ordered []string `json:"ordered"`
}

func loadVectors(t *testing.T) vectorFile {
	t.Helper()
	raw, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectorFile
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	if len(v.Valid) == 0 || len(v.Compare) == 0 || len(v.Ordered) == 0 {
		t.Fatal("vectors.json has an empty table")
	}
	return v
}

func TestSharedVectors(t *testing.T) {
	v := loadVectors(t)
	for _, c := range v.Valid {
		if got := Valid(c.In); got != c.Want {
			t.Errorf("Valid(%q) = %v, want %v", c.In, got, c.Want)
		}
	}
	for _, c := range v.Compare {
		if got := Compare(c.A, c.B); got != c.Want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.A, c.B, got, c.Want)
		}
	}
	for i := range v.Ordered {
		for j := range v.Ordered {
			want := 0
			switch {
			case i < j:
				want = -1
			case i > j:
				want = 1
			}
			if got := Compare(v.Ordered[i], v.Ordered[j]); got != want {
				t.Errorf("Compare(%q, %q) = %d, want %d", v.Ordered[i], v.Ordered[j], got, want)
			}
		}
	}
}
```

在仓库根目录运行：`go test ./internal/semver/`

Expected：`ok  	github.com/tsix2019/omniviewplus/internal/semver`（Go 实现已存在，新测试直接通过；不通过说明 JSON 抄错了，对照 `semver_test.go` 修正 JSON，不要改 Go 实现）。

- [ ] **Step 3: 写失败的测试（App）**

创建 `mobile/src/update/__tests__/semver.test.ts`：

```ts
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { compare, isPrerelease, valid } from '../semver';

interface Vectors {
  valid: { in: string; want: boolean }[];
  compare: { a: string; b: string; want: number }[];
  ordered: string[];
}

// mobile/src/update/__tests__ -> repository root
const vectors: Vectors = JSON.parse(
  readFileSync(join(__dirname, '..', '..', '..', '..', 'internal', 'semver', 'testdata', 'vectors.json'), 'utf8'),
);

describe('semver (shared vectors with internal/semver)', () => {
  it.each(vectors.valid.map((c) => [c.in, c.want] as const))('valid(%j) is %s', (input, want) => {
    expect(valid(input)).toBe(want);
  });

  it.each(vectors.compare.map((c) => [c.a, c.b, c.want] as const))('compare(%j, %j) is %d', (a, b, want) => {
    expect(compare(a, b)).toBe(want);
  });

  it('orders the SemVer 2.0.0 section 11 example', () => {
    const { ordered } = vectors;
    for (let i = 0; i < ordered.length; i++) {
      for (let j = 0; j < ordered.length; j++) {
        expect([ordered[i], ordered[j], compare(ordered[i], ordered[j])]).toEqual([
          ordered[i],
          ordered[j],
          Math.sign(i - j),
        ]);
      }
    }
  });
});

describe('isPrerelease', () => {
  it('is true only for valid versions with a pre-release part', () => {
    expect(isPrerelease('1.0.0-rc.1')).toBe(true);
    expect(isPrerelease('v1.0.0-rc.1+b')).toBe(true);
    expect(isPrerelease('1.0.0+build')).toBe(false);
    expect(isPrerelease('1.0.0')).toBe(false);
    expect(isPrerelease('dev')).toBe(false);
  });
});
```

Run: `pnpm exec jest src/update/__tests__/semver.test.ts`

Expected：FAIL，`Cannot find module '../semver'`。

- [ ] **Step 4: 写 `semver.ts`**

创建 `mobile/src/update/semver.ts`：

```ts
// Semantic Versioning 2.0.0 comparison with the same rules as the Go package
// internal/semver: one leading "v" is tolerated, build metadata is ignored, a
// pre-release sorts below its release, and an invalid version sorts below any
// valid one (two invalid versions are equal). Both implementations are tested
// against internal/semver/testdata/vectors.json.

interface Parsed {
  major: string;
  minor: string;
  patch: string;
  /** Dot-separated pre-release identifiers; null for a release. */
  pre: string[] | null;
}

const IDENTIFIER = /^[0-9A-Za-z-]+$/;

function isNumeric(s: string): boolean {
  return /^[0-9]+$/.test(s);
}

function hasLeadingZero(s: string): boolean {
  return s.length > 1 && s[0] === '0';
}

function validIdentifiers(s: string, pre: boolean): boolean {
  for (const id of s.split('.')) {
    if (id === '' || !IDENTIFIER.test(id)) return false;
    if (pre && isNumeric(id) && hasLeadingZero(id)) return false;
  }
  return true;
}

function parse(input: string): Parsed | null {
  let s = input.startsWith('v') ? input.slice(1) : input;
  const plus = s.indexOf('+');
  if (plus >= 0) {
    if (!validIdentifiers(s.slice(plus + 1), false)) return null;
    s = s.slice(0, plus);
  }
  let pre: string[] | null = null;
  const dash = s.indexOf('-');
  if (dash >= 0) {
    if (!validIdentifiers(s.slice(dash + 1), true)) return null;
    pre = s.slice(dash + 1).split('.');
    s = s.slice(0, dash);
  }
  const core = s.split('.');
  if (core.length !== 3) return null;
  for (const n of core) {
    if (!isNumeric(n) || hasLeadingZero(n)) return null;
  }
  return { major: core[0], minor: core[1], patch: core[2], pre };
}

/** Compares decimal strings without leading zeros; works for any length. */
function compareNumeric(a: string, b: string): -1 | 0 | 1 {
  if (a.length !== b.length) return a.length < b.length ? -1 : 1;
  if (a === b) return 0;
  return a < b ? -1 : 1;
}

function compareIdentifier(a: string, b: string): -1 | 0 | 1 {
  const na = isNumeric(a);
  const nb = isNumeric(b);
  if (na && nb) return compareNumeric(a, b);
  if (na) return -1; // numeric identifiers sort below alphanumeric ones
  if (nb) return 1;
  if (a === b) return 0;
  return a < b ? -1 : 1;
}

function comparePre(a: string[] | null, b: string[] | null): -1 | 0 | 1 {
  if (a === null && b === null) return 0;
  if (a === null) return 1; // a release is higher than any of its pre-releases
  if (b === null) return -1;
  for (let i = 0; i < a.length && i < b.length; i++) {
    const c = compareIdentifier(a[i], b[i]);
    if (c !== 0) return c;
  }
  if (a.length === b.length) return 0;
  return a.length < b.length ? -1 : 1;
}

export function valid(s: string): boolean {
  return parse(s) !== null;
}

export function compare(a: string, b: string): -1 | 0 | 1 {
  const va = parse(a);
  const vb = parse(b);
  if (va === null && vb === null) return 0;
  if (va === null) return -1;
  if (vb === null) return 1;
  return (
    compareNumeric(va.major, vb.major) ||
    compareNumeric(va.minor, vb.minor) ||
    compareNumeric(va.patch, vb.patch) ||
    comparePre(va.pre, vb.pre)
  );
}

export function isPrerelease(s: string): boolean {
  return parse(s)?.pre != null;
}
```

- [ ] **Step 5: 运行测试，确认通过**

Run: `pnpm exec jest src/update/__tests__/semver.test.ts && pnpm typecheck`

Expected：PASS（33 + 20 个参数化用例、排序用例、`isPrerelease` 全部通过），类型检查无错误。

- [ ] **Step 6: Commit**

在仓库根目录：

```bash
git add internal/semver/testdata/vectors.json internal/semver/vectors_test.go mobile/src/update/semver.ts mobile/src/update/__tests__/semver.test.ts
git commit -m "feat(mobile): add semantic version comparison sharing test vectors with internal/semver"
```

---

### Task 4: 发布查询与签名校验

`release.ts` 只发一个 GitHub API 请求并解析结果；`verify.ts` 用内置公钥验证 `SHA256SUMS.sig`、解析 `SHA256SUMS`、比对摘要。格式与第 1 期 `internal/ghrelease` 一致：签名文件是对 `SHA256SUMS` **全部原始字节**的 64 字节 Ed25519 签名的标准 Base64 加一个换行；公钥是标准 Base64 的 32 字节，全零表示「还没有发布密钥」，一律拒绝。

**Files:**
- Create: `mobile/src/update/base64.ts`、`mobile/src/update/verify.ts`、`mobile/src/update/release.ts`
- Test: `mobile/src/update/__tests__/verify.test.ts`、`mobile/src/update/__tests__/release.test.ts`

**Interfaces:**
- Consumes: `@/config/meta`（`meta.repo`）；`@/update/semver`（`valid`）；`@noble/ed25519`、`@noble/hashes/sha2.js`。
- Produces:
  - `@/update/base64`：`decodeBase64(text: string): Uint8Array`（非法时抛 `Error('invalid base64')`）、`toHex(bytes: Uint8Array): string`。
  - `@/update/verify`：`type VerifyFailure = 'no_key' | 'bad_signature' | 'not_listed' | 'checksum'`；`class UpdateVerifyError extends Error { reason: VerifyFailure }`；`verifySumsSignature(sums: Uint8Array, signatureFile: string, publicKeyBase64: string): void`；`parseSums(text: string): Map<string, string>`；`expectedSha256(sums: Map<string, string>, fileName: string): string`；`assertSha256(actualHex: string, expectedHex: string): void`。
  - `@/update/release`：`LATEST_RELEASE_URL`、`REQUEST_HEADERS`、`interface ReleaseAsset { name; url; size }`、`interface ReleaseInfo { version; tag; pageUrl; notes; assets: ReleaseAsset[] }`、`interface FetchResponse { ok; status; json(); arrayBuffer() }`、`type Fetcher = (url: string, init?: { headers?: Record<string, string> }) => Promise<FetchResponse>`、`class ReleaseError extends Error { reason: 'network' | 'bad_response' }`、`parseRelease(raw: unknown): ReleaseInfo`、`fetchLatestRelease(fetcher?: Fetcher): Promise<ReleaseInfo>`、`fetchBytes(url: string, fetcher?: Fetcher): Promise<Uint8Array>`、`mirrored(url: string, mirror: string): string`。

- [ ] **Step 1: 写失败的测试（校验）**

创建 `mobile/src/update/__tests__/verify.test.ts`：

```ts
import * as ed from '@noble/ed25519';

import { decodeBase64, toHex } from '../base64';
import { assertSha256, expectedSha256, parseSums, UpdateVerifyError, verifySumsSignature } from '../verify';

// Importing ../verify configures noble's SHA-512, so the sync API works here.
const SEED = Uint8Array.from({ length: 32 }, (_, i) => i + 1);
const PUBLIC_KEY = Buffer.from(ed.getPublicKey(SEED)).toString('base64');
const ZERO_KEY = 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=';

const SUMS_TEXT =
  'a'.repeat(64) + '  ovp-hub_1.2.0_linux_amd64.tar.gz\n' + 'B'.repeat(64) + ' *OmniViewPlus_1.2.0_android.apk\n';
const SUMS = new TextEncoder().encode(SUMS_TEXT);

function signatureFile(message: Uint8Array): string {
  return `${Buffer.from(ed.sign(message, SEED)).toString('base64')}\n`;
}

function reasonOf(fn: () => void): string | null {
  try {
    fn();
    return null;
  } catch (e) {
    return e instanceof UpdateVerifyError ? e.reason : `unexpected: ${String(e)}`;
  }
}

describe('base64', () => {
  it('decodes standard base64 with and without padding', () => {
    expect(toHex(decodeBase64('AAEC'))).toBe('000102');
    expect(toHex(decodeBase64('AAE='))).toBe('0001');
    expect(toHex(decodeBase64('AA=='))).toBe('00');
    expect(decodeBase64(PUBLIC_KEY)).toHaveLength(32);
  });

  it('rejects malformed input', () => {
    expect(() => decodeBase64('A')).toThrow('invalid base64');
    expect(() => decodeBase64('AA*=')).toThrow('invalid base64');
  });
});

describe('verifySumsSignature', () => {
  it('accepts the signature of the exact bytes', () => {
    expect(reasonOf(() => verifySumsSignature(SUMS, signatureFile(SUMS), PUBLIC_KEY))).toBeNull();
  });

  it('rejects a tampered SHA256SUMS', () => {
    const tampered = new TextEncoder().encode(SUMS_TEXT.replace('aaaa', 'aaab'));
    expect(reasonOf(() => verifySumsSignature(tampered, signatureFile(SUMS), PUBLIC_KEY))).toBe('bad_signature');
  });

  it('rejects garbage and wrong-length signatures', () => {
    expect(reasonOf(() => verifySumsSignature(SUMS, 'not base64!\n', PUBLIC_KEY))).toBe('bad_signature');
    expect(reasonOf(() => verifySumsSignature(SUMS, 'AAAA\n', PUBLIC_KEY))).toBe('bad_signature');
  });

  it('rejects everything while no release key is embedded', () => {
    expect(reasonOf(() => verifySumsSignature(SUMS, signatureFile(SUMS), ZERO_KEY))).toBe('no_key');
    expect(reasonOf(() => verifySumsSignature(SUMS, signatureFile(SUMS), 'short'))).toBe('no_key');
  });

  it('agrees with RFC 8032 test vector 1 (empty message)', () => {
    const pub = Buffer.from('d75a980182b10ab7d54bfed3c964073a0ee172f3daa62325af021a68f707511a', 'hex').toString('base64');
    const sig = Buffer.from(
      'e5564300c360ac729086e2cc806e828a84877f1eb8e5d974d873e065224901555fb8821590a33bacc61e39701cf9b46bd25bf5f0595bbe24655141438e7a100b',
      'hex',
    ).toString('base64');
    expect(reasonOf(() => verifySumsSignature(new Uint8Array(), `${sig}\n`, pub))).toBeNull();
  });
});

describe('SHA256SUMS', () => {
  it('parses sha256sum lines like internal/ghrelease.ParseSums', () => {
    const sums = parseSums(SUMS_TEXT + 'garbage line\n' + 'abc  short-hash\n');
    expect([...sums.keys()]).toEqual(['ovp-hub_1.2.0_linux_amd64.tar.gz', 'OmniViewPlus_1.2.0_android.apk']);
    expect(expectedSha256(sums, 'OmniViewPlus_1.2.0_android.apk')).toBe('b'.repeat(64));
  });

  it('reports a file that is not listed', () => {
    expect(reasonOf(() => expectedSha256(parseSums(SUMS_TEXT), 'OmniViewPlus_9.9.9_android.apk'))).toBe('not_listed');
  });

  it('compares digests case-insensitively and rejects a mismatch', () => {
    expect(reasonOf(() => assertSha256('B'.repeat(64), 'b'.repeat(64)))).toBeNull();
    expect(reasonOf(() => assertSha256('c'.repeat(64), 'b'.repeat(64)))).toBe('checksum');
  });
});
```

- [ ] **Step 2: 写失败的测试（发布查询）**

创建 `mobile/src/update/__tests__/release.test.ts`：

```ts
import {
  fetchBytes,
  fetchLatestRelease,
  LATEST_RELEASE_URL,
  mirrored,
  parseRelease,
  ReleaseError,
  type Fetcher,
} from '../release';

const RAW = {
  tag_name: 'v1.2.0',
  html_url: 'https://github.com/tsix2019/omniviewplus/releases/tag/v1.2.0',
  body: 'Notes',
  assets: [
    { name: 'SHA256SUMS', browser_download_url: 'https://github.com/x/SHA256SUMS', size: 100 },
    { name: 'OmniViewPlus_1.2.0_android.apk', browser_download_url: 'https://github.com/x/app.apk', size: 1000 },
  ],
};

function respond(body: unknown, ok = true, status = 200): ReturnType<Fetcher> {
  return Promise.resolve({
    ok,
    status,
    json: async () => body,
    arrayBuffer: async () => new TextEncoder().encode(String(body)).buffer as ArrayBuffer,
  });
}

describe('parseRelease', () => {
  it('reads the fields the app needs', () => {
    expect(parseRelease(RAW)).toEqual({
      version: '1.2.0',
      tag: 'v1.2.0',
      pageUrl: 'https://github.com/tsix2019/omniviewplus/releases/tag/v1.2.0',
      notes: 'Notes',
      assets: [
        { name: 'SHA256SUMS', url: 'https://github.com/x/SHA256SUMS', size: 100 },
        { name: 'OmniViewPlus_1.2.0_android.apk', url: 'https://github.com/x/app.apk', size: 1000 },
      ],
    });
  });

  it('accepts a release without notes', () => {
    expect(parseRelease({ ...RAW, body: null }).notes).toBe('');
  });

  it('rejects responses that are not a release', () => {
    for (const bad of [null, {}, { ...RAW, tag_name: 'latest' }, { ...RAW, assets: 'x' }]) {
      expect(() => parseRelease(bad)).toThrow(ReleaseError);
    }
  });
});

describe('fetchLatestRelease', () => {
  it('sends one plain request with no device or user information', async () => {
    const fetcher = jest.fn<ReturnType<Fetcher>, Parameters<Fetcher>>(() => respond(RAW));
    await fetchLatestRelease(fetcher);
    expect(fetcher).toHaveBeenCalledTimes(1);
    expect(fetcher).toHaveBeenCalledWith('https://api.github.com/repos/tsix2019/omniviewplus/releases/latest', {
      headers: { Accept: 'application/vnd.github+json', 'User-Agent': 'OmniViewPlus' },
    });
    expect(LATEST_RELEASE_URL).toBe('https://api.github.com/repos/tsix2019/omniviewplus/releases/latest');
  });

  it('maps failures to network and bad_response', async () => {
    await expect(fetchLatestRelease(() => respond({}, false, 403))).rejects.toMatchObject({ reason: 'network' });
    await expect(fetchLatestRelease(() => Promise.reject(new Error('offline')))).rejects.toMatchObject({ reason: 'network' });
    await expect(fetchLatestRelease(() => respond({ nope: true }))).rejects.toMatchObject({ reason: 'bad_response' });
  });
});

describe('downloads', () => {
  it('prefixes download URLs with the mirror only when one is set', () => {
    expect(mirrored('https://github.com/a/b', '')).toBe('https://github.com/a/b');
    expect(mirrored('https://github.com/a/b', 'https://mirror.example.com/')).toBe(
      'https://mirror.example.com/https://github.com/a/b',
    );
  });

  it('fetches bytes and fails on non-2xx', async () => {
    const bytes = await fetchBytes('https://x', () => respond('abc'));
    expect(new TextDecoder().decode(bytes)).toBe('abc');
    await expect(fetchBytes('https://x', () => respond('', false, 404))).rejects.toMatchObject({ reason: 'network' });
  });
});
```

- [ ] **Step 3: 运行测试，确认失败**

Run: `pnpm exec jest src/update/__tests__/verify.test.ts src/update/__tests__/release.test.ts`

Expected：两个文件都 FAIL（`Cannot find module '../base64'`、`'../release'`）。

- [ ] **Step 4: 写 `base64.ts`**

创建 `mobile/src/update/base64.ts`：

```ts
const ALPHABET = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';
const VALUES = new Map([...ALPHABET].map((c, i) => [c, i] as const));

/** Decodes standard (RFC 4648 section 4) base64; whitespace is ignored. */
export function decodeBase64(text: string): Uint8Array {
  const s = text.replace(/\s+/g, '');
  if (s.length % 4 !== 0 || !/^[A-Za-z0-9+/]*={0,2}$/.test(s)) throw new Error('invalid base64');
  const padding = s.endsWith('==') ? 2 : s.endsWith('=') ? 1 : 0;
  const out = new Uint8Array((s.length / 4) * 3 - padding);
  let o = 0;
  for (let i = 0; i < s.length; i += 4) {
    let n = 0;
    for (let j = 0; j < 4; j++) n = (n << 6) | (VALUES.get(s[i + j]) ?? 0);
    for (const shift of [16, 8, 0]) {
      if (o < out.length) out[o++] = (n >> shift) & 0xff;
    }
  }
  return out;
}

export function toHex(bytes: Uint8Array): string {
  let hex = '';
  for (const b of bytes) hex += b.toString(16).padStart(2, '0');
  return hex;
}
```

- [ ] **Step 5: 写 `verify.ts`**

创建 `mobile/src/update/verify.ts`：

```ts
import * as ed from '@noble/ed25519';
import { sha512 } from '@noble/hashes/sha2.js';

import { decodeBase64 } from './base64';

// noble-ed25519 v3 needs SHA-512 supplied. Hermes has no crypto.subtle, so the
// async variant is backed by the same synchronous implementation.
ed.hashes.sha512 = sha512;
ed.hashes.sha512Async = (message: Uint8Array) => Promise.resolve(sha512(message));

export type VerifyFailure = 'no_key' | 'bad_signature' | 'not_listed' | 'checksum';

export class UpdateVerifyError extends Error {
  readonly reason: VerifyFailure;

  constructor(reason: VerifyFailure) {
    super(`update verification failed: ${reason}`);
    this.name = 'UpdateVerifyError';
    this.reason = reason;
  }
}

function publicKey(base64: string): Uint8Array {
  let key: Uint8Array;
  try {
    key = decodeBase64(base64);
  } catch {
    throw new UpdateVerifyError('no_key');
  }
  // 32 zero bytes is the placeholder before the maintainer generates the key.
  if (key.length !== 32 || key.every((b) => b === 0)) throw new UpdateVerifyError('no_key');
  return key;
}

/** Checks SHA256SUMS.sig (base64 signature + newline) over the exact bytes of SHA256SUMS. */
export function verifySumsSignature(sums: Uint8Array, signatureFile: string, publicKeyBase64: string): void {
  const key = publicKey(publicKeyBase64);
  let signature: Uint8Array;
  try {
    signature = decodeBase64(signatureFile.trim());
  } catch {
    throw new UpdateVerifyError('bad_signature');
  }
  if (signature.length !== 64) throw new UpdateVerifyError('bad_signature');
  let ok = false;
  try {
    ok = ed.verify(signature, sums, key);
  } catch {
    ok = false;
  }
  if (!ok) throw new UpdateVerifyError('bad_signature');
}

/** "<hex>  <name>" or "<hex> *<name>" lines -> file name to lowercase hex. Malformed lines are skipped. */
export function parseSums(text: string): Map<string, string> {
  const out = new Map<string, string>();
  for (const line of text.split('\n')) {
    const fields = line.trim().split(/\s+/);
    if (fields.length !== 2 || fields[0].length !== 64) continue;
    out.set(fields[1].replace(/^\*/, ''), fields[0].toLowerCase());
  }
  return out;
}

export function expectedSha256(sums: Map<string, string>, fileName: string): string {
  const hex = sums.get(fileName);
  if (hex === undefined) throw new UpdateVerifyError('not_listed');
  return hex;
}

export function assertSha256(actualHex: string, expectedHex: string): void {
  if (actualHex.toLowerCase() !== expectedHex.toLowerCase()) throw new UpdateVerifyError('checksum');
}
```

- [ ] **Step 6: 写 `release.ts`**

创建 `mobile/src/update/release.ts`：

```ts
import { meta } from '@/config/meta';

import { valid } from './semver';

export const LATEST_RELEASE_URL = `https://api.github.com/repos/${meta.repo}/releases/latest`;

/** The only headers sent: no app version, device or user information. */
export const REQUEST_HEADERS: Readonly<Record<string, string>> = {
  Accept: 'application/vnd.github+json',
  'User-Agent': 'OmniViewPlus',
};

export interface ReleaseAsset {
  name: string;
  url: string;
  size: number;
}

export interface ReleaseInfo {
  /** Without the leading "v". */
  version: string;
  tag: string;
  pageUrl: string;
  notes: string;
  assets: ReleaseAsset[];
}

export interface FetchResponse {
  ok: boolean;
  status: number;
  json(): Promise<unknown>;
  arrayBuffer(): Promise<ArrayBuffer>;
}

export type Fetcher = (url: string, init?: { headers?: Record<string, string> }) => Promise<FetchResponse>;

export class ReleaseError extends Error {
  readonly reason: 'network' | 'bad_response';

  constructor(reason: 'network' | 'bad_response', message: string) {
    super(message);
    this.name = 'ReleaseError';
    this.reason = reason;
  }
}

// Looked up at call time so tests can replace the global.
const defaultFetcher: Fetcher = (url, init) => fetch(url, init) as unknown as Promise<FetchResponse>;

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null;
}

export function parseRelease(raw: unknown): ReleaseInfo {
  const bad = (why: string) => new ReleaseError('bad_response', `unexpected release response: ${why}`);
  if (!isRecord(raw)) throw bad('not an object');
  const { tag_name: tag, html_url: pageUrl, body, assets } = raw;
  if (typeof tag !== 'string' || !valid(tag)) throw bad('tag_name');
  if (typeof pageUrl !== 'string') throw bad('html_url');
  if (!Array.isArray(assets)) throw bad('assets');
  const parsed: ReleaseAsset[] = [];
  for (const a of assets) {
    if (!isRecord(a) || typeof a.name !== 'string' || typeof a.browser_download_url !== 'string') continue;
    parsed.push({ name: a.name, url: a.browser_download_url, size: typeof a.size === 'number' ? a.size : 0 });
  }
  return {
    version: tag.replace(/^v/, ''),
    tag,
    pageUrl,
    notes: typeof body === 'string' ? body : '',
    assets: parsed,
  };
}

export async function fetchLatestRelease(fetcher: Fetcher = defaultFetcher): Promise<ReleaseInfo> {
  let response: FetchResponse;
  try {
    response = await fetcher(LATEST_RELEASE_URL, { headers: { ...REQUEST_HEADERS } });
  } catch (e) {
    throw new ReleaseError('network', `release check failed: ${String(e)}`);
  }
  if (!response.ok) throw new ReleaseError('network', `release check failed: HTTP ${response.status}`);
  let raw: unknown;
  try {
    raw = await response.json();
  } catch {
    throw new ReleaseError('bad_response', 'release response is not JSON');
  }
  return parseRelease(raw);
}

export async function fetchBytes(url: string, fetcher: Fetcher = defaultFetcher): Promise<Uint8Array> {
  let response: FetchResponse;
  try {
    response = await fetcher(url, { headers: { 'User-Agent': REQUEST_HEADERS['User-Agent'] } });
  } catch (e) {
    throw new ReleaseError('network', `download failed: ${String(e)}`);
  }
  if (!response.ok) throw new ReleaseError('network', `download failed: HTTP ${response.status}`);
  return new Uint8Array(await response.arrayBuffer());
}

/** OVP_GITHUB_MIRROR semantics: "<mirror>/<original URL>" for downloads only. */
export function mirrored(url: string, mirror: string): string {
  const prefix = mirror.trim().replace(/\/+$/, '');
  return prefix === '' ? url : `${prefix}/${url}`;
}
```

- [ ] **Step 7: 运行测试，确认通过**

Run: `pnpm exec jest src/update && pnpm typecheck && pnpm lint`

Expected：`semver`、`verify`、`release` 三个测试文件 PASS；类型检查与 Lint 无错误。若 `verify.test.ts` 报 `hashes.sha512 not set`，说明 `verify.ts` 顶部的两行赋值没有执行，检查导入路径 `@noble/hashes/sha2.js` 是否带 `.js`。

- [ ] **Step 8: Commit**

```bash
git add mobile/src/update/base64.ts mobile/src/update/verify.ts mobile/src/update/release.ts mobile/src/update/__tests__/verify.test.ts mobile/src/update/__tests__/release.test.ts
git commit -m "feat(mobile): fetch the latest GitHub release and verify signed SHA256SUMS"
```

---

### Task 5: 检查更新流程与安卓安装

把上一任务的积木拼成「检查 → 提供 → 下载 → 校验 → 安装」。安卓 `direct` 渠道在**提供下载按钮之前**就下载并验签 `SHA256SUMS`，确认 APK 在列；点「下载并安装」后再核对 APK 的 SHA-256，一致才调起系统安装器。iOS 与无安装能力时只提供发布页链接。`store` 渠道（`features.inAppUpdate` 为假）不发任何请求。

本任务也一次性把本计划的全部**用户偏好**加进计划 2/3 的 `usePrefs`（计划 3 的约定：新偏好整文件替换 `src/stores/prefs.ts` 并同步 `partialize`、`__resetPrefsForTests()` 与 `prefs.test.ts`）：推送开关、最低级别、隐私模式、严重告警常驻、自动检查更新、下载镜像、每个服务端的小组件设备。不是偏好的运行结果（上次检查时间、每个服务端的推送注册结果）放在本计划自己的小 store 里。

**Files:**
- Modify: `mobile/src/stores/prefs.ts`、`mobile/src/stores/__tests__/prefs.test.ts`（都整文件替换，以计划 3 版本为底）
- Create: `mobile/src/update/store.ts`、`mobile/src/update/check.ts`、`mobile/src/update/install.ts`、`mobile/src/update/useUpdater.ts`
- Test: `mobile/src/update/__tests__/check.test.ts`、`mobile/src/update/__tests__/install.test.ts`、`mobile/src/update/__tests__/store.test.ts`

**Interfaces:**
- Consumes: 任务 4 的 `fetchLatestRelease`、`fetchBytes`、`mirrored`、`ReleaseError`、`ReleaseInfo`、`verifySumsSignature`、`parseSums`、`expectedSha256`、`UpdateVerifyError`、`toHex`；任务 3 的 `compare`、`isPrerelease`；计划 3 的 `src/stores/prefs.ts`（`themeMode`、`language`、`biometricLock` 与 setter，持久化键 `ovp.prefs.v1`）与 `prefs.test.ts`；`@/stores/hydration`（`useStoresHydrated`）；`@/api/types`（`Severity`）；`@/config/features`（`features.inAppUpdate`）；`@/config/meta`（`releasePublicKey`）；`expo-constants`（`expoConfig.version`）；`expo-file-system`（`File`、`Paths`）；`expo-crypto`（`digest`、`CryptoDigestAlgorithm`）；`expo-intent-launcher`（`startActivityAsync`）。
- Produces:
  - `@/stores/prefs` 新增（后续任务都用这些名字）：`type PushPrivacy = 'full' | 'generic'`；`MAX_WIDGET_DEVICES = 4`；字段 `pushEnabled`（默认 `false`）、`pushMinSeverity`（`'warning'`）、`pushPrivacy`（`'full'`）、`pushOngoing`（`true`）、`updateAutoCheck`（`true`）、`updateMirror`（`''`）、`widgetDevices: Record<string, number[]>`（`{}`，键为本地服务端 ID）；方法 `setPushEnabled`、`setPushMinSeverity`、`setPushPrivacy`、`setPushOngoing`、`setUpdateAutoCheck`、`setUpdateMirror`、`toggleWidgetDevice(hubId, deviceId): boolean`（该服务端已有 4 台时返回 `false`）、`forgetWidgetHub(hubId)`。全部字段都持久化。
  - `@/update/store`：`useUpdateStatus`（持久化键 `ovp.update.v1`）：`lastCheckAt: number`、`latestVersion: string | null`、`recordCheck(at: number, latestVersion: string | null)`；`AUTO_CHECK_INTERVAL_MS = 86_400_000`；`isValidMirror(v: string): boolean`；`autoCheckDue(autoCheck: boolean, lastCheckAt: number, now: number): boolean`。
  - `@/update/check`：`type CheckFailure = 'network' | 'bad_response' | VerifyFailure`；`type ApkOffer = { kind: 'apk'; version; pageUrl; notes; apkName; apkUrl; sha256 }`；`type PageOffer = { kind: 'page'; version; pageUrl; notes }`；`type UpdateOffer = ApkOffer | PageOffer`；`type CheckResult = { status: 'latest'; latestVersion: string } | { status: 'available'; offer: UpdateOffer } | { status: 'error'; reason: CheckFailure }`；`interface CheckDeps { canInstallApk: boolean; mirror: string; publicKey: string; fetchRelease(): Promise<ReleaseInfo>; fetchBytes(url: string): Promise<Uint8Array> }`；`apkAssetName(version)`；`checkForUpdate(current: string, deps: CheckDeps): Promise<CheckResult>`；`currentAppVersion(): string`；`defaultCheckDeps(): CheckDeps`；`autoCheckForUpdate(now?: number, deps?: CheckDeps): Promise<CheckResult | null>`。
  - `@/update/install`：`type InstallStage = 'downloading' | 'verifying' | 'installing'`；`class InstallError extends Error { reason: 'download' | 'checksum' | 'installer' }`；`interface InstallDeps { download(url, fileName): Promise<DownloadedFile>; sha256(bytes): Promise<string>; openInstaller(contentUri): Promise<void> }`；`downloadAndInstall(offer: ApkOffer, onStage: (s: InstallStage) => void, deps?: InstallDeps): Promise<void>`。
  - `@/update/useUpdater`：`type UpdaterState = { phase: 'idle' } | { phase: 'checking' } | { phase: 'result'; result: CheckResult } | { phase: 'installing'; offer: ApkOffer; stage: InstallStage } | { phase: 'installFailed'; offer: ApkOffer; reason: InstallError['reason'] }`；`interface Updater { state; check(): Promise<void>; install(offer: ApkOffer): Promise<void> }`；`useUpdater(): Updater`。

- [ ] **Step 1: 写失败的测试（检查流程）**

创建 `mobile/src/update/__tests__/check.test.ts`：

```ts
import { createHash } from 'node:crypto';

import * as ed from '@noble/ed25519';

import { apkAssetName, checkForUpdate, type CheckDeps } from '../check';
import { ReleaseError, type ReleaseInfo } from '../release';
import '../verify'; // configures noble's SHA-512 for ed.sign below

const SEED = Uint8Array.from({ length: 32 }, (_, i) => 255 - i);
const PUBLIC_KEY = Buffer.from(ed.getPublicKey(SEED)).toString('base64');
const APK = new TextEncoder().encode('fake apk');
const APK_SHA = createHash('sha256').update(APK).digest('hex');

function release(version: string, names: string[]): ReleaseInfo {
  return {
    version,
    tag: `v${version}`,
    pageUrl: `https://github.com/tsix2019/omniviewplus/releases/tag/v${version}`,
    notes: 'notes',
    assets: names.map((name) => ({ name, url: `https://github.com/dl/${name}`, size: 1 })),
  };
}

const ALL = (v: string) => [apkAssetName(v), 'SHA256SUMS', 'SHA256SUMS.sig'];

function deps(over: Partial<CheckDeps> & { sums?: string; sig?: string } = {}): CheckDeps & { fetchBytes: jest.Mock } {
  const sums = over.sums ?? `${APK_SHA}  ${apkAssetName('1.3.0')}\n`;
  const sumsBytes = new TextEncoder().encode(sums);
  const sig = over.sig ?? `${Buffer.from(ed.sign(sumsBytes, SEED)).toString('base64')}\n`;
  const files: Record<string, Uint8Array> = {
    'https://github.com/dl/SHA256SUMS': sumsBytes,
    'https://github.com/dl/SHA256SUMS.sig': new TextEncoder().encode(sig),
  };
  const fetchBytes = jest.fn(async (url: string) => {
    const key = url.replace(/^https:\/\/mirror\.example\.com\//, '');
    if (!files[key]) throw new ReleaseError('network', `404 ${url}`);
    return files[key];
  });
  return {
    canInstallApk: true,
    mirror: '',
    publicKey: PUBLIC_KEY,
    fetchRelease: async () => release('1.3.0', ALL('1.3.0')),
    ...over,
    fetchBytes,
  };
}

describe('checkForUpdate', () => {
  it('names the APK after the version', () => {
    expect(apkAssetName('1.3.0')).toBe('OmniViewPlus_1.3.0_android.apk');
  });

  it('reports the latest version when nothing newer exists', async () => {
    await expect(checkForUpdate('1.3.0', deps())).resolves.toEqual({ status: 'latest', latestVersion: '1.3.0' });
    await expect(checkForUpdate('1.4.0', deps())).resolves.toEqual({ status: 'latest', latestVersion: '1.3.0' });
  });

  it('ignores pre-releases', async () => {
    const d = deps({ fetchRelease: async () => release('1.4.0-rc.1', ALL('1.4.0-rc.1')) });
    await expect(checkForUpdate('1.3.0', d)).resolves.toEqual({ status: 'latest', latestVersion: '1.3.0' });
  });

  it('offers a verified APK on Android', async () => {
    const d = deps();
    const result = await checkForUpdate('1.2.0', d);
    expect(result).toEqual({
      status: 'available',
      offer: {
        kind: 'apk',
        version: '1.3.0',
        pageUrl: 'https://github.com/tsix2019/omniviewplus/releases/tag/v1.3.0',
        notes: 'notes',
        apkName: 'OmniViewPlus_1.3.0_android.apk',
        apkUrl: 'https://github.com/dl/OmniViewPlus_1.3.0_android.apk',
        sha256: APK_SHA,
      },
    });
  });

  it('downloads through the mirror but never sends the API request there', async () => {
    const d = deps({ mirror: 'https://mirror.example.com' });
    const result = await checkForUpdate('1.2.0', d);
    expect(d.fetchBytes).toHaveBeenCalledWith('https://mirror.example.com/https://github.com/dl/SHA256SUMS');
    expect(result).toMatchObject({
      offer: { apkUrl: 'https://mirror.example.com/https://github.com/dl/OmniViewPlus_1.3.0_android.apk' },
    });
  });

  it('refuses when the signature does not verify', async () => {
    const d = deps({ sig: `${Buffer.alloc(64, 1).toString('base64')}\n` });
    await expect(checkForUpdate('1.2.0', d)).resolves.toEqual({ status: 'error', reason: 'bad_signature' });
  });

  it('refuses when the APK is not in the signed list', async () => {
    const d = deps({ sums: `${APK_SHA}  something-else.apk\n` });
    await expect(checkForUpdate('1.2.0', d)).resolves.toEqual({ status: 'error', reason: 'not_listed' });
  });

  it('refuses while the build has no release key', async () => {
    const d = deps({ publicKey: 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=' });
    await expect(checkForUpdate('1.2.0', d)).resolves.toEqual({ status: 'error', reason: 'no_key' });
  });

  it('offers only the release page without install support or before the files are uploaded', async () => {
    const ios = await checkForUpdate('1.2.0', deps({ canInstallApk: false }));
    expect(ios).toEqual({
      status: 'available',
      offer: { kind: 'page', version: '1.3.0', pageUrl: 'https://github.com/tsix2019/omniviewplus/releases/tag/v1.3.0', notes: 'notes' },
    });
    const early = await checkForUpdate('1.2.0', deps({ fetchRelease: async () => release('1.3.0', []) }));
    expect(early).toMatchObject({ status: 'available', offer: { kind: 'page' } });
  });

  it('maps a failed API request', async () => {
    const d = deps({
      fetchRelease: async () => {
        throw new ReleaseError('network', 'offline');
      },
    });
    await expect(checkForUpdate('1.2.0', d)).resolves.toEqual({ status: 'error', reason: 'network' });
  });
});
```

- [ ] **Step 2: 写失败的测试（安装与偏好）**

创建 `mobile/src/update/__tests__/install.test.ts`：

```ts
import { createHash } from 'node:crypto';

import type { ApkOffer } from '../check';
import { downloadAndInstall, InstallError, type InstallDeps, type InstallStage } from '../install';

const APK = new TextEncoder().encode('fake apk');
const OFFER: ApkOffer = {
  kind: 'apk',
  version: '1.3.0',
  pageUrl: 'https://github.com/x',
  notes: '',
  apkName: 'OmniViewPlus_1.3.0_android.apk',
  apkUrl: 'https://github.com/dl/OmniViewPlus_1.3.0_android.apk',
  sha256: createHash('sha256').update(APK).digest('hex'),
};

function deps(bytes: Uint8Array) {
  const file = { bytes: jest.fn(async () => bytes), delete: jest.fn(), contentUri: 'content://apk' };
  const d: InstallDeps = {
    download: jest.fn(async () => file),
    sha256: async (b) => createHash('sha256').update(b).digest('hex'),
    openInstaller: jest.fn(async () => undefined),
  };
  return { d, file };
}

describe('downloadAndInstall', () => {
  it('installs a file whose SHA-256 matches the signed list', async () => {
    const { d } = deps(APK);
    const stages: InstallStage[] = [];
    await downloadAndInstall(OFFER, (s) => stages.push(s), d);
    expect(d.download).toHaveBeenCalledWith(OFFER.apkUrl, OFFER.apkName);
    expect(d.openInstaller).toHaveBeenCalledWith('content://apk');
    expect(stages).toEqual(['downloading', 'verifying', 'installing']);
  });

  it('deletes a tampered file and never opens the installer', async () => {
    const { d, file } = deps(new TextEncoder().encode('tampered apk'));
    await expect(downloadAndInstall(OFFER, () => undefined, d)).rejects.toMatchObject({ reason: 'checksum' });
    expect(file.delete).toHaveBeenCalled();
    expect(d.openInstaller).not.toHaveBeenCalled();
  });

  it('reports download and installer failures', async () => {
    const failing: InstallDeps = {
      download: async () => {
        throw new Error('HTTP 404');
      },
      sha256: async () => '',
      openInstaller: async () => undefined,
    };
    await expect(downloadAndInstall(OFFER, () => undefined, failing)).rejects.toBeInstanceOf(InstallError);
    await expect(downloadAndInstall(OFFER, () => undefined, failing)).rejects.toMatchObject({ reason: 'download' });

    const { d } = deps(APK);
    d.openInstaller = async () => {
      throw new Error('no activity');
    };
    await expect(downloadAndInstall(OFFER, () => undefined, d)).rejects.toMatchObject({ reason: 'installer' });
  });
});
```

创建 `mobile/src/update/__tests__/store.test.ts`：

```ts
import { autoCheckDue, AUTO_CHECK_INTERVAL_MS, isValidMirror, useUpdateStatus } from '../store';

describe('update status', () => {
  it('checks at most once a day and never when switched off', () => {
    expect(autoCheckDue(true, 0, 1)).toBe(true);
    expect(autoCheckDue(true, 1000, 1000 + AUTO_CHECK_INTERVAL_MS - 1)).toBe(false);
    expect(autoCheckDue(true, 1000, 1000 + AUTO_CHECK_INTERVAL_MS)).toBe(true);
    expect(autoCheckDue(false, 0, 1e13)).toBe(false);
  });

  it('records checks', () => {
    expect(useUpdateStatus.getState()).toMatchObject({ lastCheckAt: 0, latestVersion: null });
    useUpdateStatus.getState().recordCheck(5, '1.3.0');
    expect(useUpdateStatus.getState()).toMatchObject({ lastCheckAt: 5, latestVersion: '1.3.0' });
  });

  it('accepts an empty mirror or an http(s) prefix', () => {
    expect(isValidMirror('')).toBe(true);
    expect(isValidMirror('https://mirror.example.com/')).toBe(true);
    expect(isValidMirror('http://10.0.0.2:8080')).toBe(true);
    expect(isValidMirror('ftp://x')).toBe(false);
    expect(isValidMirror('mirror.example.com')).toBe(false);
  });
});
```

把 `mobile/src/stores/__tests__/prefs.test.ts` 整个替换为（计划 3 的三个用例保留，持久化断言加上新字段，另加小组件设备的用例）：

```ts
import AsyncStorage from '@react-native-async-storage/async-storage';
import { renderHook, waitFor } from '@testing-library/react-native';

import { useStoresHydrated } from '../hydration';
import { __resetPrefsForTests, MAX_WIDGET_DEVICES, usePrefs } from '../prefs';

beforeEach(async () => {
  __resetPrefsForTests();
  await AsyncStorage.clear();
});

describe('prefs store', () => {
  it('defaults to following the system without an app lock', () => {
    expect(usePrefs.getState().themeMode).toBe('system');
    expect(usePrefs.getState().language).toBe('system');
    expect(usePrefs.getState().biometricLock).toBe(false);
  });

  it('has push off, daily update checks and no widget devices by default', () => {
    expect(usePrefs.getState()).toMatchObject({
      pushEnabled: false,
      pushMinSeverity: 'warning',
      pushPrivacy: 'full',
      pushOngoing: true,
      updateAutoCheck: true,
      updateMirror: '',
      widgetDevices: {},
    });
  });

  it('persists changes', async () => {
    usePrefs.getState().setThemeMode('dark');
    usePrefs.getState().setLanguage('zh-CN');
    usePrefs.getState().setBiometricLock(true);
    usePrefs.getState().setPushEnabled(true);
    usePrefs.getState().setPushMinSeverity('critical');
    usePrefs.getState().setPushPrivacy('generic');
    usePrefs.getState().setPushOngoing(false);
    usePrefs.getState().setUpdateAutoCheck(false);
    usePrefs.getState().setUpdateMirror(' https://mirror.example.com ');
    usePrefs.getState().toggleWidgetDevice('h1', 3);
    expect(usePrefs.getState()).toMatchObject({ themeMode: 'dark', language: 'zh-CN', biometricLock: true });

    const persisted = JSON.parse((await AsyncStorage.getItem('ovp.prefs.v1')) ?? '{}');
    expect(persisted.state).toEqual({
      themeMode: 'dark',
      language: 'zh-CN',
      biometricLock: true,
      pushEnabled: true,
      pushMinSeverity: 'critical',
      pushPrivacy: 'generic',
      pushOngoing: false,
      updateAutoCheck: false,
      updateMirror: 'https://mirror.example.com',
      widgetDevices: { h1: [3] },
    });
  });

  it('keeps up to four widget devices per hub', () => {
    const prefs = usePrefs.getState();
    for (let id = 1; id <= MAX_WIDGET_DEVICES; id++) expect(prefs.toggleWidgetDevice('h1', id)).toBe(true);
    expect(usePrefs.getState().toggleWidgetDevice('h1', 99)).toBe(false);
    expect(usePrefs.getState().toggleWidgetDevice('h2', 99)).toBe(true);
    expect(usePrefs.getState().toggleWidgetDevice('h1', 2)).toBe(true);
    expect(usePrefs.getState().widgetDevices).toEqual({ h1: [1, 3, 4], h2: [99] });
    usePrefs.getState().forgetWidgetHub('h1');
    expect(usePrefs.getState().widgetDevices).toEqual({ h2: [99] });
  });
});

describe('useStoresHydrated', () => {
  it('becomes true once both stores have read AsyncStorage', async () => {
    const { result } = await renderHook(() => useStoresHydrated());
    await waitFor(() => expect(result.current).toBe(true));
  });
});
```

Run: `pnpm exec jest src/update src/stores/__tests__/prefs.test.ts`

Expected：`check.test.ts`、`install.test.ts`、`store.test.ts` FAIL（模块不存在）；`prefs.test.ts` FAIL（`setPushEnabled is not a function`、`MAX_WIDGET_DEVICES` 未导出）；任务 3、4 的测试仍 PASS。

- [ ] **Step 3: 替换 `prefs.ts`，写 `update/store.ts`**

把 `mobile/src/stores/prefs.ts` 整个替换为（前三个字段与计划 3 相同；若接缝 S4 显示计划 3 之后又有别的计划加过字段，保留它们并同样写进 `partialize` 与重置函数）：

```ts
import AsyncStorage from '@react-native-async-storage/async-storage';
import { create } from 'zustand';
import { createJSONStorage, persist } from 'zustand/middleware';

import type { Severity } from '@/api/types';

export type ThemeMode = 'system' | 'light' | 'dark';
export type LanguagePref = 'system' | 'zh-CN' | 'en';
export type PushPrivacy = 'full' | 'generic';

/** The devices widget shows at most this many devices of a hub. */
export const MAX_WIDGET_DEVICES = 4;

export interface PrefsState {
  themeMode: ThemeMode;
  language: LanguagePref;
  /** Ask for Face ID / Touch ID / fingerprint on a cold start and after 5 minutes away. */
  biometricLock: boolean;
  /** Push notifications switched on by the user. */
  pushEnabled: boolean;
  pushMinSeverity: Severity;
  pushPrivacy: PushPrivacy;
  /** Live Activity (iOS) or ongoing notification (Android) while a critical alert fires. */
  pushOngoing: boolean;
  /** Check GitHub for a new version at most once a day when the app starts. */
  updateAutoCheck: boolean;
  /** Download mirror prefix, same meaning as OVP_GITHUB_MIRROR on the hub. */
  updateMirror: string;
  /** Devices of the devices widget, per local hub id. */
  widgetDevices: Record<string, number[]>;
  setThemeMode(mode: ThemeMode): void;
  setLanguage(language: LanguagePref): void;
  setBiometricLock(enabled: boolean): void;
  setPushEnabled(enabled: boolean): void;
  setPushMinSeverity(severity: Severity): void;
  setPushPrivacy(privacy: PushPrivacy): void;
  setPushOngoing(enabled: boolean): void;
  setUpdateAutoCheck(enabled: boolean): void;
  setUpdateMirror(mirror: string): void;
  /** Adds or removes a widget device; false when the hub already has MAX_WIDGET_DEVICES. */
  toggleWidgetDevice(hubId: string, deviceId: number): boolean;
  forgetWidgetHub(hubId: string): void;
}

const DEFAULTS = {
  themeMode: 'system' as ThemeMode,
  language: 'system' as LanguagePref,
  biometricLock: false,
  pushEnabled: false,
  pushMinSeverity: 'warning' as Severity,
  pushPrivacy: 'full' as PushPrivacy,
  pushOngoing: true,
  updateAutoCheck: true,
  updateMirror: '',
  widgetDevices: {} as Record<string, number[]>,
};

// Non-secret preferences. zustand merges the persisted object over the
// defaults, so new fields need no migration.
export const usePrefs = create<PrefsState>()(
  persist(
    (set, get) => ({
      ...DEFAULTS,
      setThemeMode: (themeMode) => set({ themeMode }),
      setLanguage: (language) => set({ language }),
      setBiometricLock: (biometricLock) => set({ biometricLock }),
      setPushEnabled: (pushEnabled) => set({ pushEnabled }),
      setPushMinSeverity: (pushMinSeverity) => set({ pushMinSeverity }),
      setPushPrivacy: (pushPrivacy) => set({ pushPrivacy }),
      setPushOngoing: (pushOngoing) => set({ pushOngoing }),
      setUpdateAutoCheck: (updateAutoCheck) => set({ updateAutoCheck }),
      setUpdateMirror: (mirror) => set({ updateMirror: mirror.trim() }),
      toggleWidgetDevice: (hubId, deviceId) => {
        const current = get().widgetDevices[hubId] ?? [];
        let next: number[];
        if (current.includes(deviceId)) next = current.filter((id) => id !== deviceId);
        else if (current.length >= MAX_WIDGET_DEVICES) return false;
        else next = [...current, deviceId];
        set({ widgetDevices: { ...get().widgetDevices, [hubId]: next } });
        return true;
      },
      forgetWidgetHub: (hubId) => {
        const widgetDevices = { ...get().widgetDevices };
        delete widgetDevices[hubId];
        set({ widgetDevices });
      },
    }),
    {
      name: 'ovp.prefs.v1',
      version: 1,
      storage: createJSONStorage(() => AsyncStorage),
      partialize: (state) => ({
        themeMode: state.themeMode,
        language: state.language,
        biometricLock: state.biometricLock,
        pushEnabled: state.pushEnabled,
        pushMinSeverity: state.pushMinSeverity,
        pushPrivacy: state.pushPrivacy,
        pushOngoing: state.pushOngoing,
        updateAutoCheck: state.updateAutoCheck,
        updateMirror: state.updateMirror,
        widgetDevices: state.widgetDevices,
      }),
    },
  ),
);

export function __resetPrefsForTests(): void {
  usePrefs.setState({ ...DEFAULTS, widgetDevices: {} });
}
```

创建 `mobile/src/update/store.ts`：

```ts
import AsyncStorage from '@react-native-async-storage/async-storage';
import { create } from 'zustand';
import { createJSONStorage, persist } from 'zustand/middleware';

export const AUTO_CHECK_INTERVAL_MS = 24 * 60 * 60 * 1000;

/** Result of the last successful check; the preferences live in usePrefs. */
export interface UpdateStatusState {
  lastCheckAt: number;
  latestVersion: string | null;
  recordCheck(at: number, latestVersion: string | null): void;
}

export const useUpdateStatus = create<UpdateStatusState>()(
  persist(
    (set) => ({
      lastCheckAt: 0,
      latestVersion: null,
      recordCheck: (lastCheckAt, latestVersion) => set({ lastCheckAt, latestVersion }),
    }),
    {
      name: 'ovp.update.v1',
      version: 1,
      storage: createJSONStorage(() => AsyncStorage),
      partialize: (s) => ({ lastCheckAt: s.lastCheckAt, latestVersion: s.latestVersion }),
    },
  ),
);

export function isValidMirror(value: string): boolean {
  const v = value.trim();
  return v === '' || /^https?:\/\/[^\s/]+/.test(v);
}

export function autoCheckDue(autoCheck: boolean, lastCheckAt: number, now: number): boolean {
  return autoCheck && now - lastCheckAt >= AUTO_CHECK_INTERVAL_MS;
}
```

- [ ] **Step 4: 写 `check.ts`**

创建 `mobile/src/update/check.ts`：

```ts
import Constants from 'expo-constants';
import { Platform } from 'react-native';

import { features } from '@/config/features';
import { meta } from '@/config/meta';

import { usePrefs } from '@/stores/prefs';

import { fetchBytes, fetchLatestRelease, mirrored, ReleaseError, type ReleaseInfo } from './release';
import { compare, isPrerelease } from './semver';
import { autoCheckDue, useUpdateStatus } from './store';
import { expectedSha256, parseSums, UpdateVerifyError, verifySumsSignature, type VerifyFailure } from './verify';

export type CheckFailure = 'network' | 'bad_response' | VerifyFailure;

export interface PageOffer {
  kind: 'page';
  version: string;
  pageUrl: string;
  notes: string;
}

export interface ApkOffer {
  kind: 'apk';
  version: string;
  pageUrl: string;
  notes: string;
  apkName: string;
  /** Already prefixed with the download mirror. */
  apkUrl: string;
  /** Lowercase hex SHA-256 taken from the verified SHA256SUMS. */
  sha256: string;
}

export type UpdateOffer = ApkOffer | PageOffer;

export type CheckResult =
  | { status: 'latest'; latestVersion: string }
  | { status: 'available'; offer: UpdateOffer }
  | { status: 'error'; reason: CheckFailure };

export interface CheckDeps {
  /** Android direct builds only: the app may download and install an APK. */
  canInstallApk: boolean;
  mirror: string;
  publicKey: string;
  fetchRelease(): Promise<ReleaseInfo>;
  fetchBytes(url: string): Promise<Uint8Array>;
}

export function apkAssetName(version: string): string {
  return `OmniViewPlus_${version}_android.apk`;
}

export async function checkForUpdate(current: string, deps: CheckDeps): Promise<CheckResult> {
  let release: ReleaseInfo;
  try {
    release = await deps.fetchRelease();
  } catch (e) {
    return { status: 'error', reason: e instanceof ReleaseError ? e.reason : 'network' };
  }
  if (isPrerelease(release.version) || compare(release.version, current) <= 0) {
    return { status: 'latest', latestVersion: isPrerelease(release.version) ? current : release.version };
  }
  const page: PageOffer = { kind: 'page', version: release.version, pageUrl: release.pageUrl, notes: release.notes };
  if (!deps.canInstallApk) return { status: 'available', offer: page };

  const find = (name: string) => release.assets.find((a) => a.name === name);
  const apkName = apkAssetName(release.version);
  const apk = find(apkName);
  const sums = find('SHA256SUMS');
  const sig = find('SHA256SUMS.sig');
  // The release exists a few minutes before its files are uploaded.
  if (!apk || !sums || !sig) return { status: 'available', offer: page };

  try {
    const sumsBytes = await deps.fetchBytes(mirrored(sums.url, deps.mirror));
    const sigBytes = await deps.fetchBytes(mirrored(sig.url, deps.mirror));
    verifySumsSignature(sumsBytes, new TextDecoder().decode(sigBytes), deps.publicKey);
    const sha256 = expectedSha256(parseSums(new TextDecoder().decode(sumsBytes)), apkName);
    return {
      status: 'available',
      offer: { ...page, kind: 'apk', apkName, apkUrl: mirrored(apk.url, deps.mirror), sha256 },
    };
  } catch (e) {
    if (e instanceof UpdateVerifyError) return { status: 'error', reason: e.reason };
    return { status: 'error', reason: e instanceof ReleaseError ? e.reason : 'network' };
  }
}

export function currentAppVersion(): string {
  return Constants.expoConfig?.version ?? '0.0.0';
}

export function defaultCheckDeps(): CheckDeps {
  return {
    canInstallApk: Platform.OS === 'android' && features.inAppUpdate,
    mirror: usePrefs.getState().updateMirror,
    publicKey: meta.releasePublicKey,
    fetchRelease: () => fetchLatestRelease(),
    fetchBytes: (url) => fetchBytes(url),
  };
}

/**
 * Launch-time check: at most once a day, never in the store channel, and not
 * at all when the user turned it off. Returns null when it did not run.
 */
export async function autoCheckForUpdate(now: number = Date.now(), deps?: CheckDeps): Promise<CheckResult | null> {
  if (!features.inAppUpdate) return null;
  const status = useUpdateStatus.getState();
  if (!autoCheckDue(usePrefs.getState().updateAutoCheck, status.lastCheckAt, now)) return null;
  const result = await checkForUpdate(currentAppVersion(), deps ?? defaultCheckDeps());
  if (result.status !== 'error') {
    status.recordCheck(now, result.status === 'latest' ? result.latestVersion : result.offer.version);
  }
  return result;
}
```

- [ ] **Step 5: 写 `install.ts`**

创建 `mobile/src/update/install.ts`：

```ts
import { CryptoDigestAlgorithm, digest } from 'expo-crypto';
import { File, Paths } from 'expo-file-system';
import { startActivityAsync } from 'expo-intent-launcher';

import { toHex } from './base64';
import type { ApkOffer } from './check';

export type InstallStage = 'downloading' | 'verifying' | 'installing';

export class InstallError extends Error {
  readonly reason: 'download' | 'checksum' | 'installer';

  constructor(reason: 'download' | 'checksum' | 'installer', message: string) {
    super(message);
    this.name = 'InstallError';
    this.reason = reason;
  }
}

export interface DownloadedFile {
  bytes(): Promise<Uint8Array>;
  delete(): void;
  /** content:// URI the package installer may read. */
  contentUri: string;
}

export interface InstallDeps {
  download(url: string, fileName: string): Promise<DownloadedFile>;
  sha256(bytes: Uint8Array): Promise<string>;
  openInstaller(contentUri: string): Promise<void>;
}

const APK_MIME = 'application/vnd.android.package-archive';
const FLAG_GRANT_READ_URI_PERMISSION = 1;

export const defaultInstallDeps: InstallDeps = {
  async download(url, fileName) {
    const target = new File(Paths.cache, fileName);
    if (target.exists) target.delete();
    return File.downloadFileAsync(url, target);
  },
  async sha256(bytes) {
    // The cast only bridges TypeScript's ArrayBufferLike vs ArrayBuffer generics.
    return toHex(new Uint8Array(await digest(CryptoDigestAlgorithm.SHA256, bytes as unknown as BufferSource)));
  },
  async openInstaller(contentUri) {
    // Without "install unknown apps" permission the system installer shows
    // its own prompt that leads to the setting.
    await startActivityAsync('android.intent.action.VIEW', {
      data: contentUri,
      type: APK_MIME,
      flags: FLAG_GRANT_READ_URI_PERMISSION,
    });
  },
};

export async function downloadAndInstall(
  offer: ApkOffer,
  onStage: (stage: InstallStage) => void,
  deps: InstallDeps = defaultInstallDeps,
): Promise<void> {
  onStage('downloading');
  let file: DownloadedFile;
  try {
    file = await deps.download(offer.apkUrl, offer.apkName);
  } catch (e) {
    throw new InstallError('download', `download failed: ${String(e)}`);
  }

  onStage('verifying');
  const actual = await deps.sha256(await file.bytes());
  if (actual.toLowerCase() !== offer.sha256.toLowerCase()) {
    file.delete();
    throw new InstallError('checksum', 'the downloaded file does not match SHA256SUMS');
  }

  onStage('installing');
  try {
    await deps.openInstaller(file.contentUri);
  } catch (e) {
    throw new InstallError('installer', `could not open the installer: ${String(e)}`);
  }
}
```

- [ ] **Step 6: 写 `useUpdater.ts`**

创建 `mobile/src/update/useUpdater.ts`：

```ts
import { useCallback, useState } from 'react';

import { checkForUpdate, currentAppVersion, defaultCheckDeps, type ApkOffer, type CheckResult } from './check';
import { downloadAndInstall, InstallError, type InstallStage } from './install';
import { useUpdateStatus } from './store';

export type UpdaterState =
  | { phase: 'idle' }
  | { phase: 'checking' }
  | { phase: 'result'; result: CheckResult }
  | { phase: 'installing'; offer: ApkOffer; stage: InstallStage }
  | { phase: 'installFailed'; offer: ApkOffer; reason: InstallError['reason'] };

export interface Updater {
  state: UpdaterState;
  check(): Promise<void>;
  install(offer: ApkOffer): Promise<void>;
}

export function useUpdater(): Updater {
  const [state, setState] = useState<UpdaterState>({ phase: 'idle' });

  const check = useCallback(async () => {
    setState({ phase: 'checking' });
    const result = await checkForUpdate(currentAppVersion(), defaultCheckDeps());
    if (result.status !== 'error') {
      useUpdateStatus
        .getState()
        .recordCheck(Date.now(), result.status === 'latest' ? result.latestVersion : result.offer.version);
    }
    setState({ phase: 'result', result });
  }, []);

  const install = useCallback(async (offer: ApkOffer) => {
    try {
      await downloadAndInstall(offer, (stage) => setState({ phase: 'installing', offer, stage }));
      setState({ phase: 'result', result: { status: 'available', offer } });
    } catch (e) {
      setState({ phase: 'installFailed', offer, reason: e instanceof InstallError ? e.reason : 'installer' });
    }
  }, []);

  return { state, check, install };
}
```

- [ ] **Step 7: 运行测试，确认通过**

Run: `pnpm exec jest src/update src/stores && pnpm typecheck && pnpm lint`

Expected：`src/update` 下 6 个测试文件与 `src/stores` 的测试（含新的 `prefs.test.ts`、计划 3 的锁屏相关测试）全部 PASS；无类型或 Lint 错误。

- [ ] **Step 8: Commit**

```bash
git add mobile/src/update mobile/src/stores/prefs.ts mobile/src/stores/__tests__/prefs.test.ts
git commit -m "feat(mobile): check for updates and install verified APKs in the direct channel"
```

---

### Task 6: 推送能力、偏好与注册

判断这台手机这个构建能不能收原生推送（安卓要有 FCM，iOS 要有 `aps-environment`），管理权限与原生令牌，并对每个已添加的服务端 `PUT /api/v1/mobile/push`。偏好（`usePrefs` 的 `pushEnabled`、`pushMinSeverity`、`pushPrivacy`、`pushOngoing`，任务 5 已加）对所有服务端相同，每个服务端的注册结果记在本任务的 `usePushStatus` 里。安卓通知渠道在请求权限之前创建（安卓 13+ 的要求）。

**Files:**
- Create: `mobile/src/stores/whenHydrated.ts`、`mobile/src/push/constants.ts`、`mobile/src/push/channels.ts`、`mobile/src/push/store.ts`、`mobile/src/push/capability.ts`、`mobile/src/push/nativeToken.ts`、`mobile/src/push/register.ts`
- Modify: `mobile/src/i18n/en.json`、`mobile/src/i18n/zh-CN.json`（各追加顶层对象 `push`）
- Test: `mobile/src/stores/__tests__/whenHydrated.test.ts`、`mobile/src/push/__tests__/capability.test.ts`、`mobile/src/push/__tests__/nativeToken.test.ts`、`mobile/src/push/__tests__/register.test.ts`、`mobile/src/push/__tests__/channels.test.ts`

**Interfaces:**
- Consumes: `@/config/features`（`features.push`）；`expo-constants`（`extra.fcm`）；`expo-application`（`getIosPushNotificationServiceEnvironmentAsync`）；`expo-notifications`（`getPermissionsAsync`、`requestPermissionsAsync`、`getDevicePushTokenAsync`、`setNotificationChannelAsync`、`AndroidImportance`）；`@/stores/hubs`（`useHubs`、`HubRecord`）；任务 5 的 `@/stores/prefs`（`usePrefs`：`pushEnabled`、`pushMinSeverity`、`pushPrivacy`、`setPushEnabled`、`setPushMinSeverity`、`setPushPrivacy`；`PushPrivacy`）；`@/api/session`（`apiForHub`）；`@/api/client`（`ApiClient`，`put<T>(path, body)`）；`@/api/errorKey`（`apiErrorKey`）；`@/api/types`（`Severity`）；`@/i18n`（默认导出 i18next 实例）；服务端 `PUT /api/v1/mobile/push`（`MobilePushRequest` → `MobilePushStatus {registered, push_available}`）。
- Produces:
  - `@/stores/whenHydrated`：`whenHydrated(store: { persist: { hasHydrated(): boolean; onFinishHydration(fn: () => void): () => void } }): Promise<void>`。
  - `@/push/constants`：`CHANNEL_ALERTS = 'ovp_alerts'`、`CHANNEL_CRITICAL = 'ovp_critical'`、`CHANNEL_ONGOING = 'ovp_ongoing'`、`CATEGORY_ALERT_FIRED = 'OVP_ALERT_FIRED'`、`ACTION_ACK = 'ack'`；`type Translate = (key: string, options?: Record<string, unknown>) => string`。
  - `@/push/channels`：`setupNotificationChannels(t: Translate, os?: string): Promise<void>`。
  - `@/push/store`：`interface HubPushState { registered: boolean; pushAvailable: boolean; error: string | null; at: number }`；`usePushStatus`（持久化键 `ovp.pushStatus.v1`）：`hubs: Record<string, HubPushState>`、`setHubState(hubId, state)`、`forgetHub(hubId)`。
  - `@/push/capability`：`type PushCapability = 'ok' | 'disabled' | 'noFcm' | 'noApns'`；`type ApnsEnv = '' | 'production' | 'sandbox'`；`pushCapability(input: { os: string; featureEnabled: boolean; fcmConfigured: boolean; apsEnvironment: 'development' | 'production' | null }): PushCapability`；`apnsEnvFor(aps): ApnsEnv`；`interface PushEnvironment { capability: PushCapability; apnsEnv: ApnsEnv }`；`detectPushEnvironment(os?: string): Promise<PushEnvironment>`。
  - `@/push/nativeToken`：`interface NativePushToken { provider: 'apns' | 'fcm'; token: string; env: ApnsEnv }`；`toNativePushToken(raw: { type: string; data: unknown }, apnsEnv: ApnsEnv): NativePushToken`；`getNativePushToken(apnsEnv: ApnsEnv): Promise<NativePushToken>`。
  - `@/push/register`：`interface PushBody { provider: '' | 'apns' | 'fcm'; token: string; env: ApnsEnv; min_severity: Severity; privacy: PushPrivacy }`；`pushBody(token, prefs: { minSeverity; privacy })`；`registerHub(api, body, now): Promise<HubPushState>`；`interface SyncDeps`、`syncHubs(token, prefs, deps?)`；`notificationPermission(ask: boolean): Promise<boolean>`；`type EnableOutcome = 'enabled' | 'denied' | 'unsupported' | 'failed'`；`interface PushDeps { detect; permission; token; channels; sync }`；`defaultPushDeps`；`enablePush(deps?): Promise<EnableOutcome>`；`disablePush(deps?): Promise<void>`；`refreshPushRegistration(deps?): Promise<void>`；`changePushPreferences(patch: { minSeverity?: Severity; privacy?: PushPrivacy }, deps?): Promise<void>`。

- [ ] **Step 1: 加语言包区域 `push`**

在 `mobile/src/i18n/en.json` 的顶层对象末尾追加（给前一个顶层对象的 `}` 后补逗号）：

```json
  "push": {
    "channelAlerts": "Alerts",
    "channelCritical": "Critical alerts",
    "channelOngoing": "Ongoing critical alert",
    "ackAction": "Acknowledge",
    "ackDone": "Alert acknowledged.",
    "ackFailed": "Could not acknowledge the alert: {{reason}}",
    "hubMissing": "This notification is from a server that is not added in this app.",
    "ongoingBody": "Critical alert on {{hub}}"
  }
```

在 `mobile/src/i18n/zh-CN.json` 的同一位置追加：

```json
  "push": {
    "channelAlerts": "告警",
    "channelCritical": "严重告警",
    "channelOngoing": "持续中的严重告警",
    "ackAction": "确认",
    "ackDone": "已确认告警。",
    "ackFailed": "确认告警失败：{{reason}}",
    "hubMissing": "这条通知来自一个未在本 App 中添加的服务端。",
    "ongoingBody": "{{hub}} 上有严重告警"
  }
```

- [ ] **Step 2: 写失败的测试**

创建 `mobile/src/stores/__tests__/whenHydrated.test.ts`：

```ts
import { whenHydrated } from '../whenHydrated';

function fakeStore(hydrated: boolean) {
  let listener: (() => void) | null = null;
  return {
    persist: {
      hasHydrated: () => hydrated,
      onFinishHydration: (fn: () => void) => {
        listener = fn;
        return () => {
          listener = null;
        };
      },
    },
    finish: () => listener?.(),
  };
}

describe('whenHydrated', () => {
  it('resolves at once for a hydrated store', async () => {
    await expect(whenHydrated(fakeStore(true))).resolves.toBeUndefined();
  });

  it('waits for hydration to finish', async () => {
    const store = fakeStore(false);
    let done = false;
    const wait = whenHydrated(store).then(() => {
      done = true;
    });
    await Promise.resolve();
    expect(done).toBe(false);
    store.finish();
    await wait;
    expect(done).toBe(true);
  });
});
```

创建 `mobile/src/push/__tests__/capability.test.ts`：

```ts
import * as Application from 'expo-application';

import { apnsEnvFor, detectPushEnvironment, pushCapability } from '../capability';

describe('pushCapability', () => {
  const base = { featureEnabled: true, fcmConfigured: true, apsEnvironment: 'production' as const };

  it('needs FCM on Android and an aps-environment on iOS', () => {
    expect(pushCapability({ ...base, os: 'android' })).toBe('ok');
    expect(pushCapability({ ...base, os: 'android', fcmConfigured: false })).toBe('noFcm');
    expect(pushCapability({ ...base, os: 'ios' })).toBe('ok');
    expect(pushCapability({ ...base, os: 'ios', apsEnvironment: null })).toBe('noApns');
  });

  it('is disabled when the feature table says so or on other platforms', () => {
    expect(pushCapability({ ...base, os: 'ios', featureEnabled: false })).toBe('disabled');
    expect(pushCapability({ ...base, os: 'web' })).toBe('disabled');
  });
});

describe('apnsEnvFor', () => {
  it('maps the entitlement to the hub field', () => {
    expect(apnsEnvFor('development')).toBe('sandbox');
    expect(apnsEnvFor('production')).toBe('production');
    expect(apnsEnvFor(null)).toBe('');
  });
});

describe('detectPushEnvironment', () => {
  it('reads the provisioning profile on iOS', async () => {
    await expect(detectPushEnvironment('ios')).resolves.toEqual({ capability: 'ok', apnsEnv: 'production' });
    jest.mocked(Application.getIosPushNotificationServiceEnvironmentAsync).mockResolvedValueOnce(null);
    await expect(detectPushEnvironment('ios')).resolves.toEqual({ capability: 'noApns', apnsEnv: '' });
  });

  it('uses the build flag on Android without touching the iOS API', async () => {
    jest.mocked(Application.getIosPushNotificationServiceEnvironmentAsync).mockClear();
    // The test double of expo-constants has no extra.fcm, i.e. a build without Firebase.
    await expect(detectPushEnvironment('android')).resolves.toEqual({ capability: 'noFcm', apnsEnv: '' });
    expect(Application.getIosPushNotificationServiceEnvironmentAsync).not.toHaveBeenCalled();
  });
});
```

创建 `mobile/src/push/__tests__/nativeToken.test.ts`：

```ts
import { getNativePushToken, toNativePushToken } from '../nativeToken';

describe('toNativePushToken', () => {
  it('takes the APNs device token as lowercase hex', () => {
    expect(toNativePushToken({ type: 'ios', data: 'AB'.repeat(32) }, 'sandbox')).toEqual({
      provider: 'apns',
      token: 'ab'.repeat(32),
      env: 'sandbox',
    });
  });

  it('takes the FCM registration token as is', () => {
    expect(toNativePushToken({ type: 'android', data: 'fcm:token_1-x' }, '')).toEqual({
      provider: 'fcm',
      token: 'fcm:token_1-x',
      env: '',
    });
  });

  it('never reports an Expo push token or a malformed token', () => {
    expect(() => toNativePushToken({ type: 'android', data: 'ExponentPushToken[abc]' }, '')).toThrow('not a native');
    expect(() => toNativePushToken({ type: 'ios', data: 'not-hex' }, 'production')).toThrow('not a native');
    expect(() => toNativePushToken({ type: 'android', data: 'has space' }, '')).toThrow('not a native');
    expect(() => toNativePushToken({ type: 'web', data: 'x' }, '')).toThrow('not a native');
  });
});

describe('getNativePushToken', () => {
  it('asks expo-notifications for the device token', async () => {
    await expect(getNativePushToken('production')).resolves.toEqual({
      provider: 'apns',
      token: 'ab'.repeat(32),
      env: 'production',
    });
  });
});
```

创建 `mobile/src/push/__tests__/channels.test.ts`：

```ts
import * as Notifications from 'expo-notifications';

import { setupNotificationChannels } from '../channels';

const t = (key: string) => `t:${key}`;

describe('setupNotificationChannels', () => {
  it('creates the channels the relay targets on Android', async () => {
    await setupNotificationChannels(t, 'android');
    expect(Notifications.setNotificationChannelAsync).toHaveBeenCalledWith('ovp_alerts', {
      name: 't:push.channelAlerts',
      importance: Notifications.AndroidImportance.HIGH,
    });
    expect(Notifications.setNotificationChannelAsync).toHaveBeenCalledWith('ovp_critical', {
      name: 't:push.channelCritical',
      importance: Notifications.AndroidImportance.MAX,
    });
    expect(Notifications.setNotificationChannelAsync).toHaveBeenCalledWith('ovp_ongoing', {
      name: 't:push.channelOngoing',
      importance: Notifications.AndroidImportance.LOW,
    });
  });

  it('does nothing on iOS', async () => {
    await setupNotificationChannels(t, 'ios');
    expect(Notifications.setNotificationChannelAsync).not.toHaveBeenCalled();
  });
});
```

创建 `mobile/src/push/__tests__/register.test.ts`：

```ts
import type { ApiClient } from '@/api/client';
import { ApiError } from '@/api/errors';
import type { HubRecord } from '@/stores/hubs';
import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';

import type { NativePushToken } from '../nativeToken';
import {
  changePushPreferences,
  disablePush,
  enablePush,
  pushBody,
  refreshPushRegistration,
  registerHub,
  syncHubs,
  type PushDeps,
} from '../register';

const TOKEN: NativePushToken = { provider: 'apns', token: 'ab'.repeat(32), env: 'sandbox' };

function hub(id: string, signedOut = false): HubRecord {
  return {
    id,
    baseUrl: `https://${id}.example.com`,
    name: id,
    instanceId: id.padEnd(32, '0'),
    version: '1.0.0',
    user: { id: 1, username: 'admin', role: 'admin' },
    addedAt: 0,
    signedOut,
  };
}

function api(put: (path: string, body: unknown) => Promise<unknown>): ApiClient {
  return { put: jest.fn(put) } as unknown as ApiClient;
}

function deps(over: Partial<PushDeps> = {}): PushDeps & { calls: string[] } {
  const calls: string[] = [];
  return {
    calls,
    detect: jest.fn(async () => ({ capability: 'ok' as const, apnsEnv: 'sandbox' as const })),
    channels: jest.fn(async () => {
      calls.push('channels');
    }),
    permission: jest.fn(async () => {
      calls.push('permission');
      return true;
    }),
    token: jest.fn(async () => TOKEN),
    sync: jest.fn(async () => undefined),
    ...over,
  };
}

beforeEach(() => {
  __resetPrefsForTests();
});

describe('pushBody', () => {
  it('describes a registration or an unregistration', () => {
    expect(pushBody(TOKEN, { minSeverity: 'critical', privacy: 'generic' })).toEqual({
      provider: 'apns',
      token: 'ab'.repeat(32),
      env: 'sandbox',
      min_severity: 'critical',
      privacy: 'generic',
    });
    expect(pushBody(null, { minSeverity: 'warning', privacy: 'full' })).toEqual({
      provider: '',
      token: '',
      env: '',
      min_severity: 'warning',
      privacy: 'full',
    });
  });
});

describe('registerHub', () => {
  it('stores what the hub answered', async () => {
    const client = api(async () => ({ registered: true, push_available: false }));
    const body = pushBody(TOKEN, { minSeverity: 'warning', privacy: 'full' });
    await expect(registerHub(client, body, 7)).resolves.toEqual({
      registered: true,
      pushAvailable: false,
      error: null,
      at: 7,
    });
    expect(client.put).toHaveBeenCalledWith('/api/v1/mobile/push', body);
  });

  it('keeps a language-pack key for failures', async () => {
    const client = api(async () => {
      throw new ApiError({ kind: 'http', status: 403, code: 'mobile_token_required' });
    });
    const state = await registerHub(client, pushBody(TOKEN, { minSeverity: 'warning', privacy: 'full' }), 1);
    expect(state.registered).toBe(false);
    expect(state.error).toMatch(/^errors\./);
  });
});

describe('syncHubs', () => {
  it('registers with every hub that is still signed in', async () => {
    const saved: string[] = [];
    const client = api(async () => ({ registered: true, push_available: true }));
    await syncHubs(TOKEN, { minSeverity: 'warning', privacy: 'full' }, {
      hubs: () => [hub('a'), hub('b', true), hub('c')],
      api: () => client,
      now: () => 1,
      save: (id) => saved.push(id),
    });
    expect(saved).toEqual(['a', 'c']);
    expect(client.put).toHaveBeenCalledTimes(2);
  });
});

describe('enablePush', () => {
  it('creates channels, asks for permission, then registers', async () => {
    const d = deps();
    await expect(enablePush(d)).resolves.toBe('enabled');
    expect(d.calls).toEqual(['channels', 'permission']);
    expect(d.permission).toHaveBeenCalledWith(true);
    expect(d.sync).toHaveBeenCalledWith(TOKEN);
    expect(usePrefs.getState().pushEnabled).toBe(true);
  });

  it('stops when the build cannot receive pushes', async () => {
    const d = deps({ detect: jest.fn(async () => ({ capability: 'noApns' as const, apnsEnv: '' as const })) });
    await expect(enablePush(d)).resolves.toBe('unsupported');
    expect(d.permission).not.toHaveBeenCalled();
    expect(usePrefs.getState().pushEnabled).toBe(false);
  });

  it('stays off when permission is denied or the token fails', async () => {
    await expect(enablePush(deps({ permission: jest.fn(async () => false) }))).resolves.toBe('denied');
    expect(usePrefs.getState().pushEnabled).toBe(false);
    const failing = deps({
      token: jest.fn(async () => {
        throw new Error('no firebase');
      }),
    });
    await expect(enablePush(failing)).resolves.toBe('failed');
    expect(usePrefs.getState().pushEnabled).toBe(false);
  });
});

describe('disablePush', () => {
  it('unregisters everywhere', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps();
    await disablePush(d);
    expect(d.sync).toHaveBeenCalledWith(null);
    expect(usePrefs.getState().pushEnabled).toBe(false);
  });
});

describe('refreshPushRegistration', () => {
  it('does nothing while push is off', async () => {
    const d = deps();
    await refreshPushRegistration(d);
    expect(d.detect).not.toHaveBeenCalled();
  });

  it('re-registers without prompting', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps();
    await refreshPushRegistration(d);
    expect(d.permission).toHaveBeenCalledWith(false);
    expect(d.sync).toHaveBeenCalledWith(TOKEN);
  });

  it('skips when permission was revoked in the system settings', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps({ permission: jest.fn(async () => false) });
    await refreshPushRegistration(d);
    expect(d.sync).not.toHaveBeenCalled();
  });
});

describe('changePushPreferences', () => {
  it('saves and re-registers', async () => {
    usePrefs.setState({ pushEnabled: true });
    const d = deps();
    await changePushPreferences({ minSeverity: 'critical', privacy: 'generic' }, d);
    expect(usePrefs.getState()).toMatchObject({ pushMinSeverity: 'critical', pushPrivacy: 'generic' });
    expect(d.sync).toHaveBeenCalledWith(TOKEN);
  });
});
```

- [ ] **Step 3: 运行测试，确认失败**

Run: `pnpm exec jest src/push src/stores/__tests__/whenHydrated.test.ts`

Expected：5 个测试文件 FAIL（模块不存在）。

- [ ] **Step 4: 写 `whenHydrated.ts`、`constants.ts`、`channels.ts`、`store.ts`**

创建 `mobile/src/stores/whenHydrated.ts`：

```ts
export interface PersistedStore {
  persist: {
    hasHydrated(): boolean;
    onFinishHydration(fn: () => void): () => void;
  };
}

/** Resolves once a zustand persist store has read its saved state. */
export function whenHydrated(store: PersistedStore): Promise<void> {
  if (store.persist.hasHydrated()) return Promise.resolve();
  return new Promise((resolve) => {
    const off = store.persist.onFinishHydration(() => {
      off();
      resolve();
    });
  });
}
```

创建 `mobile/src/push/constants.ts`：

```ts
// Shared with the relay (phase 4 plan 1): FCM channel ids and the APNs category.
export const CHANNEL_ALERTS = 'ovp_alerts';
export const CHANNEL_CRITICAL = 'ovp_critical';
/** Local only: the ongoing notification for a firing critical alert (Android). */
export const CHANNEL_ONGOING = 'ovp_ongoing';
export const CATEGORY_ALERT_FIRED = 'OVP_ALERT_FIRED';
export const ACTION_ACK = 'ack';

export type Translate = (key: string, options?: Record<string, unknown>) => string;
```

创建 `mobile/src/push/channels.ts`：

```ts
import * as Notifications from 'expo-notifications';
import { Platform } from 'react-native';

import { CHANNEL_ALERTS, CHANNEL_CRITICAL, CHANNEL_ONGOING, type Translate } from './constants';

/**
 * Android notification channels. They must exist before the permission prompt
 * (Android 13+) and before the first push. Calling again only renames them,
 * which keeps the names in the current language.
 */
export async function setupNotificationChannels(t: Translate, os: string = Platform.OS): Promise<void> {
  if (os !== 'android') return;
  await Notifications.setNotificationChannelAsync(CHANNEL_ALERTS, {
    name: t('push.channelAlerts'),
    importance: Notifications.AndroidImportance.HIGH,
  });
  await Notifications.setNotificationChannelAsync(CHANNEL_CRITICAL, {
    name: t('push.channelCritical'),
    importance: Notifications.AndroidImportance.MAX,
  });
  await Notifications.setNotificationChannelAsync(CHANNEL_ONGOING, {
    name: t('push.channelOngoing'),
    importance: Notifications.AndroidImportance.LOW,
  });
}
```

创建 `mobile/src/push/store.ts`：

```ts
import AsyncStorage from '@react-native-async-storage/async-storage';
import { create } from 'zustand';
import { createJSONStorage, persist } from 'zustand/middleware';

export interface HubPushState {
  registered: boolean;
  /** The hub has an enabled "app" channel, i.e. a push relay. */
  pushAvailable: boolean;
  /** Language-pack key of the last failure. */
  error: string | null;
  at: number;
}

/** What each hub answered to the last push registration. The preferences live in usePrefs. */
export interface PushStatusState {
  hubs: Record<string, HubPushState>;
  setHubState(hubId: string, state: HubPushState): void;
  forgetHub(hubId: string): void;
}

export const usePushStatus = create<PushStatusState>()(
  persist(
    (set) => ({
      hubs: {},
      setHubState: (hubId, state) => set((s) => ({ hubs: { ...s.hubs, [hubId]: state } })),
      forgetHub: (hubId) =>
        set((s) => {
          const hubs = { ...s.hubs };
          delete hubs[hubId];
          return { hubs };
        }),
    }),
    {
      name: 'ovp.pushStatus.v1',
      version: 1,
      storage: createJSONStorage(() => AsyncStorage),
      partialize: (s) => ({ hubs: s.hubs }),
    },
  ),
);
```

- [ ] **Step 5: 写 `capability.ts` 与 `nativeToken.ts`**

创建 `mobile/src/push/capability.ts`：

```ts
import * as Application from 'expo-application';
import Constants from 'expo-constants';
import { Platform } from 'react-native';

import { features } from '@/config/features';

export type PushCapability = 'ok' | 'disabled' | 'noFcm' | 'noApns';
export type ApnsEnv = '' | 'production' | 'sandbox';

export interface CapabilityInput {
  os: string;
  featureEnabled: boolean;
  /** extra.fcm: the Android build was made with a google-services.json. */
  fcmConfigured: boolean;
  /** aps-environment of the embedded provisioning profile; null when there is none (simulator, free signing). */
  apsEnvironment: 'development' | 'production' | null;
}

export function pushCapability(input: CapabilityInput): PushCapability {
  if (!input.featureEnabled) return 'disabled';
  if (input.os === 'android') return input.fcmConfigured ? 'ok' : 'noFcm';
  if (input.os === 'ios') return input.apsEnvironment ? 'ok' : 'noApns';
  return 'disabled';
}

export function apnsEnvFor(aps: 'development' | 'production' | null): ApnsEnv {
  if (aps === 'development') return 'sandbox';
  if (aps === 'production') return 'production';
  return '';
}

export interface PushEnvironment {
  capability: PushCapability;
  apnsEnv: ApnsEnv;
}

export async function detectPushEnvironment(os: string = Platform.OS): Promise<PushEnvironment> {
  let aps: 'development' | 'production' | null = null;
  if (os === 'ios') {
    try {
      aps = await Application.getIosPushNotificationServiceEnvironmentAsync();
    } catch {
      aps = null;
    }
  }
  const capability = pushCapability({
    os,
    featureEnabled: features.push,
    fcmConfigured: Constants.expoConfig?.extra?.fcm === true,
    apsEnvironment: aps,
  });
  return { capability, apnsEnv: apnsEnvFor(aps) };
}
```

创建 `mobile/src/push/nativeToken.ts`：

```ts
import * as Notifications from 'expo-notifications';

import type { ApnsEnv } from './capability';

export interface NativePushToken {
  provider: 'apns' | 'fcm';
  token: string;
  env: ApnsEnv;
}

const APNS_TOKEN = /^[0-9a-fA-F]{32,200}$/;
const FCM_TOKEN = /^\S{1,4096}$/;

/** The hub accepts native tokens only; an Expo push token must never be reported. */
export function toNativePushToken(raw: { type: string; data: unknown }, apnsEnv: ApnsEnv): NativePushToken {
  const data = typeof raw.data === 'string' ? raw.data : '';
  if (raw.type === 'ios' && APNS_TOKEN.test(data)) {
    return { provider: 'apns', token: data.toLowerCase(), env: apnsEnv === '' ? 'production' : apnsEnv };
  }
  if (raw.type === 'android' && FCM_TOKEN.test(data) && !data.startsWith('ExponentPushToken')) {
    return { provider: 'fcm', token: data, env: '' };
  }
  throw new Error(`push: not a native ${raw.type} push token`);
}

export async function getNativePushToken(apnsEnv: ApnsEnv): Promise<NativePushToken> {
  const raw = await Notifications.getDevicePushTokenAsync();
  return toNativePushToken(raw, apnsEnv);
}
```

- [ ] **Step 6: 写 `register.ts`**

创建 `mobile/src/push/register.ts`：

```ts
import * as Notifications from 'expo-notifications';

import type { ApiClient } from '@/api/client';
import { apiErrorKey } from '@/api/errorKey';
import { apiForHub } from '@/api/session';
import type { Severity } from '@/api/types';
import i18n from '@/i18n';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { usePrefs, type PushPrivacy } from '@/stores/prefs';

import { detectPushEnvironment, type ApnsEnv, type PushEnvironment } from './capability';
import { setupNotificationChannels } from './channels';
import { getNativePushToken, type NativePushToken } from './nativeToken';
import { usePushStatus, type HubPushState } from './store';

export interface PushBody {
  provider: '' | 'apns' | 'fcm';
  token: string;
  env: ApnsEnv;
  min_severity: Severity;
  privacy: PushPrivacy;
}

export function pushBody(token: NativePushToken | null, prefs: { minSeverity: Severity; privacy: PushPrivacy }): PushBody {
  return {
    provider: token?.provider ?? '',
    token: token?.token ?? '',
    env: token?.env ?? '',
    min_severity: prefs.minSeverity,
    privacy: prefs.privacy,
  };
}

/** PUT /api/v1/mobile/push with the phone token of that hub. */
export async function registerHub(api: ApiClient, body: PushBody, now: number): Promise<HubPushState> {
  try {
    const status = await api.put<{ registered: boolean; push_available: boolean }>('/api/v1/mobile/push', body);
    return { registered: status.registered, pushAvailable: status.push_available, error: null, at: now };
  } catch (e) {
    return { registered: false, pushAvailable: false, error: apiErrorKey(e), at: now };
  }
}

export interface SyncDeps {
  hubs(): readonly HubRecord[];
  api(hub: HubRecord): ApiClient;
  now(): number;
  save(hubId: string, state: HubPushState): void;
}

export const defaultSyncDeps: SyncDeps = {
  hubs: () => useHubs.getState().hubs,
  api: (hub) => apiForHub(hub),
  now: () => Date.now(),
  save: (hubId, state) => usePushStatus.getState().setHubState(hubId, state),
};

/** Registers (token) or unregisters (null) this phone with every signed-in hub. */
export async function syncHubs(
  token: NativePushToken | null,
  prefs: { minSeverity: Severity; privacy: PushPrivacy },
  deps: SyncDeps = defaultSyncDeps,
): Promise<void> {
  const body = pushBody(token, prefs);
  for (const hub of deps.hubs()) {
    if (hub.signedOut) continue;
    deps.save(hub.id, await registerHub(deps.api(hub), body, deps.now()));
  }
}

/** True when notifications are allowed; asks the system only when `ask` is set and asking is possible. */
export async function notificationPermission(ask: boolean): Promise<boolean> {
  const current = await Notifications.getPermissionsAsync();
  if (current.granted) return true;
  if (!ask || !current.canAskAgain) return false;
  const answer = await Notifications.requestPermissionsAsync({
    ios: { allowAlert: true, allowBadge: true, allowSound: true },
  });
  return answer.granted;
}

export type EnableOutcome = 'enabled' | 'denied' | 'unsupported' | 'failed';

export interface PushDeps {
  detect(): Promise<PushEnvironment>;
  permission(ask: boolean): Promise<boolean>;
  token(apnsEnv: ApnsEnv): Promise<NativePushToken>;
  channels(): Promise<void>;
  sync(token: NativePushToken | null): Promise<void>;
}

export const defaultPushDeps: PushDeps = {
  detect: () => detectPushEnvironment(),
  permission: notificationPermission,
  token: getNativePushToken,
  channels: () => setupNotificationChannels((key, options) => String(i18n.t(key, options))),
  sync: (token) => {
    const prefs = usePrefs.getState();
    return syncHubs(token, { minSeverity: prefs.pushMinSeverity, privacy: prefs.pushPrivacy });
  },
};

export async function enablePush(deps: PushDeps = defaultPushDeps): Promise<EnableOutcome> {
  const env = await deps.detect();
  if (env.capability !== 'ok') return 'unsupported';
  await deps.channels();
  if (!(await deps.permission(true))) return 'denied';
  let token: NativePushToken;
  try {
    token = await deps.token(env.apnsEnv);
  } catch {
    return 'failed';
  }
  usePrefs.getState().setPushEnabled(true);
  await deps.sync(token);
  return 'enabled';
}

export async function disablePush(deps: PushDeps = defaultPushDeps): Promise<void> {
  usePrefs.getState().setPushEnabled(false);
  await deps.sync(null);
}

/** Launch, token rotation, a new hub or changed preferences: register again without prompting. */
export async function refreshPushRegistration(deps: PushDeps = defaultPushDeps): Promise<void> {
  if (!usePrefs.getState().pushEnabled) return;
  const env = await deps.detect();
  if (env.capability !== 'ok') return;
  if (!(await deps.permission(false))) return;
  let token: NativePushToken;
  try {
    token = await deps.token(env.apnsEnv);
  } catch {
    return;
  }
  await deps.sync(token);
}

export async function changePushPreferences(
  patch: { minSeverity?: Severity; privacy?: PushPrivacy },
  deps: PushDeps = defaultPushDeps,
): Promise<void> {
  const prefs = usePrefs.getState();
  if (patch.minSeverity) prefs.setPushMinSeverity(patch.minSeverity);
  if (patch.privacy) prefs.setPushPrivacy(patch.privacy);
  await refreshPushRegistration(deps);
}
```

- [ ] **Step 7: 运行测试，确认通过**

Run: `pnpm exec jest src/push src/stores src/i18n && pnpm typecheck && pnpm lint`

Expected：全部 PASS（含 `src/i18n` 的键一致性测试）；无类型或 Lint 错误。

- [ ] **Step 8: Commit**

```bash
git add mobile/src/stores/whenHydrated.ts mobile/src/stores/__tests__/whenHydrated.test.ts mobile/src/push mobile/src/i18n/en.json mobile/src/i18n/zh-CN.json
git commit -m "feat(mobile): register native push tokens with every added hub"
```

---

### Task 7: 前台展示、通知分类与点击跳转

前台也显示通知；为 `OVP_ALERT_FIRED` 注册「确认」操作；点击通知按 `data.hub` 切换到对应服务端并打开 `/alert/<alert_id>`（没有告警 ID 时打开告警列表），点「确认」先调确认接口。iOS 的 `alert_id`、`hub`、`event` 与 `aps` 平级，`expo-notifications` 只把 `userInfo.body` 放进 `content.data`，所以载荷从 `trigger.payload`（iOS）与 `trigger.remoteMessage.data`（安卓）读取。实时活动用的深链 `ovp://open-alert?hub=<实例 ID>&alert=<ID>` 走同一套解析。跳转与确认一律用计划 3 提供的函数：`hubForInstance`、`openAlertFromPush`（`@/navigation/links`），`ackAlert`（`@/data/fetchers`）成功后 `patchAlertCaches`（`@/data/alerts`）就地更新缓存；只有该服务端上的角色 `canAck`（`@/data/alertsModel`）时才执行确认，且只有至少一个已登录服务端的角色能确认时才给分类注册「确认」按钮。

**Files:**
- Create: `mobile/src/push/payload.ts`、`mobile/src/push/setup.ts`、`mobile/src/push/response.ts`、`mobile/src/screens/OpenAlertScreen.tsx`、`mobile/app/open-alert.tsx`
- Test: `mobile/src/push/__tests__/payload.test.ts`、`mobile/src/push/__tests__/setup.test.ts`、`mobile/src/push/__tests__/response.test.ts`、`mobile/src/screens/__tests__/OpenAlertScreen.test.tsx`

**Interfaces:**
- Consumes: 任务 6 的 `CATEGORY_ALERT_FIRED`、`ACTION_ACK`、`Translate`；`expo-notifications`（`setNotificationHandler`、`setNotificationCategoryAsync`）；`@/stores/hubs`（`useHubs`、`HubRecord`、`setActiveHub`）；`@/stores/hydration`（`useStoresHydrated`）；`@/api/session`（`apiForHub`）；`@/api/query`（`queryClient`）；`@/api/errorKey`（`apiErrorKey`）；`@/api/types`（`Severity`）；计划 3 的 `@/navigation/links`（`hubForInstance(state, instanceId)`、`openAlertFromPush(instanceId, alertId): boolean`、`alertHref(id): string`）、`@/data/fetchers`（`ackAlert(api, id): Promise<Alert>`）、`@/data/alerts`（`patchAlertCaches(queryClient, hubId, alert)`）、`@/data/alertsModel`（`canAck(role)`）；`@/navigation/routes`（`routes.start`、`routes.alerts`）；`@/theme/ThemeProvider`（`useTheme`）；`expo-router`（`router`、`Redirect`、`useLocalSearchParams`、`Href`）；计划 3 的 `app/alert/[id].tsx`。
- Produces:
  - `@/push/payload`：`interface PushLike { request: { content: { data?: unknown }; trigger?: unknown } }`；`interface PushData { hub: string | null; alertId: number | null; event: string | null; severity: Severity | null }`；`extractPushData(n: PushLike): PushData`。
  - `@/push/setup`：`notificationBehavior(data: PushData)`；`installNotificationHandler(): void`；`setupNotificationCategories(t: Translate, withAck: boolean): Promise<void>`。
  - `@/push/response`：`openAlertUrl(instanceId: string, alertId: number): string`；`interface ResponseLike { actionIdentifier: string; notification: PushLike }`；`interface ResponseDeps { findHub; openAlert; openAlertList; ack; report; t }`；`defaultResponseDeps`；`handleNotificationResponse(response, deps?): Promise<void>`。
  - 路由 `/open-alert?hub=&alert=`（`app/open-alert.tsx` → `@/screens/OpenAlertScreen`）。

- [ ] **Step 1: 写失败的测试**

创建 `mobile/src/push/__tests__/payload.test.ts`：

```ts
import { extractPushData } from '../payload';

const HUB = '0123456789abcdef0123456789abcdef';

describe('extractPushData', () => {
  it('reads iOS keys that sit next to aps', () => {
    const n = {
      request: {
        content: { data: null },
        trigger: {
          type: 'push',
          payload: {
            aps: { alert: { title: 't', body: 'b' }, 'interruption-level': 'time-sensitive', category: 'OVP_ALERT_FIRED' },
            alert_id: '9',
            hub: HUB,
            event: 'fired',
          },
        },
      },
    };
    expect(extractPushData(n)).toEqual({ hub: HUB, alertId: 9, event: 'fired', severity: 'critical' });
  });

  it('reads the FCM data map on Android', () => {
    const n = {
      request: {
        content: { data: { hub: HUB, alert_id: '12', event: 'resolved', severity: 'warning' } },
        trigger: { type: 'push', remoteMessage: { data: { hub: HUB, alert_id: '12', event: 'resolved', severity: 'warning' } } },
      },
    };
    expect(extractPushData(n)).toEqual({ hub: HUB, alertId: 12, event: 'resolved', severity: 'warning' });
  });

  it('reads local notifications from content.data', () => {
    const n = { request: { content: { data: { hub: HUB, alert_id: '3', event: 'ongoing' } }, trigger: null } };
    expect(extractPushData(n)).toMatchObject({ hub: HUB, alertId: 3, event: 'ongoing' });
  });

  it('tolerates test and security pushes without an alert id, and garbage', () => {
    const test = { request: { content: { data: {} }, trigger: { type: 'push', payload: { hub: HUB, event: 'test' } } } };
    expect(extractPushData(test)).toEqual({ hub: HUB, alertId: null, event: 'test', severity: null });
    const junk = { request: { content: { data: { alert_id: 'x', severity: 'loud' } } } };
    expect(extractPushData(junk)).toEqual({ hub: null, alertId: null, event: null, severity: null });
  });
});
```

创建 `mobile/src/push/__tests__/setup.test.ts`：

```ts
import * as Notifications from 'expo-notifications';

import { installNotificationHandler, notificationBehavior, setupNotificationCategories } from '../setup';

describe('notification setup', () => {
  it('shows pushes in the foreground and keeps info quiet', () => {
    expect(notificationBehavior({ hub: null, alertId: null, event: 'fired', severity: 'critical' })).toEqual({
      shouldShowBanner: true,
      shouldShowList: true,
      shouldPlaySound: true,
      shouldSetBadge: false,
    });
    expect(notificationBehavior({ hub: null, alertId: null, event: 'fired', severity: 'info' }).shouldPlaySound).toBe(false);
  });

  it('installs the handler', () => {
    installNotificationHandler();
    expect(Notifications.setNotificationHandler).toHaveBeenCalledWith({ handleNotification: expect.any(Function) });
  });

  it('registers the acknowledge action for fired alerts', async () => {
    await setupNotificationCategories((key) => `t:${key}`, true);
    expect(Notifications.setNotificationCategoryAsync).toHaveBeenCalledWith('OVP_ALERT_FIRED', [
      {
        identifier: 'ack',
        buttonTitle: 't:push.ackAction',
        options: { opensAppToForeground: true, isAuthenticationRequired: true, isDestructive: false },
      },
    ]);
  });

  it('registers the category without the button when no hub lets this user acknowledge', async () => {
    await setupNotificationCategories((key) => `t:${key}`, false);
    expect(Notifications.setNotificationCategoryAsync).toHaveBeenCalledWith('OVP_ALERT_FIRED', []);
  });
});
```

创建 `mobile/src/push/__tests__/response.test.ts`：

```ts
import { ApiError } from '@/api/errors';
import type { HubRecord } from '@/stores/hubs';

import { handleNotificationResponse, openAlertUrl, type ResponseDeps } from '../response';

const HUB_A = 'a'.repeat(32);

function hub(id: string, role: 'viewer' | 'operator' = 'operator'): HubRecord {
  return {
    id,
    baseUrl: `https://${id}.example.com`,
    name: id,
    instanceId: HUB_A,
    version: '1.0.0',
    user: { id: 1, username: 'u', role },
    addedAt: 0,
    signedOut: false,
  };
}

function push(action: string, data: Record<string, string>) {
  return {
    actionIdentifier: action,
    notification: { request: { content: { data: {} }, trigger: { type: 'push', payload: data } } },
  };
}

function deps(over: Partial<ResponseDeps> = {}): ResponseDeps {
  return {
    findHub: jest.fn((instanceId: string) => (instanceId === HUB_A ? hub('h2') : null)),
    openAlert: jest.fn(() => true),
    openAlertList: jest.fn(),
    ack: jest.fn(async () => undefined),
    report: jest.fn(),
    t: (key, options) => (options ? `${key}:${JSON.stringify(options)}` : key),
    ...over,
  };
}

const TAP = 'expo.modules.notifications.actions.DEFAULT';

describe('openAlertUrl', () => {
  it('builds the deep link Live Activities open', () => {
    expect(openAlertUrl(HUB_A, 9)).toBe(`ovp://open-alert?hub=${HUB_A}&alert=9`);
  });
});

describe('handleNotificationResponse', () => {
  it('opens the alert on the right hub on tap', async () => {
    const d = deps();
    await handleNotificationResponse(push(TAP, { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    expect(d.ack).not.toHaveBeenCalled();
    expect(d.openAlert).toHaveBeenCalledWith(HUB_A, 9);
  });

  it('opens the alert list for pushes without an alert id', async () => {
    const d = deps();
    await handleNotificationResponse(push(TAP, { hub: HUB_A, event: 'test' }), d);
    expect(d.openAlertList).toHaveBeenCalledWith(expect.objectContaining({ id: 'h2' }));
    expect(d.openAlert).not.toHaveBeenCalled();
  });

  it('acknowledges first when the action was pressed', async () => {
    const d = deps();
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    expect(d.ack).toHaveBeenCalledWith(expect.objectContaining({ id: 'h2' }), 9);
    expect(d.report).toHaveBeenCalledWith('push.ackDone');
    expect(d.openAlert).toHaveBeenCalledWith(HUB_A, 9);
  });

  it('does not acknowledge for a viewer', async () => {
    const d = deps({ findHub: jest.fn(() => hub('h2', 'viewer')) });
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    expect(d.ack).not.toHaveBeenCalled();
    expect(d.openAlert).toHaveBeenCalledWith(HUB_A, 9);
  });

  it('reports a failed acknowledgement and still opens the alert', async () => {
    const d = deps({
      ack: jest.fn(async () => {
        throw new ApiError({ kind: 'http', status: 403, code: 'forbidden' });
      }),
    });
    await handleNotificationResponse(push('ack', { hub: HUB_A, alert_id: '9', event: 'fired' }), d);
    expect(jest.mocked(d.report).mock.calls[0][0]).toMatch(/^push\.ackFailed:/);
    expect(d.openAlert).toHaveBeenCalled();
  });

  it('says so when the hub is not in the app', async () => {
    const d = deps();
    await handleNotificationResponse(push(TAP, { hub: 'c'.repeat(32), alert_id: '1', event: 'fired' }), d);
    expect(d.report).toHaveBeenCalledWith('push.hubMissing');
    expect(d.openAlert).not.toHaveBeenCalled();
    expect(d.openAlertList).not.toHaveBeenCalled();
  });
});
```

创建 `mobile/src/screens/__tests__/OpenAlertScreen.test.tsx`：

```tsx
import { Redirect, useLocalSearchParams } from 'expo-router';

import { __resetHubsForTests, useHubs } from '@/stores/hubs';
import { renderWithProviders } from '@/test/render';

import OpenAlertScreen from '../OpenAlertScreen';

jest.mock('expo-router', () => ({
  Redirect: jest.fn(() => null),
  useLocalSearchParams: jest.fn(),
  router: { push: jest.fn(), replace: jest.fn() },
}));

jest.mock('@/stores/hydration', () => ({ useStoresHydrated: () => true }));

const HUB_A = 'a'.repeat(32);

beforeEach(() => {
  __resetHubsForTests();
  useHubs.setState({
    hubs: [
      { id: 'h1', baseUrl: 'https://one.example.com', name: 'one', instanceId: 'b'.repeat(32), version: null, user: { id: 1, username: 'u', role: 'viewer' }, addedAt: 0, signedOut: false },
      { id: 'h2', baseUrl: 'https://two.example.com', name: 'two', instanceId: HUB_A, version: null, user: { id: 1, username: 'u', role: 'viewer' }, addedAt: 0, signedOut: false },
    ],
    activeHubId: 'h1',
  });
});

describe('OpenAlertScreen', () => {
  it('switches hub and redirects to the alert', async () => {
    jest.mocked(useLocalSearchParams).mockReturnValue({ hub: HUB_A, alert: '9' });
    await renderWithProviders(<OpenAlertScreen />);
    expect(useHubs.getState().activeHubId).toBe('h2');
    expect(jest.mocked(Redirect).mock.calls.at(-1)?.[0]).toEqual({ href: '/alert/9' });
  });

  it('goes to the start screen for an unknown hub', async () => {
    jest.mocked(useLocalSearchParams).mockReturnValue({ hub: 'c'.repeat(32), alert: '9' });
    await renderWithProviders(<OpenAlertScreen />);
    expect(useHubs.getState().activeHubId).toBe('h1');
    expect(jest.mocked(Redirect).mock.calls.at(-1)?.[0]).toEqual({ href: '/' });
  });
});
```

Run: `pnpm exec jest src/push src/screens/__tests__/OpenAlertScreen.test.tsx`

Expected：新的 4 个测试文件 FAIL（模块不存在）；任务 6 的测试仍 PASS。

- [ ] **Step 2: 写 `payload.ts`**

创建 `mobile/src/push/payload.ts`：

```ts
import type { Severity } from '@/api/types';

/** The part of an expo-notifications Notification this module reads. */
export interface PushLike {
  request: { content: { data?: unknown }; trigger?: unknown };
}

export interface PushData {
  /** Hub instance id (32 hex digits), matching HubRecord.instanceId. */
  hub: string | null;
  alertId: number | null;
  /** fired | resolved | repeat | escalated | test | security, or "ongoing" for the local notification. */
  event: string | null;
  severity: Severity | null;
}

function isRecord(v: unknown): v is Record<string, unknown> {
  return typeof v === 'object' && v !== null && !Array.isArray(v);
}

const SEVERITIES: readonly Severity[] = ['info', 'warning', 'critical'];

// APNs carries no severity; the relay maps it to the interruption level.
const LEVEL_TO_SEVERITY: Record<string, Severity> = {
  'time-sensitive': 'critical',
  active: 'warning',
  passive: 'info',
};

export function extractPushData(n: PushLike): PushData {
  const sources: Record<string, unknown>[] = [];
  if (isRecord(n.request.content.data)) sources.push(n.request.content.data);
  const trigger = n.request.trigger;
  let level: unknown = null;
  if (isRecord(trigger) && trigger.type === 'push') {
    const payload = trigger.payload;
    if (isRecord(payload)) {
      sources.push(payload);
      if (isRecord(payload.body)) sources.push(payload.body);
      if (isRecord(payload.aps)) level = payload.aps['interruption-level'];
    }
    const remote = trigger.remoteMessage;
    if (isRecord(remote) && isRecord(remote.data)) sources.push(remote.data);
  }

  const pick = (key: string): string | null => {
    for (const s of sources) {
      const v = s[key];
      if (typeof v === 'string' && v !== '') return v;
    }
    return null;
  };

  const alertRaw = pick('alert_id');
  const alertId = alertRaw !== null && /^[1-9][0-9]{0,15}$/.test(alertRaw) ? Number(alertRaw) : null;
  const severityRaw = pick('severity');
  const severity =
    severityRaw !== null && (SEVERITIES as readonly string[]).includes(severityRaw)
      ? (severityRaw as Severity)
      : typeof level === 'string'
        ? (LEVEL_TO_SEVERITY[level] ?? null)
        : null;
  return { hub: pick('hub'), alertId, event: pick('event'), severity };
}
```

- [ ] **Step 3: 写 `setup.ts`**

创建 `mobile/src/push/setup.ts`：

```ts
import * as Notifications from 'expo-notifications';

import { ACTION_ACK, CATEGORY_ALERT_FIRED, type Translate } from './constants';
import { extractPushData, type PushData } from './payload';

export function notificationBehavior(data: PushData): {
  shouldShowBanner: boolean;
  shouldShowList: boolean;
  shouldPlaySound: boolean;
  shouldSetBadge: boolean;
} {
  return {
    shouldShowBanner: true,
    shouldShowList: true,
    shouldPlaySound: data.severity !== 'info',
    shouldSetBadge: false,
  };
}

/** Called once at module scope (src/services/register.ts). */
export function installNotificationHandler(): void {
  Notifications.setNotificationHandler({
    handleNotification: async (notification) => notificationBehavior(extractPushData(notification)),
  });
}

/**
 * The relay sets aps.category = OVP_ALERT_FIRED on fired alerts; iOS then
 * shows the "Acknowledge" button. withAck: at least one signed-in hub gives
 * this user a role that may acknowledge (canAck); otherwise no button.
 */
export async function setupNotificationCategories(t: Translate, withAck: boolean): Promise<void> {
  await Notifications.setNotificationCategoryAsync(
    CATEGORY_ALERT_FIRED,
    withAck
      ? [
          {
            identifier: ACTION_ACK,
            buttonTitle: t('push.ackAction'),
            options: { opensAppToForeground: true, isAuthenticationRequired: true, isDestructive: false },
          },
        ]
      : [],
  );
}
```

- [ ] **Step 4: 写 `response.ts`**

创建 `mobile/src/push/response.ts`：

```ts
import { router, type Href } from 'expo-router';
import { Alert } from 'react-native';

import { apiErrorKey } from '@/api/errorKey';
import { queryClient } from '@/api/query';
import { apiForHub } from '@/api/session';
import { patchAlertCaches } from '@/data/alerts';
import { canAck } from '@/data/alertsModel';
import { ackAlert } from '@/data/fetchers';
import i18n from '@/i18n';
import { hubForInstance, openAlertFromPush } from '@/navigation/links';
import { routes } from '@/navigation/routes';
import { useHubs, type HubRecord } from '@/stores/hubs';

import { ACTION_ACK, type Translate } from './constants';
import { extractPushData, type PushLike } from './payload';

/** Deep link used by Live Activities; handled by app/open-alert.tsx. */
export function openAlertUrl(instanceId: string, alertId: number): string {
  return `ovp://open-alert?hub=${encodeURIComponent(instanceId)}&alert=${alertId}`;
}

export interface ResponseLike {
  actionIdentifier: string;
  notification: PushLike;
}

export interface ResponseDeps {
  /** The signed-in hub with this instance id (push data.hub). */
  findHub(instanceId: string): HubRecord | null;
  /** Plan 3's openAlertFromPush: activates the hub and opens /alert/<id>. */
  openAlert(instanceId: string, alertId: number): boolean;
  /** For pushes without an alert id (test, security). */
  openAlertList(hub: HubRecord): void;
  ack(hub: HubRecord, alertId: number): Promise<void>;
  report(message: string): void;
  t: Translate;
}

export const defaultResponseDeps: ResponseDeps = {
  findHub: (instanceId) => hubForInstance(useHubs.getState(), instanceId),
  openAlert: (instanceId, alertId) => openAlertFromPush(instanceId, alertId),
  openAlertList: (hub) => {
    useHubs.getState().setActiveHub(hub.id);
    router.push(routes.alerts as Href);
  },
  ack: async (hub, alertId) => {
    const alert = await ackAlert(apiForHub(hub), alertId);
    patchAlertCaches(queryClient, hub.id, alert);
  },
  report: (message) => Alert.alert(i18n.t('common.appName'), message),
  t: (key, options) => String(i18n.t(key, options)),
};

export async function handleNotificationResponse(
  response: ResponseLike,
  deps: ResponseDeps = defaultResponseDeps,
): Promise<void> {
  const data = extractPushData(response.notification);
  const hub = data.hub ? deps.findHub(data.hub) : null;
  if (!hub || !data.hub) {
    if (data.hub) deps.report(deps.t('push.hubMissing'));
    return;
  }
  if (response.actionIdentifier === ACTION_ACK && data.alertId && canAck(hub.user.role)) {
    try {
      await deps.ack(hub, data.alertId);
      deps.report(deps.t('push.ackDone'));
    } catch (e) {
      deps.report(deps.t('push.ackFailed', { reason: deps.t(apiErrorKey(e)) }));
    }
  }
  if (data.alertId) deps.openAlert(data.hub, data.alertId);
  else deps.openAlertList(hub);
}
```

- [ ] **Step 5: 写深链页面与路由**

创建 `mobile/src/screens/OpenAlertScreen.tsx`：

```tsx
import { Redirect, useLocalSearchParams, type Href } from 'expo-router';
import { useEffect, useMemo, useState } from 'react';
import { View } from 'react-native';

import { alertHref, hubForInstance } from '@/navigation/links';
import { routes } from '@/navigation/routes';
import { useHubs } from '@/stores/hubs';
import { useStoresHydrated } from '@/stores/hydration';
import { useTheme } from '@/theme/ThemeProvider';

function first(value: string | string[] | undefined): string | null {
  const v = Array.isArray(value) ? value[0] : value;
  return v ? v : null;
}

/** ovp://open-alert?hub=<instance id>&alert=<id>: switch to that hub, then open the alert. */
export default function OpenAlertScreen() {
  const params = useLocalSearchParams<{ hub?: string; alert?: string }>();
  const hydrated = useStoresHydrated();
  const hubs = useHubs((s) => s.hubs);
  const { colors } = useTheme();
  const [ready, setReady] = useState(false);

  const instanceId = first(params.hub);
  const alertRaw = first(params.alert);
  const alertId = alertRaw && /^[1-9][0-9]{0,15}$/.test(alertRaw) ? Number(alertRaw) : null;
  const target = useMemo(() => (instanceId ? hubForInstance({ hubs }, instanceId) : null), [hubs, instanceId]);

  useEffect(() => {
    if (!hydrated) return;
    if (target) useHubs.getState().setActiveHub(target.id);
    setReady(true);
  }, [hydrated, target]);

  if (!ready) return <View style={{ flex: 1, backgroundColor: colors.background }} />;
  const href = target ? (alertId ? alertHref(alertId) : routes.alerts) : routes.start;
  return <Redirect href={href as Href} />;
}
```

创建 `mobile/app/open-alert.tsx`：

```tsx
export { default } from '@/screens/OpenAlertScreen';
```

- [ ] **Step 6: 运行测试，确认通过**

Run: `pnpm exec jest src/push src/screens/__tests__/OpenAlertScreen.test.tsx src/i18n && pnpm typecheck && pnpm lint`

Expected：全部 PASS；无错误。

- [ ] **Step 7: Commit**

```bash
git add mobile/src/push mobile/src/screens/OpenAlertScreen.tsx mobile/src/screens/__tests__/OpenAlertScreen.test.tsx mobile/app/open-alert.tsx
git commit -m "feat(mobile): show pushes, add the acknowledge action and open alerts from notifications"
```

---

### Task 8: 小组件的数据、props 与刷新

`expo-widgets` 的小组件不能联网、不能运行异步代码，数据只能由 App 以 props 交给它。所以 App 自己用**小组件令牌**拉 `GET /api/v1/mobile/summary`，在 App 里完成本地化与格式化，再 `updateSnapshot`。刷新时机：App 回到前台、前台收到推送、`expo-background-task` 周期任务（最短 15 分钟，系统决定实际频率）。令牌失效（401）时三个小组件都显示「请打开 App 重新登录」。同一次刷新顺带决定「严重告警常驻」（实时活动/常驻通知）的显示与结束。本任务只写平台无关的部分；`registry.ts` 是没有平台实现时的空注册表（任务 9 加 `registry.ios.ts`、`registry.android.ts`）。小组件显示**当前服务端**（App 里选中的那个；没有时取第一个已登录的服务端），「设备」小组件显示的设备按服务端记在 `usePrefs.widgetDevices`（任务 5）。生物识别是 App 层锁屏，令牌没有 `requireAuthentication`（计划 3 规格澄清 2），所以后台任务可以读小组件令牌。

**Files:**
- Create: `mobile/src/widgets/types.ts`、`mobile/src/widgets/labels.ts`、`mobile/src/widgets/props.ts`、`mobile/src/widgets/summary.ts`、`mobile/src/widgets/registry.ts`、`mobile/src/widgets/refresh.ts`、`mobile/src/widgets/backgroundTask.ts`
- Modify: `mobile/src/i18n/en.json`、`mobile/src/i18n/zh-CN.json`（各追加顶层对象 `widget`）
- Test: `mobile/src/widgets/__tests__/props.test.ts`、`mobile/src/widgets/__tests__/summary.test.ts`、`mobile/src/widgets/__tests__/refresh.test.ts`、`mobile/src/widgets/__tests__/backgroundTask.test.ts`

**Interfaces:**
- Consumes: `@/api/client`（`createApiClient({ baseUrl, getToken, fetchImpl?, timeoutMs? })`、`FetchLike`）；`@/api/errors`（`isApiError`）；`@/api/types`（`Schemas`、`Severity`）；`@/stores/hubs`（`useHubs`、`getHubTokens`、`HubRecord`）；`@/stores/secureTokens`（`HubTokens`）；`@/stores/prefs`（`usePrefs`：`language`、`pushEnabled`、`pushOngoing`、`widgetDevices`）；`@/stores/whenHydrated`；`@/i18n`（默认导出、`initI18n`）；`@/config/features`（`features.widgets`）；任务 6 的 `usePushStatus`、`Translate`；任务 7 的 `openAlertUrl`；`expo-task-manager`（`defineTask`、`isTaskDefined`）；`expo-background-task`（`registerTaskAsync`、`BackgroundTaskResult`）。
- Produces:
  - `@/widgets/types`：`type WidgetState = 'ok' | 'signedOut' | 'noHub' | 'noDevices'`；`StatusWidgetProps`、`DeviceCell`、`DevicesWidgetProps`、`AlertWidgetProps`、`AlertActivityProps`（字段见代码）；`interface WidgetHandle<P> { updateSnapshot(props: P): void }`；`interface WidgetSet { status; devices; alert }`；`interface OngoingAlertInfo { key; hubInstanceId; alertId; url; title; body; props: AlertActivityProps }`；`interface OngoingAlert { show(info): Promise<void>; endAll(): Promise<void> }`。
  - `@/widgets/labels`：`interface WidgetLabels`、`widgetLabels(t: Translate): WidgetLabels`、`formatClock(ms: number): string`。
  - `@/widgets/props`：`percent(v: number | null): string`、`interface WidgetPropsSet { status; devices; alert }`、`buildWidgetProps(input): WidgetPropsSet`。
  - `@/widgets/summary`：`type MobileSummary = Schemas['MobileSummary']`、`type SummaryResult = { kind: 'ok'; summary } | { kind: 'unauthorized' } | { kind: 'error' }`、`fetchSummary(baseUrl, widgetToken, deviceIds, fetchImpl?): Promise<SummaryResult>`。
  - `@/widgets/registry`：`widgetSet: WidgetSet | null`、`ongoingAlert: OngoingAlert | null`（本文件都是 `null`；平台文件覆盖）。
  - `@/widgets/refresh`：`type RefreshOutcome = 'skipped' | 'ok' | 'signedOut' | 'noHub' | 'error'`；`interface RefreshDeps { widgets; ongoing; hubState(); deviceIds(hubId); tokens(hubId); summary(baseUrl, token, ids); labels(); ongoingAllowed(hub) }`；`widgetHub(state: { hubs; activeHubId }): HubRecord | null`；`defaultRefreshDeps(): RefreshDeps`；`refreshWidgets(deps?): Promise<RefreshOutcome>`。
  - `@/widgets/backgroundTask`：`WIDGET_REFRESH_TASK = 'ovp-widget-refresh'`、`defineWidgetRefreshTask(): void`、`registerWidgetRefreshTask(): Promise<void>`。

- [ ] **Step 1: 加语言包区域 `widget`**

在 `mobile/src/i18n/en.json` 顶层末尾追加：

```json
  "widget": {
    "online": "Online",
    "offline": "Offline",
    "firing": "Firing",
    "cpu": "CPU",
    "mem": "Mem",
    "disk": "Disk",
    "deviceOffline": "Offline",
    "noAlerts": "No firing alerts",
    "firingCount": "{{n}} firing",
    "updated": "Updated {{time}}",
    "signedOut": "Open the app and sign in again",
    "noHub": "Open the app to add a server",
    "noDevices": "Choose devices in the app"
  }
```

在 `mobile/src/i18n/zh-CN.json` 顶层末尾追加：

```json
  "widget": {
    "online": "在线",
    "offline": "离线",
    "firing": "告警中",
    "cpu": "CPU",
    "mem": "内存",
    "disk": "磁盘",
    "deviceOffline": "离线",
    "noAlerts": "没有进行中的告警",
    "firingCount": "{{n}} 条告警",
    "updated": "更新于 {{time}}",
    "signedOut": "请打开 App 重新登录",
    "noHub": "请打开 App 添加服务端",
    "noDevices": "请在 App 中选择设备"
  }
```

- [ ] **Step 2: 写失败的测试**

创建 `mobile/src/widgets/__tests__/props.test.ts`：

```ts
import { widgetLabels, formatClock } from '../labels';
import { buildWidgetProps, percent } from '../props';
import type { MobileSummary } from '../summary';

const labels = widgetLabels((key, options) => (options ? `${key}${JSON.stringify(options)}` : key));

const AT = new Date(2026, 11, 10, 9, 5).getTime();

const SUMMARY: MobileSummary = {
  at: AT,
  hub_name: 'home',
  counts: { online: 12, offline: 1, firing: 2, probes_down: 0 },
  devices: [
    { id: 1, name: 'nas', online: true, cpu: 12.46, mem: 48.1, disk_max: 71 },
    { id: 2, name: 'pi', online: false, cpu: null, mem: null, disk_max: null },
  ],
  top_alert: { id: 9, severity: 'critical', title: 'nas offline', fired_at: AT - 60_000 },
};

describe('formatting', () => {
  it('rounds percentages and marks unknown values', () => {
    expect(percent(12.46)).toBe('12%');
    expect(percent(null)).toBe('–');
  });

  it('formats the clock as HH:mm', () => {
    expect(formatClock(AT)).toBe('09:05');
  });
});

describe('buildWidgetProps', () => {
  it('fills all three widgets from a summary', () => {
    const p = buildWidgetProps({ state: 'ok', hubName: 'Home', summary: SUMMARY, labels, deviceIdsChosen: true });
    expect(p.status).toEqual({
      state: 'ok',
      message: '',
      hubName: 'Home',
      online: 12,
      offline: 1,
      firing: 2,
      onlineLabel: 'widget.online',
      offlineLabel: 'widget.offline',
      firingLabel: 'widget.firing',
      updated: 'widget.updated{"time":"09:05"}',
    });
    expect(p.devices.devices).toEqual([
      { name: 'nas', online: true, cpu: '12%', mem: '48%', disk: '71%' },
      { name: 'pi', online: false, cpu: '–', mem: '–', disk: '–' },
    ]);
    expect(p.alert).toMatchObject({
      state: 'ok',
      firing: 2,
      title: 'nas offline',
      severity: 'critical',
      severityLabel: 'severity.critical',
      firingLabel: 'widget.firingCount{"n":2}',
    });
  });

  it('asks for devices when none are chosen', () => {
    const p = buildWidgetProps({ state: 'ok', hubName: 'Home', summary: { ...SUMMARY, devices: [] }, labels, deviceIdsChosen: false });
    expect(p.devices).toMatchObject({ state: 'noDevices', message: 'widget.noDevices' });
    expect(p.status.state).toBe('ok');
  });

  it('shows the sign-in message on every widget after a 401', () => {
    const p = buildWidgetProps({ state: 'signedOut', hubName: 'Home', summary: null, labels, deviceIdsChosen: true });
    for (const w of [p.status, p.devices, p.alert]) expect(w).toMatchObject({ state: 'signedOut', message: 'widget.signedOut' });
  });

  it('says there are no alerts', () => {
    const p = buildWidgetProps({ state: 'ok', hubName: 'Home', summary: { ...SUMMARY, top_alert: null }, labels, deviceIdsChosen: true });
    expect(p.alert).toMatchObject({ title: 'widget.noAlerts', severity: 'none', severityLabel: '' });
  });
});
```

创建 `mobile/src/widgets/__tests__/summary.test.ts`：

```ts
import type { FetchLike } from '@/api/client';

import { fetchSummary } from '../summary';

function fetchReturning(status: number, body: unknown): jest.MockedFunction<FetchLike> {
  return jest.fn(async () => ({
    status,
    headers: { get: () => null },
    text: async () => JSON.stringify(body),
  }));
}

const BODY = {
  at: 1,
  hub_name: 'home',
  counts: { online: 1, offline: 0, firing: 0, probes_down: 0 },
  devices: [],
  top_alert: null,
};

describe('fetchSummary', () => {
  it('uses the widget token and asks for at most four devices', async () => {
    const f = fetchReturning(200, BODY);
    const result = await fetchSummary('https://hub.example.com/', 'ovp_wgt_x', [1, 2, 3, 4, 5], f);
    expect(result).toEqual({ kind: 'ok', summary: BODY });
    const [url, init] = f.mock.calls[0];
    expect(url).toBe('https://hub.example.com/api/v1/mobile/summary?devices=1%2C2%2C3%2C4');
    expect(init.headers.Authorization).toBe('Bearer ovp_wgt_x');
  });

  it('omits the query without devices', async () => {
    const f = fetchReturning(200, BODY);
    await fetchSummary('https://hub.example.com', 'ovp_wgt_x', [], f);
    expect(f.mock.calls[0][0]).toBe('https://hub.example.com/api/v1/mobile/summary');
  });

  it('separates a revoked token from other failures', async () => {
    const unauthorized = { error: { code: 'unauthorized', message: 'no' } };
    await expect(fetchSummary('https://h', 't', [], fetchReturning(401, unauthorized))).resolves.toEqual({ kind: 'unauthorized' });
    await expect(fetchSummary('https://h', 't', [], fetchReturning(500, {}))).resolves.toEqual({ kind: 'error' });
    const offline: FetchLike = async () => {
      throw new Error('offline');
    };
    await expect(fetchSummary('https://h', 't', [], offline)).resolves.toEqual({ kind: 'error' });
  });
});
```

创建 `mobile/src/widgets/__tests__/refresh.test.ts`：

```ts
import type { HubRecord } from '@/stores/hubs';

import { widgetLabels } from '../labels';
import { refreshWidgets, widgetHub, type RefreshDeps } from '../refresh';
import type { MobileSummary, SummaryResult } from '../summary';
import type { OngoingAlert, WidgetSet } from '../types';

const INSTANCE = 'a'.repeat(32);

function hub(id: string, signedOut = false): HubRecord {
  return {
    id,
    baseUrl: `https://${id}.example.com`,
    name: `Hub ${id}`,
    instanceId: INSTANCE,
    version: null,
    user: { id: 1, username: 'u', role: 'viewer' },
    addedAt: 0,
    signedOut,
  };
}

const SUMMARY: MobileSummary = {
  at: 1,
  hub_name: 'x',
  counts: { online: 2, offline: 0, firing: 1, probes_down: 0 },
  devices: [{ id: 1, name: 'nas', online: true, cpu: 1, mem: 2, disk_max: 3 }],
  top_alert: { id: 9, severity: 'critical', title: 'disk full', fired_at: 100 },
};

function setup(result: SummaryResult, over: Partial<RefreshDeps> = {}) {
  const widgets: WidgetSet = {
    status: { updateSnapshot: jest.fn() },
    devices: { updateSnapshot: jest.fn() },
    alert: { updateSnapshot: jest.fn() },
  };
  const ongoing: OngoingAlert = { show: jest.fn(async () => undefined), endAll: jest.fn(async () => undefined) };
  const deps: RefreshDeps = {
    widgets,
    ongoing,
    hubState: () => ({ hubs: [hub('h1')], activeHubId: 'h1' }),
    deviceIds: jest.fn(() => [1]),
    tokens: jest.fn(async () => ({ token: 'ovp_mob_x', widgetToken: 'ovp_wgt_x' })),
    summary: jest.fn(async () => result),
    labels: () => widgetLabels((key) => key),
    ongoingAllowed: () => true,
    ...over,
  };
  return { deps, widgets, ongoing };
}

describe('widgetHub', () => {
  it('shows the active hub, else the first signed-in hub', () => {
    expect(widgetHub({ hubs: [hub('h1', true), hub('h2'), hub('h3')], activeHubId: 'h3' })?.id).toBe('h3');
    expect(widgetHub({ hubs: [hub('h1', true), hub('h2')], activeHubId: 'gone' })?.id).toBe('h2');
    expect(widgetHub({ hubs: [hub('h1', true), hub('h2')], activeHubId: null })?.id).toBe('h2');
    expect(widgetHub({ hubs: [], activeHubId: null })).toBeNull();
  });

  it('keeps a signed-out active hub so the widgets can ask to sign in again', () => {
    expect(widgetHub({ hubs: [hub('h1', true), hub('h2')], activeHubId: 'h1' })?.id).toBe('h1');
  });
});

describe('refreshWidgets', () => {
  it('skips when the platform has no widgets', async () => {
    const { deps } = setup({ kind: 'ok', summary: SUMMARY }, { widgets: null });
    await expect(refreshWidgets(deps)).resolves.toBe('skipped');
  });

  it('updates all widgets with the widget token and shows the critical alert', async () => {
    const { deps, widgets, ongoing } = setup({ kind: 'ok', summary: SUMMARY });
    await expect(refreshWidgets(deps)).resolves.toBe('ok');
    expect(deps.deviceIds).toHaveBeenCalledWith('h1');
    expect(deps.summary).toHaveBeenCalledWith('https://h1.example.com', 'ovp_wgt_x', [1]);
    expect(widgets.status.updateSnapshot).toHaveBeenCalledWith(expect.objectContaining({ state: 'ok', online: 2, hubName: 'Hub h1' }));
    expect(widgets.devices.updateSnapshot).toHaveBeenCalledWith(expect.objectContaining({ state: 'ok' }));
    expect(widgets.alert.updateSnapshot).toHaveBeenCalledWith(expect.objectContaining({ title: 'disk full' }));
    expect(ongoing.show).toHaveBeenCalledWith({
      key: 'h1:9',
      hubInstanceId: INSTANCE,
      alertId: 9,
      url: `ovp://open-alert?hub=${INSTANCE}&alert=9`,
      title: 'disk full',
      body: 'push.ongoingBody',
      props: { hubName: 'Hub h1', title: 'disk full', severityLabel: 'severity.critical', firedAt: 100 },
    });
  });

  it('ends the ongoing alert when nothing critical fires or it is not allowed', async () => {
    const calm = setup({ kind: 'ok', summary: { ...SUMMARY, top_alert: { ...SUMMARY.top_alert!, severity: 'warning' } } });
    await refreshWidgets(calm.deps);
    expect(calm.ongoing.endAll).toHaveBeenCalled();
    expect(calm.ongoing.show).not.toHaveBeenCalled();

    const off = setup({ kind: 'ok', summary: SUMMARY }, { ongoingAllowed: () => false });
    await refreshWidgets(off.deps);
    expect(off.ongoing.show).not.toHaveBeenCalled();
    expect(off.ongoing.endAll).toHaveBeenCalled();
  });

  it('asks to sign in again after a 401 or without tokens', async () => {
    const revoked = setup({ kind: 'unauthorized' });
    await expect(refreshWidgets(revoked.deps)).resolves.toBe('signedOut');
    expect(revoked.widgets.status.updateSnapshot).toHaveBeenCalledWith(
      expect.objectContaining({ state: 'signedOut', message: 'widget.signedOut' }),
    );
    expect(revoked.ongoing.endAll).toHaveBeenCalled();

    const noTokens = setup({ kind: 'ok', summary: SUMMARY }, { tokens: jest.fn(async () => null) });
    await expect(refreshWidgets(noTokens.deps)).resolves.toBe('signedOut');
    expect(noTokens.deps.summary).not.toHaveBeenCalled();
  });

  it('keeps the last snapshot on network errors', async () => {
    const { deps, widgets } = setup({ kind: 'error' });
    await expect(refreshWidgets(deps)).resolves.toBe('error');
    expect(widgets.status.updateSnapshot).not.toHaveBeenCalled();
  });

  it('asks to add a server when there is none', async () => {
    const { deps, widgets } = setup({ kind: 'ok', summary: SUMMARY }, { hubState: () => ({ hubs: [], activeHubId: null }) });
    await expect(refreshWidgets(deps)).resolves.toBe('noHub');
    expect(widgets.alert.updateSnapshot).toHaveBeenCalledWith(expect.objectContaining({ state: 'noHub', message: 'widget.noHub' }));
  });
});
```

创建 `mobile/src/widgets/__tests__/backgroundTask.test.ts`：

```ts
import * as BackgroundTask from 'expo-background-task';
import * as TaskManager from 'expo-task-manager';

import { defineWidgetRefreshTask, registerWidgetRefreshTask, WIDGET_REFRESH_TASK } from '../backgroundTask';
import { refreshWidgets } from '../refresh';

jest.mock('../refresh', () => ({ refreshWidgets: jest.fn(async () => 'ok') }));

describe('widget refresh task', () => {
  it('registers every 15 minutes at most', async () => {
    await registerWidgetRefreshTask();
    expect(BackgroundTask.registerTaskAsync).toHaveBeenCalledWith('ovp-widget-refresh', { minimumInterval: 15 });
  });

  it('defines the task once and refreshes the widgets in it', async () => {
    jest.mocked(TaskManager.isTaskDefined).mockReturnValueOnce(false);
    defineWidgetRefreshTask();
    expect(TaskManager.defineTask).toHaveBeenCalledWith(WIDGET_REFRESH_TASK, expect.any(Function));
    const task = jest.mocked(TaskManager.defineTask).mock.calls[0][1] as () => Promise<number>;
    await expect(task()).resolves.toBe(BackgroundTask.BackgroundTaskResult.Success);
    expect(refreshWidgets).toHaveBeenCalled();

    jest.mocked(refreshWidgets).mockResolvedValueOnce('error');
    await expect(task()).resolves.toBe(BackgroundTask.BackgroundTaskResult.Failed);
  });

  it('does not define the task twice', () => {
    jest.mocked(TaskManager.isTaskDefined).mockReturnValueOnce(true);
    defineWidgetRefreshTask();
    expect(TaskManager.defineTask).not.toHaveBeenCalled();
  });
});
```

Run: `pnpm exec jest src/widgets`

Expected：4 个测试文件 FAIL（模块不存在）。

- [ ] **Step 3: 写 `types.ts`、`labels.ts`、`props.ts`**

创建 `mobile/src/widgets/types.ts`：

```ts
import type { Severity } from '@/api/types';

export type WidgetState = 'ok' | 'signedOut' | 'noHub' | 'noDevices';

// Widgets run in an isolated runtime without i18n, so every text arrives
// already translated and formatted.

export interface StatusWidgetProps {
  state: WidgetState;
  /** Shown instead of the numbers when state is not "ok". */
  message: string;
  hubName: string;
  online: number;
  offline: number;
  firing: number;
  onlineLabel: string;
  offlineLabel: string;
  firingLabel: string;
  updated: string;
}

export interface DeviceCell {
  name: string;
  online: boolean;
  cpu: string;
  mem: string;
  disk: string;
}

export interface DevicesWidgetProps {
  state: WidgetState;
  message: string;
  hubName: string;
  devices: DeviceCell[];
  cpuLabel: string;
  memLabel: string;
  diskLabel: string;
  offlineLabel: string;
  updated: string;
}

export interface AlertWidgetProps {
  state: WidgetState;
  message: string;
  hubName: string;
  firing: number;
  title: string;
  severity: Severity | 'none';
  severityLabel: string;
  firingLabel: string;
  updated: string;
}

export interface AlertActivityProps {
  hubName: string;
  title: string;
  severityLabel: string;
  /** Unix ms; the activity shows the elapsed time since then. */
  firedAt: number;
}

export interface WidgetHandle<P> {
  updateSnapshot(props: P): void;
}

export interface WidgetSet {
  status: WidgetHandle<StatusWidgetProps>;
  devices: WidgetHandle<DevicesWidgetProps>;
  alert: WidgetHandle<AlertWidgetProps>;
}

export interface OngoingAlertInfo {
  /** "<local hub id>:<alert id>" */
  key: string;
  hubInstanceId: string;
  alertId: number;
  /** ovp://open-alert?hub=…&alert=… */
  url: string;
  title: string;
  body: string;
  props: AlertActivityProps;
}

/** Live Activity on iOS, ongoing notification on Android. */
export interface OngoingAlert {
  show(info: OngoingAlertInfo): Promise<void>;
  endAll(): Promise<void>;
}
```

创建 `mobile/src/widgets/labels.ts`：

```ts
import type { Severity } from '@/api/types';
import type { Translate } from '@/push/constants';

export interface WidgetLabels {
  online: string;
  offline: string;
  firing: string;
  cpu: string;
  mem: string;
  disk: string;
  deviceOffline: string;
  noAlerts: string;
  signedOut: string;
  noHub: string;
  noDevices: string;
  firingCount(n: number): string;
  updated(time: string): string;
  severity(severity: Severity): string;
  ongoingBody(hub: string): string;
}

export function widgetLabels(t: Translate): WidgetLabels {
  return {
    online: t('widget.online'),
    offline: t('widget.offline'),
    firing: t('widget.firing'),
    cpu: t('widget.cpu'),
    mem: t('widget.mem'),
    disk: t('widget.disk'),
    deviceOffline: t('widget.deviceOffline'),
    noAlerts: t('widget.noAlerts'),
    signedOut: t('widget.signedOut'),
    noHub: t('widget.noHub'),
    noDevices: t('widget.noDevices'),
    firingCount: (n) => t('widget.firingCount', { n }),
    updated: (time) => t('widget.updated', { time }),
    severity: (severity) => t(`severity.${severity}`),
    ongoingBody: (hub) => t('push.ongoingBody', { hub }),
  };
}

/** Local time as HH:mm. */
export function formatClock(ms: number): string {
  const d = new Date(ms);
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`;
}
```

创建 `mobile/src/widgets/props.ts`：

```ts
import { formatClock, type WidgetLabels } from './labels';
import type { MobileSummary } from './summary';
import type { AlertWidgetProps, DevicesWidgetProps, StatusWidgetProps, WidgetState } from './types';

const UNKNOWN = '–';

export function percent(value: number | null): string {
  return value === null || !Number.isFinite(value) ? UNKNOWN : `${Math.round(value)}%`;
}

export interface WidgetPropsInput {
  state: Exclude<WidgetState, 'noDevices'>;
  hubName: string;
  summary: MobileSummary | null;
  labels: WidgetLabels;
  /** The user picked devices for the devices widget. */
  deviceIdsChosen: boolean;
}

export interface WidgetPropsSet {
  status: StatusWidgetProps;
  devices: DevicesWidgetProps;
  alert: AlertWidgetProps;
}

export function buildWidgetProps(input: WidgetPropsInput): WidgetPropsSet {
  const { state, hubName, summary, labels } = input;
  const message = state === 'signedOut' ? labels.signedOut : state === 'noHub' ? labels.noHub : '';
  const updated = summary ? labels.updated(formatClock(summary.at)) : '';
  const counts = summary?.counts ?? { online: 0, offline: 0, firing: 0, probes_down: 0 };

  const status: StatusWidgetProps = {
    state,
    message,
    hubName,
    online: counts.online,
    offline: counts.offline,
    firing: counts.firing,
    onlineLabel: labels.online,
    offlineLabel: labels.offline,
    firingLabel: labels.firing,
    updated,
  };

  const devicesState: WidgetState = state === 'ok' && !input.deviceIdsChosen ? 'noDevices' : state;
  const devices: DevicesWidgetProps = {
    state: devicesState,
    message: devicesState === 'noDevices' ? labels.noDevices : message,
    hubName,
    devices: (summary?.devices ?? []).slice(0, 4).map((d) => ({
      name: d.name,
      online: d.online,
      cpu: percent(d.cpu),
      mem: percent(d.mem),
      disk: percent(d.disk_max),
    })),
    cpuLabel: labels.cpu,
    memLabel: labels.mem,
    diskLabel: labels.disk,
    offlineLabel: labels.deviceOffline,
    updated,
  };

  const top = summary?.top_alert ?? null;
  const alert: AlertWidgetProps = {
    state,
    message,
    hubName,
    firing: counts.firing,
    title: top ? top.title : labels.noAlerts,
    severity: top ? top.severity : 'none',
    severityLabel: top ? labels.severity(top.severity) : '',
    firingLabel: labels.firingCount(counts.firing),
    updated,
  };

  return { status, devices, alert };
}
```

- [ ] **Step 4: 写 `summary.ts`、`registry.ts`**

创建 `mobile/src/widgets/summary.ts`：

```ts
import { createApiClient, type FetchLike } from '@/api/client';
import { isApiError } from '@/api/errors';
import type { Schemas } from '@/api/types';

export type MobileSummary = Schemas['MobileSummary'];

export type SummaryResult = { kind: 'ok'; summary: MobileSummary } | { kind: 'unauthorized' } | { kind: 'error' };

/**
 * GET /api/v1/mobile/summary with the widget token (ovp_wgt_…). A 401 means
 * the phone was revoked; it is reported, not acted on: the phone token's own
 * 401 handling signs the hub out.
 */
export async function fetchSummary(
  baseUrl: string,
  widgetToken: string,
  deviceIds: readonly number[],
  fetchImpl?: FetchLike,
): Promise<SummaryResult> {
  const api = createApiClient({ baseUrl, getToken: () => widgetToken, fetchImpl, timeoutMs: 10_000 });
  const ids = deviceIds.slice(0, 4);
  try {
    const summary = await api.get<MobileSummary>('/api/v1/mobile/summary', {
      query: ids.length > 0 ? { devices: ids.join(',') } : undefined,
    });
    return { kind: 'ok', summary };
  } catch (e) {
    if (isApiError(e) && e.kind === 'http' && e.status === 401) return { kind: 'unauthorized' };
    return { kind: 'error' };
  }
}
```

创建 `mobile/src/widgets/registry.ts`：

```ts
import type { OngoingAlert, WidgetSet } from './types';

// Fallback for platforms without widgets (and for TypeScript). Metro picks
// registry.ios.ts / registry.android.ts on the phones.
export const widgetSet: WidgetSet | null = null;
export const ongoingAlert: OngoingAlert | null = null;
```

- [ ] **Step 5: 写 `refresh.ts` 与 `backgroundTask.ts`**

创建 `mobile/src/widgets/refresh.ts`：

```ts
import { features } from '@/config/features';
import i18n from '@/i18n';
import { openAlertUrl } from '@/push/response';
import { usePushStatus } from '@/push/store';
import { getHubTokens, useHubs, type HubRecord } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import type { HubTokens } from '@/stores/secureTokens';

import { widgetLabels, type WidgetLabels } from './labels';
import { buildWidgetProps, type WidgetPropsSet } from './props';
import { ongoingAlert, widgetSet } from './registry';
import { fetchSummary, type MobileSummary, type SummaryResult } from './summary';
import type { OngoingAlert, WidgetSet } from './types';

export type RefreshOutcome = 'skipped' | 'ok' | 'signedOut' | 'noHub' | 'error';

export interface RefreshDeps {
  widgets: WidgetSet | null;
  ongoing: OngoingAlert | null;
  hubState(): { hubs: readonly HubRecord[]; activeHubId: string | null };
  /** Devices chosen for the devices widget (usePrefs.widgetDevices). */
  deviceIds(hubId: string): readonly number[];
  tokens(hubId: string): Promise<HubTokens | null>;
  summary(baseUrl: string, widgetToken: string, deviceIds: readonly number[]): Promise<SummaryResult>;
  labels(): WidgetLabels;
  /** Live Activity / ongoing notification only where push via the relay works (spec 9). */
  ongoingAllowed(hub: HubRecord): boolean;
}

/** The widgets follow the hub selected in the app, else the first signed-in hub. */
export function widgetHub(state: { hubs: readonly HubRecord[]; activeHubId: string | null }): HubRecord | null {
  return state.hubs.find((h) => h.id === state.activeHubId) ?? state.hubs.find((h) => !h.signedOut) ?? null;
}

export function defaultRefreshDeps(): RefreshDeps {
  return {
    widgets: features.widgets ? widgetSet : null,
    ongoing: ongoingAlert,
    hubState: () => useHubs.getState(),
    deviceIds: (hubId) => usePrefs.getState().widgetDevices[hubId] ?? [],
    tokens: (hubId) => getHubTokens(hubId),
    summary: (baseUrl, token, ids) => fetchSummary(baseUrl, token, ids),
    labels: () => widgetLabels((key, options) => String(i18n.t(key, options))),
    ongoingAllowed: (hub) => {
      const prefs = usePrefs.getState();
      const state = usePushStatus.getState().hubs[hub.id];
      return prefs.pushEnabled && prefs.pushOngoing && state?.registered === true && state.pushAvailable;
    },
  };
}

function render(widgets: WidgetSet, props: WidgetPropsSet): void {
  widgets.status.updateSnapshot(props.status);
  widgets.devices.updateSnapshot(props.devices);
  widgets.alert.updateSnapshot(props.alert);
}

async function endOngoing(deps: RefreshDeps): Promise<void> {
  try {
    await deps.ongoing?.endAll();
  } catch {
    // A failed dismissal must not break the widget refresh.
  }
}

async function syncOngoing(deps: RefreshDeps, hub: HubRecord, summary: MobileSummary, labels: WidgetLabels) {
  const top = summary.top_alert;
  if (!deps.ongoing) return;
  if (!top || top.severity !== 'critical' || !hub.instanceId || !deps.ongoingAllowed(hub)) {
    await endOngoing(deps);
    return;
  }
  try {
    await deps.ongoing.show({
      key: `${hub.id}:${top.id}`,
      hubInstanceId: hub.instanceId,
      alertId: top.id,
      url: openAlertUrl(hub.instanceId, top.id),
      title: top.title,
      body: labels.ongoingBody(hub.name),
      props: { hubName: hub.name, title: top.title, severityLabel: labels.severity('critical'), firedAt: top.fired_at },
    });
  } catch {
    // Live Activities may be switched off by the user; the widgets still count.
  }
}

export async function refreshWidgets(deps: RefreshDeps = defaultRefreshDeps()): Promise<RefreshOutcome> {
  const widgets = deps.widgets;
  if (!widgets) return 'skipped';
  const labels = deps.labels();
  const hub = widgetHub(deps.hubState());
  const deviceIds = hub ? deps.deviceIds(hub.id) : [];
  const show = (state: 'ok' | 'signedOut' | 'noHub', hubName: string, summary: MobileSummary | null) =>
    render(widgets, buildWidgetProps({ state, hubName, summary, labels, deviceIdsChosen: deviceIds.length > 0 }));

  if (!hub) {
    show('noHub', '', null);
    await endOngoing(deps);
    return 'noHub';
  }
  const tokens = hub.signedOut ? null : await deps.tokens(hub.id);
  if (!tokens) {
    show('signedOut', hub.name, null);
    await endOngoing(deps);
    return 'signedOut';
  }
  const result = await deps.summary(hub.baseUrl, tokens.widgetToken, deviceIds);
  if (result.kind === 'unauthorized') {
    show('signedOut', hub.name, null);
    await endOngoing(deps);
    return 'signedOut';
  }
  if (result.kind === 'error') return 'error';
  show('ok', hub.name, result.summary);
  await syncOngoing(deps, hub, result.summary, labels);
  return 'ok';
}
```

创建 `mobile/src/widgets/backgroundTask.ts`：

```ts
import * as BackgroundTask from 'expo-background-task';
import * as TaskManager from 'expo-task-manager';

import { features } from '@/config/features';
import { initI18n } from '@/i18n';
import { usePushStatus } from '@/push/store';
import { useHubs } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { whenHydrated } from '@/stores/whenHydrated';

import { refreshWidgets } from './refresh';

export const WIDGET_REFRESH_TASK = 'ovp-widget-refresh';

/** Must run at module scope on every start, including headless background starts. */
export function defineWidgetRefreshTask(): void {
  if (TaskManager.isTaskDefined(WIDGET_REFRESH_TASK)) return;
  TaskManager.defineTask(WIDGET_REFRESH_TASK, async () => {
    try {
      // Tokens have no requireAuthentication (the biometric lock is app-level), so this works locked.
      await Promise.all([whenHydrated(useHubs), whenHydrated(usePushStatus), whenHydrated(usePrefs)]);
      initI18n(usePrefs.getState().language);
      const outcome = await refreshWidgets();
      return outcome === 'error' ? BackgroundTask.BackgroundTaskResult.Failed : BackgroundTask.BackgroundTaskResult.Success;
    } catch {
      return BackgroundTask.BackgroundTaskResult.Failed;
    }
  });
}

/** WorkManager on Android, BGTaskScheduler on iOS; the system decides the real interval (minimum 15 minutes). */
export async function registerWidgetRefreshTask(): Promise<void> {
  if (!features.widgets) return;
  try {
    await BackgroundTask.registerTaskAsync(WIDGET_REFRESH_TASK, { minimumInterval: 15 });
  } catch {
    // Not available (iOS simulator, restricted by the user): foreground refresh still works.
  }
}
```

- [ ] **Step 6: 运行测试，确认通过**

Run: `pnpm exec jest src/widgets src/i18n && pnpm typecheck && pnpm lint`

Expected：全部 PASS；无错误。`props.test.ts` 的 `formatClock` 用例依赖本机时区以外的东西都没有（用本地时间构造、本地时间格式化）。

- [ ] **Step 7: Commit**

```bash
git add mobile/src/widgets mobile/src/i18n/en.json mobile/src/i18n/zh-CN.json
git commit -m "feat(mobile): refresh widget data with the widget token and track critical alerts"
```

---

### Task 9: 小组件与实时活动的原生布局

三个小组件各写一份 SwiftUI（iOS）与 Compose（安卓）布局，加一个 iOS 实时活动布局；`registry.ios.ts`、`registry.android.ts` 把它们接到任务 8 的接口上。安卓的「严重告警常驻」用 `expo-notifications` 发一条本地常驻通知（渠道 `ovp_ongoing`）；iOS 用实时活动，**只能在前台启动**（ActivityKit 的限制），在后台只能更新或结束。布局文件受 `'widget'` 指令限制：只用 `@expo/ui` 组件、不用 Hook、所有常量写在函数体内。

**Files:**
- Create: `mobile/src/widgets/ios/StatusWidget.tsx`、`DevicesWidget.tsx`、`AlertWidget.tsx`、`AlertActivity.tsx`
- Create: `mobile/src/widgets/android/StatusWidget.tsx`、`DevicesWidget.tsx`、`AlertWidget.tsx`
- Create: `mobile/src/widgets/registry.ios.ts`、`mobile/src/widgets/registry.android.ts`
- Test: `mobile/src/widgets/__tests__/registry.ios.test.ts`、`mobile/src/widgets/__tests__/registry.android.test.ts`

**Interfaces:**
- Consumes: 任务 8 的 `StatusWidgetProps`、`DevicesWidgetProps`、`AlertWidgetProps`、`AlertActivityProps`、`WidgetSet`、`OngoingAlert`、`OngoingAlertInfo`；任务 6 的 `CHANNEL_ONGOING`；`expo-widgets`（`createWidget`、`createLiveActivity`、`WidgetEnvironment`、`LiveActivityEnvironment`）；`@expo/ui/swift-ui`（`VStack`、`HStack`、`Spacer`、`Text`、`Image`）与其 `modifiers`（`containerBackground`、`font`、`foregroundStyle`、`lineLimit`、`monospacedDigit`、`padding`）；`@expo/ui/jetpack-compose`（`Column`、`Row`、`Text`）与其 `modifiers`（`background`、`fillMaxSize`、`fillMaxWidth`、`paddingAll`、`width`）；`expo-notifications`（`scheduleNotificationAsync`、`dismissNotificationAsync`）。
- Produces:
  - 小组件名 `OvpStatus`、`OvpDevices`、`OvpAlert`（与任务 1 的 `WIDGET_NAMES` 一致）；实时活动名 `OvpAlertActivity`。
  - `registry.ios.ts`：`widgetSet`、`ongoingAlert`、`createIosOngoing(factory: ActivityFactory<AlertActivityProps>, isForeground: () => boolean): OngoingAlert`。
  - `registry.android.ts`：`widgetSet`、`ongoingAlert`、`ONGOING_NOTIFICATION_ID = 'ovp-ongoing-alert'`。

- [ ] **Step 1: 核对 `@expo/ui` 的导出**

```bash
grep -rhoE "export (declare )?(function|const) (containerBackground|font|foregroundStyle|lineLimit|monospacedDigit|padding)\b" node_modules/@expo/ui/build/swift-ui | sort -u
grep -rhoE "export (declare )?(function|const) (background|fillMaxSize|fillMaxWidth|paddingAll|width)\b" node_modules/@expo/ui/build/jetpack-compose | sort -u
grep -rhoE "export (declare )?(function|const) (createWidget|createLiveActivity)\b" node_modules/expo-widgets/build | sort -u
```

Expected：第一条 6 行、第二条 5 行、第三条 2 行。少了哪个，就到对应 `*.d.ts` 找替代名并在本任务的布局里替换，提交说明里记下。

- [ ] **Step 2: 写失败的测试（平台注册表）**

创建 `mobile/src/widgets/__tests__/registry.ios.test.ts`：

```ts
import { createIosOngoing, widgetSet } from '../registry.ios';
import type { AlertActivityProps, OngoingAlertInfo } from '../types';

const PROPS: AlertActivityProps = { hubName: 'Home', title: 'disk full', severityLabel: 'Critical', firedAt: 100 };
const INFO: OngoingAlertInfo = {
  key: 'h1:9',
  hubInstanceId: 'a'.repeat(32),
  alertId: 9,
  url: 'ovp://open-alert?hub=aa&alert=9',
  title: 'disk full',
  body: 'Critical alert on Home',
  props: PROPS,
};

function instance() {
  return { update: jest.fn(async () => undefined), end: jest.fn(async () => undefined) };
}

describe('iOS registry', () => {
  it('exposes the three widgets', () => {
    expect(widgetSet).not.toBeNull();
    expect(widgetSet?.status.updateSnapshot).toEqual(expect.any(Function));
  });

  it('starts a Live Activity only in the foreground', async () => {
    const started = instance();
    const factory = { start: jest.fn(() => started), getInstances: jest.fn(() => [] as ReturnType<typeof instance>[]) };
    await createIosOngoing(factory, () => false).show(INFO);
    expect(factory.start).not.toHaveBeenCalled();
    await createIosOngoing(factory, () => true).show(INFO);
    expect(factory.start).toHaveBeenCalledWith(PROPS, INFO.url);
  });

  it('updates the running activity and ends extra ones', async () => {
    const a = instance();
    const b = instance();
    const factory = { start: jest.fn(), getInstances: jest.fn(() => [a, b]) };
    await createIosOngoing(factory, () => false).show(INFO);
    expect(a.update).toHaveBeenCalledWith(PROPS);
    expect(b.end).toHaveBeenCalledWith('immediate');
    expect(factory.start).not.toHaveBeenCalled();
  });

  it('ends every activity', async () => {
    const a = instance();
    const factory = { start: jest.fn(), getInstances: jest.fn(() => [a]) };
    await createIosOngoing(factory, () => true).endAll();
    expect(a.end).toHaveBeenCalledWith('immediate');
  });
});
```

创建 `mobile/src/widgets/__tests__/registry.android.test.ts`：

```ts
import * as Notifications from 'expo-notifications';

import { ONGOING_NOTIFICATION_ID, ongoingAlert, widgetSet } from '../registry.android';

describe('Android registry', () => {
  it('exposes the three widgets', () => {
    expect(widgetSet?.alert.updateSnapshot).toEqual(expect.any(Function));
  });

  it('posts one sticky notification and replaces it', async () => {
    await ongoingAlert?.show({
      key: 'h1:9',
      hubInstanceId: 'a'.repeat(32),
      alertId: 9,
      url: 'ovp://open-alert',
      title: 'disk full',
      body: 'Critical alert on Home',
      props: { hubName: 'Home', title: 'disk full', severityLabel: 'Critical', firedAt: 100 },
    });
    expect(Notifications.scheduleNotificationAsync).toHaveBeenCalledWith({
      identifier: ONGOING_NOTIFICATION_ID,
      content: {
        title: 'disk full',
        body: 'Critical alert on Home',
        sticky: true,
        autoDismiss: false,
        data: { hub: 'a'.repeat(32), alert_id: '9', event: 'ongoing' },
      },
      trigger: { channelId: 'ovp_ongoing' },
    });
  });

  it('dismisses it', async () => {
    await ongoingAlert?.endAll();
    expect(Notifications.dismissNotificationAsync).toHaveBeenCalledWith(ONGOING_NOTIFICATION_ID);
  });
});
```

Run: `pnpm exec jest src/widgets/__tests__/registry`

Expected：两个文件 FAIL（`Cannot find module '../registry.ios'` / `'../registry.android'`）。

- [ ] **Step 3: 写 iOS 布局**

创建 `mobile/src/widgets/ios/StatusWidget.tsx`：

```tsx
import { HStack, Spacer, Text, VStack } from '@expo/ui/swift-ui';
import { containerBackground, font, foregroundStyle, lineLimit } from '@expo/ui/swift-ui/modifiers';
import { createWidget, type WidgetEnvironment } from 'expo-widgets';
import { PlatformColor } from 'react-native';

import type { StatusWidgetProps } from '../types';

const StatusWidget = (props: StatusWidgetProps, environment: WidgetEnvironment) => {
  'widget';
  const muted = '#8E8E93';
  const green = '#34C759';
  const red = '#FF3B30';
  const orange = '#FF9500';
  const background = containerBackground(PlatformColor('systemBackground'), 'widget');
  if (props.state !== 'ok') {
    return (
      <VStack alignment="leading" spacing={4} modifiers={[background]}>
        <Text modifiers={[font({ size: 13, weight: 'semibold' }), lineLimit(1)]}>{props.hubName}</Text>
        <Text modifiers={[font({ size: 12 }), foregroundStyle(muted), lineLimit(3)]}>{props.message}</Text>
      </VStack>
    );
  }
  const size = environment.widgetFamily === 'systemSmall' ? 22 : 30;
  return (
    <VStack alignment="leading" spacing={6} modifiers={[background]}>
      <Text modifiers={[font({ size: 13, weight: 'semibold' }), lineLimit(1)]}>{props.hubName}</Text>
      <HStack spacing={12}>
        <VStack alignment="leading" spacing={0}>
          <Text modifiers={[font({ size, weight: 'bold' }), foregroundStyle(green)]}>{String(props.online)}</Text>
          <Text modifiers={[font({ size: 11 }), foregroundStyle(muted)]}>{props.onlineLabel}</Text>
        </VStack>
        <VStack alignment="leading" spacing={0}>
          <Text modifiers={[font({ size, weight: 'bold' }), foregroundStyle(props.offline > 0 ? red : muted)]}>
            {String(props.offline)}
          </Text>
          <Text modifiers={[font({ size: 11 }), foregroundStyle(muted)]}>{props.offlineLabel}</Text>
        </VStack>
        <VStack alignment="leading" spacing={0}>
          <Text modifiers={[font({ size, weight: 'bold' }), foregroundStyle(props.firing > 0 ? orange : muted)]}>
            {String(props.firing)}
          </Text>
          <Text modifiers={[font({ size: 11 }), foregroundStyle(muted)]}>{props.firingLabel}</Text>
        </VStack>
      </HStack>
      <Spacer />
      <Text modifiers={[font({ size: 10 }), foregroundStyle(muted)]}>{props.updated}</Text>
    </VStack>
  );
};

export default createWidget('OvpStatus', StatusWidget, {
  state: 'noHub',
  message: 'Open the app to add a server',
  hubName: 'OmniViewPlus',
  online: 0,
  offline: 0,
  firing: 0,
  onlineLabel: '',
  offlineLabel: '',
  firingLabel: '',
  updated: '',
});
```

创建 `mobile/src/widgets/ios/DevicesWidget.tsx`：

```tsx
import { HStack, Spacer, Text, VStack } from '@expo/ui/swift-ui';
import { containerBackground, font, foregroundStyle, lineLimit } from '@expo/ui/swift-ui/modifiers';
import { createWidget, type WidgetEnvironment } from 'expo-widgets';
import { PlatformColor } from 'react-native';

import type { DevicesWidgetProps } from '../types';

const DevicesWidget = (props: DevicesWidgetProps, environment: WidgetEnvironment) => {
  'widget';
  const muted = '#8E8E93';
  const red = '#FF3B30';
  const background = containerBackground(PlatformColor('systemBackground'), 'widget');
  if (props.state !== 'ok') {
    return (
      <VStack alignment="leading" spacing={4} modifiers={[background]}>
        <Text modifiers={[font({ size: 13, weight: 'semibold' }), lineLimit(1)]}>{props.hubName}</Text>
        <Text modifiers={[font({ size: 12 }), foregroundStyle(muted), lineLimit(3)]}>{props.message}</Text>
      </VStack>
    );
  }
  if (environment.widgetFamily === 'systemSmall') {
    const d = props.devices[0];
    if (!d) {
      return (
        <VStack alignment="leading" modifiers={[background]}>
          <Text modifiers={[font({ size: 12 }), foregroundStyle(muted)]}>{props.offlineLabel}</Text>
        </VStack>
      );
    }
    return (
      <VStack alignment="leading" spacing={4} modifiers={[background]}>
        <Text modifiers={[font({ size: 14, weight: 'semibold' }), lineLimit(1), foregroundStyle(d.online ? '#34C759' : red)]}>
          {d.name}
        </Text>
        <Text modifiers={[font({ size: 13 })]}>{`${props.cpuLabel} ${d.cpu}`}</Text>
        <Text modifiers={[font({ size: 13 })]}>{`${props.memLabel} ${d.mem}`}</Text>
        <Text modifiers={[font({ size: 13 })]}>{`${props.diskLabel} ${d.disk}`}</Text>
        <Spacer />
        <Text modifiers={[font({ size: 10 }), foregroundStyle(muted)]}>{props.updated}</Text>
      </VStack>
    );
  }
  return (
    <VStack alignment="leading" spacing={4} modifiers={[background]}>
      {props.devices.map((d) => (
        <HStack key={d.name} spacing={8}>
          <Text modifiers={[font({ size: 13, weight: 'semibold' }), lineLimit(1), foregroundStyle(d.online ? '#34C759' : red)]}>
            {d.name}
          </Text>
          <Spacer />
          <Text modifiers={[font({ size: 12 }), foregroundStyle(muted)]}>
            {d.online ? `${props.cpuLabel} ${d.cpu}  ${props.memLabel} ${d.mem}  ${props.diskLabel} ${d.disk}` : props.offlineLabel}
          </Text>
        </HStack>
      ))}
      <Spacer />
      <Text modifiers={[font({ size: 10 }), foregroundStyle(muted)]}>{props.updated}</Text>
    </VStack>
  );
};

export default createWidget('OvpDevices', DevicesWidget, {
  state: 'noHub',
  message: 'Open the app to add a server',
  hubName: 'OmniViewPlus',
  devices: [],
  cpuLabel: 'CPU',
  memLabel: 'Mem',
  diskLabel: 'Disk',
  offlineLabel: '',
  updated: '',
});
```

创建 `mobile/src/widgets/ios/AlertWidget.tsx`：

```tsx
import { Spacer, Text, VStack } from '@expo/ui/swift-ui';
import { containerBackground, font, foregroundStyle, lineLimit } from '@expo/ui/swift-ui/modifiers';
import { createWidget, type WidgetEnvironment } from 'expo-widgets';
import { PlatformColor } from 'react-native';

import type { AlertWidgetProps } from '../types';

const AlertWidget = (props: AlertWidgetProps, environment: WidgetEnvironment) => {
  'widget';
  const muted = '#8E8E93';
  const colors: Record<string, string> = { critical: '#FF3B30', warning: '#FF9500', info: '#007AFF', none: '#34C759' };
  const background = containerBackground(PlatformColor('systemBackground'), 'widget');
  if (props.state !== 'ok') {
    return (
      <VStack alignment="leading" spacing={4} modifiers={[background]}>
        <Text modifiers={[font({ size: 13, weight: 'semibold' }), lineLimit(1)]}>{props.hubName}</Text>
        <Text modifiers={[font({ size: 12 }), foregroundStyle(muted), lineLimit(3)]}>{props.message}</Text>
      </VStack>
    );
  }
  const lines = environment.widgetFamily === 'systemSmall' ? 3 : 2;
  return (
    <VStack alignment="leading" spacing={4} modifiers={[background]}>
      <Text modifiers={[font({ size: 12, weight: 'semibold' }), foregroundStyle(colors[props.severity])]}>
        {props.severity === 'none' ? props.hubName : `${props.severityLabel} · ${props.firingLabel}`}
      </Text>
      <Text modifiers={[font({ size: 15, weight: 'semibold' }), lineLimit(lines)]}>{props.title}</Text>
      <Spacer />
      <Text modifiers={[font({ size: 10 }), foregroundStyle(muted)]}>{props.updated}</Text>
    </VStack>
  );
};

export default createWidget('OvpAlert', AlertWidget, {
  state: 'noHub',
  message: 'Open the app to add a server',
  hubName: 'OmniViewPlus',
  firing: 0,
  title: '',
  severity: 'none',
  severityLabel: '',
  firingLabel: '',
  updated: '',
});
```

创建 `mobile/src/widgets/ios/AlertActivity.tsx`：

```tsx
import { HStack, Image, Spacer, Text, VStack } from '@expo/ui/swift-ui';
import { font, foregroundStyle, lineLimit, monospacedDigit, padding } from '@expo/ui/swift-ui/modifiers';
import { createLiveActivity, type LiveActivityEnvironment } from 'expo-widgets';

import type { AlertActivityProps } from '../types';

const AlertActivity = (props: AlertActivityProps, environment: LiveActivityEnvironment) => {
  'widget';
  const red = environment.isLuminanceReduced ? '#FFFFFF' : '#FF3B30';
  const muted = '#8E8E93';
  const since = new Date(props.firedAt);
  return {
    banner: (
      <VStack alignment="leading" spacing={6} modifiers={[padding({ all: 14 })]}>
        <HStack spacing={6}>
          <Image systemName="exclamationmark.triangle.fill" color={red} />
          <Text modifiers={[font({ size: 15, weight: 'bold' }), lineLimit(2)]}>{props.title}</Text>
        </HStack>
        <HStack>
          <Text modifiers={[font({ size: 13 }), foregroundStyle(muted)]}>{`${props.severityLabel} · ${props.hubName}`}</Text>
          <Spacer />
          <Text date={since} dateStyle="timer" modifiers={[font({ size: 13 }), monospacedDigit()]} />
        </HStack>
      </VStack>
    ),
    compactLeading: <Image systemName="exclamationmark.triangle.fill" color={red} />,
    compactTrailing: <Text date={since} dateStyle="timer" modifiers={[monospacedDigit()]} />,
    minimal: <Image systemName="exclamationmark.triangle.fill" color={red} />,
    expandedLeading: <Image systemName="exclamationmark.triangle.fill" color={red} />,
    expandedTrailing: <Text date={since} dateStyle="timer" modifiers={[monospacedDigit()]} />,
    expandedBottom: (
      <VStack alignment="leading" spacing={2} modifiers={[padding({ all: 8 })]}>
        <Text modifiers={[font({ size: 14, weight: 'semibold' }), lineLimit(2)]}>{props.title}</Text>
        <Text modifiers={[font({ size: 12 }), foregroundStyle(muted)]}>{props.hubName}</Text>
      </VStack>
    ),
  };
};

export default createLiveActivity('OvpAlertActivity', AlertActivity);
```

- [ ] **Step 4: 写安卓布局**

创建 `mobile/src/widgets/android/StatusWidget.tsx`：

```tsx
import { Column, Row, Text } from '@expo/ui/jetpack-compose';
import { background, fillMaxSize, paddingAll, width } from '@expo/ui/jetpack-compose/modifiers';
import { createWidget, type WidgetEnvironment } from 'expo-widgets';

import type { StatusWidgetProps } from '../types';

const StatusWidget = (props: StatusWidgetProps, environment: WidgetEnvironment) => {
  'widget';
  const dark = environment.colorScheme === 'dark';
  const surface = dark ? '#1C1C1E' : '#FFFFFF';
  const ink = dark ? '#FFFFFF' : '#1C1C1E';
  const muted = '#8E8E93';
  const green = '#34C759';
  const red = '#FF3B30';
  const orange = '#FF9500';
  if (props.state !== 'ok') {
    return (
      <Column modifiers={[fillMaxSize(), background(surface), paddingAll(12)]}>
        <Text color={ink} maxLines={1} style={{ fontSize: 13, fontWeight: 'bold' }}>{props.hubName}</Text>
        <Text color={muted} maxLines={3} style={{ fontSize: 12 }}>{props.message}</Text>
      </Column>
    );
  }
  return (
    <Column modifiers={[fillMaxSize(), background(surface), paddingAll(12)]}>
      <Text color={ink} maxLines={1} style={{ fontSize: 13, fontWeight: 'bold' }}>{props.hubName}</Text>
      <Row>
        <Column modifiers={[width(56)]}>
          <Text color={green} style={{ fontSize: 24, fontWeight: 'bold' }}>{String(props.online)}</Text>
          <Text color={muted} style={{ fontSize: 11 }}>{props.onlineLabel}</Text>
        </Column>
        <Column modifiers={[width(56)]}>
          <Text color={props.offline > 0 ? red : muted} style={{ fontSize: 24, fontWeight: 'bold' }}>{String(props.offline)}</Text>
          <Text color={muted} style={{ fontSize: 11 }}>{props.offlineLabel}</Text>
        </Column>
        <Column modifiers={[width(56)]}>
          <Text color={props.firing > 0 ? orange : muted} style={{ fontSize: 24, fontWeight: 'bold' }}>{String(props.firing)}</Text>
          <Text color={muted} style={{ fontSize: 11 }}>{props.firingLabel}</Text>
        </Column>
      </Row>
      <Text color={muted} style={{ fontSize: 10 }}>{props.updated}</Text>
    </Column>
  );
};

export default createWidget('OvpStatus', StatusWidget, {
  state: 'noHub',
  message: 'Open the app to add a server',
  hubName: 'OmniViewPlus',
  online: 0,
  offline: 0,
  firing: 0,
  onlineLabel: '',
  offlineLabel: '',
  firingLabel: '',
  updated: '',
});
```

创建 `mobile/src/widgets/android/DevicesWidget.tsx`：

```tsx
import { Column, Row, Text } from '@expo/ui/jetpack-compose';
import { background, fillMaxSize, fillMaxWidth, paddingAll, width } from '@expo/ui/jetpack-compose/modifiers';
import { createWidget, type WidgetEnvironment } from 'expo-widgets';

import type { DevicesWidgetProps } from '../types';

const DevicesWidget = (props: DevicesWidgetProps, environment: WidgetEnvironment) => {
  'widget';
  const dark = environment.colorScheme === 'dark';
  const surface = dark ? '#1C1C1E' : '#FFFFFF';
  const ink = dark ? '#FFFFFF' : '#1C1C1E';
  const muted = '#8E8E93';
  const red = '#FF3B30';
  const green = '#34C759';
  if (props.state !== 'ok') {
    return (
      <Column modifiers={[fillMaxSize(), background(surface), paddingAll(12)]}>
        <Text color={ink} maxLines={1} style={{ fontSize: 13, fontWeight: 'bold' }}>{props.hubName}</Text>
        <Text color={muted} maxLines={3} style={{ fontSize: 12 }}>{props.message}</Text>
      </Column>
    );
  }
  return (
    <Column modifiers={[fillMaxSize(), background(surface), paddingAll(12)]}>
      {props.devices.map((d) => (
        <Row key={d.name} modifiers={[fillMaxWidth()]}>
          <Column modifiers={[width(96)]}>
            <Text color={d.online ? green : red} maxLines={1} style={{ fontSize: 13, fontWeight: 'bold' }}>{d.name}</Text>
          </Column>
          <Text color={ink} maxLines={1} style={{ fontSize: 12 }}>
            {d.online ? `${props.cpuLabel} ${d.cpu}  ${props.memLabel} ${d.mem}  ${props.diskLabel} ${d.disk}` : props.offlineLabel}
          </Text>
        </Row>
      ))}
      <Text color={muted} style={{ fontSize: 10 }}>{props.updated}</Text>
    </Column>
  );
};

export default createWidget('OvpDevices', DevicesWidget, {
  state: 'noHub',
  message: 'Open the app to add a server',
  hubName: 'OmniViewPlus',
  devices: [],
  cpuLabel: 'CPU',
  memLabel: 'Mem',
  diskLabel: 'Disk',
  offlineLabel: '',
  updated: '',
});
```

创建 `mobile/src/widgets/android/AlertWidget.tsx`：

```tsx
import { Column, Text } from '@expo/ui/jetpack-compose';
import { background, fillMaxSize, paddingAll } from '@expo/ui/jetpack-compose/modifiers';
import { createWidget, type WidgetEnvironment } from 'expo-widgets';

import type { AlertWidgetProps } from '../types';

const AlertWidget = (props: AlertWidgetProps, environment: WidgetEnvironment) => {
  'widget';
  const dark = environment.colorScheme === 'dark';
  const surface = dark ? '#1C1C1E' : '#FFFFFF';
  const ink = dark ? '#FFFFFF' : '#1C1C1E';
  const muted = '#8E8E93';
  const colors: Record<string, string> = { critical: '#FF3B30', warning: '#FF9500', info: '#007AFF', none: '#34C759' };
  if (props.state !== 'ok') {
    return (
      <Column modifiers={[fillMaxSize(), background(surface), paddingAll(12)]}>
        <Text color={ink} maxLines={1} style={{ fontSize: 13, fontWeight: 'bold' }}>{props.hubName}</Text>
        <Text color={muted} maxLines={3} style={{ fontSize: 12 }}>{props.message}</Text>
      </Column>
    );
  }
  return (
    <Column modifiers={[fillMaxSize(), background(surface), paddingAll(12)]}>
      <Text color={colors[props.severity]} maxLines={1} style={{ fontSize: 12, fontWeight: 'bold' }}>
        {props.severity === 'none' ? props.hubName : `${props.severityLabel} · ${props.firingLabel}`}
      </Text>
      <Text color={ink} maxLines={3} style={{ fontSize: 15, fontWeight: 'bold' }}>{props.title}</Text>
      <Text color={muted} style={{ fontSize: 10 }}>{props.updated}</Text>
    </Column>
  );
};

export default createWidget('OvpAlert', AlertWidget, {
  state: 'noHub',
  message: 'Open the app to add a server',
  hubName: 'OmniViewPlus',
  firing: 0,
  title: '',
  severity: 'none',
  severityLabel: '',
  firingLabel: '',
  updated: '',
});
```

（`createWidget` 第三个参数是 App 第一次打开前的占位 props，系统小组件库里只能显示英文占位文字；打开 App 后第一次刷新即替换为当前语言。）

- [ ] **Step 5: 写平台注册表**

创建 `mobile/src/widgets/registry.ios.ts`：

```ts
import { AppState } from 'react-native';

import AlertActivity from './ios/AlertActivity';
import AlertWidget from './ios/AlertWidget';
import DevicesWidget from './ios/DevicesWidget';
import StatusWidget from './ios/StatusWidget';
import type { AlertActivityProps, OngoingAlert, WidgetSet } from './types';

export const widgetSet: WidgetSet | null = { status: StatusWidget, devices: DevicesWidget, alert: AlertWidget };

/** The part of expo-widgets' LiveActivityFactory and LiveActivity this module uses. */
export interface ActivityInstance<P> {
  update(props: P): Promise<void> | void;
  end(policy: 'default' | 'immediate'): Promise<void> | void;
}

export interface ActivityFactory<P> {
  start(props: P, url?: string): ActivityInstance<P>;
  getInstances(): ActivityInstance<P>[];
}

export function createIosOngoing(
  factory: ActivityFactory<AlertActivityProps>,
  isForeground: () => boolean,
): OngoingAlert {
  return {
    async show(info) {
      const running = factory.getInstances();
      if (running.length > 0) {
        // Reuse the activity (it may have been started before a relaunch).
        await running[0].update(info.props);
        for (const extra of running.slice(1)) await extra.end('immediate');
        return;
      }
      // ActivityKit only lets an app start an activity while it is in the foreground.
      if (!isForeground()) return;
      factory.start(info.props, info.url);
    },
    async endAll() {
      for (const activity of factory.getInstances()) await activity.end('immediate');
    },
  };
}

export const ongoingAlert: OngoingAlert | null = createIosOngoing(
  // expo-widgets' factory has a wider API; this module only needs the subset above.
  AlertActivity as unknown as ActivityFactory<AlertActivityProps>,
  () => AppState.currentState === 'active',
);
```

创建 `mobile/src/widgets/registry.android.ts`：

```ts
import * as Notifications from 'expo-notifications';

import { CHANNEL_ONGOING } from '@/push/constants';

import AlertWidget from './android/AlertWidget';
import DevicesWidget from './android/DevicesWidget';
import StatusWidget from './android/StatusWidget';
import type { OngoingAlert, WidgetSet } from './types';

export const widgetSet: WidgetSet | null = { status: StatusWidget, devices: DevicesWidget, alert: AlertWidget };

export const ONGOING_NOTIFICATION_ID = 'ovp-ongoing-alert';

/** Android stand-in for a Live Activity: one sticky local notification, replaced in place. */
export const ongoingAlert: OngoingAlert | null = {
  async show(info) {
    await Notifications.scheduleNotificationAsync({
      identifier: ONGOING_NOTIFICATION_ID,
      content: {
        title: info.title,
        body: info.body,
        sticky: true,
        autoDismiss: false,
        // Same keys as a relayed push, so a tap opens the alert (src/push/response.ts).
        data: { hub: info.hubInstanceId, alert_id: String(info.alertId), event: 'ongoing' },
      },
      trigger: { channelId: CHANNEL_ONGOING },
    });
  },
  async endAll() {
    await Notifications.dismissNotificationAsync(ONGOING_NOTIFICATION_ID);
  },
};
```

- [ ] **Step 6: 运行测试，确认通过**

Run: `pnpm exec jest src/widgets && pnpm typecheck && pnpm lint`

Expected：`src/widgets` 下全部 PASS；类型检查无错误（若 `createWidget` 的返回类型不被 `WidgetHandle` 接受，说明 `updateSnapshot` 的签名变了：以 `node_modules/expo-widgets/build/*.d.ts` 为准调整 `WidgetHandle`，不要加 `any`）；Lint 无错误。

- [ ] **Step 7: 在安卓模拟器上实测小组件与常驻通知**

在 `mobile/` 下（开发服务端按计划 2 任务 0 Step 6 运行在 4399 端口）：

```bash
npx expo prebuild --platform android --clean
npx expo run:android
```

App 里添加 `http://10.0.2.2:4399` 的服务端后：

1. 长按模拟器桌面 → 小组件 → 找到 OmniViewPlus 的三个小组件，各添加一个。Expected：几秒内显示服务端名称与数字；「设备」小组件显示「请在 App 中选择设备」（英文环境为 `Choose devices in the app`）。
2. 在网页面板把开发服务端吊销这台手机，再把 App 切到后台再切回前台。Expected：三个小组件都显示「请打开 App 重新登录」（验收 4 的小组件部分）。
3. 常驻通知要求推送已注册且服务端有 `app` 渠道；没有 Firebase 时跳过本条，在任务 16 的实机验收里做。

有 Mac 时（**需要 Mac**，iOS 模拟器，不需要开发者账号）：`npx expo run:ios`，在模拟器主屏幕长按 → 编辑 → 添加小组件，重复第 1、2 条。实时活动需要 APNs 推送注册，模拟器上 `aps-environment` 为空，所以该功能不出现（符合规格 9「条件不具备时该功能不出现」）。

- [ ] **Step 8: Commit**

```bash
git add mobile/src/widgets
git commit -m "feat(mobile): add the iOS and Android widget layouts and the critical alert activity"
```

---

### Task 10: 应用服务装配

把前面的模块接进 App 的生命周期：模块级注册通知处理器与后台任务（无界面的后台启动也会执行）；运行期由一个不渲染内容的 `AppServices` 组件负责：存储读完后刷新推送注册、注册后台任务、刷新小组件、自动检查更新；回到前台刷新小组件；推送令牌变化时重新注册；前台收到推送时让该服务端的查询失效并刷新小组件；处理通知点击（含冷启动，去重）；新增服务端时注册推送，移除服务端时忘掉它的注册结果与小组件设备；语言变化或「能否确认」变化（任一已登录服务端的角色 `canAck`）时更新通知分类与安卓渠道。前台刷新另订阅 `AppState`，不碰计划 3 接好的 TanStack `focusManager`。

**Files:**
- Create: `mobile/src/services/register.ts`、`mobile/src/services/AppServices.tsx`
- Modify: `mobile/app/_layout.tsx`（加两行导入与一个元素）
- Test: `mobile/src/services/__tests__/AppServices.test.tsx`

**Interfaces:**
- Consumes: 任务 6 的 `refreshPushRegistration`、`usePushStatus`（`forgetHub`）、`setupNotificationChannels`；任务 5 的 `usePrefs.forgetWidgetHub`；计划 3 的 `hubForInstance`（`@/navigation/links`）与 `canAck`（`@/data/alertsModel`）；任务 7 的 `installNotificationHandler`、`setupNotificationCategories(t, withAck)`、`extractPushData`、`handleNotificationResponse`；任务 8 的 `refreshWidgets`、`defineWidgetRefreshTask`、`registerWidgetRefreshTask`；任务 5 的 `autoCheckForUpdate`；`@/api/query`（`queryClient`）；`@/stores/hubs`（`useHubs`）；`@/stores/hydration`（`useStoresHydrated`）；`expo-router`（`useRootNavigationState`）；`expo-notifications` 的监听器 API；`react-native` 的 `AppState`、`Platform`。
- Produces: `import '@/services/register'`（副作用模块）；`AppServices(): null`（挂在根布局里）。

- [ ] **Step 1: 写失败的测试**

创建 `mobile/src/services/__tests__/AppServices.test.tsx`：

```tsx
import { act } from '@testing-library/react-native';
import * as Notifications from 'expo-notifications';
import { AppState, type AppStateStatus } from 'react-native';

import { queryClient } from '@/api/query';
import { refreshPushRegistration } from '@/push/register';
import { handleNotificationResponse } from '@/push/response';
import { setupNotificationCategories } from '@/push/setup';
import { usePushStatus } from '@/push/store';
import { __resetHubsForTests, useHubs, type HubRecord } from '@/stores/hubs';
import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';
import { renderWithProviders } from '@/test/render';
import { autoCheckForUpdate } from '@/update/check';
import { registerWidgetRefreshTask } from '@/widgets/backgroundTask';
import { refreshWidgets } from '@/widgets/refresh';

import { AppServices } from '../AppServices';

jest.mock('expo-router', () => ({ useRootNavigationState: () => ({ key: 'root' }), router: { push: jest.fn() } }));
jest.mock('@/stores/hydration', () => ({ useStoresHydrated: () => true }));
jest.mock('@/push/register', () => ({ refreshPushRegistration: jest.fn(async () => undefined) }));
jest.mock('@/push/setup', () => ({ setupNotificationCategories: jest.fn(async () => undefined) }));
jest.mock('@/push/channels', () => ({ setupNotificationChannels: jest.fn(async () => undefined) }));
jest.mock('@/push/response', () => ({ handleNotificationResponse: jest.fn(async () => undefined) }));
jest.mock('@/widgets/refresh', () => ({ refreshWidgets: jest.fn(async () => 'ok') }));
jest.mock('@/widgets/backgroundTask', () => ({ registerWidgetRefreshTask: jest.fn(async () => undefined) }));
jest.mock('@/update/check', () => ({ autoCheckForUpdate: jest.fn(async () => null) }));

const INSTANCE = 'a'.repeat(32);

function hub(id: string): HubRecord {
  return {
    id,
    baseUrl: `https://${id}.example.com`,
    name: id,
    instanceId: id === 'h1' ? INSTANCE : 'b'.repeat(32),
    version: null,
    user: { id: 1, username: 'u', role: 'viewer' },
    addedAt: 0,
    signedOut: false,
  };
}

function response(id: string) {
  return {
    actionIdentifier: 'expo.modules.notifications.actions.DEFAULT',
    notification: {
      date: 0,
      request: { identifier: id, content: { data: {} }, trigger: { type: 'push', payload: { hub: INSTANCE, alert_id: '9' } } },
    },
  };
}

const flush = () => new Promise((resolve) => setTimeout(resolve, 0));

beforeEach(() => {
  __resetHubsForTests();
  __resetPrefsForTests();
  usePushStatus.setState({ hubs: {} });
  useHubs.setState({ hubs: [hub('h1')], activeHubId: 'h1' });
});

describe('AppServices', () => {
  it('starts push, widgets and the update check once the stores are loaded', async () => {
    await renderWithProviders(<AppServices />);
    await flush();
    expect(refreshPushRegistration).toHaveBeenCalledTimes(1);
    expect(registerWidgetRefreshTask).toHaveBeenCalledTimes(1);
    expect(refreshWidgets).toHaveBeenCalledTimes(1);
    expect(autoCheckForUpdate).toHaveBeenCalledTimes(1);
    // The only hub's user is a viewer: the category gets no acknowledge button.
    expect(setupNotificationCategories).toHaveBeenLastCalledWith(expect.any(Function), false);
  });

  it('offers the acknowledge button once a hub lets the user acknowledge', async () => {
    await renderWithProviders(<AppServices />);
    await flush();
    await act(async () => {
      useHubs.setState({ hubs: [{ ...hub('h1'), user: { id: 1, username: 'u', role: 'operator' } }] });
    });
    expect(setupNotificationCategories).toHaveBeenLastCalledWith(expect.any(Function), true);
  });

  it('forgets the push status and widget devices of a removed hub', async () => {
    usePushStatus.getState().setHubState('h1', { registered: true, pushAvailable: true, error: null, at: 1 });
    usePrefs.getState().toggleWidgetDevice('h1', 3);
    await renderWithProviders(<AppServices />);
    await flush();
    await act(async () => {
      useHubs.setState({ hubs: [], activeHubId: null });
    });
    expect(usePushStatus.getState().hubs.h1).toBeUndefined();
    expect(usePrefs.getState().widgetDevices.h1).toBeUndefined();
  });

  it('handles the notification that launched the app exactly once', async () => {
    const cold = response('n1');
    jest.mocked(Notifications.getLastNotificationResponseAsync).mockResolvedValueOnce(cold as never);
    await renderWithProviders(<AppServices />);
    await flush();
    const listener = jest.mocked(Notifications.addNotificationResponseReceivedListener).mock.calls.at(-1)![0];
    listener(cold as never);
    expect(handleNotificationResponse).toHaveBeenCalledTimes(1);
    expect(Notifications.clearLastNotificationResponseAsync).toHaveBeenCalled();
    listener(response('n2') as never);
    expect(handleNotificationResponse).toHaveBeenCalledTimes(2);
  });

  it('refreshes the widgets when the app returns to the foreground', async () => {
    const spy = jest.spyOn(AppState, 'addEventListener');
    await renderWithProviders(<AppServices />);
    await flush();
    const onChange = spy.mock.calls.find((c) => c[0] === 'change')![1] as (s: AppStateStatus) => void;
    jest.mocked(refreshWidgets).mockClear();
    onChange('active');
    expect(refreshWidgets).toHaveBeenCalledTimes(1);
    spy.mockRestore();
  });

  it('invalidates the hub cache when a push arrives in the foreground', async () => {
    const invalidate = jest.spyOn(queryClient, 'invalidateQueries');
    await renderWithProviders(<AppServices />);
    await flush();
    const onReceived = jest.mocked(Notifications.addNotificationReceivedListener).mock.calls.at(-1)![0];
    onReceived(response('n3').notification as never);
    expect(invalidate).toHaveBeenCalledWith({ queryKey: ['hub', 'h1'] });
    invalidate.mockRestore();
  });

  it('registers push with a newly added hub', async () => {
    await renderWithProviders(<AppServices />);
    await flush();
    jest.mocked(refreshPushRegistration).mockClear();
    useHubs.setState({ hubs: [hub('h1'), hub('h2')] });
    expect(refreshPushRegistration).toHaveBeenCalledTimes(1);
  });
});
```

Run: `pnpm exec jest src/services`

Expected：FAIL，`Cannot find module '../AppServices'`。

- [ ] **Step 2: 写 `register.ts` 与 `AppServices.tsx`**

创建 `mobile/src/services/register.ts`：

```ts
// Registrations that must exist before any notification or background task is
// delivered, including headless starts. Imported first by app/_layout.tsx.
import { installNotificationHandler } from '@/push/setup';
import { defineWidgetRefreshTask } from '@/widgets/backgroundTask';

installNotificationHandler();
defineWidgetRefreshTask();
```

创建 `mobile/src/services/AppServices.tsx`：

```tsx
import * as Notifications from 'expo-notifications';
import { useRootNavigationState } from 'expo-router';
import { useCallback, useEffect, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { AppState } from 'react-native';

import { queryClient } from '@/api/query';
import { canAck } from '@/data/alertsModel';
import { hubForInstance } from '@/navigation/links';
import { setupNotificationChannels } from '@/push/channels';
import { extractPushData } from '@/push/payload';
import { refreshPushRegistration } from '@/push/register';
import { handleNotificationResponse, type ResponseLike } from '@/push/response';
import { setupNotificationCategories } from '@/push/setup';
import { usePushStatus } from '@/push/store';
import { useHubs } from '@/stores/hubs';
import { useStoresHydrated } from '@/stores/hydration';
import { usePrefs } from '@/stores/prefs';
import { autoCheckForUpdate } from '@/update/check';
import { registerWidgetRefreshTask } from '@/widgets/backgroundTask';
import { refreshWidgets } from '@/widgets/refresh';

type ResponseWithId = ResponseLike & { notification: { request: { identifier: string } } };

/** Wires push, widgets and the update check into the app's lifecycle. Renders nothing. */
export function AppServices(): null {
  const hydrated = useStoresHydrated();
  const navigationReady = Boolean(useRootNavigationState()?.key);
  const { t, i18n } = useTranslation();
  // Roles are kept in sync by plan 3 (syncHubUser); the button follows them.
  const withAck = useHubs((s) => s.hubs.some((h) => !h.signedOut && canAck(h.user.role)));

  // Category button titles and Android channel names follow the language.
  useEffect(() => {
    const translate = (key: string, options?: Record<string, unknown>) => String(t(key, options));
    void setupNotificationCategories(translate, withAck);
    void setupNotificationChannels(translate);
  }, [t, i18n.language, withAck]);

  useEffect(() => {
    if (!hydrated) return;
    void refreshPushRegistration();
    void registerWidgetRefreshTask();
    void refreshWidgets();
    void autoCheckForUpdate();
  }, [hydrated]);

  useEffect(() => {
    if (!hydrated) return;
    const sub = AppState.addEventListener('change', (state) => {
      if (state === 'active') void refreshWidgets();
    });
    return () => sub.remove();
  }, [hydrated]);

  useEffect(() => {
    const sub = Notifications.addPushTokenListener(() => {
      void refreshPushRegistration();
    });
    return () => sub.remove();
  }, []);

  useEffect(() => {
    const sub = Notifications.addNotificationReceivedListener((notification) => {
      const instanceId = extractPushData(notification).hub;
      const hub = instanceId ? hubForInstance(useHubs.getState(), instanceId) : null;
      if (hub) void queryClient.invalidateQueries({ queryKey: ['hub', hub.id] });
      void refreshWidgets();
    });
    return () => sub.remove();
  }, []);

  // A tap can arrive through the listener and as the "last response" on a
  // cold start; handle each (notification, action) pair once.
  const handled = useRef(new Set<string>());
  const handle = useCallback((response: ResponseWithId) => {
    const key = `${response.notification.request.identifier}|${response.actionIdentifier}`;
    if (handled.current.has(key)) return;
    handled.current.add(key);
    void handleNotificationResponse(response);
  }, []);

  useEffect(() => {
    if (!hydrated || !navigationReady) return;
    const sub = Notifications.addNotificationResponseReceivedListener((r) => handle(r));
    void (async () => {
      const last = await Notifications.getLastNotificationResponseAsync();
      if (last) {
        handle(last);
        await Notifications.clearLastNotificationResponseAsync();
      }
    })();
    return () => sub.remove();
  }, [hydrated, navigationReady, handle]);

  useEffect(
    () =>
      useHubs.subscribe((state, previous) => {
        const before = new Set(previous.hubs.filter((h) => !h.signedOut).map((h) => h.id));
        for (const old of previous.hubs) {
          if (!state.hubs.some((h) => h.id === old.id)) {
            usePushStatus.getState().forgetHub(old.id);
            usePrefs.getState().forgetWidgetHub(old.id);
          }
        }
        if (state.hubs.some((h) => !h.signedOut && !before.has(h.id))) void refreshPushRegistration();
      }),
    [],
  );

  return null;
}
```

- [ ] **Step 3: 运行测试，确认通过**

Run: `pnpm exec jest src/services && pnpm typecheck`

Expected：7 个用例 PASS；类型检查无错误（`Notifications.NotificationResponse` 可以赋给 `ResponseWithId`；若不行，说明 `request.trigger` 类型更窄，改 `PushLike.request.trigger` 为 `unknown` 已覆盖，应能通过）。

- [ ] **Step 4: 接进根布局**

按接缝 S5 记录的当前 `mobile/app/_layout.tsx` 修改三处，其余内容保持原样：

1. 文件**第一行**加副作用导入（必须先于其他导入，保证通知处理器和后台任务在任何渲染之前注册）：

```tsx
import '@/services/register';
```

2. 与其他 `@/…` 导入放在一起：

```tsx
import { AppServices } from '@/services/AppServices';
```

3. 把整个 `RootLayout` 函数替换为下面的版本（与计划 3 任务 14 的版本相比只在 `PersistQueryClientProvider` 的第一个子元素位置加了 `<AppServices />`；若 S5 显示还有别的计划改过它，以 S5 为底做同样的插入）：

```tsx
export default function RootLayout() {
  const language = usePrefs((state) => state.language);

  useEffect(() => {
    void applyLanguage(language);
  }, [language]);

  return (
    <GestureHandlerRootView style={{ flex: 1 }}>
      <PersistQueryClientProvider client={queryClient} persistOptions={persistOptions}>
        <AppServices />
        <ThemeProvider>
          <RootStack />
          <LockGate />
        </ThemeProvider>
      </PersistQueryClientProvider>
    </GestureHandlerRootView>
  );
}
```

（`AppServices` 不渲染任何东西，放在 `LockGate` 之外也不会绕过锁屏；通知点击的跳转在锁屏下发生，用户解锁后看到的就是目标页面（计划 3 的约定）。`useRootNavigationState()` 在 `RootStack` 之外调用是合法的：Expo Router 的根 Provider 包在 `_layout` 外面。）

- [ ] **Step 5: 全量检查并在模拟器上确认启动无误**

Run:

```bash
pnpm typecheck && pnpm lint && pnpm test
npx expo run:android
```

Expected：全部测试通过；App 正常启动进入总览，Metro 日志里没有红屏、没有 `Task 'ovp-widget-refresh' is not defined` 之类的错误。

- [ ] **Step 6: Commit**

```bash
git add mobile/src/services mobile/app/_layout.tsx
git commit -m "feat(mobile): wire push, widgets and update checks into the app lifecycle"
```

---

### Task 11: 通知入口、通知设置页与小组件设置页

整文件替换计划 3 的两个扩展点：设置页里的 `NotificationsRow`（显示开关状态、最低级别、隐私模式的摘要）与 `/settings/notifications` 的 `NotificationsScreen`（推送开关 → 请求权限 → 取原生令牌 → 每个服务端 `PUT /api/v1/mobile/push`；最低级别；隐私模式；每个服务端的注册状态，含「该服务端未配置推送中继」；严重告警常驻开关）。构建不支持原生推送时（安卓无 Firebase、iOS 侧载）明确提示并引导使用 ntfy/Bark；始终给出「不用中继也可以用 ntfy、Bark」的说明与文档链接。新增「小组件」页：为当前服务端选择「设备」小组件的设备（最多 4 台，列表来自计划 3 的 `useOverview()`）、立即刷新、添加方法说明。计划 3 的占位文案 `settings.notificationsSoon*` 随占位页一起删除。

**Files:**
- Modify: `mobile/src/screens/settings/NotificationsRow.tsx`、`mobile/src/screens/settings/NotificationsScreen.tsx`（整文件替换计划 3 的占位）
- Create: `mobile/src/screens/settings/WidgetSettingsScreen.tsx`、`mobile/app/(tabs)/settings/widgets.tsx`
- Modify: `mobile/app/(tabs)/settings/_layout.tsx`（整文件替换）
- Modify: `mobile/src/i18n/en.json`、`mobile/src/i18n/zh-CN.json`（追加顶层对象 `notifications`、`widgets`；从 `settings` 删除三个占位键）
- Test: `mobile/src/screens/settings/__tests__/NotificationsRow.test.tsx`、`mobile/src/screens/settings/__tests__/NotificationsScreen.test.tsx`、`mobile/src/screens/settings/__tests__/WidgetSettingsScreen.test.tsx`

**Interfaces:**
- Consumes: 任务 6 的 `detectPushEnvironment`、`PushEnvironment`、`enablePush`、`disablePush`、`changePushPreferences`、`EnableOutcome`、`usePushStatus`、`HubPushState`；任务 5 的 `usePrefs`（`pushEnabled`、`pushMinSeverity`、`pushPrivacy`、`pushOngoing`、`setPushOngoing`、`language`、`widgetDevices`、`toggleWidgetDevice`）与 `PushPrivacy`；任务 8 的 `widgetHub`、`refreshWidgets`、`formatClock`；任务 2 的 `sitePage`、`SITE_PAGES`；计划 3 的 `screenRoutes.notifications`（`@/navigation/links`）、`useOverview()`（`@/data/overview`）、设置栈的四个 `Stack.Screen`、键 `settings.notifications`；`@/config/features`；`@/i18n`（`resolveLanguage`）；`@/stores/hubs`；`@/api/types`（`Severity`）；`@/ui`（`Screen`、`ListRow`、`Banner`、`SegmentedControl`、`AppText`、`Button`、`Card`）；`expo-notifications`（`getPermissionsAsync`）。
- Produces: `NotificationsRow()`（具名，签名与计划 3 相同）、`NotificationsScreen`（默认导出）、`hubPushStatus(hub: HubRecord, state: HubPushState | undefined): { key: string; reason?: string }`；页面 `/settings/widgets`（`WidgetSettingsScreen`）；设置栈新增 `widgets`。

- [ ] **Step 1: 改语言包**

在 `mobile/src/i18n/en.json` 的 `settings` 对象里删除这三行（计划 3 的占位文案）：

```json
    "notificationsSoon": "Coming in a later update",
    "notificationsSoonTitle": "Push notifications are not available yet",
    "notificationsSoonMessage": "Until then, the server can notify this phone through ntfy, Bark or Telegram channels set up in the web panel.",
```

在 `mobile/src/i18n/zh-CN.json` 的 `settings` 对象里删除对应的三行：

```json
    "notificationsSoon": "将在后续更新中提供",
    "notificationsSoonTitle": "推送通知尚未开放",
    "notificationsSoonMessage": "在此之前，可以在网页面板配置 ntfy、Bark 或 Telegram 渠道，把告警发到这台手机。",
```

然后确认没有别的代码还在用它们：

```bash
grep -rn "notificationsSoon" src app
```

Expected：无输出（占位页在本任务 Step 4 被整文件替换后才成立；先做 Step 4 再回来跑也可以）。

在 `mobile/src/i18n/en.json` 顶层末尾追加：

```json
  "notifications": {
    "title": "Notifications",
    "summaryOn": "On · {{severity}} and above · {{privacy}}",
    "summaryOff": "Off",
    "enable": "Push notifications",
    "enableHint": "Alerts from every added server are pushed to this phone through the OmniViewPlus push relay.",
    "permissionDenied": "Notifications for OmniViewPlus are turned off in the system settings.",
    "openSettings": "Open system settings",
    "enableFailed": "Could not get a push token from the system. Try again later.",
    "noFcmTitle": "Push is not available in this build",
    "noFcm": "This Android build was made without Firebase, so it cannot receive push notifications. Add an ntfy or Bark channel in the web panel instead.",
    "noApnsTitle": "Push is not available in this iPhone build",
    "noApns": "Apps you sign yourself without a paid Apple developer account cannot receive push notifications. Use Bark or ntfy: add such a channel in the web panel.",
    "minSeverity": "Minimum severity",
    "privacy": "Notification content",
    "privacyFull": "Full",
    "privacyGeneric": "Generic",
    "privacyFullHint": "Pushes show the alert title and a short summary. They pass through the push relay, which forwards them without storing them.",
    "privacyGenericHint": "Pushes only say \"You have a new alert\". Open the app for details; the relay never sees alert content.",
    "hubsHeader": "Servers",
    "hubRegistered": "Registered",
    "hubNoRelay": "Registered, but this server has no push channel yet. An administrator can add an \"app\" channel in the web panel, or you can use ntfy or Bark.",
    "hubFailed": "Registration failed: {{reason}}",
    "hubSignedOut": "Signed out",
    "hubPending": "Not registered",
    "ongoingIos": "Live Activity for critical alerts",
    "ongoingAndroid": "Ongoing notification for critical alerts",
    "ongoingHint": "Shown while a critical alert is firing on the selected server, if push works for that server.",
    "alternatives": "You can also do without the push relay: ntfy and Bark channels in the web panel deliver alerts through their own apps.",
    "learnMore": "How push works",
    "widgets": "Home screen widgets"
  },
  "widgets": {
    "title": "Widgets",
    "hubNote": "Widgets show the server selected in the app: {{name}}.",
    "noHub": "Add a server first.",
    "devicesHeader": "Devices widget",
    "devicesHint": "Choose up to 4 devices. The small widget shows the first one.",
    "limit": "You can choose up to 4 devices.",
    "loadFailed": "Could not load the device list.",
    "selected": "Selected",
    "refresh": "Refresh widgets now",
    "refreshed": "Widgets updated at {{time}}.",
    "refreshFailed": "Could not reach the server; the widgets keep their last data.",
    "howTo": "To add a widget, touch and hold the home screen, open the widget list and pick OmniViewPlus."
  }
```

在 `mobile/src/i18n/zh-CN.json` 顶层末尾追加：

```json
  "notifications": {
    "title": "通知",
    "summaryOn": "已开启 · {{severity}}及以上 · {{privacy}}",
    "summaryOff": "已关闭",
    "enable": "推送通知",
    "enableHint": "所有已添加服务端的告警经 OmniViewPlus 推送中继推送到这台手机。",
    "permissionDenied": "系统设置中已关闭 OmniViewPlus 的通知。",
    "openSettings": "打开系统设置",
    "enableFailed": "无法从系统取得推送令牌，请稍后再试。",
    "noFcmTitle": "此版本不支持推送",
    "noFcm": "这个安卓包构建时没有 Firebase 配置，收不到推送通知。请在网页面板添加 ntfy 或 Bark 渠道。",
    "noApnsTitle": "此 iPhone 版本不支持推送",
    "noApns": "没有付费 Apple 开发者账号、自行签名安装的 App 收不到推送通知。请使用 Bark 或 ntfy：在网页面板添加对应渠道。",
    "minSeverity": "最低级别",
    "privacy": "通知内容",
    "privacyFull": "完整",
    "privacyGeneric": "通用",
    "privacyFullHint": "推送显示告警标题与简短摘要，经推送中继转发，中继不保存。",
    "privacyGenericHint": "推送只显示「有新的告警」，打开 App 查看详情；中继看不到任何告警内容。",
    "hubsHeader": "服务端",
    "hubRegistered": "已注册",
    "hubNoRelay": "已注册，但该服务端还没有推送渠道。管理员可在网页面板添加「app」渠道，也可以改用 ntfy 或 Bark。",
    "hubFailed": "注册失败：{{reason}}",
    "hubSignedOut": "已退出登录",
    "hubPending": "未注册",
    "ongoingIos": "严重告警显示实时活动",
    "ongoingAndroid": "严重告警显示常驻通知",
    "ongoingHint": "当前服务端有严重告警且该服务端推送可用时显示。",
    "alternatives": "也可以完全不用推送中继：在网页面板配置 ntfy、Bark 渠道，由它们自己的 App 接收告警。",
    "learnMore": "推送的工作方式",
    "widgets": "桌面小组件"
  },
  "widgets": {
    "title": "小组件",
    "hubNote": "小组件显示 App 中当前选中的服务端：{{name}}。",
    "noHub": "请先添加服务端。",
    "devicesHeader": "设备小组件",
    "devicesHint": "最多选择 4 台设备，小尺寸显示第一台。",
    "limit": "最多只能选择 4 台设备。",
    "loadFailed": "无法加载设备列表。",
    "selected": "已选择",
    "refresh": "立即刷新小组件",
    "refreshed": "小组件已于 {{time}} 更新。",
    "refreshFailed": "无法连接服务端，小组件保留上次的数据。",
    "howTo": "添加小组件：长按桌面，打开小组件列表，选择 OmniViewPlus。"
  }
```

- [ ] **Step 2: 写失败的测试**

创建 `mobile/src/screens/settings/__tests__/NotificationsRow.test.tsx`：

```tsx
import { fireEvent, screen } from '@testing-library/react-native';
import { router } from 'expo-router';

import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';
import { renderWithProviders } from '@/test/render';

import { NotificationsRow } from '../NotificationsRow';

jest.mock('expo-router', () => ({ router: { push: jest.fn() } }));

beforeEach(() => __resetPrefsForTests());

describe('NotificationsRow', () => {
  it('says push is off by default and opens the notification settings', async () => {
    await renderWithProviders(<NotificationsRow />, { language: 'en' });
    expect(screen.getByText('Push notifications')).toBeOnTheScreen();
    expect(screen.getByText('Off')).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('Push notifications'));
    expect(router.push).toHaveBeenCalledWith('/settings/notifications');
  });

  it('summarises the preferences when push is on', async () => {
    usePrefs.setState({ pushEnabled: true, pushMinSeverity: 'critical', pushPrivacy: 'generic' });
    await renderWithProviders(<NotificationsRow />, { language: 'en' });
    expect(screen.getByText('On · Critical and above · Generic')).toBeOnTheScreen();
  });
});
```

创建 `mobile/src/screens/settings/__tests__/NotificationsScreen.test.tsx`：

```tsx
import { fireEvent, screen } from '@testing-library/react-native';

import { detectPushEnvironment } from '@/push/capability';
import { changePushPreferences, enablePush } from '@/push/register';
import { usePushStatus } from '@/push/store';
import { __resetHubsForTests, useHubs, type HubRecord } from '@/stores/hubs';
import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';
import { renderWithProviders } from '@/test/render';

import NotificationsScreen, { hubPushStatus } from '../NotificationsScreen';

jest.mock('expo-router', () => ({ router: { push: jest.fn() } }));
jest.mock('@/push/capability', () => ({ detectPushEnvironment: jest.fn() }));
jest.mock('@/push/register', () => ({
  enablePush: jest.fn(async () => 'enabled'),
  disablePush: jest.fn(async () => undefined),
  changePushPreferences: jest.fn(async () => undefined),
}));
jest.mock('@/widgets/refresh', () => ({ refreshWidgets: jest.fn(async () => 'ok') }));

function hub(id: string, signedOut = false): HubRecord {
  return {
    id,
    baseUrl: `https://${id}.example.com`,
    name: `Hub ${id}`,
    instanceId: 'a'.repeat(32),
    version: null,
    user: { id: 1, username: 'u', role: 'viewer' },
    addedAt: 0,
    signedOut,
  };
}

beforeEach(() => {
  __resetHubsForTests();
  __resetPrefsForTests();
  usePushStatus.setState({ hubs: {} });
  useHubs.setState({ hubs: [hub('h1')], activeHubId: 'h1' });
  jest.mocked(detectPushEnvironment).mockResolvedValue({ capability: 'ok', apnsEnv: 'production' });
});

describe('hubPushStatus', () => {
  it('explains every state', () => {
    const at = 1;
    expect(hubPushStatus(hub('x', true), undefined).key).toBe('notifications.hubSignedOut');
    expect(hubPushStatus(hub('x'), undefined).key).toBe('notifications.hubPending');
    expect(hubPushStatus(hub('x'), { registered: false, pushAvailable: false, error: 'errors.network', at })).toEqual({
      key: 'notifications.hubFailed',
      reason: 'errors.network',
    });
    expect(hubPushStatus(hub('x'), { registered: true, pushAvailable: false, error: null, at }).key).toBe('notifications.hubNoRelay');
    expect(hubPushStatus(hub('x'), { registered: true, pushAvailable: true, error: null, at }).key).toBe('notifications.hubRegistered');
  });
});

describe('NotificationsScreen', () => {
  it('points Android builds without Firebase to ntfy and Bark', async () => {
    jest.mocked(detectPushEnvironment).mockResolvedValue({ capability: 'noFcm', apnsEnv: '' });
    await renderWithProviders(<NotificationsScreen />, { language: 'en' });
    expect(await screen.findByText('Push is not available in this build')).toBeOnTheScreen();
    expect(screen.queryByTestId('push-enable')).toBeNull();
    expect(screen.getByText(/ntfy and Bark channels/)).toBeOnTheScreen();
  });

  it('points sideloaded iPhone builds to Bark and ntfy', async () => {
    jest.mocked(detectPushEnvironment).mockResolvedValue({ capability: 'noApns', apnsEnv: '' });
    await renderWithProviders(<NotificationsScreen />, { language: 'en' });
    expect(await screen.findByText('Push is not available in this iPhone build')).toBeOnTheScreen();
  });

  it('enables push from the switch', async () => {
    await renderWithProviders(<NotificationsScreen />, { language: 'en' });
    const toggle = await screen.findByTestId('push-enable');
    await fireEvent(toggle, 'valueChange', true);
    expect(enablePush).toHaveBeenCalled();
  });

  it('shows the denied banner when permission is refused', async () => {
    jest.mocked(enablePush).mockResolvedValueOnce('denied');
    await renderWithProviders(<NotificationsScreen />, { language: 'en' });
    await fireEvent(await screen.findByTestId('push-enable'), 'valueChange', true);
    expect(await screen.findByText('Notifications for OmniViewPlus are turned off in the system settings.')).toBeOnTheScreen();
  });

  it('shows preferences and per-hub status once enabled', async () => {
    usePrefs.setState({ pushEnabled: true });
    usePushStatus.setState({ hubs: { h1: { registered: true, pushAvailable: false, error: null, at: 1 } } });
    await renderWithProviders(<NotificationsScreen />, { language: 'en' });
    expect(await screen.findByText(/this server has no push channel yet/)).toBeOnTheScreen();
    await fireEvent.press(screen.getByText('Critical'));
    expect(changePushPreferences).toHaveBeenCalledWith({ minSeverity: 'critical' });
    await fireEvent.press(screen.getByText('Generic'));
    expect(changePushPreferences).toHaveBeenCalledWith({ privacy: 'generic' });
  });

  it('switches the critical-alert activity off', async () => {
    usePrefs.setState({ pushEnabled: true });
    await renderWithProviders(<NotificationsScreen />, { language: 'en' });
    await fireEvent(await screen.findByTestId('push-ongoing'), 'valueChange', false);
    expect(usePrefs.getState().pushOngoing).toBe(false);
  });
});
```

创建 `mobile/src/screens/settings/__tests__/WidgetSettingsScreen.test.tsx`：

```tsx
import { fireEvent, screen } from '@testing-library/react-native';

import { __resetHubsForTests, useHubs } from '@/stores/hubs';
import { __resetPrefsForTests, usePrefs } from '@/stores/prefs';
import { renderWithProviders } from '@/test/render';
import { refreshWidgets } from '@/widgets/refresh';

import WidgetSettingsScreen from '../WidgetSettingsScreen';

jest.mock('@/widgets/refresh', () => ({
  ...jest.requireActual('@/widgets/refresh'),
  refreshWidgets: jest.fn(async () => 'ok'),
}));
jest.mock('@/data/overview', () => ({
  useOverview: () => ({
    data: { summary: {}, groups: [], devices: [1, 2, 3, 4, 5].map((id) => ({ id, name: `dev${id}` })) },
    isError: false,
  }),
}));

beforeEach(() => {
  __resetHubsForTests();
  __resetPrefsForTests();
  useHubs.setState({
    hubs: [
      { id: 'h1', baseUrl: 'https://one.example.com', name: 'One', instanceId: null, version: null, user: { id: 1, username: 'u', role: 'viewer' }, addedAt: 0, signedOut: false },
    ],
    activeHubId: 'h1',
  });
});

describe('WidgetSettingsScreen', () => {
  it('names the server the widgets follow', async () => {
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    expect(screen.getByText('Widgets show the server selected in the app: One.')).toBeOnTheScreen();
  });

  it('lets the user pick up to four devices of that server', async () => {
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    for (const n of [1, 2, 3, 4]) await fireEvent.press(screen.getByText(`dev${n}`));
    expect(usePrefs.getState().widgetDevices).toEqual({ h1: [1, 2, 3, 4] });
    expect(refreshWidgets).toHaveBeenCalled();
    await fireEvent.press(screen.getByText('dev5'));
    expect(usePrefs.getState().widgetDevices).toEqual({ h1: [1, 2, 3, 4] });
    expect(screen.getByText('You can choose up to 4 devices.')).toBeOnTheScreen();
  });

  it('refreshes on request', async () => {
    await renderWithProviders(<WidgetSettingsScreen />, { language: 'en' });
    await fireEvent.press(screen.getByText('Refresh widgets now'));
    expect(await screen.findByText(/^Widgets updated at \d\d:\d\d\.$/)).toBeOnTheScreen();
  });
});
```

Run: `pnpm exec jest src/screens/settings`

Expected：`NotificationsRow.test.tsx`、`NotificationsScreen.test.tsx` FAIL（占位组件没有这些文案与开关）；`WidgetSettingsScreen.test.tsx` FAIL（模块不存在）；计划 3 的设置页测试仍 PASS。

- [ ] **Step 3: 替换 `NotificationsRow.tsx`**

把 `mobile/src/screens/settings/NotificationsRow.tsx` 整个替换为：

```tsx
import { router, type Href } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { features } from '@/config/features';
import { screenRoutes } from '@/navigation/links';
import { usePrefs } from '@/stores/prefs';
import { ListRow } from '@/ui';

/** Settings entry (plan 3 extension point): push state, minimum severity and content at a glance. */
export function NotificationsRow() {
  const { t } = useTranslation();
  const enabled = usePrefs((s) => s.pushEnabled);
  const minSeverity = usePrefs((s) => s.pushMinSeverity);
  const privacy = usePrefs((s) => s.pushPrivacy);
  const subtitle =
    features.push && enabled
      ? t('notifications.summaryOn', {
          severity: t(`severity.${minSeverity}`),
          privacy: privacy === 'full' ? t('notifications.privacyFull') : t('notifications.privacyGeneric'),
        })
      : t('notifications.summaryOff');
  return (
    <ListRow
      title={t('settings.notifications')}
      subtitle={subtitle}
      chevron
      onPress={() => router.push(screenRoutes.notifications as Href)}
    />
  );
}
```

- [ ] **Step 4: 替换 `NotificationsScreen.tsx`**

把 `mobile/src/screens/settings/NotificationsScreen.tsx` 整个替换为：

```tsx
import * as Notifications from 'expo-notifications';
import { router, type Href } from 'expo-router';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Linking, Platform, Switch } from 'react-native';

import type { Severity } from '@/api/types';
import { features } from '@/config/features';
import { SITE_PAGES, sitePage } from '@/config/links';
import { resolveLanguage } from '@/i18n';
import { detectPushEnvironment, type PushEnvironment } from '@/push/capability';
import { changePushPreferences, disablePush, enablePush, type EnableOutcome } from '@/push/register';
import { usePushStatus, type HubPushState } from '@/push/store';
import { useHubs, type HubRecord } from '@/stores/hubs';
import { usePrefs, type PushPrivacy } from '@/stores/prefs';
import { AppText, Banner, Button, Card, ListRow, Screen, SegmentedControl } from '@/ui';
import { refreshWidgets } from '@/widgets/refresh';

export function hubPushStatus(hub: HubRecord, state: HubPushState | undefined): { key: string; reason?: string } {
  if (hub.signedOut) return { key: 'notifications.hubSignedOut' };
  if (!state) return { key: 'notifications.hubPending' };
  if (state.error) return { key: 'notifications.hubFailed', reason: state.error };
  if (state.registered && !state.pushAvailable) return { key: 'notifications.hubNoRelay' };
  if (state.registered) return { key: 'notifications.hubRegistered' };
  return { key: 'notifications.hubPending' };
}

export default function NotificationsScreen() {
  const { t } = useTranslation();
  const language = resolveLanguage(usePrefs((s) => s.language));
  const enabled = usePrefs((s) => s.pushEnabled);
  const minSeverity = usePrefs((s) => s.pushMinSeverity);
  const privacy = usePrefs((s) => s.pushPrivacy);
  const ongoing = usePrefs((s) => s.pushOngoing);
  const statuses = usePushStatus((s) => s.hubs);
  const hubs = useHubs((s) => s.hubs);
  const [env, setEnv] = useState<PushEnvironment | null>(null);
  const [permissionDenied, setPermissionDenied] = useState(false);
  const [outcome, setOutcome] = useState<EnableOutcome | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let alive = true;
    void detectPushEnvironment().then((e) => {
      if (alive) setEnv(e);
    });
    void Notifications.getPermissionsAsync().then((p) => {
      if (alive) setPermissionDenied(!p.granted && !p.canAskAgain);
    });
    return () => {
      alive = false;
    };
  }, []);

  const learnMore = () => void Linking.openURL(sitePage(SITE_PAGES.mobileApp, language));

  const toggle = async (value: boolean) => {
    setBusy(true);
    try {
      if (value) {
        const result = await enablePush();
        setOutcome(result);
        if (result === 'denied') setPermissionDenied(true);
      } else {
        await disablePush();
        setOutcome(null);
      }
    } finally {
      setBusy(false);
    }
  };

  const severities: { value: Severity; label: string }[] = [
    { value: 'info', label: t('severity.info') },
    { value: 'warning', label: t('severity.warning') },
    { value: 'critical', label: t('severity.critical') },
  ];
  const privacies: { value: PushPrivacy; label: string }[] = [
    { value: 'full', label: t('notifications.privacyFull') },
    { value: 'generic', label: t('notifications.privacyGeneric') },
  ];
  const ongoingLabel = Platform.OS === 'ios' ? t('notifications.ongoingIos') : t('notifications.ongoingAndroid');

  return (
    <Screen scroll>
      {env?.capability === 'noFcm' ? (
        <Banner
          tone="warning"
          title={t('notifications.noFcmTitle')}
          message={t('notifications.noFcm')}
          actionLabel={t('notifications.learnMore')}
          onAction={learnMore}
        />
      ) : null}
      {env?.capability === 'noApns' ? (
        <Banner
          tone="warning"
          title={t('notifications.noApnsTitle')}
          message={t('notifications.noApns')}
          actionLabel={t('notifications.learnMore')}
          onAction={learnMore}
        />
      ) : null}

      {env?.capability === 'ok' ? (
        <>
          <Card>
            <ListRow
              title={t('notifications.enable')}
              subtitle={t('notifications.enableHint')}
              trailing={
                <Switch
                  testID="push-enable"
                  accessibilityLabel={t('notifications.enable')}
                  value={enabled}
                  disabled={busy}
                  onValueChange={(value) => void toggle(value)}
                />
              }
            />
          </Card>
          {permissionDenied ? (
            <Banner
              tone="danger"
              title={t('notifications.permissionDenied')}
              actionLabel={t('notifications.openSettings')}
              onAction={() => void Linking.openSettings()}
            />
          ) : null}
          {outcome === 'failed' ? <Banner tone="danger" title={t('notifications.enableFailed')} /> : null}

          {enabled ? (
            <>
              <AppText variant="footnote" tone="secondary">
                {t('notifications.minSeverity')}
              </AppText>
              <SegmentedControl
                options={severities}
                value={minSeverity}
                onChange={(value) => void changePushPreferences({ minSeverity: value })}
                accessibilityLabel={t('notifications.minSeverity')}
              />
              <AppText variant="footnote" tone="secondary">
                {t('notifications.privacy')}
              </AppText>
              <SegmentedControl
                options={privacies}
                value={privacy}
                onChange={(value) => void changePushPreferences({ privacy: value })}
                accessibilityLabel={t('notifications.privacy')}
              />
              <AppText variant="footnote" tone="secondary">
                {privacy === 'full' ? t('notifications.privacyFullHint') : t('notifications.privacyGenericHint')}
              </AppText>

              <AppText variant="headline" accessibilityRole="header">
                {t('notifications.hubsHeader')}
              </AppText>
              <Card>
                {hubs.map((hub) => {
                  const status = hubPushStatus(hub, statuses[hub.id]);
                  return (
                    <ListRow
                      key={hub.id}
                      title={hub.name}
                      subtitle={status.reason ? t(status.key, { reason: t(status.reason) }) : t(status.key)}
                    />
                  );
                })}
              </Card>

              <Card>
                <ListRow
                  title={ongoingLabel}
                  subtitle={t('notifications.ongoingHint')}
                  trailing={
                    <Switch
                      testID="push-ongoing"
                      accessibilityLabel={ongoingLabel}
                      value={ongoing}
                      onValueChange={(value) => {
                        usePrefs.getState().setPushOngoing(value);
                        void refreshWidgets();
                      }}
                    />
                  }
                />
              </Card>
            </>
          ) : null}
        </>
      ) : null}

      <AppText variant="footnote" tone="secondary">
        {t('notifications.alternatives')}
      </AppText>
      <Button variant="plain" label={t('notifications.learnMore')} onPress={learnMore} />

      {features.widgets ? (
        <Card>
          <ListRow title={t('notifications.widgets')} chevron onPress={() => router.push('/settings/widgets' as Href)} />
        </Card>
      ) : null}
    </Screen>
  );
}
```

（计划 3 的 `app/(tabs)/settings/notifications.tsx` 已经转出 `@/screens/settings/NotificationsScreen`，不用改。）

- [ ] **Step 5: 写 `WidgetSettingsScreen.tsx` 与路由**

创建 `mobile/src/screens/settings/WidgetSettingsScreen.tsx`：

```tsx
import { useState } from 'react';
import { useTranslation } from 'react-i18next';

import { useOverview } from '@/data/overview';
import { useHubs } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { AppText, Banner, Button, Card, ListRow, Screen } from '@/ui';
import { formatClock } from '@/widgets/labels';
import { refreshWidgets, widgetHub } from '@/widgets/refresh';

const CHECK = '\u2713';
const NO_DEVICES: readonly number[] = [];

/** Widgets follow the selected hub; this page picks the devices of the devices widget. */
export default function WidgetSettingsScreen() {
  const { t } = useTranslation();
  const hubs = useHubs((s) => s.hubs);
  const activeHubId = useHubs((s) => s.activeHubId);
  const hub = widgetHub({ hubs, activeHubId });
  const chosen = usePrefs((s) => (hub ? (s.widgetDevices[hub.id] ?? NO_DEVICES) : NO_DEVICES));
  const overview = useOverview();
  const [limitHit, setLimitHit] = useState(false);
  const [note, setNote] = useState<string | null>(null);

  const refresh = async () => {
    const outcome = await refreshWidgets();
    if (outcome === 'ok') setNote(t('widgets.refreshed', { time: formatClock(Date.now()) }));
    else if (outcome === 'error') setNote(t('widgets.refreshFailed'));
    else setNote(null);
  };

  return (
    <Screen scroll>
      <AppText variant="body" tone="secondary">
        {hub ? t('widgets.hubNote', { name: hub.name }) : t('widgets.noHub')}
      </AppText>

      {hub ? (
        <>
          <AppText variant="headline" accessibilityRole="header">
            {t('widgets.devicesHeader')}
          </AppText>
          <AppText variant="footnote" tone="secondary">
            {t('widgets.devicesHint')}
          </AppText>
          {limitHit ? <Banner tone="warning" title={t('widgets.limit')} /> : null}
          {overview.isError ? <Banner tone="danger" title={t('widgets.loadFailed')} /> : null}
          <Card>
            {(overview.data?.devices ?? []).map((d) => {
              const selected = chosen.includes(d.id);
              return (
                <ListRow
                  key={d.id}
                  title={d.name}
                  subtitle={selected ? t('widgets.selected') : undefined}
                  value={selected ? CHECK : undefined}
                  onPress={() => {
                    const ok = usePrefs.getState().toggleWidgetDevice(hub.id, d.id);
                    setLimitHit(!ok);
                    if (ok) void refreshWidgets();
                  }}
                />
              );
            })}
          </Card>
        </>
      ) : null}

      <Button label={t('widgets.refresh')} onPress={() => void refresh()} />
      {note ? (
        <AppText variant="footnote" tone="secondary">
          {note}
        </AppText>
      ) : null}
      <AppText variant="footnote" tone="secondary">
        {t('widgets.howTo')}
      </AppText>
    </Screen>
  );
}
```

创建 `mobile/app/(tabs)/settings/widgets.tsx`：

```tsx
export { default } from '@/screens/settings/WidgetSettingsScreen';
```

把 `mobile/app/(tabs)/settings/_layout.tsx` 整个替换为（计划 3 的四个 `Stack.Screen` 原样保留，加 `widgets`；若接缝 S2 记录还有别的 `Stack.Screen`，一并保留）：

```tsx
import { Stack } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { useStackScreenOptions } from '@/navigation/stackColors';

export default function SettingsLayout() {
  const { t } = useTranslation();
  const screenOptions = useStackScreenOptions();
  return (
    <Stack screenOptions={screenOptions}>
      <Stack.Screen name="index" options={{ title: t('tabs.settings'), headerLargeTitleEnabled: true }} />
      <Stack.Screen name="hubs" options={{ title: t('hubs.title') }} />
      <Stack.Screen name="notifications" options={{ title: t('settings.notifications') }} />
      <Stack.Screen name="status-pages" options={{ title: t('statusPages.title') }} />
      <Stack.Screen name="widgets" options={{ title: t('widgets.title') }} />
    </Stack>
  );
}
```

- [ ] **Step 6: 运行测试，确认通过**

Run:

```bash
grep -rn "notificationsSoon" src app
pnpm exec jest src/screens/settings src/i18n && pnpm typecheck && pnpm lint
```

Expected：`grep` 无输出；全部 PASS（含计划 3 的 `SettingsScreen` 测试与语言包一致性测试）；无错误。

- [ ] **Step 7: Commit**

```bash
git add mobile/src/screens/settings mobile/app/\(tabs\)/settings mobile/src/i18n/en.json mobile/src/i18n/zh-CN.json
git commit -m "feat(mobile): replace the notification placeholders and add widget settings"
```

---

### Task 12: 关于页与联系作者

「关于」页：App 版本与渠道、当前服务端版本、（`features.inAppUpdate` 时）最新版本、检查更新、下载并安装或打开发布页、自动检查开关、下载镜像；（无 `inAppUpdate` 且商店链接非空时）「前往商店」；（`features.contactAuthor` 时）联系作者；GitHub 仓库、问题反馈、官网、开源许可、隐私政策；（`features.donateLinks` 且有链接时）赞助链接。页面拆成接收 `features` 的 `AboutView` 与读取真实模块的默认导出，测试对两种渠道各渲染一次，证明验收 6 的界面部分。按计划 3 的扩展点：页面放在 `src/screens/about/AboutScreen.tsx`，路由 `app/(tabs)/settings/about.tsx` 只转出它；整文件替换 `AboutRow.tsx`（渲染「关于」分区，一行，点进 `screenRoutes.about`）；整文件替换设置栈加上 `about`。

**Files:**
- Create: `mobile/src/about/contact.ts`、`mobile/src/about/links.ts`、`mobile/src/screens/about/AboutScreen.tsx`、`mobile/app/(tabs)/settings/about.tsx`
- Modify: `mobile/src/screens/settings/AboutRow.tsx`、`mobile/app/(tabs)/settings/_layout.tsx`（都整文件替换）
- Modify: `mobile/src/i18n/en.json`、`mobile/src/i18n/zh-CN.json`（追加顶层对象 `update`、`about`）
- Test: `mobile/src/about/__tests__/contact.test.ts`、`mobile/src/screens/about/__tests__/AboutScreen.test.tsx`、`mobile/src/screens/settings/__tests__/AboutRow.test.tsx`

**Interfaces:**
- Consumes: `@/config/features`（`Features`、`Channel`、`features`、`channel`、`featuresFor`）；`@/config/meta`；`@/config/links`（`STORE_URLS`、`DONATE_LINKS`、`DonateLink`、`sitePage`、`SITE_PAGES`、`LICENSE_URL`、`SiteLanguage`）；任务 5 的 `useUpdater`、`Updater`、`UpdaterState`、`CheckFailure`、`currentAppVersion`、`useUpdateStatus`（`latestVersion`）、`isValidMirror`，以及 `usePrefs` 的 `updateAutoCheck`、`updateMirror`、`setUpdateAutoCheck`、`setUpdateMirror`；计划 3 的 `screenRoutes.about`（`@/navigation/links`）、`Section`（`@/components/Section`）、设置栈的四个 `Stack.Screen`；任务 11 加的 `widgets` 栈项；`@/stores/hubs`（`useActiveHub`）；`@/stores/prefs`（`usePrefs`）；`@/i18n`（`resolveLanguage`）；`@/ui`（`Screen`、`Card`、`ListRow`、`Button`、`Banner`、`TextField`、`AppText`）；`expo-device`（`modelName`）；`expo-clipboard`（`setStringAsync`）；`react-native` 的 `Linking`、`Alert`、`Platform`、`Switch`、`View`。
- Produces:
  - `@/about/contact`：`MAIL_SUBJECT = '[OmniViewPlus App] '`；`interface ContactInfo { appVersion; channel; os; osVersion; model }`；`contactInfo(): ContactInfo`；`buildContactMail(info): { to: string; subject: string; body: string; url: string }`；`interface ContactDeps { openUrl; copy; notify }`；`contactAuthor(t, info?, deps?): Promise<'mail' | 'copied'>`。
  - `@/about/links`：`openExternal(url: string): void`。
  - `@/screens/about/AboutScreen`：`AboutView(props: AboutViewProps)`、默认导出 `AboutScreen`；`testID`：`about-update`、`about-check-update`、`about-install`、`about-open-release`、`about-store`、`about-contact`、`about-donate`。
  - `AboutRow()`（具名，签名与计划 3 相同）：`Section` 标题与行文案都是 `about.title`（英文 `About`，任务 13 的 Maestro 用它），`testID="about-row"`。

- [ ] **Step 1: 加语言包区域 `update` 与 `about`**

在 `mobile/src/i18n/en.json` 顶层末尾追加：

```json
  "update": {
    "header": "Updates",
    "latest": "Latest version",
    "unknown": "Not checked yet",
    "check": "Check for updates",
    "checking": "Checking…",
    "upToDate": "You have the latest version.",
    "available": "Version {{version}} is available.",
    "install": "Download and install",
    "downloading": "Downloading…",
    "verifying": "Verifying…",
    "installing": "Opening the installer…",
    "openRelease": "Open the release page",
    "failedNetwork": "Could not reach GitHub. Check the connection or set a download mirror.",
    "failedBadResponse": "GitHub sent an unexpected answer. Try again later.",
    "failedNoKey": "This build has no release key, so updates cannot be verified. Download from the release page instead.",
    "failedSignature": "The release files failed the signature check. Nothing was downloaded.",
    "failedNotListed": "The release does not list the Android package in its signed checksums.",
    "failedDownload": "The download failed. Check the connection or the mirror.",
    "failedChecksum": "The downloaded file does not match the signed checksum and was deleted.",
    "failedInstaller": "Could not open the system installer.",
    "autoCheck": "Check once a day when the app starts",
    "mirror": "Download mirror",
    "mirrorHint": "Optional prefix for downloads, same as OVP_GITHUB_MIRROR on the server. The version check itself always asks api.github.com.",
    "mirrorInvalid": "Enter an http or https address, or leave this empty.",
    "goToStore": "Open in the app store"
  },
  "about": {
    "title": "About",
    "version": "App version",
    "channel": "Build channel",
    "channelDirect": "Direct download",
    "channelStore": "App store",
    "hubVersion": "Server version",
    "noHub": "No server",
    "contact": "Contact the author",
    "contactHint": "Opens your mail app with the app version and system filled in. No server address or token is included.",
    "copied": "No mail app was found. The address {{email}} was copied.",
    "repo": "Source code on GitHub",
    "issues": "Report a problem",
    "site": "Website",
    "license": "License",
    "privacy": "Privacy policy",
    "donate": "Support the project"
  }
```

在 `mobile/src/i18n/zh-CN.json` 顶层末尾追加：

```json
  "update": {
    "header": "更新",
    "latest": "最新版本",
    "unknown": "尚未检查",
    "check": "检查更新",
    "checking": "正在检查…",
    "upToDate": "已是最新版本。",
    "available": "有新版本 {{version}}。",
    "install": "下载并安装",
    "downloading": "正在下载…",
    "verifying": "正在校验…",
    "installing": "正在打开安装器…",
    "openRelease": "打开发布页",
    "failedNetwork": "无法连接 GitHub。请检查网络，或设置下载镜像。",
    "failedBadResponse": "GitHub 返回了意外的内容，请稍后再试。",
    "failedNoKey": "此版本没有内置发布公钥，无法校验更新。请到发布页下载。",
    "failedSignature": "发布文件未通过签名校验，没有下载任何文件。",
    "failedNotListed": "该版本的签名校验和清单中没有安卓安装包。",
    "failedDownload": "下载失败。请检查网络或镜像地址。",
    "failedChecksum": "下载的文件与签名校验和不一致，已删除。",
    "failedInstaller": "无法打开系统安装器。",
    "autoCheck": "启动时每天自动检查一次",
    "mirror": "下载镜像",
    "mirrorHint": "可选的下载地址前缀，与服务端的 OVP_GITHUB_MIRROR 含义相同。版本检查本身始终访问 api.github.com。",
    "mirrorInvalid": "请输入 http 或 https 地址，或留空。",
    "goToStore": "前往商店"
  },
  "about": {
    "title": "关于",
    "version": "App 版本",
    "channel": "构建渠道",
    "channelDirect": "直接下载",
    "channelStore": "应用商店",
    "hubVersion": "服务端版本",
    "noHub": "无服务端",
    "contact": "联系作者",
    "contactHint": "打开邮件 App 并预填 App 版本与系统信息，不包含服务端地址或令牌。",
    "copied": "没有找到邮件 App，已复制邮箱地址 {{email}}。",
    "repo": "GitHub 源代码",
    "issues": "问题反馈",
    "site": "官网",
    "license": "开源许可",
    "privacy": "隐私政策",
    "donate": "赞助项目"
  }
```

- [ ] **Step 2: 写失败的测试（联系作者，验收 7）**

创建 `mobile/src/about/__tests__/contact.test.ts`：

```ts
import { __resetHubsForTests, useHubs } from '@/stores/hubs';

import { buildContactMail, contactAuthor, contactInfo, MAIL_SUBJECT, type ContactDeps } from '../contact';

const INFO = { appVersion: '1.2.3', channel: 'direct' as const, os: 'Android', osVersion: 'API 35', model: 'Pixel 9' };

describe('contact the author', () => {
  it('writes to the project address with a fixed subject', () => {
    const mail = buildContactMail(INFO);
    expect(mail.to).toBe('tsix2019@gmail.com');
    expect(mail.subject).toBe('[OmniViewPlus App] ');
    expect(MAIL_SUBJECT).toBe('[OmniViewPlus App] ');
    expect(mail.body).toContain('App: 1.2.3 (direct)');
    expect(mail.body).toContain('System: Android API 35');
    expect(mail.body).toContain('Device: Pixel 9');
    expect(mail.url).toBe(
      `mailto:tsix2019@gmail.com?subject=${encodeURIComponent('[OmniViewPlus App] ')}&body=${encodeURIComponent(mail.body)}`,
    );
  });

  it('never includes a server address or a token (acceptance 7)', async () => {
    __resetHubsForTests();
    await useHubs.getState().addHub({
      baseUrl: 'https://mon.example.com',
      name: 'home',
      instanceId: 'a'.repeat(32),
      version: '1.0.0',
      user: { id: 1, username: 'admin', role: 'admin' },
      tokens: { token: `ovp_mob_${'x'.repeat(43)}`, widgetToken: `ovp_wgt_${'y'.repeat(43)}` },
    });
    const mail = buildContactMail(contactInfo());
    for (const text of [mail.body, mail.url]) {
      expect(text).not.toContain('mon.example.com');
      expect(text).not.toContain('ovp_mob_');
      expect(text).not.toContain('ovp_wgt_');
      expect(text).not.toContain('admin');
    }
  });

  it('copies the address when no mail app can open the link', async () => {
    const deps: ContactDeps = {
      openUrl: jest.fn(async () => {
        throw new Error('no handler');
      }),
      copy: jest.fn(async () => undefined),
      notify: jest.fn(),
    };
    await expect(contactAuthor((key, o) => `${key}${JSON.stringify(o)}`, INFO, deps)).resolves.toBe('copied');
    expect(deps.copy).toHaveBeenCalledWith('tsix2019@gmail.com');
    expect(deps.notify).toHaveBeenCalledWith('about.copied{"email":"tsix2019@gmail.com"}');
  });

  it('opens the mail app when it can', async () => {
    const deps: ContactDeps = { openUrl: jest.fn(async () => undefined), copy: jest.fn(), notify: jest.fn() };
    await expect(contactAuthor((key) => key, INFO, deps)).resolves.toBe('mail');
    expect(deps.copy).not.toHaveBeenCalled();
  });
});
```

- [ ] **Step 3: 写失败的测试（两种渠道的关于页，验收 6）**

创建 `mobile/src/screens/about/__tests__/AboutScreen.test.tsx`：

```tsx
import { fireEvent, screen } from '@testing-library/react-native';

import { featuresFor } from '@/config/features';
import { renderWithProviders } from '@/test/render';
import type { ApkOffer } from '@/update/check';
import type { Updater, UpdaterState } from '@/update/useUpdater';

import { AboutView, type AboutViewProps } from '../AboutScreen';

const OFFER: ApkOffer = {
  kind: 'apk',
  version: '1.3.0',
  pageUrl: 'https://github.com/tsix2019/omniviewplus/releases/tag/v1.3.0',
  notes: '',
  apkName: 'OmniViewPlus_1.3.0_android.apk',
  apkUrl: 'https://github.com/dl/app.apk',
  sha256: 'a'.repeat(64),
};

function updater(state: UpdaterState = { phase: 'idle' }): Updater {
  return { state, check: jest.fn(async () => undefined), install: jest.fn(async () => undefined) };
}

function props(over: Partial<AboutViewProps> = {}): AboutViewProps {
  return {
    features: featuresFor('direct'),
    channel: 'direct',
    appVersion: '1.2.3',
    hubVersion: '1.2.0',
    storeUrl: '',
    donateLinks: [{ label: 'GitHub Sponsors', url: 'https://github.com/sponsors/example' }],
    language: 'en',
    updater: updater(),
    updatePrefs: { autoCheck: true, mirror: '', latestVersion: null, setAutoCheck: jest.fn(), setMirror: jest.fn() },
    onContact: jest.fn(),
    openUrl: jest.fn(),
    ...over,
  };
}

describe('AboutView in the direct channel', () => {
  it('has the update check, contact and donation links', async () => {
    await renderWithProviders(<AboutView {...props()} />, { language: 'en' });
    expect(screen.getByText('1.2.3')).toBeOnTheScreen();
    expect(screen.getByText('Direct download')).toBeOnTheScreen();
    expect(screen.getByTestId('about-update')).toBeOnTheScreen();
    expect(screen.getByTestId('about-check-update')).toBeOnTheScreen();
    expect(screen.getByTestId('about-donate')).toBeOnTheScreen();
    expect(screen.getByTestId('about-contact')).toBeOnTheScreen();
    expect(screen.queryByTestId('about-store')).toBeNull();
  });

  it('offers a verified APK and installs it on request', async () => {
    const u = updater({ phase: 'result', result: { status: 'available', offer: OFFER } });
    await renderWithProviders(<AboutView {...props({ updater: u })} />, { language: 'en' });
    expect(screen.getByText('Version 1.3.0 is available.')).toBeOnTheScreen();
    await fireEvent.press(screen.getByTestId('about-install'));
    expect(u.install).toHaveBeenCalledWith(OFFER);
  });

  it('explains a failed verification', async () => {
    const u = updater({ phase: 'result', result: { status: 'error', reason: 'bad_signature' } });
    await renderWithProviders(<AboutView {...props({ updater: u })} />, { language: 'en' });
    expect(screen.getByText('The release files failed the signature check. Nothing was downloaded.')).toBeOnTheScreen();
    expect(screen.queryByTestId('about-install')).toBeNull();
  });

  it('contacts the author', async () => {
    const p = props();
    await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    await fireEvent.press(screen.getByText('Contact the author'));
    expect(p.onContact).toHaveBeenCalled();
  });
});

describe('AboutView in the store channel (acceptance 6)', () => {
  const store = { features: featuresFor('store'), channel: 'store' as const };

  it('has no update entry and no donation links', async () => {
    await renderWithProviders(<AboutView {...props(store)} />, { language: 'en' });
    expect(screen.getByText('App store')).toBeOnTheScreen();
    expect(screen.queryByTestId('about-update')).toBeNull();
    expect(screen.queryByTestId('about-check-update')).toBeNull();
    expect(screen.queryByText('Check for updates')).toBeNull();
    expect(screen.queryByTestId('about-donate')).toBeNull();
    expect(screen.queryByText('GitHub Sponsors')).toBeNull();
    expect(screen.getByTestId('about-contact')).toBeOnTheScreen();
  });

  it('hides the store button while there is no listing', async () => {
    await renderWithProviders(<AboutView {...props(store)} />, { language: 'en' });
    expect(screen.queryByTestId('about-store')).toBeNull();
  });

  it('shows the store button once a listing exists', async () => {
    const p = props({ ...store, storeUrl: 'https://play.google.com/store/apps/details?id=com.tsix2019.omniviewplus' });
    await renderWithProviders(<AboutView {...p} />, { language: 'en' });
    await fireEvent.press(screen.getByTestId('about-store'));
    expect(p.openUrl).toHaveBeenCalledWith('https://play.google.com/store/apps/details?id=com.tsix2019.omniviewplus');
  });
});
```

创建 `mobile/src/screens/settings/__tests__/AboutRow.test.tsx`：

```tsx
import { fireEvent, screen } from '@testing-library/react-native';
import { router } from 'expo-router';

import { renderWithProviders } from '@/test/render';

import { AboutRow } from '../AboutRow';

jest.mock('expo-router', () => ({ router: { push: jest.fn() } }));

describe('AboutRow', () => {
  it('opens the about page', async () => {
    await renderWithProviders(<AboutRow />, { language: 'en' });
    expect(screen.getByTestId('about-row')).toBeOnTheScreen();
    await fireEvent.press(screen.getAllByText('About').at(-1)!);
    expect(router.push).toHaveBeenCalledWith('/settings/about');
  });
});
```

Run: `pnpm exec jest src/about src/screens/about src/screens/settings/__tests__/AboutRow.test.tsx`

Expected：`contact.test.ts`、`AboutScreen.test.tsx` FAIL（模块不存在）；`AboutRow.test.tsx` FAIL（计划 3 的占位返回 `null`，找不到 `about-row`）。

- [ ] **Step 4: 写 `contact.ts` 与 `links.ts`**

创建 `mobile/src/about/contact.ts`：

```ts
import * as Clipboard from 'expo-clipboard';
import Constants from 'expo-constants';
import * as Device from 'expo-device';
import { Alert, Linking, Platform } from 'react-native';

import { channel, type Channel } from '@/config/features';
import { meta } from '@/config/meta';
import type { Translate } from '@/push/constants';

export const MAIL_SUBJECT = '[OmniViewPlus App] ';

/** Everything the mail may contain. No hub address, token or monitoring data. */
export interface ContactInfo {
  appVersion: string;
  channel: Channel;
  os: string;
  osVersion: string;
  model: string;
}

export function contactInfo(): ContactInfo {
  return {
    appVersion: Constants.expoConfig?.version ?? '0.0.0',
    channel,
    os: Platform.OS === 'ios' ? 'iOS' : 'Android',
    osVersion: Platform.OS === 'android' ? `API ${Platform.Version}` : String(Platform.Version),
    model: Device.modelName ?? 'unknown',
  };
}

export function buildContactMail(info: ContactInfo): { to: string; subject: string; body: string; url: string } {
  const body = [
    '',
    '',
    '---',
    `App: ${info.appVersion} (${info.channel})`,
    `System: ${info.os} ${info.osVersion}`,
    `Device: ${info.model}`,
    '',
  ].join('\n');
  const url = `mailto:${meta.contactEmail}?subject=${encodeURIComponent(MAIL_SUBJECT)}&body=${encodeURIComponent(body)}`;
  return { to: meta.contactEmail, subject: MAIL_SUBJECT, body, url };
}

export interface ContactDeps {
  openUrl(url: string): Promise<void>;
  copy(text: string): Promise<void>;
  notify(message: string): void;
}

export const defaultContactDeps: ContactDeps = {
  openUrl: async (url) => {
    await Linking.openURL(url);
  },
  copy: async (text) => {
    await Clipboard.setStringAsync(text);
  },
  notify: (message) => Alert.alert(meta.name, message),
};

/** Opens the mail app; without one, copies the address and says so. */
export async function contactAuthor(
  t: Translate,
  info: ContactInfo = contactInfo(),
  deps: ContactDeps = defaultContactDeps,
): Promise<'mail' | 'copied'> {
  const mail = buildContactMail(info);
  try {
    await deps.openUrl(mail.url);
    return 'mail';
  } catch {
    await deps.copy(mail.to);
    deps.notify(t('about.copied', { email: mail.to }));
    return 'copied';
  }
}
```

创建 `mobile/src/about/links.ts`：

```ts
import { Linking } from 'react-native';

/** Opens a web page in the system browser; failures are ignored (nothing else to do). */
export function openExternal(url: string): void {
  Linking.openURL(url).catch(() => undefined);
}
```

- [ ] **Step 5: 写 `AboutScreen.tsx`、`AboutRow.tsx`、路由与设置栈**

创建 `mobile/src/screens/about/AboutScreen.tsx`：

```tsx
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Platform, Switch, View } from 'react-native';

import { contactAuthor } from '@/about/contact';
import { openExternal } from '@/about/links';
import { channel as buildChannel, features as buildFeatures, type Channel, type Features } from '@/config/features';
import {
  DONATE_LINKS,
  LICENSE_URL,
  SITE_PAGES,
  sitePage,
  STORE_URLS,
  type DonateLink,
  type SiteLanguage,
} from '@/config/links';
import { meta } from '@/config/meta';
import { resolveLanguage } from '@/i18n';
import { useActiveHub } from '@/stores/hubs';
import { usePrefs } from '@/stores/prefs';
import { AppText, Banner, Button, Card, ListRow, Screen, TextField } from '@/ui';
import { currentAppVersion, type CheckFailure } from '@/update/check';
import type { InstallError } from '@/update/install';
import { isValidMirror, useUpdateStatus } from '@/update/store';
import { useUpdater, type Updater } from '@/update/useUpdater';

const CHECK_FAILURE_KEYS: Record<CheckFailure, string> = {
  network: 'update.failedNetwork',
  bad_response: 'update.failedBadResponse',
  no_key: 'update.failedNoKey',
  bad_signature: 'update.failedSignature',
  not_listed: 'update.failedNotListed',
  checksum: 'update.failedChecksum',
};

const INSTALL_FAILURE_KEYS: Record<InstallError['reason'], string> = {
  download: 'update.failedDownload',
  checksum: 'update.failedChecksum',
  installer: 'update.failedInstaller',
};

const STAGE_KEYS = {
  downloading: 'update.downloading',
  verifying: 'update.verifying',
  installing: 'update.installing',
} as const;

export interface AboutViewProps {
  features: Features;
  /** Shown as text only; behaviour depends on `features`. */
  channel: Channel;
  appVersion: string;
  hubVersion: string | null;
  storeUrl: string;
  donateLinks: readonly DonateLink[];
  language: SiteLanguage;
  updater: Updater;
  updatePrefs: {
    autoCheck: boolean;
    mirror: string;
    latestVersion: string | null;
    setAutoCheck(value: boolean): void;
    setMirror(value: string): void;
  };
  onContact(): void;
  openUrl(url: string): void;
}

function UpdateResult({ updater, openUrl }: Pick<AboutViewProps, 'updater' | 'openUrl'>) {
  const { t } = useTranslation();
  const state = updater.state;
  if (state.phase === 'installing') return <Banner tone="info" title={t(STAGE_KEYS[state.stage])} />;
  if (state.phase === 'installFailed') {
    return (
      <Banner
        tone="danger"
        title={t(INSTALL_FAILURE_KEYS[state.reason])}
        actionLabel={t('update.openRelease')}
        onAction={() => openUrl(state.offer.pageUrl)}
      />
    );
  }
  if (state.phase !== 'result') return null;
  const result = state.result;
  if (result.status === 'latest') return <Banner tone="success" title={t('update.upToDate')} />;
  if (result.status === 'error') return <Banner tone="danger" title={t(CHECK_FAILURE_KEYS[result.reason])} />;
  const offer = result.offer;
  return (
    <>
      <Banner tone="info" title={t('update.available', { version: offer.version })} />
      {offer.kind === 'apk' ? (
        <Button testID="about-install" label={t('update.install')} onPress={() => void updater.install(offer)} />
      ) : null}
      <Button
        testID="about-open-release"
        variant={offer.kind === 'apk' ? 'plain' : 'primary'}
        label={t('update.openRelease')}
        onPress={() => openUrl(offer.pageUrl)}
      />
    </>
  );
}

function UpdateSection({ updater, updatePrefs, openUrl }: Pick<AboutViewProps, 'updater' | 'updatePrefs' | 'openUrl'>) {
  const { t } = useTranslation();
  const [mirror, setMirror] = useState(updatePrefs.mirror);
  const busy = updater.state.phase === 'checking' || updater.state.phase === 'installing';
  return (
    <View testID="about-update" style={{ gap: 12 }}>
      <AppText variant="headline">{t('update.header')}</AppText>
      <Card>
        <ListRow title={t('update.latest')} value={updatePrefs.latestVersion ?? t('update.unknown')} />
        <ListRow
          title={t('update.autoCheck')}
          trailing={
            <Switch
              accessibilityLabel={t('update.autoCheck')}
              value={updatePrefs.autoCheck}
              onValueChange={updatePrefs.setAutoCheck}
            />
          }
        />
      </Card>
      <Button
        testID="about-check-update"
        label={updater.state.phase === 'checking' ? t('update.checking') : t('update.check')}
        loading={updater.state.phase === 'checking'}
        disabled={busy}
        onPress={() => void updater.check()}
      />
      <UpdateResult updater={updater} openUrl={openUrl} />
      <TextField
        label={t('update.mirror')}
        helper={t('update.mirrorHint')}
        error={isValidMirror(mirror) ? undefined : t('update.mirrorInvalid')}
        value={mirror}
        onChangeText={setMirror}
        onEndEditing={() => {
          if (isValidMirror(mirror)) updatePrefs.setMirror(mirror);
        }}
        autoCapitalize="none"
        autoCorrect={false}
        keyboardType="url"
      />
    </View>
  );
}

export function AboutView(props: AboutViewProps) {
  const { t } = useTranslation();
  const { features, openUrl } = props;
  return (
    <Screen scroll>
      <Card>
        <ListRow title={t('about.version')} value={props.appVersion} />
        <ListRow
          title={t('about.channel')}
          value={props.channel === 'direct' ? t('about.channelDirect') : t('about.channelStore')}
        />
        <ListRow title={t('about.hubVersion')} value={props.hubVersion ?? t('about.noHub')} />
      </Card>

      {features.inAppUpdate ? (
        <UpdateSection updater={props.updater} updatePrefs={props.updatePrefs} openUrl={openUrl} />
      ) : props.storeUrl ? (
        <Button testID="about-store" label={t('update.goToStore')} onPress={() => openUrl(props.storeUrl)} />
      ) : null}

      <Card>
        {features.contactAuthor ? (
          <View testID="about-contact">
            <ListRow title={t('about.contact')} subtitle={t('about.contactHint')} chevron onPress={props.onContact} />
          </View>
        ) : null}
        <ListRow title={t('about.repo')} chevron onPress={() => openUrl(meta.repoUrl)} />
        <ListRow title={t('about.issues')} chevron onPress={() => openUrl(meta.issuesUrl)} />
        <ListRow title={t('about.site')} chevron onPress={() => openUrl(sitePage('', props.language))} />
        <ListRow title={t('about.license')} value={meta.license} chevron onPress={() => openUrl(LICENSE_URL)} />
        <ListRow
          title={t('about.privacy')}
          chevron
          onPress={() => openUrl(sitePage(SITE_PAGES.privacy, props.language))}
        />
      </Card>

      {features.donateLinks && props.donateLinks.length > 0 ? (
        <View testID="about-donate" style={{ gap: 8 }}>
          <AppText variant="headline">{t('about.donate')}</AppText>
          <Card>
            {props.donateLinks.map((link) => (
              <ListRow key={link.url} title={link.label} chevron onPress={() => openUrl(link.url)} />
            ))}
          </Card>
        </View>
      ) : null}
    </Screen>
  );
}

export default function AboutScreen() {
  const { t } = useTranslation();
  const updater = useUpdater();
  const autoCheck = usePrefs((s) => s.updateAutoCheck);
  const mirror = usePrefs((s) => s.updateMirror);
  const latestVersion = useUpdateStatus((s) => s.latestVersion);
  const updatePrefs = {
    autoCheck,
    mirror,
    latestVersion,
    setAutoCheck: (value: boolean) => usePrefs.getState().setUpdateAutoCheck(value),
    setMirror: (value: string) => usePrefs.getState().setUpdateMirror(value),
  };
  const hub = useActiveHub();
  const language = resolveLanguage(usePrefs((s) => s.language));
  return (
    <AboutView
      features={buildFeatures}
      channel={buildChannel}
      appVersion={currentAppVersion()}
      hubVersion={hub && !hub.signedOut ? hub.version : null}
      storeUrl={Platform.OS === 'ios' ? STORE_URLS.ios : STORE_URLS.android}
      donateLinks={DONATE_LINKS}
      language={language}
      updater={updater}
      updatePrefs={updatePrefs}
      onContact={() => void contactAuthor((key, options) => String(t(key, options)))}
      openUrl={openExternal}
    />
  );
}
```

创建 `mobile/app/(tabs)/settings/about.tsx`：

```tsx
export { default } from '@/screens/about/AboutScreen';
```

把 `mobile/src/screens/settings/AboutRow.tsx` 整个替换为：

```tsx
import { router, type Href } from 'expo-router';
import type { ReactElement } from 'react';
import { useTranslation } from 'react-i18next';

import { Section } from '@/components/Section';
import { screenRoutes } from '@/navigation/links';
import { Card, ListRow } from '@/ui';

/** Last section of the settings page (plan 3 extension point). */
export function AboutRow(): ReactElement | null {
  const { t } = useTranslation();
  return (
    <Section title={t('about.title')} testID="about-row">
      <Card padded={false}>
        <ListRow title={t('about.title')} chevron onPress={() => router.push(screenRoutes.about as Href)} />
      </Card>
    </Section>
  );
}
```

把 `mobile/app/(tabs)/settings/_layout.tsx` 整个替换为（计划 3 的四项、任务 11 的 `widgets`，再加 `about`）：

```tsx
import { Stack } from 'expo-router';
import { useTranslation } from 'react-i18next';

import { useStackScreenOptions } from '@/navigation/stackColors';

export default function SettingsLayout() {
  const { t } = useTranslation();
  const screenOptions = useStackScreenOptions();
  return (
    <Stack screenOptions={screenOptions}>
      <Stack.Screen name="index" options={{ title: t('tabs.settings'), headerLargeTitleEnabled: true }} />
      <Stack.Screen name="hubs" options={{ title: t('hubs.title') }} />
      <Stack.Screen name="notifications" options={{ title: t('settings.notifications') }} />
      <Stack.Screen name="status-pages" options={{ title: t('statusPages.title') }} />
      <Stack.Screen name="widgets" options={{ title: t('widgets.title') }} />
      <Stack.Screen name="about" options={{ title: t('about.title') }} />
    </Stack>
  );
}
```

- [ ] **Step 6: 运行测试，确认通过**

Run: `pnpm exec jest src/about src/screens src/i18n && pnpm typecheck && pnpm lint && pnpm test`

Expected：全部 PASS；无错误。

- [ ] **Step 7: 在模拟器上确认**

```bash
npx expo run:android
```

设置 → 关于：看到版本 `0.0.0`、渠道「直接下载」、服务端版本、「检查更新」。点「检查更新」：维护者尚未生成发布密钥时显示「此版本没有内置发布公钥…」或（GitHub 还没有任何发布时）「无法连接 GitHub…」，两者都说明请求与错误映射工作正常。点「联系作者」：打开邮件 App，收件人 `tsix2019@gmail.com`，正文只有 App、System、Device 三行。

用 store 渠道再装一次确认入口消失：

```bash
OVP_CHANNEL=store npx expo prebuild --platform android --clean
npx expo run:android
```

Expected：关于页没有「更新」区块与「赞助项目」；然后 `npx expo prebuild --platform android --clean` 恢复默认渠道。

- [ ] **Step 8: Commit**

```bash
git add mobile/src/about mobile/src/screens/about mobile/src/screens/settings/AboutRow.tsx mobile/src/screens/settings/__tests__/AboutRow.test.tsx mobile/app/\(tabs\)/settings mobile/src/i18n/en.json mobile/src/i18n/zh-CN.json
git commit -m "feat(mobile): add the about screen with update checks and contacting the author"
```

---

### Task 13: Maestro 冒烟

规格 13：「Maestro 冒烟（安卓模拟器，CI 中运行）：手动登录 → 总览出现设备 → 打开设备详情 → 打开关于页」。需要一台真的服务端和一台在线设备：脚本在本机构建 `ovp-hub`（`-tags nowebui`）与 `ovp-agent`，创建管理员、建设备、让采集端连上，再在模拟器里跑流程。模拟器通过 `10.0.2.2` 访问宿主机。

**Files:**
- Create: `mobile/maestro/smoke.yaml`、`mobile/scripts/e2e-hub.sh`、`mobile/scripts/e2e-android.sh`

**Interfaces:**
- Consumes: 第 1 期 `ovp-hub serve --data-dir --listen`、`POST /api/v1/setup`、`POST /api/v1/auth/login`（Cookie 会话）、`POST /api/v1/devices`（`{name}` → `{device, token, install}`）、`GET /api/v1/overview`、`ovp-agent run --hub --token --state-dir`；计划 2 的添加服务端页面英文文案（`Enter the address manually`、`Server address`、`I understand, continue without encryption`、`Use a password`、`User name`、`Password`、`Sign in`）与标签 `Settings`；计划 3 的总览设备卡片 `testID="device-card-<id>"`（新服务端上第一台设备的 ID 是 1）、设备详情页英文文案 `Open in the web panel`；任务 12 的 `AboutRow`（`testID="about-row"`，行文案 `About`）、`App version`、`Check for updates`。生物识别锁默认关闭，流程中不会出现 `lock-gate`。
- Produces: `bash mobile/scripts/e2e-hub.sh <工作目录>`（在 4399 端口留下一个运行中的服务端与一台名为 `maestro-device` 的在线设备；管理员 `admin` / `maestro-password-123`）；`bash mobile/scripts/e2e-android.sh <apk>`（在已启动的模拟器上安装并运行流程）。任务 14 的 CI 用这两个脚本。

- [ ] **Step 1: 确认流程用到的文案**

在 `mobile/` 下：

```bash
grep -n '"manual": "Enter the address manually"\|"urlLabel": "Server address"\|"insecureConfirm"\|"modePassword": "Use a password"\|"usernameLabel": "User name"\|"passwordLabel": "Password"\|"submitLogin": "Sign in"\|"settings": "Settings"' src/i18n/en.json
grep -n '"openInPanel": "Open in the web panel"\|"title": "About"' src/i18n/en.json
grep -rn 'device-card-' src/screens | grep -v __tests__ | head -2
```

Expected：第一条 8 行；第二条两行（计划 3 的 `device.openInPanel` 与任务 12 的 `about.title`）；第三条找到总览卡片的 `` testID={`device-card-${…}`} ``。

- [ ] **Step 2: 写服务端脚本**

创建 `mobile/scripts/e2e-hub.sh`：

```bash
#!/usr/bin/env bash
# Starts a throwaway hub on :4399 with an administrator and one online,
# agent-backed device for the Maestro smoke test. Leaves both processes
# running. Run from the repository root:
#   bash mobile/scripts/e2e-hub.sh <work-dir>
set -euo pipefail

WORK=${1:?usage: e2e-hub.sh <work-dir>}
HUB=http://127.0.0.1:4399
PASSWORD=maestro-password-123
JSON='Content-Type: application/json'
ORIGIN="Origin: $HUB"

mkdir -p "$WORK"
go build -tags nowebui -o "$WORK/ovp-hub" ./hub/cmd/ovp-hub
go build -o "$WORK/ovp-agent" ./agent/cmd/ovp-agent

"$WORK/ovp-hub" serve --data-dir "$WORK/hub" --listen :4399 >"$WORK/hub.log" 2>&1 &

for _ in $(seq 1 60); do
  if curl -fsS "$HUB/healthz" >/dev/null 2>&1; then break; fi
  sleep 1
done
curl -fsS "$HUB/healthz" >/dev/null

curl -fsS -X POST "$HUB/api/v1/setup" -H "$JSON" \
  -d "{\"username\":\"admin\",\"password\":\"$PASSWORD\"}" >/dev/null
curl -fsS -c "$WORK/cookies" -X POST "$HUB/api/v1/auth/login" -H "$JSON" -H "$ORIGIN" \
  -d "{\"username\":\"admin\",\"password\":\"$PASSWORD\"}" >/dev/null

TOKEN=$(curl -fsS -b "$WORK/cookies" -X POST "$HUB/api/v1/devices" -H "$JSON" -H "$ORIGIN" \
  -d '{"name":"maestro-device"}' |
  node -e 'let s="";process.stdin.on("data",(d)=>(s+=d)).on("end",()=>process.stdout.write(JSON.parse(s).token))')

"$WORK/ovp-agent" run --hub "$HUB" --token "$TOKEN" --state-dir "$WORK/agent" >"$WORK/agent.log" 2>&1 &

for _ in $(seq 1 60); do
  if curl -fsS -b "$WORK/cookies" "$HUB/api/v1/overview" | grep -q '"online":true'; then
    echo "e2e hub ready: maestro-device is online"
    exit 0
  fi
  sleep 1
done
echo "maestro-device did not come online" >&2
cat "$WORK/hub.log" "$WORK/agent.log" >&2
exit 1
```

- [ ] **Step 3: 写流程与模拟器脚本**

创建 `mobile/maestro/smoke.yaml`：

```yaml
# Smoke test (phase 4 spec, section 13): sign in with a password, see the
# device on the overview, open its detail page, open the about page.
# Run by scripts/e2e-android.sh, which passes HUB_URL, USERNAME, PASSWORD, DEVICE.
appId: com.tsix2019.omniviewplus
name: Mobile smoke test
---
- launchApp:
    clearState: true
- tapOn: "Enter the address manually"
- tapOn: "Server address"
- inputText: ${HUB_URL}
- hideKeyboard
- tapOn: "I understand, continue without encryption"
- tapOn: "Use a password"
- tapOn: "User name"
- inputText: ${USERNAME}
- tapOn: "Password"
- inputText: ${PASSWORD}
- hideKeyboard
- scrollUntilVisible:
    element:
      text: "Sign in"
- tapOn: "Sign in"
- extendedWaitUntil:
    visible:
      id: "device-card-1"
    timeout: 30000
- assertVisible: ${DEVICE}
- tapOn:
    id: "device-card-1"
- scrollUntilVisible:
    element:
      text: "Open in the web panel"
    timeout: 20000
- back
- tapOn: "Settings"
- scrollUntilVisible:
    element:
      id: "about-row"
# The section header and its row both read "About"; the second match is the row.
- tapOn:
    text: "About"
    index: 1
- assertVisible: "App version"
- assertVisible: "Check for updates"
```

创建 `mobile/scripts/e2e-android.sh`：

```bash
#!/usr/bin/env bash
# Installs an APK on the running emulator and runs the Maestro smoke flow
# against the hub started by e2e-hub.sh. Run from the repository root:
#   bash mobile/scripts/e2e-android.sh <apk>
set -euo pipefail

APK=${1:?usage: e2e-android.sh <apk>}
MAESTRO=${MAESTRO:-$HOME/.maestro/bin/maestro}

adb wait-for-device
adb install -r "$APK"
"$MAESTRO" test \
  -e HUB_URL=http://10.0.2.2:4399 \
  -e USERNAME=admin \
  -e PASSWORD=maestro-password-123 \
  -e DEVICE=maestro-device \
  mobile/maestro/smoke.yaml
```

- [ ] **Step 4: 在本机跑一遍**

需要：Go、Node 22、JDK 17、一个运行中的 API 35 安卓模拟器、Maestro 2.13.0（`export MAESTRO_VERSION=2.13.0; curl -fsSL "https://get.maestro.mobile.dev" | bash`）。Windows 上在 Git Bash 里执行。仓库根目录：

```bash
(cd mobile && npx expo prebuild --platform android --clean --no-install && cd android && ./gradlew assembleRelease --no-daemon)
bash mobile/scripts/e2e-hub.sh .e2e
bash mobile/scripts/e2e-android.sh mobile/android/app/build/outputs/apk/release/app-release.apk
```

Expected：第二条最后一行 `e2e hub ready: maestro-device is online`；第三条 Maestro 逐条打印命令并以全部 `COMPLETED`、`Flow Passed` 一类的成功汇总结束，退出码 0。结束后 `kill %1 %2` 或关闭终端停止服务端与采集端，`rm -rf .e2e`（`.e2e/` 不要提交）。

- [ ] **Step 5: Commit**

```bash
git add mobile/maestro/smoke.yaml mobile/scripts/e2e-hub.sh mobile/scripts/e2e-android.sh
git commit -m "test(mobile): add the Maestro smoke flow with a throwaway hub and agent"
```

---

### Task 14: CI 与发布流水线

新的 `mobile.yml`：PR 与 `main` 上跑类型检查、Lint、Jest、脚本测试、生成文件校验、两种渠道的清单检查、两种渠道的安卓 `assembleDebug`、Maestro 冒烟；被 `release.yml` 以 `release: true` 调用时构建签名的 `direct` APK、两种渠道的 iOS 未签名归档（`direct` 打成 IPA），`store` 只构建不上传。`release.yml` 在 GoReleaser 之后把两个手机发布物的校验和并入 `SHA256SUMS`，用 `relsign` 重新签名，连同文件一起上传。

**Files:**
- Create（仓库根）: `.github/workflows/mobile.yml`
- Modify（仓库根）: `.github/workflows/release.yml`（新增 job `mobile`；`release` job 加 `needs` 与两个步骤；验签步骤的计数行）

**Interfaces:**
- Consumes: 任务 1 的环境变量与签名插件；任务 2 的 `pnpm check:meta`、`pnpm test:scripts`；计划 2 的 `pnpm typecheck`、`lint`、`test`、`check:api`、`check:manifest`；任务 13 的两个脚本；第 1 期 `release.yml`（job `release`、步骤「Build, sign and publish」「Verify the published signature」）与 `relsign sign -in FILE -out FILE`（接缝 S10、S11）。
- Produces:
  - 可复用工作流 `mobile.yml`，输入 `release`（布尔）；发布时产出构件 `mobile-android`（`OmniViewPlus_<version>_android.apk`）与 `mobile-ios`（`OmniViewPlus_<version>_ios_unsigned.ipa`）。
  - 仓库机密（维护者在任务 16 创建）：`OVP_ANDROID_KEYSTORE_BASE64`、`OVP_ANDROID_KEYSTORE_PASSWORD`、`OVP_ANDROID_KEY_ALIAS`、`OVP_ANDROID_KEY_PASSWORD`（发布必需）、`OVP_GOOGLE_SERVICES_JSON_BASE64`（可选）。
  - 每个发布的 `SHA256SUMS` 多两行（APK 与 IPA），`SHA256SUMS.sig` 覆盖新内容。

- [ ] **Step 1: 确认 macOS 运行器标签**

```bash
curl -fsSL https://raw.githubusercontent.com/actions/runner-images/main/README.md | grep -n "xcode-27"
```

Expected：至少一行含 `xcode-27`。没有时把下面 `ios` job 的 `runs-on: xcode-27` 换成 README 里提供 Xcode 27 的标签。

- [ ] **Step 2: 写 `mobile.yml`**

创建 `.github/workflows/mobile.yml`：

```yaml
name: mobile

on:
  pull_request:
    paths:
      - "mobile/**"
      - "proto/openapi.yaml"
      - "proto/meta/meta.go"
      - "internal/ghrelease/pubkey.go"
      - "internal/semver/**"
      - ".github/workflows/mobile.yml"
  push:
    branches:
      - main
    paths:
      - "mobile/**"
      - "proto/openapi.yaml"
      - "proto/meta/meta.go"
      - "internal/ghrelease/pubkey.go"
      - "internal/semver/**"
      - ".github/workflows/mobile.yml"
  workflow_dispatch:
  workflow_call:
    inputs:
      release:
        description: Build the signed release artifacts for the tag being released.
        type: boolean
        default: false

permissions:
  contents: read

jobs:
  check:
    name: Types, lint, unit tests, generated files, manifests
    runs-on: ubuntu-latest
    defaults:
      run:
        working-directory: mobile
    steps:
      - uses: actions/checkout@v7
      - uses: pnpm/action-setup@v6
        with:
          package_json_file: mobile/package.json
      - uses: actions/setup-node@v7
        with:
          node-version: 22
          cache: pnpm
          cache-dependency-path: mobile/pnpm-lock.yaml
      - run: pnpm install --frozen-lockfile
      - run: pnpm typecheck
      - run: pnpm lint
      - run: pnpm test --ci
      - run: pnpm test:scripts
      - run: pnpm check:api
      - run: pnpm check:meta
      - name: Prebuild both channels and check REQUEST_INSTALL_PACKAGES
        run: pnpm check:manifest

  android:
    name: Android (${{ matrix.channel }})
    needs: check
    runs-on: ubuntu-latest
    strategy:
      fail-fast: false
      matrix:
        channel: [direct, store]
    env:
      OVP_CHANNEL: ${{ matrix.channel }}
      CI: "1"
    defaults:
      run:
        working-directory: mobile
    steps:
      - uses: actions/checkout@v7
      - uses: pnpm/action-setup@v6
        with:
          package_json_file: mobile/package.json
      - uses: actions/setup-node@v7
        with:
          node-version: 22
          cache: pnpm
          cache-dependency-path: mobile/pnpm-lock.yaml
      - uses: actions/setup-java@v6
        with:
          distribution: temurin
          java-version: "17"
      - run: pnpm install --frozen-lockfile
      - name: Release version
        if: inputs.release
        run: echo "OVP_VERSION=${GITHUB_REF_NAME#v}" >> "$GITHUB_ENV"
      - name: Firebase configuration (optional)
        env:
          GOOGLE_SERVICES_JSON_BASE64: ${{ secrets.OVP_GOOGLE_SERVICES_JSON_BASE64 }}
        run: |
          if [ -n "$GOOGLE_SERVICES_JSON_BASE64" ]; then
            printf '%s' "$GOOGLE_SERVICES_JSON_BASE64" | base64 -d > google-services.json
            echo "Firebase configured: this APK can receive pushes"
          else
            echo "::warning::OVP_GOOGLE_SERVICES_JSON_BASE64 is not set: this APK has no native push"
          fi
      - name: Release keystore
        if: inputs.release && matrix.channel == 'direct'
        env:
          KEYSTORE_BASE64: ${{ secrets.OVP_ANDROID_KEYSTORE_BASE64 }}
        run: |
          if [ -z "$KEYSTORE_BASE64" ]; then
            echo "::error::OVP_ANDROID_KEYSTORE_BASE64 is not set; release APKs must be signed with the project key"
            exit 1
          fi
          printf '%s' "$KEYSTORE_BASE64" | base64 -d > "$RUNNER_TEMP/release.keystore"
          echo "OVP_ANDROID_KEYSTORE=$RUNNER_TEMP/release.keystore" >> "$GITHUB_ENV"
      - run: npx expo prebuild --platform android --clean --no-install
      - name: Debug build
        if: ${{ !inputs.release }}
        working-directory: mobile/android
        run: ./gradlew assembleDebug --no-daemon
      - name: Release build
        if: inputs.release
        working-directory: mobile/android
        env:
          OVP_ANDROID_KEYSTORE_PASSWORD: ${{ secrets.OVP_ANDROID_KEYSTORE_PASSWORD }}
          OVP_ANDROID_KEY_ALIAS: ${{ secrets.OVP_ANDROID_KEY_ALIAS }}
          OVP_ANDROID_KEY_PASSWORD: ${{ secrets.OVP_ANDROID_KEY_PASSWORD }}
        run: ./gradlew assembleRelease --no-daemon
      - name: Refuse a debug-signed release APK
        if: inputs.release && matrix.channel == 'direct'
        run: |
          apksigner="$(ls -d "$ANDROID_HOME"/build-tools/* | sort -V | tail -1)/apksigner"
          "$apksigner" verify --print-certs android/app/build/outputs/apk/release/app-release.apk | tee "$RUNNER_TEMP/certs.txt"
          if grep -q "CN=Android Debug" "$RUNNER_TEMP/certs.txt"; then
            echo "::error::the release APK is signed with the debug key"
            exit 1
          fi
      - name: Collect the APK
        if: inputs.release && matrix.channel == 'direct'
        run: |
          mkdir -p ../build/mobile
          cp android/app/build/outputs/apk/release/app-release.apk "../build/mobile/OmniViewPlus_${OVP_VERSION}_android.apk"
      - uses: actions/upload-artifact@v7
        if: inputs.release && matrix.channel == 'direct'
        with:
          name: mobile-android
          path: build/mobile/*.apk
          if-no-files-found: error

  e2e:
    name: Maestro smoke test
    needs: check
    if: ${{ !inputs.release }}
    runs-on: ubuntu-latest
    env:
      CI: "1"
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: go.mod
      - uses: pnpm/action-setup@v6
        with:
          package_json_file: mobile/package.json
      - uses: actions/setup-node@v7
        with:
          node-version: 22
          cache: pnpm
          cache-dependency-path: mobile/pnpm-lock.yaml
      - uses: actions/setup-java@v6
        with:
          distribution: temurin
          java-version: "17"
      - name: Build a release APK (debug key)
        working-directory: mobile
        run: |
          pnpm install --frozen-lockfile
          npx expo prebuild --platform android --clean --no-install
          cd android && ./gradlew assembleRelease --no-daemon
      - name: Start a hub with one online device
        run: bash mobile/scripts/e2e-hub.sh "$RUNNER_TEMP/e2e"
      - name: Install Maestro
        run: |
          export MAESTRO_VERSION=2.13.0
          curl -fsSL "https://get.maestro.mobile.dev" | bash
          echo "$HOME/.maestro/bin" >> "$GITHUB_PATH"
      - name: Enable KVM
        run: |
          echo 'KERNEL=="kvm", GROUP="kvm", MODE="0666", OPTIONS+="static_node=kvm"' | sudo tee /etc/udev/rules.d/99-kvm4all.rules
          sudo udevadm control --reload-rules
          sudo udevadm trigger --name-match=kvm
      - name: Run the smoke flow on an emulator
        uses: reactivecircus/android-emulator-runner@v2
        with:
          api-level: 35
          arch: x86_64
          target: google_apis
          disable-animations: true
          script: bash mobile/scripts/e2e-android.sh mobile/android/app/build/outputs/apk/release/app-release.apk
      - name: Keep the logs of a failed run
        if: failure()
        uses: actions/upload-artifact@v7
        with:
          name: e2e-logs
          path: |
            ${{ runner.temp }}/e2e/*.log
            ~/.maestro/tests
          if-no-files-found: ignore

  ios:
    name: iOS (${{ matrix.channel }}, unsigned)
    needs: check
    if: inputs.release || github.event_name == 'workflow_dispatch'
    runs-on: xcode-27
    strategy:
      fail-fast: false
      matrix:
        channel: [direct, store]
    env:
      OVP_CHANNEL: ${{ matrix.channel }}
      OVP_APS_ENV: production
      CI: "1"
    defaults:
      run:
        working-directory: mobile
    steps:
      - uses: actions/checkout@v7
      - uses: pnpm/action-setup@v6
        with:
          package_json_file: mobile/package.json
      - uses: actions/setup-node@v7
        with:
          node-version: 22
          cache: pnpm
          cache-dependency-path: mobile/pnpm-lock.yaml
      - run: pnpm install --frozen-lockfile
      - name: Release version
        if: inputs.release
        run: echo "OVP_VERSION=${GITHUB_REF_NAME#v}" >> "$GITHUB_ENV"
      - run: npx expo prebuild --platform ios --clean
      - name: Archive without code signing
        run: |
          xcodebuild -workspace ios/OmniViewPlus.xcworkspace -scheme OmniViewPlus -configuration Release \
            -destination 'generic/platform=iOS' -archivePath "$RUNNER_TEMP/OmniViewPlus.xcarchive" archive \
            CODE_SIGN_IDENTITY="" CODE_SIGNING_REQUIRED=NO CODE_SIGNING_ALLOWED=NO
      - name: Package the unsigned IPA
        if: inputs.release && matrix.channel == 'direct'
        run: |
          mkdir -p "$RUNNER_TEMP/ipa/Payload" ../build/mobile
          cp -R "$RUNNER_TEMP/OmniViewPlus.xcarchive/Products/Applications/OmniViewPlus.app" "$RUNNER_TEMP/ipa/Payload/"
          (cd "$RUNNER_TEMP/ipa" && zip -qry "$GITHUB_WORKSPACE/build/mobile/OmniViewPlus_${OVP_VERSION}_ios_unsigned.ipa" Payload)
      - uses: actions/upload-artifact@v7
        if: inputs.release && matrix.channel == 'direct'
        with:
          name: mobile-ios
          path: build/mobile/*.ipa
          if-no-files-found: error
```

- [ ] **Step 3: 修改 `release.yml`**

在 `.github/workflows/release.yml` 里做四处修改（其余步骤保持原样，包括第 4 期计划 1 对「Build, sign and publish」的修改）：

1. 在 `jobs:` 下、`release:` job 之前加一个 job：

```yaml
  mobile:
    uses: ./.github/workflows/mobile.yml
    with:
      release: true
    secrets: inherit
```

2. 在 `release:` job 的 `runs-on: ubuntu-latest` 下一行加：

```yaml
    needs: mobile
```

3. 在「Build, sign and publish」步骤之后、「Verify the published signature」步骤之前插入两步：

```yaml
      - name: Download the mobile builds
        uses: actions/download-artifact@v7
        with:
          pattern: mobile-*
          path: build/mobile
          merge-multiple: true

      # GoReleaser has already published SHA256SUMS; add the APK and the IPA to
      # it, sign the new file with the same key and replace both on the release.
      - name: Add the mobile builds to SHA256SUMS, re-sign and upload
        env:
          GH_TOKEN: ${{ secrets.GITHUB_TOKEN }}
          OVP_RELEASE_SIGNING_KEY: ${{ secrets.OVP_RELEASE_SIGNING_KEY }}
        run: |
          set -eu
          version="${GITHUB_REF_NAME#v}"
          test -f "build/mobile/OmniViewPlus_${version}_android.apk"
          test -f "build/mobile/OmniViewPlus_${version}_ios_unsigned.ipa"
          (cd build/mobile && sha256sum "OmniViewPlus_${version}_android.apk" "OmniViewPlus_${version}_ios_unsigned.ipa") >> dist/SHA256SUMS
          go run ./internal/ghrelease/cmd/relsign sign -in dist/SHA256SUMS -out dist/SHA256SUMS.sig
          gh release upload "$GITHUB_REF_NAME" --repo "$GITHUB_REPOSITORY" --clobber \
            "build/mobile/OmniViewPlus_${version}_android.apk" \
            "build/mobile/OmniViewPlus_${version}_ios_unsigned.ipa" \
            dist/SHA256SUMS dist/SHA256SUMS.sig
```

4. 在「Verify the published signature」步骤里，把行 `test "$(wc -l < published/SHA256SUMS)" -eq N`（N 为接缝 S10 记下的数）换成下面三行，其中 `-eq` 后面的数是 **N+2**（第 1 期原值 17 时即 19）：

```bash
          test "$(wc -l < published/SHA256SUMS)" -eq 19
          grep -q "  OmniViewPlus_${GITHUB_REF_NAME#v}_android.apk$" published/SHA256SUMS
          grep -q "  OmniViewPlus_${GITHUB_REF_NAME#v}_ios_unsigned.ipa$" published/SHA256SUMS
```

- [ ] **Step 4: 校验工作流语法**

仓库根目录：

```bash
go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/mobile.yml .github/workflows/release.yml
```

Expected：无输出，退出码 0。若唯一的报错是 `label "xcode-27" is unknown`，创建 `.github/actionlint.yaml`：

```yaml
self-hosted-runner:
  labels:
    - xcode-27
```

（这是 GitHub 托管的大运行器标签，actionlint 的内置表可能还没收录）再运行一次，期望无输出。

- [ ] **Step 5: 本地演练「并入并重签」**

用临时密钥确认追加两行后签名仍可验证（不使用真实私钥）。仓库根目录：

```bash
mkdir -p /tmp/ovp-rel/dist /tmp/ovp-rel/build/mobile
printf 'apk' > /tmp/ovp-rel/build/mobile/OmniViewPlus_9.9.9_android.apk
printf 'ipa' > /tmp/ovp-rel/build/mobile/OmniViewPlus_9.9.9_ios_unsigned.ipa
printf '%s  ovp-hub_9.9.9_linux_amd64.tar.gz\n' "$(printf hub | sha256sum | cut -d' ' -f1)" > /tmp/ovp-rel/dist/SHA256SUMS
TMPKEY=$(go run ./internal/ghrelease/cmd/relsign keygen | sed -n 's/^private key.*: //p')
(cd /tmp/ovp-rel/build/mobile && sha256sum OmniViewPlus_9.9.9_android.apk OmniViewPlus_9.9.9_ios_unsigned.ipa) >> /tmp/ovp-rel/dist/SHA256SUMS
OVP_RELEASE_SIGNING_KEY="$TMPKEY" go run ./internal/ghrelease/cmd/relsign sign -in /tmp/ovp-rel/dist/SHA256SUMS -out /tmp/ovp-rel/dist/SHA256SUMS.sig
wc -l < /tmp/ovp-rel/dist/SHA256SUMS
wc -c < /tmp/ovp-rel/dist/SHA256SUMS.sig
```

Expected：`SHA256SUMS` 3 行，每行 `<64 位十六进制><两个空格><文件名>`；签名文件 89 字节。（`relsign keygen` 不带 `-write` 时不改 `pubkey.go`；若它的输出格式与 `sed` 不匹配，按第 1 期计划 7 任务 19 Step 5 的写法取私钥。）

- [ ] **Step 6: Commit**

```bash
git add .github/workflows/mobile.yml .github/workflows/release.yml
git add .github/actionlint.yaml 2>/dev/null || true
git commit -m "ci: build, test and release the mobile app and sign its checksums with the release"
```

---

### Task 15: 官网「手机 App」页与隐私政策

规格 11：官网「手机 App」栏（中英文）写清安卓安装、iOS 自行签名侧载的方法与限制、从源码构建、配对、推送的工作方式与隐私、自行部署中继；根目录 `PRIVACY.md` 并在官网发布。文档的「测试」是第 1 期计划 8 的 `check-docs.mjs`（中英成对、邮箱只能是联系邮箱）和 VitePress 构建（死链即失败）。

**Files:**
- Create（仓库根）: `site/guide/mobile-app.md`、`site/zh/guide/mobile-app.md`、`site/privacy.md`、`site/zh/privacy.md`、`PRIVACY.md`
- Modify（仓库根）: `site/.vitepress/locales/en.ts`、`site/.vitepress/locales/zh.ts`（`sidebar` 数组加一个分组）

**Interfaces:**
- Consumes: 第 1 期计划 8 的站点结构（英文在 `site/`、中文在 `site/zh/`，侧边栏在两个 `locales/*.ts` 的 `themeConfig.sidebar`）、`guide/alerts` 页（ntfy、Bark 渠道）；第 4 期计划 1 的 `deploy/RELAY.md`；本计划的环境变量、发布物名与推送字段。
- Produces: 页面 `/guide/mobile-app`、`/zh/guide/mobile-app`、`/privacy`、`/zh/privacy`（App 内「关于」与「通知」页的链接指向它们，见任务 2 的 `SITE_PAGES`）；`PRIVACY.md`。

- [ ] **Step 1: 写英文「手机 App」页**

创建 `site/guide/mobile-app.md`：

````markdown
# Mobile app

The OmniViewPlus app for Android and iPhone shows your servers, devices, probes and alerts, lets you acknowledge alerts, receives push notifications and puts status widgets on the home screen. Configuration (devices, rules, channels, users) stays in the web panel.

The app is not in the app stores yet. You install it from [GitHub Releases](https://github.com/tsix2019/omniviewplus/releases).

## Android

1. Download `OmniViewPlus_<version>_android.apk` from the latest release.
2. Open it on the phone and allow your browser or file manager to install unknown apps when Android asks.
3. Later versions are found by the app itself: **Settings → About → Check for updates**. The app downloads the new APK only after the release's `SHA256SUMS` passes the Ed25519 signature check, then compares the APK's SHA-256 with it before opening the system installer. A file that does not match is deleted.

To check a download by hand, compare `sha256sum OmniViewPlus_<version>_android.apk` with its line in the release's `SHA256SUMS`.

In networks where GitHub is slow, set a download mirror under **About → Download mirror**. It has the same meaning as `OVP_GITHUB_MIRROR` on the hub; the version check still asks `api.github.com` and the signature rules do not change.

## iPhone

Releases contain `OmniViewPlus_<version>_ios_unsigned.ipa`. You sign and install it yourself, for example with AltStore, Sideloadly or Xcode, using your Apple ID.

Limits of self-signed installs:

- With a free Apple ID the app must be re-signed every 7 days.
- **No native push notifications.** Free signing cannot include the push entitlement. Use a [Bark or ntfy channel](./alerts) instead; the app tells you this under **Settings → Notifications**.
- No Live Activities (they need push).
- Home screen widgets need an App Group. Whether a free personal team can sign it is **not verified yet**; this section will say so once it has been tested on a device.

With a paid Apple developer account you can build the app yourself (see below) and get push, widgets and Live Activities, provided the push relay you use holds a push key for your bundle identifier.

## Building from source

You need Node 22, pnpm 10, JDK 17 and the Android SDK; for iOS a Mac with Xcode. No Expo account is needed.

```bash
cd mobile
pnpm install
npx expo prebuild --platform android --clean
npx expo run:android
```

Build options are environment variables:

| Variable | Meaning |
|---|---|
| `OVP_CHANNEL` | `direct` (default) or `store`. `store` removes in-app updates and donation links. |
| `OVP_VERSION` | App version, e.g. `1.2.0`. |
| `OVP_GOOGLE_SERVICES_FILE` | Path to your Firebase `google-services.json`. Without it the Android app has no push. |
| `OVP_IOS_PERSONAL_TEAM` | `1` leaves out the push and time-sensitive entitlements so a free Apple ID can sign the app. |
| `OVP_APS_ENV` | `production` for builds signed for distribution; the default is `development`. |
| `OVP_ANDROID_KEYSTORE`, `OVP_ANDROID_KEYSTORE_PASSWORD`, `OVP_ANDROID_KEY_ALIAS`, `OVP_ANDROID_KEY_PASSWORD` | Signing key for `./gradlew assembleRelease`. Without them the release APK is signed with the debug key. |

A release APK: `cd android && ./gradlew assembleRelease`; the file is `android/app/build/outputs/apk/release/app-release.apk`.

## Adding a server

- **QR code:** in the web panel open **Account → Mobile devices → Add a phone**. In the app choose **Scan the pairing QR code**. The code is valid for 5 minutes and works once. Accounts that sign in with single sign-on must pair this way.
- **Password:** choose **Enter the address manually**, enter the hub address, your user name and password (and the two-step code if asked).

For `http://` addresses the app warns that the connection is not encrypted and asks you to confirm. The app trusts only the system's certificate store: for a hub with a self-signed certificate, install your CA certificate in the phone's settings first; the app has no switch to ignore certificate errors.

You can add several servers and switch between them. Revoking the phone under **Account → Mobile devices** signs the app out of that server at its next request.

## Push notifications

iOS pushes must be sent to Apple by whoever holds the app's push key, so a self-hosted hub cannot send them directly. The project runs a small **push relay** instead:

1. An administrator adds a notification channel of type `app` in the web panel.
2. You turn on **Settings → Notifications → Push notifications** in the app. The app registers the phone's native push token with each of your servers.
3. When an alert fires, your hub sends the message to the relay, the relay forwards it to Apple (APNs) or Google (FCM), and they deliver it.

What leaves your hub is listed in the [privacy policy](../privacy). In **Generic** mode the push only says "You have a new alert" and carries the alert number; the app fetches the details from your hub.

Fired alerts have an **Acknowledge** button on iPhone (it asks you to unlock first). Tapping a notification switches to the right server and opens the alert. Critical alerts are delivered as time-sensitive notifications.

If the relay is not available, or you prefer not to use it, configure an [ntfy or Bark channel](./alerts) for the same alerts; those apps receive them without the relay. Android builds made without Firebase and self-signed iPhone builds have no native push and say so in the app.

### Running your own relay

The relay is part of the repository (`/relay`) and is documented in [deploy/RELAY.md](https://github.com/tsix2019/omniviewplus/blob/main/deploy/RELAY.md). A relay only reaches apps whose push credentials it holds: to use your own relay you need your own Apple and Google credentials and your own build of the app, then set the relay address in the `app` channel.

## Widgets and Live Activities

Three home screen widgets, small and medium: **Status** (online, offline, firing), **Devices** (CPU, memory and disk of up to four devices you choose under **Settings → Notifications → Home screen widgets**) and **Alerts** (the most severe firing alert).

Widgets cannot connect to your hub themselves. The app fetches a compact summary with a read-only widget token when it opens, when a push arrives and in a background task that the system runs about every 15 minutes or less often. Each widget shows when its data was updated. If the phone was revoked, the widgets ask you to open the app and sign in again.

While a critical alert is firing and push works for that server, the iPhone app shows a Live Activity on the lock screen with the elapsed time, and the Android app shows an ongoing notification. Both end when the alert resolves. You can switch this off under **Settings → Notifications**.

## Update checks and privacy

The update check sends one plain request to `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest`, at most once a day and when you press **Check for updates**. It carries no device or user information and can be switched off under **About**. See the [privacy policy](../privacy) for everything the app sends.
````

- [ ] **Step 2: 写中文「手机 App」页**

创建 `site/zh/guide/mobile-app.md`：

````markdown
# 手机 App

OmniViewPlus 的安卓与 iPhone App 用来查看服务端、设备、探测与告警，确认告警，接收推送，并在桌面放置状态小组件。设备、规则、渠道、用户等配置仍在网页面板完成。

App 目前没有上架应用商店，请从 [GitHub Releases](https://github.com/tsix2019/omniviewplus/releases) 安装。

## 安卓

1. 从最新发布下载 `OmniViewPlus_<version>_android.apk`。
2. 在手机上打开它；系统询问时，允许浏览器或文件管理器「安装未知应用」。
3. 之后的新版本由 App 自己发现：**设置 → 关于 → 检查更新**。App 先用 Ed25519 验证该发布的 `SHA256SUMS` 签名，通过后才下载新 APK，再核对 APK 的 SHA-256，一致才调起系统安装器；不一致的文件会被删除。

手动核对下载：把 `sha256sum OmniViewPlus_<version>_android.apk` 的结果与该发布 `SHA256SUMS` 中对应的一行比较。

访问 GitHub 慢的网络可以在 **关于 → 下载镜像** 设置镜像前缀，含义与服务端的 `OVP_GITHUB_MIRROR` 相同；版本检查仍然访问 `api.github.com`，校验规则不变。

## iPhone

每个发布都包含 `OmniViewPlus_<version>_ios_unsigned.ipa`，需要你用自己的 Apple ID 签名安装，例如 AltStore、Sideloadly 或 Xcode。

自行签名安装的限制：

- 免费 Apple ID 签名的 App 每 7 天要重新签名一次。
- **没有原生推送通知。** 免费签名不能包含推送权限。请改用 [Bark 或 ntfy 渠道](./alerts)；App 的 **设置 → 通知** 会给出同样的提示。
- 没有实时活动（它依赖推送）。
- 桌面小组件需要 App Group。免费个人团队能否签名它**尚未验证**，在真机上测过后本节会写明结论。

有付费 Apple 开发者账号时，可以按下文自行构建，获得推送、小组件与实时活动；前提是你所用的推送中继持有对应包名的推送密钥。

## 从源码构建

需要 Node 22、pnpm 10、JDK 17 与 Android SDK；iOS 需要装有 Xcode 的 Mac。不需要 Expo 账号。

```bash
cd mobile
pnpm install
npx expo prebuild --platform android --clean
npx expo run:android
```

构建选项通过环境变量设置：

| 变量 | 含义 |
|---|---|
| `OVP_CHANNEL` | `direct`（默认）或 `store`。`store` 去掉应用内更新与赞助链接。 |
| `OVP_VERSION` | App 版本号，例如 `1.2.0`。 |
| `OVP_GOOGLE_SERVICES_FILE` | Firebase 的 `google-services.json` 路径。没有它，安卓 App 没有推送。 |
| `OVP_IOS_PERSONAL_TEAM` | 设为 `1` 时去掉推送与时效通知权限，免费 Apple ID 才能签名。 |
| `OVP_APS_ENV` | 用于分发签名的构建设为 `production`，默认 `development`。 |
| `OVP_ANDROID_KEYSTORE`、`OVP_ANDROID_KEYSTORE_PASSWORD`、`OVP_ANDROID_KEY_ALIAS`、`OVP_ANDROID_KEY_PASSWORD` | `./gradlew assembleRelease` 使用的签名密钥。不设置时 release 包用调试密钥签名。 |

构建 release APK：`cd android && ./gradlew assembleRelease`，产物在 `android/app/build/outputs/apk/release/app-release.apk`。

## 添加服务端

- **扫码配对：** 在网页面板打开 **账号 → 手机设备 → 添加手机**，在 App 里选择 **扫描配对二维码**。配对码 5 分钟有效，只能用一次。使用单点登录的账号只能这样添加。
- **密码登录：** 选择 **手动输入地址**，填写服务端地址、用户名和密码（需要时再填两步验证码）。

`http://` 地址会提示连接未加密并要求确认。App 只信任系统证书库：服务端使用自签证书时，请先在手机系统设置里安装你的 CA 证书；App 不提供「忽略证书错误」开关。

可以添加多个服务端并切换。在网页 **账号 → 手机设备** 吊销这台手机后，App 对该服务端的下一次请求即退出登录。

## 推送通知

iOS 推送必须由持有 App 推送密钥的一方发给 Apple，自托管的服务端无法直接发送，因此项目运营一个小型的**推送中继**：

1. 管理员在网页面板添加一个 `app` 类型的通知渠道。
2. 在 App 中打开 **设置 → 通知 → 推送通知**，App 把这台手机的原生推送令牌分别注册到你的每个服务端。
3. 告警触发时，服务端把消息发给中继，中继转发给 Apple（APNs）或 Google（FCM），再由它们送达手机。

离开你的服务端的内容见[隐私政策](../privacy)。**通用**模式下，推送只显示「有新的告警」并带告警编号，详情由 App 从你的服务端获取。

iPhone 上触发的告警带 **确认** 按钮（先要求解锁）。点通知会切换到对应服务端并打开该告警。严重告警以时效通知送达。

中继不可用或你不想使用它时，可以为同样的告警配置 [ntfy 或 Bark 渠道](./alerts)，它们自己的 App 直接接收，不经过中继。没有 Firebase 配置的安卓包、自行签名的 iPhone 包都没有原生推送，App 内会说明。

### 自行部署中继

中继代码在仓库的 `/relay`，部署说明见 [deploy/RELAY.md](https://github.com/tsix2019/omniviewplus/blob/main/deploy/RELAY.md)。中继只能把推送送到它持有凭据的 App：要用自己的中继，需要自己的 Apple 与 Google 凭据并自行构建 App，然后在 `app` 渠道里填写中继地址。

## 小组件与实时活动

三种桌面小组件，小、中两种尺寸：**状态**（在线、离线、进行中告警）、**设备**（在 **设置 → 通知 → 桌面小组件** 中选定的最多 4 台设备的 CPU、内存、磁盘）、**告警**（级别最高的进行中告警）。

小组件不能自己连接服务端。App 在打开时、收到推送时，以及系统大约每 15 分钟（或更久）运行一次的后台任务中，用只读的小组件令牌获取摘要。每个小组件都显示数据的更新时间；手机被吊销后，小组件提示「请打开 App 重新登录」。

某个服务端有严重告警且该服务端推送可用时，iPhone 在锁屏显示带持续时长的实时活动，安卓显示一条常驻通知，告警恢复后结束。可在 **设置 → 通知** 中关闭。

## 检查更新与隐私

检查更新只向 `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` 发一个普通请求，最多每天一次，或在你点 **检查更新** 时发送。请求不带任何设备或用户信息，可以在 **关于** 中关闭。App 发出的全部内容见[隐私政策](../privacy)。
````

- [ ] **Step 3: 写隐私政策（根目录与官网）**

创建 `PRIVACY.md`（仓库根）：

```markdown
# Privacy policy

OmniViewPlus is self-hosted software. Your hub, agents and the data they collect stay on machines you run; the project never receives them. This policy covers the parts that talk to anything other than your own hub: the mobile app, the update check and the push relay. 中文版：https://tsix2019.github.io/omniviewplus/zh/privacy

## The mobile app

- No analytics, crash reporting, advertising or tracking SDKs.
- Stored on the phone only: the addresses of your hubs, the phone and widget tokens (in the system's secure storage), cached monitoring data and your settings. Removing a hub or the app deletes them.
- The phone talks to your hubs, to GitHub for update checks, and, if you turn push on, to Apple or Google for the push token.
- Widgets get their data from the app; the widget token can only read a compact summary of one hub.

## Update checks

The hub, the agents and the app check `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` with a plain request whose only identifying header is `User-Agent: OmniViewPlus`. No device, user or server information is sent. Downloads come from GitHub or from a mirror you configure. Every component lets you switch the check off.

## Push notifications through the relay

Push is off until you turn it on in the app. When an alert should reach a phone, your hub sends the relay, per message:

| Field | Content |
|---|---|
| `provider`, `token`, `env` | APNs or FCM, the phone's native push token, APNs environment |
| `title` | Alert title, at most 120 characters (Generic mode: `OmniViewPlus`) |
| `body` | Alert summary, at most 180 characters (Generic mode: a fixed "You have a new alert") |
| `severity` | `info`, `warning` or `critical` (not sent in Generic mode) |
| `data` | Alert id, your hub's random instance id, the event (`fired`, `resolved`, …) |
| `collapse_key` | `alert-<id>` |

The relay forwards each message to Apple Push Notification service or Firebase Cloud Messaging and keeps nothing: no database, no files. Its logs contain only the time, the provider, the result and the first 8 characters of a hash of the push token, never titles, bodies or data. Apple and Google process the notification to deliver it under their own privacy policies.

You can avoid the relay entirely by using an ntfy or Bark channel, or run your own relay.

## Contacting the author

"Contact the author" in the app opens your mail app with the app version, build channel, system version and device model filled in. It never adds server addresses, tokens or monitoring data. What you send is used only to answer you.

## Contact

tsix2019@gmail.com

Changes to this policy are tracked in the repository history.
```

创建 `site/privacy.md`：

```markdown
# Privacy policy

OmniViewPlus is self-hosted software. Your hub, agents and the data they collect stay on machines you run; the project never receives them. This page covers the parts that talk to anything other than your own hub: the mobile app, the update check and the push relay. The same text is in [PRIVACY.md](https://github.com/tsix2019/omniviewplus/blob/main/PRIVACY.md).

## The mobile app

- No analytics, crash reporting, advertising or tracking SDKs.
- Stored on the phone only: the addresses of your hubs, the phone and widget tokens (in the system's secure storage), cached monitoring data and your settings. Removing a hub or the app deletes them.
- The phone talks to your hubs, to GitHub for update checks, and, if you turn push on, to Apple or Google for the push token.
- Widgets get their data from the app; the widget token can only read a compact summary of one hub.

## Update checks

The hub, the agents and the app check `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` with a plain request whose only identifying header is `User-Agent: OmniViewPlus`. No device, user or server information is sent. Downloads come from GitHub or from a mirror you configure. Every component lets you switch the check off.

## Push notifications through the relay

Push is off until you turn it on in the app. When an alert should reach a phone, your hub sends the relay, per message:

| Field | Content |
|---|---|
| `provider`, `token`, `env` | APNs or FCM, the phone's native push token, APNs environment |
| `title` | Alert title, at most 120 characters (Generic mode: `OmniViewPlus`) |
| `body` | Alert summary, at most 180 characters (Generic mode: a fixed "You have a new alert") |
| `severity` | `info`, `warning` or `critical` (not sent in Generic mode) |
| `data` | Alert id, your hub's random instance id, the event (`fired`, `resolved`, …) |
| `collapse_key` | `alert-<id>` |

The relay forwards each message to Apple Push Notification service or Firebase Cloud Messaging and keeps nothing: no database, no files. Its logs contain only the time, the provider, the result and the first 8 characters of a hash of the push token, never titles, bodies or data. Apple and Google process the notification to deliver it under their own privacy policies.

You can avoid the relay entirely by using an [ntfy or Bark channel](./guide/alerts), or [run your own relay](./guide/mobile-app#running-your-own-relay).

## Contacting the author

"Contact the author" in the app opens your mail app with the app version, build channel, system version and device model filled in. It never adds server addresses, tokens or monitoring data. What you send is used only to answer you.

## Contact

tsix2019@gmail.com
```

创建 `site/zh/privacy.md`：

```markdown
# 隐私政策

OmniViewPlus 是自托管软件。服务端、采集端以及它们收集的数据都在你自己的机器上，项目方不会收到。本页说明会与你自己的服务端以外的地方通信的部分：手机 App、检查更新与推送中继。同样内容见 [PRIVACY.md](https://github.com/tsix2019/omniviewplus/blob/main/PRIVACY.md)（英文）。

## 手机 App

- 不包含任何统计分析、崩溃上报、广告或追踪 SDK。
- 只保存在手机上的内容：服务端地址、手机令牌与小组件令牌（存于系统安全存储）、缓存的监控数据与你的设置。移除服务端或卸载 App 即删除。
- 手机只与你的服务端、GitHub（检查更新）通信；开启推送时，还会向 Apple 或 Google 取得推送令牌。
- 小组件的数据由 App 提供；小组件令牌只能读取一个服务端的精简摘要。

## 检查更新

服务端、采集端与 App 检查更新时，向 `https://api.github.com/repos/tsix2019/omniviewplus/releases/latest` 发一个普通请求，唯一带标识的请求头是 `User-Agent: OmniViewPlus`，不发送任何设备、用户或服务端信息。下载来自 GitHub 或你配置的镜像。每个组件都可以关闭检查。

## 经中继的推送通知

推送在你于 App 中开启前是关闭的。某条告警需要送到手机时，服务端发给中继的每条消息包含：

| 字段 | 内容 |
|---|---|
| `provider`、`token`、`env` | APNs 或 FCM、手机的原生推送令牌、APNs 环境 |
| `title` | 告警标题，最多 120 字符（通用模式为 `OmniViewPlus`） |
| `body` | 告警摘要，最多 180 字符（通用模式为固定的「有新的告警」） |
| `severity` | `info`、`warning` 或 `critical`（通用模式不发送） |
| `data` | 告警编号、你的服务端的随机实例 ID、事件（`fired`、`resolved` 等） |
| `collapse_key` | `alert-<编号>` |

中继把每条消息转发给 Apple 推送服务或 Firebase 云消息，自身不保存任何内容：没有数据库，也不写文件。日志只有时间、提供方、结果以及推送令牌哈希的前 8 个字符，从不记录标题、正文或数据。Apple 与 Google 按各自的隐私政策处理通知以完成送达。

你可以改用 [ntfy 或 Bark 渠道](./guide/alerts) 完全绕开中继，也可以[自行部署中继](./guide/mobile-app#自行部署中继)。

## 联系作者

App 中的「联系作者」会打开邮件 App，并预填 App 版本、构建渠道、系统版本与设备型号，从不加入服务端地址、令牌或监控数据。你发来的内容只用于回复你。

## 联系方式

tsix2019@gmail.com
```

- [ ] **Step 4: 加侧边栏分组**

在 `site/.vitepress/locales/en.ts` 的 `sidebar` 数组里，`text: 'Using OmniViewPlus'` 那一组之后插入：

```ts
      {
        text: 'Mobile app',
        items: [
          { text: 'Mobile app', link: '/guide/mobile-app' },
          { text: 'Privacy policy', link: '/privacy' },
        ],
      },
```

在 `site/.vitepress/locales/zh.ts` 的 `sidebar` 数组里，`text: '使用'` 那一组之后插入：

```ts
      {
        text: '手机 App',
        items: [
          { text: '手机 App', link: '/zh/guide/mobile-app' },
          { text: '隐私政策', link: '/zh/privacy' },
        ],
      },
```

- [ ] **Step 5: 检查并构建官网**

仓库根目录：

```bash
cd site
node scripts/check-docs.mjs
pnpm run build
cd ..
grep -c "tsix2019@gmail.com" PRIVACY.md
```

Expected：`check-docs: OK (…)`（新增的 4 个页面中英成对，邮箱只有联系邮箱）；VitePress 构建成功、没有死链报错（`./alerts`、`../privacy`、`./guide/mobile-app#running-your-own-relay` 都能解析；中文锚点 `#自行部署中继` 由 VitePress 按标题生成）；`PRIVACY.md` 计数为 1。

- [ ] **Step 6: Commit**

```bash
git add site/guide/mobile-app.md site/zh/guide/mobile-app.md site/privacy.md site/zh/privacy.md site/.vitepress/locales/en.ts site/.vitepress/locales/zh.ts PRIVACY.md
git commit -m "docs: add the mobile app guide and the privacy policy"
```

---

### Task 16: 维护者前置条件与发布前实机验收

规格 12 的前置条件只有维护者能完成（账号、密钥、部署），规格 14 的验收与规格 5.3 的「免费签名下小组件是否可用」只能在真机上验证。本任务把它们写成维护者文档，并按文档执行一次，结论写回官网页面。

**Files:**
- Create（仓库根）: `docs/maintainers/mobile.md`
- Modify（仓库根）: `site/guide/mobile-app.md`、`site/zh/guide/mobile-app.md`（Step 4 按实测结果替换一段）；`mobile/src/config/links.ts`（维护者决定有赞助链接时）

**Interfaces:**
- Consumes: 任务 14 的机密名；第 4 期计划 1 的仓库变量 `OVP_PUSH_RELAY_URL` 与 `deploy/RELAY.md`；第 1 期计划 7 的 `OVP_RELEASE_SIGNING_KEY` 与 `docs/maintainers/release-signing.md`。
- Produces: `docs/maintainers/mobile.md`；官网 iOS 一节的实测结论。

- [ ] **Step 1: 写维护者文档**

创建 `docs/maintainers/mobile.md`：

````markdown
# Mobile app: maintainer setup and release checks

## One-time prerequisites

| Item | Without it |
|---|---|
| Android signing keystore (repository secrets) | No upgradable APK can be released. **Required.** |
| Firebase project (`google-services.json` + service account) | Android has no native push. |
| A server or container platform running the relay | The `app` notification channel is unavailable. |
| Apple developer account (push key, signing) | iOS is sideload only: no native push, no Live Activities. |
| Apple and Google Play developer accounts | Only needed for a future store release. |

### 1. Android signing keystore (required)

Create it once and keep an offline backup. Losing it means users must uninstall the app to install a newer version.

```bash
keytool -genkeypair -v -storetype PKCS12 -keystore omniviewplus-release.keystore \
  -alias omniviewplus -keyalg RSA -keysize 4096 -validity 36500
base64 -w0 omniviewplus-release.keystore > keystore.b64   # macOS: base64 -i omniviewplus-release.keystore -o keystore.b64
```

Repository → Settings → Secrets and variables → Actions → New repository secret:

| Secret | Value |
|---|---|
| `OVP_ANDROID_KEYSTORE_BASE64` | contents of `keystore.b64` |
| `OVP_ANDROID_KEYSTORE_PASSWORD` | the store password you typed |
| `OVP_ANDROID_KEY_ALIAS` | `omniviewplus` |
| `OVP_ANDROID_KEY_PASSWORD` | the key password (same as the store password for PKCS12) |

Delete `keystore.b64` afterwards. The release workflow refuses to publish an APK signed with the debug key.

### 2. Firebase (Android push)

1. Create a Firebase project and add an Android app with the package name `com.tsix2019.omniviewplus`.
2. Download `google-services.json`; store `base64 -w0 google-services.json` as the secret `OVP_GOOGLE_SERVICES_JSON_BASE64`.
3. Project settings → Service accounts → generate a private key. This JSON file goes to the relay as `FCM_SERVICE_ACCOUNT_FILE` (see `deploy/RELAY.md`). Never commit it.

### 3. Push relay

Deploy the relay as described in `deploy/RELAY.md`, then set the repository **variable** `OVP_PUSH_RELAY_URL` (Settings → Secrets and variables → Actions → Variables) to its HTTPS base URL. Hubs built afterwards use it by default for `app` channels.

### 4. Apple developer account (optional)

With an account: create an APNs key (.p8) and give the relay `APNS_KEY_FILE`, `APNS_KEY_ID`, `APNS_TEAM_ID` and `APNS_TOPIC=com.tsix2019.omniviewplus`. Without one, the unsigned IPA is still published and users sign it themselves; the app explains that there is no native push.

### 5. Release signing key

The mobile release reuses `OVP_RELEASE_SIGNING_KEY` (see `release-signing.md`): the APK and IPA checksums are appended to `SHA256SUMS`, which is signed again. Until that key exists the app reports "no release key" and offers only the release page.

### 6. Donation and store links

`mobile/src/config/links.ts` holds `DONATE_LINKS` (shown only in the direct channel) and `STORE_URLS` (empty until the app is listed). Edit them in a normal pull request.

## Before announcing a release: device checks

Use an Android 12+ phone with the release APK and, if available, an iPhone. Write the results into the release pull request.

| # | Check (phase 4 spec, section 14) | How |
|---|---|---|
| 1 | Install the APK, pair by QR code, see the overview within 30 s; with Firebase and the relay, a push arrives within 30 s while the app is killed | Swipe the app away, trigger an alert (stop an agent), time the notification |
| 2 | With the `app` channel disabled, ntfy or Bark still deliver | Disable the channel in the web panel, trigger an alert |
| 3 | iOS 26: liquid glass tab bar and cards; iOS 18 and Android 12: fallbacks; Reduce Transparency: opaque | Visual check |
| 4 | Revoke the phone in the web panel: the next request signs the app out of that hub; widgets ask to sign in again | Revoke, then reopen the app |
| 5 | The direct APK finds, downloads, verifies and installs a newer version; a tampered APK is refused | Install the previous release, check for updates; then serve a modified APK through a mirror and expect "does not match the signed checksum" |
| 6 | Store build: no update entry, no donation links, no `REQUEST_INSTALL_PACKAGES` | CI job `check` (manifest) and the about-screen tests; optionally install a store build |
| 7 | "Contact the author" mail goes to tsix2019@gmail.com without server address or token | Open it and read the draft |
| 8 | Relay logs contain no alert title or body | `docker logs` of the relay after a push |
| 9 | Switching between Chinese and English leaves no untranslated text | Settings → Language |

## Free-signing test (phase 4 spec, section 5.3)

Needs a Mac with Xcode and a free Apple ID (no paid membership):

```bash
cd mobile
OVP_IOS_PERSONAL_TEAM=1 npx expo prebuild --platform ios --clean
open ios/OmniViewPlus.xcworkspace
```

In Xcode select your personal team for the app target and for the widget extension target, then run on a device. Record:

1. Did signing succeed with the App Group capability on both targets?
2. After adding a server, do the three widgets show data?

Then replace the widget sentence in both language versions of the site's iPhone section as described in the implementation plan (task 16, step 4).
````

- [ ] **Step 2: 完成一次性前置条件（维护者，手工）**

按 `docs/maintainers/mobile.md` 的 1–5 节完成。完成标志：

```bash
gh secret list --repo tsix2019/omniviewplus
gh variable list --repo tsix2019/omniviewplus
```

Expected：机密列表含 `OVP_ANDROID_KEYSTORE_BASE64`、`OVP_ANDROID_KEYSTORE_PASSWORD`、`OVP_ANDROID_KEY_ALIAS`、`OVP_ANDROID_KEY_PASSWORD`、`OVP_RELEASE_SIGNING_KEY`（有 Firebase 时另有 `OVP_GOOGLE_SERVICES_JSON_BASE64`）；部署了中继时变量列表含 `OVP_PUSH_RELAY_URL`。

- [ ] **Step 3: 首个带 App 的发布与实机验收（维护者，手工）**

合并 release-please 的发布 PR 后，在 Actions 中确认 `release` 工作流的 `mobile / Android (direct)`、`mobile / iOS (direct, unsigned)` 等 job 全部成功，然后：

```bash
V=<刚发布的版本号，不带 v>
gh release download "v$V" --repo tsix2019/omniviewplus --pattern SHA256SUMS --pattern SHA256SUMS.sig --pattern "OmniViewPlus_*" --dir /tmp/ovp-check
go run ./internal/ghrelease/cmd/relsign verify -in /tmp/ovp-check/SHA256SUMS -sig /tmp/ovp-check/SHA256SUMS.sig
(cd /tmp/ovp-check && grep "OmniViewPlus_" SHA256SUMS | sha256sum -c -)
```

Expected：`relsign verify` 成功；最后一条输出 `OmniViewPlus_<V>_android.apk: OK` 与 `OmniViewPlus_<V>_ios_unsigned.ipa: OK`。再按维护者文档的「device checks」表逐项检查，结果写进发布 PR。

- [ ] **Step 4: 免费签名实测并写回官网（需要 Mac 与免费 Apple ID）**

按维护者文档最后一节实测。然后把两个页面 iPhone 一节里关于小组件的那一条整条替换：

英文 `site/guide/mobile-app.md` 中原句为
`- Home screen widgets need an App Group. Whether a free personal team can sign it is **not verified yet**; this section will say so once it has been tested on a device.`

- 若签名成功且小组件有数据，替换为：
  `- Home screen widgets work: tested with a free personal team on iOS <版本> and Xcode <版本>.`
- 若签名失败或小组件没有数据，替换为：
  `- Home screen widgets do not work with free signing (tested on iOS <版本> with Xcode <版本>): the App Group they need cannot be signed with a free personal team.`

中文 `site/zh/guide/mobile-app.md` 中原句为
`- 桌面小组件需要 App Group。免费个人团队能否签名它**尚未验证**，在真机上测过后本节会写明结论。`

- 成功时替换为：`- 桌面小组件可用：已在 iOS <版本>、Xcode <版本> 上用免费个人团队实测。`
- 失败时替换为：`- 桌面小组件在免费签名下不可用（iOS <版本>、Xcode <版本> 实测）：它需要的 App Group 无法用免费个人团队签名。`

`<版本>` 填实测时的真实版本号。没有 Mac 时本步骤跳过，原句保持不变（它如实说明了未验证），并在发布 PR 里注明。

- [ ] **Step 5: 构建官网并提交**

```bash
cd site && node scripts/check-docs.mjs && pnpm run build && cd ..
git add docs/maintainers/mobile.md site/guide/mobile-app.md site/zh/guide/mobile-app.md
git add mobile/src/config/links.ts
git commit -m "docs: add the mobile maintainer checklist and record the free-signing widget test"
```

Expected：`check-docs` 与构建都成功。

---

## 规格澄清

1. **实时活动由 App 在本地启动，而不是由推送启动。** 规格 9 写「出现 `critical` 级别告警时由推送启动…由推送结束」。第 4 期计划 1 的中继只发 `alert` 推送，`PUT /api/v1/mobile/push` 也没有实时活动令牌字段（该计划规格澄清 14），远程启动需要扩展服务端、中继与注册接口，超出本计划（App）范围。本计划的做法：每次刷新小组件数据（打开 App、前台收到推送、点开通知、后台任务）时，若当前服务端（小组件也显示它）有 `critical` 告警且该服务端推送可用（已注册且 `push_available`），iOS 启动或更新实时活动（ActivityKit 只允许前台启动，后台只更新或结束），安卓发一条常驻通知；告警恢复后结束。这保留了规格「需要中继与 APNs；条件不具备时该功能不出现」的门槛。远程 push-to-start 留作后续：需要中继支持 `apns-push-type: liveactivity`、主题 `<bundle id>.push-type.liveactivity`，以及 App 上报 `addPushToStartTokenListener` 得到的令牌。**请协调者确认是否接受。**
2. **小组件不自己联网。** `expo-widgets` 的小组件只能渲染 props，不能运行异步代码（官方文档「Known limitations」）。因此小组件令牌留在 App 的安全存储里，由 App 拉取 `/mobile/summary` 后把本地化好的 props 交给小组件。「目标 15 分钟」的刷新由 `expo-background-task` 提供（安卓 WorkManager 最短 15 分钟；iOS 由系统决定，模拟器不支持）；`updateSnapshot` 在无界面后台任务里能否生效官方文档没有说明，任务 9 Step 7 与任务 16 的真机检查覆盖它。若实测不生效，备选是 `@bacons/apple-targets`（iOS，自写 Swift TimelineProvider 自行联网）与 `react-native-android-widget`（安卓），本计划不预先引入。
3. **安卓通知没有「确认」按钮。** 中继按计划 1 发 FCM「通知消息」，App 在后台时由系统直接显示，`onMessageReceived` 不被调用，分类按钮无从添加（Firebase 文档）。iOS 由 `aps.category = OVP_ALERT_FIRED` 显示按钮；分类是全局的，所以只要有一个已登录服务端上的角色 `canAck` 就注册按钮，点按时再按该服务端的角色判断，viewer 只打开告警。安卓上点通知打开告警详情，在那里确认（计划 3）。要在安卓上也有按钮，需要中继改发带 `categoryId`、`title`、`message`、`channelId` 的纯数据消息，属于中继的改动。
4. **iOS 推送数据的读取位置。** 计划 1 把 `alert_id`、`hub`、`event` 放在与 `aps` 平级的位置；`expo-notifications` 在 iOS 只把 `userInfo.body` 放进 `content.data`，所以 App 从 `trigger.payload` 读取（安卓从 `trigger.remoteMessage.data`），`extractPushData` 同时兼容三处。
5. **APNs 环境与「能否推送」的判断。** 用 `Application.getIosPushNotificationServiceEnvironmentAsync()` 读取内嵌描述文件的 `aps-environment`：`development` → `sandbox`，`production` → `production`，`null`（模拟器、免费签名）→ 不支持推送并引导 Bark/ntfy。App Store 分发的包没有内嵌描述文件，将来上架 `store` 渠道时这条判断必须改为按渠道视为 `production`。
6. **免费签名的构建开关。** 规格没有给。新增构建变量 `OVP_IOS_PERSONAL_TEAM=1`：去掉 `aps-environment` 与时效通知权限，免费个人团队才能在 Xcode 里签名。
7. **小组件与「严重告警常驻」跟随 App 中当前选中的服务端。** 规格没有说小组件显示哪个服务端。计划 3 提供的设备列表 `useOverview()` 只针对当前服务端，所以小组件不另设服务端选择：显示当前服务端（没有时取第一个已登录的服务端），设备按服务端分别记在 `usePrefs.widgetDevices`，切换服务端后小组件随之切换、各自的设备选择保留。多服务端时也不为每个服务端各开一个实时活动（iOS 同时可见的实时活动有限，安卓常驻通知只有一条）。设置页文案写明了这一点。
8. **发布流水线的顺序。** GoReleaser 先发布服务端发布物与 `SHA256SUMS`，随后同一 job 把 APK 与 IPA 的校验和追加到 `SHA256SUMS`、用同一把 `OVP_RELEASE_SIGNING_KEY` 重签并覆盖上传。中间有一两分钟 `SHA256SUMS` 尚无手机发布物的行，期间 App 只会提示「打开发布页」或「未列出」，不会安装未校验的文件。规格只要求 APK 并入校验和，本计划把 IPA 也并入（无害且便于用户核对）。`release.yml` 的验签计数从 N 改为 N+2。
9. **iOS 构建的触发。** 规格 11 的 PR 检查列表里没有 iOS，本计划 iOS 只在发布与手动触发（`workflow_dispatch`）时在 `xcode-27` 运行器上构建，两种渠道都构建，只有 `direct` 打包上传。
10. **共用版本比较向量。** 第 1 期的 Go 测试向量写在 `semver_test.go` 里。本计划把同一组向量放进 `internal/semver/testdata/vectors.json`，新增 `vectors_test.go` 读取它，App 的 `semver.test.ts` 读同一个文件；原 Go 测试不改。
11. **赞助链接与商店地址。** 仓库里还没有赞助渠道，`DONATE_LINKS` 为空表（关于页不显示该区块），维护者有了再填；`STORE_URLS` 为空时 `store` 渠道不显示「前往商店」（规格 3）。
12. **「快照」测试。** 规格 13 写「两种渠道的快照与清单断言」。本计划用显式断言（受限入口的有无）代替 Jest 快照，避免样式改动导致快照失效而被随手更新；清单断言沿用计划 2 的 `check:manifest`，并在 CI 的 `check` job 运行。
13. **关于页显示渠道名。** 规格要求显示「渠道」，`AboutView` 读取 `channel` 只用于显示文字，功能差异仍只看 `features`。
14. **小组件设置页。** 规格第 6 节的路由表没有它；「设备」小组件需要选设备，放在 `/settings/widgets`，从「通知」页进入。
15. **推送权限的请求时机。** 只在用户打开「推送通知」开关时请求，不在首次启动时弹窗；`ongoing` 默认开启，但只在推送可用时生效。
16. **开发构建的版本号。** 未设置 `OVP_VERSION` 时版本为 `0.0.0`，`versionCode` 取下限 1（安卓要求正数）。
17. **小组件库里的名称只有英文。** `expo-widgets` 插件的 `displayName`、`description` 写在构建配置里，不能按系统语言切换；小组件内容本身按 App 语言显示。
18. **安卓通知小图标。** 本计划没有提供专用的单色通知图标（`expo-notifications` 插件的 `icon` 选项），安卓会用应用图标；视觉问题留给维护者补图。
19. **偏好与运行结果分开存放。** 按计划 3 的约定，用户偏好（推送开关、最低级别、隐私模式、严重告警常驻、自动检查更新、下载镜像、小组件设备）全部加进 `usePrefs`（任务 5 整文件替换 `prefs.ts` 与 `prefs.test.ts`）；不是偏好的运行结果放在本计划自己的小 store：每个服务端的推送注册结果 `usePushStatus`（`ovp.pushStatus.v1`）、上次检查更新的结果 `useUpdateStatus`（`ovp.update.v1`）。
20. **令牌与锁屏。** 计划 3 的生物识别是 App 层锁屏，令牌不带 `requireAuthentication`，所以后台任务与通知「确认」能读令牌；通知点击的跳转在锁屏遮罩之下完成，解锁后看到目标页面。若将来给手机令牌加认证保护，本计划的后台刷新（只用小组件令牌）不受影响，但通知「确认」会要求先解锁。

---

## 接缝记录（任务 0 填写）

| 编号 | 内容 | 期望 | 实际 |
|---|---|---|---|
| S1 | `app/(tabs)/settings/` 与 `app/alert/` 的文件 | `_layout`、`index`、`hubs`、`notifications`、`status-pages`；无 `about`、`widgets`；有 `alert/[id].tsx` | |
| S2 | 设置栈的 `Stack.Screen` | `index`、`hubs`、`notifications`、`status-pages` | |
| S3 | 计划 3 的扩展点与函数（`NotificationsRow`、`NotificationsScreen`、`AboutRow`、`screenRoutes`、`hubForInstance`、`openAlertFromPush`、`alertHref`、`ackAlert`、`patchAlertCaches`、`canAck`、`useOverview`、`Section`） | 都在 | |
| S4 | `prefs.ts`（`biometricLock`、`partialize`）；语言包 `openInPanel` 与三个 `notificationsSoon*`；`device-card-` 标识 | 都在 | |
| S5 | `app/_layout.tsx` 当前内容 | 计划 3 任务 14 版本（`PersistQueryClientProvider` + `LockGate`） | |
| S6 | 中继代码里的 `OVP_ALERT_FIRED`、`ovp_critical`、`ovp_alerts`、`time-sensitive` | 都有 | |
| S7 | `internal/ghrelease/pubkey.go` 的 `const PublicKeyBase64` | 有 | |
| S8 | `proto/meta/meta.go` 常量块 | 7 个常量 | |
| S9 | `internal/semver/testdata` | 不存在 | |
| S10 | `release.yml` 的 job 与验签计数 N | 一个 job `release`，N=17 | |
| S11 | `relsign sign -in -out` | 有 | |
| S12 | 官网侧边栏分组与 `check-docs` | 有，OK | |
| S13 | `actions/download-artifact` 最新主版本 | `v7` | |
| S14 | Maestro 最新版本 | `cli-2.13.0` 或更新 | |
| S15 | 原生工具链（JDK、adb、Xcode/无 Mac） | JDK 17 | |
| S16 | 完成日期 | | |

---

## 自查

**规格覆盖**（第 4 期规格中属于本计划的部分）：

| 规格条目 | 任务 |
|---|---|
| 3 渠道与功能开关：`store` 无更新入口、无赞助链接；`store` 的「前往商店」在链接为空时隐藏；两种渠道的关于页测试；清单断言；CI 两种渠道都构建、只发布 `direct` | 1、2、12、14 |
| 5.3 iOS 侧载无原生推送的提示与 Bark/ntfy 引导；免费签名下小组件实测并写入文档；无 Firebase 时安卓推送入口隐藏 | 1、6、11、15、16 |
| 8.1 GitHub 最新发布、不带设备信息、24 小时自动检查且可关闭、手动检查、语义化版本（共用向量）、`direct` 安卓下载→验签→校验→安装、失败删除不提供「仍然安装」、iOS 打开发布页、`store` 不下载、镜像前缀 | 3、4、5、10、12 |
| 8.2 联系作者：收件人、主题、正文字段、不含服务端信息、无邮件客户端时复制 | 12 |
| 9 推送注册（权限、原生令牌、`PUT /mobile/push`、令牌变化重注册、每个服务端分别注册）；通知点击切换服务端并打开告警；`fired` 带「确认」；三种小组件（小/中）、小组件令牌、15 分钟目标、前台与推送时刷新、显示数据时间、失效提示；实时活动与安卓常驻通知 | 6、7、8、9、10、11（实时活动的触发方式见规格澄清 1） |
| 11 `mobile.yml`（PR：类型、Lint、Jest、两种渠道 prebuild、`assembleDebug`；发布：签名 APK、未签名 IPA、`store` 只构建）；校验和并入并重签；版本号与 `versionCode`；官网文档各小节；`PRIVACY.md` 并上官网 | 1、14、15 |
| 12 维护者前置条件 | 16 |
| 13 功能开关测试、更新测试（向量、验签通过、签名错误、校验和不符）、Maestro 冒烟（CI 中运行） | 3、4、5、12、13、14 |
| 14 验收 1–9 | 测试：5、6、7、9（14.5、14.6、14.7、14.9）；实机：16 |

**占位符扫描**：没有 TBD/TODO/「类似任务 N」。仍需执行者按实际情况填写的只有：「接缝记录」的「实际」列、任务 14 Step 3 的计数 N+2（给出了默认值 19 与算法）、任务 16 Step 4 的 iOS/Xcode 版本号（只能实测得到，给出了两种结果的完整替换句）。

**名字一致性**（逐项核对过）：

- 小组件名 `OvpStatus`、`OvpDevices`、`OvpAlert` 在 `app.config.ts`（`WIDGET_NAMES`）、`nativeConfig.test.ts` 与 `src/widgets/{ios,android}/*.tsx` 的 `createWidget` 调用中一致；布局文件路径与 `initialLayout` 一致。
- 通知常量 `ovp_alerts`、`ovp_critical`、`ovp_ongoing`、`OVP_ALERT_FIRED`、`ack` 只定义在 `src/push/constants.ts`；`app.config.ts` 的 `defaultChannel: 'ovp_alerts'` 与之相同。
- `usePrefs` 的新字段与方法（`pushEnabled`、`pushMinSeverity`、`pushPrivacy`、`pushOngoing`、`updateAutoCheck`、`updateMirror`、`widgetDevices`、`setPush*`、`setUpdate*`、`toggleWidgetDevice`、`forgetWidgetHub`）在任务 5 定义，任务 6、8、10、11、12 使用的名字一致；`usePushStatus`（`hubs`、`setHubState`、`forgetHub`）与 `HubPushState { registered, pushAvailable, error, at }` 在任务 6、8、10、11 一致；`useUpdateStatus`（`lastCheckAt`、`latestVersion`、`recordCheck`）在任务 5、12 一致。
- `refreshWidgets`、`RefreshDeps`（`widgets`、`ongoing`、`hubState`、`deviceIds`、`tokens`、`summary`、`labels`、`ongoingAllowed`）与 `widgetHub(state)` 在任务 8 的实现与测试、任务 11 的小组件页中一致；`OngoingAlertInfo` 的字段在任务 8、9 一致。
- 计划 3 的名字逐字使用：`NotificationsRow`、`NotificationsScreen`、`AboutRow`、`screenRoutes.notifications`/`about`、`hubForInstance`、`openAlertFromPush`、`alertHref`、`ackAlert`、`patchAlertCaches`、`canAck`、`useOverview`、`Section`、`device-card-<id>`；设置栈保留计划 3 的四项。
- `CheckResult`、`ApkOffer`、`UpdaterState`、`Updater` 在任务 5、12 一致；`CheckFailure` 的 6 个值都在 `CHECK_FAILURE_KEYS` 里有文案键，`InstallError['reason']` 的 3 个值都在 `INSTALL_FAILURE_KEYS` 里。
- 语言包新增区域 `push`、`widget`、`notifications`、`widgets`、`update`、`about` 都是两段 lowerCamelCase 键，中英文键一一对应；代码里以字面量传给 `t()` 的键都已加入。

**已修正的问题**：

- `digest()` 的参数在 TypeScript 6 下 `Uint8Array<ArrayBufferLike>` 与 `BufferSource` 不兼容，改为显式转换并注明原因；测试里 `TextEncoder().encode().buffer` 同理加了 `as ArrayBuffer`。
- 关于页测试原本在一个用例里 `unmount` 后重新渲染，RNTL 14 的 `unmount` 返回值不确定，拆成两个用例。
- 小组件的占位 props 原想写成模块级常量，但 `'widget'` 指令只序列化函数体，改为直接写在 `createWidget` 的第三个参数里，组件函数内部不引用任何外部值。
- iOS 实时活动只能在前台启动：`createIosOngoing` 在后台只更新已有实例，避免调用 `start` 抛错；App 重启后复用已有实例而不是结束再启动。
- 计划 3 完成后对齐：偏好改进 `usePrefs`（原稿是三个独立的偏好 store）；推送跳转与确认改用 `openAlertFromPush`、`ackAlert` + `patchAlertCaches`、`canAck`（原稿自己拼路由、直接 `POST`）；小组件设备列表改用 `useOverview()`、小组件跟随当前服务端（原稿有单独的服务端选择与自己的查询）；通知入口、通知页、关于入口改为整文件替换计划 3 的扩展点，关于页移到 `src/screens/about/`；根布局按计划 3 的 `PersistQueryClientProvider` + `LockGate` 版本插入；Maestro 改用 `device-card-1` 与 `Open in the web panel`。
