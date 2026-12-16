# pfSense 与 OPNsense

pfSense 和 OPNsense 是基于 FreeBSD 的防火墙发行版，所以要装的是 [FreeBSD 采集端](/zh/guide/install-freebsd)。服务端不在它们上面运行：请放在 NAS、服务器或 Docker 里。

::: warning 未验证
以下步骤依据 FreeBSD 构建和厂商文档编写，但**没有人在真实的 pfSense 或 OPNsense 上测试过**。在防火墙上安装第三方软件可能不受厂商支持，防火墙升级也可能把它移除或重置它的设置。欢迎反馈：请提交 issue。
:::

## 适用版本

| 系统 | 基础 | 状态 |
|---|---|---|
| OPNsense 26.7 | FreeBSD 15.1 | 未验证 |
| pfSense CE 2.8 / 2.9 | FreeBSD 15.0 / 16.0 开发快照 | 未验证 |

只有 amd64。版本号来自厂商的发布页（见下），可能变化。采集端是为 FreeBSD 14 和 15 构建的。pfSense CE 2.9 基于 FreeBSD 16.0 的开发快照，不在这个范围内，采集端在上面能不能运行没有把握，能选时请用 pfSense CE 2.8。

## 安装步骤

以 root 打开 shell（控制台菜单第 8 项，或 SSH），执行 [FreeBSD 页](/zh/guide/install-freebsd)的命令，那里也写明了安装器做什么、创建哪些文件：

```sh
fetch -qo - https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token <token>
```

安装器用 `sysrc ovp_agent_enable=YES` 启用服务。两个系统都会自己生成 `/etc/rc.conf`，所以这一行未必能在重启或改配置后保留。请按下面的方法明确设置开机启动。

### OPNsense 开机启动

按 OPNsense 的文档（未验证），OPNsense 从 `/etc/rc.conf.d/` 读取启用的 rc.d 服务：

```sh
sysrc -f /etc/rc.conf.d/ovp_agent ovp_agent_enable=YES
service ovp_agent restart
```

### pfSense 开机启动

按 pfSense 的文档（未验证），pfSense 启动时执行 `/usr/local/etc/rc.d/` 里以 `.sh` 结尾的可执行脚本：

```sh
printf '#!/bin/sh\n/usr/local/etc/rc.d/ovp_agent onestart\n' > /usr/local/etc/rc.d/ovp_agent_boot.sh
chmod 0755 /usr/local/etc/rc.d/ovp_agent_boot.sh
```

## 配置

与 [FreeBSD](/zh/guide/install-freebsd#配置) 相同：`/usr/local/etc/ovp-agent/config.yaml`，然后 `service ovp_agent restart`。防火墙自己的接口 `pflog0`、`pfsync0`、`enc0` 以及各种桥接算作虚拟网卡，不计入流量合计。

## 升级

与 [FreeBSD](/zh/guide/install-freebsd#升级) 相同。防火墙升级之后，检查 `service ovp_agent status` 是否仍显示采集端在运行，以及上面的开机启动设置是否还在。

## 卸载

与 [FreeBSD](/zh/guide/install-freebsd#卸载) 相同，另外要删掉开机启动的设置：

```sh
rm /etc/rc.conf.d/ovp_agent
rm /usr/local/etc/rc.d/ovp_agent_boot.sh
```

第一个文件在 OPNsense 上，第二个在 pfSense 上；你没有的那个，`rm` 会报错。

## 已知限制

- [FreeBSD 的已知限制](/zh/guide/install-freebsd#已知限制)全部适用，尤其是：不要以 root 运行 `ovp-agent`，rc.d 服务没有沙箱。
- 采集端报告的是主机，不是防火墙的规则、连接状态、网关或软件包：没有针对 pfSense 或 OPNsense 的采集器。
- 采集端用户读不到防火墙的配置，这也正是想要的。
- 按设备流量（OpenWrt 功能）不可用。
- 防火墙的启动流程是否在升级后保留 rc.d 脚本、`rc.conf.d` 文件和服务用户，没有验证。

## 验证状态

**未验证。**

没有人在 pfSense 或 OPNsense 上走过本页。它安装的是 FreeBSD 采集端，而那个在 FreeBSD 机器上也没有验证过，见 [FreeBSD 页](/zh/guide/install-freebsd#验证状态)。清单在仓库的 `docs/verification/p5-freebsd.md`。

版本表和启动步骤的出处：[pfSense 版本](https://docs.netgate.com/pfsense/en/latest/releases/versions.html)、[pfSense 开机命令](https://docs.netgate.com/pfsense/en/latest/development/boot-commands.html)、[OPNsense 26.7](https://docs.opnsense.org/releases/CE_26.7.html)、[OPNsense 自动启动](https://docs.opnsense.org/development/backend/autorun.html)。
