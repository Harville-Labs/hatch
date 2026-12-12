# Changelog

All notable changes to hatch are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Before 1.0, a minor version may break compatibility. Every such change is marked **Breaking**.

## [Unreleased]

hatch has no release yet. The first release, 0.1.0, will hold everything below. Breaking changes are relative to earlier builds of `main`.

### Added

- An sshpiper gateway plugin that authorizes SSH logins to agent-sandbox `Sandbox` workspaces, wakes a suspended workspace, waits until it is ready, and pipes the connection to its sshd. It accepts public keys only. ([#13](https://github.com/Harville-Labs/hatch/pull/13))
- A key-only workspace image that runs sshd as `hatch` on port 2222, with sftp and TCP forwarding. ([#13](https://github.com/Harville-Labs/hatch/pull/13))
- The Helm chart, `scripts/create-keys.sh` for the key Secrets, the reference workspace in `examples/workspace.yaml`, and a kind end-to-end test. Images publish to `ghcr.io/harville-labs/hatch` from `main`. ([#15](https://github.com/Harville-Labs/hatch/pull/15))
- The `User` CRD (`hatch.harville.dev/v1alpha1`). A User holds SSH keys and quotas, and owns the workspaces whose `hatch.harville.dev/owner` label names it. ([#16](https://github.com/Harville-Labs/hatch/pull/16))
- Workspace isolation on by default: a NetworkPolicy that admits only the gateway, and ValidatingAdmissionPolicies that refuse ServiceAccount tokens, host namespaces, `hostPath`, and privileged pods outside `isolation.runtimeClassName` (default `kata`). The chart refuses an empty runtime class unless `isolation.allowRunc` is true. ([#17](https://github.com/Harville-Labs/hatch/pull/17))
- Docker workspaces: `examples/workspace-docker.yaml` runs a Docker daemon in a privileged sidecar with a pod-local socket, admitted only under the VM runtime. ([#20](https://github.com/Harville-Labs/hatch/pull/20))
- The hatch API: an MCP server over SSH, reached as the reserved user `hatch`, with tools to create, request, list, update, and delete the caller's workspaces within their quota. ([#22](https://github.com/Harville-Labs/hatch/pull/22))
- Idle suspension: `hatch-idler` suspends a workspace idle past `idler.timeout` or its `hatch.harville.dev/idle-timeout` annotation. The workspace image reports its own idle time on port 8222. ([#21](https://github.com/Harville-Labs/hatch/pull/21))
- `build_image` and `build_status`: build a workspace image from a Dockerfile based on `images.buildBase`, in an isolated Job, and push it to `images.buildRepository`. ([#23](https://github.com/Harville-Labs/hatch/pull/23))
- `workspaces.maxRequestTTL` (default `24h`) caps the `ttl` of `request_workspace`. ([#27](https://github.com/Harville-Labs/hatch/pull/27))
- MCP over Streamable HTTP with OAuth bearer tokens, for clients that can't run `ssh`. It is off unless `api.http.enabled` is set with an issuer and audience. A User maps a token's issuer and subject with `spec.oidc`. ([#48](https://github.com/Harville-Labs/hatch/pull/48))
- A docs site at <https://harville-labs.github.io/hatch/>. ([#49](https://github.com/Harville-Labs/hatch/pull/49))
- The workspace image runs coding-agent CLIs: it adds Node.js 26 LTS, Python with uv, tmux, ripgrep, fd, jq, build tools, and an editor, and npm installs global packages into `~/.local`. `~/.local/bin` and `~/.opencode/bin` are on `PATH` in every SSH session, including a non-interactive `ssh ws cmd`, so agents installed with their official installers run from remote launchers such as the Codex app and T3 Code. The image is about 2.5 times larger. ([#63](https://github.com/Harville-Labs/hatch/pull/63))
- Tag-driven releases: a `vX.Y.Z` tag publishes images tagged with it, the chart at `oci://ghcr.io/harville-labs/charts/hatch` with its version and every hatch image pinned to the release, and a GitHub release with this file's notes. `hatch-api --version` prints the version it was built from. ([#56](https://github.com/Harville-Labs/hatch/pull/56))
- Images for `linux/arm64` alongside `linux/amd64`. [Prerequisites](https://harville-labs.github.io/hatch/operate/prerequisites/#arm64-nodes) lists what arm64 nodes need for Kata. ([#62](https://github.com/Harville-Labs/hatch/pull/62))
- Provider credentials: the keys of Secret `hatch-env-<user>` are environment variables in every SSH session in that User's workspaces, including a non-interactive `ssh ws cmd`. The Secret is mounted, not put in the pod's environment, so changes reach new sessions without a restart, and the Sandbox holds only its name. Admission refuses a pod, Sandbox, or warm pool template that would hand one User's Secret to another. Workspaces created before this change and warm pool workspaces don't get credentials. ([#67](https://github.com/Harville-Labs/hatch/pull/67))
- Setup guides for 19 agent harnesses, from Claude Code and Codex to Aider and Zed, with a comparison table and a guide to leaving an agent running. Each step says whether it was tested. ([#69](https://github.com/Harville-Labs/hatch/pull/69))
- Desktop workspaces: `create_workspace` with `"desktop": true`, or `examples/workspace-desktop.yaml`, adds an unprivileged `desktop` sidecar from the new `ghcr.io/harville-labs/hatch/desktop` image. It runs an X display that apps in the workspace open on, with VNC and noVNC on the pod's loopback for an SSH port forward. The workspace image adds `hatch-computer`, an MCP server for computer use (screenshot, zoom, pointer, clicks, drag, scroll, keys, typing), with `xdotool`, `xterm`, and the X utilities. The new `screenshot_workspace` tool returns a desktop's screen, and the workspace NetworkPolicy lets only the hatch API reach its port 8223. ([#71](https://github.com/Harville-Labs/hatch/pull/71))
- Monitoring: the gateway, API and idler serve Prometheus metrics on port 9090 (workspaces by owner and state, quota used against allowed, logins and refusals by reason, wake time, SSH sessions, MCP tool calls, refused tokens, builds and idler suspensions), with no key, token or workspace content in any label. The chart can add a PodMonitor, a Grafana dashboard and alert rules, all off by default. `logging.format` sets text or JSON logs and `logging.level` the level for every component. See [Monitoring](https://harville-labs.github.io/hatch/operate/monitoring/). ([#72](https://github.com/Harville-Labs/hatch/pull/72))

### Changed

- hatch is licensed under Apache-2.0. ([#10](https://github.com/Harville-Labs/hatch/pull/10))
- **Breaking:** the `hatch.harville.dev/authorized-keys` annotation is gone. A login is authorized only by a key in the owner User's `spec.sshKeys`. Create a User for each person, and label each Sandbox with `hatch.harville.dev/owner`. ([#16](https://github.com/Harville-Labs/hatch/pull/16))
- **Breaking:** each workspace has its own host key, made on first start and kept on its home volume. The gateway pins each workspace's key in its `hatch.harville.dev/host-key` annotation on the first login. The shared workspace host key is gone from `scripts/create-keys.sh`, the example workspace, and the sshd config, and the gateway's `--workspace-host-key` flag and `HATCH_WORKSPACE_HOST_KEY` variable are removed. ([#18](https://github.com/Harville-Labs/hatch/pull/18))
- **Breaking:** builds push to `<images.buildRepository>/<owner>`, not to `images.buildRepository` itself. Images pushed to the old path no longer pass the image check. Rebuild them with `build_image`. ([#28](https://github.com/Harville-Labs/hatch/pull/28))
- The hatch API's Role can `list` Users, to find the User a token maps to. ([#48](https://github.com/Harville-Labs/hatch/pull/48))
- **Breaking:** a workspace's pod template carries the `hatch.harville.dev/owner` label too, and admission refuses a Sandbox whose two owner labels differ. To move a workspace to another User, change both labels and its `env` volume's Secret together. ([#67](https://github.com/Harville-Labs/hatch/pull/67))
- The gateway, API and idler have HTTP liveness and readiness probes on their metrics port, and default resources: memory limits of 256Mi for the gateway and API and 128Mi for the idler, and no CPU limit. NetworkPolicies, on by default through `metrics.networkPolicy.enabled`, admit their metrics port only from the `monitoring` namespace. ([#72](https://github.com/Harville-Labs/hatch/pull/72))

### Security

- A suspended workspace wakes only after the client proves it holds the key: the gateway waits for the second consecutive offer of one key, which sshpiperd makes only after it verifies the signature. ([#16](https://github.com/Harville-Labs/hatch/pull/16))
- A User can run only their own builds, pinned by digest. Before, any User could run any image under `images.buildRepository`, including another User's build. ([#28](https://github.com/Harville-Labs/hatch/pull/28))
- A `request_workspace` whose label patch fails now deletes its SandboxClaim. Before, it left a workspace that no quota counted. The new `ttl` cap stops a caller from holding a claimed workspace indefinitely. ([#27](https://github.com/Harville-Labs/hatch/pull/27))
- Dependencies are kept current by Renovate, and `scripts/check.sh` runs govulncheck. Building from source needs Go 1.27.5, which fixes standard library vulnerabilities reachable from hatch. ([#54](https://github.com/Harville-Labs/hatch/pull/54))
- Published images are signed keylessly with cosign and carry an SBOM and SLSA provenance. [Verify images](https://harville-labs.github.io/hatch/operate/verify/) gives the `cosign verify` command. ([#60](https://github.com/Harville-Labs/hatch/pull/60))

[Unreleased]: https://github.com/Harville-Labs/hatch/commits/main
