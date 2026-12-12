# hatch

hatch turns Kubernetes pods into SSH hosts for coding agents. Point the Claude app, Codex, or your editor at `ssh <workspace>@<gateway>` and the agent runs in a pod in your cluster instead of on your laptop. A workspace can stay up all the time, or sleep and wake when you connect. Its home directory survives either way.

hatch builds on [agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox) for the pods and [sshpiper](https://github.com/tg123/sshpiper) for the SSH proxy. [docs/architecture.md](docs/architecture.md) explains how they fit together.

## Status

In development. Nothing is released yet.

## Development

```sh
scripts/check.sh    # everything CI runs
```

## License

[Apache-2.0](LICENSE)
