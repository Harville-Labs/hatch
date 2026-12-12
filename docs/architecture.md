# Architecture

hatch makes a Kubernetes pod look like an SSH host. Any tool that runs an agent on a remote machine over SSH (the Claude app's SSH connections, Codex, VS Code Remote, Zed, Cursor) can then use the pod the way it would use a desktop: it connects, installs its own server under the home directory, and runs the agent there. The laptop only shows the interface, and a running task keeps going after the laptop disconnects.

## Pieces

| Piece | What it is |
|---|---|
| [agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox) | The controller hatch builds on. A `Sandbox` (`agents.x-k8s.io/v1beta1`) is one pod with a stable identity and persistent volumes. `SandboxWarmPool` and `SandboxClaim` hand out pods that are already running. |
| Workspace | A `Sandbox` labeled `hatch.harville.dev/workspace=true`, running the workspace image. Its name is the SSH username. |
| Workspace image | Runs `sshd` on port 2222 as the `hatch` user, with `/home/hatch` on a persistent volume. |
| hatch API | Serves the [MCP server](control.md) that agents use to create, change and delete workspaces and to [build images](environments.md). |
| `User` | An administrator-managed object holding a person's SSH keys and quota. Workspaces carry their owner's name in the `hatch.harville.dev/owner` label. |
| Gateway | [sshpiper](https://github.com/tg123/sshpiper) with the hatch plugin. It accepts SSH on port 22, wakes the workspace, and pipes the connection to the pod's `sshd`. |

## Connecting

`ssh dev@hatch.example.com` goes through these steps:

1. sshpiper accepts the connection and calls the hatch plugin with the username (`dev`) and the client's public key.
2. The plugin reads `Sandbox/dev` from the gateway's namespace. It refuses the login unless the Sandbox has the workspace label and the key belongs to the workspace's owner. Until `User` objects exist, the keys come from the Sandbox's `hatch.harville.dev/authorized-keys` annotation.
3. If the Sandbox's `spec.operatingMode` is `Suspended`, the plugin patches it to `Running`. agent-sandbox then starts a new pod that reattaches the same volumes.
4. The plugin watches the Sandbox until it is `Ready` with a pod IP, for up to `HATCH_WAKE_TIMEOUT` (default 90s).
5. The plugin returns the upstream `tcp://<pod-ip>:2222` as user `hatch`, signed in with the gateway's key and checked against the workspace host key. sshpiper pipes the session, so shells, exec, file transfer and port forwarding pass through unchanged.

sshpiper drops a login that takes longer than its login grace time, so the gateway sets `SSHPIPERD_LOGIN_GRACE_TIME` above `HATCH_WAKE_TIMEOUT`.

## Sleeping

A workspace sleeps when its Sandbox is set to `operatingMode: Suspended`. agent-sandbox deletes the pod and keeps the Sandbox and its volumes, so the next connection resumes with the same home directory.

The gateway can't decide when to sleep a workspace on its own. An agent keeps working after the SSH connection closes, and sshpiper doesn't report when a session ends. Idle has to be measured inside the pod. Until that exists, a workspace sleeps when you suspend it or when its `spec.shutdownTime` passes.

[security.md](security.md) covers keys, isolation and the Docker sidecar.
