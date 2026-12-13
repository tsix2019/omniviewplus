# Docker 安装

项目在 GitHub Container Registry 发布两个镜像：

| 镜像 | 平台 |
|---|---|
| `ghcr.io/tsix2019/omniviewplus-hub` | `linux/amd64`、`linux/arm64`、`linux/arm/v7` |
| `ghcr.io/tsix2019/omniviewplus-agent` | `linux/amd64`、`linux/arm64`、`linux/arm/v7`、`linux/386`、`linux/riscv64` |

## 服务端

### Docker Compose

```yaml
services:
  ovp-hub:
    image: ghcr.io/tsix2019/omniviewplus-hub:latest
    container_name: ovp-hub
    restart: unless-stopped
    ports:
      - "4399:4399"
    volumes:
      - ovp-hub-data:/data
    environment:
      # 用户和采集端访问服务端所用的地址。放在反向代理后面时需要设置；
      # 直接访问服务端时可以删掉这一行
      OVP_PUBLIC_URL: "https://mon.example.com"

volumes:
  ovp-hub-data:
```

```sh
docker compose up -d
```

然后用浏览器打开 `4399` 端口，从[快速开始](/zh/guide/quick-start)的第 2 步继续。初始化向导会要求输入一次性安装码，可以用 `docker logs ovp-hub`（包含 `setup_code=` 的那条警告）或 `docker exec ovp-hub cat /data/setup-code` 查看。仓库里的 [`deploy/docker-compose.yml`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/docker-compose.yml) 是同一份配置，并附带可取消注释的采集端服务。

### 镜像的行为

- 服务端以非特权用户 `10001` 运行。
- 全部状态都在 `/data` 下：数据库、主密钥文件 `master.key`、`/data/backups` 中的备份，以及（如果你创建了的话）`config.yaml`。在创建首个管理员之前，这里还有 `setup-code`，即初始化向导要求输入的一次性安装码。
- 容器自带健康检查，访问 `/healthz`。
- 镜像内置了全部受支持架构的采集端二进制，安装脚本可以直接从你的服务端下载采集端，而不必访问 GitHub。

如果用宿主机目录代替命名卷，需要让用户 `10001` 可写：

```sh
sudo mkdir -p /srv/ovp-hub
sudo chown -R 10001:10001 /srv/ovp-hub
```

### 配置

服务端的每个配置项都可以用环境变量给出，完整列表见[服务端配置](/zh/reference/hub-config)。Docker 下最常用的几个：

| 变量 | 用途 |
|---|---|
| `OVP_PUBLIC_URL` | 服务端的对外地址，用于安装命令和通知中的链接 |
| `OVP_TRUSTED_PROXIES` | 反向代理所在的 CIDR 网段，服务端只信任来自这些网段的 `X-Forwarded-*` 请求头 |
| `OVP_MASTER_KEY` | 自行提供主密钥，而不是保存在 `/data/master.key` |
| `OVP_UPDATE_CHECK` | 设为 `false` 关闭每天一次的检查更新 |

### 放在反向代理后面

服务端放在 nginx、Caddy、Traefik 等反向代理后面时，需要在服务端设置这两项：

- `OVP_PUBLIC_URL`，例如 `https://mon.example.com`。不设置时，安装命令由每个请求的 `Host` 请求头生成（服务端从不使用 `X-Forwarded-Host`），代理改写了 `Host` 时地址就会不对，通知中也不会带链接。
- `OVP_TRUSTED_PROXIES`，反向代理所在的网段。服务端只接受来自这些地址的 `X-Forwarded-Proto` 和 `X-Forwarded-For`；不设置的话，它会把每个客户端都当成代理本身。

代理还需要对两个路径做特殊处理：

- `/ws/agent` 是长时间保持的 WebSocket 连接，代理必须转发 `Upgrade` 和 `Connection` 请求头。
- `/api/v1/stream`（面板的实时更新，服务器推送事件）不能被缓冲。

完整的 nginx 示例见 [`deploy/nginx.conf.example`](https://github.com/tsix2019/omniviewplus/blob/main/deploy/nginx.conf.example)。

### 升级

Docker 中的服务端不会替换自身的二进制。面板**关于**页提示有新版本时，拉取新镜像并重建容器：

```sh
docker compose pull
docker compose up -d
```

### 备份

服务端每 24 小时把数据库的一致性快照写入 `/data/backups`，保留最近 7 份。主密钥**不包含**在这些快照里，请把 `/data/master.key` 与备份一起另行保存。没有它，恢复出来的数据库仍可使用，但通知渠道的密钥和两步验证需要重新配置。在此之前，启用了两步验证的用户完全无法登录：请先用 `docker exec -it ovp-hub /opt/ovp-hub/ovp-hub user disable-totp <name>` 为他们逐个关闭两步验证。

## 采集端

推荐用安装脚本运行采集端，因为采集端需要直接读取宿主机的指标。只有在无法或不想在宿主机上安装二进制时才使用容器。

```sh
docker run -d --name ovp-agent --restart unless-stopped \
  --network host --pid host \
  -v /proc:/host/proc:ro \
  -v /sys:/host/sys:ro \
  -v /:/host/root:ro,rslave \
  -v ovp-agent-state:/var/lib/ovp-agent \
  -e HOST_PROC=/host/proc -e HOST_SYS=/host/sys -e HOST_ETC=/host/root/etc \
  -e HOST_ROOT=/host/root \
  -e OVP_HUB=https://mon.example.com \
  -e OVP_ENROLL_TOKEN=<注册令牌> \
  ghcr.io/tsix2019/omniviewplus-agent:latest
```

各选项的作用：

| 选项 | 原因 |
|---|---|
| `--network host` | 网络指标反映宿主机的网卡，探测也能访问宿主机上的服务 |
| `--pid host` | 进程探测能看到宿主机的进程 |
| `/proc`、`/sys`（只读）、`HOST_PROC`、`HOST_SYS` | 宿主机的 CPU、内存、磁盘 IO 和网络计数；两个环境变量告诉采集端它们挂载在哪里 |
| `/`（只读、`rslave`）、`HOST_ROOT` | 宿主机各文件系统的磁盘用量；`HOST_ROOT` 告诉采集端宿主机根目录挂载在哪里，这样读取的是宿主机而不是容器的文件系统；`rslave` 让宿主机在容器启动后才挂载的文件系统也能被看到 |
| `ovp-agent-state` 卷 | 保存服务端签发的设备令牌，容器重建后仍是同一台设备 |

只有 Docker Engine 25.0 及更新版本运行在 Linux 5.12 及更新内核上时，只读绑定挂载才是递归的，只读才覆盖挂在 `/` 下的文件系统。内核或引擎更旧时，这些文件系统（例如数据盘）在容器里以读写方式挂载，只要文件权限允许用户 `10001`，在容器里就可写。容器启动后宿主机才挂载的文件系统经 `rslave` 进入容器，带着自己的挂载选项。采集端从不往这些地方写，风险在于采集端被攻破。用 `uname -r` 和 `docker version` 查看内核和引擎版本。

也可以不用注册令牌，改用 `OVP_TOKEN` 传入设备令牌。能在宿主机上执行 `docker inspect` 的人可以读到容器的环境变量，所以请把令牌放在 `.env` 文件或 Compose secret 里，不要留在 shell 历史中。全部配置项见[采集端配置](/zh/reference/agent-config)；`deploy/docker-compose.yml` 中有同样的采集端服务，默认被注释掉。

Docker 中的采集端不会自升级，升级时拉取新镜像并重建容器。

### 容器与 Docker 套接字 {#containers-and-the-docker-socket}

不加其他参数时，容器里的采集端看不到宿主机上的容器，所以 `containers` 的指标显示为「不支持」，也不提供容器日志。要监控这台宿主机的容器，需要把 Docker 套接字和套接字所属的组交给采集端。采集端以用户 `10001` 运行，所以除了挂载，还要加上这个组：

```sh
docker run ... \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  --group-add "$(stat -c %g /var/run/docker.sock)" \
  ...
```

`deploy/docker-compose.yml` 的采集端服务里有这两项设置，默认被注释掉（`- /var/run/docker.sock:/var/run/docker.sock:ro` 和 `group_add`）。

::: warning 这会让采集端容器等同于宿主机的 root
能使用 Docker 套接字的人可以启动一个挂载宿主机 `/` 的特权容器，所以采集端容器以及控制了它的人从此就能控制宿主机。`:ro` 只让套接字文件只读，并不限制通过 Docker API 能做的事。采集端自己只发送 `GET` 请求。只有在这台宿主机能接受这一点时才挂载套接字。
:::

### v0.2 采集器在容器里能看到什么

| 采集器 | 在采集端容器中 |
|---|---|
| `sensors` | 可用，读取宿主机的 `/sys`（`HOST_SYS`） |
| `gpu` | AMD 读取宿主机的 `/sys`。Nvidia 和 Intel 需要 `nvidia-smi`、`intel_gpu_top`，镜像里没有 |
| `smart` | 不支持：镜像里没有 `smartctl` |
| `pools` | Linux md 阵列读取宿主机的 `/proc/mdstat`。ZFS 和 btrfs 需要 `zpool`、`btrfs`，镜像里没有 |
| `containers` | 只有挂载了 Docker 套接字才可用，见上文 |
| `services` | 不支持：在容器里采集端看不到宿主机的 systemd 单元和软件包，所以 `svc.failed` 和 `pkg.updates` 显示为「不支持」 |

需要 SMART 数据、ZFS 或 btrfs 存储池和系统服务时，请改用[安装脚本](/zh/guide/install-script)把采集端装在宿主机上。
