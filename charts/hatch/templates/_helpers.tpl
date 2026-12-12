{{- define "hatch.labels" -}}
app.kubernetes.io/name: hatch
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version }}
{{- end }}

{{- define "hatch.gatewaySelector" -}}
app.kubernetes.io/name: hatch
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: gateway
{{- end }}

{{- define "hatch.runtimeClassName" -}}
{{- $name := .Values.isolation.runtimeClassName | default "" -}}
{{- if and (not $name) (not .Values.isolation.allowRunc) -}}
{{- fail "isolation.runtimeClassName is empty, so workspaces would share the node's kernel under runc. Set it to a VM RuntimeClass such as kata, or set isolation.allowRunc=true to accept runc." -}}
{{- end -}}
{{- if and $name (not (regexMatch "^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$" $name)) -}}
{{- fail (printf "isolation.runtimeClassName %q is not a RuntimeClass name: use lowercase letters, digits, '-' and '.'." $name) -}}
{{- end -}}
{{- $name -}}
{{- end }}

{{- define "hatch.apiSelector" -}}
app.kubernetes.io/name: hatch
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: api
{{- end }}

{{- define "hatch.apiSettings" -}}
images:
  allowed: {{ required "images.allowed must list at least one image" .Values.images.allowed | toJson }}
  buildBase: {{ .Values.images.buildBase | quote }}
  buildRepository: {{ .Values.images.buildRepository | quote }}
  pushSecret: {{ (and .Values.images.buildRepository (required "images.pushSecret must name a Secret that can push to images.buildRepository" .Values.images.pushSecret)) | default "" | quote }}
builds:
  wait: {{ .Values.builds.wait | quote }}
  insecureRegistry: {{ .Values.builds.insecureRegistry }}
sizes: {{ .Values.workspaces.sizes | toJson }}
defaultSize: {{ .Values.workspaces.defaultSize | quote }}
disk: {{ .Values.workspaces.disk | quote }}
requestTTL: {{ .Values.workspaces.requestTTL | quote }}
maxRequestTTL: {{ .Values.workspaces.maxRequestTTL | quote }}
gateway:
  host: {{ .Values.api.sshHost | default (printf "hatch-gateway.%s.svc.cluster.local" .Release.Namespace) | quote }}
  port: {{ .Values.api.sshPort | default .Values.gateway.service.port }}
workspaceGateway:
  host: {{ printf "hatch-gateway.%s.svc.cluster.local" .Release.Namespace | quote }}
  port: {{ .Values.gateway.service.port }}
runtimeClassName: {{ include "hatch.runtimeClassName" . | quote }}
{{- end }}

{{- define "hatch.idlerSelector" -}}
app.kubernetes.io/name: hatch
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: idler
{{- end }}

{{- define "hatch.mcpURL" -}}
{{- $http := .Values.api.http -}}
{{- if $http.url -}}
{{- $http.url -}}
{{- else if and $http.ingress.enabled $http.ingress.host -}}
{{- printf "https://%s/mcp" $http.ingress.host -}}
{{- else -}}
{{- fail "api.http.enabled needs api.http.ingress.host, or api.http.url when the chart makes no Ingress" -}}
{{- end -}}
{{- end }}

{{- define "hatch.telemetryEnv" -}}
- name: HATCH_LOG_FORMAT
  value: {{ .Values.logging.format | quote }}
- name: HATCH_LOG_LEVEL
  value: {{ .Values.logging.level | quote }}
- name: HATCH_METRICS_LISTEN
  value: {{ printf ":%v" .Values.metrics.port | quote }}
{{- end }}

{{- define "hatch.probes" -}}
livenessProbe:
  httpGet:
    path: /healthz
    port: metrics
  periodSeconds: 20
  failureThreshold: 3
readinessProbe:
  httpGet:
    path: /readyz
    port: metrics
  periodSeconds: 10
{{- end }}
