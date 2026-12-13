# 群晖 DSM

在群晖 NAS 上，**服务端**以 Container Manager 项目运行；**采集端**可以安装 `OmniViewPlusAgent` 套件，也可以用 Container Manager 项目运行。套件安装更简单，但以无特权的套件用户运行，能读取的内容比容器少（见[已知限制](#已知限制)）。一台 NAS 只装一个采集端。

## 适用版本

- 自 OmniViewPlus v0.5.0 起提供。
- **服务端与采集端用容器：** DSM 7.2 或更新版本并安装 Container Manager，机型须受 Container Manager 支持。镜像有 `amd64`、`arm64` 和 `arm/v7` 版本。
- **采集端套件：** DSM 7.0 或更新版本，分三个构建：

| 文件 | 处理器 |
|---|---|
| `omniviewplus-agent_<version>_synology_x86_64.spk` | Intel 与 AMD |
| `omniviewplus-agent_<version>_synology_aarch64.spk` | 64 位 ARM：Realtek RTD1296、RTD1619、RTD1619B，Marvell Armada 37xx |
| `omniviewplus-agent_<version>_synology_armv7.spk` | 32 位 ARM：Annapurna Alpine，Marvell Armada 370、375、38x、XP，STM Monaco |

NAS 的处理器型号在「控制面板 → 信息中心」中查看。套件文件在每个正式版发布之后一段时间才附加到该发布上；预发布版本没有套件。

## 安装步骤

### 服务端

1. 在套件中心安装 **Container Manager**。
2. 下载 [hub.yaml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/synology/compose/hub.yaml)。
3. 在 Container Manager 中新建项目：项目名称 `omniviewplus-hub`；路径新建一个文件夹，如 `/volume1/docker/omniviewplus-hub`；来源选「**上传 docker-compose.yml**」并选择 `hub.yaml`。完成向导，让项目启动。
4. 在浏览器中打开 `http://<NAS>:4399`，创建管理员。设置向导会要求输入一次性的设置码，用 SSH 登录 NAS 后读取：

```sh
sudo docker logs ovp-hub
sudo docker exec ovp-hub cat /data/setup-code
```

服务端以用户 `10001` 运行，不用 root，数据保存在名称以 `ovp-hub-data` 结尾的 Docker 卷中。若通过域名或反向代理访问服务端，请在上传之前在文件中设置 `OVP_PUBLIC_URL`。

### 采集端：套件方式

1. 在服务端面板中打开「**设置 → 设备**」。「**添加设备**」给出这台 NAS 专用的一次性设备令牌；「**新建注册令牌**」是另一个按钮，给出可供多台设备使用的注册令牌。两者有一个即可。
2. 从[最新发布](https://github.com/tsix2019/omniviewplus/releases/latest)下载与处理器对应的 `.spk` 文件。
3. 在套件中心选择「**手动安装**」并选择该文件。套件没有签名（DSM 7 不为第三方套件提供签名），套件中心可能要求先在其设置中允许任何发行者的套件（「**信任级别**」）。
4. 安装向导会询问服务端地址、可选的显示名，以及注册令牌或设备令牌；令牌在密码框中输入。勾选安装后启动套件。

一分钟内 NAS 会出现在面板上。向导在安装任何东西之前先检查填写的内容：服务端地址须以 `http://` 或 `https://` 开头，不能包含用户名或密码；令牌只能包含字母、数字、`_` 和 `-`。

### 采集端：容器方式

这个容器与 [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml) 中的采集端服务相同：以用户 `10001` 运行，非特权，使用宿主机的网络与进程命名空间，只读访问 `/proc`、`/sys` 和根文件系统（`HOST_ROOT`）。默认不挂载 Docker 套接字（见 [Docker 安装](/zh/guide/install-docker#containers-and-the-docker-socket)）。

1. 按上面第 1 步取得令牌。
2. 用 SSH 登录，新建项目文件夹，并在其中写一个保存服务端地址和令牌的 `.env` 文件。下面的命令在输入令牌时不回显，并以 `0600` 权限写入文件（只有 root 能读），令牌不出现在命令行上。共享文件夹的 ACL 是否仍让其他用户能访问这个新文件尚未验证；请把项目文件夹放在只有管理员能打开的共享文件夹里。把地址换成你自己的；如果用的是设备令牌，把 `OVP_ENROLL_TOKEN=` 改为 `OVP_TOKEN=`：

```sh
sudo mkdir -p /volume1/docker/omniviewplus-agent
cd /volume1/docker/omniviewplus-agent
printf 'Token: '; read -rs OVP_T; echo
printf 'OVP_HUB=%s\nOVP_ENROLL_TOKEN=%s\n' 'https://mon.example.com' "$OVP_T" | sudo sh -c 'umask 077; cat > .env'
unset OVP_T
sudo ls -l .env
```

3. 下载 [agent.yaml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/synology/compose/agent.yaml)，在 Container Manager 中新建项目：项目名称 `omniviewplus-agent`；路径 `/volume1/docker/omniviewplus-agent`（放 `.env` 的文件夹）；来源选「**上传 docker-compose.yml**」并选择 `agent.yaml`。

上面的链接指向 `main` 分支上的文件。安装某个发布时，请在其标签下打开同一路径（例如 `v0.5.0`），使文件与该发布的镜像一致。

如果新建项目时报错 `required variable OVP_HUB is missing a value`，说明 Container Manager 没有读取 `.env` 文件（尚未验证）。这时请改在项目的 YAML 编辑器中替换 `OVP_HUB` 和其中一个令牌的 `${…}` 值，并删除 `.env` 文件。

首次启动后，设备令牌保存在名称以 `ovp-agent-state` 结尾的卷中，可以从 `.env` 中删掉令牌那一行。能在 NAS 上执行 `docker inspect` 的人可以读到容器的环境变量，包括仍然设置着的令牌。

## 配置

**套件。** 安装向导写入 `/var/packages/OmniViewPlusAgent/var/config.yaml`，权限 `0600`，属于套件用户。要修改设置时，用 SSH 编辑该文件，再在套件中心停止并运行套件：

```sh
sudo vi /var/packages/OmniViewPlusAgent/var/config.yaml
sudo tail -n 50 /var/packages/OmniViewPlusAgent/var/ovp-agent.log
```

文件中有 `hub`、`token` 或 `enroll_token`、`name` 这几个键。[采集端配置](/zh/reference/agent-config)中的键都可以加进去，但只能是这些键：拼错的键会让采集端无法启动，原因写在 `ovp-agent.log` 中。套件把 `OVP_STATE_DIR` 设为 `/var/packages/OmniViewPlusAgent/var/state`，它会覆盖 `state_dir` 键；设备令牌就保存在这里。

**容器。** 服务端的设置在其项目的 YAML 中修改，然后重新构建项目；配置项见[服务端配置](/zh/reference/hub-config)。采集端从 `.env` 读取 `OVP_HUB`、`OVP_TOKEN`、`OVP_ENROLL_TOKEN` 和 `OVP_NAME`；其他[采集端配置](/zh/reference/agent-config)写在其 YAML 的 `environment` 一节。`.env` 的权限保持 `0600`。

要停止项目时，请用「**停止**」，不要用「**清理**」。Container Manager 的帮助说清理会删除容器、网络、卷和映像；这是否包括命名卷（其中保存服务端数据库和采集端的设备令牌）尚未验证。

## 升级

有新版本时面板会提示。套件和容器都不会自行替换（`OVP_INSTALL_TYPE` 分别为 `package` 和 `docker`）。套件还在采集端二进制旁安装标记文件 `.install-type`（内容为 `package`，与二进制一样归套件用户所有），因此通过 SSH 手动运行的 `ovp-agent` 命令同样知道这是包安装，`ovp-agent update` 不会替换二进制。

- **套件：** 下载新的 `.spk`，再用「**手动安装**」安装一次。升级时没有向导，`config.yaml` 与设备令牌保留。
- **容器：** 在项目的 YAML 中修改镜像标签，例如把 `ghcr.io/tsix2019/omniviewplus-hub:latest` 改为 `ghcr.io/tsix2019/omniviewplus-hub:0.5.0`，然后重新构建项目。用 SSH 时，下面的命令拉取更新的 `latest`；DSM 的 Container Manager 是否提供 `docker compose` 命令、是否接受在其界面之外更新的项目，尚未验证：

```sh
cd /volume1/docker/omniviewplus-hub
sudo docker compose pull
sudo docker compose up -d
```

## 卸载

- **套件：** 在套件中心卸载。卸载向导会询问保留还是删除设置与设备令牌。保留时，只要服务端地址不变，重新安装的套件会以同一台设备上报。
- **容器：** 停止项目，然后删除项目。之后查看还剩哪些卷，不再需要数据时才删除它们（以 `ovp-hub-data` 结尾的卷是服务端的数据库和主密钥）：

```sh
sudo docker volume ls | grep ovp-
```

采集端的 `.env` 文件随项目文件夹一起删除。最后在面板的「**设置 → 设备**」中删除该设备。

## 已知限制

- **套件能读取的内容较少。** 它以自己的无特权用户运行（`run-as: package`）。预计可用：CPU、内存、负载、网络、磁盘 I/O、各存储空间的磁盘用量、DSM 公开的温度、md 阵列、失败的 systemd 单元、进程（其他用户的进程可能缺少部分字段）和探测。不可用：SMART 数据、容器、btrfs 存储池用量和 GPU 指标，它们上报为「不支持」。这份清单尚未在真机上测量。
- **容器能读取的内容也比直接装在主机上少。** 镜像里没有 `smartctl` 和 `btrfs`，所以 SMART 数据、btrfs 存储池和服务上报为「不支持」。容器指标需要 Docker 套接字，这会让采集端容器拥有等同宿主机 root 的权限；要加入的组由 `stat -c %g /var/run/docker.sock` 给出（在 DSM 上可能是 `0`，尚未验证）。
- **只读并不覆盖每个文件系统。** 根文件系统以只读挂载，但只有 Docker Engine 25.0 及更新版本运行在 Linux 5.12 及更新内核上时，Docker 才会把挂在其下的文件系统（例如 NAS 的数据卷）也设为只读。内核或引擎更旧时，它们从一开始就在容器里以读写方式挂载，只要文件权限允许用户 `10001`，在容器里就可写。许多 NAS 的内核比 5.12 旧。采集端启动后宿主机才挂载的文件系统，也带着自己的挂载选项进入容器。采集端从不往那里写，风险在于采集端被攻破。在 NAS 上用 `uname -r` 和 `sudo docker version` 查看内核和引擎版本。尚未在真机上验证。
- **DSM 上的 `rslave` 尚未验证。** 根目录挂载用 `ro,rslave`，它要求 `/` 是 shared 挂载。如果容器因挂载传播而无法启动，把 `ro,rslave` 改为 `ro`；之后挂载的存储空间要在重启采集端后才出现。
- **尚未验证：** Container Manager 是否读取 `.env`，共享文件夹的 ACL 是否让它暴露，清理是否删除命名卷，以及通过 SSH 升级。
- 采集端退出后 DSM 不会自动重启它。请重新启动套件并查看 `ovp-agent.log`。
- 不要以 root 对套件的程序运行 `ovp-agent diagnose`，也不要加 `--force`：以 root 运行时它会拒绝不属于 root 的程序，这条规则防止 root 运行套件用户能修改的文件。
- 没有服务端套件，请用容器运行服务端。
- `.spk` 文件是未签名的便利文件。它们在发布之后才附加上去，不在签名的 `SHA256SUMS` 中，所以 `SHA256SUMS.sig` 不覆盖它们。其中的采集端程序是该发布自己的程序，构建套件时已按签名的 `SHA256SUMS` 核对过。

## 验证状态

**未验证。**

还没有人在群晖 NAS 上按本页完整走过一遍。套件在每次改动时自动组装并测试（内容、在三种 shell 下运行的脚本、安装向导的检查），Compose 文件按参考 Docker 配置核对。
