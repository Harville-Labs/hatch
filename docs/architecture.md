# Architecture

hatch makes a Kubernetes pod look like an SSH host. Any tool that runs an agent on a remote machine over SSH (the Claude app's SSH connections, Codex, VS Code Remote, Zed, Cursor) can then use the pod the way it would use a desktop: it connects, installs its own server under the home directory, and runs the agent there. The laptop only shows the interface, and a running task keeps going after the laptop disconnects.

## Pieces

| Piece | What it is |
|---|---|
| [agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox) | The controller hatch builds on. A `Sandbox` (`agents.x-k8s.io/v1beta1`) is one pod with a stable identity and persistent volumes. `SandboxWarmPool` and `SandboxClaim` hand out pods that are already running. |
| Workspace | A `Sandbox` labeled `hatch.harville.dev/workspace=true`, running the workspace image. Its name is the SSH username. |
| Workspace image | Runs `sshd` on port 2222 as the `hatch` user, with `/home/hatch` on a persistent volume. |
| Gateway | [sshpiper](https://github.com/tg123/sshpiper) with the hatch plugin. It accepts SSH on port 22, wakes the workspace, and pipes the connection to the pod's `sshd`. |

## Connecting

`ssh dev@hatch.example.com` goes through these steps:

1. sshpiper accepts the connection and calls the hatch plugin with the username (`dev`) and the client's public key.
2. The plugin reads `Sandbox/dev` from the gateway's namespace. It refuses the login unless the Sandbox has the workspace label and the key is listed in its `hatch.harville.dev/authorized-keys` annotation.
3. If the Sandbox's `spec.operatingMode` is `Suspended`, the plugin patches it to `Running`. agent-sandbox then starts a new pod that reattaches the same volumes.
4. The plugin watches the Sandbox until it is `Ready` with a pod IP, for up to `HATCH_WAKE_TIMEOUT` (default 90s).
5. The plugin returns the upstream `tcp://<pod-ip>:2222` as user `hatch`, signed in with the gateway's key and checked against the workspace host key. sshpiper pipes the session, so shells, exec, file transfer and port forwarding pass through unchanged.

sshpiper drops a login that takes longer than its login grace time, so the gateway sets `SSHPIPERD_LOGIN_GRACE_TIME` above `HATCH_WAKE_TIMEOUT`.

## Sleeping

A workspace sleeps when its Sandbox is set to `operatingMode: Suspended`. agent-sandbox deletes the pod and keeps the Sandbox and its volumes, so the next connection resumes with the same home directory.

The gateway can't decide when to sleep a workspace on its own. An agent keeps working after the SSH connection closes, and sshpiper doesn't report when a session ends. Idle has to be measured inside the pod. Until that exists, a workspace sleeps when you suspend it or when its `spec.shutdownTime` passes.

## Trust

| Key | Held by | Used for |
|---|---|---|
| Gateway host key | Gateway | Clients verify the gateway. |
| User public keys | Sandbox annotation | The gateway decides who may open each workspace. |
| Upstream key pair | Gateway (private), workspaces (public) | The gateway signs in to a workspace's `sshd`. |
| Workspace host key | Workspaces (private), gateway (public) | The gateway verifies it reached a workspace. |

Every workspace shares one host key, so a workspace pod could pose as another to the gateway. Per-workspace host keys come later.

Workspaces run whatever the agent installs, so run them under a sandboxed RuntimeClass (gVisor or Kata) where the cluster has one. A `Sandbox` pod template is a full pod spec, so `runtimeClassName` goes there.
