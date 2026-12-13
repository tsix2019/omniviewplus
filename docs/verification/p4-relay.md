# 第 4 期：推送中继的真实投递

推送中继 `ovp-relay`（`relay/`、`deploy/Dockerfile.relay`、`deploy/RELAY.md`）只在模拟的 APNs、FCM 和 Google OAuth 服务（`httptest`）上测试过，从来没有连接过真实的提供方（第 4 期规则：不连接真实的 APNs、FCM、Google OAuth）。v0.6.0 发布时项目不运行公共中继，内置的中继地址为空（用户决定 3、决定 P4-c），所以本清单要等维护者具备 Apple 开发者账号、Firebase 项目和一台服务器之后才能做。对应 p4-01 预检 B9 与第 4 期验收标准「App 被杀后 30 秒内收到推送」。

本机已经验证过的（不必重做）：镜像在断网（`docker build --network=none`）时能构建；容器以 uid 10001 运行，健康检查为 healthy；没有凭据时 `/healthz` 为 `{"providers":{"apns":false,"fcm":false},"status":"ok","version":"…"}`，日志有两行 `provider not configured`；P-384 密钥、不存在的密钥文件都让中继以固定文字退出；只配一个 P-256 测试密钥时 `apns` 为 `true`（这一步没有发出任何推送）。

编写时的代码：9a315c0 之后的 p4-01 Task 14（`phase-4`）
编写日期：2026-12-13

> **本清单中没有任何一项做过。** 由维护者逐项填写：「结果」列写日志中的关键行，或「通过」「不通过」「未验证」；不做的行写「未验证」和原因，不要留空。不要把推送令牌、密钥或服务账号文件的内容贴进本文件，日志里只引用 `token` 字段的 8 位标签。

## 1. 准备

| # | 步骤 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 1.1 | APNs 密钥 | 按 `deploy/RELAY.md`「取得凭据」在 Apple Developer 网站建一个启用 APNs 的密钥，记下 Key ID 和 Team ID；`.p8` 只放在中继服务器上 | 有 `.p8`、10 个字符的 Key ID 与 Team ID || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
| 1.2 | Firebase 项目 | 为 `com.tsix2019.omniviewplus` 建 Firebase 项目，生成服务账号 JSON；`google-services.json` 交给计划 4 的 App 构建 | 两个文件都有，且属于同一个项目 || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
| 1.3 | 部署 | 按 `RELAY.md`「运行」构建镜像并运行，密钥目录归 uid 10001、只读；前面放提供 HTTPS 的反向代理，代理地址填进 `RELAY_TRUSTED_PROXIES` | `curl https://<中继>/healthz` 的 `providers` 两项都是 `true`；日志没有 `provider not configured` || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
| 1.4 | 真机 App | 用同一套凭据构建的 App 装到一台 iPhone（需要付费账号的签名，含推送权限）和一台带 Google Play 服务的安卓手机，与一个测试服务端配对并允许通知 | 两台手机都出现在网页面板的手机设备列表中，有推送注册 || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |

## 2. 投递

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 2.1 | iOS 生产环境 | 测试服务端的 `app` 渠道指向中继（管理员填 `relay`），点「发送测试」 | iPhone 收到通知；中继日志一行 `push`，`provider` 为 `apns`，`result` 为 `ok` || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
| 2.2 | iOS 沙盒环境 | 用 Xcode 调试版（`env` 为 `sandbox`）重复 2.1 | 通知送达；请求发往 `api.sandbox.push.apple.com` || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
| 2.3 | 安卓 | 同 2.1，安卓手机 | 收到通知；`provider` 为 `fcm`，`result` 为 `ok`；严重告警走 `ovp_critical` 通知渠道 || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
| 2.4 | App 被杀后 | 两台手机都把 App 从后台划掉，触发一条告警 | 30 秒内收到推送（第 4 期验收标准） || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
| 2.5 | 令牌失效 | 卸载 App 后再触发告警（APNs 可能要过一段时间才回 410） | 中继回 `invalid_token`，日志 `reason` 为 `Unregistered`/`UNREGISTERED`；服务端清空那台手机的推送注册 || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
| 2.6 | 提供方令牌刷新 | 中继连续运行超过 1 小时，期间每 10 分钟发一条 | 一直是 `ok`，没有 `ExpiredProviderToken`；FCM 没有 `oauth_token` 错误 || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |

## 3. 配置错误不删令牌（决定 P4-k）

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 3.1 | APNs 主题写错 | 把 `APNS_TOPIC` 改成别的包名，重启中继，发送测试 | 结果为 `provider_error`，日志 `reason` 为 `DeviceTokenNotForTopic`；服务端**保留**手机的推送注册；改回后推送恢复 || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
| 3.2 | 别的 Firebase 项目 | 换成另一个 Firebase 项目的服务账号，重启，发送测试 | `provider_error`，`reason` 为 `SENDER_ID_MISMATCH`；推送注册保留；改回后恢复 || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |

## 4. 日志、限流与代理

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 4.1 | 日志不含内容 | 在中继日志里搜测试告警的标题、正文、设备名和推送令牌的前 12 个字符 | 一处也没有；只有 8 位的 `token` 标签 || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
| 4.2 | 来源地址 | 经反向代理，从同一个客户端地址在一分钟内发超过 600 条消息（可以用格式不合格的令牌，例如 APNs 令牌 `zz`：它们照样扣来源地址的额度，但不会发往提供方） | 第 601 条起为 `rate_limited`，日志里这些消息不逐条记录，最多每秒一行 `push_limited`；从另一个地址发送不受影响 || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
| 4.3 | 伪造 `X-Forwarded-For` | 从外部带 `X-Forwarded-For: 1.2.3.4` 请求 | 中继按代理追加的真实地址计数，不按 `1.2.3.4` || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
| 4.4 | 请求级限流 | 若按 `RELAY.md` 的建议在代理上配了 `limit_req`，发一串坏 JSON 请求 | 代理在中继之前回 429 或 503 || 未验证（v0.6.0 没有 Apple 开发者账号、Firebase 项目和中继，用户决定 3） |
