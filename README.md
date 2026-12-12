# hatch

hatch turns Kubernetes pods into SSH hosts for coding agents. Point the Claude app, Codex, or your editor at `ssh <workspace>@<gateway>` and the agent runs in a pod in your cluster instead of on your laptop. A workspace can stay up all the time, or sleep and wake when you connect. Its home directory survives either way.

hatch builds on [agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox) for the pods and [sshpiper](https://github.com/tg123/sshpiper) for the SSH proxy.

## Status

In development. Nothing is released yet.

## How a login works

`ssh dev@<gateway>` reaches sshpiper, which asks the hatch plugin where to send it. The plugin reads `Sandbox/dev` in its namespace and refuses the login unless the Sandbox is labeled `hatch.harville.dev/workspace=true` and the client's key is a line in its `hatch.harville.dev/authorized-keys` annotation. A suspended workspace is set back to `operatingMode: Running`, and the plugin watches it until it is ready. It then pipes the connection to the pod's sshd on port 2222 as user `hatch`, signing in with the gateway's upstream key and checking the workspace host key. Only public keys are accepted, at the gateway and at the workspace.

## Images

| Image | Contents |
|---|---|
| `images/gateway` | sshpiperd with the hatch plugin. Listens on 2222. |
| `images/workspace` | Debian with sshd, git, curl and bash, running as `hatch` (UID 1000) with home `/home/hatch`. sshd reads `/etc/hatch/sshd/sshd_config`, which you mount read-only from [images/workspace/sshd_config](images/workspace/sshd_config), with the host key in `/etc/hatch/host/` and the gateway's public key in `/etc/hatch/upstream/authorized_keys`. |

## Gateway configuration

| Variable | Default | Meaning |
|---|---|---|
| `HATCH_NAMESPACE` | required | Namespace holding the workspace Sandboxes. |
| `HATCH_WAKE_TIMEOUT` | `90s` | How long a login waits for a workspace to become ready. Keep it below `SSHPIPERD_LOGIN_GRACE_TIME` (`120s` in the image). |
| `HATCH_UPSTREAM_KEY` | `/etc/hatch/gateway/upstream_key` | Private key the gateway signs in to workspaces with. |
| `HATCH_WORKSPACE_HOST_KEY` | `/etc/hatch/gateway/workspace_host_key.pub` | The workspaces' public host key. |

The plugin uses its in-cluster service account, or `KUBECONFIG` outside a cluster. It needs `get`, `list`, `watch` and `patch` on `sandboxes.agents.x-k8s.io` in its namespace.

## Development

```sh
scripts/check.sh              # everything the check CI job runs
scripts/workspace-smoke.sh    # build the workspace image and test SSH against it (needs Docker)
```

## License

[Apache-2.0](LICENSE)
