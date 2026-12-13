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
app.kubernetes.io/name: {{ include "omniviewplus.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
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
{{- include "omniviewplus.noUserInfo" (list "agent.hubUrl" .Values.agent.hubUrl) }}
{{- .Values.agent.hubUrl }}
{{- else if .Values.hub.enabled }}
{{- printf "http://%s-hub.%s.svc:%d" (include "omniviewplus.fullname" .) .Release.Namespace (int .Values.hub.service.port) }}
{{- else }}
{{- fail "agent.hubUrl is required when hub.enabled is false" }}
{{- end }}
{{- end }}
