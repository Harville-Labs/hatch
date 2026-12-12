# hatch

hatch turns Kubernetes pods into SSH hosts for coding agents. Point the Claude app, Codex, or your editor at `ssh <workspace>@<gateway>` and the agent runs in a pod in your cluster instead of on your laptop. A workspace can stay up all the time, or sleep and wake when you connect. Its home directory survives either way.

hatch builds on [agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox) for the pods and [sshpiper](https://github.com/tg123/sshpiper) for the SSH proxy.

## Status

In development. Images are published from `main`; there are no releases yet.

## Install

hatch needs a cluster with [agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox) v1.0.14 or later installed. It is a prerequisite, not part of the chart:

```sh
kubectl apply --server-side -f https://github.com/kubernetes-sigs/agent-sandbox/releases/download/v1.0.14/sandbox.yaml
```

The gateway and its workspaces live in one namespace. Create it, create the SSH keys, and install the chart from a clone of this repository:

```sh
kubectl create namespace hatch
scripts/create-keys.sh hatch
helm install hatch charts/hatch -n hatch
```

`scripts/create-keys.sh` makes three ed25519 key pairs and stores them in three Secrets: `hatch-gateway-keys` (the gateway's host key, the upstream private key and the hatch API's public host key), `hatch-workspace-keys` (the upstream public key) and `hatch-api-keys` (the hatch API's host key and the upstream public key). Each workspace makes its own host key; see [Workspace host keys](#workspace-host-keys). Helm can't write OpenSSH public keys, so the chart doesn't make them. The script refuses to overwrite existing Secrets.

The chart installs the gateway as Service `hatch-gateway` on port 22 (ClusterIP by default; set `gateway.service.type=LoadBalancer` to reach it from outside the cluster). It also installs the hatch API, the [MCP server](#mcp-server), as Service `hatch-api`. Images come from `ghcr.io/harville-labs/hatch/{gateway,api,workspace}`, built from `main` (`linux/amd64` only for now).

| Value | Default | Meaning |
|---|---|---|
| `gateway.image.repository` | `ghcr.io/harville-labs/hatch/gateway` | Gateway image. |
| `gateway.image.tag` | the chart's `appVersion` (`main`) | Gateway image tag. |
| `gateway.image.pullPolicy` | `IfNotPresent` | Gateway image pull policy. |
| `gateway.service.type` | `ClusterIP` | Service type for the gateway. |
| `gateway.service.port` | `22` | Service port for the gateway. |
| `gateway.resources` | `{}` | Gateway container resources. |
| `api.image.repository` | `ghcr.io/harville-labs/hatch/api` | hatch API image. |
| `api.image.tag` | the chart's `appVersion` (`main`) | hatch API image tag. |
| `api.image.pullPolicy` | `IfNotPresent` | hatch API image pull policy. |
| `api.resources` | `{}` | hatch API container resources. |
| `api.sshHost`, `api.sshPort` | the gateway Service's in-cluster name and port | Host and port in the `ssh` commands and `~/.ssh/config` entries the MCP server reports. Set them to how clients reach the gateway. |
| `images.allowed` | `[ghcr.io/harville-labs/hatch/workspace]` | Images `create_workspace` and `update_workspace` accept. An entry with a tag or digest allows exactly that image; one without allows any tag or digest of that repository. |
| `images.buildRepository` | `""` | Repository `build_image` pushes to, such as `ghcr.io/example/hatch-workspaces`. Each User's builds go to `<buildRepository>/<user>`, and a workspace may run only its owner's builds there, pinned by digest. Empty turns `build_image` off. |
| `images.pushSecret` | `""` | A `kubernetes.io/dockerconfigjson` Secret that can push to `images.buildRepository`. Required with it. Workspaces on a built image pull with it too. |
| `images.buildBase` | `ghcr.io/harville-labs/hatch/workspace` | The repository every `build_image` Dockerfile builds on. |
| `builds.wait` | `50s` | How long `build_image` and `build_status` wait before reporting a build as still running. Keep it under your MCP clients' tool call timeout. |
| `builds.insecureRegistry` | `false` | Reach the build registry over plain HTTP. For test registries only. |
| `workspaces.sizes` | `small` 1 CPU 2Gi, `medium` 2 CPU 4Gi, `large` 4 CPU 8Gi | Sizes an agent picks from. Each sets the workspace container's CPU and memory limits. |
| `workspaces.defaultSize` | `small` | Size when an agent names none. |
| `workspaces.disk` | `10Gi` | Home volume size when an agent names none. |
| `workspaces.requestTTL` | `1h` | Lifetime of a `request_workspace` workspace when the agent names none. |
| `workspaces.maxRequestTTL` | `24h` | Longest lifetime an agent may ask `request_workspace` for. At least `requestTTL`. |
| `isolation.runtimeClassName` | `kata` | RuntimeClass every workspace pod must use, and the only one a privileged container may run under. Its handler must set `privileged_without_host_devices = true`; see [Docker in a workspace](#docker-in-a-workspace). |
| `isolation.allowRunc` | `false` | Allow an empty `runtimeClassName`, so workspaces run under runc and share the node's kernel. For testing only; privileged containers are then refused outright. `build_image` still works, and its BuildKit container then runs untrusted `RUN` steps with `Unconfined` seccomp and AppArmor directly on the node's kernel. Leave `images.buildRepository` empty under runc, which turns `build_image` off. |
| `isolation.deniedCIDRs.pods` | `[10.244.0.0/16]` | Pod address ranges workspaces can't reach. |
| `isolation.deniedCIDRs.services` | `[10.96.0.0/12]` | Service address ranges workspaces can't reach. |
| `isolation.deniedCIDRs.nodes` | every private IPv4 range | Node address ranges workspaces can't reach. The default also blocks the LAN the nodes sit on; narrow it if workspaces must reach something there. |
| `isolation.dns.namespace` | `kube-system` | Namespace of the cluster DNS pods workspaces may query on port 53. |
| `isolation.dns.podLabels` | `{k8s-app: kube-dns}` | Labels of the cluster DNS pods. |
| `idler.enabled` | `true` | Run the idler, which suspends idle workspaces. |
| `idler.timeout` | `30m` | Idle timeout for workspaces without a `hatch.harville.dev/idle-timeout` annotation. `0` or `never` disables it. |
| `idler.interval` | `1m` | How often the idler checks every workspace. |
| `idler.resources` | `{}` | Idler container resources. |

## Isolation

hatch treats every workspace as hostile. A workspace pod is one labeled `hatch.harville.dev/workspace: "true"` in its Sandbox's `spec.podTemplate.metadata.labels`; [examples/workspace.yaml](examples/workspace.yaml) shows the full set of settings. The chart adds:

- A NetworkPolicy, `hatch-workspaces`. Workspaces accept connections only from the gateway, on port 2222, and from the idler, on port 8222. They may query cluster DNS and reach the IPv4 internet, but not the pod, Service and node ranges above or the metadata address `169.254.169.254`. IPv6 egress is denied. Kubernetes enforces a NetworkPolicy only when the cluster's network plugin supports it.
- A ValidatingAdmissionPolicy, `hatch-workspace-pods.<namespace>`. In the release namespace it refuses a workspace pod that mounts a ServiceAccount token or doesn't set `runtimeClassName` to `isolation.runtimeClassName`, and any pod that uses `hostNetwork`, `hostPID`, `hostIPC` or a `hostPath` volume, or runs a privileged container outside that RuntimeClass.
- In the same policy, a workspace pod may not set an `Unconfined` seccomp or AppArmor profile, except the `buildkit` init container of a pod also labeled `hatch.harville.dev/build: "true"`, and such a build pod may not run a privileged container. See [Building workspace images](#building-workspace-images).
- A ValidatingAdmissionPolicy, `hatch-workspace-sandboxes.<namespace>`. It refuses a Sandbox labeled as a workspace whose pod template lacks the label, since that pod would escape both of the above.

The chart refuses to render with an empty `isolation.runtimeClassName` unless `isolation.allowRunc` is `true`. Install a VM runtime such as [Kata Containers](https://katacontainers.io) and its RuntimeClass first.

## Quick start

Copy [examples/user.yaml](examples/user.yaml), put your public key in `spec.sshKeys`, and create it. Copy [examples/workspace.yaml](examples/workspace.yaml), set its `hatch.harville.dev/owner` label to your User's name, set `runtimeClassName` to the chart's `isolation.runtimeClassName` (or delete it if you installed with `isolation.allowRunc=true` and no RuntimeClass), and create it:

```sh
kubectl -n hatch apply -f user.yaml -f workspace.yaml
```

Pin the gateway's host key, then connect. Without a LoadBalancer, port-forward the Service:

```sh
kubectl -n hatch port-forward svc/hatch-gateway 2222:22 &
echo "[127.0.0.1]:2222 $(kubectl -n hatch get secret hatch-gateway-keys -o jsonpath='{.data.ssh_host_ed25519_key\.pub}' | base64 -d)" >>~/.ssh/known_hosts
ssh -p 2222 dev@127.0.0.1
```

Put the workspace to sleep with `kubectl -n hatch patch sandbox dev --type=merge -p '{"spec":{"operatingMode":"Suspended"}}'`. The pod goes away, `/home/hatch` stays on its volume, and the next `ssh` wakes it.

The example workspace runs as UID 1000 with `fsGroup: 1000`, so `/home/hatch` is writable. It mounts `authorized_keys` by `subPath`: sshd refuses keys in a group-writable directory, and a whole Secret volume is one under `fsGroup`.

## Docker in a workspace

[examples/workspace-docker.yaml](examples/workspace-docker.yaml) is a workspace with its own Docker daemon, so an agent can build and run containers without touching the node's container runtime or another workspace's daemon. It is [examples/workspace.yaml](examples/workspace.yaml) plus:

- A `docker` sidecar running `docker:dind`, pinned by digest. Its image and build cache live on their own volume, from the `docker` volumeClaimTemplate, and survive a suspend.
- A `docker-socket` emptyDir. The daemon listens only on `/run/docker/docker.sock` in it, owned by group 1000, so the `hatch` user can use it. The workspace mounts it read-only. Nothing listens on TCP.
- `fsGroupChangePolicy: OnRootMismatch` and a daemon data root one directory below the volume root, so kubelet doesn't re-own every image layer each time the pod starts.

The workspace image ships the `docker` CLI with the buildx and compose plugins, and the workspace sshd sets `DOCKER_HOST=unix:///run/docker/docker.sock` in every session. Containers the daemon starts share the workspace pod's network, so the workspace NetworkPolicy applies to them too, and the sidecar's resource limits cap them.

The daemon needs a privileged container. The chart's admission policy admits one only under `isolation.runtimeClassName`, so a Docker workspace can't run under `isolation.allowRunc`.

Under Kata, a privileged container's privilege stops at the VM's kernel only if the container runtime sets `privileged_without_host_devices = true` for the Kata handler. Without it, the runtime passes every host device into the VM, and a hostile workspace gets the node's disks and devices. kata-deploy sets it. A hand-written containerd or CRI-O config may not, and the chart can't check it. On each node, look for the setting in the Kata runtime's section of `containerd config dump` (or `crio config` on CRI-O), for example `[plugins."io.containerd.grpc.v1.cri".containerd.runtimes.kata]` with `privileged_without_host_devices = true`.
 Pod Security admission must allow privileged pods in the namespace too (label it `pod-security.kubernetes.io/enforce: privileged`); the chart's policy is then what keeps privileged containers off runc. The end-to-end test runs this workspace under a RuntimeClass whose handler is runc, because kind can't run Kata. That proves the daemon works and is the workspace's own; it doesn't prove the Kata isolation, and the docker volume under Kata is untested.

## How a login works

`ssh dev@<gateway>` reaches sshpiper, which asks the hatch plugin where to send it. The plugin reads `Sandbox/dev` in its namespace and refuses the login unless the Sandbox is labeled `hatch.harville.dev/workspace=true`, its `hatch.harville.dev/owner` label names a `User`, and the client's key is one of that User's `sshKeys`. A suspended workspace wakes only after the client has signed with that key, so knowing a public key isn't enough to wake one. The first offer of the key gets a partial success back; once sshpiper has checked the client's signature, the client offers the same key again, and only then does the plugin set the Sandbox back to `operatingMode: Running` and watch it until it is ready. It then pipes the connection to the pod's sshd on port 2222 as user `hatch`, signing in with the gateway's upstream key and checking the workspace host key against the one pinned on its Sandbox. Only public keys are accepted, at the gateway and at the workspace.

A client that offers several keys moves on to its next key after the partial success, so it can reach a running workspace but can't wake a suspended one. Offer only the workspace key:

```
Host hatch
  HostName <gateway>
  IdentitiesOnly yes
  IdentityFile ~/.ssh/id_ed25519
```

## Workspace host keys

Each workspace makes its own ed25519 host key on first start and keeps it on its home volume, at `/home/hatch/.local/state/hatch/ssh_host_ed25519_key`. The gateway trusts it on first use: the first login to a Sandbox without a `hatch.harville.dev/host-key` annotation records the key the pod presents there, and every later login must see that key. One workspace pod therefore can't pose as another.

A workspace whose key changes (the file was deleted, or the volume replaced) is refused. If you expect the change, delete the annotation, and the next login pins the new key:

```sh
kubectl -n hatch annotate sandbox dev hatch.harville.dev/host-key-
```

## Sleeping when idle

A workspace suspends itself once nothing has run in it for its idle timeout, and the next `ssh` wakes it. The gateway can't tell when a workspace is idle, because an agent keeps working after SSH disconnects, so the workspace measures it:

- The workspace image runs `hatch-activity` under tini, and it runs sshd. Every 10 seconds it lists the pod's processes. The workspace is busy while any process other than PID 1, `hatch-activity` and sshd's listener shows up in two samples in a row: a live SSH session, an agent, or a `nohup` job left behind. Zombies and processes shorter than one sample, such as the readiness probe's connection, don't count. A `tmux` server or other long-lived process keeps the workspace awake. In a Docker workspace, containers run in the daemon's sidecar, out of the reporter's sight: a `docker run` in the foreground counts, but a detached container doesn't, so keep a process in the workspace waiting on it (`docker wait`, `docker logs -f`) or set a longer timeout.
- It serves `{"idleSeconds": N}` on port 8222.
- The `hatch-idler` Deployment lists the workspaces every `idler.interval`, asks each running one for its report at the IP of the pod its Sandbox controls, and sets `spec.operatingMode: Suspended` on those idle past their timeout. Its Role grants only `list` and `patch` on Sandboxes and `list` on Pods. Workspaces get no credentials.

Set a workspace's own timeout with an annotation on its Sandbox, a duration such as `2h`, or `0` or `never` to keep it awake:

```sh
kubectl -n hatch annotate sandbox dev hatch.harville.dev/idle-timeout=2h
```

A workspace can lie in its report, but only about itself: claiming to be busy keeps its owner's pod running, and claiming to be idle puts it to sleep. A workspace whose image doesn't serve the report never sleeps for idleness.

## Users

An administrator creates one `User` per person, in the workspace namespace (`HATCH_NAMESPACE`). Its name must be a DNS label, because a workspace names its owner in a label. The CRD is [charts/hatch/crds/hatch.harville.dev_users.yaml](charts/hatch/crds/hatch.harville.dev_users.yaml).

```yaml
apiVersion: hatch.harville.dev/v1alpha1
kind: User
metadata:
  name: ada
spec:
  sshKeys:
    - ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA... ada@laptop
  quota:
    workspaces: 3
    cpu: "8"
    memory: 16Gi
    storage: 100Gi
```

Each `sshKeys` entry is one authorized_keys line without options. The quota caps the workspaces a User may own and their total CPU, memory and storage; the MCP server enforces it, and the gateway doesn't read it. A workspace belongs to a User through its `hatch.harville.dev/owner: ada` label. Only administrators should be able to write Users: an agent that could add a key would give itself lasting access.

## MCP server

Agents manage their own workspaces through an MCP server reached through the gateway with the same SSH key as a workspace. It speaks MCP over stdio, carried by SSH:

```json
{
  "mcpServers": {
    "hatch": { "command": "ssh", "args": ["-T", "hatch@hatch.example.com"] }
  }
}
```

The username `hatch` is reserved. The gateway finds the one `User` whose `sshKeys` hold the client's key (a key listed by two Users is refused), then pipes the session to the hatch API's SSH server as that User. The API trusts only the gateway's upstream key, and the gateway checks the API's host key against `api_host_key.pub` in `hatch-gateway-keys`.

Every tool works only on the caller's own workspaces. Another User's workspace is reported as missing.

| Tool | Does | Annotations |
|---|---|---|
| `list_workspaces` | Lists the caller's workspaces: state, image, size, expiry and `ssh` command. | read-only |
| `get_workspace` | One workspace, with a `~/.ssh/config` entry that sets `IdentitiesOnly yes` and one `IdentityFile`, so the client can wake it. | read-only |
| `create_workspace` | Creates a workspace from `name`, an allowed `image`, a `size`, a home `disk` size, an optional `ttl`, and `docker` for a Docker daemon of its own (see [examples/workspace-docker.yaml](examples/workspace-docker.yaml); it needs the VM runtime). At the ttl the pod stops and the home volume stays. `docker` can't change later, because a Sandbox's volumes can't. | |
| `request_workspace` | Claims a ready workspace from a `SandboxWarmPool` (`pool`) through a `SandboxClaim`. It's deleted, home included, when its `ttl` ends; `ttl` defaults to `workspaces.requestTTL` and can't exceed `workspaces.maxRequestTTL`. | |
| `update_workspace` | Changes the image, size or ttl. A new image or size restarts a running workspace's pod; the home volume stays. A requested workspace can't be changed. | destructive |
| `sleep_workspace`, `wake_workspace` | Suspends or resumes the pod. | |
| `delete_workspace` | Deletes the workspace and its home volume. Requires `confirm` equal to the name. | destructive |
| `build_image` | Builds an image from a `dockerfile` and an optional Git `context` (`url`, `ref`, `path`) and pushes it. See [Building workspace images](#building-workspace-images). | open world |
| `build_status` | Waits for a build and reports its state, image and log. | read-only |

`create_workspace`, `request_workspace` and `update_workspace` check the caller's `User.spec.quota`: workspace count, and total CPU, memory and storage. CPU and memory count each container's limit, or its request when it has no limit; storage counts the volume claims. A change is refused only when it raises a total past the quota, so lowering a quota never blocks shrinking a workspace.

Workspaces are built from one template the chart owns, [charts/hatch/files/workspace.yaml](charts/hatch/files/workspace.yaml), with the chart's `isolation.runtimeClassName`. It is the Docker workspace; a workspace created without `docker` drops the daemon container, its socket volume and its data volume. The daemon's limits and volume count against the quota. A warm pool is the administrator's: its `SandboxTemplate` must label its pod `hatch.harville.dev/workspace: "true"` (without it, admission refuses to label the claimed workspace and `request_workspace` deletes the claim), and should set `networkPolicyManagement: Unmanaged` so the chart's NetworkPolicy alone applies. Agents can't change Users or keys: the API may only `get` and `list` Users.

## MCP over HTTPS

Clients that can't run `ssh`, such as claude.ai on the web and phone and cloud agent sessions, can reach the same MCP tools over the MCP [Streamable HTTP](https://modelcontextprotocol.io/specification/2025-06-18/basic/transports#streamable-http) transport with OAuth. The endpoint is off by default. It calls the same tool code as the SSH transport, so ownership, quotas and the image allow-list work the same.

hatch is an OAuth resource server only. It issues no tokens. An OpenID Connect provider, such as Authentik, signs the user in and issues the token. hatch then checks four things on every request: the signature, against the issuer's JWKS from its discovery document; the issuer; the audience; and the expiry. Then it finds the one `User` whose `spec.oidc` names the token's issuer and subject:

```yaml
spec:
  oidc:
    issuer: https://auth.example.com/application/o/hatch/
    subject: 6f1c0d2e-3b4a-4c5d-8e9f-0a1b2c3d4e5f
```

hatch maps the subject (`sub`), not the email. A provider never reassigns a subject, while an email can change hands, and access tokens often carry no verified email. hatch refuses an identity that no User maps, or that two Users map. Only an administrator writes Users, so an agent can't map itself to another account.

A request without a token, or with a token that fails any check, gets `401` with `WWW-Authenticate: Bearer resource_metadata="https://<host>/.well-known/oauth-protected-resource/mcp"`. Every refused token gets the same answer, and the reason goes only to the API's debug log. The token itself is never logged. The metadata (RFC 9728) names the endpoint as the resource and the issuer as its authorization server, so a client finds where to sign in. Request bodies are capped at 1 MiB, and an idle MCP session ends after 30 minutes.

| Value | Default | Meaning |
|---|---|---|
| `api.http.enabled` | `false` | Serve MCP over Streamable HTTP. |
| `api.http.port` | `8080` | Container port of the HTTP server. Service `hatch-api` serves it on port 80 as `http`. |
| `api.http.issuer` | `""` | Issuer URL, exactly as the token's `iss` claim reads. Required. |
| `api.http.audience` | `""` | `aud` claim every token must carry, usually the OAuth client ID. Required. |
| `api.http.url` | `https://<ingress.host>/mcp` | Public URL of the MCP endpoint. Set it when the chart makes no Ingress. |
| `api.http.ingress.enabled` | `true` | Make Ingress `hatch-api` for `/mcp` and `/.well-known/oauth-protected-resource`. |
| `api.http.ingress.className` | `""` | Ingress class, such as `traefik-public`. Empty uses the cluster's default class. |
| `api.http.ingress.host` | `""` | Public host name. Required with the Ingress. |
| `api.http.ingress.annotations` | `{}` | Annotations for the Ingress, such as a cert-manager issuer. |
| `api.http.ingress.tls.enabled` | `true` | Serve TLS for `host`. |
| `api.http.ingress.tls.secretName` | `""` | Secret with the certificate. Empty leaves it out, so the ingress controller serves its default certificate. |

Don't put an authenticating proxy, such as a ForwardAuth middleware, in front of the endpoint: MCP clients send a bearer token and can't complete a browser login.

### Authentik

1. In Authentik, create an **OAuth2/OpenID Provider**. Set **Client type** to Confidential and add the redirect URI of each client, for claude.ai `https://claude.ai/api/mcp/auth_callback`. Pick a **Signing Key**, so tokens are signed with RS256 rather than the client secret, which hatch doesn't have. Set **Subject mode** to *Based on the User's UUID*, so each subject is a UUID that you can read on the user's page in Authentik.
2. Create an **Application** with slug `hatch` that uses the provider. The issuer is `https://<authentik>/application/o/hatch/`, and the audience is the provider's Client ID.
3. Install the chart with the endpoint on:

   ```sh
   helm upgrade hatch charts/hatch -n hatch --reuse-values \
     --set api.http.enabled=true \
     --set api.http.issuer=https://auth.example.com/application/o/hatch/ \
     --set api.http.audience=<client-id> \
     --set api.http.ingress.className=<class> --set api.http.ingress.host=hatch.example.com
   ```

4. Set each User's `spec.oidc` to the issuer and the user's UUID.
5. In claude.ai, add a custom connector with the URL `https://hatch.example.com/mcp`. Under advanced settings, enter the provider's Client ID and Client Secret, because Authentik doesn't support dynamic client registration.

## Building workspace images

A workspace's root filesystem comes from its image and resets when its pod restarts; only `/home/hatch` persists. For system packages, an agent builds its own image with `build_image` and moves a workspace to it with `update_workspace`, which keeps the home volume.

- The stage the Dockerfile builds must start `FROM` a tag or digest of `images.buildBase`, directly or through earlier stages. The API parses the Dockerfile with BuildKit's own parser and refuses anything else, a `FROM` with a variable, or a `# syntax=` directive, before it builds.
- The check follows the `FROM` chain only. It doesn't limit what the last stage does: `COPY --from` another image, a new `ENTRYPOINT`, or a `RUN` step can replace the sshd, its config or the activity reporter. A workspace's own processes can do the same at run time, because sshd runs as the `hatch` user. So the workspace sshd isn't a security boundary between Users. Isolation comes from the gateway: it authenticates the owner's key, and the NetworkPolicy lets only the gateway reach port 2222.
- The build runs as a Job in the release namespace. Its pod carries the workspace label, so the workspace NetworkPolicy (internet yes, cluster ranges no) and admission policy hold it: `isolation.runtimeClassName`, no ServiceAccount token, never privileged. It has a 30 minute deadline and CPU, memory and disk limits ([charts/hatch/files/build.yaml](charts/hatch/files/build.yaml)).
- Rootless BuildKit builds in an init container with no credentials. It creates a user namespace, which RuntimeDefault seccomp and AppArmor forbid, and maps IDs with the setuid-capable `newuidmap`, so that container alone runs with `Unconfined` seccomp and AppArmor, privilege escalation allowed, and only the `SETUID` and `SETGID` capabilities. A second container, crane, then pushes the result with `images.pushSecret`. Dockerfile `RUN` steps never see the push credentials.
- The image is pushed to `<images.buildRepository>/<user>:<hash of the Dockerfile and context>` and reported pinned by digest. `create_workspace` and `update_workspace` accept it only from that User and only by digest. A registry resolves a digest only in the repository it was pushed to, so one User can't run another's build, even with the same Dockerfile. A build still running after `builds.wait` is reported as `running`; `build_status` with its name waits again. A finished build stays readable for an hour.
- Each User runs one build at a time. Builds don't count against the quota.

## Images

| Image | Contents |
|---|---|
| `images/gateway` | sshpiperd with the hatch plugin. Listens on 2222. Also holds `/usr/local/bin/hatch-idler`, which the chart runs as the idler. |
| `images/api` | The hatch API (`cmd/hatch-api`) on distroless. Listens on 2222. |
| `images/workspace` | Built from the repository root (`docker build -f images/workspace/Dockerfile .`). Debian with sshd, git, curl, bash and the `docker` CLI, run by `hatch-activity` under tini and serving the activity report on 8222, running as `hatch` (UID 1000) with home `/home/hatch`. sshd reads `/etc/hatch/sshd/sshd_config`, which you mount read-only from the chart's `hatch-workspace-sshd` ConfigMap ([source](charts/hatch/files/sshd_config)), with the gateway's public key in `/etc/hatch/upstream/authorized_keys`. |

## Gateway configuration

| Variable | Default | Meaning |
|---|---|---|
| `HATCH_NAMESPACE` | required | Namespace holding the workspace Sandboxes and Users. |
| `HATCH_WAKE_TIMEOUT` | `90s` | How long a login waits for a workspace to become ready. Keep it below `SSHPIPERD_LOGIN_GRACE_TIME` (`120s` in the image). |
| `HATCH_UPSTREAM_KEY` | `/etc/hatch/gateway/upstream_key` | Private key the gateway signs in to workspaces and the hatch API with. |
| `HATCH_API_ADDR` | required | `host:port` of the hatch API's SSH server. The chart sets it. |
| `HATCH_API_HOST_KEY` | `/etc/hatch/gateway/api_host_key.pub` | The hatch API's public host key. |

The plugin uses its in-cluster service account, or `KUBECONFIG` outside a cluster. It needs `get`, `list`, `watch` and `patch` on `sandboxes.agents.x-k8s.io` and `get`, `list` and `watch` on `users.hatch.harville.dev` in its namespace. The chart installs the `User` CRD from `charts/hatch/crds/` and grants both.

## hatch API configuration

| Variable | Default | Meaning |
|---|---|---|
| `HATCH_NAMESPACE` | required | Namespace holding the workspace Sandboxes and Users. |
| `HATCH_API_LISTEN` | `:2222` | Address the SSH server listens on. |
| `HATCH_API_HOST_KEY` | `/etc/hatch/api/ssh_host_ed25519_key` | The API's SSH host key. |
| `HATCH_API_GATEWAY_KEY` | `/etc/hatch/api/authorized_keys` | The gateway's upstream public key, the only key that may connect. |
| `HATCH_API_CONFIG` | `/etc/hatch/config/config.yaml` | Settings the chart renders from `images` and `workspaces`. |
| `HATCH_API_TEMPLATE` | `/etc/hatch/config/workspace.yaml` | The workspace Sandbox template. |
| `HATCH_API_BUILD_TEMPLATE` | `/etc/hatch/config/build.yaml` | The image build Job template. |
| `HATCH_API_RESTART_TIMEOUT` | `2m` | How long `update_workspace` waits for a pod to stop before restarting it. |
| `HATCH_API_HTTP_LISTEN` | empty | Address the MCP Streamable HTTP server listens on. Empty turns it off. See [MCP over HTTPS](#mcp-over-https). |
| `HATCH_API_MCP_URL` | required with `HATCH_API_HTTP_LISTEN` | Public URL of the MCP endpoint, the OAuth resource. |
| `HATCH_API_OIDC_ISSUER` | required with `HATCH_API_HTTP_LISTEN` | OpenID Connect issuer whose tokens the HTTP server accepts. |
| `HATCH_API_OIDC_AUDIENCE` | required with `HATCH_API_HTTP_LISTEN` | `aud` claim every accepted token must carry. |

The API needs `get`, `list`, `watch`, `create`, `update`, `patch` and `delete` on `sandboxes`, `get`, `list`, `create` and `delete` on `sandboxclaims`, `get` on `sandboxwarmpools` and `sandboxtemplates`, `get` and `list` on `users`, `get`, `list` and `create` on `jobs`, `list` on `pods` and `get` on `pods/log`, all in its namespace. It runs as one replica: it serializes each User's changes in memory so concurrent creates can't both pass the quota.

## Development

```sh
scripts/check.sh              # everything the check CI job runs
scripts/generate.sh           # regenerate charts/hatch/crds after changing api/
scripts/workspace-smoke.sh    # build the workspace image and test SSH against it (needs Docker)
test/e2e/run.sh               # kind cluster end to end: ssh, sftp, wake from Suspended, isolation, Docker, MCP tools, idle suspension, image builds (needs Docker, kind, kubectl, helm, go, jq)
```

## License

[Apache-2.0](LICENSE)
