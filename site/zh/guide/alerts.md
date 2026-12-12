# 告警与通知

服务端每 10 秒对告警规则求值一次。规则触发或恢复时，服务端会记录下来，并向通知渠道发送消息。

在面板中，告警在**告警**页（**进行中**和**历史**两个标签）；规则、渠道和静默在**设置**下的**告警规则**、**通知渠道**和**静默**。

## 规则

一条规则包含以下字段：

| 字段 | 含义 |
|---|---|
| 名称 | 显示在告警和通知中 |
| 范围 | `global`（全部设备）、`group`（一个设备分组）或 `device`（一台设备） |
| 类型 | `offline`（离线）、`metric`（指标）或 `probe`（探测） |
| 指标 | 仅 `metric` 规则：要监视的指标，例如 `cpu.usage`、`disk.usage` |
| 标签 | 用于有多条序列的指标（挂载点、网卡、磁盘、CPU 核）。留空表示合计或无标签的那条序列；`*` 表示对每个标签分别求值 |
| 比较符 | `>` 或 `<` |
| 阈值 | 触发告警的值。`offline` 规则里是多少秒没有上报，`probe` 规则里是连续失败多少次 |
| 恢复阈值 | 指标越过这个值，告警才恢复。留空表示不再越过阈值就恢复 |
| 持续时间 | 条件需要持续多少秒才触发 |
| 级别 | `info`（提示）、`warning`（警告）或 `critical`（严重） |
| 重发间隔 | 告警持续期间两次提醒之间的秒数。`0` 表示只通知一次。默认规则使用 1800 |
| 渠道 | 这条规则的通知发往哪些渠道。留空表示全部已启用的渠道 |
| 升级时间 | `escalate_after_sec`：告警持续触发且无人确认多少秒后升级，0 到 604800（7 天）。默认 `0` 表示不升级。见[告警升级](#escalation) |
| 升级渠道 | `escalate_channel_ids`：接收升级消息的渠道，最多 20 个。留空表示全部已启用的渠道 |
| 启用 | 停用的规则不参与求值 |

### 哪条规则生效

对每台设备、每种「类型 + 指标」的组合，最具体那一级的规则会完全接管：`device` 规则优先于 `group` 规则，`group` 规则优先于 `global` 规则。想让某台机器使用不同的 CPU 阈值，就为它建一条 `cpu.usage` 的 `device` 规则，全局规则随即不再作用于这台机器。

同一级的多条规则会全部求值，例如对同一个指标同时设一条 80 的 `warning` 规则和一条 95 的 `critical` 规则。

删除设备时，范围是这台设备的规则（`scope_type` 为 `device`）也一并删除，之后新添加的设备即使恰好分到相同的 ID，也不会继承它们。

### 默认规则

全新安装自带以下全局规则，可以修改、停用或删除；删除的默认规则在重启后不会回来。规则名称保存为英文，下表括号里是中文说明。

| 规则 | 条件 | 持续时间 | 级别 |
|---|---|---|---|
| Device offline（设备离线） | 超过 90 秒没有上报 | 无 | critical |
| High CPU usage（CPU 过高） | `cpu.usage` > 90，低于 80 恢复 | 300 秒 | warning |
| High memory usage（内存过高） | `mem.usage` > 90，低于 85 恢复 | 300 秒 | warning |
| Disk almost full（磁盘将满） | 任一挂载点 `disk.usage` > 90，低于 88 恢复 | 60 秒 | warning |
| Probe failed（探测失败） | 连续 3 次失败 | 无 | 取探测自身的级别 |

0.3 版另外新增七条全局规则：新安装时创建，已有的服务端在升级时也会添加一次。你已经为某个指标建了全局规则的，跳过该指标；你修改或删除过的规则保持原样，服务端不会再次添加。

| 规则 | 条件 | 持续时间 | 级别 |
|---|---|---|---|
| Traffic quota above 80%（流量用量超过 80%） | `traffic.quota_pct` > 80 | 无 | warning |
| Traffic quota above 95%（流量用量超过 95%） | `traffic.quota_pct` > 95 | 无 | critical |
| Service expires within 7 days（服务 7 天内到期） | `traffic.days_left` < 7 | 无 | warning |
| Disk SMART health failed（磁盘 SMART 异常） | 任一磁盘 `smart.health` < 1 | 无 | critical |
| Storage pool degraded（存储池降级） | 任一存储池 `pool.health` > 0 | 无 | critical |
| Failed system services（系统服务失败） | `svc.failed` > 0 | 300 秒 | warning |
| Temperature high（温度过高） | 任一传感器 `temp.celsius` > 85，低于 80 恢复 | 300 秒 | warning |

它们的重发间隔都是 1800 秒。两条配额规则处于同一级，所以用量 96% 时两条同时触发。服务到期后 `traffic.days_left` 变为负数，到期提醒会每 30 分钟重复一次，直到你修改套餐的到期时间或这条规则。`traffic.*` 指标只在设置了[流量套餐](#traffic-ledger)的设备上存在，其余四个指标只在采集端采集它们的设备上存在，所以其他设备不会触发这些新规则。

## 告警的状态流转

每个「规则 + 设备 + 标签」的组合都有独立的状态：**正常 → 待定 → 触发 → 正常**。

- **指标规则**读取指标的最新值。越过阈值后进入*待定*；条件持续达到规则的持续时间后变为*触发*；没有设置持续时间的规则立即触发。持续时间未满条件就消失，告警回到正常。触发中的告警在数值越过恢复阈值后恢复。把两个阈值分开，可以避免数值在阈值附近波动时告警反复触发和恢复。
- 如果最新值的时间超过该指标更新间隔的三倍，视为**无数据**：既不触发也不恢复。更新间隔是上报间隔；采集端采集得更慢的指标取更长的间隔：`smart.*` 30 分钟，`pool.*` 和 `svc.*` 5 分钟，`pkg.*` 6 小时，`traffic.*` 1 分钟。按默认 30 秒的上报间隔，`cpu.usage` 90 秒后算无数据，`smart.health` 90 分钟后才算。
- **离线规则**在设备超过阈值时间（默认 90 秒）没有上报时触发。服务端实际使用的阈值不少于三个上报间隔，例如 `report_interval` 为 60 秒时，至少 180 秒没有上报才算离线。从未连接过的设备不会触发。服务端启动后的前 120 秒不判定任何设备离线，留给采集端重连的时间。
- **探测规则**在连续失败次数达到设定值（默认 3 次）时触发，一次成功即恢复。停用的探测不参与求值。
- 删除设备、探测或规则时，它们进行中的告警直接标记为恢复，不发通知。

触发中的告警在服务端重启后仍然保留；还处于待定的告警会重新开始计时。

### 确认与静默

- 在**告警**页**确认**一条告警，会记录是谁在处理，并停止这条告警的重复通知。
- **静默**可以覆盖全部设备、一个分组、一台设备或一个探测（`scope_type` 为 `global`、`group`、`device` 或 `probe`），可以立即开始，也可以指定开始时间，最长 366 天。静默范围内的告警照常流转并记录，但不发送通知。静默结束时如果告警仍在触发，会补发一次通知。完全在静默期间触发又恢复的告警不会被通知。删除设备或探测时，指向它的静默也一并删除。

### 周期性维护窗口

静默也可以重复：`recur` 为 `daily`（每天），或为 `weekly`（每周）并用 `weekdays` 指定星期几（位掩码，第 0 位是星期一……第 6 位是星期日）。窗口在 `start_minute`（从零点起的分钟数，0 到 1439）打开，持续 `duration_min` 分钟（1 到 1440）。对周期静默，`starts_at` 和 `ends_at` 表示这条规则从何时起、到何时止有效；`ends_at` 为 0 表示一直有效。

- 窗口按 `tz` 时区的墙上时间计算。`tz` 是 IANA 时区名，写法与时区数据库一致，例如 `Asia/Shanghai`（默认 `UTC`，不接受 `Local`）。服务端自带一份时区数据库。
- 跨过午夜的窗口属于它开始的那一天：`weekly` 的 `weekdays` 指的是窗口打开的那一天。
- 夏令时切换的那一天，窗口可能短一小时或长一小时。落在被跳过的那一小时里的部分不会发生，所以完全位于这一小时内的窗口当天不会打开；时钟回拨时，重复的那一小时会算两次。

面板目前只能创建一次性静默；周期性维护窗口要通过 REST API 创建（`POST /api/v1/silences`，操作员角色）。

### 告警升级 {#escalation}

规则的 `escalate_after_sec` 大于 0 时，它的告警会升级：告警持续触发达到这个秒数且无人确认时，服务端额外发送一条事件为 `escalated` 的消息，发往规则的升级渠道（`escalate_channel_ids`；留空表示全部已启用的渠道，各渠道的最低级别照常生效）。

- 只升级仍在触发、未被确认、也不在静默中的告警。静默期间的告警在静默结束时如果仍在触发且未被确认，就在那时升级。
- 每条告警最多升级一次，服务端重启也不会重复。告警恢复后再次触发，新的告警可以再次升级。
- 规则停用或删除后，它的告警不再升级。探测告警按引擎触发它时所用的那条探测规则处理。
- 删除渠道时，它会从所有升级渠道列表中移除。如果它是某条规则唯一的升级渠道，列表就变为空，也就是发往**全部**已启用的渠道：删除渠道后请检查这类规则。
- 设置了 `OVP_PUBLIC_URL` 时，消息链接到**告警**页（`/alerts`）；服务端自己执行的探测则链接到探测页。
- 如果规则保存的渠道列表无法读取（数据库损坏），这条规则完全不升级，服务端记录错误日志，而不是发往全部渠道。

面板的规则对话框暂时还没有升级字段，请通过 REST API 设置（`POST /api/v1/rules`、`PUT /api/v1/rules/{id}`，操作员角色）。`PUT` 不带 `escalate_after_sec` 或 `escalate_channel_ids`，或者传 `null` 时，保留已保存的值，所以在面板里编辑规则不会清掉它的升级设置。`POST` 不带这两个字段时，新建的规则不升级。在 API 中，升级过的告警带有升级时间 `escalated_at`。

操作员和管理员可以确认告警，管理规则、探测、渠道和静默。只读用户可以查看告警、规则、静默和探测，但看不到通知渠道。

## 探测

探测从外部检查一项服务。大多数探测由采集端在它所在的机器上执行；一部分也可以由服务端自己执行（`runner` 为 `hub`），`domain` 和 `push` 两种只能由服务端执行。

| 类型 | 执行方 | 目标 | 通过条件 | 数值 |
|---|---|---|---|---|
| `http` | 采集端、服务端 | 一个 URL | 响应状态码符合预期（默认 200 到 399 都算通过）；设置了关键字时响应体包含它；设置了 JSON 条件时条件成立（见下文）。最多跟随 5 次重定向 | |
| `tcp` | 采集端、服务端 | `host:port` | 连接成功 | |
| `process` | 采集端 | 进程名（不含路径） | 存在名称完全一致的进程 | |
| `icmp` | 采集端、服务端 | 主机名或 IP 地址 | 发出的回显请求（`count` 个，默认 4，最多 10）中至少有一个得到应答 | 丢包率（%） |
| `dns` | 采集端、服务端 | 域名 | 查询 `dns_type`（默认 `A`，可选 `AAAA`、`CNAME`、`MX`、`TXT`、`NS`）有记录返回；设置了 `expect` 时，至少一条记录包含它 | |
| `tls` | 采集端、服务端 | `host:port` | 证书链有效、与主机名匹配，且剩余天数不少于 `min_days` | 剩余天数 |
| `container` | 采集端（Linux） | 容器名 | 容器正在运行；有健康检查时，状态不是 `unhealthy` | |
| `multistep` | 采集端、服务端 | 无（URL 写在各步骤里） | 所有步骤在超时时间内按顺序全部通过 | |
| `domain` | 服务端 | 已注册的域名 | 按 RDAP 查到的注册到期日，剩余天数不少于 `min_days` | 剩余天数 |
| `push` | 服务端 | 无 | 在 `interval_sec` 加 `grace_sec` 之内收到心跳 | |

间隔可设为 10 到 3600 秒（默认 60 秒），超时可设为 1 到 30 秒（默认 10 秒）。`push` 探测的间隔最长可到 31 天；`domain` 探测不使用间隔：服务端每 12 小时查询一次域名，查询失败后 15 分钟重试。每个探测有自己的级别，默认的探测规则会使用它。带数值的探测，告警详情里会写上数值，例如证书的剩余天数。

在面板里，可以在设备详情页的**探测**部分添加 `http`、`tcp` 和 `process` 探测。其他类型以及由服务端执行的探测，目前要通过 [REST API](/zh/api/) 创建：采集端的探测用 `POST /api/v1/devices/{id}/probes`，服务端的探测用 `POST /api/v1/probes`（都需要操作员角色）。`GET /api/v1/probes?runner=hub|agent|all` 列出探测。

### 哪些采集端能执行

采集端会告诉服务端自己能执行哪些新类型的探测，服务端只把探测下发给能执行它的采集端。采集端不能执行的探测显示 `agent_supported: false`，也不会有结果。v0.3 之前的采集端是这样，另外还有以下情况：

- 采集端无权打开 ICMP 套接字时的 `icmp`。在 Linux 上采集端从不获得 `CAP_NET_RAW`，而是使用非特权 ICMP 套接字，这要求采集端所在的组落在 `net.ipv4.ping_group_range` 范围内（`sysctl net.ipv4.ping_group_range` 可查看）。systemd 243 及以后的版本默认允许所有组；Alpine 等使用 OpenRC 的系统默认是 `1 0`，即不允许任何组。允许所有组：`sysctl -w net.ipv4.ping_group_range="0 2147483647"`，写进 `/etc/sysctl.d/` 下的文件可在重启后保留。以 root 身份运行（不在服务单元里）的采集端改用原始套接字。Windows 上 ICMP 不需要特权，但只支持 IPv4 目标。
- 采集端无法使用容器运行时套接字时的 `container`：systemd 下需要 `--enable-docker`（见[采集端配置](/zh/reference/agent-config#privileges)）。容器探测只在 Linux 上提供，低资源构建中没有。

### 白名单

采集端只连接本地白名单 `OVP_PROBE_ALLOW` 允许的目标，默认是本机和私有网段。检查范围包括 `http`、`tcp`、`icmp`、`tls`、`multistep` 的每一步和每一次重定向，以及指定了 `dns_server` 的 `dns` 探测。没有指定 `dns_server` 的 `dns` 探测使用系统解析器。被拒绝的探测会失败，详情为 `blocked by agent allowlist`。见[采集端配置](/zh/reference/agent-config#探测白名单)。

服务端执行的探测以同样的方式受 `OVP_HUB_PROBE_ALLOW` 约束，被拒绝时详情为 `blocked by hub allowlist`。它的默认值 `any` 可以访问服务端能访问的一切，包括服务端本机回环地址上的服务（例如 `127.0.0.1` 上它自己的接口）和它所在的局域网，只排除云元数据网段。见[服务端配置](/zh/reference/hub-config#hub-probes)。`domain` 和 `push` 探测不受它约束。

### JSON 条件

`http` 探测和 `multistep` 的步骤可以检查 JSON 响应中的某个值。`json_path` 选取这个值，支持 `$`、`.name`、`[n]` 和 `['name']`，例如 `data.items[0].status`。`json_expect` 是条件：`== v`、`!= v`、`> n`、`>= n`、`< n`、`<= n`、`contains text` 或 `exists`，为空表示 `exists`。条件不成立时，详情只写出实际值的类型（`a string`、`a number`、`null` 等），不写值本身。

### 多步骤探测

`multistep` 探测按顺序执行最多 8 个 HTTP 步骤，例如先登录、再访问受保护的页面。每一步有 `method`、`url`，可选的 `headers` 和 `body`，与 `http` 探测相同的检查项（`expect_status`、`expect`、`json_path`、`json_expect`），以及 `extract`：把 JSON 响应中的值存成变量，供后面的步骤使用。

默认情况下，步骤只能是不带请求体的 `GET` 或 `HEAD` 请求，不能使用 `extract` 和变量。写方法（`POST`、`PUT`、`DELETE`）、请求体和变量需要在本地开启 `probe_write`：采集端设置 `OVP_PROBE_WRITE=true`（或在安装脚本中加 `--probe-write`），服务端设置 `OVP_HUB_PROBE_WRITE=true`。未开启时，这样的步骤会失败，详情类似 `blocked by agent: method POST not allowed (probe_write is off)`，并且不会发出任何请求。这样服务端就不能借采集端向它旁边的服务写入数据，也不能把从一个服务读到的值带给另一个服务。在服务端上，`OVP_HUB_PROBE_WRITE=true` 让任何操作员都能向 `OVP_HUB_PROBE_ALLOW` 允许的一切目标发送写请求，默认的 `any` 包括服务端主机本机回环地址上无需认证的管理接口：只要开启它，就请把 `OVP_HUB_PROBE_ALLOW` 收窄到这些探测需要的目标。

开启 `probe_write` 后，变量写作 `{{name}}`，可以出现在 URL 的路径和查询串、请求头的值和请求体中，但永远不能出现在 URL 的协议或主机部分，所以步骤不能在运行时决定访问哪里：`{{base}}/health` 这样的 URL 会被拒绝。`Host`、`Connection`、`Transfer-Encoding`、`Content-Length` 以及其他逐跳请求头、`Proxy-*` 请求头和改写请求方法的请求头都不能设置。

失败详情只给出步骤序号、状态码、响应大小和没有满足的检查项，从不包含响应内容。

### 探测中的密钥

带凭据的 URL（`https://user:pass@host/`）会被拒绝。令牌和密码请放在步骤的请求头或请求体里，不要放在 URL 中：对只读用户和 `read` 权限的 API 令牌，请求头的值和请求体显示为 `********`，而 URL（包括查询串）按原样显示。更新探测时把 `********` 原样传回，会保留已保存的值，前提是该步骤的方法和 URL 没有变化。这些值以明文保存在数据库中，因为采集端需要用到它们。

### DNS 探测与 hosts 文件

即使指定了 `dns_server`，只要执行探测的机器的 hosts 文件（`/etc/hosts`，Windows 上是 `%SystemRoot%\System32\drivers\etc\hosts`）里有这个名字，`A` 和 `AAAA` 查询就由 hosts 文件回答。其他记录类型总是向服务器查询。

### 域名到期

`domain` 探测通过 RDAP 查询域名注册的到期日，从 `https://rdap.org/domain/<域名>` 开始，它会重定向到注册局自己的 RDAP 服务器。查询只跟随指向公网地址的 HTTPS 重定向，并且忽略 `HTTP_PROXY`、`HTTPS_PROXY` 环境变量，所以只能经代理访问互联网的服务端无法执行域名探测。每次查询都会让 rdap.org 和注册局知道你在监控哪个域名。注册局不提供 RDAP 时，探测失败，详情为 `not found in RDAP`。

### 心跳（push）探测 {#heartbeat-push-probes}

`push` 探测反过来：由你的任务向服务端报告。创建时会返回一次 `push_url` 和 `push_token`；令牌之后无法再次查看，丢失后只能删除探测再重建。至少每 `interval_sec` 秒请求一次这个 URL：

```sh
curl -fsS https://mon.example.com/api/v1/push/ovp_hb_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
curl -fsS "https://mon.example.com/api/v1/push/ovp_hb_xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx?status=down&msg=backup%20failed"
```

- `GET` 和 `POST` 都可以，不需要登录：路径中的令牌是唯一的凭据。`HEAD` 请求返回 `405`，不记录心跳。
- `status=down` 立即记一次失败，`msg`（最多 200 个字符）作为详情。
- 超过 `interval_sec` 加 `grace_sec`（0 到 7 天）没有收到心跳时探测失败，并且每隔 `interval_sec`（最长 60 秒）再记一次失败，直到下一次心跳，因此探测规则几分钟内就会触发。从未收到过心跳的探测，从服务端第一次看到它（创建后或重启后）起有一个完整的等待窗口。
- 未知的令牌、格式不对的令牌和已停用探测的令牌得到相同的 `404`。同一个令牌一分钟内请求超过 60 次会得到 `429`。
- 服务端只保存令牌的哈希，但令牌出现在 URL 路径中，所以服务端前面的反向代理会把它写进访问日志。请在访问日志中排除 `/api/v1/push/`，或者妥善保管日志。

### 服务端探测的告警

服务端执行的探测不属于任何设备或分组，所以只有 `global` 范围的探测规则对它们生效，也只有 `global` 和 `probe` 范围的静默能覆盖它们。它们的告警中 `device_id` 为 0，设备名写作 `hub`。它们不向面板推送实时更新，请重新请求 `GET /api/v1/probes` 查看新结果。

## 流量账本 {#traffic-ledger}

对于按流量计费的服务器（例如 VPS 套餐），服务端可以按计费周期统计设备的流量。给设备设置套餐后，服务端会累加采集端上报的该网卡的字节计数器（`net.rx_total` 和 `net.tx_total`），并写入 `traffic.*` 指标，它们和其他指标一样可以画图、设告警。

面板暂时没有流量页面，请使用 REST API；读取需要只读用户角色，修改需要操作员角色并写入审计日志：

| 请求 | 作用 |
|---|---|
| `GET /api/v1/devices/{id}/traffic` | 套餐和当前周期的用量。没有套餐时返回 `{"configured": false}` |
| `PUT /api/v1/devices/{id}/traffic` | 创建或替换套餐 |
| `DELETE /api/v1/devices/{id}/traffic` | 删除套餐及全部周期记录 |
| `POST /api/v1/devices/{id}/traffic/calibrate` | 把当前周期的用量设为服务商显示的数值 |
| `POST /api/v1/devices/{id}/traffic/reset` | 立即开始新周期（`manual` 和 `days` 套餐） |
| `GET /api/v1/devices/{id}/traffic/history` | 各计费周期，最新的在前 |

### 套餐

| 字段 | 含义 |
|---|---|
| `iface` | 要统计的网卡，例如 `eth0`。必须与采集端给它的名称完全一致，也就是该设备 `net.rx_total` 序列的标签；对不上任何网卡的名称什么也统计不到。留空（默认）统计除虚拟网卡（回环、Docker 及其他容器网卡等）之外全部网卡的合计 |
| `cycle_kind` | `monthly`（按月）、`days`（按天数）或 `manual`（手动） |
| `cycle_day` | `monthly`：每月从哪一天开始新周期，1 到 31（默认 1） |
| `cycle_days` | `days`：周期长度，1 到 366 天（默认 30） |
| `anchor_at` | Unix 毫秒，不能晚于当前时间。`days` 套餐是第一个周期的开始，`manual` 套餐是当前周期的开始。不填时，`cycle_kind` 不变的套餐保留原来的锚点，否则取当前时间 |
| `tz` | `monthly` 周期边界所用的 IANA 时区，例如 `Asia/Shanghai`（默认 `UTC`，不接受 `Local`） |
| `quota_bytes` | 流量额度（字节），最大 2^53；`0`（默认）表示没有额度 |
| `direction` | 统计哪个方向：`both`（接收加发送，默认）、`rx`（接收）、`tx`（发送）或 `max`（两者中较大的） |
| `expires_at` | 可选：服务到期的 Unix 毫秒时间 |
| `price` | 可选备注，例如 `$5/mo`，最多 64 字节 |

`PUT` 整体替换套餐：没有给出的字段取默认值。修改 `iface` 后的下一份报告只作为起点，不计入用量。

### 计费周期

- `monthly`：周期在 `tz` 时区 `cycle_day` 当天的 00:00 开始。月份没有这一天时改在该月最后一天开始，所以 `cycle_day` 为 31 时，4 月从 30 日开始，2 月从 28 日或 29 日开始。如果夏令时切换恰好跳过了那一天的零点，周期会提前一小时，在前一天 23:00 开始，仍然算作那个月的周期。周期在下一个周期开始时结束。
- `days`：从 `anchor_at` 起，每个周期正好是 `cycle_days` × 24 小时，不受 `tz` 和夏令时影响。
- `manual`：从 `anchor_at` 起只有一个周期，直到你重置。
- **重置**只用于 `manual` 和 `days` 套餐：锚点变为当前时间，新周期从零开始。`monthly` 套餐的周期由日历决定，重置返回 `409` `conflict`；想修正它的用量请用校准。

### 流量如何计算

- 新建套餐后的第一份报告只作为起点：服务端无法知道计数器中有多少属于当前周期。
- 之后每份报告累加计数器的增长量。计数器变小说明采集端重启过（它的计数器从零开始），这时把新值计入。所以采集端重启既不会让用量归零，也不会把它的全部历史再加一遍。采集端停止前最后几秒的流量不会计入。
- 跨过周期边界后到达的报告计入新周期，即使它是缓存后补发的、时间戳稍早于边界：用量不会回到已结束的周期。
- 你重置、校准或修改套餐时，已经到达但还没写入的报告按修改前的状态计算：计入即将结束的周期，或者算作你校准时所填数值的一部分。
- 时间戳早于套餐锚点的报告不计入用量，只移动起点。如果在新建或重置套餐之后，服务端时钟被回拨了 Δ（例如由 NTP 校时），最多会有 Δ 时间内的流量没有计入。
- 一个周期内每个方向最多累计到 2^60 字节，之后不再增长。

### 校准

发送 `{"used_bytes": n}`，`n` 是服务商显示的本周期用量，按套餐的 `direction` 口径计算（最大 2^53）。服务端把它与自身测量值的差额存为调整量，使当前周期的用量正好等于 `n`；之后测到的流量在此基础上继续累加。`both` 按测得的比例把调整量分给接收和发送，`max` 让两个方向按同一比例缩放，`rx` 或 `tx` 只调整对应方向。调整量显示为 `adj_rx_bytes` 和 `adj_tx_bytes`，可以是负数。

### 历史

`GET /api/v1/devices/{id}/traffic/history` 按从新到旧列出各周期。第一页的第一项始终是当前周期，还没有统计到流量时用量为零。`limit` 为 1 到 200（默认 50），更大的值返回 `400` `bad_request`。把 `next_cursor` 作为 `cursor` 传入可取下一页，最后一页它为 `null`。

### 流量指标

对套餐设置了额度或到期时间的设备，服务端每分钟（上报间隔更短时按上报间隔）写入以下指标：

| 指标 | 值 | 何时写入 |
|---|---|---|
| `traffic.used` | 当前周期已用字节数 | 套餐设置了额度或到期时间 |
| `traffic.quota_pct` | `used_bytes` / `quota_bytes` × 100；超额时大于 100 | 套餐设置了额度 |
| `traffic.days_left` | 距 `expires_at` 的天数，带小数；到期后为负数 | 套餐设置了到期时间 |

上面的默认规则就是基于它们告警的。它们和其他指标一样存储，按普通保留期过期；删除套餐不会删除它们。

## 通知渠道

每个渠道都有名称、类型、启用开关和**最低级别**。低于最低级别的消息不会发往该渠道，可以借此只把严重告警发到某个渠道。

创建渠道后，用**测试发送**发一条测试消息。停用的渠道也可以测试，方便启用前先试一下。同一个渠道每 10 秒只能测试一次，更频繁的测试会被拒绝，返回 HTTP 429 和错误码 `rate_limited`。

### 渠道类型与字段

| 类型 | 服务 | 字段 |
|---|---|---|
| `feishu` | 飞书自定义机器人 | `webhook`；`secret`（可空，用于签名校验） |
| `wecom` | 企业微信群机器人 | `webhook` |
| `dingtalk` | 钉钉自定义机器人 | `webhook`；`secret`（可空，用于加签） |
| `bark` | Bark | `server`（默认 `https://api.day.app`）；`key` |
| `webhook` | 任意 HTTP 地址 | `url`；`secret`（可空） |
| `email` | SMTP | `host`；`port`；`username`；`password`；`from`；`to`（地址列表）；`tls`（`starttls`（默认）、`tls` 或 `none`） |
| `telegram` | Telegram 机器人 | `bot_token`；`chat_id`；`api_base`（默认 `https://api.telegram.org`） |
| `ntfy` | ntfy | `server`（默认 `https://ntfy.sh`）；`topic`；`token`（可空） |
| `discord` | Discord Webhook | `webhook` |
| `slack` | Slack Incoming Webhook | `webhook` |
| `gotify` | Gotify | `server`；`token`（应用令牌）；`priority`（可空，0 到 10） |
| `serverchan` | Server酱 | `sendkey` |
| `pushplus` | PushPlus（推送加） | `token`；`topic`（可空） |

新增类型的说明：

- `discord`：频道**整合 → Webhook** 中的地址，`https://discord.com/api/webhooks/<id>/<token>`，原样填写。以 `/` 结尾的地址，以及以 `/slack` 或 `/github` 结尾的 Discord 兼容 Slack、GitHub 的形式（包括用百分号转义写成的，如 `/sl%61ck`）都会被拒绝，因为令牌必须是地址的最后一段才能被遮盖。消息是嵌入卡片，颜色随级别变化（严重红色、警告琥珀色、提示蓝色、恢复绿色），且不会 @ 任何人。
- `slack`：Incoming Webhook 地址，`https://hooks.slack.com/services/<T…>/<B…>/<secret>`，同样不能以 `/` 结尾。标题加粗，面板链接可点击。
- `gotify`：`server` 是你的 Gotify 服务器，可以带路径前缀；消息发往 `<server>/message`，应用令牌放在请求头 `X-Gotify-Key` 中。不设 `priority` 时按级别决定：严重 8，警告 5，其他及恢复消息 2。
- `serverchan`：SendKey 决定发往哪个服务。Server酱 Turbo 的 SendKey（`SCT…`）发往 `sctapi.ftqq.com`，Server酱³ 的 SendKey（`sctp<uid>t…`）发往 `<uid>.push.ft07.com`。SendKey 只能包含字母、数字、`-` 和 `_`。标题截断为 32 个字符，完整标题在消息正文中再写一次。
- `pushplus`：`token` 是你的 PushPlus 令牌。`topic`（可空，最多 64 个字符）是群组编码，不填时只发给令牌所属的用户。消息以纯文本发送。

### Webhook 请求体

`webhook` 渠道发送 `POST` 请求，`Content-Type: application/json; charset=utf-8`，请求体形如：

```json
{"event":"fired","severity":"critical","title":"Device offline: web-1","body":"No report for 95s (threshold 90s)","device":"web-1","url":"https://mon.example.com/devices/12","at":1800000000000}
```

`event` 为 `fired`、`resolved`、`repeat`、`escalated`、`test` 或 `security`（以后的版本可能增加取值，接收方应忽略不认识的值）；`severity` 为 `info`、`warning` 或 `critical`；`device` 和 `url` 可能为空；`at` 是 Unix 毫秒时间。

### 校验 Webhook 请求

`webhook` 渠道设置了 `secret` 时，每个请求都带有请求头：

```
X-OVP-Signature: sha256=<hex>
```

它的值是以 secret 为密钥、对原始请求体计算的 HMAC-SHA256。接收方应自行计算并比对，一致后再信任该请求。

### 发送哪些消息

| 事件 | 时机 |
|---|---|
| 触发 | 告警开始触发 |
| 恢复 | 触发中的告警恢复 |
| 重发 | 告警仍在触发且未被确认时的提醒 |
| 升级 | 告警持续触发且未被确认的时间超过了规则的 `escalate_after_sec`（见[告警升级](#escalation)）；只发一次，发往规则的升级渠道 |
| 测试 | 你点击了**测试发送** |
| 安全 | 登录因多次失败被锁定，或管理员密码被重置。发往全部已启用的渠道，不受最低级别限制 |

设置了 `OVP_PUBLIC_URL` 时，消息中会带有设备页的链接；升级消息则链接到**告警**页。

### 发送机制

- 每个渠道有独立的队列，某个渠道慢不会拖住其他渠道。
- 每次发送超时为 10 秒，失败后按 2 秒、8 秒、30 秒重试 3 次。
- 每个渠道每分钟最多发送 20 条，超出的部分合并成一条摘要，在下一分钟开始时发送。安全事件有单独的摘要，不会淹没在「更多告警」里。
- 一条消息在指定的渠道全部失败时，会改发到其余已启用且最低级别允许它的渠道各一次，并写入审计日志。
- 不跟随重定向，渠道地址必须是最终地址。服务返回错误时，**测试发送**显示的错误只包含状态和服务（或邮件服务器）返回的简短消息，已去掉控制字符和渠道的密钥，从不包含原始响应内容。所有渠道类型都是如此。

### 密钥

渠道配置用服务端的主密钥加密后才入库。保存之后，面板和 API 都不会再显示密钥：密钥类字段（`secret`、`password`、`key`、`bot_token`、`token`、`sendkey`）显示为 `********`；Webhook 和服务器地址中的凭据、查询串和最后一段路径也同样被遮盖。Discord 和 Slack 地址的最后一段就是令牌，所以保存后的 Discord Webhook 显示为 `https://discord.com/api/webhooks/42/********`。ntfy 和 PushPlus 的 `topic` 不遮盖。保存表单时保留掩码不动，表示不修改已保存的值。如果修改了渠道的发送目的地（地址、主机、端口或用户名），必须重新填写密钥。
