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
| `OVP_TRUSTED_PROXIES` | `trusted_proxies` | `--trusted-proxies` | 空 | 逗号分隔的 CIDR 网段或单个 IP 地址。只有来自这些地址的请求，其 `X-Forwarded-*` 请求头才被信任。放在反向代理或 CDN 后面时必须设置，否则每个客户端看起来都是代理本身：登录锁定按代理计算，状态页的所有访客共用一份限流额度 |

### 存储与保留期

| 环境变量 | 文件键 | 参数 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_DATA_DIR` | `data_dir` | `--data-dir` | Linux 为 `/var/lib/ovp-hub`，Docker 为 `/data`，macOS 为 `/usr/local/var/ovp-hub`，Windows 为 `%ProgramData%\OmniViewPlus\hub` | 存放数据库、主密钥、备份和采集端二进制的目录；创建首个管理员之前还存放一次性安装码 |
| `OVP_RETENTION_RAW` | `retention.raw` | `--retention-raw` | `24h` | 原始样本和原始探测结果的保留时间，不得短于 `2h` |
| `OVP_RETENTION_1M` | `retention.m1` | `--retention-1m` | `168h` | 1 分钟均值的保留时间，不得短于 `48h` |
| `OVP_RETENTION_1H` | `retention.h1` | `--retention-1h` | `8760h` | 1 小时均值的保留时间，不得短于 `retention.m1` |
| `OVP_RETENTION_ALERTS` | `retention.alerts` | `--retention-alerts` | `2160h` | 已恢复告警的保留时间，必须大于 0 |
| `OVP_RETENTION_AUDIT` | `retention.audit` | `--retention-audit` | `4320h` | 审计日志的保留时间，必须大于 0 |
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

这类探测由操作员通过接口创建（`POST /api/v1/probes`），见[探测](/zh/guide/alerts#探测)。在默认的 `any` 下，服务端探测可以访问服务端自己能访问的一切：服务端本机回环地址上的服务（例如 `127.0.0.1` 上它自己的接口）以及它所在的局域网，只排除云元数据网段。探测结果、延迟和简短的失败详情对所有用户可见，如果不希望操作员借此探查服务端所在的网络，请设为 `local`、一个列表或 `none`。`domain` 和 `push` 探测不受 `OVP_HUB_PROBE_ALLOW` 约束：`domain` 探测只通过 HTTPS 访问公网地址上的 RDAP 服务器，`push` 探测不发起任何连接。

服务端的 ICMP 探测使用非特权 ICMP 套接字，不需要额外权限，但在 Linux 上服务端进程所在的组必须落在 `net.ipv4.ping_group_range` 范围内。Docker 镜像以 UID/GID `10001` 运行；使用桥接网络的容器由 Docker 给出完整范围，使用 `network_mode: host` 时沿用宿主机的设置。不满足时，服务端执行的 ICMP 探测失败，详情为 `icmp: not available on this host`。

`domain` 探测不使用 `HTTP_PROXY`、`HTTPS_PROXY` 环境变量，所以只能经代理访问互联网的服务端无法执行它。每次查询都会让 rdap.org 和该域名的注册局知道被监控的是哪个域名。

### 备份

| 环境变量 | 文件键 | 参数 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_BACKUP_DIR` | `backup.dir` | `--backup-dir` | `<data_dir>/backups` | 定时备份的写入位置 |
| `OVP_BACKUP_INTERVAL` | `backup.interval` | `--backup-interval` | `24h` | 两次定时备份之间的间隔，`0` 表示关闭 |
| `OVP_BACKUP_KEEP` | `backup.keep` | `--backup-keep` | `7` | 保留的备份份数，至少为 `1` |

### 密钥

| 环境变量 | 文件键 | 参数 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_MASTER_KEY` | 无（只能用环境变量） | 无 | 空 | 32 字节主密钥的 Base64。为空时使用 `<data_dir>/master.key`，该文件在首次启动时生成，只有运行服务端的账户可以访问（Linux 和 macOS 上权限为 `0600`，Windows 上是受限的 ACL） |

### 更新与日志

| 环境变量 | 文件键 | 参数 | 默认值 | 说明 |
|---|---|---|---|---|
| `OVP_UPDATE_CHECK` | `update.check` | `--update-check` | `true` | 是否从 GitHub Releases 检查新版本。关闭后，服务端也只向采集端提供不高于自身版本的采集端，见[检查更新](/zh/guide/update-checks) |
| `OVP_GITHUB_MIRROR` | `update.github_mirror` | `--github-mirror` | 空 | 从 GitHub 下载时使用的镜像前缀 |
| `OVP_LOG_LEVEL` | `log_level` | `--log-level` | `info` | `debug`、`info`、`warn` 或 `error` |

布尔值参数的取值要写在等号后面：`--update-check=false`。

### 安装方式

`OVP_INSTALL_TYPE` 取值为 `docker`、`package`，或者不设置（表示直接使用二进制）。Docker 镜像会把它设为 `docker`。取值为 `docker` 或 `package` 时，服务端不会替换自身的二进制，因为二进制归镜像或包管理器管理，面板的**关于**页会提示通过它们升级。`docker` 方式还会把 `data_dir` 的默认值设为 `/data`。通常不需要自己设置它。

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

在服务端设置 `OVP_PUBLIC_URL` 和 `OVP_TRUSTED_PROXIES`。不设置 `public_url` 时，安装命令由代理转发过来的 `Host` 请求头生成，通知也不带链接。面板还会接受 `Origin` 为 `public_url` 所在主机的写操作请求，所以代理改写了 `Host` 而又没有设置它时，面板上的操作可能被拒绝。不设置 `trusted_proxies` 时，服务端会忽略 `X-Forwarded-*` 请求头：它看不出请求是通过 HTTPS 到达的，并且把每个客户端都当成代理本身。公开状态页的所有访客因此共用每分钟 60 次的额度（见[限流](/zh/guide/status-pages#rate-limit)）。

代理还需要对两个路径做特殊处理：

- `/ws/agent` 是长时间保持的 WebSocket 连接。需要转发 `Upgrade` 和 `Connection` 请求头，并允许较长的空闲时间。
- `/api/v1/stream` 以服务器推送事件的方式传送实时更新，需要关闭代理对它的缓冲。

绑定了[独立域名](/zh/guide/status-pages#custom-domains)的状态页按 `Host` 请求头识别，代理必须原样转发它；服务端从不读取 `X-Forwarded-Host`。这个域名的 HTTPS 也由代理提供。

心跳探测的心跳地址 `/api/v1/push/<令牌>` 把唯一的凭据放在路径中，所以代理的访问日志会记下这些令牌。请在访问日志中排除这个路径，或者像保管令牌一样保管访问日志。

仓库中的 [`deploy/nginx.conf.example`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/nginx.conf.example) 是一份带 TLS 的完整 nginx 配置，已经包含以上全部处理。

## 主密钥

通知渠道的密钥和两步验证的密钥在写入数据库之前，都用主密钥加密，所以数据库文件泄露不会暴露它们。

- 默认情况下，主密钥是数据目录中的 `master.key` 文件。
- 如果不想把密钥放在数据目录里，可以自行生成并通过 `OVP_MASTER_KEY` 传入：

  ```sh
  openssl rand -base64 32
  ```

- 主密钥不会包含在数据库备份中，请另行保存一份。如果丢失，数据库仍能打开，但渠道密钥需要重新填写，用户需要重新设置两步验证。在此之前，启用了两步验证的用户完全无法登录：管理员要先用 `ovp-hub user disable-totp <name>` 为他们逐个关闭两步验证。

## 备份

备份是数据库的一致性快照，文件名为 `ovp-YYYYMMDD-HHMMSS.db`（UTC 时间）。定时备份写入备份目录，超过 `backup.keep` 份时删除最旧的。管理员可以在**设置 → 系统**中点击**立即备份**并下载备份；`ovp-hub backup <file>` 可以立即写出一份，服务端运行时也可以执行。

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
| `/dl/` | 采集端二进制和 `SHA256SUMS`，供安装脚本和采集端升级使用。校验清单由服务端自己生成，没有签名，所以请给服务端配置 `https` 地址 |
| `/status/<slug>`、`/api/v1/public/status/<slug>` | 已发布的[状态页](/zh/guide/status-pages)及其 JSON 和徽章，不需要登录。JSON 和徽章按客户端每分钟限 60 次 |
