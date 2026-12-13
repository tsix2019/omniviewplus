{{/*
Chart name, optionally overridden.
*/}}
{{- define "omniviewplus.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 55 | trimSuffix "-" }}
{{- end }}

{{/*
Base name of every resource. Cut to 55 characters so that the "-hub" and
"-agent" suffixes still fit into the 63 characters Kubernetes allows.
*/}}
{{- define "omniviewplus.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 55 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 55 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 55 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Labels that select the pods of this release. Callers add the component label.
*/}}
{{- define "omniviewplus.selectorLabels" -}}
app.kubernetes.io/name: {{ include "omniviewplus.name" . | quote }}
app.kubernetes.io/instance: {{ .Release.Name | quote }}
{{- end }}

{{/*
Labels of every resource.
*/}}
{{- define "omniviewplus.labels" -}}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{ include "omniviewplus.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Fails when a hub address carries user info ("user@", "user:pass@"), decision
P3-r: the hub and the agent authenticate with tokens, and an address in a pod
spec can be read by everyone who can read the pod. The rule is the agent's
(agent/config hubHasUserInfo): an "@" between "scheme://" and the first "/",
"?" or "#". The error names the setting, never its value.
Call with: list "<setting name>" <address>
*/}}
{{- define "omniviewplus.noUserInfo" -}}
{{- if regexMatch "^(.*?://)?[^/?#]*@" (index . 1) }}
{{- fail (printf "%s must not contain a user name or password (user@ or user:password@): OmniViewPlus authenticates with tokens, and the address is readable in the pod spec" (index . 0)) }}
{{- end }}
{{- end }}

{{/*
Name of the Secret that holds the agent's enrollment token.
*/}}
{{- define "omniviewplus.agent.secretName" -}}
{{- .Values.agent.existingSecret | default (printf "%s-agent" (include "omniviewplus.fullname" .)) }}
{{- end }}

{{/*
Hub address the agent connects to.
*/}}
{{- define "omniviewplus.agent.hubUrl" -}}
{{- if .Values.agent.hubUrl }}
{{- .Values.agent.hubUrl }}
{{- else if .Values.hub.enabled }}
{{- printf "http://%s-hub.%s.svc:%d" (include "omniviewplus.fullname" .) .Release.Namespace (int .Values.hub.service.port) }}
{{- else }}
{{- fail "agent.hubUrl is required when hub.enabled is false" }}
{{- end }}
{{- end }}

{{/*
match NAME VALUE REGEX WHAT: fails unless VALUE matches REGEX. The error
names the setting and what it must be, never the value.
Call with: list "<setting>" <value> "<regex>" "<what it must be>"
*/}}
{{- define "omniviewplus.match" -}}
{{- if not (regexMatch (index . 2) (toString (index . 1))) }}
{{- fail (printf "%s must be %s" (index . 0) (index . 3)) }}
{{- end }}
{{- end }}

{{/*
Checks every value that ends up in a manifest as a string, so that no value
can add YAML keys (a newline and an indented "hostIPC: true") or point a
root step at a system directory. Rendered once by templates/validate.yaml,
whatever is enabled. Values are also quoted where they are used.
*/}}
{{- define "omniviewplus.validate" -}}
{{- $dns := "^[a-z0-9]([-a-z0-9]*[a-z0-9])?$" }}
{{- $dnsSub := "^[a-z0-9]([-a-z0-9.]{0,251}[a-z0-9])?$" }}
{{- $repo := "^[a-z0-9]+([._-][a-z0-9]+)*(:[0-9]{1,5})?(/[a-z0-9]+([._-][a-z0-9]+)*)*$" }}
{{- $tag := "^[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$" }}
{{- $url := "^https?://[^\\s\"'`\\\\<>{}|^]+$" }}
{{- with .Values.nameOverride }}{{ include "omniviewplus.match" (list "nameOverride" . $dns "a DNS label (a-z, 0-9, -)") }}{{ end }}
{{- with .Values.fullnameOverride }}{{ include "omniviewplus.match" (list "fullnameOverride" . $dns "a DNS label (a-z, 0-9, -)") }}{{ end }}
{{- range $c := list "hub" "agent" }}
{{- $v := index $.Values $c }}
{{- include "omniviewplus.match" (list (printf "%s.image.repository" $c) $v.image.repository $repo "an image repository such as ghcr.io/tsix2019/omniviewplus-hub") }}
{{- with $v.image.tag }}{{ include "omniviewplus.match" (list (printf "%s.image.tag" $c) . $tag "an image tag") }}{{ end }}
{{- with $v.image.digest }}{{ include "omniviewplus.match" (list (printf "%s.image.digest" $c) . "^sha256:[a-f0-9]{64}$" "a digest such as sha256:<64 hex digits>") }}{{ end }}
{{- include "omniviewplus.match" (list (printf "%s.image.pullPolicy" $c) $v.image.pullPolicy "^(Always|IfNotPresent|Never)$" "Always, IfNotPresent or Never") }}
{{- include "omniviewplus.checkEnv" (list (printf "%s.extraEnv" $c) $v.extraEnv) }}
{{- range $k, $_ := $v.podAnnotations }}
{{- if regexMatch "(?i)apparmor|seccomp" $k }}
{{- fail (printf "%s.podAnnotations must not set AppArmor or seccomp profiles: the chart's pods keep the runtime's defaults" $c) }}
{{- end }}
{{- end }}
{{- end }}
{{- with .Values.hub.publicUrl }}
{{- include "omniviewplus.noUserInfo" (list "hub.publicUrl" .) }}
{{- include "omniviewplus.match" (list "hub.publicUrl" . $url "an http(s) URL such as https://mon.example.com") }}
{{- end }}
{{- include "omniviewplus.match" (list "hub.trustedProxies" .Values.hub.trustedProxies "^[0-9A-Fa-f.:/, ]*$" "a comma-separated list of CIDRs") }}
{{- with .Values.hub.envFromSecret }}{{ include "omniviewplus.match" (list "hub.envFromSecret" . $dnsSub "the name of a Secret") }}{{ end }}
{{- include "omniviewplus.match" (list "hub.service.type" .Values.hub.service.type "^(ClusterIP|NodePort|LoadBalancer)$" "ClusterIP, NodePort or LoadBalancer") }}
{{- include "omniviewplus.match" (list "hub.service.port" .Values.hub.service.port "^[1-9][0-9]{0,4}$" "a port number") }}
{{- with .Values.hub.ingress.className }}{{ include "omniviewplus.match" (list "hub.ingress.className" . $dnsSub "the name of an IngressClass") }}{{ end }}
{{- include "omniviewplus.match" (list "hub.ingress.host" .Values.hub.ingress.host "^[A-Za-z0-9*]([-A-Za-z0-9.]*[A-Za-z0-9])?$" "a host name such as mon.example.com") }}
{{- include "omniviewplus.match" (list "hub.ingress.path" .Values.hub.ingress.path "^/[-A-Za-z0-9._~/%]*$" "a path starting with /") }}
{{- include "omniviewplus.match" (list "hub.ingress.pathType" .Values.hub.ingress.pathType "^(Prefix|Exact|ImplementationSpecific)$" "Prefix, Exact or ImplementationSpecific") }}
{{- with .Values.hub.ingress.tlsSecretName }}{{ include "omniviewplus.match" (list "hub.ingress.tlsSecretName" . $dnsSub "the name of a Secret") }}{{ end }}
{{- with .Values.hub.persistence.storageClass }}{{ include "omniviewplus.match" (list "hub.persistence.storageClass" . $dnsSub "the name of a StorageClass") }}{{ end }}
{{- include "omniviewplus.match" (list "hub.persistence.size" .Values.hub.persistence.size "^[0-9]+(\\.[0-9]+)?(Ki|Mi|Gi|Ti|Pi|Ei|k|M|G|T|P|E)?$" "a size such as 5Gi") }}
{{- range .Values.hub.persistence.accessModes }}{{ include "omniviewplus.match" (list "hub.persistence.accessModes" . "^(ReadWriteOnce|ReadOnlyMany|ReadWriteMany|ReadWriteOncePod)$" "a list of access modes") }}{{ end }}
{{- with .Values.hub.persistence.existingClaim }}{{ include "omniviewplus.match" (list "hub.persistence.existingClaim" . $dnsSub "the name of a PersistentVolumeClaim") }}{{ end }}
{{- with .Values.agent.hubUrl }}
{{- include "omniviewplus.noUserInfo" (list "agent.hubUrl" .) }}
{{- include "omniviewplus.match" (list "agent.hubUrl" . $url "an http(s) URL such as https://mon.example.com") }}
{{- end }}
{{- with .Values.agent.existingSecret }}{{ include "omniviewplus.match" (list "agent.existingSecret" . $dnsSub "the name of a Secret") }}{{ end }}
{{- include "omniviewplus.match" (list "agent.secretKey" .Values.agent.secretKey "^[-._A-Za-z0-9]+$" "a Secret key (A-Z, a-z, 0-9, -, _, .)") }}
{{- with include "omniviewplus.agent.enrollToken" . }}{{ include "omniviewplus.match" (list "agent.enrollToken" . "^[A-Za-z0-9_-]+$" "an enrollment token (ovp_enr_...)") }}{{ end }}
{{- /*
The state directory is the hostPath that the init container chmods and
chowns as root on every node, so only a directory of the chart's own is
allowed: /var/lib/ovp-agent-k8s or one directory below it. Never /, /var/lib,
/etc or the native agent's /var/lib/ovp-agent (decision P3-n).
*/}}
{{- with .Values.agent.state.hostPath }}
{{- include "omniviewplus.match" (list "agent.state.hostPath" . "^/var/lib/ovp-agent-k8s(/[A-Za-z0-9][A-Za-z0-9._-]*)?$" "/var/lib/ovp-agent-k8s or a directory directly below it (or empty for an emptyDir)") }}
{{- end }}
{{- end }}

{{/*
checkEnv NAME LIST: extraEnv entries need a valid name and must not set a
variable the chart or the image sets itself (OVP_HUB, the token, HOST_*, the
install type, the data and state directories, the listen address): those
are fixed or have their own setting, which is checked. A variable that
carries a secret must come from a Secret (valueFrom), not a literal value
anyone who can read pods can see. The secret rule is packaging/nas's
(isSecretVar): the listed names, or TOKEN, SECRET, PASSWORD, PASSWD or
PRIVATE in the name unless it ends in _FILE (a path, like OVP_TLS_KEY).
Call with: list "<setting>" <list>
*/}}
{{- define "omniviewplus.checkEnv" -}}
{{- $name := index . 0 }}
{{- $owned := list "OVP_HUB" "OVP_ENROLL_TOKEN" "OVP_PUBLIC_URL" "OVP_TRUSTED_PROXIES" "OVP_INSTALL_TYPE" "OVP_STATE_DIR" "OVP_DATA_DIR" "OVP_LISTEN" }}
{{- $secrets := list "OVP_TOKEN" "OVP_ENROLL_TOKEN" "OVP_MASTER_KEY" "OVP_BACKUP_S3_ACCESS_KEY" "OVP_BACKUP_S3_SECRET_KEY" }}
{{- range (index . 1) }}
{{- if not (and (kindIs "map" .) (regexMatch "^[A-Za-z_][A-Za-z0-9_]*$" (toString .name))) }}
{{- fail (printf "%s: every entry needs a name made of A-Z, a-z, 0-9 and _" $name) }}
{{- end }}
{{- if or (has (upper .name) $owned) (hasPrefix "HOST_" (upper .name)) }}
{{- fail (printf "%s: %s is set by the chart or the image; use its own setting instead of extraEnv" $name .name) }}
{{- end }}
{{- $secret := or (has .name $secrets) (and (regexMatch "TOKEN|SECRET|PASSWORD|PASSWD|PRIVATE" .name) (not (hasSuffix "_FILE" .name))) }}
{{- if and (hasKey . "value") $secret }}
{{- fail (printf "%s: %s holds a secret; take it from a Secret with valueFrom.secretKeyRef (or hub.envFromSecret), not a literal value" $name .name) }}
{{- end }}
{{- end }}
{{- end }}

{{/*
image IMAGE APPVERSION: repository@digest when image.digest is set, else
repository:tag, the tag defaulting to the chart's appVersion.
*/}}
{{- define "omniviewplus.image" -}}
{{- $i := index . 0 }}
{{- if $i.digest }}
{{- printf "%s@%s" $i.repository $i.digest }}
{{- else }}
{{- printf "%s:%s" $i.repository ($i.tag | default (index . 1)) }}
{{- end }}
{{- end }}

{{/*
The enrollment token without one trailing newline, so that
--set-file agent.enrollToken=<file> works with a file that ends in one.
*/}}
{{- define "omniviewplus.agent.enrollToken" -}}
{{- .Values.agent.enrollToken | toString | trimSuffix "\n" }}
{{- end }}
