# hatch

hatch turns Kubernetes pods into SSH hosts for coding agents. Point the Claude app, Codex, or your editor at `ssh <workspace>@<gateway>` and the agent runs in a pod in your cluster instead of on your laptop. A workspace can stay up all the time, or sleep and wake when you connect. Its home directory survives either way. Agents manage their own workspaces through an MCP server, reached over the same SSH gateway or over HTTPS with OAuth for clients such as claude.ai.

hatch builds on [agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox) for the pods and [sshpiper](https://github.com/tg123/sshpiper) for the SSH proxy. Releases are tagged `vX.Y.Z` and publish images and a chart; see the [changelog](CHANGELOG.md) and [releases](https://github.com/Harville-Labs/hatch/releases).

**Documentation: [harville-labs.github.io/hatch](https://harville-labs.github.io/hatch/)**

## Quick start

On a cluster with agent-sandbox v1.0.14, a VM RuntimeClass named `kata`, and a network plugin that enforces NetworkPolicy, from a clone of this repository at the release you install:

```sh
kubectl create namespace hatch
scripts/create-keys.sh hatch
helm install hatch oci://ghcr.io/harville-labs/charts/hatch --version 0.1.0 -n hatch
kubectl -n hatch apply -f user.yaml -f workspace.yaml   # edited copies of examples/
ssh -o IdentitiesOnly=yes -p 2222 dev@127.0.0.1           # after kubectl port-forward svc/hatch-gateway 2222:22
```

[Install](https://harville-labs.github.io/hatch/operate/install/) walks through each step, and [Security](https://harville-labs.github.io/hatch/security/) says what hatch does and doesn't protect against.

## Development

```sh
scripts/check.sh              # everything the check CI job runs, including the strict docs build
scripts/generate.sh           # regenerate charts/hatch/crds after changing api/
scripts/workspace-smoke.sh    # build the workspace image and test SSH against it (needs Docker)
test/e2e/run.sh               # kind cluster end to end (needs Docker, kind, kubectl, helm, go, jq)
uv run --group docs zensical serve   # preview the docs at http://localhost:8000
```

The docs are Markdown in `docs/`, built with [Zensical](https://zensical.org) from `zensical.toml`. [AGENTS.md](AGENTS.md) has the layout and the rules each change must keep. [CONTRIBUTING.md](CONTRIBUTING.md) says how to set up and send a change.

## License

[Apache-2.0](LICENSE)
