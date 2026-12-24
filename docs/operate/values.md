# Values reference

These are every value in [charts/hatch/values.yaml](https://github.com/Harville-Labs/hatch/blob/main/charts/hatch/values.yaml). Set them with `-f values.yaml` or `--set`.

## Gateway

| Value | Default | Meaning |
|---|---|---|
| `gateway.image.repository` | `ghcr.io/harville-labs/hatch/gateway` | Gateway image. The idler runs from the same image. |
| `gateway.image.tag` | the chart's `appVersion`, `latest` | Gateway and idler image tag. |
| `gateway.image.pullPolicy` | `IfNotPresent` | Gateway and idler image pull policy. |
| `gateway.service.type` | `ClusterIP` | Service type. Set `LoadBalancer` to reach the gateway from outside the cluster. |
| `gateway.service.port` | `22` | Service port. |
| `gateway.resources` | requests 50m CPU and 64Mi, limit 256Mi | Gateway container resources. There is no CPU limit, so a burst of logins isn't throttled. |

## hatch API

| Value | Default | Meaning |
|---|---|---|
| `api.image.repository` | `ghcr.io/harville-labs/hatch/api` | hatch API image. |
| `api.image.tag` | the chart's `appVersion`, `latest` | hatch API image tag. |
| `api.image.pullPolicy` | `IfNotPresent` | hatch API image pull policy. |
| `api.resources` | requests 50m CPU and 64Mi, limit 256Mi | hatch API container resources. |
| `api.sshHost` | `hatch-gateway.<namespace>.svc.cluster.local` | Host in the `ssh` commands and `~/.ssh/config` entries the MCP server reports. Set it to how clients reach the gateway. |
| `api.sshPort` | `gateway.service.port` | Port in the same commands and entries. |
| `api.operators` | `[]` | User names who may see every User and workspace in the web app's **Operator** page and through `/api/admin`, and sleep, wake or delete any workspace. Each must be a User's name. See [Operators](web.md#operators). |
| `api.computersFromWorkspaces` | `false` | Lets an MCP session from inside a workspace call `connect_computer` and `disconnect_computer`, which add and remove its owner's SSH keys. Off, code in one workspace can't give itself or anyone a key to the others. |

## MCP over HTTPS

See [MCP over HTTPS](mcp-https.md) for the setup.

| Value | Default | Meaning |
|---|---|---|
| `api.http.enabled` | `false` | Serve MCP over Streamable HTTP with OAuth. |
| `api.http.port` | `8080` | Container port of the HTTP server. Service `hatch-api` serves it on port 80 as `http`. |
| `api.http.issuer` | `""` | OpenID Connect issuer URL, exactly as the token's `iss` claim reads. Required with `enabled`. |
| `api.http.audience` | `""` | `aud` claim every token must carry, usually the OAuth client ID. Required with `enabled`. |
| `api.http.url` | `https://<ingress.host>/mcp` | Public URL of the MCP endpoint, the OAuth resource. Required when the chart makes no Ingress. |
| `api.http.ingress.enabled` | `true` | Make Ingress `hatch-api` for `/mcp` and `/.well-known/oauth-protected-resource`, and `/` when `api.web.enabled` is on. |
| `api.http.ingress.className` | `""` | Ingress class, such as `traefik-public`. Empty uses the cluster's default class. |
| `api.http.ingress.host` | `""` | Public host name. Required with the Ingress. |
| `api.http.ingress.annotations` | `{}` | Annotations for the Ingress, such as a cert-manager issuer. |
| `api.http.ingress.tls.enabled` | `true` | Serve TLS for `host`. |
| `api.http.ingress.tls.secretName` | `""` | Secret with the certificate for `host`. Empty leaves it out, so the ingress controller serves its default certificate. |

## Web app

See [Web app](web.md) for the setup.

| Value | Default | Meaning |
|---|---|---|
| `api.web.enabled` | `false` | Serve the web app and its sign-in on the HTTPS endpoint's port and host. Needs `api.http.enabled`. With the chart's Ingress, adds path `/` to it. |
| `api.web.clientID` | `""` | OAuth client ID the web app signs in as. It must be a confidential client. Empty means `api.http.audience`. |
| `api.web.clientSecret.name` | `""` | Secret in the release namespace holding the client's secret, at least 32 bytes. The API also derives its cookie key from it. Required with `enabled`. |
| `api.web.clientSecret.key` | `client-secret` | Key in that Secret. |
| `api.web.previews.domain` | `""` | Domain under which each workspace port gets an address, such as `preview.example.com`. Empty turns previews off. It can't be the web app's host or under it. See [Previews](web.md#previews). |
| `api.web.previews.tls.secretName` | `""` | Secret with the wildcard certificate for `*.<domain>`. Empty leaves it out, so the ingress controller serves its default certificate. |

## CI jobs

See [CI jobs](../use/ci.md) for the setup.

| Value | Default | Meaning |
|---|---|---|
| `api.ci.rules` | `[]` | Trust rules for CI identity tokens, each with `issuer`, `claims` and `user`. A token acts as the `user` of the first rule whose `issuer` matches its `iss` exactly and whose `claims` its claims all hold. A token no rule matches is refused. Each rule must pin one of `repository`, `repository_id`, `repository_owner`, `repository_owner_id`, `project_path`, `project_id`, `namespace_path`, `namespace_id` or `sub`, and may not name `api.http.issuer`. Tokens must carry the origin of `api.http.url` as their audience. Needs `api.http.enabled` and `api.web.enabled`. |

## Images

| Value | Default | Meaning |
|---|---|---|
| `images.allowed` | `[ghcr.io/harville-labs/hatch/workspace]` | Images `create_workspace` and `update_workspace` accept. An entry with a tag or digest allows exactly that image. An entry without one allows any tag or digest of that repository. Must not be empty. |
| `images.buildRepository` | `""` | Repository `build_image` pushes to, such as `ghcr.io/example/hatch-workspaces`. Each User's builds go to `<buildRepository>/<user>`, and a workspace may run only its owner's builds from there, pinned by digest. Empty turns `build_image` off. |
| `images.pushSecret` | `""` | A `kubernetes.io/dockerconfigjson` Secret in the release namespace that can push to `images.buildRepository`. Required with it. Workspaces on a built image pull with it too. |
| `images.buildBase` | `ghcr.io/harville-labs/hatch/workspace` | The repository every `build_image` Dockerfile must build on. |

## Builds

| Value | Default | Meaning |
|---|---|---|
| `builds.wait` | `50s` | How long `build_image` and `build_status` wait before reporting a build as still running. Keep it under your MCP clients' tool call timeout. |
| `builds.insecureRegistry` | `false` | Reach the build registry over plain HTTP. For test registries only. |

## Workspaces

| Value | Default | Meaning |
|---|---|---|
| `workspaces.sizes` | `small`: 1 CPU, 2Gi, requests 500m CPU. `medium`: 2 CPU, 4Gi, requests 1 CPU. `large`: 4 CPU, 8Gi, requests 2 CPU. | Sizes an agent picks from. Each sets the workspace container's CPU and memory requests and limits: `cpu` and `memory` are the limits, and the optional `requests.cpu` and `requests.memory` default to them. The API refuses to start when a request is above its limit. A GPU size adds `gpu` and `runtimeClassName`. See [Sizes](#sizes). |
| `workspaces.defaultSize` | `small` | Size when an agent names none. |
| `workspaces.prePull.enabled` | `false` | Keep the workspace images on every node, so a workspace that starts on a node for the first time doesn't wait for a download of gigabytes. A DaemonSet pulls them again on each upgrade, and `helm upgrade --wait` may wait for that. |
| `workspaces.prePull.images` | `[workspace]` | Which to keep: `workspace`, `docker` and `desktop`. |
| `workspaces.prePull.nodeSelector` | `{}` | Labels of the nodes that run workspaces, when not all do. |
| `workspaces.checkpoints.snapshotClassName` | `""` | `VolumeSnapshotClass` that takes [checkpoints](../use/checkpoints.md#turn-them-on) of home volumes. Empty turns checkpoints off, and grants the API nothing on `VolumeSnapshot`. |
| `workspaces.checkpoints.maxPerUser` | `10` | Most checkpoints a User may keep. |
| `workspaces.gpuResource` | `nvidia.com/gpu` | Extended resource a GPU size requests: `nvidia.com/gpu` from NVIDIA's device plugin, `nvidia.com/pgpu` from its sandbox device plugin for Kata. See [GPU workspaces](gpu.md). |
| `workspaces.disk` | `10Gi` | Home volume size when an agent names none. |
| `workspaces.requestTTL` | `1h` | Lifetime of a `request_workspace` workspace when the agent names none. |
| `workspaces.maxRequestTTL` | `24h` | Longest lifetime an agent may ask `request_workspace` for. At least `requestTTL`. |

### Sizes

A size sets the workspace container's requests, which the scheduler reserves on a node, and its limits, the most it may use:

```yaml
workspaces:
  sizes:
    small: {cpu: "1", memory: 2Gi, requests: {cpu: 500m}}
```

This `small` workspace reserves 500m CPU and 2Gi memory and may use up to 1 CPU and 2Gi. Leave the memory request at the limit: a container using more memory than it requested is among the first evicted when its node runs short. A lower CPU request packs more workspaces on a node, which then share its CPU when several are busy.

Quota counts limits, not requests, so a User's quota is the most their workspaces may use at once. Whether they fit on the nodes depends on the requests: a workspace whose requests no node has room for stays `starting`. Keep the largest size's requests within one node's allocatable CPU and memory.

A GPU size also sets `gpu`, the number of `workspaces.gpuResource` it requests and is limited to, and `runtimeClassName`, one of the GPU RuntimeClasses below. See [GPU workspaces](gpu.md).

Sizes written before hatch set requests from them, as `{cpu, memory}`, still parse; their requests are now their limits. Before, every size requested the template's 250m CPU and 512Mi.

The MCP server builds every workspace from one template, [charts/hatch/files/workspace.yaml](https://github.com/Harville-Labs/hatch/blob/main/charts/hatch/files/workspace.yaml). To change what a workspace looks like beyond these values, edit that file in your clone.

## Logins

| Value | Default | Meaning |
|---|---|---|
| `logins.enabled` | `false` | Share each User's Claude Code login, and their linked [GitHub and GitLab](../use/github-gitlab.md) accounts, across their workspaces. The API makes PersistentVolumeClaim `hatch-login-<user>`, owned by the User, and each workspace binds `~/.claude/.credentials.json`, `~/.config/gh` and `~/.config/glab-cli` from it. A workspace gets it when it's created, or at its next start after an `update_workspace`. See [Shared logins](../use/logins.md). |
| `logins.storageClassName` | `""` | StorageClass for the claims. It must provision ReadWriteMany volumes, such as Longhorn's with NFS, because a User's workspaces run on any node. Required when `logins.enabled` is true: the chart refuses to render without it. |
| `logins.size` | `64Mi` | Size of each claim. A login file is a few KiB. |

## Isolation

| Value | Default | Meaning |
|---|---|---|
| `isolation.runtimeClassName` | `kata` | RuntimeClass every workspace pod without a GPU must use, and with `isolation.gpuRuntimeClassNames` the only one a privileged container may run under. Its handler must set `privileged_without_host_devices = true`. See [Prerequisites](prerequisites.md#a-vm-runtime). |
| `isolation.allowRunc` | `false` | Allow an empty `runtimeClassName`, so workspaces run under runc and share the node's kernel. For testing only. See [Isolation](isolation.md#testing-without-a-vm-runtime). |
| `isolation.gpuRuntimeClassNames` | `[]` | RuntimeClasses that pass a GPU through to a VM, such as `kata-qemu-nvidia-gpu`. A GPU size may name one. Admission allows them only for pods that request `workspaces.gpuResource`, and allows privileged containers under them. See [GPU workspaces](gpu.md). |
| `isolation.runcGPURuntimeClassNames` | `[]` | RuntimeClasses that give a GPU to a container on the node's kernel, such as `nvidia`. A GPU size may name one. Admission allows them only for pods that request a GPU, and refuses privileged containers under them. |
| `isolation.allowRuncGPU` | `false` | Allow `isolation.runcGPURuntimeClassNames`, so GPU workspaces share the node's kernel and NVIDIA driver. See [GPU workspaces](gpu.md#nvidia-container-runtime-under-runc). |
| `isolation.deniedCIDRs.pods` | `[10.244.0.0/16]` | Pod address ranges workspaces can't reach. Set it to your cluster's. |
| `isolation.deniedCIDRs.services` | `[10.96.0.0/12]` | Service address ranges workspaces can't reach. Set it to your cluster's. |
| `isolation.deniedCIDRs.nodes` | `[10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16]` | Node address ranges workspaces can't reach. The default also blocks the LAN the nodes sit on. Narrow it if workspaces must reach something there. |
| `isolation.modelEndpoints` | `[]` | Model servers that workspaces may reach in the cluster or on the LAN despite `deniedCIDRs`. Each entry has `ports` and either `cidr`, or `namespace` with `podLabels`. Every workspace and build can reach them. See [Reach self-hosted model servers](isolation.md#reach-self-hosted-model-servers). |
| `isolation.dns.namespace` | `kube-system` | Namespace of the cluster DNS pods that workspaces may query on port 53. |
| `isolation.dns.podLabels` | `{k8s-app: kube-dns}` | Labels of the cluster DNS pods. |

The chart refuses to render with an empty `isolation.runtimeClassName` unless `isolation.allowRunc` is `true`, with any `isolation.runcGPURuntimeClassNames` unless `isolation.allowRuncGPU` is `true`, with a GPU RuntimeClass that is also `isolation.runtimeClassName`, and with an `isolation.modelEndpoints` entry that has no ports, both or neither of `cidr` and `namespace`, or `namespace` without `podLabels`.

## Egress

The outbound proxy that limits workspaces to listed domains and adds secrets they can't read. [Limit egress](egress.md) sets it up.

| Value | Default | Meaning |
|---|---|---|
| `egress.enabled` | `false` | Run the proxy, and accept `egress` on workspaces. Needs `scripts/create-egress-ca.sh` first. |
| `egress.image.repository` | `ghcr.io/harville-labs/hatch/egress` | Proxy image. |
| `egress.image.tag` | the chart's `appVersion`, `latest` | Proxy image tag. |
| `egress.image.pullPolicy` | `IfNotPresent` | Proxy image pull policy. |
| `egress.replicas` | `1` | Proxy pods. Each takes 1024 connections, at most 256 from one User's workspaces. |
| `egress.default` | `[]` | Allow list of a workspace created without one: hosts such as `api.example.com`, or `*.example.com`. Empty limits none, or means the ceiling when there is one. |
| `egress.ceiling` | `[]` | The domains no workspace may pass. Empty sets no ceiling. The chart refuses one with `images.buildRepository` set. |
| `egress.ports` | `[80, 443]` | Ports the proxy connects to. |
| `egress.internalHosts` | `[]` | `<host>:<port>` entries the proxy may reach at a private address, on any port. |
| `egress.trustedCAConfigMap` | `""` | ConfigMap with PEM certificates the proxy trusts, besides the public CAs, for the hosts it adds secrets to. |
| `egress.resources` | requests 50m CPU and 64Mi, limit 512Mi | Proxy container resources. The proxy sizes its caps for 512Mi, and keeps its heap to three quarters of the memory limit. |

## Idler

| Value | Default | Meaning |
|---|---|---|
| `idler.enabled` | `true` | Run the idler, which suspends idle workspaces. |
| `idler.timeout` | `never` | Idle timeout for workspaces without a `hatch.harville.dev/idle-timeout` annotation, such as `30m`. `0` or `never` turns it off. |
| `idler.interval` | `1m` | How often the idler checks every workspace. |
| `idler.updateAfter` | `15m` | How long a running workspace whose pod runs older images than its Sandbox names, such as one that follows the default after an upgrade, must go unused before the idler restarts it onto them. Its home volume stays. `0` or `never` turns it off, and the workspace updates at its next start. See [Upgrade workspaces](upgrading.md#upgrade-workspaces). |
| `idler.resources` | requests 10m CPU and 64Mi, limit 128Mi | Idler container resources. |

## Logging

| Value | Default | Meaning |
|---|---|---|
| `logging.format` | `text` | `text` or `json`, for sshpiperd, the gateway plugin, the API and the idler. |
| `logging.level` | `info` | `debug`, `info`, `warn` or `error`. At `debug` the API logs why it refused each bearer token, never the token. |

## Metrics

See [Monitoring](monitoring.md).

| Value | Default | Meaning |
|---|---|---|
| `metrics.port` | `9090` | Port the gateway, API, idler and egress proxy serve `/metrics`, `/healthz` and `/readyz` on. The probes use it. |
| `metrics.networkPolicy.enabled` | `true` | NetworkPolicies that admit each component's metrics port only from `metrics.networkPolicy.namespace`, and its SSH and HTTP ports from anywhere. |
| `metrics.networkPolicy.namespace` | `monitoring` | Namespace whose pods may scrape. |
| `metrics.networkPolicy.podLabels` | `{}` | Admit only pods with these labels in that namespace. |
| `metrics.podMonitor.enabled` | `false` | Make PodMonitor `hatch` for the Prometheus Operator. |
| `metrics.podMonitor.interval` | `30s` | Scrape interval. |
| `metrics.podMonitor.labels` | `{}` | Labels your Prometheus selects PodMonitors by, such as `release: kube-prometheus-stack`. |
| `metrics.dashboard.enabled` | `false` | Make ConfigMap `hatch-dashboard` with the Grafana dashboard. |
| `metrics.dashboard.namespace` | the release namespace | Namespace of the ConfigMap. Grafana's dashboard sidecar must search it. |
| `metrics.dashboard.labels` | `{grafana_dashboard: "1"}` | Labels the sidecar loads dashboards by. |
| `metrics.dashboard.annotations` | `{}` | Annotations, such as the sidecar's folder annotation. |
| `metrics.prometheusRule.enabled` | `false` | Make PrometheusRule `hatch` with the [alerts](monitoring.md#alerts). |
| `metrics.prometheusRule.labels` | `{}` | Labels your Prometheus selects rules by. |

## Environment variables

The chart sets these. You need them only to run a component outside the chart.

### Gateway

| Variable | Default | Meaning |
|---|---|---|
| `HATCH_NAMESPACE` | required | Namespace that holds the workspace Sandboxes and Users. |
| `HATCH_WAKE_TIMEOUT` | `90s` | How long a login waits for a workspace to become ready. Keep it below `SSHPIPERD_LOGIN_GRACE_TIME`, which the image sets to `120s`, or sshpiperd drops logins that are still waking. |
| `HATCH_GPU_RESOURCE` | empty | The extended resource that counts GPUs, which the chart sets from `workspaces.gpuResource`. The gateway counts it against the owner's quota before a wake. |
| `HATCH_UPSTREAM_KEY` | `/etc/hatch/gateway/upstream_key` | Private key the gateway signs in to workspaces and the hatch API with. |
| `HATCH_API_ADDR` | required | `host:port` of the hatch API's SSH server. |
| `HATCH_API_HOST_KEY` | `/etc/hatch/gateway/api_host_key.pub` | The hatch API's public host key. |
| `HATCH_SSHPIPERD_ADDR` | `127.0.0.1:2222` | Where sshpiperd accepts SSH. `/readyz` fails while it refuses connections. |

The gateway uses its in-cluster ServiceAccount, or `KUBECONFIG` outside a cluster. The chart sets sshpiperd's `SSHPIPERD_LOG_FORMAT` and `SSHPIPERD_LOG_LEVEL` from `logging` too. The image sets `SSHPIPERD_DROP_HOSTKEYS_MESSAGE=true`, so a workspace's host key announcement never reaches the client.

### hatch API

| Variable | Default | Meaning |
|---|---|---|
| `HATCH_NAMESPACE` | required | Namespace that holds the workspace Sandboxes and Users. |
| `HATCH_API_LISTEN` | `:2222` | Address the SSH server listens on. |
| `HATCH_API_HOST_KEY` | `/etc/hatch/api/ssh_host_ed25519_key` | The API's SSH host key. |
| `HATCH_API_GATEWAY_KEY` | `/etc/hatch/api/authorized_keys` | The gateway's upstream public key, the only key that may connect. |
| `HATCH_API_CONFIG` | `/etc/hatch/config/config.yaml` | Settings the chart renders from `images`, `builds`, and `workspaces`. |
| `HATCH_API_TEMPLATE` | `/etc/hatch/config/workspace.yaml` | The workspace Sandbox template. |
| `HATCH_API_BUILD_TEMPLATE` | `/etc/hatch/config/build.yaml` | The image build Job template. |
| `HATCH_API_HTTP_LISTEN` | empty | Address the MCP Streamable HTTP server listens on. Empty turns it off. |
| `HATCH_API_MCP_URL` | required with `HATCH_API_HTTP_LISTEN` | Public URL of the MCP endpoint, the OAuth resource. |
| `HATCH_API_OIDC_ISSUER` | required with `HATCH_API_HTTP_LISTEN` | OpenID Connect issuer whose tokens the HTTP server accepts. |
| `HATCH_API_OIDC_AUDIENCE` | required with `HATCH_API_HTTP_LISTEN` | `aud` claim every accepted token must carry. |
| `HATCH_GATEWAY_SERVICE_HOST`, `HATCH_EGRESS_SERVICE_HOST` | required with `egress.enabled` | The two Services' cluster addresses, which Kubernetes sets. |
| `HATCH_API_RESTART_TIMEOUT` | `2m` | How long `update_workspace` waits for a pod to stop before restarting it, and for the kubelet to resize a pod in place before it restarts it instead. |

### Idler

| Variable | Default | Meaning |
|---|---|---|
| `HATCH_NAMESPACE` | required | Namespace that holds the workspace Sandboxes. |
| `HATCH_IDLE_TIMEOUT` | `never` | Default idle timeout. |
| `HATCH_IDLE_INTERVAL` | `1m` | How often to check every workspace. |

### Egress proxy

| Variable | Default | Meaning |
|---|---|---|
| `HATCH_NAMESPACE` | required | Namespace that holds the workspace Sandboxes. |
| `HATCH_EGRESS_LISTEN` | `:3128` | Address the proxy listens on. |
| `HATCH_EGRESS_CONFIG` | `/etc/hatch/egress/config.yaml` | Settings the chart renders from `egress` and `isolation.deniedCIDRs`. |
| `HATCH_EGRESS_CA` | `/etc/hatch/egress-ca` | Directory with the CA's `tls.crt` and `tls.key`. |
| `HATCH_EGRESS_MEMORY_LIMIT` | `0` | Bytes of memory the container may use. The chart passes the memory limit from `egress.resources`; the Go runtime keeps to three quarters of it. |
| `HATCH_EGRESS_SECRETS` | `/etc/hatch/egress-secrets` | Directory with the entries of Secret `hatch-egress-secrets`. |

### Every component

| Variable | Default | Meaning |
|---|---|---|
| `HATCH_LOG_FORMAT` | `text` | `text` or `json`. |
| `HATCH_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `HATCH_METRICS_LISTEN` | `:9090` | Address `/metrics`, `/healthz` and `/readyz` are served on. |
