# 第 3 期：OpenWrt 采集端真机验证

对应第 3 期规格 3.4 末条与第 8 节验收标准 2、3、4，以及第 3 期计划 1 留给真机的检查（决定 P3-b、P3-q、P3-r、P3-s、P3-t，复审遗留项）。验收标准 1 在本清单中只覆盖采集端一半：第 0.4 节（安装、上线）与第 5.1.1 行（「路由器」标签页显示 WAN 状态与延迟）；经软件源安装与 LuCI 页面填写在 [`p3-luci-feed.md`](p3-luci-feed.md)。验收标准 5 的「未验证」标注随本清单的结果更新；验收标准 7（群晖）属计划 3。

编写时的代码：be482e3（计划 1 Task 16 的代码修复；本清单随后单独提交）
编写日期：2026-12-13

> **本清单中没有任何一项是在真实路由器上验证的。** 能在本机做的检查都已在 Docker 中完成，见文末「已在容器中完成的检查」。真机测试由用户自己做（用户决定，2026-12-13）：每一行的「结果」列留空，测完填写「通过」「不通过」或「未验证」，并写上设备（A、B）、日期和与期望不同的实际输出；不做的行写「未验证」和原因，不要留空。全部填完之前，采集端配置参考页 `router` 一行保持「尚未在真实路由器上验证」，计划 2 的 OpenWrt 安装页标为「未验证」。LuCI、软件源与安装脚本的行见 [`p3-luci-feed.md`](p3-luci-feed.md)。

除非另有说明，命令都在路由器的 SSH 里以 root 执行。命令中的 `<…>` 换成实际值。

## 0. 测试前准备

### 0.1 设备

| # | 型号 | 架构（`. /etc/openwrt_release; echo $DISTRIB_ARCH $DISTRIB_TARGET`） | 系统版本（`$DISTRIB_RELEASE`） | 内存 / 闪存（`free`、`df -h /overlay`） | 包格式 |
|---|---|---|---|---|---|
| A | | | OpenWrt 24.10.x | | ipk |
| B | | | OpenWrt 25.12.x（或 iStoreOS 25.12） | | apk |

至少一台的架构是 `mipsel_24kc`、`mips_24kc`、`arm_cortex-a7*` 或 `arm_cortex-a9*`（验收标准 3 只对 MIPS / ARMv7 有意义）。`arm_cortex-a9` 的设备要带 FPU（`arm_cortex-a9_vfpv3-d16` 一类），`bcm53xx` 不受支持（第 9 节）。做多 WAN 的行（第 5.3、5.4 节）需要一台装了 mwan3、有两条上联的设备；做接入点的行（第 5.5 节）最好另有一台空闲设备。

### 0.2 服务端

- 用本分支（`phase-3`）构建的服务端：「路由器」标签页和两条默认规则「WAN down」「WAN packet loss high」只在第 3 期的服务端里有。
- **服务端放在路由器的局域网内**（例如局域网里的一台电脑），而不是经 WAN 访问。第 5 节要断开 WAN，服务端在 WAN 外时报告只能事后补传，告警的时间就不对了。
- 在面板「设置 → 设备」中点「新建注册令牌」，记下令牌（`ovp_enr_` 开头）。下文写作 `<注册令牌>`；把它的前 12 个字符记作 `<令牌开头>`，用于检查令牌有没有泄露。

### 0.3 构建软件包（在电脑上）

v0.5.0 发布且计划 2 的软件源建好之前，用仓库里的脚本按设备的架构构建。需要 Go、Docker 和网络（OpenWrt 的 SDK 镜像、软件源、Go 模块代理），每个系统版本约 1 GB 的镜像。在仓库根目录执行：

```sh
OVP_SDK_ARCH=<设备的 DISTRIB_ARCH> OVP_OPENWRT_TAGS='24.10.8 25.12.6' \
  sh packaging/openwrt/omniviewplus-agent/test/sdk_test.sh <空的工作目录>
```

- 脚本把本地代码编译成版本 0.5.0 的假发布物，改写一份 Makefile 的哈希，再用 `openwrt/sdk:<架构>-v<版本>` 镜像构建。只测一个系统版本时，`OVP_OPENWRT_TAGS` 只写那一个。
- 成功时每个版本打印一行 `== package for a <架构> router: <文件>`，最后打印 `PASS: sdk_test`。文件在 `<工作目录>/bin-<架构>-<版本>/packages/<架构>/base/`：24.10 是 `omniviewplus-agent_0.5.0-r1_<架构>.ipk`，25.12 是 `omniviewplus-agent-0.5.0-r1.apk`。
- `OVP_SDK_ARCH` 不写（即 `x86_64`）时，脚本还会在 `openwrt/rootfs` 容器里装上包、在 procd 下检查一遍（见文末）。

| 项 | 期望 | 结果 |
|---|---|---|
| 设备 A 的包：文件名与大小 | 有 `.ipk`，约 4 MB | |
| 设备 B 的包：文件名与大小 | 有 `.apk`，约 4 MB | |

### 0.4 安装

把包复制到路由器（OpenWrt 的 dropbear 没有 SFTP，Windows 和新版 OpenSSH 的 `scp` 要加 `-O`）：

```sh
scp -O <包文件> root@<路由器地址>:/tmp/
```

在路由器上先记下安装前的闪存占用，再安装：

```sh
df -k /overlay | tail -n 1          # 没有 /overlay 的设备（x86 的 ext4 根分区）用 df -k /
opkg install /tmp/omniviewplus-agent_*.ipk                       # 24.10
apk add --allow-untrusted /tmp/omniviewplus-agent-*.apk          # 25.12
df -k /overlay | tail -n 1
```

依赖只有 `ca-bundle`，默认固件已带；没有时先 `opkg update` 或 `apk update`。装好后配置并启动：

```sh
uci set omniviewplus.main.hub='http://<服务端地址>:<端口>'
uci set omniviewplus.main.enroll_token='<注册令牌>'
uci set omniviewplus.main.enabled='1'
uci commit omniviewplus
/etc/init.d/omniviewplus restart
```

| 项 | 命令 | 期望 | 结果 |
|---|---|---|---|
| 安装成功 | 上面的安装命令 | 没有报错；`/usr/bin/ovp-agent`、`/etc/init.d/omniviewplus`、`/usr/share/ovp-agent/install-type` 存在 | |
| 闪存占用 | 安装前后两次 `df -k` 的「已用」之差 | 记下数字（二进制未压缩约 11 MB，overlay 若压缩会更少） | |
| 配置文件权限 | `ls -l /etc/config/omniviewplus` | `-rw-------`，属主 root | |
| 面板中上线 | 面板「设备」列表 | 出现一台新设备，在线 | |

## 1. 服务与令牌

| 项 | 命令 | 期望 | 结果 |
|---|---|---|---|
| 服务在运行 | `ubus call service list '{"name":"omniviewplus"}' \| jsonfilter -e '@.omniviewplus.instances.instance1.running'` | `true` | |
| 启动命令 | `ubus call service list '{"name":"omniviewplus"}' \| jsonfilter -e '@.omniviewplus.instances.instance1.command[*]'` | 依次为 `/usr/bin/ovp-agent`、`run`、`--config`、`/var/run/ovp-agent/credentials.yaml` | |
| 固定的环境变量 | `ubus call service list '{"name":"omniviewplus"}' \| jsonfilter -e '@.omniviewplus.instances.instance1.env.OVP_INSTALL_TYPE' -e '@.omniviewplus.instances.instance1.env.OVP_STATE_DIR' -e '@.omniviewplus.instances.instance1.env.OVP_STATUS_FILE'` | `package`、`/etc/omniviewplus`、`/var/run/ovp-agent/status.json` | |
| 服务列表中没有令牌和地址中的用户信息 | `ubus call service list '{"name":"omniviewplus"}' \| grep -c -e '<令牌开头>' -e ovp_enr_ -e ovp_dev_ -e TOKEN -e '@'` | `0` | |
| 凭据文件 | `ls -l /var/run/ovp-agent/credentials.yaml; grep -c '^enroll_token:' /var/run/ovp-agent/credentials.yaml` | `-rw-------`、root；`1`（不要 `cat` 它，免得令牌留在终端记录里） | |
| 进程环境与命令行中没有令牌 | `tr '\0' '\n' < /proc/$(pidof ovp-agent)/environ \| grep -c -e TOKEN -e '<令牌开头>'; ps w \| grep -v grep \| grep -c '<令牌开头>'` | `0`；`0` | |
| 版本与构建类型 | `ovp-agent version \| head -n 1; ovp-agent diagnose \| grep '^build:'` | `ovp-agent 0.5.0 …`；所有架构都是 `build:      full`（没有精简版发布物） | |
| 日志进系统日志 | `logread -e ovp-agent \| tail -n 5` | 有 `connected to hub`；`logread \| grep -c '<令牌开头>'` 为 `0` | |
| 状态文件 | `cat /var/run/ovp-agent/status.json; ls -l /var/run/ovp-agent/status.json; df /var/run/ovp-agent \| tail -n 1` | `"connected":true`，`device_id` 与面板一致，`hub` 不带用户信息，没有令牌；`-rw-r--r--`；所在文件系统是 `tmpfs` | |
| 30 秒刷新 | 间隔 35 秒执行两次 `jsonfilter -i /var/run/ovp-agent/status.json -e '@.updated_at'` | 第二次比第一次大 30 左右 | |
| 登录 shell 中识别为软件包安装 | `OVP_HUB= ovp-agent install --config /dev/null; echo $?` | `ovp-agent: install: this agent was installed by a package manager; …`，退出码 1。这条命令即使识别失败也不会安装任何东西（没有服务端地址，只会报配置错误、退出码 2）。`uninstall` 的拒绝在第 10 节卸载前再测 | |
| 不支持的指标 | `ovp-agent diagnose \| grep 'unsupported metrics'` | 只列出本机确实没有的，例如没有 mwan3 时的 `wan.mwan3_online`、没有无线或没装 `rpcd-mod-iwinfo` 时的 `wifi.clients`、只用 odhcpd 时的 `dhcp.leases` | |

## 2. 重启、重载与停用

按顺序做：第 2.2 行的崩溃计数会延续到第 2.3 行，所以中间要重启一次服务。

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 2.1 | 配置变更重载 | `uci set omniviewplus.main.log_level=debug; uci commit omniviewplus; reload_config; sleep 3; tr '\0' '\n' < /proc/$(pidof ovp-agent)/environ \| grep OVP_LOG_LEVEL` | `OVP_LOG_LEVEL=debug`（做完改回 `info`，同样 `reload_config`） | |
| 2.2 | 崩溃后自动重启 | `old=$(pidof ovp-agent); kill -9 $old; sleep 7; echo $old $(pidof ovp-agent)` | 第二个 PID 存在且与第一个不同 | |
| 2.3 | 连续第 6 次退出后不再重启（P3-t，`respawn 3600 5 5`） | `/etc/init.d/omniviewplus restart`（把计数清零），然后 `uci set omniviewplus.main.log_level=loud; uci commit omniviewplus; /etc/init.d/omniviewplus restart`，等 60 秒：`logread \| grep 'crash loop' \| tail -n 1; pidof ovp-agent` | 有一行 `Instance omniviewplus::instance1 s in a crash loop 6 crashes, …`；没有 `ovp-agent` 进程；`logread -e ovp-agent` 中是 6 次 `log level "loud" must be …`，之后不再出现 | |
| 2.4 | 改正后恢复 | `uci set omniviewplus.main.log_level=info; uci commit omniviewplus; reload_config; sleep 5; pidof ovp-agent` | 有进程，面板中重新在线 | |
| 2.5 | 地址带用户信息时拒绝启动（P3-r） | `uci set omniviewplus.main.hub='http://user:s3cret@<服务端地址>:<端口>'; uci commit omniviewplus; reload_config; sleep 3; pidof ovp-agent; logread -e omniviewplus \| tail -n 1; logread \| grep -c s3cret; ubus call service list \| grep -c s3cret` | 没有进程；`not starting: option hub must not contain a user name or password`；两个计数都是 `0`。做完把 `hub` 改回原值并 `reload_config` | |
| 2.6 | 停用 | `uci set omniviewplus.main.enabled=0; uci commit omniviewplus; reload_config; sleep 3; pidof ovp-agent; ls -A /var/run/ovp-agent/` | 没有进程；目录为空（状态文件和凭据文件都已删除）。做完改回 `enabled=1` 并 `reload_config` | |

## 3. 旧的脚本安装仍在时拒绝启动（P3-b）

只在**没有**旧安装（`/etc/init.d/ovp-agent` 不存在）的设备上做：下面用一个只运行 `sleep` 的假服务代替旧安装。设备上真有旧安装时，按安装指南「Moving to the OpenWrt package」迁移，并在结果列记下迁移后设备 ID 是否不变。

```sh
[ -e /etc/init.d/ovp-agent ] && echo '已有旧安装，不要做本节'
cat > /etc/init.d/ovp-agent <<'EOF'
#!/bin/sh /etc/rc.common
USE_PROCD=1
START=99
start_service() {
	procd_open_instance
	procd_set_param command /bin/sleep 3600
	procd_close_instance
}
EOF
chmod 755 /etc/init.d/ovp-agent
```

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 3.1 | 旧服务已启用 | `/etc/init.d/ovp-agent enable; /etc/init.d/omniviewplus restart; sleep 3; pidof ovp-agent; logread -e omniviewplus \| tail -n 1` | 没有 `ovp-agent` 进程；日志为 `not starting: the script install /etc/init.d/ovp-agent is still enabled or running; copy its state.json and machine-id to /etc/omniviewplus, then run: …`；`/var/run/ovp-agent/credentials.yaml` 不存在 | |
| 3.2 | 旧服务已禁用但仍在运行 | `/etc/init.d/ovp-agent start; /etc/init.d/ovp-agent disable; /etc/init.d/omniviewplus restart; sleep 3; pidof ovp-agent` | 仍然没有 `ovp-agent` 进程，日志同上 | |
| 3.3 | 旧服务停止并禁用后启动 | `/etc/init.d/ovp-agent stop; /etc/init.d/omniviewplus start; sleep 5; pidof ovp-agent` | 有进程，面板中在线 | |

做完删除假服务：`rm /etc/init.d/ovp-agent`。

## 4. ubus 输出与测试夹具比对

夹具在 `agent/collector/testdata/router/`。下列命令只打印结构字段，不打印 MAC 与地址。

| 项 | 命令 | 与夹具一致的地方 | 结果 |
|---|---|---|---|
| 接口名 | `ubus call network.interface dump \| jsonfilter -e '@.interface[*].interface'` | 每行一个逻辑接口名 | |
| WAN 的三层设备与默认路由 | `ubus call network.interface dump \| jsonfilter -e '@.interface[@.interface="wan"].l3_device' -e '@.interface[@.interface="wan"].route[*].target' -e '@.interface[@.interface="wan"].route[*].mask'` | 设备名（PPPoE 时为 `pppoe-wan`）、`0.0.0.0`、`0` | |
| 接口状态字段 | `ubus call network.interface.wan status \| jsonfilter -e '@.up' -e '@.pending' -e '@.available' -e '@.autostart'` | 四个字段都存在，正常时为 `true`、`false`、`true`、`true` | |
| 掉线接口的字段 | 拔掉 WAN 网线后 `ubus call network.interface dump \| jsonfilter -e '@.interface[@.interface="wan"]'` | 只有 `up:false` 等基本字段，没有 `route`、`l3_device` | |
| 无线接口 | `ubus call network.wireless status \| jsonfilter -e '@[*].interfaces[*].ifname' -e '@[*].interfaces[*].config.mode'` | `phyN-apM` 形式的接口名；`ap` | |
| 站点数 | `ubus call iwinfo assoclist '{"device":"phy0-ap0"}' \| jsonfilter -e '@.results[*].signal' \| wc -l` | 与 `ovp-agent diagnose` 中 `wifi.clients{radio0:<SSID>}` 相同 | |
| mwan3（有时） | `ubus call mwan3 status \| jsonfilter -e '@.interfaces[*].status'` | `online` / `offline` / `disabled` / `notracking` | |
| DHCP 租约 | `grep -vc '^duid ' /tmp/dhcp.leases` | 与 `ovp-agent diagnose` 中 `dhcp.leases` 相同 | |

字段名或层级与夹具不同时：用真机输出（先把 MAC、IP 替换为 `02:00:5e:10:00:xx`、文档网段）替换或新增夹具，修正 `agent/collector/router_ubus.go` 并补测试。

## 5. WAN

本节要断开 WAN，服务端须在局域网内（第 0.2 节）。告警的期望时间按默认规则：「WAN down」为 `wan.up` < 1 持续 60 秒，「WAN packet loss high」为 `wan.loss_pct` > 20 持续 120 秒。

### 5.1 单 WAN

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 5.1.1 | 延迟与丢包 | 面板中该设备的「路由器」标签页 | `wan` 一行显示已连接，两个目标都有延迟，丢包 0% | |
| 5.1.2 | WAN 掉线 | 拔掉 WAN 网线 | 40 秒内 `wan.up{wan}` 变为 0，`wan` 不再有探测结果；约 1 分钟后出现「WAN down」critical 告警；插回后 `wan.up{wan}` 为 1，告警恢复 | |
| 5.1.3 | 开机时 WAN 已断开（P3-q） | 拔掉 WAN 网线后 `reboot`（或只 `/etc/init.d/omniviewplus restart`，效果相同：WAN 的判定只在内存中） | 开机后 `ovp-agent diagnose \| grep wan.up` 有 `wan.up{wan} 0`；面板中 `wan.up{wan}` 为 0，约 1 分钟后出现「WAN down」告警；插回网线后恢复 | |
| 5.1.4 | 丢包告警 | 装 `tc-full` 与 `kmod-netem`（`opkg install` / `apk add`），`tc qdisc add dev <wan 的三层设备> root netem loss 50%`，保持 3 分钟，结束后 `tc qdisc del dev <wan 的三层设备> root` | 约 2 分钟后出现「WAN packet loss high」warning 告警；删除后恢复 | |
| 5.1.5 | 不采集客户端信息 | 面板中该设备全部序列的标签；`ovp-agent diagnose` 的 `samples` 部分 | 没有任何 MAC、客户端 IP、主机名 | |

### 5.2 人为关闭的接口与 netifd 的 `pending`

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 5.2.1 | `ifdown` 使 autostart 为 false | `ifdown wan; sleep 3; ubus call network.interface.wan status \| jsonfilter -e '@.up' -e '@.autostart'; ovp-agent diagnose \| grep -c 'wan.up{wan}'` | `false`、`false`；`0`（不再上报） | |
| 5.2.2 | `ifup` 恢复 | `ifup wan; sleep 10; ubus call network.interface.wan status \| jsonfilter -e '@.up' -e '@.autostart'; ovp-agent diagnose \| grep 'wan.up{wan}'` | `true`、`true`；`wan.up{wan} 1` | |
| 5.2.3 | `option auto '0'` 使 autostart 为 false | `uci set network.wan.auto='0'; uci commit network; /etc/init.d/network reload; sleep 5; ubus call network.interface.wan status \| jsonfilter -e '@.up' -e '@.autostart'` | `autostart` 为 `false`。若 `up` 仍为 `true`，再 `ifdown wan`，确认 `up` 为 `false` 且 `diagnose` 中没有 `wan.up{wan}`。做完 `uci delete network.wan.auto; uci commit network; /etc/init.d/network reload; ifup wan` | |
| 5.2.4 | 告警触发后 `ifdown`（文档写明的行为） | 拔掉 WAN 网线，等「WAN down」告警触发；然后 `ifdown wan`，等 5 分钟 | 告警一直是触发状态，不恢复也不消失，面板中 `wan.up{wan}` 无新数据；在告警页确认后不再提醒；`ifup wan` 并插回网线后 `wan.up{wan}` 为 1，告警恢复 | |
| 5.2.5 | 网线拔掉时的 `pending` | 拔掉 WAN 网线：`ubus call network.interface.wan status \| jsonfilter -e '@.up' -e '@.pending' -e '@.available'; ubus call network.device status '{"name":"<wan 的物理设备>"}' \| jsonfilter -e '@.carrier'` | 记下四个值（预计 `false`、`false`、`true`、`false`） | |
| 5.2.6 | 网线插着但上游不应答时的 `pending` | WAN 口接到一个没有 DHCP 服务器的交换机（或关掉光猫的拨号、PPPoE 服务器不可达），同上命令 | 记下四个值（预计 `pending` 为 `true`、`carrier` 为 `true`）。5.2.5 与 5.2.6 的 `pending` 不同，说明 netifd 能区分「没插线」和「插着线但上游断了」，可据此决定开机时的 `wan` 兜底是否改为只在 `up` 或 `pending` 时上报（复审 Tasks 8–10 M1） | |

### 5.3 多 WAN（mwan3）

需要两条都能上网的上联，下文假定逻辑接口为 `wan` 与 `wanb`。先 `uci show mwan3 | grep track_ip`，确认采集端的探测目标（默认 `223.5.5.5`、`1.1.1.1`）不在 mwan3 的 `track_ip` 中，否则下面的抓包分不清是谁发的。

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 5.3.1 | 分别测量 | 让 `wanb` 链路保持 up 但上游断开（例如拔掉光猫的光纤） | `wan.loss_pct{wanb:…}` 为 100，`wan` 的丢包仍为 0 | |
| 5.3.2 | 备线掉线 | 拔掉 `wanb` 的网线 | 40 秒内 `wan.up{wanb}` 变为 0，`wanb` 不再出现探测结果；出现「WAN down」告警 | |
| 5.3.3 | 空闲备线不告警（P3-q） | 把 `wanb` 设为只作备份、从未带过默认路由（例如 mwan3 策略只用 `wan`，且 `wanb` 的 `metric` 大于 `wan`），重启采集端 | `diagnose` 中没有 `wan.up{wanb}`，只有 `wan.mwan3_online{wanb}`；没有「WAN down」告警 | |

### 5.4 `SO_BINDTODEVICE` 在 mwan3 策略路由下确实从绑定的 WAN 发出

装抓包工具：`opkg install tcpdump-mini`（25.12 用 `apk add tcpdump-mini`）。三层设备名用 `ubus call network.interface.wan status | jsonfilter -e '@.l3_device'` 查（`wanb` 同理）。开两个 SSH 窗口同时抓：

```sh
tcpdump -ni <wan 的三层设备> -c 12 'icmp and (host 223.5.5.5 or host 1.1.1.1)'
tcpdump -ni <wanb 的三层设备> -c 12 'icmp and (host 223.5.5.5 or host 1.1.1.1)'
```

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 5.4.1 | 默认策略下 | 上面两条命令，等 30 秒 | 每个设备上每 30 秒每个目标各 3 个 echo request 和 3 个 reply，源地址是该 WAN 自己的地址 | |
| 5.4.2 | 策略只走 `wan` 时 | `uci set mwan3.default_rule_v4.use_policy='wan_only'; uci commit mwan3; mwan3 restart`（规则名按本机 `uci show mwan3` 调整），再抓 | `wanb` 的设备上仍有采集端的 echo request 和 reply，`wan.latency_ms{wanb:…}` 仍有数据：绑定设备优先于策略路由。做完把 `use_policy` 改回原值并 `mwan3 restart` | |

### 5.5 作为接入点的路由器（`wan` 兜底）

需要一台按「哑接入点」配置的设备：`lan` 接上级路由器，`wan` 接口仍在配置中但不接线。

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 5.5.1 | `lan` 有网关 | `lan` 用 DHCP 客户端或静态地址加 `option gateway`，重启采集端，等 2 分钟 | `diagnose` 中没有 `wan.up{wan}`；没有「WAN down」告警。`lan` 带默认路由，所以它本身算作 WAN：`wan.up{lan}` 为 1，「路由器」标签页有 `lan` 一行和经 `lan` 测得的延迟，这是预期行为，记下延迟即可 | |
| 5.5.2 | `lan` 没有网关（文档写明的限制） | 去掉 `lan` 的网关，重启采集端 | `wan.up{wan}` 为 0，约 1 分钟后「WAN down」告警触发 | |
| 5.5.3 | 按文档处理 | `uci set network.wan.auto='0'; uci commit network; /etc/init.d/network reload`（或删除 `wan` 接口），重启采集端 | 不再上报 `wan.up{wan}`；已触发的告警按第 5.2.4 行的行为保持，确认即可 | |

## 6. 资源（验收标准 3）

| 项 | 命令 | 期望 | 结果 |
|---|---|---|---|
| 常驻内存，启动 10 分钟后 | `grep -E 'VmRSS\|VmHWM' /proc/$(pidof ovp-agent)/status` | MIPS / ARMv7 上 VmRSS ≤ 约 15 MB | |
| 常驻内存，运行 24 小时后 | 同上 | 与 10 分钟时相比没有持续增长；VmHWM 记下 | |
| 二进制大小 | `ls -l /usr/bin/ovp-agent` | 不超过体积检查的上限：第 6 期起 12 个目标一律 16 MiB（16,777,216 字节，`internal/agentsize`）（文末有本机构建的数字，本地构建的版本信息较短，会小几十字节） | |

## 7. 闪存写入（验收标准 2）

先确认系统日志不写闪存：`uci -q get system.@system[0].log_file` 为空或在 `/tmp` 下。首次登记的一次写入（`/etc/omniviewplus/state.json`、`machine-id`）发生在开始计时之前，所以要在采集端已经连上服务端之后开始。

基线：同一台设备上，先在采集端停用时（`enabled=0`）测 24 小时，再在运行时测 24 小时，两次用同样的命令。

开始时：

```sh
touch /tmp/ovp-marker
cat /proc/diskstats > /tmp/diskstats.before
ubinfo -a 2>/dev/null | grep -i 'erase counter' > /tmp/ubi.before
```

24 小时后：

```sh
find /overlay/upper -newer /tmp/ovp-marker -type f 2>/dev/null   # 没有 /overlay 时：find / -xdev -newer /tmp/ovp-marker -type f
cat /proc/diskstats > /tmp/diskstats.after
ubinfo -a 2>/dev/null | grep -i 'erase counter' > /tmp/ubi.after
diff /tmp/ubi.before /tmp/ubi.after
```

| 项 | 期望 | 基线（停用） | 结果（运行） |
|---|---|---|---|
| `find` 的输出 | 不含 `/overlay/upper/etc/omniviewplus/` 下的文件，也不含任何由采集端写入的文件（其他服务写的文件逐个记下来源） | | |
| overlay 所在块设备在 `/proc/diskstats` 中的写入扇区数（第 10 列）之差 | 与基线相近。NOR 闪存（jffs2）的设备通常不在 `/proc/diskstats` 中，只看 `find` 的结果 | | |
| UBI 擦除计数（NAND 设备） | 不变或与基线相同 | | |

## 8. 系统升级保留身份（验收标准 4）

验收标准 4 已按决定 P3-aa 改写：普通 sysupgrade 只换固件、删除第三方软件包，所以检查的是「保留配置升级后重新安装本包（或刷入已包含 `omniviewplus-agent` 的固件），采集端以原来的身份恢复连接，没有重复设备」；配置与设备令牌由 conffiles 与 keep.d 保留。

1. 面板里记下该路由器的设备 ID。
2. `sysupgrade -l | grep omniviewplus`：期望列出 `/etc/config/omniviewplus`、`/etc/omniviewplus/state.json`、`/etc/omniviewplus/machine-id`。
3. 保留配置升级（不加 `-n`）到同一大版本的另一固件。
4. 原版 OpenWrt 升级后不保留软件包：检查 `ls /etc/init.d/omniviewplus`，不在就重新安装同一个包（配置与状态目录已被恢复）。iStoreOS 是否保留软件包尚未核实（调研报告第 9 节），同样先检查再决定是否重装，并在表中记下实际情况。用在线固件选择器或 attended sysupgrade 生成的固件只含官方软件源中的包，同样要重装。
5. 期望：重装（或包仍在）之后采集端连上，面板里仍是原来的设备 ID，没有新增设备。

| 设备 | 升级前后版本 | 是否需要重装包 | 重装后 `/etc/config/omniviewplus` 是否保留原值（有无 `-opkg` 或 `.apk-new` 文件） | 设备 ID 前 / 后 | 结果 |
|---|---|---|---|---|---|
| A | | | | | |
| B | | | | | |

## 9. 不受支持的目标（P3-s）

| 项 | 操作 | 期望 | 结果 |
|---|---|---|---|
| SDK 中能否选中（在电脑上，需要网络，约 1.8 GB 下载） | `sh packaging/openwrt/omniviewplus-agent/test/depends_test.sh <工作目录>` | 8 行 `ok`：24.10.8 与 25.12.6 上 `bcm53xx/generic`、`x86/legacy` 为 `selectable=n`，`x86/generic`、`ipq40xx/generic` 为 `selectable=y` | |
| （有 `bcm53xx` 设备时）二进制确实不能运行 | 把第 0.3 节工作目录中的 `stage/armv7/ovp-agent` 复制到该设备的 `/tmp`，执行 `/tmp/ovp-agent version`，然后删除 | 报 `Illegal instruction` 一类的错误，说明排除这个目标是对的 | |

## 10. 卸载

| 项 | 命令 | 期望 | 结果 |
|---|---|---|---|
| `uninstall` 拒绝运行 | `ovp-agent uninstall; echo $?` | `ovp-agent: uninstall: this agent was installed by a package manager; …`，退出码 1，服务仍在运行。放在这里做，是因为它若没有拒绝，就会真的删除服务和二进制；那样的话直接做下一行，并在结果中记下 | |
| 卸载 | 24.10 `opkg remove omniviewplus-agent`；25.12 `apk del omniviewplus-agent` | 进程停止；`/usr/bin/ovp-agent`、`/etc/init.d/omniviewplus`、`/usr/share/ovp-agent/install-type` 消失；`/var/run/ovp-agent/` 下没有 `status.json` 和 `credentials.yaml` | |
| 保留身份（P3-c） | `ls /etc/omniviewplus/` | `state.json`、`machine-id` 仍在（重装后以原设备上线；彻底删除用 `rm -r /etc/omniviewplus /etc/config/omniviewplus`） | |

## 已在容器中完成的检查

这些检查不需要真机，已在开发机的 Docker 中完成，供对照：

| 项 | 在哪里做的 | 结果 |
|---|---|---|
| SDK 构建与 procd 下的安装检查（计划 1 Task 15 与修复轮，`sdk_test.sh` + `rootfs_check.sh`） | `openwrt/sdk` 与 `openwrt/rootfs` 的 `x86_64-v24.10.8`、`x86_64-v25.12.6`（按摘要固定），procd 为 1 号进程 | 通过：ipk 与 apk 各一个；服务启动；`OVP_INSTALL_TYPE=package`；令牌不在 `ubus call service list`、`ps`、进程环境、状态文件、`logread` 中；凭据文件 0600；`/etc/config/omniviewplus` 0600；keep.d 含 `/etc/omniviewplus/`；`ovp-agent install`、`uninstall` 在登录 shell 中拒绝；地址带用户信息时不启动且密码不出现；`log_level=loud` 时 procd 在第 6 次退出后停止；旧服务启用、禁用但运行时拒绝启动；卸载后保留状态目录；安装后的二进制与输入逐字节相同 |
| `DEPENDS` 的目标选择（`depends_test.sh`，修复轮） | 官方各目标 SDK，24.10.8 与 25.12.6 | 通过：`bcm53xx`、`x86/legacy` 不可选，`x86/generic`、`ipq40xx` 可选 |
| 按设备架构构建（本任务，`OVP_SDK_ARCH=mipsel_24kc`） | `openwrt/sdk:mipsel_24kc-v24.10.8`、`-v25.12.6`（只按标签固定） | `PASS: sdk_test`，见下方「本任务的结果」 |
| init 脚本单元测试（`init_test.sh`） | `busybox:1.37` 的 ash、`golang:1.26` 中的 dash | `PASS: omniviewplus.init` |
| shellcheck | `koalaman/shellcheck:v0.12.0 -x`，init 脚本与 `test/` 下全部脚本 | 无发现 |
| 推送升级到拒绝现有配置的版本（复审 R5） | `golang:1.26`，无网络 | 回滚：退出码 11，旧二进制回到原位（见 `v0.5.0-release-notes.md`） |

本任务的结果：

| 项 | 结果 |
|---|---|
| `mipsel_24kc` 的包，24.10.8 | `omniviewplus-agent_0.5.0-r1_mipsel_24kc.ipk`，3,875,923 字节；control 为 `Architecture: mipsel_24kc`、`Depends: libc, ca-bundle`、`Installed-Size: 11489280`；包中的 `/usr/bin/ovp-agent` 是 32 位小端 MIPS 的 ELF，11,468,993 字节，sha256 与输入的二进制相同 |
| `mipsel_24kc` 的包，25.12.6 | `omniviewplus-agent-0.5.0-r1.apk`，3,838,683 字节（未解包核对内容；x86_64 的 apk 已在 rootfs 中核对过） |
| 运行 | 两个包都没有在 MIPS 设备或模拟器上安装运行过：第 0.4 节以后的各行 |

本任务修复轮 1 之后用 `go run ./internal/agentsize -config .goreleaser.yaml -out <目录>` 测得的体积（与 2f2e12f 相比：windows/amd64 增加 3,584 字节，windows/arm64 增加 3,072 字节，darwin 两个目标增加 16 字节，其余不变）：

| 目标 | 字节 | 上限 | 余量 |
|---|---|---|---|
| linux/amd64 | 10,444,962 | 10,485,760 | 40,798 |
| linux/arm64 | 9,699,490 | 10,485,760 | 786,270 |
| linux/armv7 | 10,092,706 | 10,485,760 | 393,054 |
| linux/386 | 10,080,418 | 10,485,760 | 405,342 |
| linux/riscv64 | 9,306,274 | 10,485,760 | 1,179,486 |
| linux/mipsle | 11,468,993 | 11,534,336 | 65,343 |
| linux/mips | 11,468,993 | 11,534,336 | 65,343 |
| windows/amd64 | 10,465,792 | 10,485,760 | 19,968 |
| windows/arm64 | 9,533,440 | 10,485,760 | 952,320 |
| darwin/amd64 | 10,564,720 | 11,534,336 | 969,616 |
| darwin/arm64 | 9,888,258 | 11,534,336 | 1,646,078 |
