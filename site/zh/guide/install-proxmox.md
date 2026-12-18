# Proxmox VE

Proxmox VE 的脚本会新建一个 Debian LXC 容器，并在其中安装服务端。它在 Proxmox VE 节点上运行，创建任何东西之前先校验发布版本，容器内的布局与 [systemd 安装脚本](/zh/guide/install-script#不用-docker-运行服务端)相同。Proxmox VE 节点本身用普通的采集端监控。

## 适用版本

- 自 OmniViewPlus v0.5.0 起提供。
- `amd64` 上的 Proxmox VE 8 或 9。节点需要 OpenSSL 3（Proxmox VE 8 及更新版本都有），并且要能提供 Debian 13 模板：`pveam available --section system` 必须列出 `debian-13-standard` 模板。Proxmox VE 8 请先装好最新更新。
- `arm64` 节点（Proxmox VE 的非官方 ARM 移植版）只要 `pveam` 能提供 `arm64` 的 Debian 13 模板，脚本也接受。
- 容器为非特权容器，运行 Debian 13，默认 1 个 CPU 核心、512 MB 内存、4 GB 磁盘，可以另行指定。

## 安装步骤

1. 以 root 身份打开 Proxmox VE 节点的终端：在网页界面中选中节点，点击 **Shell**；或用 SSH 登录。
2. 下载要安装的那个版本的脚本，阅读后再运行。一定要从发布标签（这里是 `v0.5.0`）获取，不要从分支获取：

   ```sh
   curl -fsSLO https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/packaging/proxmox/omniviewplus-lxc.sh
   less omniviewplus-lxc.sh
   bash omniviewplus-lxc.sh --version 0.5.0
   ```

   `--version 0.5.0` 安装与脚本同一版本的服务端。不加它时，脚本安装最新版本，可能比脚本本身新。要指定容器 ID、固定地址或更多内存，请再加参数（全部参数见「配置」）：

   ```sh
   bash omniviewplus-lxc.sh --version 0.5.0 --ctid 120 --ip 192.168.1.50/24 --gateway 192.168.1.1 --memory 1024
   ```

   根磁盘默认放在存储 `local-lvm` 上。如果节点上没有这个名称的存储（例如 ZFS 安装通常是 `local-zfs`），请用 `--storage` 指定你的存储；`pvesm status` 会列出它们。

3. 脚本最后打印网页面板地址 `http://<容器地址>:4399`，以及查看一次性设置码的命令。打开面板创建管理员账号，设置向导会要求输入这个设置码：

   ```sh
   pct exec <CTID> -- cat /var/lib/ovp-hub/setup-code
   ```

脚本依次做这些事：

1. 检查每个参数，并确认自己以 root 身份在 Proxmox VE 节点上运行。
2. 经 HTTPS 下载该版本的 `SHA256SUMS` 和 `SHA256SUMS.sig`，用脚本内置的发布公钥校验签名，再下载 `ovp-hub_<version>_linux_<arch>.tar.gz`，按清单核对 SHA-256。这与 `install-hub.sh` 的校验相同（见[脚本如何校验发布版本](/zh/guide/install-script#hub-signature)），但没有例外：没有 OpenSSL 3 或签名无效时直接停止。这一步通过之前不会创建任何东西。
3. 如果模板存储里还没有最新的 Debian 13 模板，用 `pveam` 下载，然后用 `pct` 创建并启动容器。
4. 更新容器里的软件包（`apt-get full-upgrade`，加 `--no-os-upgrade` 可跳过），把校验过的压缩包复制进容器并在其中安装服务端：用户 `ovp-hub`，程序在 `/opt/ovp-hub`，数据在 `/var/lib/ovp-hub`，设置文件 `/etc/ovp-hub/ovp-hub.env`，以及发布压缩包里的 systemd 服务 `ovp-hub`。它不运行任何下载来的脚本。

容器创建之后的某一步失败时，脚本停止并删除这个容器。加 `--keep-on-failure` 可以保留它用于排查。如果容器描述里已经没有脚本写入的那个随机标记，即使 ID 相同也绝不删除。

### 监控 Proxmox VE 节点

容器里只运行服务端。要在面板里看到 Proxmox VE 节点，需在节点上安装采集端：

1. 在面板中进入**设置 → 设备**，点击**添加设备**，复制 Linux 命令。
2. 在 Proxmox VE 节点的终端里执行（不是在容器里）。它把采集端安装为 systemd 服务 `ovp-agent`，程序在 `/opt/ovp-agent`，以非特权用户 `ovp-agent` 运行。
3. 集群的每个节点都执行一次。节点很多时，创建一个注册令牌，所有节点用同一条命令，见[脚本安装](/zh/guide/install-script)。

要把某个客户机（容器或虚拟机）单独作为一台设备监控，在该客户机里执行同样的命令。

## 配置

`omniviewplus-lxc.sh` 的参数（`--help` 会列出）：

| 参数 | 默认值 | 含义 |
|---|---|---|
| `--version X.Y.Z` | 最新版本 | 要安装的服务端版本。不指定时，脚本向 `api.github.com` 查询最新版本 |
| `--ctid N` | 下一个空闲 ID | 容器 ID，不小于 100。已存在的容器绝不复用 |
| `--hostname NAME` | `omniviewplus` | 容器的主机名 |
| `--storage NAME` | `local-lvm` | 根磁盘所用的存储 |
| `--template-storage NAME` | `local` | Debian 模板所用的存储 |
| `--bridge NAME` | `vmbr0` | 网桥 |
| `--ip CIDR` | `dhcp` | 带前缀长度的 IPv4 地址，例如 `192.168.1.50/24`，或 `dhcp`。脚本只配置 IPv4 |
| `--gateway ADDRESS` | 无 | IPv4 网关，与 `--ip` 一起使用 |
| `--cores N` | `1` | CPU 核心数 |
| `--memory MB` | `512` | 内存（MB），至少 100。容器另有 512 MB 交换空间 |
| `--disk GB` | `4` | 根磁盘大小（GB） |
| `--no-os-upgrade` | | 不更新新容器里的软件包 |
| `--keep-on-failure` | | 安装失败时保留新容器 |

容器创建时启用 `nesting=1`（服务端 systemd 服务的沙箱选项需要它），随节点开机启动，并带有标签 `omniviewplus`。

容器内的路径：

| 路径 | 内容 |
|---|---|
| `/opt/ovp-hub/ovp-hub` | 服务端程序，归 `ovp-hub` 用户所有，以便自行升级；链接为 `/usr/local/bin/ovp-hub` |
| `/opt/ovp-hub/agents/` | 服务端提供给安装命令和升级使用的采集端程序 |
| `/etc/ovp-hub/ovp-hub.env` | 设置，形式为 `OVP_*` 环境变量，内含注释掉的示例 |
| `/var/lib/ovp-hub/` | 数据库、备份、主密钥 `master.key`，以及管理员创建之前的 `setup-code` |
| `/etc/systemd/system/ovp-hub.service` | 服务 `ovp-hub`，以用户 `ovp-hub` 运行 |

服务端的每个设置都有对应的环境变量，见[服务端配置](/zh/reference/hub-config)。要修改设置，在节点上用 `pct enter <CTID>` 进入容器的控制台，编辑 `/etc/ovp-hub/ovp-hub.env`，然后执行 `systemctl restart ovp-hub`。如果服务端通过域名或反向代理访问，至少设置 `OVP_PUBLIC_URL`，让安装命令和通知里的链接使用这个地址：

```sh
OVP_PUBLIC_URL=https://mon.example.com
```

服务端每天把数据库备份写到 `/var/lib/ovp-hub/backups` 一次。对容器做 Proxmox VE 备份（`vzdump`）时，数据、设置和主密钥会一起备份。

## 升级

这个容器里的服务端是普通的二进制安装，与 `install-hub.sh` 装的一样：它不设置 `OVP_INSTALL_TYPE`，用签名的发布版本自行升级。面板的**关于**页会提示有新版本。升级时在 Proxmox VE 节点上执行：

```sh
pct exec <CTID> -- runuser -u ovp-hub -- /opt/ovp-hub/ovp-hub update
pct exec <CTID> -- systemctl restart ovp-hub
```

`ovp-hub update` 以拥有程序的服务用户身份运行。它校验新版本的签名和校验和，替换程序，把旧版本保留为 `.bak` 文件；重启后运行新版本。新版本启动失败时会换回旧版本。详见[检查更新](/zh/guide/update-checks)。这样运行的 `ovp-hub update` 不读取 `/etc/ovp-hub/ovp-hub.env`：如果你在那里设置了 `OVP_GITHUB_MIRROR`，请在命令中用 `--github-mirror` 加上同一个地址。如果希望能手动回退，请先给容器做快照或备份。

在容器里运行 `install-hub.sh` 也能升级，见[不用 Docker 运行服务端](/zh/guide/install-script#不用-docker-运行服务端)。不要为了升级再次运行 Proxmox VE 脚本：它总是新建一个容器。

Proxmox VE 节点上的采集端是普通的脚本安装。在面板中发起升级，或在节点上执行 `ovp-agent update`，它都会自行升级，见[检查更新](/zh/guide/update-checks)。

## 卸载

服务端：在 Proxmox VE 节点上停止并删除容器。所有监控数据会随之删除。

```sh
pct stop <CTID>
pct destroy <CTID>
```

Debian 模板仍留在模板存储里；如果没有别的用途，可以在**存储 → CT 模板**中删除。

节点上的采集端：从你的服务端下载安装脚本，阅读后用 `--uninstall` 运行。它删除服务和程序，不运行已安装的 `ovp-agent`。如果不打算再装采集端，再删除配置和状态（详见[卸载](/zh/guide/install-script#卸载)）：

```sh
curl -fsSLO https://mon.example.com/install.sh
less install.sh
sh install.sh --uninstall
rm -rf /etc/ovp-agent /var/lib/ovp-agent
```

最后在面板中删除这些设备。

## 已知限制

- 从它所安装的那个版本的标签获取脚本。只有这份副本确定与发布物一致：分支上的副本可能含有尚未发布的改动；在真正的发布公钥提交（2026-12-18）之前的副本带的是开发版本的占位公钥，会拒绝安装；之后的分支副本不再被拒绝，所以不要依赖这种拒绝。
- OmniViewPlus 还没有被 community-scripts.org 收录。仓库中 `packaging/proxmox/community/` 下的文件是为该项目准备的副本，遵循它的约定，与本页不同：不校验发布签名，从 `main` 分支加载 community-scripts 引擎，服务端以 root 运行、文件都在 `/opt/ovp-hub`，用容器里的 `update` 命令升级。它们在 `ovp-hub` 旁安装标记文件 `.install-type`（归 root 所有，内容为 `package`），因此即使是手动运行的命令也把服务端识别为包安装，`ovp-hub update` 拒绝替换程序。不要从本仓库直接运行它们。两者的全部差异见 `packaging/proxmox/SUBMITTING.md`。
- 只有服务端提供容器脚本。节点和客户机里的采集端用普通的安装命令安装。
- 与宿主机在同一台机器上的服务端无法告诉你这台宿主机宕机了，因为它会一起宕机。需要这类告警时，请把服务端运行在另一台机器上。
- 服务端的服务在启用了 `nesting=1` 的非特权容器里使用 systemd 沙箱。每个选项能否生效取决于 Proxmox VE 版本；服务无法启动时，`pct exec <CTID> -- journalctl -u ovp-hub` 会显示原因。

## 验证状态

**未验证。**

脚本有自动化测试：shellcheck，以及在模拟的 `pct`、`pveam`、`pvesh`、`pvesm` 和 GitHub 上运行，覆盖完整安装和每一种拒绝情况。还没有人在真实的 Proxmox VE 主机上运行过它。如果你运行过，欢迎提交 issue，写明 Proxmox VE 版本和结果。
