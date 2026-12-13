# unRAID

在 unRAID 上，**服务端**和**采集端**都以 Docker 容器运行，使用仓库中的模板 `omniviewplus-hub.xml` 和 `omniviewplus-agent.xml`。它们尚未上架 Community Applications，所以请作为用户模板添加。

## 适用版本

- 自 OmniViewPlus v0.5.0 起提供。
- 已启用 Docker 服务的 unRAID，`amd64`。

## 安装步骤

### 添加模板

在服务器上打开终端（网页界面中的 **>_** 图标，或 SSH），把所安装发布的两个模板下载到 unRAID 存放用户模板的文件夹。请从发布标签（这里是 `v0.5.0`）下载，不要从分支下载：

```sh
cd /boot/config/plugins/dockerMan/templates-user
wget -O my-omniviewplus-hub.xml https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/packaging/unraid/omniviewplus-hub.xml
wget -O my-omniviewplus-agent.xml https://raw.githubusercontent.com/tsix2019/omniviewplus/v0.5.0/packaging/unraid/omniviewplus-agent.xml
```

### 服务端

1. 「**Docker → Add Container**」，选择模板 `omniviewplus-hub` 并应用。
2. 打开 `4399` 端口上的网页界面，创建管理员。设置向导会要求输入一次性的设置码，在终端中读取：

```sh
cat /mnt/user/appdata/omniviewplus-hub/setup-code
```

服务端以 `nobody:users` 运行（Extra Parameters 中的 `--user 99:100`），这是 unRAID 给新建 appdata 文件夹设的属主；数据保存在 `/mnt/user/appdata/omniviewplus-hub`。已经存在的文件夹须属于 `99:100`。UID 99 同时是 SMB 来宾用户，所以请让 appdata 共享保持私有（不导出、不公开）：数据库和主密钥的权限是 `0600`，但属于用户 99。

### 采集端

1. 在服务端面板中打开「**设置 → 设备**」。「**添加设备**」给出这台服务器专用的一次性设备令牌；「**新建注册令牌**」是另一个按钮，给出可供多台机器使用的注册令牌。两者有一个即可。
2. 「**Docker → Add Container**」，选择模板 `omniviewplus-agent`。填写服务端地址，并把令牌填进对应的字段（**Device token** 或 **Enrollment token**，两者都以掩码显示），然后应用。

一分钟内服务器会出现在面板上。磁盘用量应当包括阵列和存储池（尚未验证）。

模板的设置：

- 采集端以镜像自带的用户 `10001` 运行，非特权，也不用 `99:100`：在宿主机的进程命名空间里，与 SMB 来宾和大多数容器共用的 UID 能读取并向它们的进程发信号。
- 使用宿主机的网络与进程命名空间（`--pid=host`），只读访问 `/proc`、`/sys` 和根文件系统 `/`。`/mnt` 再以只读、slave 传播方式挂载一次，之后挂载到 `/mnt` 下的磁盘也能看到。
- 保存设备令牌的状态是 Docker 卷 `omniviewplus-agent-state`，不是 appdata 文件夹。
- Docker 套接字不在模板中。模板的 Additional Requirements 说明了如何加上它，并警告这会让容器拥有等同宿主机 root 的权限。

能在服务器上执行 `docker inspect` 的人可以读到容器的环境变量，包括令牌。Unraid 还会把含明文令牌的模板保存在 U 盘上：`/boot/config/plugins/dockerMan/templates-user/my-omniviewplus-agent.xml`。U 盘常以 `flash` 共享在网络上共享，网页界面中字段被遮盖并不改变这一点。服务器出现在面板上之后，请编辑容器、清空令牌字段再应用：这样令牌会从容器和保存的模板中删除，设备令牌仍保存在卷中。

## 配置

编辑容器，修改或添加变量。配置项见[服务端配置](/zh/reference/hub-config)与[采集端配置](/zh/reference/agent-config)。若通过域名或反向代理访问服务端，请在服务端上设置 `OVP_PUBLIC_URL`。

## 升级

有新版本时面板会提示；容器不会自行替换（`OVP_INSTALL_TYPE` 为 `docker`）。使用 `latest` 标签时，在 Docker 页面点「**Check for Updates**」并应用更新；使用版本号标签时，编辑容器把标签改为新版本，例如 `0.5.0`。

unRAID 不会从仓库刷新已安装的模板。某个发布修改了模板时，请按安装时的方法重新下载，再对容器应用一次。

## 卸载

在 Docker 页面删除容器。不需要保留数据时，再删除服务端的 appdata 文件夹和采集端的卷：

```sh
rm -r /mnt/user/appdata/omniviewplus-hub
docker volume rm omniviewplus-agent-state
rm /boot/config/plugins/dockerMan/templates-user/my-omniviewplus-hub.xml /boot/config/plugins/dockerMan/templates-user/my-omniviewplus-agent.xml
```

最后在面板的「**设置 → 设备**」中删除该设备。

## 已知限制

- **卸载磁盘之前先停止采集端。** 采集端持有它启动时已挂载的每个文件系统的一份副本。此时卸载或拔出 Unassigned Devices 磁盘或远程共享、关闭加密磁盘或导出存储池，可能报「busy」而失败，或者 unRAID 显示已卸载而磁盘实际仍在使用，这时拔下磁盘并不安全。请先停止采集端容器，完成后再启动它。阵列不受影响，因为 Docker 先于阵列停止。
- **磁盘在容器里可能可写。** `/` 和 `/mnt` 以只读挂载，但只有 Docker Engine 25.0 及更新版本运行在 Linux 5.12 及更新内核上时，Docker 才会把挂在其下的文件系统（阵列、存储池、其他磁盘）也设为只读。引擎更旧时，它们从一开始就在容器里以读写方式挂载，只要文件权限允许用户 `10001`，在容器里就可写。采集端运行期间挂载到 `/mnt` 下的磁盘无论如何都带着自己的挂载选项进入容器（例如对所有人挂载的 NTFS 或 exFAT 磁盘）。采集端只读取，风险在于采集端被攻破。在服务器上用 `uname -r` 和 `docker version` 查看内核和引擎版本。两者都够新时，挂载磁盘后重启采集端会让它在容器里也只读。
- `/` 以 `ro` 挂载，不是 `ro,rslave`：unRAID 的 Docker 管理器没有 `rslave` 模式，并会把未知的模式改成读写。
- 采集端容器能读取的内容比直接装在主机上少：镜像里没有 `smartctl`、`zpool` 和 `btrfs`，所以 SMART 数据、ZFS 与 btrfs 存储池和服务上报为「不支持」；容器指标需要 Docker 套接字。
- 删除 Docker vDisk 或目录会同时删除采集端的卷，之后采集端需要再次填写令牌。
- 尚未上架 Community Applications。
- **尚未验证：** 磁盘用量是否包括阵列和存储池、`/mnt` 的 slave 挂载、哪些磁盘在容器里可写、「busy」的表现，以及会创建缺失宿主机路径的 Docker 管理器是否会在某处留下一个名为 `omniviewplus-agent-state` 的空文件夹。

## 验证状态

**未验证。**

还没有人在 unRAID 上按本页完整走过一遍。模板在每次改动时自动检查：把它们转换成 unRAID 据此生成的 `docker run` 选项，再像本项目的每个 Compose 文件一样检查。
