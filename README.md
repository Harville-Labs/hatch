# hatch

[![CI](https://github.com/Harville-Labs/hatch/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/Harville-Labs/hatch/actions/workflows/ci.yml?query=branch%3Amain)
[![Release](https://img.shields.io/github/v/release/Harville-Labs/hatch?include_prereleases&sort=semver)](https://github.com/Harville-Labs/hatch/releases)
[![License](https://img.shields.io/github/license/Harville-Labs/hatch)](LICENSE)
[![Docs](https://img.shields.io/badge/docs-harville--labs.github.io%2Fhatch-blue)](https://harville-labs.github.io/hatch/)
[![Go](https://img.shields.io/github/go-mod/go-version/Harville-Labs/hatch)](go.mod)
[![Images](https://img.shields.io/badge/images-ghcr.io%2Fharville--labs%2Fhatch-blue)](https://github.com/orgs/Harville-Labs/packages?repo_name=hatch)

**Whole computers for your AI agents, on your Kubernetes cluster.**

Each hatch workspace is a persistent Linux machine with its own home directory, an optional Docker daemon, and an optional desktop for computer use. The Claude app, Codex, T3 Code, Grok Build (formerly Cursor), and other agent apps connect to it over SSH, so it shows up as one more remote machine next to your laptop. It can also register with each provider's own remote access, such as Claude's Remote Control, T3 Connect and OpenCode pairing, so you drive its agents from the provider's desktop and phone apps with no SSH at all. An exec-style sandbox gives an agent an API that runs one command at a time; a hatch workspace is a computer the agent logs in to, installs tools on, leaves programs running on, and comes back to. Workspaces sleep when idle and wake when you connect, and an MCP server lets agents create and manage their own.

![hatch architecture: your laptop or agent app reaches the gateway over SSH, the gateway wakes workspaces and pipes the session to each workspace pod, which runs in its own Kata VM](docs/assets/diagrams/architecture.svg)

## Why hatch

- **Plain SSH.** Any app or editor that opens a remote machine over SSH works, with no plugin. Codex, OpenCode and the major languages' toolchains are in the image; any other CLI agent installs into the workspace's home directory.
- **Remote Control from your phone.** A workspace can run each provider's remote access: Claude Code's Remote Control, Codex, T3 Code over T3 Connect, OpenCode, Antigravity CLI, and Scuttle. You pick it up from the Claude app, T3, OpenCode or antigravity.google.com on your phone or desktop, and one Claude Code login is shared across all your workspaces. See [Remote Control](https://harville-labs.github.io/hatch/use/remote-control/).
- **A web app.** Create and size workspaces, add SSH keys, set provider credentials, sign agents in and turn on Remote Control from a browser, or script the same API. See [Web app](https://harville-labs.github.io/hatch/use/web/).
- **Workspaces from CI.** A GitHub Actions or GitLab CI job creates a workspace with its own identity token, no stored secret, and deletes it when the job ends or hands it to a person. See [CI jobs](https://harville-labs.github.io/hatch/use/ci/).
- **A machine that keeps its state.** The home directory lives on a persistent volume. Packages, repositories, and agent sessions survive sleep and restarts.
- **Computer use.** A workspace can run a desktop. The agent sees a real screen, clicks, types, drags, and takes screenshots through `hatch-computer`, and you can watch or take over over VNC. See [Desktop in a workspace](https://harville-labs.github.io/hatch/use/desktop/).
- **Wake on connect.** An idle workspace suspends itself and frees its CPU and memory. The next `ssh` wakes it, and only after the client proves it holds the key.
- **A VM per workspace.** Each workspace runs under Kata Containers with its own kernel, gets no Kubernetes credentials, and reaches only DNS and the internet. A workspace's Docker daemon runs privileged inside that VM, not on the node.
- **An MCP server.** Agents create, resize, sleep, wake, and delete their workspaces, and build images, hand each other tasks, and set up their own account. It runs over the same SSH gateway with the same key, or over HTTPS with OAuth for clients such as claude.ai.
- **Fan-out from inside a workspace.** Each workspace gets its own MCP key, so an agent can start more workspaces for subtasks, as its owner and within the owner's quota.

hatch builds on [agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox) for the pods and [sshpiper](https://github.com/tg123/sshpiper) for the SSH proxy.

**Documentation: [harville-labs.github.io/hatch](https://harville-labs.github.io/hatch/)**, including [how a login works](https://harville-labs.github.io/hatch/how-it-works/) and [what hatch does and doesn't protect against](https://harville-labs.github.io/hatch/security/).

## Quick start

On a cluster with agent-sandbox v1.0.14, a VM RuntimeClass named `kata`, and a network plugin that enforces NetworkPolicy, from a clone of this repository at the release you install:

```sh
scripts/preflight.sh                                      # checks the cluster and says how to fix each problem
kubectl create namespace hatch
scripts/create-keys.sh hatch
helm install hatch oci://ghcr.io/harville-labs/charts/hatch --version 0.2.0 -n hatch
kubectl -n hatch apply -f user.yaml -f workspace.yaml   # edited copies of examples/
ssh -o IdentitiesOnly=yes -p 2222 dev@127.0.0.1           # after kubectl port-forward svc/hatch-gateway 2222:22
```

[Install](https://harville-labs.github.io/hatch/operate/install/) walks through each step. If someone already runs hatch for you, start with the [user quick start](https://harville-labs.github.io/hatch/use/quick-start/). Releases are tagged `vX.Y.Z` and publish images and a chart; see the [changelog](CHANGELOG.md).

## Development

```sh
xfmt .                        # format, and run every linter, type check and custom check
scripts/check.sh              # everything CI checks, including the tests and the strict docs build
scripts/generate.sh           # regenerate charts/hatch/crds after changing api/
scripts/diagrams.sh           # render docs/assets/diagrams/*.excalidraw to SVG (needs Node 22.18+)
scripts/workspace-smoke.sh    # build the workspace image and test SSH against it (needs Docker)
test/e2e/run.sh               # kind cluster end to end (needs Docker, kind, kubectl, helm, go, jq)
uv run --group docs zensical serve   # preview the docs at http://localhost:8000
```

[AGENTS.md](AGENTS.md) has the layout; `xfmt.toml` lists the rules each change must keep. [CONTRIBUTING.md](CONTRIBUTING.md) says how to set up and send a change.

## License

[Apache-2.0](LICENSE)
