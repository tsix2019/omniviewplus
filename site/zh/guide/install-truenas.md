# TrueNAS SCALE

在 TrueNAS 上，**服务端**和**采集端**都用「**Install via YAML**」（通过 YAML 安装）作为自定义应用安装，它接受 Docker Compose 文件。面向 TrueNAS 社区目录的应用已在仓库中准备好，但尚未提交。

## 适用版本

- 自 OmniViewPlus v0.5.0 起提供。
- TrueNAS SCALE 24.10（Electric Eel）及更新版本，以及 TrueNAS Community Edition：用 Docker 运行应用的版本。更早的版本用 Kubernetes 运行应用，不支持。

## 安装步骤

TrueNAS 不给这类应用提供变量：没有供它们使用的 `.env` 文件，所以 `${…}` 引用按空环境替换。它会变成空值，只有写在其中的默认值保留下来（如 `${DOCKER_GID:-999}`），必填的引用会让安装失败。所以文件里留有空值，保存前由你填写。

### 服务端

1. 打开「**Apps → Discover Apps**」，点 **Custom App** 旁边的菜单（三个点），选择「**Install via YAML**」。
2. Name 填 `omniviewplus-hub`；Custom Config 粘贴 [hub.yaml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/truenas/yaml/hub.yaml)（链接指向 `main`；安装某个发布时，取其标签下的文件，例如 `v0.5.0`）。若通过域名或反向代理访问服务端，填写 `OVP_PUBLIC_URL`。保存。
3. 在浏览器中打开 `http://<TrueNAS>:4399`，创建管理员。设置向导会要求输入一次性的设置码。在 TrueNAS 上打开命令行（System 中的 Shell，或 SSH）读取：

```sh
sudo docker logs ovp-hub
sudo docker exec ovp-hub cat /data/setup-code
```

服务端以用户 `10001` 运行，不用 root，数据保存在名称以 `ovp-hub-data` 结尾的 Docker 卷中。

### 采集端

1. 在服务端面板中打开「**设置 → 设备**」。「**添加设备**」给出这台系统专用的一次性设备令牌；「**新建注册令牌**」是另一个按钮，给出可供多台机器使用的注册令牌。两者有一个即可。
2. 再次「**Install via YAML**」。Name 填 `omniviewplus-agent`；Custom Config 粘贴 [agent.yaml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/truenas/yaml/agent.yaml)。在编辑器中把服务端地址填进 `OVP_HUB`，把令牌填进 `OVP_TOKEN`（设备令牌）或 `OVP_ENROLL_TOKEN`（注册令牌），写在引号之间。保存。

一分钟内系统会出现在面板上。采集端容器与 [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml) 中的采集端服务相同：以用户 `10001` 运行，非特权，使用宿主机的网络与进程命名空间，只读访问 `/proc`、`/sys` 和根文件系统（`HOST_ROOT`），所以会上报各存储池的磁盘用量。不挂载 Docker 套接字。

TrueNAS 会保存带令牌的 YAML，能读取应用配置或执行 `docker inspect` 的人都能读到它。系统出现在面板上之后，请编辑应用、把令牌的值重新清空并保存；设备令牌仍保存在名称以 `ovp-agent-state` 结尾的卷中。

## 配置

编辑应用（它的 YAML），修改环境变量。配置项见[服务端配置](/zh/reference/hub-config)与[采集端配置](/zh/reference/agent-config)。每个值都要直接写入，`${…}` 引用只保留其默认值。

容器指标为可选：在采集端的 YAML 中取消 `docker.sock` 一行和 `group_add` 几行的注释。组号为 `999`，即 TrueNAS 应用使用的 Docker 组；可用 `stat -c %g /var/run/docker.sock` 核对。能使用 Docker 套接字的人可以控制宿主机，所以这会让采集端容器拥有等同宿主机 root 的权限。

## 升级

有新版本时面板会提示；应用不会自行替换（`OVP_INSTALL_TYPE` 为 `docker`）。编辑应用，修改镜像标签，例如把 `ghcr.io/tsix2019/omniviewplus-hub:latest` 改为 `ghcr.io/tsix2019/omniviewplus-hub:0.5.0`，然后保存。

## 卸载

在「**Apps → Installed**」中删除应用。之后查看还剩哪些卷，不再需要数据时才删除它们（以 `ovp-hub-data` 结尾的卷是服务端的数据库和主密钥）：

```sh
sudo docker volume ls | grep ovp-
```

最后在面板的「**设置 → 设备**」中删除该设备。

## 已知限制

- **目录应用尚未提交。** 它们在仓库的 `packaging/truenas/ix-dev` 中。目录应用不能挂载宿主机的根文件系统，所以目录版采集端关闭了磁盘用量采集器（`OVP_COLLECTORS=all,-disk`）：完全不上报磁盘用量，针对它的磁盘用量告警也不会触发。磁盘 I/O 仍会上报。需要磁盘用量时，请用本页的 YAML 版采集端。
- **只读并不覆盖每个文件系统。** 根文件系统以只读挂载，但只有 Docker Engine 25.0 及更新版本运行在 Linux 5.12 及更新内核上时，Docker 才会把挂在其下的文件系统（例如 存储池的数据集）也设为只读。内核或引擎更旧时，它们从一开始就在容器里以读写方式挂载，只要文件权限允许用户 `10001`，在容器里就可写。采集端启动后宿主机才挂载的文件系统，也带着自己的挂载选项进入容器。采集端从不往那里写，风险在于采集端被攻破。在 TrueNAS 上用 `uname -r` 和 `sudo docker version` 查看内核和引擎版本。尚未在真机上验证。
- 采集端容器能读取的内容比直接装在主机上少：镜像里没有 `smartctl` 和 `zpool`，所以 SMART 数据、ZFS 存储池和服务上报为「不支持」；容器指标需要 Docker 套接字。
- TrueNAS 对自定义应用只检查 YAML 语法。
- **尚未验证：** 完整的安装过程、`rslave` 根目录挂载、Docker 套接字的属组，以及编辑或删除应用时 TrueNAS 是否保留命名卷。

## 验证状态

**未验证。**

还没有人在 TrueNAS 上按本页完整走过一遍。YAML 文件在每次改动时按参考 Docker 配置自动检查；目录应用经过静态检查。在 CI 中用目录自己的工具渲染它们还要等一项维护者步骤，所以尚未运行过。
