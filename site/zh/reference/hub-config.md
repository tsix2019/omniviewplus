# 服务端配置

`ovp-hub` 的每项配置可以来自三个地方，优先级从高到低：

1. 命令行参数
2. 环境变量
3. YAML 配置文件

配置文件默认为 `<data_dir>/config.yaml`，可以用 `ovp-hub serve --config <path>` 指定其他文件；用这种方式指定的文件必须存在。默认位置的文件不是必需的：既没有文件也没有环境变量时，服务端按下表的默认值启动。配置文件里出现服务端不认识的键会报错，这样拼写错误不会被悄悄忽略。

下表之外还有两项：`--config` 只能用命令行参数设置，`OVP_INSTALL_TYPE`（见[安装方式](#安装方式)）只能用环境变量设置。

## 配置项

时长使用 Go 的写法，例如 `30s`、`15m`、`24h`。没有「天」这个单位：7 天写作 `168h`，90 天写作 `2160h`，180 天写作 `4320h`，一年写作 `8760h`。

### 网络

| 环境变量 | 文件键 | 参数 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_LISTEN` | `listen` | `--listen` | `:4399` | 监听的地址和端口 |
| `OVP_PUBLIC_URL` | `public_url` | `--public-url` | 空 | 服务端的对外地址，必须是不含用户名密码、查询串和片段的 `http` 或 `https` 地址（服务端放在子路径下时可以带路径）。用于生成安装命令和通知中的链接。为空时通知中不带链接，安装命令则由请求的 `Host` 请求头生成（从不使用 `X-Forwarded-Host`），放在会改写 `Host` 的反向代理后面时地址会不对。放在反向代理后面时必须设置 |
| `OVP_TLS_CERT` | `tls_cert` | `--tls-cert` | 空 | 证书文件。必须与 `OVP_TLS_KEY` 一起设置，服务端才会直接提供 HTTPS |
| `OVP_TLS_KEY` | `tls_key` | `--tls-key` | 空 | 与 `tls_cert` 对应的私钥文件 |
| `OVP_TRUSTED_PROXIES` | `trusted_proxies` | `--trusted-proxies` | 空 | 逗号分隔的 CIDR 网段或单个 IP 地址。只有来自这些地址的请求，其 `X-Forwarded-*` 请求头才被信任。放在反向代理或 CDN 后面时必须设置，否则每个客户端看起来都是代理本身：登录锁定按代理计算，状态页的所有访客共用一份限流额度。它为空时，服务端每次启动最多记录两条警告：启动时，如果 `public_url` 是 `https` 而 `tls_cert` 为空（TLS 由服务端前面的代理终结）；以及第一个带有 `X-Forwarded-For` 或 `X-Forwarded-Proto` 请求头的请求到达时，警告中写明请求来自的地址。见[常见问题](/zh/guide/faq#trusted-proxies-warning) |

### 存储与保留期

| 环境变量 | 文件键 | 参数 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_DATA_DIR` | `data_dir` | `--data-dir` | Linux 为 `/var/lib/ovp-hub`，Docker 为 `/data`，macOS 为 `/usr/local/var/ovp-hub`，Windows 为 `%ProgramData%\OmniViewPlus\hub` | 存放数据库、主密钥、备份和采集端二进制的目录；创建首个管理员之前还存放一次性安装码 |
| `OVP_RETENTION_RAW` | `retention.raw` | `--retention-raw` | `24h` | 原始样本和原始探测结果的保留时间，不得短于 `2h` |
| `OVP_RETENTION_1M` | `retention.m1` | `--retention-1m` | `168h` | 1 分钟均值的保留时间，不得短于 `48h` |
| `OVP_RETENTION_1H` | `retention.h1` | `--retention-1h` | `8760h` | 1 小时均值的保留时间，不得短于 `retention.m1`。[异常检测规则](/zh/guide/alerts#anomaly-rules)需要两周以上的小时均值，[定期报告](/zh/guide/reports#发送时间)要与上一周期比较，所以短于 15 天（`360h`）时两者可能缺数据，服务端启动时记一条警告 |
| `OVP_RETENTION_ALERTS` | `retention.alerts` | `--retention-alerts` | `2160h` | 已恢复告警的保留时间，必须大于 0 |
| `OVP_RETENTION_AUDIT` | `retention.audit` | `--retention-audit` | `4320h` | 审计日志的保留时间，必须大于 0 |
| `OVP_RETENTION_CLIENTS` | `retention.clients` | `--retention-clients` | `720h` | 路由器按设备流量的保留时间，包括 `client.*` 序列和路由器的客户端列表。超过这个时间没有出现的客户端连同其 MAC 地址一起删除。至少 `1h`。它只会缩短历史：样本保留的时间不会超过 `retention.raw`、`retention.m1` 和 `retention.h1` 允许的长度。见 [OpenWrt 按设备流量](/zh/guide/router-clients#保留期) |
| `OVP_MIN_FREE_MB` | `min_free_mb` | `--min-free-mb` | `200` | 磁盘可用空间低于这个值（MB）时，服务端暂停写入样本，但仍然跟踪设备在线状态。`0` 表示不检查 |

设置下限，是因为最近 2 小时的曲线读取原始样本，最长 48 小时的曲线读取 1 分钟均值。

### 采集端

| 环境变量 | 文件键 | 参数 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_REPORT_INTERVAL` | `report_interval` | `--report-interval` | `30s` | 下发给所有采集端的基础上报间隔，允许范围 `5s` 到 `300s` |

### 服务端执行的探测 {#hub-probes}

| 环境变量 | 文件键 | 参数 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_HUB_PROBE_ALLOW` | `hub_probe_allow` | `--hub-probe-allow` | `any` | 服务端自己可以探测的目标：`any`、`local`、`none`，或逗号分隔的 CIDR、IP 地址和主机名，写法与采集端的 `OVP_PROBE_ALLOW` 相同。在服务端上，`any` 不包含云元数据网段 `169.254.0.0/16` 和 `fd00:ec2::/64`，要探测它们必须以 CIDR 或 IP 地址明确列出。列出主机名不能打开它们：在 `any` 下，每个主机名都按它解析出的地址检查 |
| `OVP_HUB_PROBE_WRITE` | `probe_write` | `--probe-write` | `false` | 允许服务端执行的多步骤探测发送 `POST`、`PUT`、`DELETE`、请求体以及从前面步骤提取的值。关闭时只发送不带请求体的 `GET` 和 `HEAD`。开启后，任何操作员都能让服务端向 `OVP_HUB_PROBE_ALLOW` 允许的一切目标发送写请求，在 `any` 下包括服务端主机本机回环地址上无需认证的管理接口（例如 `127.0.0.1:2375` 上的 Docker 接口，等同于主机的 root）：只要开启它，就请把 `OVP_HUB_PROBE_ALLOW` 收窄到这些探测需要的目标 |

这类探测由操作员在面板的**探测**页创建（选择在服务端执行），或通过接口创建（`POST /api/v1/probes`），见[探测](/zh/guide/alerts#探测)。在默认的 `any` 下，服务端探测可以访问服务端自己能访问的一切：服务端本机回环地址上的服务（例如 `127.0.0.1` 上它自己的接口）以及它所在的局域网，只排除云元数据网段。探测结果、延迟和简短的失败详情对所有用户可见，如果不希望操作员借此探查服务端所在的网络，请设为 `local`、一个列表或 `none`。`domain` 和 `push` 探测不受 `OVP_HUB_PROBE_ALLOW` 约束：`domain` 探测只通过 HTTPS 访问公网地址上的 RDAP 服务器，`push` 探测不发起任何连接。

服务端的 ICMP 探测使用非特权 ICMP 套接字，不需要额外权限，但在 Linux 上服务端进程所在的组必须落在 `net.ipv4.ping_group_range` 范围内。Docker 镜像以 UID/GID `10001` 运行；使用桥接网络的容器由 Docker 给出完整范围，使用 `network_mode: host` 时沿用宿主机的设置。不满足时，服务端执行的 ICMP 探测失败，详情为 `icmp: not available on this host`。

`domain` 探测不使用 `HTTP_PROXY`、`HTTPS_PROXY` 环境变量，所以只能经代理访问互联网的服务端无法执行它。每次查询都会让 rdap.org 和该域名的注册局知道被监控的是哪个域名。

### 备份

| 环境变量 | 文件键 | 参数 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_BACKUP_DIR` | `backup.dir` | `--backup-dir` | `<data_dir>/backups` | 定时备份的写入位置 |
| `OVP_BACKUP_INTERVAL` | `backup.interval` | `--backup-interval` | `24h` | 两次定时备份之间的间隔，`0` 表示关闭 |
| `OVP_BACKUP_KEEP` | `backup.keep` | `--backup-keep` | `7` | 保留的备份份数，至少为 `1` |
| `OVP_BACKUP_S3_ENDPOINT` | `backup.s3.endpoint` | 无 | 空 | S3 兼容存储的地址，如 `https://s3.eu-central-1.amazonaws.com` 或 `https://minio.lan:9000`，只能包含协议、主机和端口。它和存储桶都为空时不启用 S3 备份。只有回环地址的主机，或者设置了 `s3_allow_http` 时，才能用明文 `http`。见 [S3 备份](#s3-backup) |
| `OVP_BACKUP_S3_REGION` | `backup.s3.region` | 无 | 空 | 区域（服务商需要时填写） |
| `OVP_BACKUP_S3_BUCKET` | `backup.s3.bucket` | 无 | 空 | 存储桶名称（需事先建好） |
| `OVP_BACKUP_S3_PREFIX` | `backup.s3.prefix` | 无 | 空 | 对象键前缀，如填 `hub` 则保存为 `hub/ovp-YYYYMMDD-HHMMSS.db`。为空时备份放在存储桶的最顶层 |
| `OVP_BACKUP_S3_ACCESS_KEY` | `backup.s3.access_key` | 无 | 空 | 访问密钥 ID |
| `OVP_BACKUP_S3_SECRET_KEY` | `backup.s3.secret_key` | 无 | 空 | 访问密钥。建议用环境变量而不是写进配置文件 |
| `OVP_BACKUP_S3_KEEP` | `backup.s3.keep` | 无 | `30` | 存储桶中保留的备份份数，至少为 `1` |
| `OVP_S3_ALLOW_HTTP` | `s3_allow_http` | `--s3-allow-http` | `false` | 允许 S3 地址对回环以外的主机使用明文 `http`，例如局域网中的 MinIO。此时备份（也就是整个数据库）以不加密的方式传输。S3 备份已启用、且地址是指向这类主机的明文 `http` 时，服务端每次启动都会记录一条警告 |

`backup.s3.*` 各项没有命令行参数，只从配置文件和环境变量读取：面板和接口都不能修改它们，服务端也从不把密钥存进数据库。

### 密钥

| 环境变量 | 文件键 | 参数 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_MASTER_KEY` | 无（只能用环境变量） | 无 | 空 | 32 字节主密钥的 Base64。为空时使用 `<data_dir>/master.key`，该文件在首次启动时生成，只有运行服务端的账户可以访问（Linux 和 macOS 上权限为 `0600`，Windows 上是受限的 ACL） |

### 更新与日志

| 环境变量 | 文件键 | 参数 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_UPDATE_CHECK` | `update.check` | `--update-check` | `true` | 是否从 GitHub Releases 检查新版本。关闭后，服务端也只向采集端提供不高于自身版本的采集端，并且无法获取 v0.4 及更新的采集端在推送升级时所需的签名清单，见[检查更新](/zh/guide/update-checks)和[服务端从哪里取得签名清单](/zh/guide/update-checks#signed-list) |
| `OVP_GITHUB_MIRROR` | `update.github_mirror` | `--github-mirror` | 空 | 从 GitHub 下载时使用的镜像前缀 |
| `OVP_LOG_LEVEL` | `log_level` | `--log-level` | `info` | `debug`、`info`、`warn` 或 `error` |

布尔值参数的取值要写在等号后面：`--update-check=false`。

### 安装方式

`OVP_INSTALL_TYPE` 取值为 `docker`、`package`，或者不设置（表示直接使用二进制）。Docker 镜像会把它设为 `docker`。取值为 `docker` 或 `package` 时，服务端不会替换自身的二进制，因为二进制归镜像或包管理器管理，面板的**关于**页会提示通过它们升级。`docker` 方式还会把 `data_dir` 的默认值设为 `/data`。通常不需要自己设置它。未设置时，如果服务端二进制位于包管理器的目录中（Homebrew 的 `Caskroom` 或 `Cellar`，Scoop 的 `scoop\apps`，WinGet 的 `WinGet\Packages` 或 `WinGet\Links`），或者在 Windows 上它旁边有记录 Scoop 或 WinGet 的文件 `ovp-hub.exe.managed-by`，也算作 `package`。服务端没有发布到这些包管理器，所以只有你自己把它放在那里时才有影响。未设置时，服务端还读取可执行文件旁的标记文件 `.install-type`（内容为 `package`；只有当它是普通文件、归 root 或所在目录的所有者所有，且所在目录归 root 或可执行文件的所有者所有、其他用户不可写时才算数）：为 community-scripts 准备的 Proxmox VE 脚本副本会安装它，因此那里的 `ovp-hub update` 不替换程序。本仓库的 [Proxmox VE 脚本](/zh/guide/install-proxmox)安装的服务端是普通的二进制安装。

## 配置文件示例

```yaml
listen: ":4399"
public_url: https://mon.example.com
trusted_proxies: 127.0.0.1/32
hub_probe_allow: any
report_interval: 30s

retention:
  raw: 24h
  m1: 168h
  h1: 8760h
  alerts: 2160h
  audit: 4320h

min_free_mb: 200

backup:
  interval: 24h
  keep: 7

update:
  check: true

log_level: info
```

用 `deploy/install-hub.sh` 安装时，服务改为从 `/etc/ovp-hub/ovp-hub.env` 读取环境变量，systemd 单元已经设置了 `OVP_DATA_DIR=/var/lib/ovp-hub`。修改该文件后需要重启服务。

## 放在反向代理后面

在服务端设置 `OVP_PUBLIC_URL` 和 `OVP_TRUSTED_PROXIES`。不设置 `public_url` 时，安装命令由代理转发过来的 `Host` 请求头生成，通知也不带链接。面板还会接受 `Origin` 为 `public_url` 所在主机的写操作请求，所以代理改写了 `Host` 而又没有设置它时，面板上的操作可能被拒绝。不设置 `trusted_proxies` 时，服务端会忽略 `X-Forwarded-*` 请求头：它看不出请求是通过 HTTPS 到达的，并且把每个客户端都当成代理本身。公开状态页的所有访客因此共用每分钟 60 次的额度（见[限流](/zh/guide/status-pages#rate-limit)），[单点登录](/zh/guide/sso#rate-limits)的几个路径也是这样。

代理还需要对两个路径做特殊处理：

- `/ws/agent` 是长时间保持的 WebSocket 连接。需要转发 `Upgrade` 和 `Connection` 请求头，并允许较长的空闲时间。
- `/api/v1/stream` 以服务器推送事件的方式传送实时更新，需要关闭代理对它的缓冲。

绑定了[独立域名](/zh/guide/status-pages#custom-domains)的状态页按 `Host` 请求头识别，代理必须原样转发它；服务端从不读取 `X-Forwarded-Host`。这个域名的 HTTPS 也由代理提供。

心跳探测的心跳地址 `/api/v1/push/<令牌>` 把唯一的凭据放在路径中，所以代理的访问日志会记下这些令牌。请在访问日志中排除这个路径，或者像保管令牌一样保管访问日志。

仓库中的 [`deploy/nginx.conf.example`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/nginx.conf.example) 是一份带 TLS 的完整 nginx 配置，已经包含以上全部处理。

## 主密钥

通知渠道的密钥、两步验证的密钥和 OIDC 客户端密钥在写入数据库之前，都用主密钥加密，所以数据库文件泄露不会暴露它们。

- 默认情况下，主密钥是数据目录中的 `master.key` 文件。
- 如果不想把密钥放在数据目录里，可以自行生成并通过 `OVP_MASTER_KEY` 传入：

  ```sh
  openssl rand -base64 32
  ```

- 主密钥不会包含在数据库备份中，请另行保存一份。如果丢失，数据库仍能打开，但渠道密钥和 OIDC 客户端密钥需要重新填写，用户需要重新设置两步验证。在此之前，启用了两步验证的用户完全无法登录：管理员要先用 `ovp-hub user disable-totp <name>` 为他们逐个关闭两步验证。
- [按设备流量](/zh/guide/router-clients#mac-masking)中隐藏 MAC 后的客户端标识，用从主密钥派生的密钥计算。换了主密钥，这些标识就会改变，脚本之前保存的标识随之失效。

## 备份

备份是数据库的一致性快照，文件名为 `ovp-YYYYMMDD-HHMMSS.db`（UTC 时间）。定时备份写入备份目录，超过 `backup.keep` 份时删除最旧的。管理员可以在**设置 → 系统**中点击**立即备份**并下载备份；`ovp-hub backup <file>` 可以立即写出一份，服务端运行时也可以执行。配置了 [S3 备份](#s3-backup)后，每次定时备份和每次**立即备份**还会上传到存储桶；`ovp-hub backup <file>` 写出的文件不上传。

## S3 备份 {#s3-backup}

每次本地备份成功后（定时备份，或者用**立即备份**即 `POST /api/v1/system/backups` 触发），服务端把同一个文件上传到 S3 兼容的存储桶，然后删除那里较旧的备份，只保留最新的 `backup.s3.keep` 份。只有直接位于前缀下、名为 `ovp-YYYYMMDD-HHMMSS.db` 的对象会被清理。上传失败不影响本地备份；失败会写入日志和审计日志（`backup.s3_upload_fail`，清理旧备份失败时为 `backup.s3_prune_fail`），并可通过 `GET /api/v1/system/s3` 查看。

备份不包含 `master.key`。请另行保存它，否则恢复后无法解密通知渠道密钥、两步验证密钥和 OIDC 客户端密钥。

示例（密钥放在环境变量 `OVP_BACKUP_S3_ACCESS_KEY`、`OVP_BACKUP_S3_SECRET_KEY` 中，而不写进文件）：

```yaml
backup:
  interval: 24h
  keep: 7
  s3:
    endpoint: https://s3.eu-central-1.amazonaws.com
    region: eu-central-1
    bucket: ovp-backups
    prefix: hub
    keep: 30
```

### 配置与启动检查

- `backup.s3.endpoint` 和 `backup.s3.bucket` 都为空时，不启用 S3 备份。只要设置了其中一个，服务端就在启动时检查整节配置：地址无效，或者地址、存储桶、访问密钥 ID、访问密钥中有任何一项缺失时，拒绝启动，并在错误中指明是哪一项。如果只设置了区域、前缀或密钥，S3 备份保持关闭，服务端记录一条警告。
- 地址写作 `https://host[:port]`，或者 `host[:port]`（同样表示 HTTPS），只能包含协议、主机和端口，不能有路径、查询串或用户名密码。存储桶写在 `backup.s3.bucket` 中。云元数据地址（`169.254.0.0/16`、`fd00:ec2::/64`）会被拒绝，主机名解析到这些地址时也一样。
- 明文 `http://` 只接受 `localhost`、`127.0.0.0/8` 和 `::1`。其他主机（例如局域网中的 MinIO）请给存储服务配置 TLS，或者设置 `s3_allow_http`（`OVP_S3_ALLOW_HTTP=true`、`--s3-allow-http=true`）。设置后备份以不加密的方式经过网络；只要它在起作用（即地址是指向非回环主机的明文 `http`），服务端每次启动都会记录一条警告。（访问密钥本身从不发送：请求使用 AWS Signature Version 4 签名。）
- 服务端信任系统的 CA 证书，没有给 S3 单独指定 CA 的选项。存储服务使用私有 CA 签发的证书时，请把该 CA 加入系统的信任库。在 Linux 上也可以用 `SSL_CERT_FILE` 指定一个 PEM 证书包；它会取代系统的证书包，所以如果服务端的其他连接还需要公共 CA，请一并放进去。
- 服务端访问 S3 时使用 `HTTPS_PROXY`、`HTTP_PROXY` 和 `NO_PROXY` 指定的代理。经过代理时，对云元数据地址的拒绝只覆盖代理本身的地址和直接写在地址中的元数据地址，不覆盖代理把主机名解析出的地址。
- 对象键为 `<前缀>/ovp-YYYYMMDD-HHMMSS.db`。前缀两端的斜杠会被忽略；前缀为空时备份放在存储桶的最顶层。存储桶必须事先建好。

### 上传

- 上传在后台进行，一次只传一个；发起备份的请求不等待上传完成。上传进行期间又完成了几份备份时，接下来只上传其中最新的一份，服务端会在日志中说明跳过了其余的。服务端关闭时，正在进行的上传被取消并记为失败，等待中的上传被丢弃并记录日志。无论哪种情况，本地备份都会保留。
- 可以上传最大 256 GiB 的文件，超过 16 MiB 的文件分段上传。一次上传加上随后的清理最多用时 2 小时，这通常是更紧的限制：100 Mbit/s 的带宽在 2 小时内大约能传 90 GB（84 GiB），256 GiB 则需要持续 300 Mbit/s 以上。
- 上传被中途打断时（例如服务端进程被强行结束），存储桶里可能留下已经上传的分段。它们不出现在对象列表中，但占用存储并计费。请给存储桶加一条清理未完成分段上传的生命周期规则（`AbortIncompleteMultipartUpload`，例如 1 天后）。
- 错误信息会被清理和截短，其中的密钥和地址会被替换为 `***`。

### 清理

每次上传后，服务端列出前缀下的对象，删除超出 `backup.s3.keep` 的最旧备份。它只考虑键恰好为 `<前缀>/ovp-YYYYMMDD-HHMMSS.db` 且日期时间有效的对象，并按这个时间排序。更深层的键、其他名称和其他前缀从不触及，刚上传的那份也从不删除，即使存在名称更晚的对象。列出的对象中，键以 `<前缀>/ovp-` 开头的超过 100,000 个时，清理停止，不删除任何对象。

- **每个服务端使用自己的前缀。** 两个服务端写入同一个存储桶的同一个前缀时会删掉对方的备份：每个服务端都只保留所有备份中最新的 `backup.s3.keep` 份。
- **开启了版本控制的存储桶**会把服务端删除的对象保留为非当前版本，这些版本会一直占用存储并计费，直到生命周期规则（`NoncurrentVersionExpiration`）让它们过期。
- **开启了对象锁定的存储桶**会拒绝删除。上传仍然成功，但每次清理都会失败，并在审计日志中写入 `backup.s3_prune_fail`。这种情况请改用生命周期规则，并把 `backup.s3.keep` 设得大一些。

### 状态

`GET /api/v1/system/s3`（管理员）返回 `configured`、`endpoint`（只有协议和主机）、`region`、`bucket`、`prefix`、`keep`、`last_upload_at`（Unix 毫秒，`0` 表示还没有过）、`last_object` 和 `last_error`（成功后为空），从不返回密钥。S3 备份关闭时，`configured` 为 `false`，地址、区域、存储桶和前缀为空，但 `last_*` 字段仍可能显示以前的结果。面板在**设置 → 系统**的 **S3 备份**卡片中只读显示同样的状态（管理员）：不含密钥的设置、最近一次上传与对象，以及最近的错误。端点是明文 `http` 时会标为未加密。

### 建议

- 备份就是整个数据库：用户名、密码哈希、加密后的密钥、带客户端地址的审计日志，以及全部监控数据。请使用私有存储桶并开启服务端加密，密钥只授予列出该存储桶、写入和删除其中对象、中止分段上传的权限。
- 把 `backup.s3.secret_key` 放在环境变量（`OVP_BACKUP_S3_SECRET_KEY`）中，例如脚本安装时放在 `/etc/ovp-hub/ovp-hub.env` 里，而不是写进 `config.yaml`。
- 到目前为止，上传只在测试套件内置的 S3 测试服务上测试过，还没有在 AWS S3、MinIO 或其他服务商上验证。客户端每次上传都附带 CRC32C 校验和，有些 S3 兼容存储可能不接受；配置好之后，请确认第一次上传成功（状态中的 `last_object`）。

## 命令

```
ovp-hub serve                        启动服务（默认子命令）
ovp-hub version                      版本与联系方式
ovp-hub update                       从 GitHub 检查并升级本程序（--check 只检查）
ovp-hub user reset-password <name>   重置密码，输出一次性临时密码
ovp-hub user disable-totp <name>     关闭某个用户的两步验证
ovp-hub backup <file>                立即把数据库备份到文件
ovp-hub doctor                       检查数据目录、主密钥、数据库完整性、磁盘空间和备份
```

脚本安装时，请以 `ovp-hub` 服务用户执行 `update`、`user`、`backup` 和 `doctor`，例如 `sudo -u ovp-hub /opt/ovp-hub/ovp-hub user reset-password admin` 或 `sudo -u ovp-hub /opt/ovp-hub/ovp-hub update`。请写出完整路径：在 RHEL 等系统上，`sudo` 只在它的 `secure_path` 中查找命令，而其中不包含 `/usr/local/bin`，脚本正是把 `ovp-hub` 链接放在那里。没有 `sudo` 时，改用 `su -s /bin/sh ovp-hub -c '<命令>'`；如果 `doas` 配置为允许 root 使用，也可以用 `doas -u ovp-hub`。服务用户拥有 `/opt/ovp-hub`，以便服务端自我升级，因此它有可能替换过二进制：以 root 运行时，如果二进制（或它所在的目录）不属于 root，或者可被所属组或其他用户写入，这些命令会拒绝运行，除非加上 `--force`。`serve` 不做这项检查：systemd 单元以服务用户运行它，所以不要手动以 root 启动它。通过 `sudo -u` 运行时，这些命令不会读取 `/etc/ovp-hub/ovp-hub.env`，systemd 只把这个文件传给服务。如果你在其中设置了 `OVP_DATA_DIR`、`OVP_MASTER_KEY` 或其他设置，也要传给命令，例如先读入这个文件（服务用户可以读取它）：`sudo -u ovp-hub sh -c 'set -a; . /etc/ovp-hub/ovp-hub.env; exec /opt/ovp-hub/ovp-hub doctor'`。以服务用户运行 `backup` 时，目标文件要放在该用户可写的目录里，例如备份目录。Docker 容器本身就以非 root 用户运行，所以那里不做这项检查。

读取配置的命令（`user`、`backup`、`doctor` 和 `update`）都接受 `serve` 的参数，所以 `--data-dir` 和 `--config` 在这些命令里都能用；`version` 会忽略参数。`user`、`backup` 和 `doctor` 直接打开数据目录，所以要给它们指定与运行中的服务端相同的数据目录。在 Docker 里已经设好了，直接执行，例如：

```sh
docker exec -it ovp-hub /opt/ovp-hub/ovp-hub user reset-password admin
```

`ovp-hub update` 在替换二进制之前，会校验发布版本 `SHA256SUMS` 的 Ed25519 签名。升级后需要重启服务。

其余管理操作都在网页面板或 [REST 接口](/zh/api/)中完成。

## 值得了解的路径

| 路径 | 用途 |
|---|---|
| `/healthz` | 存活检查，供负载均衡和容器健康检查使用 |
| `/ws/agent` | 采集端的接入地址（WebSocket），反向代理需要放行协议升级 |
| `/api/v1/stream` | 面板的实时更新（SSE），反向代理不能缓冲它 |
| `/api/v1/push/<令牌>` | 心跳探测的心跳（`GET` 或 `POST`，不需要登录；`HEAD` 返回 `405`），见[心跳探测](/zh/guide/alerts#heartbeat-push-probes) |
| `/install.sh`、`/install.ps1` | 已填好服务端地址的采集端安装脚本 |
| `/dl/` | 采集端二进制和 `SHA256SUMS`，供安装脚本和采集端升级使用。校验清单由服务端自己生成，没有签名，所以请给服务端配置 `https` 地址。v0.4 及更新的采集端则按发布的签名清单校验推送的升级（见[推送升级的签名校验](/zh/guide/update-checks#signed-push)） |
| `/metrics` | 以 Prometheus 格式导出最新的值，需要 API 令牌，见 [Prometheus](/zh/guide/prometheus) |
| `/api/v1/auth/providers` | 登录页需要的登录方式，不需要登录：密码登录是否只限管理员、是否开启了[单点登录](/zh/guide/sso)以及它的按钮文字 |
| `/api/v1/auth/oidc/start`、`/api/v1/auth/oidc/callback` | [单点登录](/zh/guide/sso)。在身份提供方登记回调地址 `<public_url>/api/v1/auth/oidc/callback` |
| `/status/<slug>`、`/api/v1/public/status/<slug>` | 已发布的[状态页](/zh/guide/status-pages)及其 JSON 和徽章，不需要登录。JSON 和徽章按客户端每分钟限 60 次 |
