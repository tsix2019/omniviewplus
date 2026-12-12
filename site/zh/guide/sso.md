# 单点登录（OIDC）

用户可以通过 OpenID Connect 身份提供方登录，例如 Keycloak 或 Authentik。服务端使用带 PKCE、`state` 和 `nonce` 的授权码流程，作为持有客户端密钥的机密客户端。

在面板中：

- 管理员在**设置 → 系统**的**单点登录（OIDC）**卡片中配置。卡片显示需要在提供方登记的回调地址（设置 `public_url` 之后），在你更改签发者或删除密钥之前一直沿用已保存的客户端密钥，可以把声明值映射到角色，并列出限制密码登录之前需要确认的事项。同样的设置也可以通过 [REST API](#settings) 修改。
- 启用单点登录后，登录页显示**使用单点登录**按钮（或 `button_label` 的文字）。它会保留用户原本要打开的页面（`?redirect=`），并用用户的语言说明 `oidc_error`。限制只允许管理员使用密码登录时，密码表单收在**管理员登录**里。
- 每个用户在**账户**页的**单点登录**卡片中绑定和解绑身份。绑定需要输入密码；开启两步验证时还需要验证码（也可以用恢复码）。[失效的绑定](#changing-the-issuer)也可以在这里用**删除旧绑定**删除。

## 前提 {#requirements}

- 必须已设置 `public_url`（`OVP_PUBLIC_URL`）；没有它就不能开启单点登录，已保存的配置也不生效。在身份提供方登记回调地址 `<public_url>/api/v1/auth/oidc/callback`。服务端只用 `public_url` 拼出这个地址，从不使用请求到达的地址，提供方必须与它完全一致。
- 在提供方新建一个使用授权码流程的机密客户端，记下客户端 ID 和客户端密钥。
- 签发者地址必须与提供方公布的完全一致：对照 `<issuer>/.well-known/openid-configuration` 中的 `issuer` 字段。多一个结尾斜杠或大小写不同，都算另一个签发者。
- 签发者必须使用 `https`。只有 `localhost`、`127.0.0.0/8` 和 `::1` 可以用明文 `http`，供同一台机器上的提供方使用。其他机器上的提供方需要 TLS，例如经过反向代理。签发者地址不能包含用户名密码、查询串、片段或空格。

服务端自己去获取提供方的发现文档、签名密钥（JWKS）和令牌：

- 发现文档中的授权、令牌和 JWKS 地址必须使用 `https`。只有地址本身和签发者都在回环地址上时，才接受明文 `http`。
- 服务端不跟随重定向，拒绝超过 1 MiB 的响应，最多等待 10 秒，并拒绝云元数据地址（`169.254.0.0/16`、`fd00:ec2::/64`）。
- 发现文档会一直保留，直到再次保存设置或服务端重启。提供方更换了这些地址时，请再保存一次设置。发现失败后 30 秒内不再重试，所以提供方故障期间登录会立即失败。
- 服务端使用 `HTTPS_PROXY`、`HTTP_PROXY` 和 `NO_PROXY` 指定的代理。经过代理时，对云元数据地址的拒绝只覆盖以 IP 字面量写出的地址，因为主机名由代理解析。如有需要，请在代理上加以限制。

## 设置 {#settings}

`GET /api/v1/system/oidc` 和 `PUT /api/v1/system/oidc`（管理员）。`PUT` 要发送全部字段：

| 字段 | 默认值 | 含义 |
|---|---|---|
| `enabled` | `false` | 是否提供单点登录。需要 `public_url`、`issuer`、`client_id` 和 `client_secret` |
| `issuer` | 空 | 提供方的签发者地址，见[前提](#requirements) |
| `client_id` | 空 | 在提供方的客户端 ID |
| `client_secret` | 空 | 客户端密钥，见[客户端密钥](#client-secret) |
| `scopes` | `openid profile email` | 以空格分隔的范围，必须包含 `openid` |
| `button_label` | 空 | 登录按钮上的文字，最多 64 个字符。为空时使用面板的默认文字 |
| `auto_create` | `false` | 为没有绑定用户的身份新建用户，见[自动创建用户](#auto-create) |
| `default_role` | `viewer` | `viewer`、`operator` 或 `none`，见[角色](#roles) |
| `role_claim` | 空 | 从哪个声明读取角色或组，例如 `groups`，或点路径 `realm_access.roles`。最多 128 个字符 |
| `role_map` | `{}` | 声明值到角色的映射，例如 `{"ovp-admins": "admin"}`。最多 50 项；键最多 128 个字符；角色为 `viewer`、`operator` 或 `admin` |
| `disable_password_login` | `false` | 只允许管理员用密码登录，见[只允许管理员用密码登录](#admin-only-password) |

响应中还有 `redirect_url`，即要在提供方登记的回调地址，它是只读的。设置无效时返回 `400` `bad_request`，消息中指明是哪个字段；没有 `public_url` 就开启单点登录时返回 `400` `public_url_required`。每次保存都写入审计日志 `oidc.update`，其中不含密钥。按钮文字、角色声明和角色映射的键在保存前会清除控制字符和双向控制字符。

```sh
curl -fsS -X PUT -H "Authorization: Bearer $OVP_PAT" -H "Content-Type: application/json" \
  https://mon.example.com/api/v1/system/oidc -d '{
    "enabled": true,
    "issuer": "https://sso.example.com/realms/ovp",
    "client_id": "ovp",
    "client_secret": "the client secret",
    "scopes": "openid profile email",
    "button_label": "Company SSO",
    "auto_create": true,
    "default_role": "none",
    "role_claim": "realm_access.roles",
    "role_map": {"ovp-admins": "admin", "ovp-ops": "operator", "ovp-users": "viewer"},
    "disable_password_login": false
  }'
```

`GET /api/v1/auth/providers` 不需要登录，告诉登录页应提供哪些方式：`{"password": true, "password_admin_only": false, "oidc": {"enabled": true, "label": "Company SSO"}}`。它从不显示签发者、客户端 ID 或密钥。

### 客户端密钥 {#client-secret}

客户端密钥在保存前用[主密钥](/zh/reference/hub-config#主密钥)加密。已保存密钥时，响应中显示 `********`；没有保存时为空字符串。

- 原样提交 `********` 表示保留已保存的密钥，但只限于 `issuer` 完全不变的情况。修改签发者时请重新填写密钥，这时提交掩码会得到 `400`。这样密钥不会在没人重新填写的情况下被发给新的提供方。
- 在 `********` 之外还带其他字符的值会被拒绝；没有保存密钥时提交掩码也会被拒绝。
- 提交空值表示删除密钥。

## 登录

浏览器打开 `/api/v1/auth/oidc/start`，被转到提供方，再回到 `/api/v1/auth/oidc/callback`。服务端检查返回的结果和 ID 令牌，建立会话，再把浏览器转回面板。

- `/start` 可以带一个可选的 `?redirect=<路径>`，表示登录后要显示的面板页面。只接受服务端上的路径：以单个 `/` 开头，不含反斜杠、空格或控制字符，没有 `.` 或 `..` 段，没有空段，没有结尾斜杠，也不在 `/api` 之下。其他情况都回到仪表盘。浏览器最终总是到达 `public_url` 加上这个路径。
- 从 `/start` 到回调之间，服务端把流程状态保存在加密的 Cookie `ovp_oidc` 中，有效期 10 分钟，每个 Cookie 只能用一次。过期或已经用过时，请重新开始登录；同一个浏览器的两个标签页同时发起登录时，会互相覆盖对方的 Cookie。
- 只按提供方的签发者和 `sub` 查找用户。邮箱、`email_verified` 和用户名从不用于查找或绑定账号，因为用户在提供方往往可以自行修改它们。
- 已停用的用户会被拒绝。
- 不要求本地的两步验证。第二因素由提供方负责，所以请在提供方开启多因素认证。用户的 TOTP 只对密码登录生效。
- 单点登录失败不计入密码登录的锁定；因密码猜测被锁定的用户名仍可以通过提供方登录。
- 单点登录关闭时，`/start` 和 `/callback` 把浏览器送回登录页，并带上 `oidc_error=oidc_disabled`。
- 关闭单点登录或解除绑定不会结束已有的会话。不支持由提供方发起的后端注销。

登录失败时，浏览器回到 `/login?oidc_error=<代码>`（[绑定](#linking)时为 `/account?oidc_error=<代码>`），不建立会话：

| 代码 | 含义 |
|---|---|
| `flow_expired` | 流程 Cookie 缺失、已过期或已用过。请重新开始 |
| `state_mismatch` | 提供方返回的 `state` 与流程不符 |
| `provider_error` | 提供方报告了错误、用户取消、授权码换取令牌失败，或者连不上提供方 |
| `invalid_token` | ID 令牌没有通过检查：签名、签发者、受众、过期时间、`azp`、签发时间超前 5 分钟以上，或者 `sub` 缺失或格式不对 |
| `nonce_mismatch` | ID 令牌的 `nonce` 与流程不符 |
| `not_authorized` | 没有用户绑定这个身份且 `auto_create` 关闭；或者 `default_role` 为 `none` 时没有角色命中；或者绑定回调没有带上发起绑定的用户的会话 |
| `account_disabled` | 绑定的用户已停用 |
| `subject_in_use` | 仅绑定时：这个身份已经绑定到另一个用户 |
| `oidc_disabled` | 单点登录已关闭。总是回到 `/login` |
| `rate_limited` | 这个客户端地址的请求过多，见[限流](#rate-limits)。总是回到 `/login` |

## 绑定已有账号 {#linking}

已有用户把提供方上的身份绑定到自己的账号。既没有绑定、又没有开启 `auto_create` 时，任何人都无法通过提供方登录。

- `POST /api/v1/me/oidc/link`，请求体为 `{"current_password": "...", "totp": "123456"}`，返回 `{"redirect_url": "..."}`，即要在同一个浏览器中打开的提供方页面。只有开启了两步验证的用户才需要 `totp`；它也接受该用户的恢复码，恢复码随即作废。该请求需要已登录的浏览器会话，API 令牌会得到 `403` `session_required`。
- 错误：`400` `invalid_password`、`400` `invalid_totp`（验证码缺失、错误或已经用过）、`429` `locked`（与密码登录共用同一套锁定，这些失败也计入其中）、`429` `rate_limited`、`404` `oidc_disabled` 和 `502` `oidc_provider_unreachable`。
- 回调必须回到持有同一用户会话的浏览器，否则结果为 `not_authorized`，不会绑定任何身份。这样借来或被盗的浏览器无法把别人的身份绑定到某个账号上。
- 成功后浏览器回到 `/account?oidc_linked=1`。再次绑定会替换之前的身份。
- `GET /api/v1/me/oidc` 返回 `{"enabled", "linked", "can_unlink"}`。`DELETE /api/v1/me/oidc` 解除绑定。没有密码的用户会得到 `409` `no_password`；密码登录只限管理员时，非管理员会得到 `409` `password_login_disabled`，这样没有人会删掉自己唯一的登录方式。[失效的绑定](#changing-the-issuer)总是可以删除。

## 自动创建用户 {#auto-create}

开启 `auto_create` 后，没有绑定用户的身份会得到一个新用户，角色按[角色](#roles)一节确定。用户名取自 `preferred_username` 声明；没有时取自 `email`；字母、数字、`.`、`_` 和 `-` 以外的字符（例如 `@`）都换成 `_`，并截到 60 个字符，`agent`、`system` 和 `cli` 这几个名字会被跳过；再没有时为 `oidc-` 加 12 位十六进制数字；名字已被占用时在后面加数字。每次创建都写入审计日志 `user.oidc_create`。

这样创建的用户没有密码：在管理员用 `PATCH /api/v1/users/{id}` 或 `ovp-hub user reset-password <name>` 为其设置密码之前，他们不能用密码登录，也不能解除绑定（`409` `no_password`）。

`auto_create` 信任提供方上的每一个账号。如果提供方是公共的，或者任何人都能注册，那么能在那里登录的每个人都会在服务端得到一个用户，并能看到所有设备。请配合 `role_claim` 和 `default_role: none` 使用，只让映射了的组的成员进来。

## 角色 {#roles}

`role_claim` 指定保存角色或组的声明，值可以是字符串或字符串列表。先按完整的键查找（像 `https://example.com/roles` 这样的声明名本身含有点），再按点路径查找，例如 `realm_access.roles`。每个值在 `role_map` 中查找，取命中的最高角色。

- 匹配是精确的，区分大小写。两端带空格、或者含有控制字符或双向控制字符的值永远不会命中，所以长得像的组名无法借用真实组的角色。请按提供方发送的原样填写 `role_map` 的键。
- 没有命中时使用 `default_role`，取值为 `viewer`、`operator` 或 `none`，不能是 `admin`：管理员角色只能通过 `role_map` 中明确的一项授予。
- `none` 表示没有值命中时拒绝登录，也不创建用户（`not_authorized`）。它要求设置 `role_claim`。

设置了 `role_claim` 时，每次登录都会重新设置角色，设为映射得到的角色或 `default_role`，每次变化都写入审计日志 `user.oidc_role`。在提供方把某人移出管理员组，他下次登录时就会降级；在服务端手动修改的角色，也会在下次登录时被覆盖。本地管理员绑定了一个不在管理员组里的身份，同样会被降级。最后一个启用的管理员永远不会被降级。没有设置 `role_claim` 时，新用户得到 `default_role`，已有用户保持原角色。

## 更换签发者 {#changing-the-issuer}

绑定按签发者加 `sub` 保存，所以另一个提供方上相同的 `sub` 是另一个身份。签发者改变后（包括只改了结尾斜杠或大小写），所有已有的绑定都会失效：它们不再能让任何人登录，`GET /api/v1/me/oidc` 显示 `"linked": false`，并且总是可以删除。用户需要用密码和验证码重新绑定。

- 由旧提供方自动创建的用户没有密码。由管理员为他们设置密码；或者在开启 `auto_create` 时，由新提供方创建新用户。
- [只允许管理员用密码登录](#admin-only-password)时，绑定失效的非管理员将无法登录：密码被拒绝，旧绑定也不能让任何人登录。请在更换期间关闭这项限制，让用户用密码登录并重新绑定，之后再开启。

## 只允许管理员用密码登录 {#admin-only-password}

开启 `disable_password_login` 后，只有管理员仍可用密码登录，这样即使提供方故障，服务端也不会被锁在外面。

- 只能与 `enabled` 一起开启，并且只在设置了 `public_url` 时生效。
- 非管理员输入正确的密码（和验证码）后得到 `403` `password_login_disabled`，审计日志中记一条 `login.fail`，原因为 `password_login_disabled`。密码错误时仍然是普通的 `401` `invalid_credentials`。这种拒绝不计入锁定。
- 拒绝发生在验证码检查之后，所以验证码会被用掉。在这里输入的恢复码也会作废：非管理员不要在密码表单上尝试恢复码。
- 非管理员已有的会话和 API 令牌继续有效。
- 开启之前，服务端不会检查通过提供方登录是否可用。请先通过提供方成功登录一次。
- 提供方故障或配置错误时，管理员仍可用密码登录。由提供方创建、因而没有密码的管理员，在服务端所在的机器上用 `ovp-hub user reset-password <name>` 获得密码。

## 限流与其他限制 {#rate-limits}

- `/start`、`/callback` 和 `POST /api/v1/me/oidc/link` 合计按客户端地址每分钟允许 60 次请求（IPv6 按 /64 计），单点登录关闭时也一样。一次登录要用两次。超出后，被限流的登录与单点登录关闭时一样，会把用户送回登录页并显示提示（`/login?oidc_error=rate_limited`，带 `Retry-After`；或 `oidc_error=oidc_disabled`），而不是显示错误页面；这些拒绝不写入审计日志。绑定请求超出后返回 `429` `rate_limited`，并带 `Retry-After`。
- 放在反向代理或 CDN 后面时，请设置 `OVP_TRUSTED_PROXIES`（见[放在反向代理后面](/zh/reference/hub-config#放在反向代理后面)）。不设置时，每个访客的地址都是代理的地址，所有人共用一份额度，整个站点每分钟大约只能登录 30 次。
- 用过的流程 Cookie 会被记住到过期为止，最多 50,000 个。同时进行的登录达到这个数量时，之后的回调会以 `flow_expired` 失败，直到较早的记录过期，最多 10 分钟。密码登录不受影响。
- 没有有效流程 Cookie 的回调只写日志（每分钟最多一行），不写入审计日志，所以匿名请求无法塞满审计日志。

## 审计日志

| 操作 | 何时记录 |
|---|---|
| `oidc.update` | 保存了设置 |
| `login.oidc` | 用户通过提供方登录（同时还有通常的 `login.success`） |
| `login.oidc_fail` | 登录或绑定的回调失败，附原因 |
| `user.oidc_create` | 自动创建了用户 |
| `user.oidc_role` | 角色同步修改了用户的角色 |
| `user.oidc_link_start`、`user.oidc_link_fail` | 发起了绑定，或因密码、验证码错误被拒绝 |
| `user.oidc_link`、`user.oidc_unlink` | 绑定或删除了身份 |

## 验证过的提供方

到目前为止，单点登录只用测试套件内置的测试提供方测试过。Keycloak、Authentik 等提供方尚未验证。
