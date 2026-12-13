# 第 3 期：Proxmox VE、Kubernetes 与包管理器真机验证

对应第 3 期规格第 5 节与第 8 节验收标准 5（`install-proxmox`、`install-kubernetes`、`install-packages` 三个安装页的「验证状态」），即第 3 期计划 4 的 Task 11。原计划的 Task 11 简报已过时，本清单按决定 P3-k、P3-l、P3-m、P3-n、P3-z 和各任务报告、复审中的「未验证」列表改写。与简报最大的不同：

- **Proxmox（P3-z）：** 本仓库脚本装出的服务端是普通的二进制安装，不设 `OVP_INSTALL_TYPE`，用签名的发布自行升级。`ovp-hub update --check` 因此**不应**说「由包管理器安装」；只有 `community/` 下为 community-scripts 准备的副本是 `package`（第 1.9 节）。
- **Homebrew（P3-k）：** 只提供命令行工具。`ovp-agent install` 拒绝 Homebrew 的副本；服务用安装脚本装；Unix 上不写 `.managed-by` 标记文件。
- **Windows：** Scoop、WinGet 的安装由 `ovp-agent install` 在服务副本旁写标记文件，服务账户对程序目录只有读取和运行权限，目录中的文件都归 Administrators。

只有 GitHub 能验证的项（附属仓库与令牌的推送、ghcr 上的 chart、WinGet 提交）在 [`p3-first-run.md`](p3-first-run.md)，本清单不重复。NAS 在 [`p3-nas.md`](p3-nas.md)。

编写时的代码：c43edaf（`phase-3`）
编写日期：2026-12-13

> **本清单中没有任何一项是在真实环境中验证的。** 能在本机做的检查都已在 Docker 中完成，见文末「已在容器中完成的检查」。真机测试由用户自己做（用户决定，2026-12-13）：每一行的「结果」列留空，测完填写「通过」「不通过」或「未验证」，并写上环境、日期和与期望不同的实际输出；不做的行写「未验证」和原因，不要留空。全部填完之前，`site/guide/install-{proxmox,kubernetes,packages}.md` 与中文页的「验证状态」保持「未验证」。

本清单只能在第一个包含这些产物的正式版本（v0.5.0）**发布之后**做：脚本、chart 和包都从正式发布物安装。命令中的 `<…>` 换成实际值。**不要把令牌写在命令行上，也不要 `cat` 保存令牌的文件**：下文的写法都按安装页，把令牌读入环境变量或 `0600` 的文件。

## 0. 测试前准备

### 0.1 环境

| # | 环境 | 版本（命令） | 架构 | 用于 | 结果 |
|---|---|---|---|---|---|
| P8 | Proxmox VE 8 节点 | `pveversion` | `dpkg --print-architecture` | 第 1 节 | |
| P9 | Proxmox VE 9 节点（有则做） | `pveversion` | | 第 1 节 | |
| PA | arm64 的 Proxmox 移植版节点（有则做） | `pveversion` | `arm64` | 第 1.1.4 行 | |
| K | Kubernetes 集群（k3s、kubeadm 或托管集群；kind 也可，但其「节点」是容器） | `kubectl version`（Server Version）、`helm version --short`、`kubectl get nodes -o wide` | 各节点 | 第 2 节 | |
| MA | Apple 芯片的 Mac | `sw_vers -productVersion`、`brew --version` | `arm64` | 第 3 节 | |
| MI | Intel Mac | 同上 | `x86_64` | 第 3 节 | |
| LB | 装了 Homebrew 的 Linux | `cat /etc/os-release`、`brew --version` | | 第 3.4 节 | |
| W | Windows 10 或 11 | `[Environment]::OSVersion`、`scoop --version`、`winget --version` | `$env:PROCESSOR_ARCHITECTURE` | 第 4 节 | |

### 0.2 服务端和要记下的东西

- 一个可用的服务端，地址下文写作 `<服务端>`。第 1 节会在 Proxmox 上新装一个，其余各节用哪个都可以。
- 面板「设置 → 设备」中「新建注册令牌」给出的注册令牌，前 12 个字符记作 `<令牌开头>`；每台设备的设备 ID，用于比较前后是否是同一台设备。
- 做第 3、4 节之前，确认附属仓库 `tsix2019/omniviewplus-packages` 已经收到 `Casks/ovp-agent.rb` 和 `ovp-agent.json`（`p3-first-run.md` 第 4.3 行）。

## 1. Proxmox VE

在节点的 Shell（网页界面中选中节点 → **Shell**，或 SSH）里以 root 执行。

### 1.1 节点与命令形式

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 1.1.1 | OpenSSL 3 | `openssl version` | `OpenSSL 3.x` | |
| 1.1.2 | 存储 | `pvesm status; pvesm status --storage local-lvm` | 列出存储；第二条只列出 `local-lvm`（没有这个存储时记下实际名字，之后的安装加 `--storage <名字>`） | |
| 1.1.3 | Debian 13 模板（PVE 8 与 PVE 9 各做一次） | `pveam update; pveam available --section system \| grep debian-13-standard` | 至少一行 `debian-13-standard_…_amd64.tar.zst`（安装页要求的；PVE 8 上没有时先装最新更新再试，仍没有就记下，安装页的「适用版本」要改） | |
| 1.1.4 | arm64 移植版上的模板（PA） | 同上 | 记下有没有 `arm64` 的 Debian 13 模板 | |
| 1.1.5 | 下载脚本并看参数 | `curl -fsSLO https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/packaging/proxmox/omniviewplus-lxc.sh; bash omniviewplus-lxc.sh --help` | 打印与安装页「配置」表一致的参数 | |

### 1.2 用默认设置安装

```sh
bash omniviewplus-lxc.sh --version 0.5.0
```

| # | 项 | 期望 | 结果 |
|---|---|---|---|
| 1.2.1 | 先校验后创建 | 输出中先有签名与 SHA-256 校验通过的信息，之后才出现 `pveam` 下载和 `pct create`；没有任何警告被当成通过 | |
| 1.2.2 | 结束时的输出 | 打印 `http://<容器地址>:4399` 和 `pct exec <CTID> -- cat /var/lib/ovp-hub/setup-code`；记下 CTID 与用时 | |
| 1.2.3 | 设置码与管理员 | 上面的 `pct exec` 命令能读到设置码；打开面板创建管理员成功 | |

### 1.3 容器的配置与布局

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 1.3.1 | 容器配置 | `pct config <CTID>` | `unprivileged: 1`、`features: nesting=1`、`cores: 1`、`memory: 512`、`swap: 512`、`onboot: 1`、`tags: omniviewplus`；`description` 中有 `ovp-run-` 加 16 位十六进制的标记 | |
| 1.3.2 | 系统版本与地址 | `pct exec <CTID> -- cat /etc/debian_version; pct exec <CTID> -- hostname -I` | `13.x`；`hostname -I` 打印容器的 IPv4 地址（脚本靠它等地址） | |
| 1.3.3 | 布局与权限 | `pct exec <CTID> -- ls -ld /opt/ovp-hub /opt/ovp-hub/ovp-hub /var/lib/ovp-hub /etc/ovp-hub/ovp-hub.env /usr/local/bin/ovp-hub` | `/opt/ovp-hub` 与程序属于 `ovp-hub`；`/var/lib/ovp-hub` 为 `drwx------ ovp-hub`；`ovp-hub.env` 为 `-rw-r----- root ovp-hub`；`/usr/local/bin/ovp-hub` 是指向 `/opt/ovp-hub/ovp-hub` 的链接 | |
| 1.3.4 | 版本 | `pct exec <CTID> -- /opt/ovp-hub/ovp-hub version` | `0.5.0` | |
| 1.3.5 | 没有设置安装类型 | `pct exec <CTID> -- grep -c '^OVP_INSTALL_TYPE' /etc/ovp-hub/ovp-hub.env` | `0`（P3-z） | |

### 1.4 服务端的服务在非特权、启用 nesting 的容器里启动

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 1.4.1 | 服务状态 | `pct exec <CTID> -- systemctl is-active ovp-hub; pct exec <CTID> -- systemctl --failed --no-legend` | `active`；第二条没有输出 | |
| 1.4.2 | 沙箱选项没有报错 | `pct exec <CTID> -- journalctl -u ovp-hub -b --no-pager \| grep -i -E 'namespace\|sandbox\|permission denied\|operation not permitted'` | 没有输出 | |
| 1.4.3 | 重启容器后仍能启动 | `pct reboot <CTID>`，等一分钟后再做 1.4.1 | 同 1.4.1 | |
| 1.4.4 | 沙箱的实际效果（记录用） | `pct exec <CTID> -- systemd-analyze security ovp-hub --no-pager \| tail -n 1` | 记下总评分；PVE 8 与 PVE 9 各记一次 | |

### 1.5 二进制安装与自行升级（P3-z）

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 1.5.1 | 面板「关于」页 | 打开面板「关于」 | 「安装方式」为「二进制」 | |
| 1.5.2 | `runuser` 可用 | `pct exec <CTID> -- sh -c 'command -v runuser'` | 打印路径 | |
| 1.5.3 | `update --check` | `pct exec <CTID> -- runuser -u ovp-hub -- /opt/ovp-hub/ovp-hub update --check` | 已是最新时为 `ovp-hub is up to date.`；有新版本时为 ``Run `ovp-hub update` to upgrade.``。**不能**出现 `installed by a package manager` | |
| 1.5.4 | 自行升级（需要比已装版本更新的正式版；也可以先用 `--version <更早的已签名版本>` 另装一个容器来做） | 安装页「升级」的两条命令 | 输出 `Updated ovp-hub <旧> -> <新>.`；重启后 `ovp-hub version` 为新版本；管理员与数据都在；`/opt/ovp-hub/ovp-hub.bak` 存在。没有可用的版本时写「未验证：没有更新的版本」 | |
| 1.5.5 | 面板中的升级提示（同上，有新版本时） | 面板「关于」 | 显示有新版本，升级方法是在服务端运行 `ovp-hub update`，而不是「使用系统的包管理器」 | |

### 1.6 失败时的清理（可选）

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 1.6.1 | 创建之前就拒绝 | `bash omniviewplus-lxc.sh --version 0.5.0 --storage does-not-exist; pct list` | 报 `storage does-not-exist not found (see --storage)`，退出码非 0；`pct list` 中没有新容器（模板可能已经下载） | |
| 1.6.2 | 创建之后失败（需要一个没有 DHCP 的网桥） | `bash omniviewplus-lxc.sh --version 0.5.0 --bridge <无 DHCP 的网桥>` | 等不到 IPv4 地址后失败；`pct list` 中没有留下新容器 | |
| 1.6.3 | 保留失败的容器 | 1.6.2 的命令加 `--keep-on-failure` | 容器保留，脚本打印删除它的命令；照着删除 | |

### 1.7 节点上的采集端

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 1.7.1 | 安装 | 面板「设置 → 设备 → 添加设备」的 Linux 命令，在**节点**上执行 | 30 秒内节点出现在总览；`systemctl is-active ovp-agent` 为 `active` | |
| 1.7.2 | 节点的指标 | 面板中该设备 | 有 CPU、内存、磁盘（含 `local-lvm` 所在的卷组或 ZFS 存储池）与容器所在节点的网络 | |
| 1.7.3 | 卸载 | 安装页「卸载」中节点采集端的四条命令 | `systemctl status ovp-agent` 报 `Unit ovp-agent.service could not be found.`；`/opt/ovp-agent` 不存在 | |

### 1.8 与 community-scripts 当前模板比较（D1，维护者，提交前）

`packaging/proxmox/SUBMITTING.md`「Before you start」。本仓库编写 `community/` 时没有访问他们的仓库，这一节是提交前必须先做的一步。

| # | 项 | 操作 | 期望 | 结果 |
|---|---|---|---|---|
| 1.8.1 | 收录条件 | 核对他们 PR 模板中的「Application Requirements」：项目满 6 个月、积极维护、1,000 个以上 star、有正式发布物 | 记下每一条是否满足；有不满足的，本节其余各行与 1.9 节写「未做：不满足收录条件」 | |
| 1.8.2 | 当前规则 | 阅读 `community-scripts/DevScripts` 的 `AGENTS.md` 与 community-scripts.org 的贡献文档 | 记下与 `community/` 文件不符的规则 | |
| 1.8.3 | 固定行 | 把 `community/ct/omniviewplus.sh`、`community/install/omniviewplus-install.sh` 的固定行与他们当前的单二进制脚本（如 `ct/bark-server.sh`、`install/bark-server-install.sh`）逐段比较（SUBMITTING 列出的段落） | 记下差异；按他们的写法改 `community/` 与 `packaging/proxmox/test.sh` 中的断言（单独提交） | |
| 1.8.4 | `arch_resolve` 与分类 | 他们 `core.func` 中的 `arch_resolve`；分类表 | 默认仍为 `amd64` 与 `arm64`；分类 `9` 仍是「Monitoring & Analytics」 | |

### 1.9 社区副本在 fork 中的测试（可选，提交时）

按 SUBMITTING「Test on a real Proxmox VE host」与「Open the pull request」。社区副本遵循他们的约定（不校验签名、从 `main` 加载引擎、`OVP_INSTALL_TYPE=package`），与本仓库脚本不同。

| # | 项 | 期望 | 结果 |
|---|---|---|---|
| 1.9.1 | 从 DevScripts 的 fork 默认安装 | 以「Completed Successfully!」结束，打印 `http://<IP>:4399`；容器内 `cat /opt/ovp-hub/data/setup-code` 能读到设置码 | |
| 1.9.2 | 容器内 `systemctl --failed` 与版本 | 没有失败的单元；`/opt/ovp-hub/ovp-hub version` 为发布版本 | |
| 1.9.3 | 加载 `.env` 后的 `update --check` | `(set -a; . /opt/ovp-hub/.env; set +a; /opt/ovp-hub/ovp-hub update --check)` 报告由包管理器安装，不替换任何东西 | |
| 1.9.4 | 面板 | 升级提示没有「立即升级」，「关于」页安装方式为「安装包」 | |
| 1.9.5 | `update` | 容器内 `echo 0.0.0 >~/.ovp-hub` 后执行 `update`：服务以最新版重启，管理员仍在，`/opt/ovp-hub/.env` 不变 | |
| 1.9.6 | arm64 | 有 arm64 节点时重复 1.9.1；没有时在 PR 中勾选「arm64 not tested」 | |

### 1.10 清理

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 1.10.1 | 删除容器 | `pct stop <CTID>; pct destroy <CTID>; pct list` | 容器已不在列表中 | |
| 1.10.2 | 删除模板（不再需要时） | `pveam list local`，再 `pveam remove local:vztmpl/<模板文件名>` | 模板已删除 | |
| 1.10.3 | 面板中的设备 | 在面板中删除节点设备 | | |

## 2. Kubernetes

示例与安装页一致：发布名 `ovp`，命名空间 `monitoring`。下文 `AGENT_POD` 是某个采集端 Pod 的名字（`kubectl -n monitoring get pods -l app.kubernetes.io/component=agent -o wide`）。在节点上执行的命令：SSH 登录节点；kind 用 `docker exec <节点容器> …`；也可以 `kubectl debug node/<节点> -it --image=busybox:1.37`，在 `/host` 下查看，用完删除 `node-debugger-*` Pod。

### 2.1 chart 与服务端

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 2.1.1 | 匿名拉取 chart | 在没有登录 ghcr.io 的机器上：`helm show chart oci://ghcr.io/tsix2019/charts/omniviewplus --version 0.5.0` | `version: 0.5.0`、`appVersion: 0.5.0`。报未授权时先做 `p3-first-run.md` 第 4.6 行 | |
| 2.1.2 | 安装服务端 | 安装页「安装步骤」第 1 步 | `kubectl -n monitoring get pods` 中 `ovp-omniviewplus-hub-0` 为 `1/1 Running` | |
| 2.1.3 | `NOTES.txt` | `helm install` 打印的内容 | 三条编号提示；第 3 条用 `read -rs`、`--from-env-file` 和 `-f ovp-values.yaml`；没有 `--from-literal`，也没有 `--reuse-values` | |
| 2.1.4 | 设置码与管理员 | 安装页第 2 步（端口转发、`logs … \| grep setup_code`） | 能读到设置码；管理员创建成功 | |

### 2.2 服务端的只读根文件系统

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 2.2.1 | 设置确实生效 | `kubectl -n monitoring get pod ovp-omniviewplus-hub-0 -o jsonpath='{.spec.containers[0].securityContext.readOnlyRootFilesystem}'; echo; kubectl -n monitoring exec ovp-omniviewplus-hub-0 -- touch /opt/x` | `true`；`touch` 报 `Read-only file system` | |
| 2.2.2 | 服务端没有因此出错 | `kubectl -n monitoring logs statefulset/ovp-omniviewplus-hub \| grep -ci -e 'read-only file system' -e 'permission denied'` | `0` | |
| 2.2.3 | 数据目录与临时目录可写 | `kubectl -n monitoring exec ovp-omniviewplus-hub-0 -- ls -l /data; kubectl -n monitoring exec ovp-omniviewplus-hub-0 -- touch /tmp/x` | `/data` 中有数据库与 `master.key`；`/tmp` 可写 | |
| 2.2.4 | 备份与 `kubectl cp` | 安装页「升级」中的两条备份命令 | 备份写成；`./before-upgrade.db` 复制到本机（镜像里的 BusyBox 有 `tar`） | |
| 2.2.5 | 每日备份（次日查看） | `kubectl -n monitoring exec ovp-omniviewplus-hub-0 -- ls /data/backups` | 有一份备份 | |

### 2.3 采集端：初始化容器接管 kubelet 新建的 hostPath

做之前，在每个节点上确认 `/var/lib/ovp-agent-k8s` **不存在**（`ls -ld /var/lib/ovp-agent-k8s`），这样它会由 kubelet 新建。然后按安装页第 3 步建 Secret、给命名空间加 `privileged` 标签、启用采集端。

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 2.3.1 | 每个节点一个 Pod | `kubectl -n monitoring get pods -l app.kubernetes.io/component=agent -o wide` | 每个可调度节点一个 Pod，`1/1 Running` | |
| 2.3.2 | 初始化容器 | `kubectl -n monitoring get pod $AGENT_POD -o jsonpath='{.status.initContainerStatuses[0].name} {.status.initContainerStatuses[0].state.terminated.exitCode}'; echo; kubectl -n monitoring logs $AGENT_POD -c state-dir` | `state-dir 0`；日志为空 | |
| 2.3.3 | 节点上的目录 | 在节点上：`ls -ldn /var/lib/ovp-agent-k8s; ls -ln /var/lib/ovp-agent-k8s` | `drwx------ … 10001 10001`；里面有采集端的状态文件 | |
| 2.3.4 | 上线 | 面板总览 | 约 30 秒后每个节点一台设备（采集端经 `ClusterFirstWithHostNet` 解析服务端的 Service 名） | |
| 2.3.5 | 删除 Pod 后是同一设备 | `kubectl -n monitoring delete pod -l app.kubernetes.io/component=agent`，等新 Pod 运行 | 面板中**没有**多出设备，设备 ID 不变 | |
| 2.3.6 | 已有目录不再接管（再次执行） | 2.3.5 之后看 `kubectl -n monitoring logs <新 Pod> -c state-dir` | 日志为空（目录已属于 10001，不再 chown） | |
| 2.3.7 | 可选：不接管非空目录 | 只在单节点集群上做：节点上 `mkdir -p /var/lib/ovp-agent-k8s/probe && touch /var/lib/ovp-agent-k8s/probe/x`；`helm upgrade … -f ovp-values.yaml --set agent.state.hostPath=/var/lib/ovp-agent-k8s/probe` | 新 Pod 的初始化容器失败，日志为 `/var/lib/ovp-agent is not empty and not owned by 10001: not taking it over`。做完用原来的命令（不带 `--set`）再 `helm upgrade` 一次，删除 `probe` 目录 | |

### 2.4 hostPID 与宿主机挂载

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 2.4.1 | 采集端看到的是节点的进程 | `kubectl -n monitoring exec $AGENT_POD -c agent -- ps -o pid,user,comm \| head -n 20` | 能看到节点上的进程（如 `kubelet` 或 `k3s`、`containerd`）；采集端自己的用户为 `10001` | |
| 2.4.2 | 面板中的进程 | 该节点设备的进程列表 | 有节点的系统进程 | |
| 2.4.3 | 节点的磁盘用量（`HOST_ROOT` 与 `HostToContainer` 传播） | 该节点设备的磁盘 | 是节点的文件系统（`/`、`/var/lib/kubelet` 所在分区等），不是容器的 overlay | |
| 2.4.4 | 可选：「已知限制」中用户 10001 的说明 | 建一个以 10001 运行的测试 Pod：`kubectl run uid10001 --image=busybox:1.37 --restart=Never --env=OVP_DEMO=visible --overrides='{"spec":{"securityContext":{"runAsUser":10001}}}' -- sleep 3600`；在同一节点的采集端 Pod 里：`kubectl -n monitoring exec <同节点的采集端 Pod> -c agent -- sh -c 'tr "\0" "\n" < /proc/$(pgrep -f "sleep 3600" \| head -n 1)/environ \| grep OVP_DEMO'` | 打印 `OVP_DEMO=visible`，与安装页的说明一致。把 `runAsUser` 改为 `10002` 重做时报 `Permission denied`。做完 `kubectl delete pod uid10001` | |
| 2.4.5 | 可选：ICMP 探测 | 节点上 `sysctl net.ipv4.ping_group_range`；面板中给该节点加一个 `icmp` 探测 | 范围包含 10001 时探测成功；否则面板提示需要 `ping_group_range`（安装页「已知限制」） | |

### 2.5 升级与卸载

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 2.5.1 | 用 values 文件升级 | 安装页「升级」中的 `helm upgrade`（有新 chart 版本时用新版本；没有时用同一版本，只核对命令可用） | 成功；服务端 Pod 重建后数据还在；采集端设备不变 | |
| 2.5.2 | 卷声明不可改 | `helm upgrade … -f ovp-values.yaml --set hub.persistence.size=20Gi` | 失败，报 StatefulSet 的 `volumeClaimTemplates` 不能修改（安装页如此写）；之后用不带 `--set` 的命令确认发布状态正常 | |
| 2.5.3 | 卸载 | `helm uninstall ovp --namespace monitoring`；`kubectl -n monitoring get pvc,secret` | 卷声明 `data-ovp-omniviewplus-hub-0` 和 Secret `ovp-enroll` 仍在；节点上的 `/var/lib/ovp-agent-k8s` 仍在。按安装页删除它们 | |

## 3. Homebrew

先在每台机器上确认 cask 安装时会加隔离属性：`echo "$HOMEBREW_CASK_OPTS"` 中不能有 `--no-quarantine`。

### 3.1 每台 Mac 都做（MA 与 MI）

```sh
brew tap tsix2019/omniviewplus https://github.com/tsix2019/omniviewplus-packages
brew install --cask tsix2019/omniviewplus/ovp-agent
```

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 3.1.1 | 渲染出的 cask | `grep -n -E 'version\|postflight\|staged_path\|xattr\|zap\|caveats' "$(brew --repository tsix2019/omniviewplus)/Casks/ovp-agent.rb"` | 记下这些行的原文。去隔离的那一行中，`{{ .StagedPath }}` 被渲染成了 Homebrew 能识别的写法（`staged_path`） | |
| 3.1.2 | 去隔离的钩子有效 | `xattr -p com.apple.quarantine "$(brew --prefix)/Caskroom/ovp-agent/0.5.0/ovp-agent"; ovp-agent version` | 第一条报 `No such xattr`；`ovp-agent version` 首行为 `ovp-agent 0.5.0 (commit …)`，没有「已损坏」或「无法验证开发者」的对话框 | |
| 3.1.3 | 链接指向 Caskroom（macOS 的 `readlink`） | `ls -l "$(brew --prefix)/bin/ovp-agent"; readlink "$(brew --prefix)/bin/ovp-agent"` | 是符号链接，`readlink` 的输出含 `/Caskroom/`（记下原文：绝对路径还是 `../Caskroom/…`） | |
| 3.1.4 | 安装后的提示 | `brew info --cask tsix2019/omniviewplus/ovp-agent` | caveats 写明只安装命令，服务请用安装脚本，并给出 `install-packages` 页的地址 | |
| 3.1.5 | `diagnose` | `ovp-agent diagnose --config /dev/null \| head -n 5` | 能运行 | |
| 3.1.6 | 前台运行 | 安装页「Homebrew」中的两条命令（`read -rs` 输入令牌） | 30 秒内设备上线；`Ctrl-C` 退出。之后在面板中删除这台设备，`rm -rf "$HOME/.ovp-agent"` | |
| 3.1.7 | `ovp-agent install` 拒绝 Homebrew 的副本（P3-k） | `sudo "$(brew --prefix)/bin/ovp-agent" install --hub <服务端>; echo "exit=$?"` | `refusing to install … as a service: Homebrew provides only the command-line tool, …`，退出码非 0，什么都没有安装（`ls /Library/LaunchDaemons/ \| grep -c omniviewplus` 为 `0`） | |
| 3.1.8 | `update --check` | `ovp-agent update --check` | 已是最新时为 `ovp-agent is up to date.`；有新版本时含 `brew upgrade --cask ovp-agent`，不提议替换程序 | |
| 3.1.9 | 升级（需要新版本；没有时写「未验证」） | `brew upgrade --cask ovp-agent; ovp-agent version` | 新版本；3.1.2 仍然成立 | |
| 3.1.10 | 卸载与 `zap` | `brew uninstall --zap --cask ovp-agent; brew untap tsix2019/omniviewplus` | 两条都没有报错（`zap` 没有要删除的东西）；`command -v ovp-agent` 没有输出 | |

### 3.2 Apple 芯片（MA）：cask 与服务并存

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 3.2.1 | 装着 cask 时用安装脚本装服务 | 3.1 的 cask 仍装着；在终端执行面板「添加设备」的 macOS 命令 | 安装成功；30 秒内上线 | |
| 3.2.2 | 服务的副本 | `ls -l /usr/local/bin/ovp-agent; ls /usr/local/bin/ovp-agent.managed-by; sudo launchctl print system/com.tsix2019.omniviewplus.agent \| grep -E 'state\|program'` | 普通文件，属于 `root`；`.managed-by` 不存在（P3-k：Unix 上不写标记）；服务 `running`，程序是 `/usr/local/bin/ovp-agent` | |
| 3.2.3 | Homebrew 的副本不受影响 | `readlink "$(brew --prefix)/bin/ovp-agent"` | 仍指向 `/opt/homebrew/Caskroom/…` | |
| 3.2.4 | 删除服务 | `sudo /usr/local/bin/ovp-agent uninstall`；`sudo launchctl print system/com.tsix2019.omniviewplus.agent` | 第二条报找不到服务；cask 的 `ovp-agent` 仍可用 | |

### 3.3 Intel Mac（MI）：cask 的链接占着 `/usr/local/bin/ovp-agent`

| # | 项 | 命令或操作 | 期望 | 结果 |
|---|---|---|---|---|
| 3.3.1 | 链接的目标 | `readlink /usr/local/bin/ovp-agent` | 含 `/Caskroom/ovp-agent/`（记下原文） | |
| 3.3.2 | 安装脚本停下 | 执行面板「添加设备」的 macOS 命令 | 失败并提示 `/usr/local/bin/ovp-agent is Homebrew's link to its ovp-agent, …; remove it from Homebrew first ("brew uninstall --cask ovp-agent"; …)`；`readlink /usr/local/bin/ovp-agent` 不变；`/Library/LaunchDaemons/` 中没有本项目的 plist | |
| 3.3.3 | 干跑 `--no-service` | 同一条命令末尾加 `--dry-run --no-service` | 打印 `[dry-run] stop before copying: /usr/local/bin/ovp-agent is Homebrew's link to its ovp-agent; …`，退出码 0，什么都不改 | |
| 3.3.4 | `--uninstall` 保留 Homebrew 的链接 | 下载安装脚本（`curl -fsSLO <服务端>/install.sh`），`sudo sh install.sh --uninstall` | 输出 `/usr/local/bin/ovp-agent is Homebrew's link to its ovp-agent and was left alone`；链接仍在，`ovp-agent version` 仍可用 | |
| 3.3.5 | 先卸载 cask 再装服务 | `brew uninstall --cask ovp-agent`，再执行面板命令 | 安装成功；`/usr/local/bin/ovp-agent` 是属于 root 的普通文件，没有 `.managed-by`；设备上线 | |
| 3.3.6 | 服务装着时再装 cask | `brew install --cask tsix2019/omniviewplus/ovp-agent` | 记下 Homebrew 的反应（预计因 `/usr/local/bin/ovp-agent` 已存在而报错、不覆盖）。之后 `sudo /usr/local/bin/ovp-agent uninstall` 清理 | |

### 3.4 Linux 上的 Homebrew（LB）

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 3.4.1 | 能否安装 cask | 3.1 开头的两条命令 | 记下是否成功（安装页写的是「你的 Homebrew 支持在 Linux 上安装 cask 时」）。失败时记下报错原文，安装页的「适用版本」据此改写 | |
| 3.4.2 | 程序与链接 | `readlink -f "$(brew --prefix)/bin/ovp-agent"; ovp-agent version` | 指向 `…/Caskroom/ovp-agent/0.5.0/ovp-agent`；`ovp-agent version` 能运行（macOS 的去隔离钩子不在 Linux 上运行，也不报错） | |
| 3.4.3 | `ovp-agent install` 同样拒绝 | `sudo "$(brew --prefix)/bin/ovp-agent" install --hub <服务端>; echo "exit=$?"` | 与 3.1.7 相同的拒绝 | |
| 3.4.4 | 默认配置文件路径 | `sudo mkdir -p /etc/ovp-agent && echo 'not_a_key: 1' \| sudo tee /etc/ovp-agent/config.yaml >/dev/null; ovp-agent diagnose 2>&1 \| head -n 3; sudo rm -r /etc/ovp-agent` | `diagnose` 报未知的键，并指出 `/etc/ovp-agent/config.yaml`（说明命令行工具在 Linux 上读的是这个文件，与安装页一致）。只在这台机器上没有用安装脚本装过采集端时做 | |
| 3.4.5 | 卸载 | 3.1.10 | 同 3.1.10 | |

## 4. Windows：Scoop 与 WinGet

在**以管理员身份运行**的 PowerShell 中执行，除非另有说明。下文：

```powershell
$d = "$env:ProgramFiles\OmniViewPlus\agent"
function Show-Owners { Get-ChildItem -Force $d | ForEach-Object { '{0}  {1}' -f (Get-Acl -LiteralPath $_.FullName).Owner, $_.Name } }
```

### 4.1 Scoop 全局安装与服务

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 4.1.1 | 安装 | 安装页「Scoop」的三条命令（`--global`） | `ovp-agent version` 为 `0.5.0` | |
| 4.1.2 | 全局路径 | `scoop prefix ovp-agent; Get-Item (scoop prefix ovp-agent) \| Select-Object FullName, LinkType, Target` | `C:\ProgramData\scoop\apps\ovp-agent\current`，`LinkType` 为 `Junction`，指向版本目录（安装页写的是 `%ProgramData%\scoop`） | |
| 4.1.3 | 注册服务 | 安装页的三条命令（`Read-Host` 输入令牌） | 30 秒内上线；`Get-Service OmniViewPlusAgent` 为 `Running` | |
| 4.1.4 | 标记文件 | `Get-Content "$d\ovp-agent.exe.managed-by"; (Get-Acl "$d\ovp-agent.exe.managed-by").Owner` | `scoop-global`；`BUILTIN\Administrators` | |
| 4.1.5 | 程序目录的权限（RX） | `icacls $d; icacls "$d\ovp-agent.exe"` | 目录上 `NT SERVICE\OmniViewPlusAgent:(OI)(CI)(RX)`；文件上 `NT SERVICE\OmniViewPlusAgent:(I)(RX)`；没有该账户的 `(M)` 或 `(F)` | |
| 4.1.6 | 服务只有 RX 也能运行 | 重启服务：`Restart-Service OmniViewPlusAgent; Start-Sleep 30; Get-Service OmniViewPlusAgent` | `Running`；设备在线，指标在更新 | |
| 4.1.7 | 令牌不在进程命令行上 | `(Get-CimInstance Win32_Process -Filter "name='ovp-agent.exe'").CommandLine` | 不含 `<令牌开头>` | |
| 4.1.8 | 不能从服务副本运行 install | `& "$d\ovp-agent.exe" install; $LASTEXITCODE` | 拒绝运行，提示（Scoop 或 WinGet 安装时）用包管理器的 `ovp-agent`；退出码非 0 | |
| 4.1.9 | `update --check` | `ovp-agent update --check` | 已是最新时为 `ovp-agent is up to date.`；有新版本时含 `scoop update -g ovp-agent` | |
| 4.1.10 | 服务副本的 `update --check`（有新版本时） | `& "$d\ovp-agent.exe" update --check`（在**非**管理员窗口中） | 含 `scoop update -g ovp-agent`，并多一行提示以管理员身份再运行一次 `ovp-agent install` 来更新服务（`then run … again as administrator to update the service`） | |

### 4.2 Scoop 升级后重新 install（M4）与卸载

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 4.2.1 | 升级（需要新版本；没有时写「未验证」） | `scoop update; scoop update -g ovp-agent`，然后 `& "$d\ovp-agent.exe" version` | 服务副本仍是旧版本 | |
| 4.2.2 | 重新 install | `ovp-agent install`（不带参数） | 服务副本变为新版本（`& "$d\ovp-agent.exe" version`），服务 `Running`，同一设备；4.1.4、4.1.5 仍成立 | |
| 4.2.3 | 卸载 | `ovp-agent uninstall; scoop uninstall --global ovp-agent` | `Get-Service OmniViewPlusAgent` 报找不到服务；`$d` 中的 `ovp-agent.exe` 与 `.managed-by` 都已删除；`%ProgramData%\OmniViewPlus\agent\` 保留 | |

### 4.3 Scoop 按用户安装（只用命令行，非管理员窗口）

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 4.3.1 | 安装与路径 | `scoop install omniviewplus/ovp-agent; scoop prefix ovp-agent` | 在 `%USERPROFILE%\scoop\apps\ovp-agent\current` | |
| 4.3.2 | `update --check`（有新版本时） | `ovp-agent update --check` | 含 `scoop update ovp-agent`（不带 `-g`） | |
| 4.3.3 | 卸载 | `scoop uninstall ovp-agent` | 已删除 | |

### 4.4 从 `install.ps1` 安装切换到 Scoop：RX 与属主

这一节检查 `ovp-agent install` 收回服务账户的修改权限、把每个文件交给 Administrators、清理升级残留，以及换回 `install.ps1` 时恢复原样（p3-04 Task 5 报告与复审 R1）。在 4.2.3 之后的干净机器上做。

1. 用面板「添加设备」给出的 Windows 命令（`install.ps1`）安装采集端，确认上线。
2. 模拟服务账户留下的文件与升级残留（`icacls /setowner` 需要管理员窗口；它拒绝时在结果里写明，跳过 `planted.txt` 那一部分）：

```powershell
icacls $d
New-Item -ItemType File "$d\.ovp-agent-upgrade-123.exe" | Out-Null
New-Item -ItemType Directory "$d\.ovp-agent-upgrade-dir" | Out-Null
New-Item -ItemType File "$d\planted.txt" | Out-Null
icacls "$d\planted.txt" /setowner "NT SERVICE\OmniViewPlusAgent"
Show-Owners
```

3. 用 Scoop 全局安装并重新注册：`scoop install --global omniviewplus/ovp-agent`，然后 `ovp-agent install`（不带参数）。

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 4.4.1 | 第 1 步之后的权限 | 第 2 步开头的 `icacls $d` | `NT SERVICE\OmniViewPlusAgent:(OI)(CI)(M)`；没有 `.managed-by` | |
| 4.4.2 | 第 2 步之后的属主 | 第 2 步末尾的 `Show-Owners` | `planted.txt` 属于 `NT SERVICE\OmniViewPlusAgent` | |
| 4.4.3 | 切换之后的属主 | `Show-Owners` | 每一项都属于 `BUILTIN\Administrators` | |
| 4.4.4 | 切换之后的权限 | `icacls $d; icacls "$d\*"` | 目录上为 `(OI)(CI)(RX)`；任何文件上都没有 `NT SERVICE\OmniViewPlusAgent` 的 `(M)` 或 `(F)`（包括继承来的 `CREATOR OWNER` 换算出的那一条） | |
| 4.4.5 | 升级残留 | `Test-Path "$d\.ovp-agent-upgrade-123.exe"; Test-Path "$d\.ovp-agent-upgrade-dir"` | `False`；`True`（只删除该前缀的普通文件，目录不动） | |
| 4.4.6 | 服务与设备 | `Get-Service OmniViewPlusAgent`；面板 | `Running`；仍是第 1 步的设备 ID；`Get-Content "$d\ovp-agent.exe.managed-by"` 为 `scoop-global` | |
| 4.4.7 | 换回 `install.ps1` | 再执行一次面板的 Windows 命令；`icacls $d; Test-Path "$d\ovp-agent.exe.managed-by"` | `(OI)(CI)(M)` 回来了；`False`（标记已删除，服务重新能自行升级） | |
| 4.4.8 | `install.ps1 -Uninstall` 清理标记 | 先 `ovp-agent install`（Scoop 的副本）写回标记，再按安装脚本页用 `install.ps1 -Uninstall` 卸载；`Get-ChildItem -Force $d` | 目录中没有 `ovp-agent.exe.managed-by` 和 `.ovp-agent.exe.managed-by-*` 临时文件；程序目录可以删除。之后删除 `planted.txt`、`.ovp-agent-upgrade-dir` 与 `scoop uninstall --global ovp-agent` | |

### 4.5 WinGet 整机安装

清单被 `microsoft/winget-pkgs` 收录之前，用本地清单：按 `docs/maintainers/package-managers.md`「Submitting to WinGet」第 1、2 步取得 `winget-manifests` 构建物（`p3-first-run.md` 第 4.4 行），加 `--scope machine` 安装；收录之后改用 `winget install --id tsix2019.OmniViewPlusAgent --scope machine` 再做一遍。

| # | 项 | 命令 | 期望 | 结果 |
|---|---|---|---|---|
| 4.5.1 | 校验清单 | `winget validate --manifest .\manifests\t\tsix2019\OmniViewPlusAgent\0.5.0` | 校验通过 | |
| 4.5.2 | 整机安装 | `winget settings --enable LocalManifestFiles`（一次）；`winget install --manifest .\manifests\t\tsix2019\OmniViewPlusAgent\0.5.0 --scope machine` | 安装成功（记下 WinGet 对便携包整机安装的提示原文） | |
| 4.5.3 | 安装位置 | 新开一个管理员窗口：`where.exe ovp-agent; Get-ChildItem "$env:ProgramFiles\WinGet\Packages", "$env:ProgramFiles\WinGet\Links" -ErrorAction SilentlyContinue \| Select-Object FullName, LinkType, Target` | 记下实际路径。路径中含 `WinGet\Packages` 或 `WinGet\Links` 时，采集端能识别为 WinGet（安装页标为未核实） | |
| 4.5.4 | 注册服务与标记 | 按 4.1.3 注册；`Get-Content "$d\ovp-agent.exe.managed-by"` | `winget`；4.1.5、4.1.6 同样成立。标记文件不存在、或服务目录是 `(M)` 时，说明路径不符合 `internal/installtype` 的规则：记下 4.5.3 的路径，在 `TestManagerFromPath` 中加一行（先失败）再改 `ManagerFromPath`，单独提交并随下一个版本发布后重测本行 | |
| 4.5.5 | `update --check`（有新版本时） | `ovp-agent update --check` | 含 `winget upgrade --id tsix2019.OmniViewPlusAgent` | |
| 4.5.6 | 升级后重新 install（有新版本时） | `winget upgrade --id tsix2019.OmniViewPlusAgent`，然后 `ovp-agent install` | 同 4.2.2 | |
| 4.5.7 | 卸载 | `ovp-agent uninstall; winget uninstall --id tsix2019.OmniViewPlusAgent` | 同 4.2.3 | |

## 5. 之前报告中标为「未验证」的事项

| # | 事项 | 来源 | 在哪一行覆盖 |
|---|---|---|---|
| 5.1 | `pvesm status --storage`、`pct push --perms 0600`、`pveam available` 与 `pveam list` 的输出列、Debian 13 模板里的 `hostname -I` | p3-04 Task 1–3 报告 | 1.1.2、1.2（安装成功即说明 `pct push` 可用）、1.1.3、1.3.2 |
| 5.2 | 加固的 `ovp-hub.service` 在非特权、`nesting=1` 的容器里启动 | 同上 | 1.4 |
| 5.3 | PVE 8 是否提供 `debian-13-standard`、arm64 移植版的 `pveam`、模板里的 `runuser` | p3-04 Task 8–9 报告 | 1.1.3、1.1.4、1.5.2 |
| 5.4 | 与 community-scripts 当前模板的比较（D1） | p3-04 Task 1–3 报告与复审 | 1.8 |
| 5.5 | 只读根文件系统的服务端、kubelet 新建 hostPath 上的初始化 chown、经 `HostToContainer` 的 `HOST_ROOT` 指标、`ClusterFirstWithHostNet` 解析服务端 | p3-04 Task 1–3 报告 | 2.2、2.3、2.4.3、2.3.4 |
| 5.6 | 服务端镜像里的 `kubectl cp`（需要 `tar`） | p3-04 Task 8–9 报告 | 2.2.4 |
| 5.7 | cask 的 `postflight` 中 `{{staged_path}}` 的替换、`zap :not_required` | p3-04 Task 6 报告与复审 | 3.1.1、3.1.2、3.1.10 |
| 5.8 | Homebrew 链接的 `readlink` 目标含 `Caskroom` 或 `Cellar` | p3-04 Task 5 报告 | 3.1.3、3.3.1 |
| 5.9 | Linux 上的 Homebrew cask | p3-04 Task 8–9 报告 | 3.4.1 |
| 5.10 | icacls 的 `(OI)(CI)RX` 取代继承来的修改权限、服务只有 RX 也能运行、标记文件属于 Administrators | p3-04 Task 5 报告 | 4.1.4 至 4.1.6、4.4.4 |
| 5.11 | 先改属主再运行 icacls、升级残留的清理、不再有 `CREATOR OWNER` 换算出的完全控制 | p3-04 Task 5 修复轮 2 | 4.4.3 至 4.4.5 |
| 5.12 | Scoop 全局路径 `%ProgramData%\scoop\apps`、WinGet 整机安装的路径 | p3-04 Task 4 复审、Task 8–9 报告 | 4.1.2、4.5.3、4.5.4 |
| 5.13 | WinGet 清单能否通过 winget-pkgs 的校验 | p3-04 Task 6 报告 | 4.5.1；提交本身见 `p3-first-run.md` 第 4.4 行 |

## 6. 完成之后要改的文档

全部填完后按下面改，不要在测试之前改：

1. 三个安装页「验证状态」：英文首行 `**Verified on <环境与精确版本>.**`，中文首行 `**已在 <环境与精确版本> 实测。**`（「已在」后、「实测」前各一个空格）。下一段写验证日期（`YYYY-MM-DD`）、OmniViewPlus 版本、走通了哪些小节、哪些没做（例如「arm64 未测」「WinGet 只用本地清单」）。只走通一部分时只写走通的部分，例如包管理器页 `**Verified on Windows 11 24H2 with Scoop 0.5.3.**`，下一段写明 Homebrew 与 WinGet 未验证。
2. `site/guide/install-overview.md` 与中文页的「Status / 状态」一列跟着改（`check-docs.mjs` 第 7 项）。
3. 被推翻的说法按实测改写（中英文同步）：PVE 8 的 Debian 13 模板、Linux 上的 cask、WinGet 整机安装的路径（安装页「还没有人核实过……」一句）、Intel Mac 上 cask 与服务的关系。
4. WinGet 被收录后，按 `docs/maintainers/package-managers.md`「Submitting to WinGet」第 4 步改写包管理器页「已知限制」中尚未收录的那一条。
5. 发现产物有缺陷时开 issue 修复，在修复发布并重测之前保持「未验证」；问题登记在 `docs/verification/v0.5.0-release-notes.md` 的「发布前必须补上的」中。
6. README.md 与 README.zh-CN.md「Tested platforms / 已测试的平台」中对应平台的「尚未测试」说法，`site/index.md` 与 `site/zh/index.md` 首页「支持的平台」说明（`platforms.note`）中的「未验证」，`SECURITY.md` 中「has not been verified」一类的说法，以及 `docs/ROADMAP.md` 第 3 期的「待真机验证」：按实测结果改写，中英文同步；只实测了一部分时只改那一部分。
7. 运行 `pnpm --dir site run check` 与 `pnpm --dir site run build`。

## 已在容器中完成的检查

| 项 | 做法 | 结果 |
|---|---|---|
| Proxmox 脚本 | `packaging/proxmox/test.sh`（shellcheck、信任规则）与 `proxmox_test.go`：假的 GitHub TLS 服务器和假的 `pct`、`pveam`、`pvesh`、`pvesm`，覆盖完整安装、12 种坏参数、占位公钥、错误的签名与清单、重放旧版本、失败时只删除带本次标记的容器 | 通过 |
| Helm chart | `helm lint --strict`；多组值渲染后用 kubeconform 按 Kubernetes 1.31 校验；`chart_test.go` 检查每个 Pod 的安全设置与 `deploy/docker-compose.yml` 的挂载一致；`hostile_test.go` 的 32 种恶意值；初始化脚本在假的 `stat`、`ls`、`chmod`、`chown` 下的四种情况 | 通过（Helm 4.3.3 与 3.19.0） |
| GoReleaser 清单 | `goreleaser release --snapshot`（v2.20.6）的真实输出经 `scripts/check-pkg-manifests.sh` 与 `internal/installtype/goreleaser_test.go` 检查 | 通过 |
| 包管理器目录的识别与 Windows 服务副本 | `internal/installtype` 与 `agent/cmd/ovp-agent` 的测试（Windows 上实际调用 icacls 的替身、`mklink /J` 的联接点、属主变化的顺序） | 通过 |
| `install.sh` 的 Homebrew 链接处理 | `hub/installer` 的测试，dash、bash、busybox ash | 通过 |
| 站点检查 | `pnpm --dir site run check` | 通过 |

**没有做过的事：** 在真实的 Proxmox VE、Kubernetes 集群、Mac 和 Windows 上的任何一次安装；ghcr 上的 chart、附属仓库里的 cask 与 Scoop 清单（要等第一次正式发布，见 `p3-first-run.md`）。
