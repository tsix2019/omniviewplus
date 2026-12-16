# 第 4 期：手机 App 的 CI 与发布流水线

`.github/workflows/mobile.yml`（以及 p4-04 Task 14b 起 `release.yml` 中的手机部分）**一次都没有运行过**：不推送、不打标签（第 4 期规则），本机也不做原生构建（用户决定 2）。本机只做了静态检查：actionlint（Docker 镜像 `rhysd/actionlint` 1.7.12）、`scripts/check-action-pins.sh`、shellcheck 0.12.0（Docker），以及用假的 `gh`、`relsign` 运行的脚本测试（`scripts/test-release-publish.sh`、`scripts/test-release-helpers.sh`，Git Bash 和 Docker 中的 dash）。

本清单列出只有 GitHub Actions 真正运行时才能确认的项。由维护者在第一次运行后逐项填写：「结果」列写运行链接与关键日志行，或「通过」「不通过」；不做的行写「未验证」和原因，不要留空。不要把密钥库、密码或签名私钥的任何内容贴进本文件。

编写时的代码：p4-04 Task 14（`phase-4`）
编写日期：2026-12-14

## 1. PR 检查（p4-04 Task 14a）

在一个只改了 `mobile/` 下某个文件的拉取请求上看 `mobile` 工作流。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 1.1 | 触发范围 | 开一个只改 `mobile/README` 之类文件的 PR；再开一个只改 `internal/semver/testdata/vectors.json` 的 PR；再开一个只改 `hub/` 下某个 Go 文件的 PR；最后开一个只改 `web/src/` 的 PR | 前两个 PR 启动 `mobile`，`Changed paths` 输出 `app=true`，两个安卓 debug 构建都运行；只改 `hub/` 的 PR 也启动 `mobile`，`Changed paths` 输出 `app=false`，`check` 与 `Maestro smoke test` 运行，两个 `Android debug build` 被跳过；只改 `web/src/` 的 PR 不启动 `mobile` | 未验证 |
| 1.2 | `check` 作业 | 看日志 | 先装 `web/`、再装 `mobile/`（都是 `--frozen-lockfile`）；`typecheck`、`lint`、`test --ci`、`test:scripts`、`check:api`、`check:meta`、`check:manifest` 全部通过；`check:manifest` 打印 `ok store`、`ok direct` 与两行 `ok ios` | 已验证（2026-12-14，`main` 的推送运行 49240680862）：Jest 145 个套件、1819 项通过；`check:manifest` 打印 `ok store`、`ok direct` 各项与 `ok ios default`、`ok ios OVP_IOS_PUSH=1` |
| 1.3 | 安卓 debug 构建 | 看 `Android debug build (direct)` 与 `(store)` | `expo prebuild` 与 `./gradlew assembleDebug` 成功。JDK 17 是否够用（第 4 期计划 4 预检 D12）以 Gradle 是否报 JDK 版本错误为准；报错时把版本号写进结果栏 | 已验证（同上运行）：两个作业都 `BUILD SUCCESSFUL`（direct 23 分 54 秒），JDK 17 没有报版本错误。第一次运行（49219402804）因 runner 磁盘耗尽失败（只剩 66 MB）；之后作业开头先删掉用不到的预装工具（可用空间 14 GB → 34 GB），只为编译而跑的构建只编一个 ABI（409cc0e） |
| 1.4 | 缓存 | 同一个 PR 再推一次 | 第二次运行恢复 pnpm 与 Gradle 缓存（setup-node、setup-java 的日志写 `Cache restored`） | 未验证 |
| 1.5 | iOS 归档 | 在 Actions 页面手动运行 `mobile`（workflow_dispatch） | `iOS archive (direct, ad hoc signed)` 与 `(store, …)` 两个作业都在 `macos-26`、Xcode 26.6 上成功（`Check the pinned Xcode` 通过；`xcodebuild -version` 一行写进结果栏）；`Prebuild` 中 `pod install` 成功；权限检查同 2.10；手动运行不打包 IPA、不上传构件 | 未验证 |
| 1.6 | 最小权限 | 看任一作业「Set up job」里的「GITHUB_TOKEN Permissions」 | 只有 `Contents: read`；PR 运行中没有任何作业声明 `environment` | 未验证 |
| 1.7 | Maestro 冒烟测试（`e2e` 作业，p4-04 Task 13 的脚本） | 看 PR 运行中的 `Maestro smoke test (Android emulator)` | `Build a release APK signed with the debug key` 产出 `app-release.apk`；`Download and check the Maestro CLI` 下载 `cli-2.13.0` 的 `maestro.zip`，固定值为全零时给出 `::warning::The Maestro CLI is not pinned` 和一行 `<sha256>  maestro.zip`；KVM 开启后模拟器（API 35、x86_64、google_apis、en-US）启动；`e2e-hub.sh --run` 打印 `e2e hub ready`，流程跑完后服务端、采集端和工作目录都被清掉；`mobile/maestro/smoke.yaml` 全部步骤通过（选择器的风险见 `docs/verification/p4-app.md` 第 31 节） | 部分（2026-12-14，运行 49240680862）：`app-release.apk`（只含 x86_64）构建成功；Maestro zip 校验给出 `::warning::The Maestro CLI is not pinned`；模拟器启动、APK 安装，流程从启动到点「Sign in」都 `COMPLETED`，在等 `device-card-1` 时失败（卡片在屏幕下方，流程没有滚动）。已改为滚动查找，失败时打印屏幕内容（6c80d5d）；之后的运行因 Actions 额度用尽没有启动，未再验证 |
| 1.8 | 固定 Maestro 的哈希 | 1.7 第一次成功后，把打印的那一行与 Maestro 发布页上 `maestro.zip` 的哈希比较，按 `docs/maintainers/mobile.md`「The Maestro CLI of the smoke test」提交为 `mobile/maestro-cli.sha256`，再开一个 PR | 新 PR 的 `e2e` 作业打印 `the Maestro CLI in … match`，没有警告；把 zip 换成别的内容（例如改 `MAESTRO_VERSION`）时作业在解压前失败，报 `do not match` | 未验证 |

## 2. 发布集成（p4-04 Task 14b，决定 P4-a、P4-b、P4-r）

只能在真正的 `v*` 标签运行中核对（维护者事项）。建议先打一个预发布标签（例如 `v0.6.0-rc.1`），它同样构建 App，但不会成为 Latest。下面的「草稿」指 release-please 建的、尚未发布的 release。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 2.1 | 固定值为全零时跳过 | `mobile/release-cert.sha256` 仍是 64 个 0 时打标签 | `Mobile app / Release certificate pin` 给出 `::warning::Mobile app skipped`；`mobile` 的其他作业都是 skipped；`publish` 照常运行并发布；`SHA256SUMS` 只有 GoReleaser 的 30 行（v0.7.0 起，见 `release.yml` 的 `GORELEASER_SUMS`；v0.6.0 时为 28 行），有 OpenWrt 包时再加 openwrt- 行，release 上没有 `OmniViewPlus_` 文件 | 未验证 |
| 2.2 | 固定值格式错误 | 在一个 PR 里把固定值改成大写或少一位 | PR 的 `gate` 作业失败，报 `must hold one line` | 未验证 |
| 2.3 | 设置固定值后必需 | 按 `docs/maintainers/mobile.md` 设置密钥库机密和固定值，再打标签 | `check`、`Android release build (unsigned)`、`Sign the Android release (apksigner only)`、`iOS archive (direct, ad hoc signed)` 都运行；`check` 中的 `Jest` 步骤显示为 skipped（发布路径不重跑 Jest，由 PR 与 `main` 的运行把关），其余检查照常运行；任一失败时 `publish` 被跳过，release 保持草稿 | 未验证 |
| 2.4 | 不签名的 release 构建 | 看 `Android release build (unsigned)` | Gradle 接受 `signingConfig(null)`，产物是 `app-release-unsigned.apk`（p4-04 Task 0-1 报告的未验证项）；作业日志里没有任何 `OVP_ANDROID_KEY*` 机密 | 未验证 |
| 2.5 | 签名作业的隔离与构建工具的固定值（决定 P4-v，第一次发布时必做） | 看 `Sign the Android release` 的步骤列表与 `Check the build tools against their pinned hashes` 的输出 | 只有 checkout、下载构件、`sdkmanager` 安装 `build-tools;36.0.0`、构建工具的哈希检查、`zipalign`、`apksigner`、上传构件；没有 pnpm、npm、node、Gradle。`mobile/android-build-tools.sha256` 还是全零时，这一步给出 `::warning::The Android build tools are not pinned` 并打印四行 `<sha256>  apksigner`、`lib/apksigner.jar`、`zipalign`、`lib64/libc++.so`。**维护者在这次发布之后**：核对这四个哈希（例如与另一台机器上 sdkmanager 装的 36.0.0 比较），按 `docs/maintainers/mobile.md` 的「Pinning the build tools」把它们原样提交为 `mobile/android-build-tools.sha256`；之后的发布在签名前执行 `sha256sum -c`，不一致或缺文件就失败。把提交号写进结果栏 | 未验证 |
| 2.6 | 证书与固定值一致 | 看 `Verify the signature and the certificate` | `the APK is signed with the pinned certificate <固定值>`；`zipalign -c -P 16` 通过 | 未验证 |
| 2.7 | 证书不一致时失败 | 在一个测试仓库（或临时改固定值的预发布标签）上，用另一份密钥库签名 | 报 `not the pinned`，`publish` 被跳过，release 保持草稿 | 未验证 |
| 2.8 | 缺少密钥库机密时失败 | 固定值已设置、但环境 `release` 里没有 `OVP_ANDROID_KEYSTORE_BASE64` | `Align and sign` 报 `is not set in the environment "release"`，release 保持草稿（不会悄悄跳过 App） | 未验证 |
| 2.9 | 环境机密在被调用的工作流中可读 | 看 2.3 的运行 | `android-sign` 显示部署到环境 `release`，能读到四个 `OVP_ANDROID_*` 机密；`release.yml` 没有传任何机密（预检 D16） | 未验证 |
| 2.10 | iOS 归档与权限 | 看 iOS 作业的 `Sign ad hoc and check the entitlements` | `macos-26` 上 Xcode 26.6 归档成功（预检 D22）；`PlugIns/` 只有 `ExpoWidgetsTarget.appex`；App 与小组件扩展最后的权限都只有 `com.apple.security.application-groups`（`group.com.tsix2019.omniviewplus`），没有 `aps-environment` 和时效通知权限；`codesign --verify --deep --strict` 通过 | 未验证 |
| 2.11 | 预发布版本号 | 用 `v0.6.0-rc.1` 这样的标签 | APK 的 `versionName` 为 `0.6.0-rc.1`、`versionCode` 为 600；IPA 的 `CFBundleShortVersionString` 带 `-rc.1` 时 Xcode 是否接受、侧载工具是否接受，写进结果栏 | 未验证 |
| 2.12 | 并入 SHA256SUMS 与重签 | 看 `publish` | `SHA256SUMS` 为 GoReleaser 的 30 行、OpenWrt 行（如有）、最后两行 `OmniViewPlus_<版本>_android.apk` 与 `OmniViewPlus_<版本>_ios_unsigned.ipa`；`verify` 打印 `30 GoReleaser lines, N OpenWrt files and 2 mobile files`；`relsign verify` 通过 | 未验证 |
| 2.13 | 重跑 | 在 2.3 的运行中让 `publish` 之后的作业失败一次，再「Re-run failed jobs」 | `state` 输出 `published=true`，不修改已发布的 release | 未验证 |
| 2.14 | App 的检查更新 | 用发布出来的 APK 装上上一个版本，再在 App 里检查更新 | App 用内置公钥验证新的 `SHA256SUMS.sig`，找到 APK 行并通过 SHA-256 核对（与 `docs/verification/p4-app.md` 第 23 节一起做） | 未验证 |
| 2.15 | 安装与升级 | 在真机上装发布的 APK，再装下一个版本 | 直接覆盖升级，不需要卸载（证书相同） | 未验证 |
| 2.16 | 只重跑签名作业 | 在 2.3 的运行中让 `android-sign` 失败一次（例如暂时把 `OVP_ANDROID_KEY_ALIAS` 设错），改回后「Re-run failed jobs」 | 重跑的 `android-sign` 用同一个 `mobile-android-unsigned` 构件和 `android-release` 的输出；`publish` 拿到的 `needs.mobile.outputs.android` 是这次重跑的行，`ios` 的行仍是之前成功的那次；`sums` 与 `verify` 通过 | 未验证 |
| 2.17 | 作业输出没有被当作机密遮掉 | 看 `publish` 的「This run's mobile files」 | 打印两行 `<sha256>  OmniViewPlus_…`。如果 `android` 一行为空（日志里有 `Skip output 'line' since it may contain secret`），说明别名或密码是这行文字的一部分：按 `docs/maintainers/mobile.md` 换成更长的随机密码 | 未验证 |
