# AGENTS.md

Guide for AI coding agents and the humans reviewing their work in this repository. The shared standards (the `AGENTS.md` of the hl agents plugin) apply too. This file adds to them and can tighten them; it departs from one only where it names the rule and why.

## What this repo is

hatch makes Kubernetes pods usable as SSH hosts for coding agents: an sshpiper gateway plugin that wakes agent-sandbox `Sandbox` pods and pipes SSH to them. Open source (Apache-2.0).

## Commands

```sh
scripts/check.sh                      # everything the check CI job runs: file length, gofmt, go vet, go test, helm lint
go test ./internal/gateway/ -run Wake # one package or test
gofmt -w .                            # apply formatting
scripts/workspace-smoke.sh            # build the workspace image and prove key-only SSH, sftp and forwarding (needs Docker)
docker build -f images/gateway/Dockerfile .   # build the gateway image; runs go vet and go test too
test/e2e/run.sh                       # kind cluster + agent-sandbox + chart; proves ssh, sftp, wake from Suspended, key refusal (needs Docker, kind, kubectl, helm)
HATCH_E2E_KEEP=1 test/e2e/run.sh      # same, and keep the kind cluster for debugging
```

The gateway can't run without a cluster: the plugin needs the agent-sandbox API. `test/e2e/run.sh` is the way to run it; never point it at a real cluster.

## Layout

| Path | Owns | Must not |
|---|---|---|
| `cmd/hatch-plugin/` | Flags, environment, key files, kubeconfig; wiring | Hold logic. It is the only code that reads the environment. |
| `internal/workspace/` | Pure rules: username parsing, `Decide(Observation, key) Action`, key matching | Import Kubernetes or sshpiper packages, or do I/O. |
| `internal/sandbox/` | Kubernetes adapter: Sandbox to `Observation`, resume patch, watch until settled | Make login decisions. |
| `internal/gateway/` | The login flow and the sshpiper plugin config | Talk to Kubernetes except through its `Sandboxes` interface. |
| `images/gateway/` | sshpiperd plus the hatch plugin | Ship other sshpiper plugins. |
| `images/workspace/` | Workspace image | Bake in an sshd config, host key or authorized keys. |
| `charts/hatch/` | Gateway Deployment, Service, RBAC, and the workspace `sshd_config` (`files/sshd_config`, served as ConfigMap `hatch-workspace-sshd`) | Create key Secrets: Helm can't write OpenSSH public keys. |
| `scripts/create-keys.sh` | The `hatch-gateway-keys` and `hatch-workspace-keys` Secrets, made once per namespace before install | Overwrite existing keys. |
| `examples/workspace.yaml` | The reference workspace Sandbox; the e2e test applies it | Drift from what `test/e2e/run.sh` proves. |
| `test/e2e/` | The kind end-to-end test (CI `e2e` job) | Touch any cluster but its own kind cluster. |

## Invariants

| Rule | Enforced by |
|---|---|
| Logins use public keys only. The plugin registers no password, keyboard-interactive or none callback. | `TestPluginOffersPublicKeyAuthOnly` in `internal/gateway/plugin_test.go` |
| The workspace sshd refuses passwords, keyboard-interactive and root. | `scripts/workspace-smoke.sh` (CI `images` job) |
| A login is refused before anything wakes unless the Sandbox exists, is labeled `hatch.harville.dev/workspace=true`, and lists the key in `hatch.harville.dev/authorized-keys`. A listed key with options does not authorize. | `TestDecide`, `TestConnectRefusesWithoutWaking` |
| Usernames are DNS-1123 labels before any API call. | `workspace.ParseName`, `TestParseName` |
| Waiting for a workspace watches the Sandbox and stops at `HATCH_WAKE_TIMEOUT`. | `TestAwait*`, `TestConnectTimesOutWhenWorkspaceNeverBecomesReady` |
| The gateway pins the workspace host key. | `assertHostKeyPinned` in `internal/gateway/gateway_test.go` |
| `SSHPIPERD_LOGIN_GRACE_TIME` stays above `HATCH_WAKE_TIMEOUT`, or sshpiperd drops logins that are still waking. | Not checked: the image sets 120s against a 90s default. Keep them in step by hand. |
| The gateway's Role grants only `get`, `list`, `watch` and `patch` on `sandboxes`, in its own namespace. | Review of `charts/hatch/templates/role.yaml` |
| The workspace mounts `authorized_keys` by `subPath`. A whole Secret volume's directory is group-writable under `fsGroup`, and sshd's StrictModes then refuses every key. | `test/e2e/run.sh` (CI `e2e` job) |
| Base images are pinned by tag and digest. | Review |
| Images reach `ghcr.io/harville-labs/hatch/{gateway,workspace}` only from `main`, after check, images and e2e pass. | CI `publish` job |

## Things not to do

- Don't fork agent-sandbox or sshpiper. Use their published APIs, and send upstream the changes hatch needs.
- Don't add a password, keyboard-interactive or none callback to the plugin, even for debugging.
- Don't build the Sandbox fake from `fake.NewClientset`: it can't map the `sandboxes` resource. Use `fake.NewSimpleClientset` and `Tracker().Create` with the explicit resource, as `internal/sandbox/sandbox_test.go` does.
