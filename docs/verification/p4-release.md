# 第 4 期：手机 App 的 CI 与发布流水线

`.github/workflows/mobile.yml`（以及 p4-04 Task 14b 起 `release.yml` 中的手机部分）**一次都没有运行过**：不推送、不打标签（第 4 期规则），本机也不做原生构建（用户决定 2）。本机只做了静态检查：actionlint（Docker 镜像 `rhysd/actionlint` 1.7.12）、`scripts/check-action-pins.sh`、shellcheck 0.12.0（Docker），以及用假的 `gh`、`relsign` 运行的脚本测试（`scripts/test-release-publish.sh`、`scripts/test-release-helpers.sh`，Git Bash 和 Docker 中的 dash）。

本清单列出只有 GitHub Actions 真正运行时才能确认的项。由维护者在第一次运行后逐项填写：「结果」列写运行链接与关键日志行，或「通过」「不通过」；不做的行写「未验证」和原因，不要留空。不要把密钥库、密码或签名私钥的任何内容贴进本文件。

编写时的代码：p4-04 Task 14（`phase-4`）
编写日期：2026-12-14

## 1. PR 检查（p4-04 Task 14a）

在一个只改了 `mobile/` 下某个文件的拉取请求上看 `mobile` 工作流。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 1.1 | 触发范围 | 开一个只改 `mobile/README` 之类文件的 PR；再开一个只改 `internal/semver/testdata/vectors.json` 的 PR | 两个 PR 都启动 `mobile`；只改 `hub/` 的 PR 不启动 | 未验证 |
| 1.2 | `check` 作业 | 看日志 | 先装 `web/`、再装 `mobile/`（都是 `--frozen-lockfile`）；`typecheck`、`lint`、`test --ci`、`test:scripts`、`check:api`、`check:meta`、`check:manifest` 全部通过；`check:manifest` 打印 `ok store`、`ok direct` 与两行 `ok ios` | 未验证 |
| 1.3 | 安卓 debug 构建 | 看 `Android debug build (direct)` 与 `(store)` | `expo prebuild` 与 `./gradlew assembleDebug` 成功。JDK 17 是否够用（第 4 期计划 4 预检 D12）以 Gradle 是否报 JDK 版本错误为准；报错时把版本号写进结果栏 | 未验证 |
| 1.4 | 缓存 | 同一个 PR 再推一次 | 第二次运行恢复 pnpm 与 Gradle 缓存（setup-node、setup-java 的日志写 `Cache restored`） | 未验证 |
| 1.5 | iOS 归档 | 在 Actions 页面手动运行 `mobile`（workflow_dispatch） | `iOS archive without signing` 在 `macos-26`、Xcode 26.6 上成功（`xcodebuild -version` 一行写进结果栏）；`Prebuild` 中 `pod install` 成功 | 未验证 |
| 1.6 | 最小权限 | 看任一作业「Set up job」里的「GITHUB_TOKEN Permissions」 | 只有 `Contents: read`；PR 运行中没有任何作业声明 `environment` | 未验证 |
