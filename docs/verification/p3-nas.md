# 第 3 期：NAS 真机验证

对应第 3 期规格第 4 节与第 8 节验收标准 5（六个 NAS 安装页的「验证状态」）、6（调研报告第 9 节「NAS 打包核实记录」中留给真机的事项）、7（群晖套件在非 root 下实测可用与不可用的指标），即第 3 期计划 3 的 Task 12。原计划的 Task 12 简报已过时，本清单按决定 P3-g、P3-h、P3-i、P3-j、P3-x、P3-y 和各任务报告、复审中的「未验证」列表改写。

只有 GitHub 能验证的项（`nas.yml` 里的厂商工具、商店构建、`storecheck`、附加到发布）在 [`p3-first-run.md`](p3-first-run.md)，本清单不重复。Proxmox VE、Kubernetes 与包管理器在 [`p3-platforms.md`](p3-platforms.md)，OpenWrt 在 [`p3-openwrt-agent.md`](p3-openwrt-agent.md) 与 [`p3-luci-feed.md`](p3-luci-feed.md)。

编写时的代码：c43edaf（`phase-3`）
编写日期：2026-12-13

> **本清单中没有任何一项是在真实 NAS 上验证的。** 能在本机做的检查都已在 Docker 中完成，见文末「已在容器中完成的检查」。真机测试由用户自己做（用户决定，2026-12-13）：每一行的「结果」列留空，测完填写「通过」「不通过」或「未验证」，并写上设备、日期和与期望不同的实际输出；不做的行写「未验证」和原因，不要留空。没有某个平台的设备时，整节写「未验证：没有设备」。全部填完之前，六个 NAS 安装页（`site/guide/install-{synology,qnap,fnos,unraid,casaos,truenas}.md` 与 `site/zh/guide/` 下的对应页）的「验证状态」保持「未验证」。

除非另有说明，命令都在 NAS 的 SSH 里以管理员身份执行（群晖、飞牛、CasaOS、TrueNAS 用 `sudo`；威联通的 `admin` 与 unRAID 的 `root` 本身就是 root）。命令中的 `<…>` 换成实际值。**不要 `cat` 任何保存令牌的文件**，下文只用计数检查令牌在不在。

## 0. 测试前准备

### 0.1 设备

| 平台 | 型号 | 系统版本 | 架构（`uname -m`） | 内核（`uname -r`） | Docker 引擎（`sudo docker version --format '{{.Server.Version}}'`） | 结果 |
|---|---|---|---|---|---|---|
| 群晖 DSM 7（第 2 节） | | `grep -E '^(productversion\|buildnumber\|smallfixnumber)=' /etc.defaults/VERSION` | | | | |
| 威联通 QTS 5 或 QuTS hero（第 3 节） | | `getcfg System Version; getcfg System 'Build Number'` | | | | |
| 飞牛 fnOS（第 4 节） | | 系统设置中的版本号 | | | | |
| unRAID（第 5 节） | | `cat /etc/unraid-version` | | | | |
| CasaOS 或 ZimaOS（第 6 节） | | 设置页中的版本号 | | | | |
| TrueNAS SCALE 24.10 及更新（第 7 节） | | `cat /etc/version` | | | | |

内核和引擎版本决定第 1.2 行的期望：只有 Linux 5.12 及更新内核加 Docker Engine 25.0 及更新版本时，只读的 `/` 挂载才对其下的数据卷也只读。

### 0.2 服务端和发布物

- 最好在 v0.5.0 正式发布之后做。NAS 文件在发布之后一段时间才由 `nas` 作业附加上去（见 `p3-first-run.md` 第 3 节）；发布页上没有 `.spk`、`.qpkg`、`.fpk` 或 `casaos-store.tar.gz` 时，先查那一节。
- 发布之前只能用某次 PR 检查运行的 `nas-packages` 构建物（版本 `0.0.0`，采集端从该提交构建）测套件和应用包。这个构建物不受信任（检查模式下 TrueNAS 作业可以改写它），只在测试机上用；容器方式拉的是 `latest` 镜像，即上一个正式版。用这种方式测的行，结果里写明「构建物 <运行链接>」。
- 一个可用的服务端（任何一种安装方式），NAS 能访问到它。服务端地址下文写作 `<服务端>`。

### 0.3 要记下的东西

- 面板「设置 → 设备」中「新建注册令牌」给出的注册令牌 `<令牌>`；它的前 12 个字符记作 `<令牌开头>`，用于检查令牌有没有泄露。「添加设备」给出的是一次性设备令牌，两者都可以用。
- 每台设备在面板里的设备 ID，用于比较升级、重建前后是否还是同一台设备。

## 1. 每个平台都要做的通用检查

下面几项在每个平台的采集端**容器**上都做一次。第 1.1 至 1.3 节的表只说明怎么做，结果按平台填在第 1.4 节的表里。容器名与路径：

| 平台 | 采集端容器名 | 采集端启动前已挂载的数据卷（宿主机路径） |
|---|---|---|
| 群晖 | `ovp-agent` | `/volume1` |
| 威联通 | `ovp-agent` | `/share/CACHEDEV1_DATA` |
| 飞牛 | `omniviewplus-agent` | 数据卷路径用 `df -h` 查（常见为 `/vol1`） |
| unRAID | `omniviewplus-agent` | `/mnt/user`、`/mnt/disk1`、`/mnt/cache`（按实际） |
| CasaOS / ZimaOS | `omniviewplus-agent` | 用 `df -h` 查（ZimaOS 常见为 `/DATA`） |
| TrueNAS | `ovp-agent` | `/mnt/<存储池>` |

### 1.1 容器的基本情况

| # | 项 | 命令 | 期望 |
|---|---|---|---|
| 1.1.1 | 容器以 `rslave` 挂载根目录后能启动（unRAID 用 `ro`，跳过） | `sudo docker inspect -f '{{.State.Status}} {{range .Mounts}}{{if eq .Destination "/host/root"}}{{.Mode}} {{.Propagation}}{{end}}{{end}}' <容器名>` | `running ro rslave`。容器无法创建、报 `is not a shared or slave mount` 时，按安装页「已知限制」把 `ro,rslave` 改成 `ro` 再试，结果里写「需要改成 ro」 |
| 1.1.2 | 用户与特权 | `sudo docker inspect -f '{{.Config.User}} {{.HostConfig.Privileged}} {{.HostConfig.PidMode}} {{.HostConfig.NetworkMode}}' <容器名>` | `10001:10001 false host host`（unRAID 与 CasaOS 的 `User` 可能为空，此时用 `sudo docker exec <容器名> id -u` 核对为 `10001`） |
| 1.1.3 | Docker 套接字的属组 | `stat -c %g /var/run/docker.sock` | 记下组号（安装页写的是：群晖可能为 `0`，unRAID 通常为 `0`，TrueNAS 为 `999`） |
| 1.1.4 | 容器里能看到的指标 | `sudo docker exec <容器名> /usr/local/bin/ovp-agent diagnose \| sed -n '/^collector status:/,/^$/p'` | 每个采集器一行。记下标为 `unsupported` 的采集器和原因；安装页写的是 SMART、ZFS / btrfs 存储池和服务不支持、没有套接字时容器不支持 |
| 1.1.5 | 环境变量里的令牌 | `sudo docker inspect <容器名> \| grep -cE '_TOKEN=[^"]'` | 设备上线前为 `1`（安装时填的令牌）。按各平台小节清除令牌、重建容器之后为 `0`，设备仍在线、设备 ID 不变 |

### 1.2 只读挂载是否覆盖数据卷（复审 p3-03 Task 10 I2）

先在宿主机上建一个所有人都能写的目录，排除文件权限的影响；它在采集端启动之前就已挂载的数据卷上：

```sh
sudo mkdir -m 1777 <数据卷>/ovp-rw-test
sudo docker exec <容器名> touch /host/root<数据卷>/ovp-rw-test/x; echo "exit=$?"
ls -l <数据卷>/ovp-rw-test/
sudo rm -r <数据卷>/ovp-rw-test
```

| # | 项 | 期望 |
|---|---|---|
| 1.2.1 | 采集端启动前已挂载的数据卷 | 内核 ≥ 5.12 且引擎 ≥ 25.0：`touch: …: Read-only file system`，`exit=1`，目录为空。更旧时可能写入成功：如实记下，这正是安装页「只读并不覆盖每个文件系统」所写的情况 |
| 1.2.2 | 采集端启动**之后**才挂载的磁盘（插一个 USB 磁盘，或在 unRAID 上用 Unassigned Devices 挂载；路径用 `df -h` 查） | 磁盘出现在容器里（`sudo docker exec <容器名> ls /host/root<挂载点>`），说明挂载传播有效。对它重复上面的写入测试，记下能否写入（安装页写的是「很可能可写」） |
| 1.2.3 | 重启采集端容器后，对 1.2.2 的磁盘再测一次 | 内核和引擎都够新时为 `Read-only file system` |

1.2.2 的结果若是「可写」，在 `site/guide/install-docker.md` 和中文页上同样注明（参考 Compose 的 `rslave` 行为相同，见调研报告第 9 节「只读绑定挂载的递归性」）。

### 1.3 可选：开启 Docker 套接字

按各平台安装页的方法加上套接字和第 1.1.3 行的组号，重建容器。期望：面板上该设备出现容器列表；`diagnose` 中 `containers` 一行变为 `ok`。做完按需要再关掉。这一步会让采集端容器拥有等同宿主机 root 的权限，只在测试机上做。

### 1.4 通用检查的结果

每格写「通过」「不通过」「未验证」或实际输出；该平台不适用的写「不适用」。

| # | 项 | 群晖 | 威联通 | 飞牛 | unRAID | CasaOS / ZimaOS | TrueNAS |
|---|---|---|---|---|---|---|---|
| 1.1.1 | `rslave` 根目录挂载能启动 | | | | 不适用 | | |
| 1.1.2 | 用户 10001、非特权、host PID 与网络 | | | | | | |
| 1.1.3 | Docker 套接字的组号 | | | | | | |
| 1.1.4 | 容器中不支持的采集器 | | | | | | |
| 1.1.5 | 清除令牌后 `docker inspect` 中没有令牌 | | | | | | |
| 1.2.1 | 启动前已挂载的数据卷只读 | | | | | | |
| 1.2.2 | 启动后挂载的磁盘：能看到、能否写入 | | | | | | |
| 1.2.3 | 重启采集端后该磁盘只读 | | | | | | |
| 1.3 | 可选：开启 Docker 套接字后有容器指标 | | | | | | |

## 2. 群晖 DSM

### 2.1 服务端：Container Manager 项目

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 2.1.1 | 新建项目 | 按安装页「服务端」第 1 至 3 步：项目名 `omniviewplus-hub`，上传 `hub.yaml`（取 `v0.5.0` 标签下的文件） | 项目构建并启动，没有报错 | |
| 2.1.2 | 设置码与管理员 | `sudo docker exec ovp-hub cat /data/setup-code`，打开 `http://<NAS>:4399` 创建管理员 | 设置码能读到，管理员创建成功 | |
| 2.1.3 | 用户与卷 | `sudo docker exec ovp-hub id -u; sudo docker volume ls \| grep ovp-hub-data` | `10001`；有一个名称以 `ovp-hub-data` 结尾的卷 | |
| 2.1.4 | `docker compose` 命令 | `sudo docker compose version; sudo docker-compose version` | 记下哪一个可用（安装页的 SSH 升级用 `docker compose`，见 2.7） | |

### 2.2 采集端套件：安装

| # | 项 | 操作或命令 | 期望 | 结果 |
|---|---|---|---|---|
| 2.2.1 | 套件文件与处理器匹配 | 按「控制面板 → 信息中心」的处理器选 `x86_64`、`aarch64` 或 `armv7` 的 `.spk` | 记下处理器型号与所选文件 | |
| 2.2.2 | 未签名套件的手动安装 | 套件中心 →「手动安装」，选择 `.spk` | 记下 DSM 的提示原文：是否要求先把「信任级别」改为「任何发行者」。安装页按「可能要求」写的，以这里为准 | |
| 2.2.3 | 平台列表 | 同上 | 套件中心接受该文件，没有「与此设备不兼容」之类的提示（`INFO` 的 `arch` 列表与本机型匹配） | |
| 2.2.4 | 向导检查：地址带用户信息 | 向导中服务端地址填 `https://u:s3cret@mon.example.com` | 向导报错、不继续，什么都没有安装 | |
| 2.2.5 | 向导检查：令牌含非法字符 | 令牌填 `abc def` | 向导报错、不继续 | |
| 2.2.6 | 正常安装 | 填 `<服务端>`、`<令牌>`、可选显示名，勾选安装后启动 | 安装成功（这也说明 DSM 接受 `scripts/` 中多出来的 `common` 文件）；一分钟内设备在面板上线 | |
| 2.2.7 | 向导值传到了安装脚本 | `sudo grep '^hub:' /var/packages/OmniViewPlusAgent/var/config.yaml; sudo grep -c -E '^(token\|enroll_token):' /var/packages/OmniViewPlusAgent/var/config.yaml` | 第一行是所填地址；第二个命令输出 `1` | |
| 2.2.8 | `var` 目录与文件权限 | `ls -ld /var/packages/OmniViewPlusAgent/var; sudo ls -ln /var/packages/OmniViewPlusAgent/var/` | `var` 是指向 `@appdata` 下目录的符号链接（记下目标）；`config.yaml` 为 `-rw-------`，属主是套件用户的 UID；有 `state` 目录和 `ovp-agent.log` | |
| 2.2.9 | 套件用户 | `sudo stat -c '%U %u' /var/packages/OmniViewPlusAgent/var/config.yaml` | 记下用户名和 UID（DSM 默认用包名 `OmniViewPlusAgent`；第 2.3 节要用这个名字） | |
| 2.2.10 | 进程的用户、命令行与环境 | `pid=$(pidof ovp-agent); stat -c %U /proc/$pid; tr '\0' ' ' < /proc/$pid/cmdline; echo; sudo tr '\0' '\n' < /proc/$pid/environ \| grep -c -e TOKEN -e '<令牌开头>'; sudo tr '\0' '\n' < /proc/$pid/environ \| grep OVP_INSTALL_TYPE` | 第 2.2.9 行的用户；`…/target/bin/ovp-agent run --config /var/packages/OmniViewPlusAgent/var/config.yaml`；`0`；`OVP_INSTALL_TYPE=package` | |
| 2.2.11 | 日志中没有令牌 | `sudo grep -c '<令牌开头>' /var/packages/OmniViewPlusAgent/var/ovp-agent.log` | `0` | |
| 2.2.12 | 套件中心的状态 | 套件中心刷新；`pidof ovp-agent` | 显示「运行中」；只有一个 PID（状态脚本按解析后的路径识别进程，不受 DSM 传入的路径写法影响） | |
| 2.2.13 | 退出后不自动重启 | `sudo kill -9 $(pidof ovp-agent); sleep 30; pidof ovp-agent` | 没有进程；套件中心刷新后显示已停止（安装页「已知限制」：DSM 不会自动重启）。之后在套件中心点「运行」恢复 | |
| 2.2.14 | 以 root 运行 `diagnose` 被拒绝（预检 A13） | `sudo /var/packages/OmniViewPlusAgent/target/bin/ovp-agent diagnose --config /dev/null; echo "exit=$?"` | 拒绝运行不属于 root 的程序，退出码非 0。**不要加 `--force`** | |
| 2.2.15 | 最旧的 armv7 DSM（有这类机型时） | 2.2.6 在 armv7 机型上 | 程序能运行（没有 `Illegal instruction`、`kernel too old`），设备上线 | |

### 2.3 采集端套件：非 root 指标（验收标准 7）

在第 2.2 节装好的 NAS 上，用同一版本的程序分别以**套件用户**、**root** 和**容器**运行 `diagnose`，比较三者的输出。root 那一份不能用套件的程序（第 2.2.14 行会拒绝），用从发布物下载、核对过签名清单的副本，放在只有 root 能写的目录里。`<架构>`：`x86_64` 写 `amd64`，`aarch64` 写 `arm64`，`armv7l` 写 `armv7`。

```sh
V=0.5.0; A=<架构>
BIN=/var/packages/OmniViewPlusAgent/target/bin/ovp-agent
U=$(sudo stat -c %U /var/packages/OmniViewPlusAgent/var/config.yaml)

# 1. 套件用户
sudo -u "$U" env OVP_INSTALL_TYPE=package "$BIN" diagnose --config /dev/null >/tmp/ovp-package.txt 2>&1

# 2. root，用核对过的发布物副本
mkdir -p /tmp/ovp-dl && cd /tmp/ovp-dl
curl -fsSLO https://github.com/tsix2019/omniviewplus/releases/download/v$V/SHA256SUMS
curl -fsSLO https://github.com/tsix2019/omniviewplus/releases/download/v$V/ovp-agent_${V}_linux_${A}.tar.gz
grep " ovp-agent_${V}_linux_${A}.tar.gz\$" SHA256SUMS | sha256sum -c -
tar -xzf ovp-agent_${V}_linux_${A}.tar.gz ovp-agent
cmp ovp-agent "$BIN" && echo same-binary
sudo mkdir -m 0700 /root/ovp-diag
sudo cp ovp-agent /root/ovp-diag/ovp-agent
sudo chown root:root /root/ovp-diag/ovp-agent
sudo chmod 0755 /root/ovp-diag/ovp-agent
sudo env OVP_INSTALL_TYPE=package /root/ovp-diag/ovp-agent diagnose --config /dev/null >/tmp/ovp-root.txt 2>&1

# 3. 容器（第 2.5 节的 Container Manager 项目在运行时）
sudo docker exec ovp-agent /usr/local/bin/ovp-agent diagnose >/tmp/ovp-container.txt 2>&1

# 比较
grep -E '^(ovp-agent |collectors|unsupported metrics on this platform):' /tmp/ovp-package.txt /tmp/ovp-root.txt /tmp/ovp-container.txt
for f in package root container; do
  awk '/^samples/{s=1; next} /^$/{s=0} s{print $1}' /tmp/ovp-$f.txt | sed 's/{.*//' | sort -u >/tmp/ovp-$f.metrics
done
echo '== root 有、套件用户没有:'; comm -13 /tmp/ovp-package.metrics /tmp/ovp-root.metrics
echo '== 套件用户有、root 没有:'; comm -23 /tmp/ovp-package.metrics /tmp/ovp-root.metrics
for f in package root container; do echo "== $f"; sed -n '/^collector status:/,/^$/p' /tmp/ovp-$f.txt; done
```

做完删除临时文件：`sudo rm -r /root/ovp-diag; rm -r /tmp/ovp-dl /tmp/ovp-*.txt /tmp/ovp-*.metrics`。三份输出不含令牌（`diagnose` 不连接服务端，`--config /dev/null` 也不读令牌），可以附在结果里。

| # | 项 | 期望 | 结果 |
|---|---|---|---|
| 2.3.1 | 三份输出的首行 | 都是 `ovp-agent 0.5.0 (linux/<架构>)`；`same-binary` 出现（套件的程序就是发布物里的程序） | |
| 2.3.2 | 「套件用户有、root 没有」 | 为空 | |
| 2.3.3 | 「root 有、套件用户没有」 | 记下全部指标名，这就是验收标准 7 要的「不可用」清单 | |
| 2.3.4 | 套件实际运行时的表现 | 面板中该设备上，第 2.3.3 行的指标显示为「不支持」，其余有数据 | |

按 `collector status` 一节逐个采集器填写下表（「可用」= 该采集器为 `ok` 且其指标出现在 `samples` 中；「部分」= 有数据但 `unsupported` 列出了其中一些指标，写明哪些；「不可用」= `unsupported` 或没有任何样本，写明原因一栏的原文）。「容器」一列不挂 Docker 套接字：

| 采集器 | 内容 | 套件用户 | root | 容器 |
|---|---|---|---|---|
| `host` | CPU、内存、交换、负载、运行时间 | | | |
| `disk` | 各存储空间的磁盘用量 | | | |
| `diskio` | 磁盘 I/O | | | |
| `net` | 网络 | | | |
| `sensors` | 温度 | | | |
| `pools` | md 阵列、btrfs 存储池 | | | |
| `smart` | 磁盘健康 | | | |
| `services` | 失败的 systemd 单元 | | | |
| `gpu` | GPU | | | |
| `containers` | 容器 | | | |
| （快照）进程 | `snapshot processes` 一节：其他用户的进程是否缺字段 | | | |

预计（来自 Task 3 报告，尚未测量）：套件用户下 `smart`、`containers`、`pools` 的 btrfs 部分和 `gpu` 不可用，其余可用。填完后按第 9 节把这张表写进群晖页「已知限制」第一条。

### 2.4 采集端套件：升级与卸载

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 2.4.1 | 升级（需要比已装版本更新的 `.spk`；没有时写「未验证：没有更新的版本」） | 下载新版本，套件中心「手动安装」 | 没有向导；`config.yaml` 与 `state/` 保留（`sudo ls -ln /var/packages/OmniViewPlusAgent/var/`），面板中仍是原设备 ID，版本更新 | |
| 2.4.2 | 卸载并保留数据 | 套件中心卸载，向导中选保留 | `/var/packages/OmniViewPlusAgent/var/` 下的 `config.yaml`、`state/` 仍在（`sudo ls -la /volume1/@appdata/OmniViewPlusAgent/`，按第 2.2.8 行记下的目标） | |
| 2.4.3 | 保留后重新安装 | 再次手动安装同一文件；向导中地址填同一个服务端，令牌留空 | 安装成功，面板中仍是原设备 ID | |
| 2.4.4 | 卸载并删除数据 | 卸载，向导中选删除 | `@appdata/OmniViewPlusAgent` 目录已不存在（说明 `wizard_delete_data` 传为 `true`、`SYNOPKG_PKG_STATUS` 不是 `UPGRADE`） | |

### 2.5 采集端容器：Container Manager 项目与 `.env`

按安装页「采集端：容器方式」做。做之前先卸载套件（一台 NAS 只装一个采集端），或者用面板里另一个令牌，测完删掉多出来的设备。

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 2.5.1 | 写 `.env` | 安装页第 2 步的代码块 | `sudo ls -l .env` 为 `-rw-------`，属主 root；令牌没有出现在屏幕上 | |
| 2.5.2 | 共享文件夹的 ACL 是否暴露 `.env` | `sudo synoacltool -get /volume1/docker/omniviewplus-agent/.env` | 记下输出：没有 ACL（`is not ACL mode`）或只有管理员的条目为通过；有 `everyone` 或普通用户、用户组的读权限为不通过，按安装页写「放在只有管理员能打开的共享文件夹里」 | |
| 2.5.3 | Container Manager 是否读取 `.env` | 安装页第 3 步新建项目 `omniviewplus-agent` | 项目创建并启动，没有 `required variable OVP_HUB is missing a value`；一分钟内设备上线。读不到时记下报错，并按安装页的后备方法（在编辑器中替换值）完成，结果写「不读取 `.env`」 | |
| 2.5.4 | 通用检查 | 第 1.1 至 1.2 节，容器名 `ovp-agent` | 见第 1 节；结果填在第 1.4 节 | |
| 2.5.5 | 删掉令牌后重建 | 删除 `.env` 中令牌那一行，在 Container Manager 中停止并重新构建项目；再做第 1.1.5 行 | 计数为 `0`；设备 ID 不变 | |

### 2.6 「停止」与「清理」

Container Manager 的帮助说「清理」会删除卷；这是否包括命名卷尚未核实。只在采集端项目上做（最坏情况是采集端需要再次填写令牌）。**不要在保存真实数据的服务端项目上点「清理」。**

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 2.6.1 | 停止后再构建 | 采集端项目「停止」，再「构建」 | `sudo docker volume ls \| grep ovp-agent-state` 仍有；面板中是同一设备 | |
| 2.6.2 | 清理后再构建 | 先在 `.env` 里放回令牌那一行（以免需要时无法重新注册）；采集端项目「清理」，然后 `sudo docker volume ls \| grep ovp-agent-state`，再「构建」 | 记下卷是否还在。还在、并且构建后仍是同一设备：安装页「停止，不要用清理」一句可以放宽。卷被删除：面板中多出一台新设备，安装页的说法保持不变并改为已实测；删掉多出的设备 | |

### 2.7 用 SSH 升级容器

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 2.7.1 | `docker compose pull` 与 `up -d` | 安装页「升级」中的三条命令，在服务端项目文件夹里执行（有新镜像时才会真的替换；否则只核对命令能执行） | 命令可用（第 2.1.4 行）；容器重建 | |
| 2.7.2 | Container Manager 是否接受界面外的改动 | 回到 Container Manager 的项目列表 | 项目仍正常显示和启停，没有「项目已损坏」之类的提示 | |

## 3. 威联通

下文 `Q` 表示应用目录：

```sh
Q="$(/sbin/getcfg OmniViewPlusAgent Install_Path -f /etc/config/qpkg.conf)"; echo "$Q"
```

### 3.1 服务端：Container Station 应用程序

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 3.1.1 | 创建应用程序 | 按安装页「服务端」第 1 至 3 步，粘贴 `v0.5.0` 标签下的 `hub.yaml` | 验证通过并创建，容器运行 | |
| 3.1.2 | 设置码与管理员 | `docker exec ovp-hub cat /data/setup-code`，打开 `http://<NAS>:4399` | 管理员创建成功 | |

### 3.2 QPKG：安装与属主（决定 P3-x）

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 3.2.1 | 允许未签名应用 | App Center 设置 | 记下该选项的界面名称原文 | |
| 3.2.2 | 手动安装 | App Center 手动安装 `x86_64` 或 `arm_64` 的 `.qpkg` | 安装成功；`echo "$Q"` 是 `/share/CACHEDEV1_DATA/.qpkg/OmniViewPlusAgent` 一类的路径（记下） | |
| 3.2.3 | 说明页 | App Center 中点「打开」 | 显示说明页。显示 404 时记下，按计划 3「规格澄清」第 4 条的备选方案处理（去掉 `QPKG_WEBUI` 等三行、页面写明没有「打开」按钮） | |
| 3.2.4 | 设置之前不启动采集端 | `pidof ovp-agent; ls -ln "$Q"` | 没有进程；目录里有 `ovp-agent`、`config.yaml`、`OmniViewPlusAgent.sh`、`web/` | |
| 3.2.5 | 每个文件都属于 root | `ls -ln "$Q"; find "$Q" ! -user 0 -print` | 第一列属主、属组都是 `0`；`find` 没有输出。这也说明 QDK 的 `CMD_CHOWN` 在 `find -exec … +` 中可用 | |
| 3.2.6 | 安装后没有组或其他用户可写的文件（复审 R4） | 安装后立即：`find "$Q" ! -type l \( -perm -0020 -o -perm -0002 \) -print` | 没有输出 | |
| 3.2.7 | 上级目录（复审 R1） | `ls -ld "$Q" "$(dirname "$Q")" "$(dirname "$(dirname "$Q")")" /share` | 记下每一级的属主与权限；`.qpkg` 及以上若有普通用户可写的目录，写进结果（服务脚本的检查不覆盖上级目录） | |
| 3.2.8 | QTS 的 `find` 支持检查用到的选项 | `find "$Q" \( ! -user 0 -o \( ! -type l \( -perm -0020 -o -perm -0002 \) \) \) -exec echo found {} +; echo "exit=$?"` | 没有 `unrecognized`、`invalid` 之类的报错，没有 `found` 行，`exit=0`。不支持时采集端会拒绝启动（失败即关闭），记下报错原文 | |
| 3.2.9 | `chown -h` 只改链接本身 | `cd /tmp && ln -s /etc/hosts ovp-link-test && chown -h 0:0 ovp-link-test; echo "exit=$?"; ls -ln /etc/hosts; rm ovp-link-test` | `exit=0`；`/etc/hosts` 的属主不变 | |
| 3.2.10 | root 的 umask | `umask` | 记下（决定 QTS 自己往应用目录写的文件是否组或其他用户可写，见 3.3.5） | |

### 3.3 QPKG：设置、运行与启动检查

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 3.3.1 | 填写设置并启动 | 按安装页第 5 至 7 步编辑 `"$Q"/config.yaml`，App Center 停止并启动 | 一分钟内设备上线 | |
| 3.3.2 | 进程 | `pid=$(pidof ovp-agent); stat -c %u /proc/$pid; tr '\0' ' ' < /proc/$pid/cmdline; echo; readlink /proc/$pid/cwd; tr '\0' '\n' < /proc/$pid/environ \| grep -c -e TOKEN -e '<令牌开头>'` | `0`（root）；`./ovp-agent run --config ./config.yaml`；`$Q`；`0` | |
| 3.3.3 | 日志与设置文件 | `grep -c '<令牌开头>' "$Q"/ovp-agent.log; ls -ln "$Q"/config.yaml` | `0`；`-rw-------`，属主 `0` | |
| 3.3.4 | 以 root 运行的效果 | 面板中该设备 | NAS 有 `smartctl` 时有 SMART 数据；有容器列表（安装页：无需额外开启） | |
| 3.3.5 | 重启 NAS 后仍能启动 | 重启 NAS，等它起来；`pidof ovp-agent`，再做 3.2.5、3.2.6 的两条 `find` | 有进程，设备重新上线；两条 `find` 仍没有输出。没有进程时运行 `cd "$Q" && sh ./OmniViewPlusAgent.sh restart` 看原因：若是 QTS 在安装后写入的文件触发了检查，记下文件名与权限 | |
| 3.3.6 | 启动检查：组可写的文件 | `chmod g+w "$Q"/ovp-agent; cd "$Q" && sh ./OmniViewPlusAgent.sh restart; pidof ovp-agent` | 输出 `not starting: …(decision P3-x)`；没有进程；App Center 显示未运行。之后 `chmod g-w "$Q"/ovp-agent` 并再 `restart`，恢复运行 | |
| 3.3.7 | 启动检查：程序是符号链接 | `cd "$Q" && mv ovp-agent ovp-agent.real && ln -s ovp-agent.real ovp-agent && sh ./OmniViewPlusAgent.sh restart; pidof ovp-agent` | 拒绝启动，没有进程。之后 `rm ovp-agent && mv ovp-agent.real ovp-agent` 并 `restart` | |
| 3.3.8 | 地址带用户信息时拒绝启动（P3-r） | `config.yaml` 中 `hub: "https://u:s3cret@mon.example.com"`，`restart`；`grep -c s3cret "$Q"/ovp-agent.log` | 不启动；输出里没有 `s3cret`；计数 `0`。之后改回原地址 | |
| 3.3.9 | 停用应用 | App Center 中停用；`/sbin/getcfg OmniViewPlusAgent Enable -u -d FALSE -f /etc/config/qpkg.conf; pidof ovp-agent` | `FALSE`；没有进程。重新启用后为 `TRUE`，采集端运行 | |
| 3.3.10 | 退出后不自动重启 | `kill -9 $(pidof ovp-agent); sleep 30; pidof ovp-agent` | 没有进程（安装页：QTS 不会自动重启）。之后在 App Center 启动 | |

### 3.4 QPKG：升级与卸载

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 3.4.1 | 升级（需要更新的 `.qpkg`；没有时写「未验证：没有更新的版本」） | 手动安装新版本 | `config.yaml` 与 `state/` 保留（安装页标为未验证），仍是原设备 ID；之后 3.2.5、3.2.6 的 `find` 仍没有输出 | |
| 3.4.2 | 卸载 | App Center 移除 | `ls "$Q"` 报不存在；`/home/httpd/cgi-bin/qpkg/OmniViewPlusAgent` 链接已删除 | |

### 3.5 采集端容器：Container Station

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 3.5.1 | 变量能否不写进 YAML | 创建 `omniviewplus-agent` 应用程序时，看 Container Station 有没有环境变量或 `.env` 的输入处 | 记下有没有。没有时按安装页在编辑器里替换 `${…}` 值 | |
| 3.5.2 | 创建并上线 | 安装页「采集端：容器方式」第 1 至 3 步 | 一分钟内设备上线 | |
| 3.5.3 | 通用检查 | 第 1.1 至 1.2 节，容器名 `ovp-agent`，数据卷 `/share/CACHEDEV1_DATA` | 见第 1 节；结果填在第 1.4 节 | |
| 3.5.4 | 删掉令牌后重建 | 在 YAML 中清空令牌，重新创建应用程序；第 1.1.5 行 | `0`；设备 ID 不变 | |

## 4. 飞牛 fnOS

`.fpk` 只有在维护者记录了 fnpack 的校验和之后才会构建（`p3-first-run.md` 第 1.1 行）。发布中没有 `.fpk` 时整节写「未验证：发布中没有 fpk」。

### 4.1 未签名包的安装

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 4.1.1 | 手动安装的入口 | 在应用中心找手动安装；找不到时 SSH 下 `appcenter-cli --help` | 记下实际可行的方法与提示原文（安装页标为未验证）。都不行时按计划 3「规格澄清」改写飞牛页 | |

### 4.2 服务端

| # | 项 | 操作或命令 | 期望 | 结果 |
|---|---|---|---|---|
| 4.2.1 | 安装 | 安装 `omniviewplus-hub_0.5.0_fnos_unsigned.fpk` | 安装成功，桌面出现 **OmniViewPlus** 图标 | |
| 4.2.2 | 面板 | 点图标 | 在 `4399` 端口打开面板 | |
| 4.2.3 | 设置码 | `sudo docker exec omniviewplus-hub cat /data/setup-code` | 能读到，管理员创建成功 | |
| 4.2.4 | 用户 | `sudo docker exec omniviewplus-hub id -u` | `10001` | |

### 4.3 采集端与向导

| # | 项 | 操作或命令 | 期望 | 结果 |
|---|---|---|---|---|
| 4.3.1 | 向导检查 | 安装 `omniviewplus-agent_0.5.0_fnos_unsigned.fpk`，地址填 `https://u:s3cret@mon.example.com` | 向导报错、不继续 | |
| 4.3.2 | 正常安装 | 填 `<服务端>`、`<令牌>` | 安装成功；**不需要手动重启**，一分钟内设备上线（说明项目在 `install_callback` 写好 `agent.env` 之后才启动，计划 3「规格澄清」第 8 条） | |
| 4.3.3 | `agent.env` 的位置与内容 | `F=$(sudo find / -xdev -name agent.env -path '*omniviewplus*' 2>/dev/null); echo "$F"; sudo ls -l "$F"; sudo grep -c '^OVP_HUB=' "$F"; sudo grep -c 'TOKEN=' "$F"` | 记下路径（即 `TRIM_PKGVAR`）；`-rw-------`；`1`；`1`（说明向导值传到了回调） | |
| 4.3.4 | Compose 读取 `env_file` 并去掉引号 | `sudo docker exec omniviewplus-agent sh -c 'echo "[$OVP_HUB]"'` | `[<服务端>]`，两边没有单引号（Compose v1 会保留引号，采集端随即拒绝启动） | |
| 4.3.5 | 应用中心的状态 | 应用中心中该应用 | 显示运行中（`cmd/main status` 能以套件用户执行 `docker inspect`） | |
| 4.3.6 | 通用检查 | 第 1.1 至 1.2 节，容器名 `omniviewplus-agent` | 见第 1 节；结果填在第 1.4 节 | |

### 4.4 清除令牌

| # | 项 | 操作或命令 | 期望 | 结果 |
|---|---|---|---|---|
| 4.4.1 | 清除 | 按安装页：应用设置中保留地址、两个令牌字段留空、保存；`sudo grep -c 'TOKEN=' "$F"` | `0`（`agent.env` 已不含令牌） | |
| 4.4.2 | 停止并启动后检查容器 | 应用中心停止、启动；`sudo docker inspect omniviewplus-agent \| grep -c 'TOKEN='` | `0`，设备仍在线、设备 ID 不变。记下 fnOS 是新建了容器还是重启了旧容器（`sudo docker inspect -f '{{.Created}}' omniviewplus-agent` 前后对比） | |
| 4.4.3 | 计数不是 `0` 时的后备方法 | 按安装页：同一地址、令牌留空，卸载后重新安装 | 计数为 `0`；仍是原设备 ID（状态卷保留时）。没有做这一行时写「不需要」 | |

### 4.5 升级与卸载

| # | 项 | 操作或命令 | 期望 | 结果 |
|---|---|---|---|---|
| 4.5.1 | 升级（需要更新的版本；没有时写「未验证」） | 覆盖安装新 `.fpk` | `agent.env` 与设备令牌保留，仍是原设备 ID；服务端数据保留 | |
| 4.5.2 | 卸载后的卷 | 卸载两个应用；`sudo docker volume ls \| grep -i omniviewplus` | 记下剩下的卷名（安装页标为未验证），确认能用 `sudo docker volume rm <卷名>` 删除 | |

## 5. unRAID

本节合并了 `packaging/unraid/SUBMITTING.md`「Test on a real Unraid server」的第 1 至 8 步与决定 P3-y 的检查。在 unRAID 的终端里以 root 执行。

### 5.1 服务端模板

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 5.1.1 | 添加模板 | 安装页「添加模板」的 `wget` 两行（`v0.5.0` 标签） | 两个文件在 `templates-user/` 中 | |
| 5.1.2 | 服务端 | 「Docker → Add Container」选 `omniviewplus-hub`，应用 | 容器运行；日志中没有权限错误（`docker logs omniviewplus-hub 2>&1 \| grep -ci 'permission denied'` 为 `0`） | |
| 5.1.3 | appdata 的属主 | `ls -ldn /mnt/user/appdata/omniviewplus-hub; ls -ln /mnt/user/appdata/omniviewplus-hub` | 目录属于 `99 100`；有 `ovp.db` 和 `master.key`，权限 `0600`，属于 `99` | |
| 5.1.4 | 设置码 | `cat /mnt/user/appdata/omniviewplus-hub/setup-code` | 能读到，管理员创建成功 | |

### 5.2 采集端模板（决定 P3-y）

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 5.2.1 | 应用时生成的命令 | 「Add Container」选 `omniviewplus-agent`，填地址和一个令牌，应用；看应用时显示的 `docker run` 命令 | 有 `-v 'omniviewplus-agent-state':'/var/lib/ovp-agent':'rw'`、`-v '/':'/host/root':'ro'`、`-v '/mnt':'/host/root/mnt':'ro,slave'`、`--pid=host`；**没有** `--user` 和 `--privileged` | |
| 5.2.2 | 卷与进程用户 | `docker volume ls \| grep omniviewplus-agent-state; ps -o user,pid,args -C ovp-agent` | 卷存在；进程用户为 `10001` | |
| 5.2.3 | 多出来的空目录 | `find / -xdev -maxdepth 4 -type d -name omniviewplus-agent-state 2>/dev/null; ls -ld /usr/local/emhttp/omniviewplus-agent-state 2>&1` | 记下 Docker 管理器有没有建出这个名字的目录、在哪里（安装页标为未验证） | |
| 5.2.4 | 上线与磁盘用量 | 面板中该设备的磁盘 | 一分钟内上线；记下磁盘用量里有哪些挂载点：阵列（`/mnt/disk*`、`/mnt/user`）与存储池（`/mnt/cache` 等）是否都在 | |
| 5.2.5 | 通用检查 | 第 1.1 节（跳过 1.1.1）、第 1.2 节，容器名 `omniviewplus-agent`，数据卷 `/mnt/user` 与 `/mnt/disk1` | 见第 1 节；结果填在第 1.4 节 | |
| 5.2.6 | 清空令牌 | 编辑容器、清空令牌字段、应用；第 1.1.5 行 | `0`；设备 ID 不变 | |

### 5.3 `/mnt` 的 slave 挂载与之后挂载的磁盘（SUBMITTING 第 5 步）

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 5.3.1 | 采集端运行时用 Unassigned Devices 挂载一块磁盘 | `docker exec omniviewplus-agent ls /host/root/mnt/disks/<磁盘>` | 不重启采集端就能看到（`/mnt` 的 slave 挂载有效） | |
| 5.3.2 | 这块磁盘在容器里能否写入 | 按第 1.2 节：在宿主机上建 `/mnt/disks/<磁盘>/ovp-rw-test`（1777），再 `docker exec omniviewplus-agent touch /host/root/mnt/disks/<磁盘>/ovp-rw-test/x` | 记下结果（安装页写的是「很可能可写」；NTFS、exFAT 磁盘尤其要测）。删除测试目录 | |
| 5.3.3 | 重启采集端后再测 | 重启容器，重复 5.3.2 | 内核与引擎够新时为 `Read-only file system` | |

### 5.4 卸载磁盘与「busy」（SUBMITTING 第 6 步）

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 5.4.1 | 采集端运行时卸载 5.3 的磁盘（启动后挂载的） | Unassigned Devices 中卸载；然后 `grep -l <设备名> /proc/*/mountinfo 2>/dev/null \| head` | 记下 UD 是报「busy」，还是显示已卸载而 `mountinfo` 里仍能找到它（采集端的命名空间仍占用） | |
| 5.4.2 | 采集端运行时卸载一块**启动前**就已挂载的磁盘 | 同上 | 同上，记下表现 | |
| 5.4.3 | 先停采集端再卸载 | 停止采集端容器，卸载，再启动 | 卸载成功，`mountinfo` 中找不到；采集端重新上线（安装页的做法有效） | |

### 5.5 重建与套接字（SUBMITTING 第 7、8 步）

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 5.5.1 | 删除两个容器再添加 | 相同 appdata 文件夹、相同卷 | 服务端保留数据；采集端仍是原设备 | |
| 5.5.2 | 可选：Docker 套接字 | 按模板 Additional Requirements 加 Path 与 `--group-add <第 1.1.3 行的组号>` | 面板中出现容器；记下组号 | |
| 5.5.3 | 卸载 | 安装页「卸载」的三条命令 | appdata、卷和模板都已删除 | |

## 6. CasaOS 与 ZimaOS

商店由 `nas` 作业在发布之后构建、由站点部署到 `/casaos/`（`p3-first-run.md` 第 3 节）。先确认 `curl -fsS https://tsix2019.github.io/omniviewplus/casaos/store.json \| head -c 200` 能取到内容，否则整节写「未验证：商店未上线」。

| # | 项 | 操作或命令 | 期望 | 结果 |
|---|---|---|---|---|
| 6.1 | ZimaOS：添加商店 | 应用商店 → 添加第三方源，地址 `https://tsix2019.github.io/omniviewplus/casaos/store.json` | 出现名为 **OmniViewPlus** 的商店，内有 **OmniViewPlus Hub** 与 **OmniViewPlus Agent** 两个应用，图标正常 | |
| 6.2 | CasaOS 0.4：添加商店 | 同一地址；不接受时试一下有没有其他添加方式 | 记下 CasaOS 是否接受 v2 的 `store.json`（安装页标为未验证）。不接受：安装页保持「请用自定义安装」，并改为已实测 | |
| 6.3 | 服务端 | 安装 **OmniViewPlus Hub** 并打开 | 在 `4399` 端口打开；`sudo docker exec omniviewplus-hub cat /data/setup-code` 能读到，管理员创建成功 | |
| 6.4 | 采集端 | 安装 **OmniViewPlus Agent**；填写前看 `sudo docker ps -a \| grep omniviewplus-agent` | 填写之前容器不断重启（安装页如此写）；在应用设置中填 `OVP_HUB` 与一个令牌、保存后一分钟内上线 | |
| 6.5 | 应用设置中的卷 | 打开两个应用的设置 | 记下命名卷在界面上如何显示、能否被误改为宿主机路径（安装页标为未验证） | |
| 6.6 | 通用检查 | 第 1.1 至 1.2 节，容器名 `omniviewplus-agent` | 见第 1 节；结果填在第 1.4 节 | |
| 6.7 | 清空令牌 | 应用设置中清空令牌、保存；第 1.1.5 行 | `0`；设备 ID 不变 | |
| 6.8 | 自定义安装（不用商店） | 按安装页导入 `v0.5.0` 标签下的两个 Compose 文件，`latest` 改为 `0.5.0` | 两个容器都能运行（在另一台设备上做，或先卸载 6.3、6.4 的应用） | |
| 6.9 | 商店中的版本更新（需要下一个正式版） | 新版本发布、站点重新部署之后打开商店 | 两个应用显示有更新，更新后是新版本，设备 ID 不变。没有新版本时写「未验证」 | |
| 6.10 | 卸载 | 卸载两个应用；`sudo docker volume ls \| grep omniviewplus` | 记下剩下的卷 | |

## 7. TrueNAS SCALE

### 7.1 Install via YAML：服务端

| # | 项 | 操作或命令 | 期望 | 结果 |
|---|---|---|---|---|
| 7.1.1 | 安装 | 按安装页：「Apps → Discover Apps」，Custom App 旁的菜单 →「Install via YAML」，Name `omniviewplus-hub`，粘贴 `v0.5.0` 标签下的 `hub.yaml` | 保存成功，应用运行 | |
| 7.1.2 | 设置码 | `sudo docker exec ovp-hub cat /data/setup-code` | 能读到，管理员创建成功 | |

### 7.2 Install via YAML：采集端

| # | 项 | 操作或命令 | 期望 | 结果 |
|---|---|---|---|---|
| 7.2.1 | 不做变量替换 | 先不填 `OVP_HUB` 直接保存 | 应用能创建，但采集端报缺少服务端地址、不断重启（说明 `${…}` 没有被替换，值是空的）。然后编辑应用填上地址和令牌 | |
| 7.2.2 | 上线与存储池的磁盘用量 | 面板中该设备 | 一分钟内上线；磁盘用量中有各存储池（`/mnt/<存储池>`）。这是 `HOST_ROOT` 与 `rslave` 在 TrueNAS 上有效的证据 | |
| 7.2.3 | 通用检查 | 第 1.1 至 1.2 节，容器名 `ovp-agent`，数据卷 `/mnt/<存储池>` | 见第 1 节；结果填在第 1.4 节 | |
| 7.2.4 | 套接字的组号 | 取消 `docker.sock` 与 `group_add` 几行的注释并保存；`sudo docker inspect -f '{{.HostConfig.GroupAdd}}' ovp-agent; stat -c %g /var/run/docker.sock` | `[999]`；套接字组号也是 `999`（`${DOCKER_GID:-999}` 的默认值保留下来了）；面板中出现容器。做完按需要再注释掉 | |
| 7.2.5 | 编辑应用、清空令牌后卷是否保留 | 编辑应用，把令牌的值清空、保存；第 1.1.5 行；`sudo docker volume ls \| grep ovp-agent-state` | `0`；卷仍在；设备 ID 不变 | |
| 7.2.6 | 删除应用后卷是否保留 | 在「Apps → Installed」中删除采集端应用；`sudo docker volume ls \| grep ovp-` | 记下卷是否还在（安装页标为未验证）。还在时用同一 YAML 重新安装，应仍是原设备 | |

### 7.3 目录应用（catalog，尚未提交）

目录应用在 `packaging/truenas/ix-dev/community/`，渲染要在 CI 或维护者的 fork 里做（`p3-first-run.md` 第 2.2 节与 `packaging/truenas/SUBMITTING.md`）。只有能在 TrueNAS 上从 fork 的目录、或在 PR 合并后从 community 列车安装时才做本节；都不能时整节写「未验证：目录应用无法安装」。

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 7.3.1 | 安装两个目录应用 | 从目录安装 `omniviewplus-hub` 与 `omniviewplus-agent`（采集端在向导中填地址与令牌） | 服务端变为健康（健康检查用镜像里 BusyBox 的 `wget` 访问 `/healthz`）；采集端上线 | |
| 7.3.2 | 风险声明 | 安装向导或应用详情 | 采集端显示 host network、host PID 两项风险；开启 Docker 时还有 docker access | |
| 7.3.3 | 不上报磁盘用量（P3-y） | 面板中该设备；`sudo docker exec <采集端容器> /usr/local/bin/ovp-agent diagnose \| grep -E '^collectors:'` | 没有任何磁盘用量条目，只有磁盘 I/O；`collectors:` 一行里没有 `disk`（`OVP_COLLECTORS=all,-disk`）。记下还缺哪些指标 | |
| 7.3.4 | 用户自己的 `OVP_COLLECTORS` | 在 Additional Environment Variables 中加 `OVP_COLLECTORS=all` 再保存 | 记下目录库是拒绝重复的变量，还是覆盖了默认值。覆盖时（磁盘用量重新出现，而数字是容器的）在目录 README 与 SUBMITTING 中写明，必要时改模板 | |
| 7.3.5 | 套接字默认关闭 | 安装时不勾选 Docker | 没有 `docker.sock` 挂载（`sudo docker inspect -f '{{range .Mounts}}{{.Source}} {{end}}' <采集端容器>`） | |
| 7.3.6 | 状态数据集的属主 | `sudo docker exec <采集端容器> sh -c 'id -u; ls -ldn /var/lib/ovp-agent'` | `10001`；目录属于 `10001 10001`（权限容器生效） | |

## 8. 之前报告中标为「未验证」、上面没有单独成行的事项

| # | 事项 | 来源 | 在哪一行覆盖 |
|---|---|---|---|
| 8.1 | DSM 是否接受 `scripts/common` | p3-03 Task 3–5 报告 | 2.2.6 |
| 8.2 | 向导环境变量能否到达 DSM 7.2.2 及以后的 `preinst`、`postinst`；`SYNOPKG_PKG_STATUS`、`wizard_delete_data` 的取值 | 同上 | 2.2.7、2.4.1、2.4.4 |
| 8.3 | `/var/packages/…/var` 符号链接、信任级别提示、平台列表、最旧 armv7 内核上的 Go 1.26 | 同上 | 2.2.8、2.2.2、2.2.3、2.2.15 |
| 8.4 | QTS：`CMD_CP`、`CMD_CHMOD`、`CMD_MKDIR` 由 qinstall 定义，`pkg_install` 在解包之后运行 | 同上 | 3.2.2、3.2.5（安装成功且属主为 0 即说明） |
| 8.5 | QTS：说明页经 `/home/httpd/cgi-bin/qpkg` 提供、`getcfg … Enable -u -d FALSE` 的语义、升级保留 `config.yaml` | 同上 | 3.2.3、3.3.9、3.4.1 |
| 8.6 | fnOS：`TRIM_*` 变量可用、向导值到达回调、项目在回调之后启动、套件用户能 `docker inspect`、`env_file` 被读取 | 同上 | 4.3.2 至 4.3.5 |
| 8.7 | 所有平台：`rslave` 需要 shared 的 `/` | 同上 | 1.1.1 |
| 8.8 | Container Manager 的「清理」与 `.env`、DSM 上 `docker.sock` 的属组 | p3-03 Task 2 报告 | 2.6.2、2.5.3、1.1.3 |
| 8.9 | unRAID：命名卷与多出的目录、`/mnt` 的 slave 传播、阵列与存储池的磁盘用量 | p3-03 Task 6–8 报告与复审 | 5.2.3、5.3.1、5.2.4 |
| 8.10 | TrueNAS：YAML 完整安装、`rslave`、套接字组 `999`、用户 `OVP_COLLECTORS` 是否被拒绝 | 同上 | 7.2、7.3.4 |
| 8.11 | CasaOS / ZimaOS：界面中的命名卷、`store.json` 导入、CasaOS 的 zip 地址 | 同上 | 6.5、6.1、6.2 |
| 8.12 | 只读不递归、之后挂载的磁盘可写 | p3-03 Task 10 复审 I2、Task 6–8 复审 R1 | 1.2 |
| 8.13 | 群晖 `.env` 的 ACL、飞牛停止并启动是否新建容器 | 调研报告第 9 节 | 2.5.2、4.4.2 |
| 8.14 | QPKG 的 QDK 头部是否可复现、qbuild 是否遵守 `TAR_OPTIONS` | p3-03 Task 3–5 报告 | 不在本清单：见 `p3-first-run.md` 第 2.1.7 行 |

## 9. 完成之后要改的文档

全部填完后按下面改，不要在测试之前改：

1. 各平台页「验证状态」：英文页首行改为 `**Verified on <型号>, <系统及版本>, <方式> <版本>.**`，中文页改为 `**已在 <型号>、<系统及版本>（<方式> <版本>） 实测。**`（`check-docs.mjs` 要求「已在」后与「实测」前各有一个空格），下一段写日期、OmniViewPlus 版本、走通了哪些小节、哪些没做。只走通一部分安装方式时，只写走通的方式，其余在「已知限制」中写明未验证。
2. `site/guide/install-overview.md` 与中文页的「Status / 状态」一列跟着改（`check-docs.mjs` 第 7 项要求与平台页一致）。
3. 群晖页「已知限制」第一条：把「预计可用……这份清单尚未在真机上测量」换成第 2.3 节的实测表（中英文同步；表中不能留尖括号，VitePress 会把它当成标签）。
4. 各页「尚未验证」一条中已实测的项：删去或改成肯定的说法；被推翻的写法（例如「清理」确实删除命名卷、Container Manager 不读 `.env`、CasaOS 不接受 v2 地址、威联通说明页 404、飞牛不允许手动安装）按实测改写，必要时按计划 3「规格澄清」中的备选方案改包，再测一遍。
5. `docs/research/2026-12-10-competitive-research.md` 第 9 节：「群晖 spk 在非 root 下能读取的指标范围」一项写上结论（日期、型号、DSM 版本、可用与不可用的采集器）；「NAS 打包核实记录」各平台条目末尾补一句「真机（<日期>，<型号/版本>）：<结论>」，只写实测到的事实。
6. 发现的问题在 `docs/verification/v0.5.0-release-notes.md` 的「发布前必须补上的」中登记。
7. README.md 与 README.zh-CN.md「Tested platforms / 已测试的平台」中对应平台的「尚未测试」说法，`site/index.md` 与 `site/zh/index.md` 首页「支持的平台」说明（`platforms.note`）中的「未验证」，`SECURITY.md` 中「has not been verified」一类的说法，以及 `docs/ROADMAP.md` 第 3 期的「待真机验证」：按实测结果改写，中英文同步；只实测了一部分时只改那一部分。

## 已在容器中完成的检查

这些检查不需要真机，已在开发机的 Docker 中完成，供对照（细节见各任务报告）：

| 项 | 做法 | 结果 |
|---|---|---|
| 所有 Compose 文件的容器模型（用户 10001、非特权、只读挂载、`HOST_ROOT`、套接字默认关闭） | `go test ./packaging/nas/...`（共用的 `checkHub`、`checkAgent` 与 `TestAllComposeFilesChecked`） | 通过 |
| Compose 语法与变量 | `docker compose config -q`，固定摘要的 `docker:29.7.2-cli`，无网络 | 通过；Synology 采集端未设 `OVP_HUB` 时报错并给出提示 |
| spk 组装 | `build.sh` 以 uid 1001 在 Docker 中用真实的 arm64 程序构建两次 | 两次逐字节相同；成员属主 0/0，时间为 `SOURCE_DATE_EPOCH` |
| spk、QPKG、fnOS 的脚本 | 在 dash、bash、busybox ash 下运行的行为测试（向导检查、启停、任意写法的 `SYNOPKG_PKGDEST`） | 通过 |
| QPKG 属主（P3-x） | 以 root 在 Docker 中运行真实的 `chown` 与服务脚本；拒绝组可写、其他用户可写、符号链接、属主为 1001 的文件 | 通过 |
| qbuild 的容器脚本 | 固定的 `ubuntu:24.04`、`--network none`、只保留三个 capability，用替身 qbuild | 数据压缩包属主 0/0、时间固定、按名称排序；目录交还给调用者 |
| unRAID 模板 | 转换成 Docker 管理器生成的 `docker run` 选项后做共用检查；`xmllint` | 通过 |
| TrueNAS 目录模板 | Jinja 静态检查（允许列表）与 Jinja 3.1.6 的词法、语法解析 | 通过；完整渲染未做（需要 ix_lib，见 `p3-first-run.md`） |
| CasaOS 商店源文件与 `storecheck` | `go test ./packaging/casaos/...`（66 个恶意样例） | 通过；对真实构建输出的检查未做 |

**没有做过的事：** 任何 NAS 上的安装、运行、升级和卸载；QDK 的 `qbuild`、fnpack、TrueNAS `ci.py` 与 CasaOS 商店构建 Action（决定 P3-j，见 `p3-first-run.md`）；套件在 DSM 套件用户下能读取哪些指标。
