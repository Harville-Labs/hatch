# AGENTS.md

Guide for AI coding agents and the humans reviewing their work in this repository. The shared standards (the `AGENTS.md` of the hl agents plugin) apply too. This file adds to them and can tighten them; it departs from one only where it names the rule and why.

## What this repo is

hatch makes Kubernetes pods usable as SSH hosts for coding agents: an sshpiper gateway plugin that wakes agent-sandbox `Sandbox` pods and pipes SSH to them. Open source (Apache-2.0).

## Commands

```sh
scripts/check.sh                      # everything the check CI job runs: file length, gofmt, go vet, go test
go test ./internal/gateway/ -run Wake # one package or test
gofmt -w .                            # apply formatting
scripts/workspace-smoke.sh            # build the workspace image and prove key-only SSH, sftp and forwarding (needs Docker)
docker build -f images/gateway/Dockerfile .   # build the gateway image; runs go vet and go test too
```

The gateway can't run without a cluster: the plugin needs the agent-sandbox API.

## Layout

| Path | Owns | Must not |
|---|---|---|
| `cmd/hatch-plugin/` | Flags, environment, key files, kubeconfig; wiring | Hold logic. It is the only code that reads the environment. |
| `internal/workspace/` | Pure rules: username parsing, `Decide(Observation, key) Action`, key matching | Import Kubernetes or sshpiper packages, or do I/O. |
| `internal/sandbox/` | Kubernetes adapter: Sandbox to `Observation`, resume patch, watch until settled | Make login decisions. |
| `internal/gateway/` | The login flow and the sshpiper plugin config | Talk to Kubernetes except through its `Sandboxes` interface. |
| `images/gateway/` | sshpiperd plus the hatch plugin | Ship other sshpiper plugins. |
| `images/workspace/` | Workspace image and the `sshd_config` hatch mounts read-only at `/etc/hatch/sshd/` | Bake in an sshd config, host key or authorized keys. |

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
| Base images are pinned by tag and digest. | Review |

## Things not to do

- Don't fork agent-sandbox or sshpiper. Use their published APIs, and send upstream the changes hatch needs.
- Don't add a password, keyboard-interactive or none callback to the plugin, even for debugging.
- Don't build the Sandbox fake from `fake.NewClientset`: it can't map the `sandboxes` resource. Use `fake.NewSimpleClientset` and `Tracker().Create` with the explicit resource, as `internal/sandbox/sandbox_test.go` does.
