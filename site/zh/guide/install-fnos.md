# 飞牛 fnOS

在飞牛 fnOS（飞牛私有云）上，**服务端**和**采集端**都是运行 Docker 容器的飞牛应用：`omniviewplus-hub` 与 `omniviewplus-agent`。应用包里只有 Compose 文件、生命周期脚本、向导和图标，没有程序；fnOS 启动同版本的官方镜像。

## 适用版本

- 自 OmniViewPlus v0.5.0 起提供，文件为 `omniviewplus-hub_<version>_fnos_unsigned.fpk` 和 `omniviewplus-agent_<version>_fnos_unsigned.fpk`。
- 支持 Docker 的飞牛 fnOS，设备架构须有对应镜像：`amd64`、`arm64` 或 `arm/v7`。
- 应用包没有飞牛开发者证书签名（飞牛把这类包称为本地调试包），所以要手动安装，也不会出现在飞牛应用中心里。
- 项目维护者记录下固定版本的 fnpack 打包工具的校验和之后，才会构建 `.fpk` 文件。在此之前发布中没有 `.fpk` 文件，请改用 [Docker](/zh/guide/install-docker) 运行服务端和采集端。预发布版本始终没有。

## 安装步骤

### 服务端

1. 从[最新发布](https://github.com/tsix2019/omniviewplus/releases/latest)下载 `omniviewplus-hub_<version>_fnos_unsigned.fpk`。
2. 在飞牛应用中心手动安装。fnOS 如何接受未签名的包（在应用中心里，还是 SSH 下用其命令行工具 `appcenter-cli`）尚未验证。
3. 打开桌面上的 **OmniViewPlus** 图标，面板在 `4399` 端口打开。创建管理员时设置向导会要求输入一次性的设置码，用 SSH 登录后读取：

```sh
sudo docker logs omniviewplus-hub
sudo docker exec omniviewplus-hub cat /data/setup-code
```

服务端以用户 `10001` 运行，不用 root，数据保存在 Docker 卷中。

### 采集端

1. 在服务端面板中打开「**设置 → 设备**」。「**添加设备**」给出这台 NAS 专用的一次性设备令牌；「**新建注册令牌**」是另一个按钮，给出可供多台设备使用的注册令牌。两者有一个即可。
2. 下载 `omniviewplus-agent_<version>_fnos_unsigned.fpk`，用同样的方式安装。
3. 安装向导会询问服务端地址、注册令牌或设备令牌（在密码框中输入）和可选的显示名。

一分钟内设备会出现在面板上。向导会检查填写的内容：服务端地址须以 `http://` 或 `https://` 开头，不能包含用户名或密码；令牌只能包含字母、数字、`_` 和 `-`；显示名不能包含单引号、反斜杠或换行。

采集端容器与 [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml) 中的采集端服务相同：以用户 `10001` 运行，非特权，使用宿主机的网络与进程命名空间，只读访问 `/proc`、`/sys` 和根文件系统（`HOST_ROOT`）。不挂载 Docker 套接字。

应用把服务端地址和令牌写入 `agent.env`，Compose 再把该文件载入容器的环境变量（`env_file`），所以能在 NAS 上执行 `docker inspect` 的人可以读到令牌。设备出现在面板上之后，请清除令牌：打开应用设置，保留服务端地址，两个令牌字段都留空，保存。应用随后写入不含令牌的 `agent.env`；采集端在自己的状态卷中保存了设备令牌。容器只在创建时读取 `agent.env`，所以之后请停止并启动应用，再检查是否还留有令牌（命令只输出计数，令牌已清除时为 `0`）：

```sh
sudo docker inspect omniviewplus-agent | grep -c 'TOKEN='
```

计数不是 `0` 时，说明 fnOS 重启了旧容器而没有新建（它是哪种做法尚未验证）；用同一服务端地址、令牌字段留空，卸载后重新安装应用，即可新建容器。

## 配置

- **采集端：** 在应用中心打开应用的设置，出现与安装向导相同的字段。服务端地址不变时令牌可以留空，因为采集端在自己的状态卷里保存了设备令牌；换成新的服务端地址时需要填写令牌。应用把这些值写入其数据目录中的 `agent.env`，权限 `0600`，Compose 在创建容器时把它们传入容器的环境变量，所以修改后请停止并启动应用。每个值都用单引号写入，容器收到的正是所填写的内容。
- **服务端：** 服务端应用以默认设置运行，在应用中心没有设置项。要设置[服务端配置](/zh/reference/hub-config)中的项（如 `OVP_PUBLIC_URL`），请改用 [Docker](/zh/guide/install-docker) 运行服务端。

## 升级

有新版本时面板会提示；应用不会自行替换（`OVP_INSTALL_TYPE` 为 `docker`）。下载新的 `.fpk` 覆盖安装。每个版本的应用包启动同版本的镜像。采集端保留 `agent.env` 与设备令牌，服务端保留数据。

## 卸载

在应用中心卸载应用。设备在面板中保留，可在「**设置 → 设备**」中删除。服务端的数据（数据库、`master.key` 与备份）和采集端的状态（设备令牌）在 Docker 卷中。卸载后查看还剩哪些卷，不再需要数据时才用第一条命令列出的名称删除：

```sh
sudo docker volume ls | grep -i omniviewplus
sudo docker volume rm <volume name>
```

## 已知限制

- 项目取得飞牛开发者证书（可选的维护者事项）之前，应用包没有签名，也不能上架飞牛应用中心。
- `.fpk` 文件是未签名的便利文件。它们在发布之后才附加上去，不在签名的 `SHA256SUMS` 中，所以 `SHA256SUMS.sig` 不覆盖它们。它们不含程序，只有拉取该发布镜像的 Compose 文件。
- **只读并不覆盖每个文件系统。** 根文件系统以只读挂载，但只有 Docker Engine 25.0 及更新版本运行在 Linux 5.12 及更新内核上时，Docker 才会把挂在其下的文件系统（例如 NAS 的数据卷）也设为只读。内核或引擎更旧时，它们从一开始就在容器里以读写方式挂载，只要文件权限允许用户 `10001`，在容器里就可写。许多 NAS 的内核比 5.12 旧。采集端启动后宿主机才挂载的文件系统，也带着自己的挂载选项进入容器。采集端从不往那里写，风险在于采集端被攻破。在 NAS 上用 `uname -r` 和 `sudo docker version` 查看内核和引擎版本。尚未在真机上验证。
- 采集端容器能读取的内容比直接装在主机上少：镜像里没有 `smartctl`、`zpool` 和 `btrfs`，所以 SMART 数据、ZFS 与 btrfs 存储池和服务上报为「不支持」；不挂载 Docker 套接字，所以不上报容器。可以按应用 Compose 文件中的注释加上套接字，但应用更新会替换该文件，改动随之失效。套接字会让采集端容器拥有等同宿主机 root 的权限。
- 无法通过应用中心设置服务端的环境变量（例如 `OVP_PUBLIC_URL`）。
- 镜像从 `ghcr.io` 拉取，无法访问时应用不能启动。
- **尚未验证：** 未签名包的安装方式，向导填写的值能否传到应用的脚本，停止并启动应用是否会新建容器，卸载后卷的名称，以及 `rslave` 根目录挂载（它要求 `/` 是 shared 挂载）。

## 验证状态

**未验证。**

还没有人在飞牛 fnOS 上按本页完整走过一遍，应用包也还没有在 CI 之外用 fnpack 构建过。它们的文件、向导和脚本在每次改动时自动测试，Compose 文件按参考 Docker 配置核对。
