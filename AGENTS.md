# AGENTS.md

hatch gives AI agents persistent Kubernetes workspaces that they reach over SSH through an sshpiper gateway.

Check everything CI checks: `scripts/check.sh`. `xfmt .` formats, and runs its linters, type checks and custom checks, which `xfmt.toml` lists. End to end on a throwaway kind cluster: `test/e2e/run.sh`. The workspace image's scripts (`images/workspace/`) in Docker: `scripts/workspace-smoke.sh`, with `HATCH_SMOKE_TAG` set when another run may share the `smoke` tag. `HATCH_E2E_GROUP=gateway|web|lifecycle` runs one of the groups CI runs in parallel.

These rules are hatch's own, and win over the shared rules of the `hl` plugin where they differ:

- **Releases.** Only a `v*` tag publishes images, the chart, or crew. A push to `main` publishes no image, unlike the plugin's deploy guide, because clusters install hatch from releases. Push a tag only when a maintainer asks for that release.
- **Pull requests.** Fill in this repository's template instead of the plugin's headings. CI refuses a change to shipped code without a `CHANGELOG.md` line or a `Changelog: none` trailer.

## Layout

- `api/`: the `User` CRD types. `cmd/`: each binary's flags and wiring.
- `internal/gateway/`: the SSH gateway plugin. `internal/api/`: the hatch API (MCP tools and web routes).
- `internal/control/`, `internal/workspace/`, `internal/idle/`, `internal/ci/`: pure rules. `internal/sandbox/`: the Kubernetes adapter.
- `internal/egress/`: the outbound proxy's pure rules; `internal/egress/proxy/`: its server.
- `internal/login/`, `internal/idler/`, `internal/activity/`, `internal/screen/`, `internal/computer/`: the other components.
- `web/`: the SvelteKit app. `images/`: Dockerfiles. `charts/hatch/`: the Helm chart.
- `action/`: the GitHub Action, and `hatch.sh`, the CI client it and `gitlab/hatch.yml` both run.
- `crew/`: the standalone agent-task runner, its own Go module; it must not import hatch (`crew-is-standalone` in `xfmt.toml`). hatch's task tools and the in-workspace runner use it.
- `docs/`: the docs site. `test/e2e/`: the kind test.
