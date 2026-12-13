# Kubernetes

Helm chart 把服务端作为带持久卷的 StatefulSet 运行，并可选地把采集端作为 DaemonSet 运行在每个节点上。它使用与 [Docker 安装](/zh/guide/install-docker)相同的容器镜像。

## 适用版本

- 自 OmniViewPlus v0.5.0 起提供。每个版本都会发布同一版本号的 chart，安装的是该版本的镜像。可用的版本见[发布页](https://github.com/tsix2019/omniviewplus/releases)。
- Kubernetes 1.25 或更新版本。
- Helm 3.8 或更新版本（chart 以 OCI 制品发布），或 Helm 4。
- 服务端需要 `amd64`、`arm64` 或 `arm/v7` 的 Linux 节点。采集端镜像还支持 `386` 和 `riscv64`。

## 安装步骤

示例使用发布名 `ovp` 和命名空间 `monitoring`，本页用到的资源名（`ovp-omniviewplus-hub` 等）由此而来。请把 `0.5.0` 换成要安装的版本。

把所有设置放在一个 values 文件 `ovp-values.yaml` 里，每次 `helm install` 和 `helm upgrade` 都传入它（原因见「升级」）。一开始它可以是空的。

1. 安装服务端：

   ```sh
   touch ovp-values.yaml
   helm install ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version 0.5.0 \
     --namespace monitoring --create-namespace -f ovp-values.yaml
   ```

2. 打开网页面板，创建管理员账号。没有 Ingress 时，转发一个本地端口，然后打开 `http://127.0.0.1:4399`：

   ```sh
   kubectl -n monitoring port-forward svc/ovp-omniviewplus-hub 4399:4399
   ```

   设置向导会要求输入一次性设置码。服务端把它写进日志和数据卷：

   ```sh
   kubectl -n monitoring logs statefulset/ovp-omniviewplus-hub | grep setup_code
   kubectl -n monitoring exec ovp-omniviewplus-hub-0 -- cat /data/setup-code
   ```

3. 监控集群的节点。在面板中进入**设置 → 设备**，点击**新建注册令牌**，使用次数至少为节点数。把令牌存进 Secret 时不要写在命令行上，否则机器上的其他用户能在进程列表中看到它：在 `read` 的提示处输入令牌（bash 或 zsh；`sh` 的写法见[不让令牌出现在进程列表中](/zh/guide/install-script#不让令牌出现在进程列表中)），再通过一个只有你能读的文件交给 `kubectl`：

   ```sh
   read -rs OVP_ENROLL_TOKEN; echo
   (umask 077; printf 'enroll-token=%s\n' "$OVP_ENROLL_TOKEN" > ovp-enroll.env)
   kubectl -n monitoring create secret generic ovp-enroll --from-env-file=ovp-enroll.env
   rm ovp-enroll.env; unset OVP_ENROLL_TOKEN
   ```

   采集端 Pod 使用宿主机网络、宿主机 PID 命名空间和只读的 `hostPath` 挂载。如果集群启用了 Pod 安全标准，命名空间必须允许 `privileged` 级别（[Pod 安全标准](https://kubernetes.io/docs/concepts/security/pod-security-standards/)）。没有任何容器是特权容器。采集端容器不获得任何 capability；只有准备状态目录的短暂初始化容器以 root 运行，且只有 `CHOWN` 这一个 capability（见「配置」）。

   ```sh
   kubectl label namespace monitoring pod-security.kubernetes.io/enforce=privileged --overwrite
   ```

   然后启用采集端。在 `ovp-values.yaml` 中加入：

   ```yaml
   agent:
     enabled: true
     existingSecret: ovp-enroll
   ```

   再应用这个文件：

   ```sh
   helm upgrade ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version 0.5.0 \
     --namespace monitoring -f ovp-values.yaml
   ```

   每个节点的采集端 Pod 启动约 30 秒后，节点出现在总览中。

`helm install` 之后，chart 会打印这些步骤的简要版本。

### 常见配置的 values 文件

更完整的 `ovp-values.yaml`，带 Ingress，并在包括控制平面在内的每个节点上运行采集端：

```yaml
# ovp-values.yaml
hub:
  publicUrl: https://mon.example.com
  # Pod network of your ingress controller, so that the hub trusts its X-Forwarded-* headers.
  trustedProxies: 10.42.0.0/16
  ingress:
    enabled: true
    className: traefik
    host: mon.example.com
    tlsSecretName: mon-example-com-tls
  persistence:
    size: 10Gi
agent:
  enabled: true
  existingSecret: ovp-enroll
  nodeSelector:
    kubernetes.io/os: linux
  # Also run on control-plane nodes and other tainted nodes.
  tolerations:
    - operator: Exists
```

```sh
helm upgrade --install ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version 0.5.0 \
  --namespace monitoring --create-namespace -f ovp-values.yaml
```

## 配置

下表列出 chart 的全部设置。`helm show values oci://ghcr.io/tsix2019/charts/omniviewplus --version 0.5.0` 会打印它们及各自的注释。chart 在渲染之前检查每个值，拒绝不合规的值，报错时只说明是哪个设置，不回显值本身。

| 值 | 默认值 | 含义 |
|---|---|---|
| `hub.enabled` | `true` | 部署服务端。设为 `false` 时只运行采集端，连接别处的服务端 |
| `hub.image.repository`、`hub.image.pullPolicy` | `ghcr.io/tsix2019/omniviewplus-hub`、`IfNotPresent` | 镜像与拉取策略，例如使用镜像仓库时 |
| `hub.image.tag`、`hub.image.digest` | 空 | 镜像标签，或固定镜像的摘要 `sha256:…`（优先于标签）。为空表示 chart 发布时对应的版本 |
| `hub.publicUrl` | 空 | 用户和采集端访问服务端的地址，设置 `OVP_PUBLIC_URL`。带用户名或密码的地址会被拒绝 |
| `hub.trustedProxies` | 空 | 逗号分隔的 CIDR，服务端信任来自这些地址的 `X-Forwarded-*` 头，设置 `OVP_TRUSTED_PROXIES` |
| `hub.extraEnv` | `[]` | 更多环境变量，例如 `[{name: OVP_RETENTION_RAW, value: 48h}]` |
| `hub.envFromSecret` | 空 | 一个 Secret 的名称，其中的键都成为环境变量，例如 `OVP_MASTER_KEY` |
| `hub.service.type`、`hub.service.port`、`hub.service.annotations` | `ClusterIP`、`4399`、`{}` | 服务端的 Service |
| `hub.ingress.enabled` | `false` | 创建 Ingress |
| `hub.ingress.className`、`hub.ingress.host`、`hub.ingress.tlsSecretName`、`hub.ingress.annotations` | 空、`mon.example.com`、空、`{}` | IngressClass、主机名、TLS Secret 和控制器注解。不设 `tlsSecretName` 时 Ingress 只提供明文 HTTP |
| `hub.ingress.path`、`hub.ingress.pathType` | `/`、`Prefix` | Ingress 规则的路径 |
| `hub.persistence.enabled` | `true` | 把数据保存在 PersistentVolumeClaim 上。设为 `false` 时，Pod 删除后数据丢失 |
| `hub.persistence.size`、`hub.persistence.storageClass`、`hub.persistence.accessModes` | `5Gi`、空、`[ReadWriteOnce]` | 卷声明的大小、StorageClass 和访问模式。StorageClass 为空时使用集群默认值 |
| `hub.persistence.existingClaim` | 空 | 使用已有的卷声明，不新建 |
| `hub.resources`、`hub.nodeSelector`、`hub.tolerations`、`hub.affinity`、`hub.podAnnotations` | 空 | 服务端 Pod 的调度与资源 |
| `agent.enabled` | `false` | 在每个节点上运行采集端 |
| `agent.image.repository`、`agent.image.pullPolicy` | `ghcr.io/tsix2019/omniviewplus-agent`、`IfNotPresent` | 与服务端相同 |
| `agent.image.tag`、`agent.image.digest` | 空 | 与服务端相同 |
| `agent.hubUrl` | 空 | 采集端连接的服务端地址。为空表示本次发布的服务端，经集群内的 Service 访问。`hub.enabled` 为 `false` 时必填。带用户名或密码的地址会被拒绝 |
| `agent.existingSecret`、`agent.secretKey` | 空、`enroll-token` | 保存注册令牌的 Secret 及其中的键 |
| `agent.enrollToken` | 空 | 令牌本身，chart 会据此创建 Secret。建议改用 `agent.existingSecret`，这样令牌既不在 values 文件里，也不在 Helm 的发布历史里。也可以用 `--set-file agent.enrollToken=token.txt` |
| `agent.state.hostPath` | `/var/lib/ovp-agent-k8s` | 每个节点上保存采集端身份和设备令牌的目录，Pod 重建后节点仍是同一台设备。只接受 `/var/lib/ovp-agent-k8s` 或它下面一层的目录。为空时使用 `emptyDir`，此后每个新 Pod 都会登记为一台新设备 |
| `agent.extraEnv` | `[]` | 采集端的更多环境变量，例如 `[{name: OVP_COLLECTORS, value: "all,-diskio"}]` |
| `agent.nodeSelector`、`agent.tolerations`、`agent.resources`、`agent.podAnnotations` | 空 | 采集端运行在哪些节点上，以及可用的资源 |
| `imagePullSecrets`、`nameOverride`、`fullnameOverride` | 空 | 两个镜像的拉取凭据，以及资源的名称 |

服务端和采集端的每个设置都有对应的 `OVP_*` 环境变量，见[服务端配置](/zh/reference/hub-config)和[采集端配置](/zh/reference/agent-config)。chart 没有对应值的设置，通过 `hub.extraEnv` 和 `agent.extraEnv` 传入，规则如下：

- chart 自己设置的变量不能在这里覆盖：`OVP_HUB`、`OVP_ENROLL_TOKEN`、`OVP_PUBLIC_URL`、`OVP_TRUSTED_PROXIES`、`OVP_INSTALL_TYPE`、`OVP_STATE_DIR`、`OVP_DATA_DIR`、`OVP_LISTEN` 以及所有 `HOST_*` 变量。
- 不接受以字面值写入的机密。名称看起来像机密的变量（`OVP_MASTER_KEY`、`OVP_TOKEN`、S3 密钥，或名称中含 `TOKEN`、`SECRET`、`PASSWORD`、`PASSWD`、`PRIVATE`）必须来自 `valueFrom.secretKeyRef` 或 `hub.envFromSecret`。以 `_FILE` 结尾、指向文件的变量不受此限。
- `agent.podAnnotations` 和 `hub.podAnnotations` 中的 AppArmor 与 seccomp 注解会被拒绝。

服务端会保持长连接：每个采集端一个 WebSocket，每个打开的面板一个实时更新流。Ingress 控制器必须支持 WebSocket，读取或空闲超时不能在几秒后就切断连接。控制器专用的注解写在 `hub.ingress.annotations` 中。这些注解原样传给 Ingress；注入配置片段的注解可能改变控制器对该主机的路由，写什么由你负责。如果使用 Gateway API 而不是 Ingress，保持 `hub.ingress.enabled` 关闭，让你自己的 HTTPRoute 指向 Service `ovp-omniviewplus-hub` 的 `http` 端口。

集群内的采集端直接连接服务端的 Service，不经过 Ingress。

采集端通过只读挂载读取节点信息：`/proc`、`/sys`，以及挂在 `/host/root` 的节点根文件系统；后者启用了从宿主机方向的挂载传播，节点之后挂载的文件系统也能看到。它在节点上的状态目录 `/var/lib/ovp-agent-k8s` 与 `/var/lib/ovp-agent`（直接装在节点上的采集端所用的目录）分开。采集端启动之前，一个小初始化容器把这个目录交给采集端的用户 10001。它是唯一以 root 运行的容器，只有 `CHOWN` 这一个 capability，并且只接管空目录，也就是 kubelet 新建的那个目录。

## 升级

集群里的服务端和采集端从不替换自身：镜像把自己报告为 Docker 安装。面板会提示有新版本。要同时升级两者，用你的 values 文件安装新版本的 chart：

```sh
helm upgrade ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version <new version> \
  --namespace monitoring -f ovp-values.yaml
```

请传入你的 values 文件，不要用 `--reuse-values`。`--reuse-values` 会重放已安装版本的值（包括当时的默认值），而忽略新 chart 的默认值：新 chart 新增的设置因此没有值，chart 可能渲染失败，或者表现得与全新安装不同。用 `-f ovp-values.yaml` 时，生效的是新 chart 的默认值加上你自己的设置。以前用 `--set` 给出的设置不会这样保留下来：请把它们移进文件。

服务端只有一个 Pod，新 Pod 启动的几秒内面板不可用。采集端在此期间保留测量数据，重新连接后再发送。

升级前备份数据库：

```sh
kubectl -n monitoring exec ovp-omniviewplus-hub-0 -- /opt/ovp-hub/ovp-hub backup /data/before-upgrade.db
kubectl -n monitoring cp ovp-omniviewplus-hub-0:/data/before-upgrade.db ./before-upgrade.db
```

备份不含主密钥。除非你通过 Secret 设置了 `OVP_MASTER_KEY`，否则请用同样的方法复制 `/data/master.key`，并与备份放在一起。

服务端卷的声明在首次安装后不能再改：Kubernetes 不允许修改 StatefulSet 的卷声明模板，所以修改了 `hub.persistence.enabled`、`hub.persistence.size`、`hub.persistence.storageClass`、`hub.persistence.accessModes` 或 `hub.persistence.existingClaim` 的 `helm upgrade` 会失败。要扩容，请直接扩展卷声明 `data-ovp-omniviewplus-hub-0`（前提是它的 StorageClass 允许）。

## 卸载

```sh
helm uninstall ovp --namespace monitoring
```

Helm 会有意留下三样东西：

- 卷声明 `data-ovp-omniviewplus-hub-0`，其中有数据库和主密钥。Kubernetes 不会删除 StatefulSet 的卷（[StatefulSet 的限制](https://kubernetes.io/docs/concepts/workloads/controllers/statefulset/#limitations)）。不再需要这些数据时删除它：`kubectl -n monitoring delete pvc data-ovp-omniviewplus-hub-0`。
- 你自己创建的 Secret `ovp-enroll`：`kubectl -n monitoring delete secret ovp-enroll`。
- 每个运行过采集端的节点上的目录 `/var/lib/ovp-agent-k8s`。如果希望这些节点以后登记为新设备，请在节点上删除它。

## 已知限制

- 服务端只能有一个 Pod。服务端把数据存在 SQLite 中，不能运行多个副本。使用 `ReadWriteOnce` 卷时，只有卷能跟过去，Pod 才能迁移到另一个节点。StatefulSet 的 `serviceName` 就是服务端的普通 Service，所以没有每个 Pod 单独的 DNS 名称。
- 采集端需要宿主机网络、宿主机 PID 命名空间和只读的宿主机挂载，所以它所在的命名空间必须允许特权 Pod。
- 由于使用宿主机 PID 命名空间，采集端（用户 ID 10001）与节点上同样以用户 ID 10001 运行的进程（这是很多容器镜像的默认用户）可以互相读取对方的 `/proc/<pid>/environ` 和打开的文件。请不要让这些节点上的其他工作负载使用用户 ID 10001。
- `icmp` 探测要求节点的 `net.ipv4.ping_group_range` 包含组 10001；chart 不给采集端 `NET_RAW` capability。见 [ICMP 与容器探测](/zh/reference/agent-config#icmp-与容器探测)。
- chart 不挂载容器运行时的套接字，所以容器指标、容器日志和 `container` 探测都不可用。与 Docker 里的采集端一样，失败的 systemd 单元和待更新的软件包也不会上报。
- 镜像不会自行升级，只能通过新版本的 chart 升级。
- `hub.ingress.host` 的默认值是示例主机 `mon.example.com`。启用 `hub.ingress.enabled` 而不设自己的主机名时，Ingress 响应的就是这个名称。
- chart 不创建 NetworkPolicy、Gateway API 路由或 Prometheus ServiceMonitor。
- 不支持 Windows 节点。混合集群中请把 `agent.nodeSelector` 设为 `kubernetes.io/os: linux`，如上面的示例。

## 验证状态

**未验证。**

chart 有自动化测试：`helm lint`；用多组值渲染，并用 kubeconform 按 Kubernetes 1.31 的 schema 校验；检查每个渲染出的 Pod 的安全设置；以及必须被拒绝的恶意值。还没有人在真实集群上安装过它。如果你安装过，欢迎提交 issue，写明 Kubernetes 发行版、版本和结果。
