{{- define "hatch.labels" -}}
app.kubernetes.io/name: hatch
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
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

{{- define "hatch.gpu" -}}
{{- $default := include "hatch.runtimeClassName" . -}}
{{- $vm := .Values.isolation.gpuRuntimeClassNames | default list -}}
{{- $runc := .Values.isolation.runcGPURuntimeClassNames | default list -}}
{{- if and $runc (not .Values.isolation.allowRuncGPU) -}}
{{- fail (printf "isolation.runcGPURuntimeClassNames lists %s, so GPU workspaces would share the node's kernel and NVIDIA driver under runc. Move VM classes such as kata-qemu-nvidia-gpu to isolation.gpuRuntimeClassNames, or set isolation.allowRuncGPU=true to accept runc for GPU sizes." (join ", " $runc)) -}}
{{- end -}}
{{- range concat $vm $runc -}}
{{- if not (regexMatch "^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$" .) -}}
{{- fail (printf "GPU RuntimeClass %q is not a RuntimeClass name: use lowercase letters, digits, '-' and '.'." .) -}}
{{- end -}}
{{- if eq . $default -}}
{{- fail (printf "GPU RuntimeClass %q is isolation.runtimeClassName too. Admission allows a GPU RuntimeClass only for pods that request a GPU, so give GPU sizes a RuntimeClass of their own." .) -}}
{{- end -}}
{{- end -}}
{{- if and (concat $vm $runc) (not .Values.workspaces.gpuResource) -}}
{{- fail "workspaces.gpuResource is empty: name the GPU's extended resource, such as nvidia.com/gpu, for the GPU RuntimeClasses to check." -}}
{{- end -}}
{{- dict "resource" (.Values.workspaces.gpuResource | default "") "runtimeClassNames" $vm "runcRuntimeClassNames" $runc | toJson -}}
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
gpu: {{ include "hatch.gpu" . }}
logins:
  enabled: {{ .Values.logins.enabled }}
  storageClassName: {{ (and .Values.logins.enabled (required "logins.storageClassName must name a StorageClass that provisions ReadWriteMany volumes, such as Longhorn's with NFS, when logins.enabled is true" .Values.logins.storageClassName)) | default "" | quote }}
  size: {{ .Values.logins.size | quote }}
computersFromWorkspaces: {{ .Values.api.computersFromWorkspaces }}
operators: {{ .Values.api.operators | default list | toJson }}
{{- if and .Values.api.ci.rules (not (and .Values.api.http.enabled .Values.api.web.enabled)) }}
{{- fail "api.ci.rules needs api.http.enabled and api.web.enabled: CI jobs call the web API's workspace routes." }}
{{- end }}
checkpoints:
  snapshotClass: {{ .Values.workspaces.checkpoints.snapshotClassName | quote }}
  maxPerUser: {{ .Values.workspaces.checkpoints.maxPerUser }}
previews:
  domain: {{ include "hatch.previewDomain" . | quote }}
ci:
  rules: {{ .Values.api.ci.rules | default list | toJson }}
{{- if .Values.egress.enabled }}
egress:
  enabled: true
  default: {{ .Values.egress.default | default list | toJson }}
  ceiling: {{ .Values.egress.ceiling | default list | toJson }}
  port: {{ include "hatch.egressPort" . }}
{{- end }}
{{- end }}

{{- define "hatch.idlerSelector" -}}
app.kubernetes.io/name: hatch
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: idler
{{- end }}

{{- define "hatch.previewDomain" -}}
{{- $previews := .Values.api.web.previews -}}
{{- if $previews.domain -}}
{{- $url := urlParse (include "hatch.mcpURL" .) -}}
{{- $app := regexReplaceAll ":[0-9]+$" $url.host "" -}}
{{- if not .Values.api.web.enabled -}}
{{- fail "api.web.previews.domain needs api.web.enabled: the web app signs visitors in to previews." -}}
{{- end -}}
{{- if hasSuffix (printf ".%s" $previews.domain) $app -}}
{{- fail (printf "api.web.previews.domain %q holds the web app's host %q, so the app itself would be taken for a preview. Use a domain of its own, such as preview.example.com beside hatch.example.com." $previews.domain $app) -}}
{{- end -}}
{{- if or (eq $previews.domain $app) (hasSuffix (printf ".%s" $app) $previews.domain) -}}
{{- fail (printf "api.web.previews.domain %q is under the web app's host %q, so a preview could set the app's cookies. Use a domain of its own, such as preview.example.com beside hatch.example.com." $previews.domain $app) -}}
{{- end -}}
{{- $previews.domain -}}
{{- end -}}
{{- end }}

{{- define "hatch.prePullSelector" -}}
app.kubernetes.io/name: hatch
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: pre-pull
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

{{- define "hatch.modelEndpointEgress" -}}
{{- range $i, $e := .Values.isolation.modelEndpoints | default list }}
{{- $at := printf "isolation.modelEndpoints[%d]" $i }}
{{- if not $e.ports }}
{{- fail (printf "%s has no ports. List the model server's TCP ports, such as [8000], so workspaces reach only those." $at) }}
{{- end }}
{{- range $e.ports }}
{{- if not (and (regexMatch "^[0-9]+$" (toString .)) (ge (int .) 1) (le (int .) 65535)) }}
{{- fail (printf "%s.ports holds %v, which is not a TCP port from 1 to 65535." $at .) }}
{{- end }}
{{- end }}
{{- if eq (and $e.cidr true) (and $e.namespace true) }}
{{- fail (printf "%s needs exactly one of cidr (a model server outside the cluster) or namespace with podLabels (one inside it)." $at) }}
{{- end }}
{{- if and $e.cidr (not (regexMatch "^([0-9]{1,3}\\.){3}[0-9]{1,3}/([0-9]|[12][0-9]|3[0-2])$" $e.cidr)) }}
{{- fail (printf "%s.cidr %q is not an IPv4 CIDR such as 10.1.10.50/32." $at $e.cidr) }}
{{- end }}
{{- if and $e.namespace (not $e.podLabels) }}
{{- fail (printf "%s names namespace %q without podLabels. Give the model server pods' labels, so workspaces reach those pods and not the whole namespace." $at $e.namespace) }}
{{- end }}
- to:
    {{- if $e.cidr }}
    - ipBlock:
        cidr: {{ $e.cidr }}
    {{- else }}
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: {{ $e.namespace }}
      podSelector:
        matchLabels:
          {{- toYaml $e.podLabels | nindent 10 }}
    {{- end }}
  ports:
    {{- range $e.ports }}
    - protocol: TCP
      port: {{ int . }}
    {{- end }}
{{- end }}
{{- end }}

{{- /* "true" when the web app is on, after refusing settings it can't run with; empty when it is off. */}}
{{- define "hatch.web" -}}
{{- $web := .Values.api.web -}}
{{- if $web.enabled -}}
{{- if not .Values.api.http.enabled -}}
{{- fail "api.web.enabled needs api.http.enabled: the web app signs in with api.http's issuer and is served on its port and host" -}}
{{- end -}}
{{- if not $web.clientSecret.name -}}
{{- fail "api.web.enabled needs api.web.clientSecret.name: a Secret in the release namespace holding the OAuth client's secret under api.web.clientSecret.key" -}}
{{- end -}}
true
{{- end -}}
{{- end }}

{{- define "hatch.workspaceIngress" -}}
ingress:
  - from:
      - podSelector:
          matchLabels:
            {{- include "hatch.gatewaySelector" . | nindent 12 }}
    ports:
      - protocol: TCP
        port: 2222
  - from:
      - podSelector:
          matchLabels:
            {{- include "hatch.apiSelector" . | nindent 12 }}
    ports:
      - protocol: TCP
        port: 8223
      - protocol: TCP
        port: 8224
  {{- if .Values.idler.enabled }}
  - from:
      - podSelector:
          matchLabels:
            {{- include "hatch.idlerSelector" . | nindent 12 }}
    ports:
      - protocol: TCP
        port: 8222
  {{- end }}
{{- end }}

{{- define "hatch.egressSelector" -}}
app.kubernetes.io/name: hatch
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: egress
{{- end }}

{{- define "hatch.egressPort" -}}
3128
{{- end }}
