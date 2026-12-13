# 威联通

在威联通 NAS 上，**服务端**以 Container Station 应用程序运行；**采集端**可以安装 `OmniViewPlusAgent` 应用（QPKG），也可以用 Container Station 应用程序运行。与其他 QTS 应用的服务一样，应用以 root 直接运行采集端，所以能读取的内容比容器多（见[已知限制](#已知限制)）。一台 NAS 只装一个采集端。

## 适用版本

- 自 OmniViewPlus v0.5.0 起提供。
- **服务端与采集端用容器：** QTS 5 或 QuTS hero h5，安装 Container Station 3。镜像有 `amd64`、`arm64` 和 `arm/v7` 版本。
- **采集端应用：** QTS 5.0 或更新版本，或 QuTS hero。分两个构建：Intel 与 AMD 机型用 `omniviewplus-agent_<version>_qnap_x86_64.qpkg`，64 位 ARM 机型用 `omniviewplus-agent_<version>_qnap_arm_64.qpkg`。32 位 ARM 机型没有应用；若其上能运行 Container Station，请用容器方式。

应用文件在每个正式版发布之后一段时间才附加到该发布上；预发布版本没有应用文件。

## 安装步骤

### 服务端

1. 在 App Center 安装 **Container Station**。
2. 打开 [hub.yaml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/qnap/compose/hub.yaml)，复制全部内容。
3. 在 Container Station 中创建应用程序：名称 `omniviewplus-hub`，粘贴 YAML，验证后创建。
4. 在浏览器中打开 `http://<NAS>:4399`，创建管理员。设置向导会要求输入一次性的设置码，用 SSH 登录 NAS 后读取：

```sh
docker logs ovp-hub
docker exec ovp-hub cat /data/setup-code
```

服务端以用户 `10001` 运行，不用 root，数据保存在名称以 `ovp-hub-data` 结尾的 Docker 卷中。若通过域名或反向代理访问服务端，请在 YAML 中设置 `OVP_PUBLIC_URL`。

### 采集端：应用方式

1. 在服务端面板中打开「**设置 → 设备**」。「**添加设备**」给出这台 NAS 专用的一次性设备令牌；「**新建注册令牌**」是另一个按钮，给出可供多台设备使用的注册令牌。两者有一个即可。
2. 从[最新发布](https://github.com/tsix2019/omniviewplus/releases/latest)下载与处理器对应的 `.qpkg` 文件。
3. 应用没有 QNAP 签名。在 App Center 的设置中允许安装没有有效数字签名的应用程序。
4. 在 App Center 中手动安装该文件并启用应用。设置好之前，它不启动采集端，只发布一个说明页，在 App Center 中点「**打开**」即可看到。
5. 以 `admin` 身份 SSH 登录 NAS（该文件属于 root，权限 `0600`），打开设置文件：

```sh
cd "$(/sbin/getcfg OmniViewPlusAgent Install_Path -f /etc/config/qpkg.conf)"
vi config.yaml
```

6. 填写 `hub` 和两个令牌之一（`enroll_token` 或 `token`），保存。令牌写在文件里，不出现在命令行上：

```yaml
hub: "https://mon.example.com"
enroll_token: "<enrollment token>"
token: ""
name: ""
```

7. 在 App Center 中停止并启动应用。一分钟内这台 NAS 会出现在面板上；没有出现时查看同一目录下的 `ovp-agent.log`。

### 采集端：容器方式

这个容器与 [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml) 中的采集端服务相同：以用户 `10001` 运行，非特权，使用宿主机的网络与进程命名空间，只读访问 `/proc`、`/sys` 和根文件系统（`HOST_ROOT`）。默认不挂载 Docker 套接字（见 [Docker 安装](/zh/guide/install-docker#containers-and-the-docker-socket)）。

1. 按上面第 1 步取得令牌。
2. 打开 [agent.yaml](https://github.com/tsix2019/omniviewplus/blob/main/packaging/qnap/compose/agent.yaml) 并复制。
3. 与服务端相同，用它创建 Container Station 应用程序 `omniviewplus-agent`。在 Container Station 的 YAML 编辑器中，把 `OVP_HUB` 的 `${…}` 值换成服务端地址，把 `OVP_TOKEN` 或 `OVP_ENROLL_TOKEN` 的值换成令牌。Container Station 能否改用变量提供这些值尚未验证。

上面的链接指向 `main` 分支上的文件。安装某个发布时，请在其标签下打开同一路径（例如 `v0.5.0`），使文件与该发布的镜像一致。

首次启动后，设备令牌保存在名称以 `ovp-agent-state` 结尾的卷中。之后可以把令牌从 YAML 中删掉，再重新创建应用程序。Container Station 会保存这份 YAML，能在 NAS 上执行 `docker inspect` 的人也能读到容器的环境变量，包括仍然设置着的令牌。

## 配置

**应用。** 设置在应用目录下的 `config.yaml` 中。应用只在首次安装时创建它，权限 `0600`，属主 root，升级不会改动。按安装时的方法编辑，然后停止并启动应用。查看日志和文件属主：

```sh
cd "$(/sbin/getcfg OmniViewPlusAgent Install_Path -f /etc/config/qpkg.conf)"
tail -n 50 ovp-agent.log
ls -ln
```

[采集端配置](/zh/reference/agent-config)中的键都可以加进去，但只能是这些键：拼错的键会让采集端无法启动，原因写在 `ovp-agent.log` 中。`hub` 地址不能包含用户名或密码，否则应用拒绝启动采集端。应用把 `OVP_STATE_DIR` 设为 `config.yaml` 旁边的 `state` 目录，它会覆盖 `state_dir` 键；设备令牌就保存在这里。

采集端以 root 运行，所以无需任何额外开启，就能读取 SMART 数据（NAS 上有 `smartctl` 时）、通过 Docker 套接字读取 NAS 上的容器及其日志。若不想提供容器日志，加上 `container_logs: false`；要去掉某些采集器，用 `collectors` 键。

**容器。** 在应用程序的 YAML 中修改设置，然后重新创建。配置项见[服务端配置](/zh/reference/hub-config)与[采集端配置](/zh/reference/agent-config)。

## 升级

有新版本时面板会提示。应用和容器都不会自行替换（`OVP_INSTALL_TYPE` 分别为 `package` 和 `docker`）。应用还在采集端二进制旁安装标记文件 `.install-type`（归 root 所有，内容为 `package`），因此通过 SSH 手动运行的 `ovp-agent` 命令同样知道这是包安装，`ovp-agent update` 不会替换二进制。

- **应用：** 下载新的 `.qpkg`，再手动安装一次。`config.yaml` 和 `state` 目录不属于应用包，升级时会保留（尚未在真机上验证）。
- **容器：** 在应用程序的 YAML 中修改镜像标签，例如把 `ghcr.io/tsix2019/omniviewplus-hub:latest` 改为 `ghcr.io/tsix2019/omniviewplus-hub:0.5.0`，然后重新创建应用程序。

## 卸载

- **应用：** 在 App Center 中移除。这会删除应用目录，包括 `config.yaml` 和设备令牌；重新安装的应用需要再次填写令牌。
- **容器：** 在 Container Station 中删除应用程序。之后查看还剩哪些卷，不再需要数据时才删除它们（以 `ovp-hub-data` 结尾的卷是服务端的数据库和主密钥）：

```sh
docker volume ls | grep ovp-
```

最后在面板的「**设置 → 设备**」中删除该设备。

## 已知限制

- **应用会检查自己文件的属主。** QTS 以 root 运行应用的服务脚本和采集端。安装时，应用把目录中的每个文件交给 root，并去掉组和其他用户的写权限。每次启动前，服务脚本都会再检查一遍：目录中有任何文件属于其他用户、可被组或其他用户写入，或者程序或目录是符号链接时，拒绝启动采集端，App Center 随即报告应用没有启动。请不要修改该目录中的属主或权限；被拒绝时请重新安装应用。如果 QTS 自己在安装后往该目录写入这样的文件，采集端也不会启动（尚未在真机上验证）。要查看原因，在应用目录中手动运行服务脚本：

```sh
cd "$(/sbin/getcfg OmniViewPlusAgent Install_Path -f /etc/config/qpkg.conf)"
sh ./OmniViewPlusAgent.sh restart
```

- **只读并不覆盖每个文件系统。** 根文件系统以只读挂载，但只有 Docker Engine 25.0 及更新版本运行在 Linux 5.12 及更新内核上时，Docker 才会把挂在其下的文件系统（例如 NAS 的数据卷）也设为只读。内核或引擎更旧时，它们从一开始就在容器里以读写方式挂载，只要文件权限允许用户 `10001`，在容器里就可写。许多 NAS 的内核比 5.12 旧。采集端启动后宿主机才挂载的文件系统，也带着自己的挂载选项进入容器。采集端从不往那里写，风险在于采集端被攻破。在 NAS 上用 `uname -r` 和 `sudo docker version` 查看内核和引擎版本。尚未在真机上验证。
- **容器能读取的内容较少。** 镜像里没有 `smartctl`、`zpool` 和 `btrfs`，所以在容器里 SMART 数据、ZFS 与 btrfs 存储池和服务上报为「不支持」。容器指标需要 Docker 套接字，这会让采集端容器拥有等同宿主机 root 的权限。
- 应用没有设置页面，需要通过 SSH 编辑 `config.yaml`。
- 采集端退出后 QTS 不会自动重启它。请停止并启动应用，并查看 `ovp-agent.log`。
- 没有服务端应用，请用容器运行服务端。
- `.qpkg` 文件是未签名的便利文件，需要开启 App Center 中允许安装无有效数字签名应用的选项。它们在发布之后才附加上去，不在签名的 `SHA256SUMS` 中，所以 `SHA256SUMS.sig` 不覆盖它们。其中的采集端程序是该发布自己的程序，构建应用时已按签名的 `SHA256SUMS` 核对过。

## 验证状态

**未验证。**

还没有人在威联通 NAS 上按本页完整走过一遍，应用也还没有在 CI 之外用 QNAP 的 QDK 构建过。服务脚本和安装例程（包括属主检查）在每次改动时自动测试，Compose 文件按参考 Docker 配置核对。
