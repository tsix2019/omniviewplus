# CasaOS 与 ZimaOS

OmniViewPlus 为 CasaOS 和 ZimaOS 发布了自己的第三方应用商店，其中有两个应用：**OmniViewPlus Hub**（服务端）和 **OmniViewPlus Agent**（采集端）。两者都运行官方 Docker 镜像。它们不在 IceWhaleTech 的官方商店中。

## 适用版本

- 自 OmniViewPlus v0.5.0 起提供。商店随每个正式版构建，从第一个正式版起就存在，总是安装带有商店的最新发布的镜像。
- 支持第三方应用商店（商店协议 v2）的 ZimaOS，`amd64` 或 `arm64`。
- CasaOS，`amd64` 或 `arm64`。CasaOS 0.4 通过 zip 地址添加商店（较早的 v1 格式），它能否使用本商店尚未验证；不能时请用下文的自定义安装。

## 安装步骤

### 添加商店

在应用商店中添加第三方源，地址为：

```
https://tsix2019.github.io/omniviewplus/casaos/store.json
```

官网在 `/casaos/` 下提供这个商店。随后出现名为 **OmniViewPlus** 的商店，内有两个应用。

### 服务端

1. 安装 **OmniViewPlus Hub** 并打开，面板在 `4399` 端口打开。
2. 创建管理员。设置向导会要求输入一次性的设置码，用 SSH 登录设备后读取：

```sh
sudo docker logs omniviewplus-hub
sudo docker exec omniviewplus-hub cat /data/setup-code
```

服务端以用户 `10001` 运行，不用 root，数据保存在 Docker 卷中。

### 采集端

1. 在服务端面板中打开「**设置 → 设备**」。「**添加设备**」给出这台设备专用的一次性设备令牌；「**新建注册令牌**」是另一个按钮，给出可供多台设备使用的注册令牌。两者有一个即可。
2. 安装 **OmniViewPlus Agent**。
3. 打开应用设置，把 `OVP_HUB` 设为服务端地址，把 `OVP_TOKEN`（设备令牌）或 `OVP_ENROLL_TOKEN`（注册令牌）设为令牌，保存。填写之前容器会不断重启。

一分钟内设备会出现在面板上。采集端容器与 [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml) 中的采集端服务相同：以用户 `10001` 运行，非特权，使用宿主机的网络与进程命名空间，只读访问 `/proc`、`/sys` 和根文件系统（`HOST_ROOT`）。不挂载 Docker 套接字。

应用设置以明文显示令牌，能在设备上执行 `docker inspect` 的人也能读到它。设备出现在面板上之后，可以清空令牌再保存；采集端把设备令牌保存在自己的 Docker 卷中。

### 自定义安装（不用商店）

使用应用商店的自定义安装导入 Compose 文件：[OmniViewPlusHub/docker-compose.yml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/casaos/Apps/OmniViewPlusHub/docker-compose.yml) 或 [OmniViewPlusAgent/docker-compose.yml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/casaos/Apps/OmniViewPlusAgent/docker-compose.yml)。把 `image:` 一行中的 `latest` 换成要安装的版本，例如 `0.5.0`。然后按上文设置采集端的变量。请使用所安装发布的文件：在其标签下（例如 `v0.5.0`）而不是 `main` 上打开同一路径。

## 配置

在应用设置中修改环境变量。配置项见[服务端配置](/zh/reference/hub-config)与[采集端配置](/zh/reference/agent-config)。若通过域名或反向代理访问服务端，请在服务端上设置 `OVP_PUBLIC_URL`。

容器指标为可选：在采集端的设置中添加卷 `/var/run/docker.sock`（只读）和套接字所属的组（组号由 `stat -c %g /var/run/docker.sock` 给出）。能使用 Docker 套接字的人可以控制宿主机，所以这会让采集端容器拥有等同宿主机 root 的权限。

## 升级

有新版本时面板会提示；应用不会自行替换（`OVP_INSTALL_TYPE` 为 `docker`）。发布之后，商店会把新版本作为应用更新提供。自定义安装时，在应用设置中把镜像标签改为新版本。

## 卸载

卸载应用。服务端和采集端的数据在 Docker 卷中；查看还剩哪些卷，不再需要数据时删除它们：

```sh
sudo docker volume ls | grep omniviewplus
```

最后在面板的「**设置 → 设备**」中删除该设备。

## 已知限制

- 商店没有签名。它在每次发布时由第三方 Action 构建；发布工作流和官网在发布之前会按本仓库的源文件检查它，但你没有可以用来校验它的东西。
- **只读并不覆盖每个文件系统。** 根文件系统以只读挂载，但只有 Docker Engine 25.0 及更新版本运行在 Linux 5.12 及更新内核上时，Docker 才会把挂在其下的文件系统（例如 设备的数据盘）也设为只读。内核或引擎更旧时，它们从一开始就在容器里以读写方式挂载，只要文件权限允许用户 `10001`，在容器里就可写。许多设备的内核比 5.12 旧。采集端启动后宿主机才挂载的文件系统，也带着自己的挂载选项进入容器。采集端从不往那里写，风险在于采集端被攻破。在设备上用 `uname -r` 和 `sudo docker version` 查看内核和引擎版本。尚未在真机上验证。
- 采集端容器能读取的内容比直接装在主机上少：镜像里没有 `smartctl`、`zpool` 和 `btrfs`，所以 SMART 数据、ZFS 与 btrfs 存储池和服务上报为「不支持」；容器指标需要 Docker 套接字。
- 采集端没有网页，它的设置是应用设置中的环境变量，以明文显示。
- 商店里的截图在有真实截图之前是占位图。
- 没有提交到 IceWhaleTech 官方应用商店。
- **尚未验证：** 在 ZimaOS 中添加商店并安装两个应用、CasaOS 能否使用本商店、应用设置如何显示命名卷、`rslave` 根目录挂载（它要求 `/` 是 shared 挂载），以及 Docker 套接字的属组。

## 验证状态

**未验证。**

还没有人在 CasaOS 或 ZimaOS 上按本页完整走过一遍。商店的源文件在每次改动时自动检查，构建出的商店在发布之前与源文件比对。
