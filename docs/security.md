# Security

A workspace runs an agent that installs and runs whatever it decides to, often with its permission prompts turned off. hatch treats every workspace as hostile to the cluster, to the gateway, and to other workspaces.

## Keys only

Only SSH public keys authenticate a user. No password exists anywhere a login could use it.

| Where | How |
|---|---|
| Gateway | The hatch plugin registers only sshpiper's public-key callback, so sshpiper offers no password or keyboard-interactive login. |
| Workspace `sshd` | Runs with a config hatch mounts read-only, so a workspace image can't loosen it: `AuthenticationMethods publickey`, `PasswordAuthentication no`, `KbdInteractiveAuthentication no`, `PermitRootLogin no`. The `hatch` user's password is locked. |
| Workspace upstream | Only the gateway's upstream key is in the workspace's authorized keys, so a workspace accepts connections only from the gateway. |

User keys belong to a `User` object that an administrator manages. An agent can't add or remove keys, through the MCP server or anywhere else, so a compromised agent can't give itself or anyone else lasting access.

## Keys and who holds them

| Key | Held by | Used for |
|---|---|---|
| Gateway host key | Gateway | Clients verify the gateway. |
| User public keys | `User` objects | The gateway decides who may open which workspace. |
| Upstream key pair | Gateway (private), workspaces (public) | The gateway signs in to a workspace's `sshd`. |
| Workspace host keys | Each workspace (private), gateway (public) | The gateway verifies it reached the workspace it meant to. |

The first version shares one workspace host key across all workspaces, so a workspace could pose as another to the gateway. Each workspace gets its own host key, generated when it is created, before hatch is released.

## Isolation

Each layer stands on its own, so a gap in one doesn't open the cluster.

| Layer | Default |
|---|---|
| Kernel | Workspaces run under a VM RuntimeClass (Kata) or gVisor. The chart refuses to install with neither unless you set `isolation.allowRunc: true`. |
| Kubernetes API | `automountServiceAccountToken: false`. A workspace has no credentials for the cluster. |
| Network in | A NetworkPolicy admits only the gateway, on port 2222. Workspaces can't reach each other. |
| Network out | Internet egress is allowed. Pod, Service and node address ranges, and the cloud metadata address `169.254.169.254`, are denied. |
| Resources | Each workspace has CPU, memory and storage limits, and each `User` has a quota. |
| Pod security | Workspace pods meet the Pod Security `restricted` profile, except the Docker sidecar described below. |

Kubernetes enforces a NetworkPolicy only when the cluster's network plugin supports it. The end-to-end tests check from a real workspace that the denied ranges are unreachable.

## Docker in a workspace

Agents often need Docker to build and run what they're working on. A workspace can ask for its own Docker daemon with `docker: true`.

The daemon runs as a sidecar in the workspace's pod, with its data on its own volume. The workspace reaches it through a shared socket. It is never the node's Docker or containerd, and no two workspaces share a daemon.

A Docker daemon needs a privileged container. Under a VM runtime that privilege stops at the VM's kernel. Under runc it is root on the node. So:

- `docker: true` requires the Kata RuntimeClass. hatch refuses the workspace otherwise.
- A ValidatingAdmissionPolicy in the chart rejects any privileged pod in the workspace namespace whose `runtimeClassName` isn't the configured VM runtime. This holds even when hatch's own check is bypassed, for example by someone with `kubectl` creating a Sandbox directly.

## What the gateway can do

The gateway's ServiceAccount can read and patch Sandboxes in the workspace namespace and read `User` objects. It can't read Secrets other than its own keys, exec into pods, or touch other namespaces.
