# 第 5 期：FreeBSD 采集端与 pfSense / OPNsense 的真机验证

FreeBSD 采集端（第 5 期 p5-03 的 F 部分：平台细节、rc.d 服务、发布产物、`install.sh`）只在交叉编译、Go 测试、Docker 里的 Linux 容器和脚本检查里验证过。**没有在任何 FreeBSD 机器上运行过**，更没有在 pfSense 或 OPNsense 上运行过。对应第 5 期规格验收标准 6，以及 p5-03 预检 A10、A11、A15、B7、D8、D9、P5-i、P5-n。官网页面 `site/guide/install-freebsd.md` 与 `site/guide/install-pfsense-opnsense.md` 的状态行因此都是「未验证」；本清单全部做完并通过之前不要改。

本机已经验证过的（不必重做）：
- 交叉编译：`GOOS=freebsd GOARCH=amd64` 的采集端 10,055,852 字节（上限 10 MiB，即 10,485,760 字节）；`go vet` 对 freebsd、linux、darwin、windows 通过；agentsize 报告全部 12 个目标都在限制内。
- Docker（`golang:1.26`，带 `-race`）：`agent/cmd/ovp-agent` 和 `agent/internal/rcd` 的全部测试，含用模拟系统执行的 rc.d 安装、卸载、拒绝不安全路径（A11）、拒绝 rc.d 目录和 root 的 PATH 目录作状态目录；Windows 上这两个包也通过。
- rc.d 脚本：`shellcheck` 通过（只剩 rc.subr 固有的 SC1091、SC2034）；用 `rc.subr` 的替身在 dash 下运行，`command_args` 展开为 `daemon -r -R 5 -P /var/run/ovp_agent.pid -u ovp-agent -S -T ovp-agent /opt/ovp-agent/ovp-agent run --config …`，`ovp_agent_enable` 默认 `NO`，`ovp_agent_umask` 默认 `027`，rc.conf 的覆盖有效。
- `hub/installer/install.sh`：`shellcheck` 通过；在 Docker 的 Linux 里用 `uname`、`/usr/bin/fetch`、`sha256`、`su` 的替身测试了 FreeBSD 的识别、amd64 以外的架构被拒、`fetch -q -o`、`SSL_NO_VERIFY_*` 被清除、`sha256 -q` 读标准输入、从服务端和 GitHub 镜像下载、`--dry-run` 与 `--uninstall` 在 rc.d 下的分支；ELF OS/ABI 检查对 Linux 的每个发布目标的真实构建核对过（OS/ABI 为 0 通过，FreeBSD 的 9 被拒）。通读全脚本没有发现 GNU 专有写法（`stat -c`、`readlink -f`、`sed -i`、`echo -e` 等）。
- 发布：GoReleaser 2.20.6 的 `release --snapshot` 在 Docker 里通过，`SHA256SUMS` 30 行，列出 `ovp-agent_<版本>_freebsd_amd64` 与 `…freebsd_amd64.tar.gz`；hub 的 `/dl/`、推送升级、`bundleagent` 都接受 freebsd/amd64，拒绝 `freebsd_arm64`。
- 虚拟网卡前缀（`bridge`、`epair`、`tap`、`vm-`、`pflog`、`pfsync`、`ipfw`、`enc0`）只在 `GOOS=freebsd` 生效，Linux、macOS、Windows 的行为不变（P5-n）。
- 官网：`pnpm --dir site run check`、`test`、`build`、`zh-tw:check` 通过（结构、中英对照、概览表、侧栏）。

没有做过的：下面第 1 至 9 节的全部内容。CI 任务已经写好：`.github/workflows/freebsd.yml`（FreeBSD 14.3 虚拟机，用 `vmactions/freebsd-vm`，已按提交 SHA 固定；虚拟机里的 Go 固定为 `GOTOOLCHAIN=go1.26.12`；只在手动触发时运行（**Actions → FreeBSD → Run workflow**），推送和 PR 都不会触发），在虚拟机里跑采集端的单元测试、`diagnose`、`scripts/freebsd-service-check.sh`（rc.d 安装、启动、被杀后由 `daemon(8)` 拉起、卸载）和上线端到端测试。**这个任务还没有运行过（未验证）**：GitHub Actions 额度用完，所以它的步骤、`pkg install go`、工具链下载与 `vmactions/freebsd-vm` 的参数都没有实际执行；`actionlint` 和 `check-action-pins.sh` 只检查语法与固定。不作为验证依据；它第一次通过后，也只能在第 9.2 项附上运行链接，其余各节仍要在真机上做。

编写时的代码：phase-5 分支，见提交 dd01d23 之后的版本
编写日期：2026-12-17

> **本清单中没有任何一项是在 FreeBSD 机器上做过的。** 由维护者逐项填写：「结果」列写「通过」「不通过」或「未验证」加原因，不要留空。不要把令牌贴进本文件。准备一台 FreeBSD 14 或 15 amd64 的虚拟机（最好两台：14 和 15），一个可用的服务端，以及一次性的测试令牌（用后撤销）。

## 1. 准备

| # | 步骤 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 1.1 | 系统 | `freebsd-version -kru`、`uname -m`、`id root` 和 `getent passwd root`（记下 root 的 shell：13 为 csh，14 起为 sh） | amd64，14.x 或 15.x | 未验证 |
| 1.2 | 服务端 | 用本分支构建的服务端（带 freebsd/amd64 采集端的 `/dl/`），建一个 operator 账号和一个一次性的注册令牌 | 服务端可达，`/dl/SHA256SUMS` 有 `ovp-agent_<版本>_freebsd_amd64` | 未验证 |
| 1.3 | CA 证书 | `ls -l /usr/local/share/certs/ca-root-nss.crt /etc/ssl/cert.pem`；不装 `ca_root_nss` 的最小系统也试一次 | 记下 `fetch` 的 CA 证书包是否存在 | 未验证 |

## 2. 安装脚本（`install.sh`）

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 2.1 | `fetch(1)` 的 TLS 与真实 CA | 服务端用公共 CA 的证书：`fetch -qo - https://<服务端>/install.sh \| sh -s -- --hub … --token … --dry-run` | 能下载；`fetch` 默认校验证书 | 未验证 |
| 2.2 | 校验失败时拒绝 | 服务端用自签名证书，再试；并且 `SSL_NO_VERIFY_PEER=1` 设在环境里再试 | 自签名证书被拒；脚本清除 `SSL_NO_VERIFY_*`，设置了也不放行 | 未验证 |
| 2.3 | `sha256 -q` 读标准输入 | `sha256 -q < /bin/ls` | 只输出 64 位十六进制，不带文件名 | 未验证 |
| 2.4 | 校验和不符 | 篡改服务端 `/dl/` 里的文件后运行 | 脚本在运行下载文件之前就失败，并说明校验和不符 | 未验证 |
| 2.5 | ELF OS/ABI | 用服务端提供的真实 `freebsd_amd64` 文件；再用一个 Linux 采集端文件替换它试一次 | FreeBSD 文件通过；Linux 文件在运行前被拒 | 未验证 |
| 2.6 | 架构 | 在 FreeBSD arm64 上运行（如有） | 脚本说 FreeBSD 只支持 amd64 并停止 | 未验证 |
| 2.7 | `--dry-run` | 带 `--dry-run` 运行 | 打印 FreeBSD 与 rc.d，什么都不创建；`--enable-docker` 等授权参数说明在 rc.d 下不授予权限 | 未验证 |
| 2.8 | 从 GitHub 下载 | 让 `/dl/` 失败，退回 GitHub（或 `--github-mirror` 指向测试镜像） | 下载 `…_freebsd_amd64.tar.gz`，`tar -xzf` 能用 bsdtar 解出 `ovp-agent` | 未验证 |

## 3. 安装与 rc.d 服务

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 3.1 | 完整安装 | 以 root 运行第 2 节的命令（不带 `--dry-run`） | 成功；设备出现在面板里 | 未验证 |
| 3.2 | `pw` 默认值 | `id ovp-agent`、`pw usershow ovp-agent`、`getent group ovp-agent` | uid ≥ 1000、有同名的组、shell 为 `/usr/sbin/nologin`、没有主目录 | 未验证 |
| 3.3 | 文件与属主 | `ls -ldn /opt/ovp-agent /opt/ovp-agent/ovp-agent /usr/local/bin/ovp-agent /usr/local/etc/ovp-agent/config.yaml /var/db/ovp-agent /usr/local/etc/rc.d/ovp_agent` | `/opt/ovp-agent` 与二进制归 `ovp-agent`；符号链接指向 `/opt/ovp-agent/ovp-agent`；配置 `root:ovp-agent` 0640；状态目录 `ovp-agent` 0700；rc.d 脚本 0755 | 未验证 |
| 3.4 | `sysrc` | `sysrc ovp_agent_enable`、`grep ovp_agent /etc/rc.conf` | `YES` | 未验证 |
| 3.5 | `service … start/status/stop` | `service ovp_agent status`、`stop`、`start`、`restart` | `status` 报告运行中与 pid；`stop` 停止监督进程和采集端；没有残留的 `daemon:` 或 `ovp-agent` 进程 | 未验证 |
| 3.6 | `check_pidfile` 认出监督进程 | `ps -axo pid,user,command \| grep ovp`；对比 `cat /var/run/ovp_agent.pid` | pidfile 里是 `daemon` 进程，rc.subr 的 `status` 与 `stop` 按 `procname=/usr/sbin/daemon` 认出它（进程标题以 `daemon:` 开头）；监督进程是 root，采集端是 `ovp-agent` | 未验证 |
| 3.7 | `daemon(8)` 重启 | `kill -TERM` 采集端（不是监督进程）；等 6 秒；再让采集端以退出码 10 退出（升级路径）后观察 | 约 5 秒后被拉起；监督进程不死 | 未验证 |
| 3.8 | syslog | `tail /var/log/messages`；`grep ovp-agent /var/log/messages` | 采集端输出带标签 `ovp-agent`；没有令牌 | 未验证 |
| 3.9 | 开机启动 | 重启机器 | 服务自动启动，设备回到「在线」 | 未验证 |
| 3.10 | umask 027 | 采集端运行时 `procstat -h <pid>`，或 `ps -o umask`（如有）；看它新建文件的权限 | 记下采集端进程的实际 umask。`daemon -u` 调用 setusercontext(LOGIN_SETALL)，可能按登录类（默认 022）重置 `ovp_agent_umask=027`，也要记录 | 未验证 |
| 3.11 | 不安全路径 | 用刚下载的新二进制（不是已安装的那个，root 不应运行已安装的）执行 `ovp-agent install --config '/tmp/a b/config.yaml'` | 被拒，什么都不写；字母、数字和 `/ . _ - + @ ,` 以外的字符都一样（`$`、反引号、引号、`;`、`(`、`&` 等） | 未验证 |
| 3.12 | 保留已有用户 | 第二次运行安装命令 | 不重复创建用户；服务停止、替换、启动 | 未验证 |
| 3.13 | 授权参数 | 带 `--enable-docker` 安装 | 不给任何权限；配置里保存选择；`id ovp-agent` 没有多出组 | 未验证 |

## 4. 卸载

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 4.1 | `service onestop` | 先 `sysrc ovp_agent_enable=NO`，再卸载（脚本里是 `service ovp_agent onestop`） | 即使服务没有启用也能停止：监督进程和采集端都被结束，没有进程在卸载后继续按 5 秒间隔拉起已删除的路径 | 未验证 |
| 4.2 | `sysrc -x` | `sysrc -x ovp_agent_enable` 之后 `grep ovp_agent /etc/rc.conf` | 该行被删除 | 未验证 |
| 4.3 | 脚本卸载 | `fetch -qo - https://<服务端>/install.sh \| sh -s -- --uninstall` | 删除 rc.d 脚本、符号链接、`/opt/ovp-agent` 的内容和目录；保留配置、状态目录和用户 | 未验证 |
| 4.4 | `su -f -m` 与 csh（13） | 在 root 的 shell 为 `csh` 的系统（FreeBSD 13，或 `pw usermod root -s /bin/csh`）上做 4.3；`/opt/ovp-agent` 里放 `..x`、`.hidden`、`-n`、`a b` | 全部以 `ovp-agent` 身份删除；没有 csh 的报错；`{}` 原样传给 `find` | 未验证 |
| 4.5 | `su -f -m` 与 sh（14 及以上） | 同上，root 的 shell 为 `sh` | 同上 | 未验证 |
| 4.6 | root 的 shell 是 tcsh、bash、zsh | 把 root 的 shell 换成 `/bin/tcsh` 或 `/usr/local/bin/bash` 再做 4.3 | 记下这些 shell 是否读取 root 的启动文件（审查意见：`-f` 只对名为 `csh` 的 shell 生效）；删除仍然只发生在 `/opt/ovp-agent` 内 | 未验证 |
| 4.7 | `ovp-agent uninstall` | 在测试机上，用服务用户之外的方式运行一次（它需要 root），看它与脚本卸载的结果是否一致 | 相同的结果 | 未验证 |

## 5. 自升级

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 5.1 | 面板推送 | 在面板里为这台设备推送一个更新的版本（用测试服务端里的两个版本） | 采集端自己替换 `/opt/ovp-agent/ovp-agent`（没有 root 助手），服务经 `daemon -r` 拉起新版本，设备回到在线并报告新版本 | 未验证 |
| 5.2 | 目录里的重命名 | 升级时看 `/opt/ovp-agent` 里的临时文件 | 重命名发生在同一目录内，旧文件被保留或清理，没有权限错误 | 未验证 |
| 5.3 | `ovp-agent update` | `su -m ovp-agent -c 'ovp-agent update'` | 检查签名并替换；没有以 root 运行 | 未验证 |
| 5.4 | 签名不符 | 推送一个签名不符的文件 | 被拒，旧版本继续运行 | 未验证 |
| 5.5 | root 运行的风险 | 阅读文档中「不要以 root 运行 `ovp-agent`」一节，确认它与实际一致：`/usr/local/bin/ovp-agent` 在 root 的 `PATH` 里，指向服务用户拥有的目录 | 文档如实 | 未验证 |

## 6. 指标

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 6.1 | gopsutil 的取值 | 面板与 `top -b`、`vmstat`、`swapinfo`、`uptime`、`df -k`、`netstat -ibdnW` 对照：CPU、内存、交换区、负载、运行时间、磁盘、网卡流量 | 数量级一致；内存与交换区单位正确 | 未验证 |
| 6.2 | 磁盘读写与 devstat 名字 | `iostat -x`；`sysctl kern.devstat.all` 或 `geom disk list`；面板的磁盘 I/O | 只有整块磁盘（`ada0`、`da0`、`nvd0`、`nda0`、`vtbd0` 等），没有 `cd0`、`md0`、分区或 `pass*`；繁忙度有值 | 未验证 |
| 6.3 | 磁盘用量 | `df -h` 对照面板；机器上挂 `devfs`、`fdescfs`、`linprocfs`、`tmpfs`、`nullfs` | 伪文件系统不出现在磁盘列表里；ZFS 数据集按预期显示 | 未验证 |
| 6.4 | 虚拟网卡 | 创建 `bridge0`、`epair0a`、`tap0`；有 pf 的系统有 `pflog0`、`pfsync0`、`enc0` | 它们不计入流量合计；物理网卡计入 | 未验证 |
| 6.5 | 不支持的采集器 | 面板里的温度、GPU、存储池、容器、系统服务 | 都显示为「不支持」，不是错误 | 未验证 |
| 6.6 | SMART | `pkg install smartmontools`，采集端用户读磁盘 | 记下采集端用户（`ovp-agent`）能否运行 `smartctl`；文档说需要有权读磁盘的用户 | 未验证 |
| 6.7 | 按设备流量 | 面板的路由器按设备流量页 | 不可用 | 未验证 |

## 7. 设备标识

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 7.1 | `kern.hostuuid` 与 `/etc/hostid` | `sysctl -n kern.hostuuid`、`cat /etc/hostid`；采集端的设备标识 | 采集端使用 `kern.hostuuid`，取不到时用 `/etc/hostid`；不是全零 UUID | 未验证 |
| 7.2 | 克隆的虚拟机 | 把一台已装好的虚拟机克隆后启动 | 记下两台机器的 `kern.hostuuid` 是否相同；相同时设备标识是否仍因 MAC 地址而不同 | 未验证 |
| 7.3 | jail 里的标识 | 建一个 vnet jail（带自己的 `epair`），在 jail 里运行采集端的 `diagnose`（用 `jexec`）；再建一个不带 vnet 的 jail 做对照 | 记下 `kern.hostuuid` 是否继承宿主、设备标识是否与宿主不同。文档说只有带自己 `epair` 的 vnet jail 能与宿主区分 | 未验证 |

## 8. pfSense 与 OPNsense

没有任何一项做过。每个都需要真实的防火墙（虚拟机即可）。

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 8.1 | 底层版本 | OPNsense 26.7、pfSense CE 2.8 / 2.9：`freebsd-version`、`uname -m` | FreeBSD 15.x 或更新，amd64。文档里的版本表来自厂商的发布页，核对是否仍对 | 未验证 |
| 8.2 | `fetch(1)` 与 CA | 在防火墙的 shell（控制台菜单 8，或 SSH）里运行安装命令 | 下载并校验成功；防火墙的 CA 证书包让 `fetch` 能验证服务端 | 未验证 |
| 8.3 | 安装器与防火墙的用户管理 | 安装后 `pw usershow ovp-agent`；防火墙的网页界面里有没有出现新用户 | 创建成功；防火墙的配置恢复或升级是否会清掉它（记下） | 未验证 |
| 8.4 | OPNsense 开机启动 | `sysrc -f /etc/rc.conf.d/ovp_agent ovp_agent_enable=YES`；重启 | 服务自动启动。文档的说法依据 OPNsense 的 autorun 文档；`/etc/rc.conf.d/` 是否真被它读取 | 未验证 |
| 8.5 | pfSense 开机启动 | 文档里的 `ovp_agent_boot.sh`；重启 | 脚本在开机时被执行，服务启动；`onestart` 是否够用 | 未验证 |
| 8.6 | `rc.conf` 被重新生成 | 在两个系统里改一次配置、保存、重启 | `sysrc ovp_agent_enable=YES` 写进 `/etc/rc.conf` 的那一行是否被覆盖（决定文档那一段是否必要） | 未验证 |
| 8.7 | 防火墙升级之后 | 做一次小版本升级 | 记下采集端、rc.d 脚本、`rc.conf.d` 文件、`/opt/ovp-agent`、用户是否还在 | 未验证 |
| 8.8 | 虚拟网卡 | `ifconfig -a` | `pflog0`、`pfsync0`、`enc0`、各种桥接不计入流量合计 | 未验证 |
| 8.9 | 厂商支持 | 查阅厂商的支持条款 | 在防火墙上装第三方软件是否被允许（文档只写「可能不受支持」） | 未验证 |

## 9. 收尾

| # | 检查 | 做法 | 期望 | 结果 |
|---|---|---|---|---|
| 9.1 | 官网状态行 | 本清单全部通过后，把两个页面的状态行改成 `**Verified on FreeBSD <版本>.**` / `**已在 FreeBSD <版本> 实测。**`（中英一致），同步概览表的「状态」列和 README | `pnpm --dir site run check` 通过 | 未验证 |
| 9.2 | 虚拟机工作流 | 额度恢复后手动触发 `FreeBSD` 工作流（`workflow_dispatch`）一次，把运行链接附在这里 | 任务成功：测试通过、`freebsd-service-check: OK`、端到端测试通过 | 未验证（工作流已提交但没有运行过，Actions 额度用完） |
| 9.3 | 发布说明 | 发布说明如实写出本清单还没有做过 | 与官网一致 | 未验证 |
