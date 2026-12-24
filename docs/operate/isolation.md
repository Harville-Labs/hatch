# Isolation

hatch treats every workspace as hostile. This page lists what the chart enforces on workspace pods and how to check it. [Security](../security.md) explains what that protects and what it doesn't.

<figure markdown="span">
  [![Trust zones: workspaces each in a Kata VM, reachable only from the gateway on 2222, the idler on 8222 and the API on 8223, blocked from each other and from the Kubernetes API, nodes and metadata address, with internet egress and opt-in model servers. Red boxes name the control behind each line.](../assets/diagrams/security.svg)](../assets/diagrams/security.svg)
  <figcaption>The trust zones, and what enforces each boundary.</figcaption>
</figure>

A workspace pod is one labeled `hatch.harville.dev/workspace: "true"` in its Sandbox's `spec.podTemplate.metadata.labels`. Every rule on this page selects pods by that label, and an image build's pod carries it too. [examples/workspace.yaml](https://github.com/Harville-Labs/hatch/blob/main/examples/workspace.yaml) shows the full set of settings a workspace needs.

## Runtime

Every workspace pod must set `runtimeClassName` to `isolation.runtimeClassName`, `kata` by default. Under Kata, each workspace runs in its own VM with its own kernel, so a kernel exploit in a workspace reaches that VM, not the node. A workspace that requests a GPU may instead use a GPU RuntimeClass. One under runc runs on the node's kernel. See [GPU workspaces](gpu.md).

### Resizing a running workspace

`update_workspace` resizes a running workspace's pod in place through the pod's `resize` subresource, so the API's Role can `patch` `pods/resize` and `get` pods and nodes. The agent-sandbox controller doesn't change a running pod's spec, so the resize sticks, and the Sandbox's pod template carries the new size for the next pod.

Under runc, more CPU or memory and less CPU resize in place. Less memory restarts the pod: a running container can't be made to give memory back.

Under `isolation.runtimeClassName`, hatch assumes Kata's Go runtime on Cloud Hypervisor, as the Talos `kata-containers` extension and Kata's default `configuration-clh.toml` set it up. On amd64, `static_sandbox_resource_mgmt` is `false`, so the runtime hot-plugs vCPUs and memory into the running VM when the kubelet raises a container's limits. Cloud Hypervisor hot-adds CPUs on x86 only, and Kata's arm64 build sets `static_sandbox_resource_mgmt = true`, which sizes the VM once at boot. Kata never takes memory back from a running VM. So under Kata only growth on an amd64 node resizes in place; a lower limit, an arm64 node, or a GPU RuntimeClass restarts the pod. Cloud Hypervisor before v54.0 (Kata before 4.3.0) could corrupt virtio-blk writes after a memory hot-plug, so run Kata 4.3.0 or later.

A resize the node can't fit, or that the kubelet doesn't finish within `HATCH_API_RESTART_TIMEOUT`, falls back to a restart. `update_workspace` reports which happened as `change`, and why it restarted as `restartReason`.

## Network

The NetworkPolicy `hatch-workspaces` selects every workspace pod.

| Direction | Allowed |
|---|---|
| In | The gateway, on port 2222, for SSH. The idler, on port 8222, for the activity report. The hatch API, on port 8223, for a desktop's screenshots and the web app's live stream, and on port 8224, for a login pod and a Remote Control workspace's sign-in server. |
| Out | DNS on port 53 to the pods matching `isolation.dns.podLabels` in `isolation.dns.namespace`. The gateway's pods on port 2222, for the [MCP server from inside a workspace](../use/mcp.md#from-inside-a-workspace). Any IPv4 address except `isolation.deniedCIDRs` and the metadata address `169.254.169.254`. The model servers in `isolation.modelEndpoints`, on their listed ports only. |

Nothing else gets in, so one workspace can't reach another. IPv6 egress is denied, because the policy allows only `0.0.0.0/0`.

The defaults for `deniedCIDRs.pods` and `deniedCIDRs.services` are kind's and kubeadm's ranges. Set them to your cluster's. The default for `deniedCIDRs.nodes` is every private IPv4 range, which also blocks the nodes' LAN.

With [`egress.enabled`](egress.md), workspaces with an allow list leave this policy for `hatch-workspaces-limited`: the same way in, and out only to the gateway's pods on port 2222 and the egress proxy's on 3128. No DNS and no direct internet.

This policy does nothing unless your network plugin enforces NetworkPolicy. See [Prerequisites](prerequisites.md#a-network-plugin-that-enforces-networkpolicy).

### Reach self-hosted model servers

Agents such as [OpenCode](../use/harnesses/opencode.md) can use a model you serve with vLLM, llama.cpp, Ollama, or another OpenAI-compatible server. A server in the cluster or on a private LAN is blocked by the rules above. List it in `isolation.modelEndpoints` to let workspaces reach it:

```yaml
isolation:
  modelEndpoints:
    - namespace: inference
      podLabels: {app.kubernetes.io/name: vllm}
      ports: [8000]
    - cidr: 10.1.10.50/32
      ports: [11434]
```

- An entry with `namespace` and `podLabels` reaches those pods in the cluster. Workspaces call the server by its Service name, such as `http://vllm.inference.svc.cluster.local:8000/v1`, and the policy matches the pods behind it. List the pods' port, not the Service's.
- An entry with `cidr` reaches an address outside the cluster, such as a GPU box on the LAN. Use a `/32` for one host.
- `ports` is required and is TCP only. Workspaces reach nothing else on those pods or addresses.

The chart refuses an entry without ports, with both or neither of `cidr` and `namespace`, or with `namespace` but no `podLabels`.

Users add a server on the Account page's [Model servers](../use/harnesses/opencode.md#add-it-on-the-account-page) card. Its check runs in a probe pod that this policy holds like a workspace, so a server you haven't listed shows `can't reach` and names `isolation.modelEndpoints` within 10 seconds, instead of failing later inside OpenCode.

#### A model server behind your ingress controller

Say `vllm.int.example.com` resolves to `10.1.10.251`, the LoadBalancer address of an in-cluster Traefik, and Traefik routes it to vLLM. A `cidr: 10.1.10.251/32` entry doesn't open it. kube-proxy rewrites a pod's connection to a LoadBalancer address in the cluster to one of Traefik's pods before the NetworkPolicy sees it, so the policy has to allow Traefik's pods, on their container port:

```yaml
isolation:
  modelEndpoints:
    - namespace: traefik-internal
      podLabels:
        app.kubernetes.io/name: traefik
        app.kubernetes.io/instance: traefik-internal-traefik-internal
      ports: [8443]
```

Read the labels with `kubectl -n traefik-internal get pods --show-labels`. 8443 is the Traefik chart's default `websecure` container port, behind the Service's 443. Users then add the server as `https://vllm.int.example.com/v1`. Traefik's certificate must be one workspaces trust, such as a Let's Encrypt one.

This opens every route on that Traefik to every workspace, not only vLLM. Any internal app behind it that relies on being unreachable from workspaces, rather than on its own sign-in, becomes reachable. Prefer listing the model server itself when you can:

- vLLM runs in the cluster: list its pods by `namespace` and `podLabels` on port 8000, and use its Service name, `http://vllm.<namespace>.svc.cluster.local:8000/v1`.
- vLLM runs on a LAN machine that Traefik only proxies to: list that machine by `cidr` with a `/32` and its port, and use its address, such as `http://10.1.10.60:8000/v1`.

A route behind forward authentication, such as an Authentik middleware, redirects to its sign-in page, and the check says so. Agents can't sign in there; use the server's own API key instead.

!!! note "Not tested"
    The rewrite before the policy is how kube-proxy works with the policy engines we know of, Calico, Cilium and kube-network-policies included. No Traefik route was tried with a workspace.

What it costs:

- Every workspace and every image build in the release can reach a listed server, not one user's. The policy can't tell users apart. Give the server an API key and hand it out through each user's `hatch-env-<user>` Secret. See [Give a user credentials](users.md#give-a-user-credentials).
- A workspace runs whatever its user, or an agent, wants. It can send the server any request the API allows, including large ones that tie up its GPU. Use the server's own limits.
- A listed CIDR wider than one host, or a pod label that other pods share, opens those too. Keep entries as narrow as you can.

## Admission

The ValidatingAdmissionPolicy `hatch-workspace-pods.<namespace>` applies to every pod created in the release namespace, and to ephemeral containers added to one. It refuses:

| Pod | Refused when |
|---|---|
| A workspace pod | It mounts a ServiceAccount token. Workspaces get no Kubernetes credentials. |
| A workspace pod | Its `runtimeClassName` isn't `isolation.runtimeClassName` or a GPU RuntimeClass. |
| Any pod | It runs under a GPU RuntimeClass without a `workspaces.gpuResource` limit. |
| A workspace pod | It, or any of its containers, sets an `Unconfined` seccomp or AppArmor profile. The one exception is the `buildkit` init container of a build pod. |
| A workspace pod | It uses a Secret whose name starts with `hatch-egress-`. Only with `egress.enabled`. |
| A build pod, labeled `hatch.harville.dev/build: "true"` | It runs a privileged container. |
| Any pod | It uses `hostNetwork`, `hostPID`, or `hostIPC`. |
| Any pod | It mounts a `hostPath` volume. |
| Any pod | It runs a privileged container under any RuntimeClass but `isolation.runtimeClassName` and `isolation.gpuRuntimeClassNames`. With `isolation.allowRunc` and no GPU VM RuntimeClass, it runs a privileged container at all. |

The ValidatingAdmissionPolicy `hatch-workspace-sandboxes.<namespace>` refuses a Sandbox labeled as a workspace whose pod template lacks the label. Such a pod would escape both the NetworkPolicy and the workspace rules above.

Both policies bind to the release namespace only.

## Credentials

- Workspace pods mount no ServiceAccount token.
- The gateway's Role grants `get`, `list`, `watch`, and `patch` on Sandboxes, `get`, `list`, and `watch` on Users, and `patch` on `users/status`, where it records when each key last logged in.
- The hatch API's Role grants Sandbox reads and writes, SandboxClaim `get`, `list`, `create`, and `delete`, warm pool and template `get`, User `get`, `list`, and `patch`, Job `get`, `list`, and `create`, Secret `create` and `patch` (never `get`, `list`, or `watch`), pod `list`, and `pods/log` `get`. Its only cluster-wide grant, ClusterRole `hatch-api-nodes.<namespace>`, is `list` on nodes, to learn which CPU architectures can run workspaces. The ValidatingAdmissionPolicy `hatch-api-secrets.<namespace>` lets it create workspace MCP keys and create or change `hatch-env-<user>` Secrets of type `Opaque` labeled `hatch.harville.dev/owner=<user>`, and nothing else. `hatch-api-users.<namespace>` lets it change only a User's `spec.sshKeys`.
- The idler's Role grants `list` and `patch` on Sandboxes and `list` on pods.
- The egress proxy's Role, only with `egress.enabled`, grants `get` on Sandboxes and `list` on pods. It reads its Secrets from mounts and can't ask Kubernetes for any.

Every Role is in the release namespace only.

### Workspace MCP keys

`create_workspace` mints an ed25519 key for each workspace. It stores it in Secret `hatch-mcp-<workspace>`, of type `hatch.harville.dev/mcp-key` and owned by the Sandbox, so deleting the workspace deletes it. The Sandbox's `hatch.harville.dev/mcp-key` annotation holds the public half. The gateway accepts that key only for the user `hatch`, and acts as the workspace's owner. The Secret also holds `known_hosts`, pinning the gateway's host key from `hatch-gateway-keys`, and `ssh.conf` with the `hatch-mcp` alias. The API reads only `ssh_host_ed25519_key.pub` from that Secret.

Admission refuses a pod that uses `hatch-mcp-<workspace>` unless Sandbox `<workspace>` owns it, and a warm pool template that uses one.

To rotate a workspace's key:

```sh
scripts/rotate-mcp-key.sh <namespace> <workspace>
```

The gateway refuses the old key at once. The workspace sees the new one when kubelet refreshes the Secret, usually within a minute or two. To revoke a key without a new one, delete the annotation: `kubectl -n <namespace> annotate sandbox <workspace> hatch.harville.dev/mcp-key-`.

## Image builds

A `build_image` build runs as a Job in the release namespace, so the workspace rules hold it:

- Its pod carries the workspace label, so the NetworkPolicy gives it the internet but not the cluster, and admission requires the VM runtime and no ServiceAccount token.
- Rootless BuildKit builds in an init container with no credentials. Creating a user namespace needs what RuntimeDefault seccomp and AppArmor forbid, so that container alone runs with `Unconfined` seccomp and AppArmor, privilege escalation allowed, and only the `SETUID` and `SETGID` capabilities. Dockerfile `RUN` steps run in that container.
- A second container, crane, pushes the result. Only it mounts `images.pushSecret`.
- The build has a 30-minute deadline. The BuildKit container is limited to 2 CPU, 4Gi of memory, and 20Gi of disk.

## Docker workspaces

A Docker workspace's daemon runs in a privileged `docker` sidecar in the workspace's own pod. It listens only on a socket in an `emptyDir` that only that pod shares. Never mount the node's container runtime socket or a `hostPath` into a workspace. Admission allows the privileged sidecar only under `isolation.runtimeClassName`, whose handler must set `privileged_without_host_devices = true`. See [Prerequisites](prerequisites.md#a-vm-runtime).

The daemon keeps its images on the workspace's `docker` volume claim, which has `volumeMode: Block`. Kata hotplugs it into the VM as a disk, and the sidecar formats it as ext4 the first time and mounts it at `/var/lib/docker`. A filesystem volume would reach the VM over virtiofs, and overlayfs can't use virtiofs as its upper layer, so `docker run` would fail.

## Desktop workspaces

A desktop workspace's display runs in an unprivileged `desktop` sidecar that drops every capability, so it needs no VM runtime. The X server listens only on a socket in an `emptyDir` that the workspace container and the sidecar share. VNC and noVNC listen only on the pod's loopback. They are reached through an SSH port forward, or through the web app's stream, which the API carries to the sidecar's `hatch-desktop` on port 8223 and which it hands to websockify on loopback. The sidecar serves screenshots and that stream on port 8223, which the NetworkPolicy opens to the hatch API alone. A workspace can serve anything on that port, so the API takes at most 16 MiB, waits at most 10 seconds, follows no redirect, and accepts only a PNG no larger than 4096 pixels on a side.

## Testing without a VM runtime

`isolation.allowRunc=true` lets the chart render with an empty `isolation.runtimeClassName`. Use it on a test cluster only:

- Workspaces run under runc and share the node's kernel.
- Admission refuses every privileged container, so Docker workspaces don't start.
- `build_image` still works, and its BuildKit container runs untrusted `RUN` steps with `Unconfined` seccomp and AppArmor directly on the node's kernel. Leave `images.buildRepository` empty under runc, which turns builds off.

## Check it

`test/e2e/run.sh` proves these rules on a kind cluster. Its `prove_isolation` step starts a second workspace and an unlabeled control pod. It shows the control pod can reach the Kubernetes API Service, the API server on a node, and the metadata address, and that a workspace can't. It shows that neither another workspace nor the control pod can reach a workspace's sshd. It then dry-runs pods against the live admission policies. Its `prove_model_endpoints` step lists a stand-in model server by pod labels and another by CIDR, and shows that a workspace reaches each on its listed port but not on another port, and can't reach an unlisted server that the control pod reaches. Its `prove_desktop` step shows the same for a desktop's VNC, noVNC, and screenshot ports. It needs Docker, kind, kubectl, helm, go, and jq, and it never touches any cluster but its own:

```sh
test/e2e/run.sh
```
