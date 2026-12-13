# Kubernetes

The Helm chart runs the hub as a StatefulSet with a persistent volume and, optionally, the agent as a DaemonSet on every node. It uses the same container images as [Install with Docker](/guide/install-docker).

## Supported versions

- Available from OmniViewPlus v0.5.0. Each release publishes a chart of the same version, which installs the images of that release. Find the versions on the [releases page](https://github.com/tsix2019/omniviewplus/releases).
- Kubernetes 1.25 or newer.
- Helm 3.8 or newer (the chart is distributed as an OCI artifact), or Helm 4.
- Linux nodes on `amd64`, `arm64` or `arm/v7` for the hub. The agent image also runs on `386` and `riscv64`.

## Install

The examples use the release name `ovp` and the namespace `monitoring`, which gives the resource names used on this page (`ovp-omniviewplus-hub` and so on). Replace `0.5.0` with the release you install.

Keep all your settings in one values file, `ovp-values.yaml`, and pass it to every `helm install` and `helm upgrade` (see Upgrade for why). It may start empty.

1. Install the hub:

   ```sh
   touch ovp-values.yaml
   helm install ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version 0.5.0 \
     --namespace monitoring --create-namespace -f ovp-values.yaml
   ```

2. Open the web panel and create the administrator account. Without an Ingress, forward a local port and open `http://127.0.0.1:4399`:

   ```sh
   kubectl -n monitoring port-forward svc/ovp-omniviewplus-hub 4399:4399
   ```

   The setup wizard asks for a one-time setup code. The hub writes it to its log and to its data volume:

   ```sh
   kubectl -n monitoring logs statefulset/ovp-omniviewplus-hub | grep setup_code
   kubectl -n monitoring exec ovp-omniviewplus-hub-0 -- cat /data/setup-code
   ```

3. Monitor the nodes of the cluster. In the panel go to **Settings → Devices**, click **New enrollment token** and allow at least one use per node. Store the token in a Secret without putting it on a command line, where other users of the machine could see it in the process list: type it at the prompt of `read` (in bash or zsh; for `sh`, see [Keeping a token out of the process list](/guide/install-script#keeping-a-token-out-of-the-process-list)), then hand it to `kubectl` in a file that only you can read:

   ```sh
   read -rs OVP_ENROLL_TOKEN; echo
   (umask 077; printf 'enroll-token=%s\n' "$OVP_ENROLL_TOKEN" > ovp-enroll.env)
   kubectl -n monitoring create secret generic ovp-enroll --from-env-file=ovp-enroll.env
   rm ovp-enroll.env; unset OVP_ENROLL_TOKEN
   ```

   The agent pods use the host network, the host PID namespace and read-only `hostPath` mounts. If your cluster enforces the Pod Security Standards, the namespace must allow the `privileged` level ([Pod Security Standards](https://kubernetes.io/docs/concepts/security/pod-security-standards/)). No container is privileged. The agent container gets no capabilities; only the short init container that prepares the state directory runs as root, with the single capability `CHOWN` (see Configuration).

   ```sh
   kubectl label namespace monitoring pod-security.kubernetes.io/enforce=privileged --overwrite
   ```

   Then turn the agent on. Add these lines to `ovp-values.yaml`:

   ```yaml
   agent:
     enabled: true
     existingSecret: ovp-enroll
   ```

   and apply the file:

   ```sh
   helm upgrade ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version 0.5.0 \
     --namespace monitoring -f ovp-values.yaml
   ```

   Each node appears in the overview about 30 seconds after its agent pod starts.

After `helm install` the chart prints a short version of these steps.

### A values file for a typical setup

A fuller `ovp-values.yaml`, with an Ingress and the agent on every node including the control plane:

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

## Configuration

The table lists every setting of the chart. `helm show values oci://ghcr.io/tsix2019/charts/omniviewplus --version 0.5.0` prints them with a comment each. The chart checks every value before it renders anything and refuses values that do not fit, naming the setting but not the value.

| Value | Default | Meaning |
|---|---|---|
| `hub.enabled` | `true` | Deploy the hub. Set to `false` to run only the agent against a hub elsewhere |
| `hub.image.repository`, `hub.image.pullPolicy` | `ghcr.io/tsix2019/omniviewplus-hub`, `IfNotPresent` | Image and pull policy, for example for a mirror registry |
| `hub.image.tag`, `hub.image.digest` | empty | Image tag, or a digest `sha256:…` that pins the image and takes precedence over the tag. Empty means the release the chart was published with |
| `hub.publicUrl` | empty | Address users and agents reach the hub at. Sets `OVP_PUBLIC_URL`. An address with a user name or password is refused |
| `hub.trustedProxies` | empty | Comma-separated CIDRs whose `X-Forwarded-*` headers the hub trusts. Sets `OVP_TRUSTED_PROXIES` |
| `hub.extraEnv` | `[]` | More environment variables, for example `[{name: OVP_RETENTION_RAW, value: 48h}]` |
| `hub.envFromSecret` | empty | Name of a Secret whose keys become environment variables, for example `OVP_MASTER_KEY` |
| `hub.service.type`, `hub.service.port`, `hub.service.annotations` | `ClusterIP`, `4399`, `{}` | The hub's Service |
| `hub.ingress.enabled` | `false` | Create an Ingress |
| `hub.ingress.className`, `hub.ingress.host`, `hub.ingress.tlsSecretName`, `hub.ingress.annotations` | empty, `mon.example.com`, empty, `{}` | IngressClass, host name, TLS Secret and controller annotations. Without `tlsSecretName` the Ingress serves plain HTTP |
| `hub.ingress.path`, `hub.ingress.pathType` | `/`, `Prefix` | Path of the Ingress rule |
| `hub.persistence.enabled` | `true` | Keep the data on a PersistentVolumeClaim. With `false` the data is lost when the pod is deleted |
| `hub.persistence.size`, `hub.persistence.storageClass`, `hub.persistence.accessModes` | `5Gi`, empty, `[ReadWriteOnce]` | Size, StorageClass and access modes of the claim. An empty StorageClass uses the cluster default |
| `hub.persistence.existingClaim` | empty | Use an existing claim instead of creating one |
| `hub.resources`, `hub.nodeSelector`, `hub.tolerations`, `hub.affinity`, `hub.podAnnotations` | empty | Scheduling and resources of the hub pod |
| `agent.enabled` | `false` | Run the agent on every node |
| `agent.image.repository`, `agent.image.pullPolicy` | `ghcr.io/tsix2019/omniviewplus-agent`, `IfNotPresent` | As for the hub |
| `agent.image.tag`, `agent.image.digest` | empty | As for the hub |
| `agent.hubUrl` | empty | Hub address for the agents. Empty means the hub of this release, through its Service inside the cluster. Required when `hub.enabled` is `false`. An address with a user name or password is refused |
| `agent.existingSecret`, `agent.secretKey` | empty, `enroll-token` | Secret and key that hold the enrollment token |
| `agent.enrollToken` | empty | The token itself; the chart then creates the Secret. Prefer `agent.existingSecret`, so that the token is neither in a values file nor in Helm's release history. `--set-file agent.enrollToken=token.txt` also works |
| `agent.state.hostPath` | `/var/lib/ovp-agent-k8s` | Directory on each node that keeps the agent's identity and device token, so that a node stays the same device when its pod is recreated. Only `/var/lib/ovp-agent-k8s` or a directory directly below it is accepted. Empty uses an `emptyDir`: every new pod then enrolls as a new device |
| `agent.extraEnv` | `[]` | More environment variables for the agent, for example `[{name: OVP_COLLECTORS, value: "all,-diskio"}]` |
| `agent.nodeSelector`, `agent.tolerations`, `agent.resources`, `agent.podAnnotations` | empty | Where the agent runs and how much it may use |
| `imagePullSecrets`, `nameOverride`, `fullnameOverride` | empty | Pull secrets for both images, and the names of the resources |

Every hub and agent setting has an `OVP_*` environment variable, described in [Hub configuration](/reference/hub-config) and [Agent configuration](/reference/agent-config). Pass the ones the chart has no value for through `hub.extraEnv` and `agent.extraEnv`, with these rules:

- The variables the chart sets itself cannot be overridden there: `OVP_HUB`, `OVP_ENROLL_TOKEN`, `OVP_PUBLIC_URL`, `OVP_TRUSTED_PROXIES`, `OVP_INSTALL_TYPE`, `OVP_STATE_DIR`, `OVP_DATA_DIR`, `OVP_LISTEN` and every `HOST_*` variable.
- Secrets are refused as literal values. A variable whose name looks like a secret (`OVP_MASTER_KEY`, `OVP_TOKEN`, the S3 keys, or a name containing `TOKEN`, `SECRET`, `PASSWORD`, `PASSWD` or `PRIVATE`) must come from `valueFrom.secretKeyRef` or `hub.envFromSecret`. Names ending in `_FILE`, which point to a file, are allowed.
- AppArmor and seccomp annotations in `agent.podAnnotations` and `hub.podAnnotations` are refused.

The hub keeps long-lived connections open: a WebSocket per agent and a live-update stream per open panel. Your Ingress controller must support WebSockets, and its read or idle timeout must not cut connections after a few seconds. Set the controller-specific annotations in `hub.ingress.annotations`. They are passed to the Ingress as given; annotations that inject configuration snippets can change how the controller routes the host, and what you put there is your responsibility. If you use the Gateway API instead of Ingress, leave `hub.ingress.enabled` off and point your own HTTPRoute at the Service `ovp-omniviewplus-hub`, port `http`.

The agents inside the cluster connect to the hub's Service directly, not through the Ingress.

The agent reads the node through read-only mounts: `/proc`, `/sys` and the node's root file system at `/host/root`, with mount propagation from the host, so that file systems the node mounts later show up too. Its state directory on the node, `/var/lib/ovp-agent-k8s`, is separate from `/var/lib/ovp-agent`, the directory of an agent installed on the node itself. Before the agent starts, a small init container hands that directory to the agent's user, 10001. It is the only container that runs as root, it has only the capability `CHOWN`, and it takes over only an empty directory, the one the kubelet creates.

## Upgrade

The hub and the agents in the cluster never replace themselves: the images report themselves as a Docker install. The panel tells you when a new version is out. To upgrade both, install the chart of the new release with your values file:

```sh
helm upgrade ovp oci://ghcr.io/tsix2019/charts/omniviewplus --version <new version> \
  --namespace monitoring -f ovp-values.yaml
```

Pass your values file rather than `--reuse-values`. `--reuse-values` replays the values of the installed release, defaults included, and ignores the defaults of the new chart: a setting that the new chart adds then has no value, and the chart may fail to render or behave differently from a fresh install. With `-f ovp-values.yaml` the new chart's defaults apply, overridden by your own settings. Settings you once gave with `--set` are not kept this way: move them into the file.

There is a single hub pod, so the panel is unavailable for the few seconds the new pod needs to start. Agents keep their measurements meanwhile and send them after reconnecting.

To take a backup of the database before an upgrade:

```sh
kubectl -n monitoring exec ovp-omniviewplus-hub-0 -- /opt/ovp-hub/ovp-hub backup /data/before-upgrade.db
kubectl -n monitoring cp ovp-omniviewplus-hub-0:/data/before-upgrade.db ./before-upgrade.db
```

The backup does not contain the master key. Unless you set `OVP_MASTER_KEY` through a Secret, copy `/data/master.key` the same way and keep it with the backup.

The claim of the hub's volume cannot change after the first install: Kubernetes does not allow changes to the volume claim template of a StatefulSet, so a `helm upgrade` that changes `hub.persistence.enabled`, `hub.persistence.size`, `hub.persistence.storageClass`, `hub.persistence.accessModes` or `hub.persistence.existingClaim` fails. To resize the volume, expand the claim `data-ovp-omniviewplus-hub-0` itself, if its StorageClass allows that.

## Uninstall

```sh
helm uninstall ovp --namespace monitoring
```

Helm leaves three things behind on purpose:

- The claim `data-ovp-omniviewplus-hub-0` with the database and the master key. Kubernetes does not delete the volumes of a StatefulSet ([StatefulSet limitations](https://kubernetes.io/docs/concepts/workloads/controllers/statefulset/#limitations)). Delete it when you no longer need the data: `kubectl -n monitoring delete pvc data-ovp-omniviewplus-hub-0`.
- The Secret `ovp-enroll`, which you created yourself: `kubectl -n monitoring delete secret ovp-enroll`.
- The directory `/var/lib/ovp-agent-k8s` on every node that ran the agent. Remove it on the nodes if you want the nodes to enroll as new devices later.

## Known limitations

- One hub pod only. The hub stores its data in SQLite and cannot run as several replicas. With a `ReadWriteOnce` volume, the pod can move to another node only if the volume can follow it. The StatefulSet's `serviceName` is the hub's normal Service, so there is no DNS name per pod.
- The agent needs the host network, the host PID namespace and read-only host mounts, so its namespace must allow privileged pods.
- With the host PID namespace, the agent (user ID 10001) and any process on the node that also runs as user ID 10001, a common default in container images, can read each other's `/proc/<pid>/environ` and open files. Keep user ID 10001 free of other workloads on these nodes.
- `icmp` probes need the node's `net.ipv4.ping_group_range` to include group 10001; the chart gives the agent no `NET_RAW` capability. See [ICMP and container probes](/reference/agent-config#icmp-and-container-probes).
- The chart mounts no container runtime socket, so container metrics, container logs and `container` probes are not available. Failed systemd units and pending package updates are not reported either, as for the agent in Docker.
- The images do not upgrade themselves. Upgrades happen only through a new chart version.
- `hub.ingress.host` defaults to the example host `mon.example.com`. With `hub.ingress.enabled` and no host of your own, the Ingress answers for that name.
- The chart creates no NetworkPolicy, no Gateway API route and no Prometheus ServiceMonitor.
- Windows nodes are not supported. On mixed clusters set `agent.nodeSelector` to `kubernetes.io/os: linux`, as in the example above.

## Verification status

**Not verified.**

The chart has automated tests: `helm lint`, renders with many sets of values validated against the Kubernetes 1.31 schemas with kubeconform, checks of the security settings of every rendered pod, and hostile values that must be refused. Nobody has installed it on a real cluster yet. If you do, please open an issue with your Kubernetes distribution and version and the result.
