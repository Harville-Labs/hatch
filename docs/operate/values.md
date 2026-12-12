# Values reference

These are every value in [charts/hatch/values.yaml](https://github.com/Harville-Labs/hatch/blob/main/charts/hatch/values.yaml). Set them with `-f values.yaml` or `--set`.

## Gateway

| Value | Default | Meaning |
|---|---|---|
| `gateway.image.repository` | `ghcr.io/harville-labs/hatch/gateway` | Gateway image. The idler runs from the same image. |
| `gateway.image.tag` | the chart's `appVersion`, `main` | Gateway and idler image tag. |
| `gateway.image.pullPolicy` | `IfNotPresent` | Gateway and idler image pull policy. |
| `gateway.service.type` | `ClusterIP` | Service type. Set `LoadBalancer` to reach the gateway from outside the cluster. |
| `gateway.service.port` | `22` | Service port. |
| `gateway.resources` | `{}` | Gateway container resources. |

## hatch API

| Value | Default | Meaning |
|---|---|---|
| `api.image.repository` | `ghcr.io/harville-labs/hatch/api` | hatch API image. |
| `api.image.tag` | the chart's `appVersion`, `main` | hatch API image tag. |
| `api.image.pullPolicy` | `IfNotPresent` | hatch API image pull policy. |
| `api.resources` | `{}` | hatch API container resources. |
| `api.sshHost` | `hatch-gateway.<namespace>.svc.cluster.local` | Host in the `ssh` commands and `~/.ssh/config` entries the MCP server reports. Set it to how clients reach the gateway. |
| `api.sshPort` | `gateway.service.port` | Port in the same commands and entries. |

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
| `workspaces.sizes` | `small`: 1 CPU, 2Gi. `medium`: 2 CPU, 4Gi. `large`: 4 CPU, 8Gi. | Sizes an agent picks from. Each sets the workspace container's CPU and memory limits. |
| `workspaces.defaultSize` | `small` | Size when an agent names none. |
| `workspaces.disk` | `10Gi` | Home volume size when an agent names none. |
| `workspaces.requestTTL` | `1h` | Lifetime of a `request_workspace` workspace when the agent names none. |
| `workspaces.maxRequestTTL` | `24h` | Longest lifetime an agent may ask `request_workspace` for. At least `requestTTL`. |

The MCP server builds every workspace from one template, [charts/hatch/files/workspace.yaml](https://github.com/Harville-Labs/hatch/blob/main/charts/hatch/files/workspace.yaml). To change what a workspace looks like beyond these values, edit that file in your clone.

## Isolation

| Value | Default | Meaning |
|---|---|---|
| `isolation.runtimeClassName` | `kata` | RuntimeClass every workspace pod must use, and the only one a privileged container may run under. Its handler must set `privileged_without_host_devices = true`. See [Prerequisites](prerequisites.md#a-vm-runtime). |
| `isolation.allowRunc` | `false` | Allow an empty `runtimeClassName`, so workspaces run under runc and share the node's kernel. For testing only. See [Isolation](isolation.md#testing-without-a-vm-runtime). |
| `isolation.deniedCIDRs.pods` | `[10.244.0.0/16]` | Pod address ranges workspaces can't reach. Set it to your cluster's. |
| `isolation.deniedCIDRs.services` | `[10.96.0.0/12]` | Service address ranges workspaces can't reach. Set it to your cluster's. |
| `isolation.deniedCIDRs.nodes` | `[10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16]` | Node address ranges workspaces can't reach. The default also blocks the LAN the nodes sit on. Narrow it if workspaces must reach something there. |
| `isolation.dns.namespace` | `kube-system` | Namespace of the cluster DNS pods that workspaces may query on port 53. |
| `isolation.dns.podLabels` | `{k8s-app: kube-dns}` | Labels of the cluster DNS pods. |

The chart refuses to render with an empty `isolation.runtimeClassName` unless `isolation.allowRunc` is `true`.

## Idler

| Value | Default | Meaning |
|---|---|---|
| `idler.enabled` | `true` | Run the idler, which suspends idle workspaces. |
| `idler.timeout` | `30m` | Idle timeout for workspaces without a `hatch.harville.dev/idle-timeout` annotation. `0` or `never` turns it off. |
| `idler.interval` | `1m` | How often the idler checks every workspace. |
| `idler.resources` | `{}` | Idler container resources. |

## Environment variables

The chart sets these. You need them only to run a component outside the chart.

### Gateway

| Variable | Default | Meaning |
|---|---|---|
| `HATCH_NAMESPACE` | required | Namespace that holds the workspace Sandboxes and Users. |
| `HATCH_WAKE_TIMEOUT` | `90s` | How long a login waits for a workspace to become ready. Keep it below `SSHPIPERD_LOGIN_GRACE_TIME`, which the image sets to `120s`, or sshpiperd drops logins that are still waking. |
| `HATCH_UPSTREAM_KEY` | `/etc/hatch/gateway/upstream_key` | Private key the gateway signs in to workspaces and the hatch API with. |
| `HATCH_API_ADDR` | required | `host:port` of the hatch API's SSH server. |
| `HATCH_API_HOST_KEY` | `/etc/hatch/gateway/api_host_key.pub` | The hatch API's public host key. |

The gateway uses its in-cluster ServiceAccount, or `KUBECONFIG` outside a cluster.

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
| `HATCH_API_RESTART_TIMEOUT` | `2m` | How long `update_workspace` waits for a pod to stop before restarting it. |

### Idler

| Variable | Default | Meaning |
|---|---|---|
| `HATCH_NAMESPACE` | required | Namespace that holds the workspace Sandboxes. |
| `HATCH_IDLE_TIMEOUT` | `30m` | Default idle timeout. |
| `HATCH_IDLE_INTERVAL` | `1m` | How often to check every workspace. |
