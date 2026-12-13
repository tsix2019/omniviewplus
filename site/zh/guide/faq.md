# 常见问题

## 有远程终端、文件管理或远程执行命令的功能吗？

没有，以后也不会有。采集端只上报指标、执行你配置的探测，不执行服务端下发的命令。监控采集端里的远程 Shell 正是攻击者想要的东西，带这类功能的工具曾被当作远控木马滥用。不做这类功能，就没有可被滥用的命令通道。从服务端推送的采集端升级是另一条路径：从 v0.4 起，只有用项目发布密钥签名、且比当前版本新的发布，采集端才会安装（见[推送升级的签名校验](/zh/guide/update-checks#signed-push)），所以服务端无法推送自制的二进制。即便如此，服务端管理着你的机器，仍请保护好它。

## 需要开放哪些端口？

只需要服务端的端口，默认 `4399`。采集端通过 WebSocket 主动连到服务端，自身不监听任何端口，除非你为某个采集端开启了可选的[本机 Prometheus 端点](/zh/reference/agent-config#metrics)（`metrics_listen`）。

## 怎样把服务端放在反向代理后面？

把全部请求转发到 `4399` 端口，并确保代理放行 WebSocket 连接（`/ws/agent`），且不缓冲事件流（`/api/v1/stream`）。然后设置：

- `OVP_PUBLIC_URL`：对外地址，例如 `https://mon.example.com`
- `OVP_TRUSTED_PROXIES`：代理所在的网段，服务端只信任来自这些网段的 `X-Forwarded-*` 请求头

仓库的 [`deploy/` 目录](https://github.com/tsix2019/omniviewplus/tree/main/deploy)中有 nginx 示例。服务端也可以用 `OVP_TLS_CERT` 和 `OVP_TLS_KEY` 直接提供 TLS。详见[服务端配置](/zh/reference/hub-config)。

## 服务端为什么记录了关于可信代理的警告？ {#trusted-proxies-warning}

因为 `OVP_TRUSTED_PROXIES` 为空，服务端忽略 `X-Forwarded-*` 请求头，把每个请求的来源地址当作客户端地址。放在反向代理后面时，每个访客看起来都是代理本身：登录失败导致的锁定会锁住所有人，状态页和单点登录的所有访客共用一份限流额度。服务端在以下两种情况下给出警告，每种在每次启动后最多一次：

- 启动时，`OVP_PUBLIC_URL` 以 `https://` 开头但 `OVP_TLS_CERT` 为空，说明 TLS 由服务端前面的代理处理："public_url is https but the hub serves plain http and trusts no proxy"。
- 第一个带有 `X-Forwarded-For` 或 `X-Forwarded-Proto` 请求头的请求到达时，警告中写明它来自的地址："a request carried X-Forwarded-* headers, which are ignored because no proxy is trusted"。

如果服务端在代理后面，把 `OVP_TRUSTED_PROXIES` 设为代理的地址或网段（代理在同一台机器上时为 `127.0.0.1/32`）并重启。如果不在代理后面，第二条警告说明某个客户端自己发送了这些请求头；任何人都可以这样做，服务端会忽略它们，这条警告也可以忽略。

## 服务端用的是自签证书，怎样让采集端信任它？

用 `OVP_CA_FILE`（或 `--ca-file`）让采集端指向你的 CA 证书。这个证书会在系统自带证书之外额外被信任。见[采集端配置](/zh/reference/agent-config)。

## 装好采集端后设备一直离线，该检查什么？

1. 在机器上运行 `ovp-agent diagnose`。在 systemd 或 OpenRC 下，请以采集端的服务用户运行，看到的就是服务所见的结果：`sudo -u ovp-agent /opt/ovp-agent/ovp-agent diagnose`。以自己的用户运行时，请加上 `--config /dev/null`：只有 root 和服务用户可以读取配置文件，而 `diagnose` 不需要令牌。在 OpenRC 下，以及 v0.4 之前安装、尚未转换的 systemd 安装中，不要以 root 运行：和 `install`、`uninstall`、`update` 一样，以 root 运行的 `diagnose` 在那里会拒绝运行已安装的二进制，因为服务用户可能替换过它。不要为这个二进制加上 `--force`，见[以 root 身份运行采集端](/zh/guide/install-script#root-and-force)。v0.4 起的 systemd 上二进制属于 root，`sudo /opt/ovp-agent/ovp-agent diagnose` 也可以运行，但以服务用户运行仍最能反映服务能访问到什么。它会输出一次采集的结果、本平台无法提供的指标和硬件清单。它不会连接服务端，所以只能确认采集是否正常，不能确认连接是否正常。
2. 查看采集端的日志（systemd 下用 `journalctl -u ovp-agent`）。服务端拒绝令牌时采集端会记录下来，此后每 5 分钟才重试一次。
3. 确认这台机器能访问 `OVP_HUB` 指定的服务端地址，并且信任服务端的证书（见上一个问题）。
4. 如果轮换过设备令牌或删除过设备，请用新的令牌重新安装，或在修正配置后重启采集端。

## 为什么有的指标显示「不支持」而不是数字？

采集端会告诉服务端本平台无法提供哪些指标，面板把它们显示为「不支持」而不是 0。Windows 上没有负载均值；Windows 和 macOS 上没有磁盘繁忙度。温度、GPU、SMART、存储池、容器和系统服务需要相应的硬件、工具或权限，很多机器并不具备；尤其是容器和 SMART，在 systemd 下要在安装时允许之后才会有数据（见[容器与 SMART 数据的访问权限](/zh/reference/agent-config#privileges)）。`ovp-agent diagnose`（按上一个问题中的方式运行）会列出你的机器无法提供的指标及原因。

## 忘记密码或丢失了验证器怎么办？

能在服务端所在机器上执行命令的人，可以用命令行重置。脚本安装时，请以 `ovp-hub` 服务用户执行这些命令：

```sh
sudo -u ovp-hub /opt/ovp-hub/ovp-hub user reset-password <name>   # 输出一次性的临时密码
sudo -u ovp-hub /opt/ovp-hub/ovp-hub user disable-totp <name>     # 关闭该用户的两步验证
```

服务用户拥有 `/opt/ovp-hub`，以便服务端自我升级，因此它有可能替换过二进制。所以以 root 运行时，`ovp-hub update`、`user`、`backup` 和 `doctor` 会拒绝运行这个二进制，除非加上 `--force`。请写出完整路径 `/opt/ovp-hub/ovp-hub`：在 RHEL 等系统上，`sudo` 只在它的 `secure_path` 中查找命令，而其中不包含 `/usr/local/bin`。没有 `sudo` 时，改用 `su -s /bin/sh ovp-hub -c '<命令>'`；如果 `doas` 配置为允许 root 使用，也可以用 `doas -u ovp-hub <命令>`。

`reset-password` 只显示一次临时密码，结束该用户的所有会话，解除该用户名的登录锁定，并要求下次登录时设置新密码。`disable-totp` 同样会解除锁定。两者都立即生效，服务端正在运行时也一样。这两个命令直接打开数据目录，所以要使用与服务端相同的设置（例如 `--data-dir`）。通过 `sudo -u` 运行时，它们不会读取 `/etc/ovp-hub/ovp-hub.env`，systemd 只把这个文件传给服务。如果你在其中设置了 `OVP_DATA_DIR` 或 `OVP_MASTER_KEY`，也要传给命令，例如先读入这个文件（服务用户可以读取它）：`sudo -u ovp-hub sh -c 'set -a; . /etc/ovp-hub/ovp-hub.env; exec /opt/ovp-hub/ovp-hub user reset-password <name>'`。使用 Docker 时在容器内执行：

```sh
docker exec -it ovp-hub /opt/ovp-hub/ovp-hub user reset-password <name>
```

如果你还能登录，也可以在面板中用密码加当前验证码（或恢复码）关闭两步验证。刚刚用于登录的验证码不能再用，请等待下一个。

## 为什么我的登录被锁定了？

15 分钟内连续 5 次登录失败，会把该用户名锁定 15 分钟，同一限制也分别适用于每个 IP 地址。用户名被锁定期间，即使密码正确也会被拒绝，直到时间结束，除非管理员解除锁定：`ovp-hub user reset-password` 和 `ovp-hub user disable-totp`（见上一个问题）会立即解除，服务端正在运行时也一样；在**设置 → 用户**中重置该用户的密码也会解除。没有命令或面板操作能解除 IP 地址的锁定，要等满 15 分钟。所有锁定（无论是用户名还是 IP 地址）都只保存在正在运行的服务端的内存中，所以重启服务端会解除全部锁定。发生锁定时，会向全部已启用的通知渠道发送安全通知（见[告警与通知](/zh/guide/alerts)）。

## 为什么我的验证码被拒绝？

每个两步验证的验证码只能使用一次。设置两步验证时用于确认的验证码，之后不能再用于登录；比上一次被接受的验证码更早的验证码会被拒绝。刚刚用于登录的验证码不能再次使用，关闭两步验证时也不行。请等待验证器显示下一个验证码（最长 30 秒）再试。恢复码同样只能使用一次。

## 安装码在哪里？

初始化向导要求输入一次性安装码，确保只有能访问服务端所在机器的人才能创建首个管理员。在还没有管理员时，服务端启动时会把安装码写入日志（一条包含 `setup_code=` 的警告），并写入数据目录下的 `setup-code` 文件：Docker 安装用 `docker logs ovp-hub` 或 `docker exec ovp-hub cat /data/setup-code`，脚本安装用 `journalctl -u ovp-hub` 或 `sudo cat /var/lib/ovp-hub/setup-code`。每次重启都会生成新的安装码，请使用最新的那个。如果向导提示「失败次数过多……」，说明 15 分钟内从你的地址失败了 5 次（安装码或登录），该地址被锁定 15 分钟。锁定按地址计算。在反向代理之后，请把 `trusted_proxies`（`OVP_TRUSTED_PROXIES`）设为代理的地址范围，否则所有访问者的地址都是代理的地址，会共用同一个锁定。锁定只保存在服务端的内存中，所以重启服务端会解除它；重启也会生成新的安装码。见[快速开始](/zh/guide/quick-start)。

## 哪些用户名不能使用？

`agent`、`system` 和 `cli` 是保留名称：审计日志用它们表示登记的采集端、服务端自身和 `ovp-hub` 命令行。初始化向导和**设置 → 用户**都会拒绝它们，不区分大小写（例如 `Agent` 或 `CLI`）。已经存在的用户不受影响。

## 数据保留多久？

默认原始样本保留 24 小时，1 分钟均值保留 7 天，1 小时均值保留 1 年；已恢复的告警保留 90 天，审计日志保留 180 天。全部可以配置，见[服务端配置](/zh/reference/hub-config)。

## 怎样备份和恢复？

服务端每 24 小时（`OVP_BACKUP_INTERVAL`）把数据库快照写入备份目录（`OVP_BACKUP_DIR`），保留最近 7 份（`OVP_BACKUP_KEEP`）。管理员也可以在**设置 → 系统**中点击**立即备份**并下载文件，或者执行 `ovp-hub backup <file>`。

没有专门的恢复命令。备份是一个完整的 SQLite 数据库文件，恢复就是复制文件：

1. 停止服务端。
2. 把备份文件复制为数据目录中的 `ovp.db`，如果旁边有 `ovp.db-wal` 和 `ovp.db-shm`，把它们删除。文件的所有者和权限保持与之前一致。
3. 确认 `master.key` 仍在数据目录中（或已设置 `OVP_MASTER_KEY`）。
4. 启动服务端。可以用 `ovp-hub doctor` 检查数据目录、密钥和数据库。

只能把备份恢复到相同或更新版本的服务端：服务端启动时会升级数据库，但旧版本无法读取新版本写过的数据库。

数据目录中的 `master.key` 也要备份。它被有意排除在数据库快照之外。恢复数据库时如果没有它，通知渠道的密钥和 OIDC 客户端密钥需要重新填写，用户需要重新设置两步验证。在此之前，启用了两步验证的用户完全无法登录：管理员要先用 `ovp-hub user disable-totp <name>` 为他们逐个关闭两步验证。

## 服务端磁盘快满时会怎样？

可用空间低于 `OVP_MIN_FREE_MB`（默认 200 MB）时，服务端暂停写入指标样本和探测结果，但仍然跟踪设备是否在线。可用空间回升到超出限制一定余量（限制的十分之一，至少 50 MB）后恢复写入。暂停写入期间也会跳过定时备份。设为 `0` 可关闭这项保护。

## 可以在路由器上运行服务端吗？

不建议。路由器的闪存和内存不适合保存历史数据。请把服务端运行在服务器、NAS、小主机或 Docker 中，路由器上只安装采集端。

## OmniViewPlus 会向外发送数据吗？

不会。服务端只访问你的配置（或它的检查更新）指向的地方：

- GitHub，而且只在开启检查更新时：每天一次的[检查更新](/zh/guide/update-checks)，以及升级时下载发布文件。这些请求不带任何设备或用户信息，设置 `OVP_UPDATE_CHECK=false` 即可关闭。
- 你配置的通知渠道，包括其中一些渠道在服务器字段留空时使用的固定服务地址（列在 [SECURITY.md](https://github.com/tsix2019/omniviewplus/blob/main/SECURITY.md) 中）。
- 由服务端自己执行的探测（`runner` 为 `hub`）的目标，受 `OVP_HUB_PROBE_ALLOW` 限制。`domain` 探测会询问 `rdap.org`，它再把服务端转到该域名注册局自己的 RDAP 服务器，所以两者都会知道你在监控哪些域名。
- 开启[单点登录](/zh/guide/sso)时，你的 OpenID Connect 身份提供方。
- 配置了 [S3 备份](/zh/reference/hub-config#s3-backup)时，你的 S3 兼容存储。

采集端访问服务端、它自己的探测目标，以及在你运行 `ovp-agent update` 时访问 GitHub。查询机器公网 IP 的功能默认关闭，只有在采集端设置了 `OVP_PUBLIC_IP_URL` 后才会查询。

在路由器上，`router` 采集器（默认开启，`collectors 'all'`）还会经每个 WAN 接口每 30 秒向 `223.5.5.5`（阿里 DNS）和 `1.1.1.1`（Cloudflare）各发 3 个 ping 包，用来测量延迟和丢包。这些 ping 不带任何数据，但这两家运营方会看到你的 WAN 地址。可以用 `wan_ping_targets` 改成别的目标（LuCI 中的 **WAN 探测目标**，其他平台用 `OVP_WAN_PING_TARGETS`），或者从采集器中去掉 `router` 来停止 ping。使用 OpenWrt 软件包的路由器还会从 GitHub Pages（`tsix2019.github.io`）下载软件源，在安装时以及每次运行 `opkg update` 或 `apk update` 时。

## 可以调整采集端的上报频率吗？

可以。服务端的 `OVP_REPORT_INTERVAL` 设置全部采集端的基础间隔（5 到 300 秒，默认 30 秒）。有人打开某台设备的详情页时，该设备会临时改为每秒上报。

## 我在用 OmniView，可以迁移吗？

OmniViewPlus 是独立的重写版本，不复用 OmniView 的代码。请在各台机器上安装新的采集端；OmniView 的历史数据不迁移。

## 后续计划在哪里看？

见[路线图](https://github.com/tsix2019/omniviewplus/blob/main/docs/ROADMAP.md)。本文档只描述当前版本已有的功能。
