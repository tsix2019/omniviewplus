#!/usr/bin/env bash
# Lints the chart, renders it with several sets of values, validates every
# render against the Kubernetes schemas and asserts on what the spec fixes.
# packaging/helm/chart_test.go checks the security properties of the renders
# structurally.
# Needs helm (3.8+ or 4) and kubeconform on PATH, and network access
# (kubeconform downloads the schemas from GitHub).
set -euo pipefail
cd "$(dirname "$0")"

CHART=omniviewplus
KUBE_VERSION="${KUBE_VERSION:-1.31.0}"

fail() {
  echo "helm-test: FAIL: $*" >&2
  exit 1
}
# render CASE [helm template arguments...]
render() {
  local name="$1"
  shift
  helm template ovp "$CHART" --namespace monitoring --kube-version "$KUBE_VERSION" "$@" || fail "$name: helm template failed"
}
# refuse CASE MESSAGE [helm template arguments...]: rendering must fail with
# MESSAGE in its error.
refuse() {
  local name="$1" want="$2" err
  shift 2
  if err=$(helm template ovp "$CHART" --namespace monitoring --kube-version "$KUBE_VERSION" "$@" 2>&1 >/dev/null); then
    fail "$name: rendering must fail"
  fi
  grep -qF -- "$want" <<<"$err" || fail "$name: the error lacks: $want (got: $err)"
}
# conform CASE MANIFESTS
conform() {
  kubeconform -strict -summary -kubernetes-version "$KUBE_VERSION" - <<<"$2" || fail "$1: kubeconform rejected the manifests"
}
# has CASE MANIFESTS TEXT / hasnt CASE MANIFESTS TEXT
has() { grep -qF -- "$3" <<<"$2" || fail "$1: missing: $3"; }
hasnt() {
  if grep -qF -- "$3" <<<"$2"; then
    fail "$1: must not contain: $3"
  fi
}
# count MANIFESTS KIND
count() { grep -c "^kind: $2\$" <<<"$1" || true; }
# want_count CASE MANIFESTS KIND N
want_count() {
  [[ "$(count "$2" "$3")" -eq "$4" ]] || fail "$1: want $4 x $3, got $(count "$2" "$3")"
}

[[ -f "$CHART/Chart.yaml" ]] || fail "$CHART/Chart.yaml does not exist"
helm lint --strict --kube-version "$KUBE_VERSION" "$CHART"

c=default
out=$(render "$c")
conform "$c" "$out"
want_count "$c" "$out" StatefulSet 1
want_count "$c" "$out" Service 1
want_count "$c" "$out" Ingress 0
want_count "$c" "$out" DaemonSet 0
want_count "$c" "$out" Secret 0
has "$c" "$out" 'name: ovp-omniviewplus-hub'
has "$c" "$out" 'replicas: 1'
has "$c" "$out" 'image: "ghcr.io/tsix2019/omniviewplus-hub:latest"'
has "$c" "$out" 'containerPort: 4399'
has "$c" "$out" 'path: /healthz'
has "$c" "$out" 'runAsNonRoot: true'
has "$c" "$out" 'runAsUser: 10001'
has "$c" "$out" 'fsGroup: 10001'
has "$c" "$out" 'readOnlyRootFilesystem: true'
has "$c" "$out" 'allowPrivilegeEscalation: false'
has "$c" "$out" 'enableServiceLinks: false'
has "$c" "$out" 'mountPath: /data'
has "$c" "$out" 'volumeClaimTemplates:'
has "$c" "$out" 'storage: "5Gi"'
has "$c" "$out" 'app.kubernetes.io/component: hub'
hasnt "$c" "$out" 'OVP_PUBLIC_URL'
hasnt "$c" "$out" 'storageClassName'

c=ingress
out=$(render "$c" --set hub.ingress.enabled=true --set hub.ingress.host=mon.example.com \
  --set hub.ingress.className=nginx --set hub.ingress.tlsSecretName=mon-tls \
  --set hub.publicUrl=https://mon.example.com --set 'hub.trustedProxies=10.42.0.0/16')
conform "$c" "$out"
want_count "$c" "$out" Ingress 1
has "$c" "$out" 'ingressClassName: "nginx"'
has "$c" "$out" 'host: "mon.example.com"'
has "$c" "$out" 'secretName: "mon-tls"'
has "$c" "$out" 'name: OVP_PUBLIC_URL'
has "$c" "$out" 'value: "https://mon.example.com"'
has "$c" "$out" 'name: OVP_TRUSTED_PROXIES'
has "$c" "$out" 'value: "10.42.0.0/16"'

c=ephemeral
out=$(render "$c" --set hub.persistence.enabled=false)
conform "$c" "$out"
hasnt "$c" "$out" 'volumeClaimTemplates:'
hasnt "$c" "$out" 'persistentVolumeClaim:'

c=existing-claim
out=$(render "$c" --set hub.persistence.existingClaim=ovp-data --set hub.persistence.storageClass=fast)
conform "$c" "$out"
has "$c" "$out" 'claimName: "ovp-data"'
hasnt "$c" "$out" 'volumeClaimTemplates:'

c=storage-class
out=$(render "$c" --set hub.persistence.storageClass=fast --set hub.persistence.size=20Gi \
  --set hub.envFromSecret=ovp-hub-env --set hub.image.tag=0.5.0)
conform "$c" "$out"
has "$c" "$out" 'storageClassName: "fast"'
has "$c" "$out" 'storage: "20Gi"'
has "$c" "$out" 'name: "ovp-hub-env"'
has "$c" "$out" 'image: "ghcr.io/tsix2019/omniviewplus-hub:0.5.0"'

# Decision P3-r: no user info in hub addresses. The error does not echo it.
refuse public-url-userinfo 'hub.publicUrl must not contain a user name or password' \
  --set 'hub.publicUrl=https://admin:secret@mon.example.com'
refuse public-url-user 'hub.publicUrl must not contain a user name or password' \
  --set 'hub.publicUrl=admin@mon.example.com'
if err=$(helm template ovp "$CHART" --kube-version "$KUBE_VERSION" --set 'hub.publicUrl=https://admin:s3cr3t@mon.example.com' 2>&1); then
  fail "public-url-userinfo: rendering must fail"
fi
hasnt public-url-userinfo "$err" 's3cr3t'

c=packaged
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
helm package "$CHART" --version 1.2.3 --app-version 1.2.3 --destination "$tmp" >/dev/null
[[ -f "$tmp/omniviewplus-1.2.3.tgz" ]] || fail "$c: helm package did not write omniviewplus-1.2.3.tgz"
out=$(helm template ovp "$tmp/omniviewplus-1.2.3.tgz" --namespace monitoring --kube-version "$KUBE_VERSION") || fail "$c: helm template failed"
conform "$c" "$out"
has "$c" "$out" 'image: "ghcr.io/tsix2019/omniviewplus-hub:1.2.3"'
has "$c" "$out" 'helm.sh/chart: omniviewplus-1.2.3'
# The test values in ci/ are not part of the package.
if tar -tzf "$tmp/omniviewplus-1.2.3.tgz" | grep -q '/ci/'; then
  fail "$c: the package contains ci/"
fi

# --- agent cases ---

c=agent
out=$(render "$c" --set agent.enabled=true --set agent.enrollToken=ovp_enr_test)
conform "$c" "$out"
want_count "$c" "$out" DaemonSet 1
want_count "$c" "$out" Secret 1
want_count "$c" "$out" StatefulSet 1
has "$c" "$out" 'name: ovp-omniviewplus-agent'
has "$c" "$out" 'image: "ghcr.io/tsix2019/omniviewplus-agent:latest"'
has "$c" "$out" 'hostNetwork: true'
has "$c" "$out" 'hostPID: true'
has "$c" "$out" 'dnsPolicy: ClusterFirstWithHostNet'
has "$c" "$out" 'value: "http://ovp-omniviewplus-hub.monitoring.svc:4399"'
has "$c" "$out" 'name: OVP_ENROLL_TOKEN'
has "$c" "$out" 'key: "enroll-token"'
has "$c" "$out" '"enroll-token": "ovp_enr_test"'
# No hash of the token in the pod spec.
hasnt "$c" "$out" 'checksum/'
hasnt "$c" "$out" 'sha256'
has "$c" "$out" 'mountPath: /host/root'
has "$c" "$out" 'mountPropagation: HostToContainer'
# Decision P3-n: a state directory of its own, not the native agent's.
has "$c" "$out" 'path: "/var/lib/ovp-agent-k8s"'
if grep -qE '^ *path: "?/var/lib/ovp-agent"?$' <<<"$out"; then
  fail "$c: the native agent's state directory /var/lib/ovp-agent is a hostPath"
fi
has "$c" "$out" 'type: DirectoryOrCreate'
has "$c" "$out" 'name: HOST_PROC'
has "$c" "$out" 'name: HOST_ROOT'
has "$c" "$out" 'value: "/host/root"'
has "$c" "$out" 'app.kubernetes.io/component: agent'
# The three host mounts are read-only; only the state directory is writable.
[[ "$(grep -c 'readOnly: true' <<<"$out")" -eq 3 ]] || fail "$c: want exactly 3 read-only mounts"
hasnt "$c" "$out" 'privileged: true'
# Only the init container that hands the state directory to user 10001 runs
# as root, with CHOWN as its only capability.
[[ "$(grep -c 'runAsUser: 0' <<<"$out")" -eq 1 ]] || fail "$c: want exactly one container running as root"
has "$c" "$out" '- CHOWN'
hasnt "$c" "$out" 'FOWNER'

c=agent-existing-secret
out=$(render "$c" -f "$CHART/ci/agent-values.yaml")
conform "$c" "$out"
want_count "$c" "$out" DaemonSet 1
want_count "$c" "$out" Secret 0
has "$c" "$out" 'name: "ovp-enroll"'
has "$c" "$out" 'operator: Exists'
has "$c" "$out" 'kubernetes.io/os: linux'
has "$c" "$out" 'memory: 64Mi'

c=agent-only
out=$(render "$c" --set hub.enabled=false --set agent.enabled=true \
  --set agent.hubUrl=https://mon.example.com --set agent.existingSecret=ovp-enroll \
  --set agent.secretKey=token --set agent.state.hostPath=)
conform "$c" "$out"
want_count "$c" "$out" StatefulSet 0
want_count "$c" "$out" Service 0
want_count "$c" "$out" DaemonSet 1
has "$c" "$out" 'value: "https://mon.example.com"'
has "$c" "$out" 'key: "token"'
hasnt "$c" "$out" 'initContainers:'
hasnt "$c" "$out" 'DirectoryOrCreate'

refuse agent-no-token 'agent.enabled needs an enrollment token' --set agent.enabled=true
refuse agent-no-hub 'agent.hubUrl is required when hub.enabled is false' \
  --set hub.enabled=false --set agent.enabled=true --set agent.existingSecret=ovp-enroll
# The state directory is the chart's own: the init container chowns it as root.
for p in /var/lib / /etc /var/lib/ovp-agent /var/lib/ovp-agent-k8s/../.. /var/lib/ovp-agent-k8s/a/b relative/path; do
  refuse "agent-state-$p" 'agent.state.hostPath must be /var/lib/ovp-agent-k8s' \
    --set agent.enabled=true --set agent.existingSecret=s --set "agent.state.hostPath=$p"
done
out=$(render agent-state-subdir --set agent.enabled=true --set agent.existingSecret=s --set agent.state.hostPath=/var/lib/ovp-agent-k8s/cluster-a)
has agent-state-subdir "$out" 'path: "/var/lib/ovp-agent-k8s/cluster-a"'
# A newline in a value must not add keys (pre-flight review I2).
inject=$(mktemp)
printf '%s\n' 'agent:' '  enabled: true' '  existingSecret: s' '  state:' \
  '    hostPath: "/var/lib/ovp-agent-k8s/x\n            type: DirectoryOrCreate\n      hostIPC: true\n      shareProcessNamespace: true"' >"$inject"
refuse agent-state-injection 'agent.state.hostPath must be /var/lib/ovp-agent-k8s' -f "$inject"
printf '%s\n' 'hub:' '  ingress:' '    enabled: true' '    tlsSecretName: "t\n      hostIPC: true"' >"$inject"
refuse ingress-injection 'hub.ingress.tlsSecretName must be the name of a Secret' -f "$inject"
rm -f "$inject"
# Secrets as literal extraEnv values, and weakened confinement.
refuse hub-env-secret 'hub.extraEnv: OVP_MASTER_KEY holds a secret' \
  --set 'hub.extraEnv[0].name=OVP_MASTER_KEY' --set 'hub.extraEnv[0].value=x'
refuse agent-env-secret 'agent.extraEnv: OVP_TOKEN holds a secret' \
  --set agent.enabled=true --set agent.existingSecret=s --set 'agent.extraEnv[0].name=OVP_TOKEN' --set 'agent.extraEnv[0].value=x'
out=$(render hub-env-from-secret --set 'hub.extraEnv[0].name=OVP_MASTER_KEY' \
  --set 'hub.extraEnv[0].valueFrom.secretKeyRef.name=k' --set 'hub.extraEnv[0].valueFrom.secretKeyRef.key=k')
conform hub-env-from-secret "$out"
refuse agent-apparmor 'agent.podAnnotations must not set AppArmor or seccomp profiles' \
  --set agent.enabled=true --set agent.existingSecret=s \
  --set 'agent.podAnnotations.container\.apparmor\.security\.beta\.kubernetes\.io/agent=unconfined'
refuse hub-seccomp 'hub.podAnnotations must not set AppArmor or seccomp profiles' \
  --set 'hub.podAnnotations.seccomp\.security\.alpha\.kubernetes\.io/pod=unconfined'
# extraEnv can't override what the chart sets (here: around the P3-r check).
refuse agent-env-owned 'agent.extraEnv: OVP_HUB is set by the chart or the image' \
  --set agent.enabled=true --set agent.existingSecret=s --set 'agent.extraEnv[0].name=OVP_HUB' --set 'agent.extraEnv[0].value=https://u:p@h'
# Images pinned by digest.
digest=sha256:$(printf '0123456789abcdef%.0s' 1 2 3 4)
out=$(render digest --set "hub.image.digest=$digest" --set "agent.image.digest=$digest" --set agent.enabled=true --set agent.existingSecret=s)
conform digest "$out"
has digest "$out" "image: \"ghcr.io/tsix2019/omniviewplus-hub@$digest\""
has digest "$out" "image: \"ghcr.io/tsix2019/omniviewplus-agent@$digest\""
refuse digest-bad 'hub.image.digest must be a digest' --set hub.image.digest=sha256:abc
refuse agent-hub-userinfo 'agent.hubUrl must not contain a user name or password' \
  --set agent.enabled=true --set agent.existingSecret=ovp-enroll --set 'agent.hubUrl=https://u:p@mon.example.com'

echo "helm-test: OK"
