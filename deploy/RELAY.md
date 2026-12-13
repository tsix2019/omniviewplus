# OmniViewPlus 推送中继 / Push relay

[中文](#中文) · [English](#english)

## 中文

### 它是什么

iOS 的推送只能由持有 App 推送密钥的服务发往 APNs，安卓的推送只能由 App 所属 Firebase 项目的服务账号发往 FCM。自托管的 OmniViewPlus 服务端不能各自持有这些凭据，所以推送要经过一个推送中继 `ovp-relay`：服务端的 `app` 通知渠道把告警整理成最小的推送消息发给中继，中继再转发给 APNs（iOS）和 FCM（安卓）。

**v0.6.0 的现状：**

- 项目不运行公共中继。发布版内置的中继地址为空，所以 `app` 渠道默认不可用（保存时提示 `push relay is not configured`），请改用 ntfy、Bark 等自托管渠道。
- 中继的代码、镜像定义和本文都齐全，但**真实的 APNs、FCM 投递未验证**：只在模拟的 APNs、FCM 服务上测试过。维护者的实测步骤见 [`docs/verification/p4-relay.md`](../docs/verification/p4-relay.md)。
- 推送令牌与签发它的 App 绑定（见下文「自己部署一套」），所以自建中继只能给用你自己的凭据构建的 App 推送。

中继不保存任何东西：不落盘，不写数据库。

### 接口

- `POST /v1/push`：`{"messages":[{"provider","token","env","title","body","severity","data","collapse_key"}]}`，每次 1–100 条，请求体不超过 256KiB；返回 `{"results":[{"ok":true} | {"ok":false,"error":"invalid_token"|"rate_limited"|"provider_error"}]}`，与 `messages` 一一对应。请求体不合格回 400 `bad_request`，超过 256KiB 回 413 `too_large`。
- 时限：中继投递一个请求里的消息最多用 15 秒（`relay` 包的 `DefaultSendTimeout`），服务端每个请求最多等 20 秒（`hub/notify` 的 `appPostTimeout`），一次发送总共最多 2 分钟。服务端等得比中继久，所以不会在中继还在投递时放弃、再重试，让已经收到的手机又收一次；剩下的时间不够等完一个请求时，服务端不再发出它。改动任何一边时，服务端的时限都要保持大于中继的。服务端把 400 和 413 当作永久失败、不重试：同一个请求中继会再拒绝一次（只会发生在比服务端更旧或更严的中继上）。
- `GET /healthz`：`{"status":"ok","version":"…","providers":{"apns":true,"fcm":false}}`。匿名请求也能看到版本号和配置了哪些提供方（代码本来就是公开的）。

三种错误的含义：

| 结果 | 含义 | 服务端的处理 |
|---|---|---|
| `invalid_token` | 这个推送令牌再也不能用：格式不对，或提供方明确说它失效（APNs 的 `BadDeviceToken`、`Unregistered`、`ExpiredToken` 或任何 410；FCM 的 `UNREGISTERED`） | 清空那台手机的推送注册 |
| `rate_limited` | 被中继限流，或提供方要求放慢（APNs `TooManyRequests`，FCM `QUOTA_EXCEEDED`） | 记为失败；整批消息没有一台手机送达时，渠道才重试（有一台送达就不重试失败的那些） |
| `provider_error` | 其他一切：提供方没有配置、提供方报错、网络失败 | 记为失败；整批消息没有一台手机送达时，渠道才重试（有一台送达就不重试失败的那些）；**令牌保留** |

**配置错误显示为 `provider_error`（决定 P4-k）。** APNs 的 `DeviceTokenNotForTopic`（中继的 `APNS_TOPIC` 或团队与 App 不符）和 FCM 的 `SENDER_ID_MISMATCH`（服务账号属于另一个 Firebase 项目）对**每一个**令牌都会出现。它们说明中继配错了，而不是令牌失效；如果当作 `invalid_token`，一次配置失误就会让所有服务端删掉所有手机的推送令牌。所以它们回 `provider_error`，令牌保留，改好配置后推送自动恢复。看到大量 `provider_error` 时，先查日志里的 `reason`。

### 日志

日志为 JSON，写到标准错误：

- 启动时：缺少的提供方各一行 `provider not configured`，然后一行 `listening`（地址、版本、可信代理的个数）。不记录密钥文件的路径和内容。
- 每条通过了来源地址限流的消息一行 `push`：`provider`（`apns`/`fcm`）、`result`、`token`（推送令牌 SHA-256 的前 8 位十六进制）、提供方的 HTTP 状态和错误码 `reason`（只保留字母、数字和下划线，其他写成 `other`）。
- 被来源地址限流拒绝的消息不逐条记录，而是计数：最多每秒一行 `push_limited`（`reason=address`，`count` 为上一行以来被拒的条数），不含地址和令牌。这样匿名客户端无法让中继写出无限多的日志。
- **不记录标题、正文、`data`、`collapse_key`、推送令牌本身和来源地址。** 唯一的例外是程序缺陷：处理请求的协程崩溃时，Go 的 `net/http` 会自己写一行带来源地址和崩溃值的报告。

### 限流与它的代价

- 每个推送令牌每分钟 30 条，每个来源地址每分钟 600 条（IPv6 按 /64 合并）。内存令牌桶，重启清零。每条消息先扣来源地址的额度（格式不合格的消息也扣），再校验，再扣令牌的额度。
- **两张限流表各最多 10,000 个键，表满时拒绝新键（fail closed）**：新的地址或令牌得到 `rate_limited`，已经在表里的照常工作。桶回满后就从表中删除（每分钟清理一次；表满时最多每秒再清理一次）。
- 代价：能控制大量来源地址（IPv4 地址或 IPv6 /64）并持续发送的攻击者，可以一直占满地址表，期间新来的服务端都会被限流；攻击停止后，被耗尽的桶最多约一分钟回满并被删除，随即恢复。另外，限流按消息计，不按请求计：格式错误的请求（坏 JSON、0 条或超过 100 条消息）直接回 400，不受限流，每个仍要读最多 256KiB。
- 建议：公开部署时在中继前面放一个反向代理，按请求限流并限制请求体（例如 nginx 的 `limit_req` 和 `client_max_body_size 256k`），或者放在带防护的入口后面。

### 来源地址与 `X-Forwarded-For`

- 不设 `RELAY_TRUSTED_PROXIES` 时，来源地址就是 TCP 连接的对端地址，`X-Forwarded-For` 一律忽略。
- 设了之后，只有对端地址在列表里时才看 `X-Forwarded-For`：把所有同名请求头按顺序拼起来，从右往左跳过可信代理，取第一个不在列表里的地址；遇到不是 IP 地址的项就停下，用最后一个可信代理的地址。
- 只列你自己控制的代理。列得太宽（例如 `0.0.0.0/0`），任何客户端都能在 `X-Forwarded-For` 里随便填地址，绕过按地址的限流。代理要把对端地址**追加**到 `X-Forwarded-For`（nginx 的 `$proxy_add_x_forwarded_for`，Caddy 默认如此），不能原样转发客户端的值。

### 剩余风险（决定 P4-d）

中继不鉴权、不保存状态，只靠限流防滥用。因此：**任何拿到某台手机推送令牌的人，都能通过中继给那台手机发通知**，每分钟最多 30 条。持有令牌的有：手机配对过的服务端（它的管理员能读数据库），以及服务端 `app` 渠道指向的中继的运营者。缓解措施：

- 只有服务端的**管理员**能给 `app` 渠道填自定义中继地址（`relay`），操作员不能把手机的推送令牌引到自己的服务器。
- App 把推送内容当纯文本显示，不打开其中的任何链接。
- 中继只能把通知发给装了对应 App 并允许通知的设备，限流限制频率。

剩下的风险是：服务端的管理员或自定义中继的运营者，可以用 OmniViewPlus App 的名义给这些手机发任意文字的通知。

### 配置（环境变量）

| 变量 | 说明 |
|---|---|
| `RELAY_LISTEN` | 监听地址，默认 `:8080` |
| `APNS_KEY_FILE` | APNs 鉴权密钥 `.p8` 文件路径（PKCS #8 的 P-256 私钥） |
| `APNS_KEY_ID` | 该密钥的 Key ID（10 个字符） |
| `APNS_TEAM_ID` | Apple 开发者团队 ID（10 个字符） |
| `APNS_TOPIC` | App 的包名，默认 `com.tsix2019.omniviewplus` |
| `FCM_SERVICE_ACCOUNT_FILE` | Firebase 项目服务账号的 JSON 密钥文件路径 |
| `RELAY_TRUSTED_PROXIES` | 可选。逗号分隔的反向代理地址或网段（见上文） |

- APNs 的三个变量要么都设、要么都不设；只设一部分时拒绝启动。缺少某一提供方的配置时，该提供方的消息返回 `provider_error`，另一提供方照常工作。
- 密钥文件在启动时读取并校验。文件不存在、读不了、不是 P-256 的 PKCS #8 私钥、不是服务账号文件时，中继以固定的错误文字退出（只写变量名和原因，不写路径和文件内容），例如 `ovp-relay: relay: APNS_KEY_FILE: the APNs key must be a P-256 EC key`。

### 取得凭据

- **APNs**（需要付费的 Apple 开发者账号）：在 Apple Developer 网站的 Certificates, Identifiers & Profiles → Keys 中新建一个启用了 Apple Push Notifications service 的密钥，下载 `.p8` 文件（只能下载一次）并记下 Key ID；Team ID 在账号的 Membership 页面。参考 <https://developer.apple.com/documentation/usernotifications/establishing-a-token-based-connection-to-apns>。
- **FCM**（免费）：在 Firebase 控制台为安卓包名 `com.tsix2019.omniviewplus` 建项目，在「项目设置 → 服务账号」生成新的私钥（JSON 文件）。参考 <https://firebase.google.com/docs/cloud-messaging/send/v1-api>。

密钥只放在运行中继的机器上，不要提交到任何仓库。

### 运行

镜像从源码构建，发布流程不构建也不推送中继镜像。在仓库根目录：

```sh
docker build -f deploy/Dockerfile.relay --build-arg VERSION=0.6.0 -t ovp-relay .
# 镜像以 uid 10001 运行：密钥文件只给它读。整段在一个 root shell 里执行，先改文件再改目录
# （通配符由 root shell 展开；目录改成 0500 后普通用户的 shell 已经列不出它）
sudo sh -c 'chown -R 10001:10001 /etc/ovp-relay && chmod 0400 /etc/ovp-relay/* && chmod 0500 /etc/ovp-relay'
docker run -d --name ovp-relay --restart unless-stopped -p 127.0.0.1:8080:8080 \
  -v /etc/ovp-relay:/secrets:ro \
  -e APNS_KEY_FILE=/secrets/AuthKey.p8 -e APNS_KEY_ID=ABCDE12345 -e APNS_TEAM_ID=FGHIJ67890 \
  -e FCM_SERVICE_ACCOUNT_FILE=/secrets/service-account.json \
  -e RELAY_TRUSTED_PROXIES=172.17.0.1 \
  ovp-relay
```

- 例子里的 `172.17.0.1` 是 Docker 默认网桥的网关：宿主机上的反向代理连 `127.0.0.1:8080` 时，中继看到的对端就是它。按你的网络改。
- 镜像的两个基础镜像按摘要固定，构建过程不联网下载任何东西（不用模块代理，不装软件包）。镜像以非 root 用户运行，监听 8080，自带健康检查（请求 `/healthz`；改了 `RELAY_LISTEN` 要同时改健康检查）。固定的摘要不会自动更新：每次 Go 发布安全更新后，把 `Dockerfile.relay` 里 `golang:1.26` 的摘要换成新的再重新构建（中继的 TLS 和 HTTP/2 都来自 Go 标准库）；`alpine:3` 同理。
- 也可以 `go build ./relay/cmd/ovp-relay` 直接运行二进制；`ovp-relay version` 打印版本。收到 SIGINT/SIGTERM 后 10 秒内优雅退出。
- 中继本身只说 HTTP，**对外必须由反向代理提供 HTTPS**（例如 Caddy、nginx），并把代理地址填进 `RELAY_TRUSTED_PROXIES`。

### 让服务端用上它

- 发布版内置地址：v0.6.0 不设置，内置地址为空。将来维护者运行中继时，在 GitHub Environment `release` 的 Variables 里设 `OVP_PUSH_RELAY_URL`（例如 `https://relay.example.com`；它是 environment `release` 的变量，不是仓库变量）。**不要**另建同名的仓库变量或组织变量：工作流里的 `${{ vars.OVP_PUSH_RELAY_URL }}` 在环境里没有这个变量时会退回到仓库或组织的同名变量，那个地址就会悄悄编进 `ovp-hub`。发布工作流只注入 `ovp-hub`，从不注入采集端 `ovp-agent`。要在打标签之前设好，草稿到发布之间不要改：重新运行会构建出与已签名的校验和不同的服务端。本地构建可用 `OVP_PUSH_RELAY_URL=https://relay.example.com sh scripts/build.sh`（同样只进 `ovp-hub`）。清单见 `docs/maintainers/release-secrets.md`。
- 单个渠道指定：服务端的管理员在网页面板新建 `app` 渠道时，在中继地址（`relay`）里填 `http(s)://host[:port][/path]` 形式的地址，不能带用户名、密码、查询串或片段。请用 `https://`：`http://` 也能保存，但告警内容会以明文传给中继。这个地址在接口响应里不打码，不要在里面放凭据。
- 内置地址为空、渠道里也没填时，`app` 渠道无法保存（提示 `push relay is not configured`），请改用 ntfy、Bark 等渠道。

### 没有 Apple 开发者账号时

- 免费签名不含推送权限，所以侧载的 iOS App 没有原生推送；没有可用中继时 App 隐藏推送入口，请用 Bark 或 ntfy。中继此时只配置 FCM 即可。
- 安卓推送需要 Firebase 项目的 `google-services.json`（打包进 App）与服务账号（交给中继）。没有时安卓 App 不含 FCM，推送入口隐藏。

### 自己部署一套

代码开源，任何人都可以部署自己的中继，但推送令牌与 App 的签名和 Firebase 项目绑定：你需要用自己的 Apple/Google 凭据、自己的包名（同时修改 `APNS_TOPIC`）和自己的 `google-services.json` 构建 App，再让服务端指向你的中继。用了别人的凭据时，提供方会对每个令牌回 `DeviceTokenNotForTopic` 或 `SENDER_ID_MISMATCH`，中继回 `provider_error`（见上文 P4-k）。

## English

### What it is

iOS pushes can only be sent to APNs by whoever holds the app's push key, and Android pushes only to FCM by a service account of the app's Firebase project. Self-hosted OmniViewPlus hubs cannot each hold these credentials, so pushes go through a push relay, `ovp-relay`: the hub's `app` notification channel turns an alert into a minimal push message for the relay, and the relay forwards it to APNs (iOS) and FCM (Android).

**Status in v0.6.0:**

- The project does not run a public relay. Releases have an empty built-in relay address, so the `app` channel is unavailable by default (saving it fails with `push relay is not configured`); use a self-hosted channel such as ntfy or Bark instead.
- The relay's code, image definition and this guide are complete, but **real APNs and FCM delivery is not verified**: it has only been tested against simulated APNs and FCM services. The maintainer's checklist is [`docs/verification/p4-relay.md`](../docs/verification/p4-relay.md).
- Push tokens are bound to the app that issued them (see "Running your own"), so a relay of your own can only push to an app built with your own credentials.

The relay keeps nothing: no disk, no database.

### API

- `POST /v1/push`: `{"messages":[{"provider","token","env","title","body","severity","data","collapse_key"}]}`, 1 to 100 messages and at most 256 KiB per request. Answers `{"results":[{"ok":true} | {"ok":false,"error":"invalid_token"|"rate_limited"|"provider_error"}]}` in request order. A malformed body gets 400 `bad_request`, one over 256 KiB gets 413 `too_large`.
- Time limits: the relay spends at most 15 s delivering the messages of one request (`DefaultSendTimeout` in package `relay`); the hub waits up to 20 s for each request (`appPostTimeout` in `hub/notify`) and up to 2 minutes for one send in all. The hub waits longer than the relay, so it never gives up while the relay is still delivering and then retries, which would push to the phones already reached a second time; when too little time is left to wait out a request, the hub does not send it. Whichever side changes, keep the hub's limit above the relay's. The hub treats 400 and 413 as permanent and does not retry them: the relay would refuse the same request again (this happens only with a relay older or stricter than the hub).
- `GET /healthz`: `{"status":"ok","version":"…","providers":{"apns":true,"fcm":false}}`. Anonymous callers see the version and which providers are configured (the code is public anyway).

What the three errors mean:

| Result | Meaning | What the hub does |
|---|---|---|
| `invalid_token` | The push token will never work again: it is malformed, or the provider said it is dead (APNs `BadDeviceToken`, `Unregistered`, `ExpiredToken` or any 410; FCM `UNREGISTERED`) | Clears that phone's push registration |
| `rate_limited` | The relay's rate limit, or the provider asked to slow down (APNs `TooManyRequests`, FCM `QUOTA_EXCEEDED`) | Counts a failure; the channel retries only when no phone in the batch was reached (if one was, the failed ones are not retried) |
| `provider_error` | Everything else: provider not configured, a provider error, a network failure | Counts a failure; the channel retries only when no phone in the batch was reached (if one was, the failed ones are not retried); **the token is kept** |

**A misconfiguration shows as `provider_error` (decision P4-k).** APNs `DeviceTokenNotForTopic` (the relay's `APNS_TOPIC` or team does not match the app) and FCM `SENDER_ID_MISMATCH` (the service account belongs to another Firebase project) come back for **every** token. They mean the relay is misconfigured, not that the token is dead. Treated as `invalid_token`, one configuration mistake would make every hub delete every phone's push token. So they answer `provider_error`, the tokens are kept, and pushes resume once the configuration is fixed. When you see many `provider_error` results, look at `reason` in the log first.

### Logs

Logs are JSON, written to standard error:

- At startup: one `provider not configured` line per missing provider, then one `listening` line (address, version, number of trusted proxies). Key file paths and contents are never logged.
- One `push` line per message that passed the address limit: `provider` (`apns`/`fcm`), `result`, `token` (the first 8 hex digits of the SHA-256 of the push token), the provider's HTTP status and error code `reason` (letters, digits and underscores only; anything else is logged as `other`).
- Messages refused by the address limit are counted, not logged one by one: at most one `push_limited` line per second (`reason=address`, `count` = messages refused since the previous line), with no address and no token. So an anonymous client cannot make the relay write unbounded logs.
- **Titles, bodies, `data`, `collapse_key`, the push token itself and client addresses are not logged.** The one exception is a bug: if a request's handler crashes, Go's `net/http` writes its own report, which names the client address and the crash value.

### Rate limits and their cost

- 30 messages per minute per push token and 600 per minute per client address (IPv6 per /64). In-memory token buckets, reset on restart. Each message first spends the address budget (malformed messages too), is then validated, then spends the token budget.
- **Each of the two limiter tables holds at most 10,000 keys and refuses new keys when full (fail closed):** a new address or token gets `rate_limited`, keys already in the table keep working. A bucket that has refilled is dropped from the table (a sweep every minute, and at most once a second while the table is full).
- The cost: an attacker who controls many client addresses (IPv4 addresses or IPv6 /64s) and keeps sending can hold the address table full, and hubs arriving meanwhile are rate limited; after the flood stops, drained buckets refill and are dropped within about a minute, and it recovers. Also, the limits count messages, not requests: a malformed request (bad JSON, 0 or more than 100 messages) gets 400 without touching a limit, and each one is still read up to 256 KiB.
- Advice: for a public deployment, put a reverse proxy in front that limits requests and request bodies (for example nginx `limit_req` and `client_max_body_size 256k`), or run the relay behind a protected entry point.

### Client addresses and `X-Forwarded-For`

- Without `RELAY_TRUSTED_PROXIES` the client address is the TCP peer, and `X-Forwarded-For` is ignored.
- With it, `X-Forwarded-For` is read only when the peer is in the list. All lines of the header are joined in order; walking from the right, trusted proxies are skipped and the first address not in the list is the client. An entry that is not an IP address stops the walk, and the last trusted proxy's address is used.
- List only proxies you control. A list that is too wide (`0.0.0.0/0`, say) lets any client write any address into `X-Forwarded-For` and dodge the per-address limit. The proxy must **append** the peer address to `X-Forwarded-For` (nginx `$proxy_add_x_forwarded_for`; Caddy does by default), not pass the client's value through as is.

### Residual risk (decision P4-d)

The relay does not authenticate callers and keeps no state; rate limits are its only protection. So **anyone who holds a phone's push token can send that phone notifications through the relay**, at most 30 a minute. The holders are the hubs the phone is paired with (whose administrators can read the database) and the operator of the relay a hub's `app` channel points at. Mitigations:

- Only a hub **administrator** can enter a custom relay address (`relay`) on an `app` channel, so an operator cannot route the phones' push tokens to a server of their own.
- The app shows push content as plain text and opens no link in it.
- The relay can only reach devices that installed the matching app and allowed notifications, and the rate limits bound the frequency.

What remains: a hub administrator, or the operator of a custom relay, can send those phones notifications with any text in the OmniViewPlus app's name.

### Configuration (environment)

| Variable | Meaning |
|---|---|
| `RELAY_LISTEN` | Listen address, default `:8080` |
| `APNS_KEY_FILE` | Path of the APNs authentication key (`.p8`, a PKCS #8 P-256 private key) |
| `APNS_KEY_ID` | Its Key ID (10 characters) |
| `APNS_TEAM_ID` | Apple developer Team ID (10 characters) |
| `APNS_TOPIC` | App bundle id, default `com.tsix2019.omniviewplus` |
| `FCM_SERVICE_ACCOUNT_FILE` | Path of the Firebase service account JSON key |
| `RELAY_TRUSTED_PROXIES` | Optional. Comma-separated reverse proxy addresses or CIDRs (see above) |

- Set all three APNs variables or none; with only some the relay refuses to start. A provider without credentials answers `provider_error`; the other keeps working.
- The key files are read and checked at startup. A file that is missing, unreadable, not a P-256 PKCS #8 private key or not a service account file stops the relay with a fixed text (the variable and the reason, never the path or the file's contents), for example `ovp-relay: relay: APNS_KEY_FILE: the APNs key must be a P-256 EC key`.

### Credentials

- **APNs** (paid Apple Developer account): in Certificates, Identifiers & Profiles → Keys, create a key with Apple Push Notifications service enabled, download the `.p8` (only once) and note its Key ID; the Team ID is on the Membership page. See <https://developer.apple.com/documentation/usernotifications/establishing-a-token-based-connection-to-apns>.
- **FCM** (free): create a Firebase project for the Android package `com.tsix2019.omniviewplus` and generate a new private key (a JSON file) under Project settings → Service accounts. See <https://firebase.google.com/docs/cloud-messaging/send/v1-api>.

Keep the keys on the relay's machine only; never commit them to any repository.

### Running

The image is built from source; the release workflow neither builds nor pushes a relay image. From the repository root:

```sh
docker build -f deploy/Dockerfile.relay --build-arg VERSION=0.6.0 -t ovp-relay .
# The image runs as uid 10001: make the key files readable by it only. Run it all in one root
# shell, files before the directory (root expands the glob; once the directory is 0500 a
# non-root shell can no longer list it)
sudo sh -c 'chown -R 10001:10001 /etc/ovp-relay && chmod 0400 /etc/ovp-relay/* && chmod 0500 /etc/ovp-relay'
docker run -d --name ovp-relay --restart unless-stopped -p 127.0.0.1:8080:8080 \
  -v /etc/ovp-relay:/secrets:ro \
  -e APNS_KEY_FILE=/secrets/AuthKey.p8 -e APNS_KEY_ID=ABCDE12345 -e APNS_TEAM_ID=FGHIJ67890 \
  -e FCM_SERVICE_ACCOUNT_FILE=/secrets/service-account.json \
  -e RELAY_TRUSTED_PROXIES=172.17.0.1 \
  ovp-relay
```

- `172.17.0.1` in the example is the gateway of Docker's default bridge: when a reverse proxy on the host connects to `127.0.0.1:8080`, that is the peer the relay sees. Adjust it to your network.
- Both base images are pinned by digest, and the build downloads nothing (no module proxy, no packages). The image runs as a non-root user, listens on 8080 and has a health check (it requests `/healthz`; change the health check too if you change `RELAY_LISTEN`). The pinned digests are never updated automatically: after each Go security release, put the new `golang:1.26` digest into `Dockerfile.relay` and rebuild (the relay's TLS and HTTP/2 come from the Go standard library); the same goes for `alpine:3`.
- Or `go build ./relay/cmd/ovp-relay` and run the binary; `ovp-relay version` prints the version. On SIGINT or SIGTERM it stops gracefully within 10 seconds.
- The relay speaks plain HTTP: **put it behind a reverse proxy that terminates HTTPS** (Caddy, nginx, …) and list the proxy in `RELAY_TRUSTED_PROXIES`.

### Pointing hubs at it

- Built-in address: v0.6.0 does not set one, so it is empty. If the maintainers run a relay later, they set `OVP_PUSH_RELAY_URL` (e.g. `https://relay.example.com`) under Variables of the GitHub Environment `release`: a variable of environment `release`, not a repository variable. **Do not** define a repository or organization variable with this name: when the environment has none, the workflow's `${{ vars.OVP_PUSH_RELAY_URL }}` falls back to a repository or organization variable of the same name, which would silently build that address into `ovp-hub`. The release workflow injects it into `ovp-hub` only, never into the agent `ovp-agent`. Set it before tagging and do not change it between the draft and the publish: a re-run would build a hub that differs from the signed checksums. Local builds: `OVP_PUSH_RELAY_URL=https://relay.example.com sh scripts/build.sh` (again injected into `ovp-hub` only). The inventory is `docs/maintainers/release-secrets.md`.
- Per channel: a hub administrator enters an `http(s)://host[:port][/path]` address as the relay (`relay`) when creating an `app` channel in the web panel; it may not carry a user name, password, query or fragment. Use `https://`: `http://` is accepted, but then the alert text reaches the relay unencrypted. The address is not masked in API responses, so never put credentials in it.
- With neither, the `app` channel cannot be saved (`push relay is not configured`); use ntfy, Bark or another channel instead.

### Without an Apple developer account

- Free signing has no push entitlement, so a sideloaded iOS app gets no native push; without a usable relay the app hides its push settings, so use Bark or ntfy. Configure the relay with FCM only.
- Android push needs a Firebase project: `google-services.json` in the app and the service account in the relay. Without them the Android app has no FCM and hides its push settings.

### Running your own

The code is open source and anyone can run a relay, but push tokens are bound to the app's signing identity and Firebase project: build the app with your own Apple/Google credentials, your own bundle id (and `APNS_TOPIC`) and your own `google-services.json`, then point your hub at your relay. With someone else's credentials the providers answer `DeviceTokenNotForTopic` or `SENDER_ID_MISMATCH` for every token, and the relay answers `provider_error` (P4-k above).
