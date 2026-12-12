# AGENTS.md

Guide for AI coding agents and the humans reviewing their work in this repository. The shared standards (the `AGENTS.md` of the hl agents plugin) apply too. This file adds to them and can tighten them; it departs from one only where it names the rule and why.

## What this repo is

hatch makes Kubernetes pods usable as SSH hosts for coding agents: an sshpiper gateway plugin that wakes agent-sandbox `Sandbox` pods and pipes SSH to them. Open source (Apache-2.0).

## Commands

```sh
scripts/check.sh                      # everything the check CI job runs: file length, cited test names exist, actions pinned by SHA, gofmt, CRDs up to date, go vet, govulncheck, go test, helm lint, chart packages for a release, strict docs build (needs uv)
uv run --locked --group docs zensical build --strict --clean   # build the docs site into site/; fails on a broken link or anchor
uv run --group docs zensical serve    # preview the docs at http://localhost:8000
scripts/release.sh chart v0.1.0 dist  # package the chart as the release workflow does: version, appVersion and workspace image set to the tag
scripts/release.sh notes v0.1.0       # print CHANGELOG.md's section for a release; fails if it's missing
scripts/generate.sh                   # regenerate charts/hatch/crds from the Go types in api/ (controller-gen, pinned as a go tool)
go test ./internal/gateway/ -run Wake # one package or test
gofmt -w .                            # apply formatting
scripts/workspace-smoke.sh            # build the workspace image and prove key-only SSH, sftp, forwarding, its tools, and PATH in every kind of session (needs Docker)
docker build -f images/gateway/Dockerfile .   # build the gateway image; runs go vet and go test too
test/e2e/run.sh                       # kind cluster + agent-sandbox + chart; proves ssh, sftp, wake from Suspended, key refusal, network and admission isolation, Docker workspaces, desktop workspaces with every computer-use action and screenshot_workspace, the MCP tools over SSH and over HTTP with OAuth, agent CLIs installed and run over non-interactive ssh, a User's credentials reaching only their sessions, idle suspension, and metrics, probes, JSON logs and the alert rules (needs Docker, kind, kubectl, helm, go, jq)
HATCH_E2E_KEEP=1 test/e2e/run.sh      # same, and keep the kind cluster for debugging
```

The gateway and the hatch API can't run without a cluster: they need the agent-sandbox API and the `User` CRD. `test/e2e/run.sh` is the way to run it; never point it at a real cluster.

## Layout

| Path | Owns | Must not |
|---|---|---|
| `api/v1alpha1/` | The `User` type (`hatch.harville.dev`), with kubebuilder markers that generate its CRD | Hold logic. |
| `cmd/hatch-plugin/`, `cmd/hatch-api/`, `cmd/hatch-idler/`, `cmd/hatch-activity/`, `cmd/hatch-desktop/`, `cmd/hatch-computer/`, `cmd/internal/kubeconfig/`, `cmd/internal/flags/` | Flags, environment, key and config files, kubeconfig; wiring for the gateway plugin, the hatch API, the idler, the in-workspace activity reporter, the desktop's screenshot server and the in-workspace computer-use MCP server | Hold logic. They are the only code that reads the environment. |
| `internal/telemetry/` | Log format and level parsing, the metrics registry, and the server for `/metrics`, `/healthz` and `/readyz`; `telemetrytest` reads metrics back in tests. Each component defines its own metrics (`gateway.Metrics`, `api.Metrics` and `api.Inventory`, `idler.Metrics`) where its events happen | Define a component's metrics. |
| `internal/workspace/` | Pure rules: username parsing and the reserved name `hatch`, `Decide(Observation, Login) Action`, key parsing and matching, `KeyOwner` | Import Kubernetes or sshpiper packages, or do I/O. |
| `internal/control/` | Pure rules for the MCP tools: tool inputs and their parsing, image allow-list, sizes, quota math (`Admit`), rendering a workspace (with its owner's `hatch-env-<user>` volume) or a build Job from the chart's templates, the Dockerfile base check, views and the `~/.ssh/config` entry | Call Kubernetes or do I/O. |
| `internal/sandbox/` | Kubernetes adapter: Sandbox plus its owner `User` to `Observation`, resume patch, watch until settled; `Fleet`, the API's reads and writes of Sandboxes and SandboxClaims; `Builds`, the API's build Jobs and their pods' logs and results; `IdleFleet`, which lists workspaces with their pod IPs and suspends them for the idler | Make login, ownership or quota decisions. |
| `internal/api/` | The hatch API: the tool operations for one caller (`Service`), the MCP tool registry, and the two servers that carry MCP: SSH from the gateway, and Streamable HTTP with OIDC bearer tokens | Talk to Kubernetes except through its `Fleet` and `Builds` interfaces. |
| `internal/screen/` | Reading the desktop's X display: its size, the pointer, and its pixels as PNG; the screenshot handler the desktop sidecar serves on 8223 | Send input. |
| `internal/computer/` | `hatch-computer`: `Plan(Input, size) Step`, the pure mapping from a computer tool call to xdotool arguments or a capture, and the MCP server that carries a Step out on a `Desktop` | Pass anything but key names, numbers and `--`-guarded text to xdotool. |
| `internal/oidctest/` | A test OpenID Connect issuer that mints tokens, for the unit tests and the e2e test's `test/e2e/oidc` | Ship in an image. |
| `internal/idle/` | Pure idle rules: `/proc/<pid>/stat` parsing, `Busy(prev, cur, baseline)`, idle timeouts and `Limit`, the activity report's wire format | Import Kubernetes packages, or do I/O. |
| `internal/activity/` | The reporter inside a workspace: samples an injected `/proc` and serves how long the workspace has been idle | Talk to Kubernetes. |
| `internal/idler/` | The idler's rounds, and the probe that reads a workspace's report | Talk to Kubernetes except through its `Fleet` interface. |
| `internal/gateway/` | The login flow, the sshpiper plugin config, and which key each connection offered last | Talk to Kubernetes except through its `Sandboxes` interface. |
| `images/gateway/` | sshpiperd plus the hatch plugin, and `hatch-idler`, which the chart runs as its own Deployment | Ship other sshpiper plugins. |
| `images/desktop/` | The desktop sidecar: `start.sh` runs Xvnc (display `:0` on `/tmp/.X11-unix`, VNC on loopback 5900), Openbox, websockify with noVNC (loopback 6080) and `hatch-desktop` (8223) | Run as root, listen beyond loopback except 8223, or need privilege. |
| `images/api/` | The hatch API binary on distroless | Run as root. |
| `images/workspace/` | Workspace image: tini runs `hatch-activity`, which runs `start.sh` and so sshd. The runtimes agent CLIs need, `hatch-computer` and the X client tools it drives, and `profile.sh`, which every SSH session sources. Built from the repository root. | Bake in an sshd config, host key, authorized keys, `sudo`, or agent CLIs (they install into the home volume). |
| `charts/hatch/` | Gateway, hatch API and idler Deployments, Services, RBAC, the API's settings and the one workspace template it builds from (`files/workspace.yaml`) and the image build Job (`files/build.yaml`), both served in ConfigMap `hatch-api`, the `User` CRD (`crds/`, generated from `api/`; never edit by hand), the workspace `sshd_config` (`files/sshd_config`, served as ConfigMap `hatch-workspace-sshd`), and workspace isolation: NetworkPolicy and ValidatingAdmissionPolicies | Create key Secrets: Helm can't write OpenSSH public keys. |
| `scripts/release.sh` | Turning a `v*` tag into the packaged chart (version, appVersion and workspace image pinned to the tag) and the release notes from `CHANGELOG.md`; the CI `release` job runs it | Push, tag or publish anything. |
| `scripts/create-keys.sh` | The `hatch-gateway-keys`, `hatch-workspace-keys` and `hatch-api-keys` Secrets, made once per namespace before install | Overwrite existing keys, or make a workspace host key: each workspace makes its own. |
| `examples/workspace.yaml`, `examples/workspace-docker.yaml`, `examples/workspace-desktop.yaml`, `examples/user.yaml` | The reference workspace Sandbox, the same with its own Docker daemon, the same with a desktop, and their owner User; the e2e test applies all four | Drift from what `test/e2e/run.sh` proves. |
| `docs/`, `zensical.toml`, `pyproject.toml`, `uv.lock` | The user, operator and security docs, published to GitHub Pages by `.github/workflows/ci.yml` on `main`; Zensical pinned by `uv.lock` | Document a behavior, value or command the code, chart or e2e test doesn't have. Say what wasn't run. |
| `CHANGELOG.md` | User-visible changes in Keep a Changelog form. Each PR with one adds a line under `## [Unreleased]`, under its Keep a Changelog heading (Added, Changed, Removed, Fixed, Security); a change that breaks values, the CRD, or a client starts with **Breaking:**. Releases rename `[Unreleased]` to the version and read that section. | Rewrite a released section. |
| `test/e2e/` | The kind end-to-end test (CI `e2e` job); `isolation.sh` holds its isolation checks, `docker.sh` its Docker workspace checks, `desktop.sh` its desktop and computer-use checks, `mcp.sh` its MCP checks, `idle.sh` its idle checks, `build.sh` its image build checks (with `kind.yaml` and a registry beside the cluster), `agents.sh` its agent CLI checks, `env.sh` its credentials checks, `http.sh` its MCP-over-HTTP checks against the test issuer in `oidc/`, `metrics.sh` its metrics, probe, log and alert rule checks, and `mcp/` the MCP client they use. `test/prometheus/` holds the promtool tests of the chart's alert rules | Touch any cluster but its own kind cluster. |

## Invariants

| Rule | Enforced by |
|---|---|
| Logins use public keys only. The plugin registers no password, keyboard-interactive or none callback. | `TestPluginOffersPublicKeyAuthOnlyAndVerifiesHostKeys` in `internal/gateway/plugin_test.go` |
| `~/.local/bin` and `~/.opencode/bin` are on `PATH` in interactive, non-interactive and login SSH sessions. A non-interactive `ssh ws cmd` reads only `/etc/bash.bashrc`, so the image sources `profile.sh` from there as well as from `/etc/profile.d`. | `scripts/workspace-smoke.sh`; `prove_agents` in `test/e2e/agents.sh` |
| The stock workspace image's sshd refuses passwords, keyboard-interactive and root. A built image or a workspace's own process can replace that sshd, so tenant isolation rests on gateway auth and the gateway-only NetworkPolicy, not on it. | `scripts/workspace-smoke.sh` (CI `images` job); `prove_isolation` in `test/e2e/isolation.sh` |
| A login is refused before anything wakes unless the Sandbox exists, is labeled `hatch.harville.dev/workspace=true`, and its `hatch.harville.dev/owner` label names a `User` whose `spec.sshKeys` holds the key. A key line with options never authorizes. | `TestDecide`, `TestObserveOwner`, `TestParseKeys`, `TestConnectRefusesWithoutWaking`, `TestUserSSHKeyPattern` |
| A suspended workspace wakes only after the client signs with its key. sshpiperd calls `PublicKeyCallback` for unsigned key queries too, so the plugin wakes only on the second consecutive offer of one user and key on a connection, which sshpiperd makes only after verifying a signature. A client offering several keys never makes two consecutive offers, so it can't wake a workspace; don't relax the rule to fix that, because an attacker can interleave keys the same way. | `TestDecide`, `TestConnectWakesOnlyAfterTheSameKeyIsOfferedTwiceInARow`. The sshpiperd behavior it rests on (one-entry key cache, plugin errors become partial success) was read from v1.6.3: recheck it when you bump sshpiperd. |
| Only an administrator changes Users. The gateway and the API read them; nothing in hatch writes them. | The chart's gateway Role grants only `get`, `list` and `watch`, and the API's Role only `get` and `list`, on `users.hatch.harville.dev` |
| The gateway doesn't read quotas. The MCP server enforces them on create, request and update, and refuses only a change that raises a total past the quota. `get_quota` reports usage with the same sum (`control.UsageOf`) that `Admit` checks. | `TestAdmit`, `TestCreateRefusesWhatTheCallerMayNotHave`, `TestGetQuotaReportsWhatAdmitCounts`, `test/e2e/mcp.sh` |
| The username `hatch` reaches the hatch API, as the one User whose keys hold the client's key. No workspace may take the name. | `TestConnectRoutesTheReservedUserToTheAPIAsTheKeysOwner`, `TestKeyOwner`, `TestParseCreate` |
| The API accepts only the gateway's upstream key and serves only MCP sessions, and the gateway accepts only the API host key in `hatch-gateway-keys`. | `TestOnlyTheGatewayKeyMayConnect`, `TestACommandIsRefused`, `TestVerifyHostKeyPinsTheAPIToItsConfiguredKey` |
| The HTTP endpoint acts as the one User whose `spec.oidc` is the token's issuer and subject. It refuses a token with a bad signature, another issuer or audience, or a past expiry, and an identity no User or two Users map, all with the same 401 and a `WWW-Authenticate` that points at the resource metadata. It checks tokens and issues none. | `TestHTTPRefusesEveryBadTokenAlike`, `TestHTTPActsAsTheUserTheTokenMapsTo`, `TestIdentityOwner`, `prove_http` in `test/e2e/http.sh` |
| The HTTP endpoint never logs a token, and logs why it refused one only at debug level. Request bodies stop at 1 MiB. | Review of `internal/api/httpserver.go`; `TestHTTPRefusesABodyOverTheLimit` |
| `spec.oidc` needs an issuer URL and a non-empty subject. | `TestUserOIDCNeedsAnIssuerURLAndASubject` |
| A size sets the workspace container's CPU and memory requests and limits; requests default to the limits and may not exceed them. Quota counts limits. | `TestEverySizeSetsTheWorkspacesRequestsAndLimits`, `TestParseConfigRefusesSettingsTheAPICantUse`, `TestAdmit`, `prove_mcp` in `test/e2e/mcp.sh` |
| Every tool acts only on the caller's workspaces, and reports another User's as missing. | `control.Owns`, `TestAnotherUsersWorkspaceIsInvisible`, `test/e2e/mcp.sh` |
| A workspace the API renders for `ada` from `charts/hatch/files/workspace.yaml`, which holds every optional sidecar (`control.Docker`, `control.Desktop`), is `examples/workspace.yaml` with none, `examples/workspace-docker.yaml` with `docker`, and `examples/workspace-desktop.yaml` with `desktop`. | `TestExampleWorkspacesMatchTheChartTemplate` |
| A User's credentials are the keys of Secret `hatch-env-<user>`, mounted read-only at `/etc/hatch/env` in that User's workspaces only and exported by `profile.sh` in every SSH session. The Sandbox names the Secret, never its values; no tool input can name one. Admission refuses a pod using `hatch-env-<user>` without `hatch.harville.dev/owner=<user>`, a Sandbox whose pod template owner differs from its own, and a SandboxTemplate with either. | `TestAWorkspaceMountsOnlyItsOwnersEnvironmentSecret`, `scripts/workspace-smoke.sh`, `prove_env` in `test/e2e/env.sh` |
| The API's Role grants only Sandbox, SandboxClaim and Job writes (Jobs: `create` only), warm pool and template `get`, User `get` and `list`, pod `list` and `pods/log` `get`, in its own namespace. | Review of `charts/hatch/templates/api-role.yaml` |
| `charts/hatch/crds/` matches `api/`. | `scripts/check.sh` regenerates and diffs |
| Usernames are DNS-1123 labels before any API call. | `workspace.ParseName`, `TestParseName` |
| Waiting for a workspace watches the Sandbox and stops at `HATCH_WAKE_TIMEOUT`. | `TestAwait*`, `TestConnectTimesOutWhenWorkspaceNeverBecomesReady` |
| Each workspace has its own host key. The first login pins it in the Sandbox's `hatch.harville.dev/host-key` annotation; later logins require it, and only deleting the annotation re-pins. | `TestCheckHostKey`, `TestVerifyHostKeyPinsTheFirstKeyAndThenRequiresIt`, `TestPinHostKeyNeverReplacesAPin`, `TestPluginOffersPublicKeyAuthOnlyAndVerifiesHostKeys`, `test/e2e/run.sh` |
| `SSHPIPERD_LOGIN_GRACE_TIME` stays above `HATCH_WAKE_TIMEOUT`, or sshpiperd drops logins that are still waking. | Not checked: the image sets 120s against a 90s default. Keep them in step by hand. |
| The gateway's Role grants only `get`, `list`, `watch` and `patch` on `sandboxes`, in its own namespace. | Review of `charts/hatch/templates/role.yaml` |
| The workspace mounts `authorized_keys` by `subPath`. A whole Secret volume's directory is group-writable under `fsGroup`, and sshd's StrictModes then refuses every key. | `test/e2e/run.sh` (CI `e2e` job) |
| Workspace pods reach only DNS and the internet, and accept only the gateway on 2222, the idler on 8222, and the hatch API on 8223 (desktop screenshots). The Kubernetes API, nodes, the metadata address and other workspaces are unreachable. | `prove_isolation` in `test/e2e/isolation.sh`, against an unlabeled control pod that can reach them |
| In the release namespace, admission refuses ServiceAccount tokens and a missing VM runtime on workspace pods, host namespaces and `hostPath` on any pod, and privileged containers outside `isolation.runtimeClassName`. | `test/e2e/isolation.sh` (dry-run creates against the live policies) |
| A Docker workspace's daemon runs in a privileged sidecar of its own pod, listens only on a socket in a pod-local emptyDir, and is admitted only under `isolation.runtimeClassName`. Never mount the node's container runtime socket or a hostPath into a workspace. | `prove_docker` in `test/e2e/docker.sh`, with a runc-handled RuntimeClass standing in for the VM runtime |
| A desktop runs unprivileged, with every capability dropped, in its own sidecar. Its X server listens only on a socket in a pod-local emptyDir, and VNC and noVNC only on loopback, reached through an SSH port forward. The API treats a screenshot as hostile: 10s, 16 MiB, no redirects or proxy, a PNG of at most 4096 pixels a side. | `TestDesktopAddsTheDisplayAndSharesItsSocketWithTheWorkspace`, `TestHTTPScreensRefusesHostileAnswers`, `prove_desktop` in `test/e2e/desktop.sh` |
| `build_image` builds only an image whose last stage starts `FROM` `images.buildBase`, parsed with BuildKit's parser; it refuses `# syntax=` directives and variables in that `FROM`. The check follows the `FROM` chain only and doesn't constrain what the image contains. | `TestParseBuildRefusesADockerfileNotBuiltOnTheBase`, `test/e2e/build.sh` |
| A build pod carries the workspace label, so the workspace NetworkPolicy and admission hold it. Only its credential-free `buildkit` init container may set `Unconfined` seccomp or AppArmor; the push credentials are mounted only in the `push` container. | `TestBuildJobIsIsolatedLikeAWorkspace`, `prove_build` in `test/e2e/build.sh` |
| Workspaces run images from `images.allowed`, or the caller's own builds: `<images.buildRepository>/<caller>` pinned by digest. Only those builds get the push Secret as a pull secret. | `TestABuiltImageIsAllowedAndPulledWithThePushSecret`, `TestOnlyTheCallersOwnBuildsPinnedByDigestAreAllowed`, `test/e2e/build.sh` |
| The chart won't render with an empty `isolation.runtimeClassName` unless `isolation.allowRunc` is true. | `hatch.runtimeClassName` in `_helpers.tpl`; `scripts/check.sh` |
| A workspace is busy while any process besides PID 1, the reporter and sshd's listener is alive in two samples in a row; zombies don't count. | `TestBusy`, `TestTrackerIdleTimeResetsWhileAProcessRuns` |
| A workspace's activity report can only suspend that workspace. The idler takes each pod IP from the running pod the Sandbox controls, not from Sandbox status, and patches only that Sandbox. | `TestRound` ("a report only suspends the workspace whose pod sent it"), `TestIdleFleetWorkspaces` |
| A workspace that doesn't answer, answers badly, or sets `hatch.harville.dev/idle-timeout` to `0` or `never` is never suspended for idleness. | `TestRound`, `TestLimit` |
| The idler treats reports as hostile: 3s timeout, 1 KiB body, no redirects, no proxy, non-negative `idleSeconds` that fits a duration. | `TestHTTPProbeRefusesHostileAnswers` |
| The idler's Role grants only `list` and `patch` on `sandboxes` and `list` on `pods`, in its own namespace. Workspaces get no Kubernetes credentials. | Review of `charts/hatch/templates/idler.yaml` |
| Metric labels never hold a key, token, address, tool argument or anything from inside a workspace. `owner` is a User's name or empty, a tool name is one the server registered or `unknown`, and a refusal reason comes from a fixed table. | `TestCensusCountsUsageAsAdmitDoesAndOwnersOnlyByUser`, `TestToolCallsAreCountedByToolAndResult`, `TestConnectCountsRefusalsByReasonAndLoginsByTarget`, `prove_metrics` in `test/e2e/metrics.sh` |
| `hatch_quota_used` sums usage with `control.UsageOf`, as `Admit` and `get_quota` do. | `TestCensusCountsUsageAsAdmitDoesAndOwnersOnlyByUser` |
| The dashboard and alert rules in `charts/hatch/files/` use only metrics hatch exports, and the rules pass promtool. | `TestTheChartsDashboardAndAlertsUseOnlyMetricsHatchExports`; `promtool check rules` and `test rules` in `prove_metrics` |
| With `metrics.networkPolicy.enabled`, a component's metrics port admits only pods in `metrics.networkPolicy.namespace`; its SSH and HTTP ports stay open. | `prove_metrics` in `test/e2e/metrics.sh` |
| Base images are pinned by tag and digest. Renovate (`renovate.json`) bumps them, Go modules, chart and example image refs, e2e images and workflow actions. | Review |
| Workflow actions are pinned by full commit SHA with the release as a comment. | `scripts/check.sh` |
| No known vulnerability reaches hatch's code from the Go standard library or a module. | `go tool govulncheck ./...` in `scripts/check.sh` |
| Images reach `ghcr.io/harville-labs/hatch/{gateway,api,workspace,desktop}` only from `main` (as `main` and `sha-<commit>`) or a `v*` tag (as the tag), after check, images and e2e pass. The chart reaches `oci://ghcr.io/harville-labs/charts/hatch`, and a GitHub release is made, only from a `v*` tag whose `CHANGELOG.md` section exists. | CI `publish` and `release` jobs; `scripts/release.sh` |
| A packaged chart names only hatch images tagged with its release. | `scripts/release.sh chart`, run by `scripts/check.sh` and the `release` job |
| Every published image is signed keylessly by cosign, by digest, and carries a BuildKit SBOM and max-mode provenance. `docs/operate/verify.md` names the identity to verify. | CI `publish` job |

## Things not to do

- Don't fork agent-sandbox or sshpiper. Use their published APIs, and send upstream the changes hatch needs.
- Don't add a password, keyboard-interactive or none callback to the plugin, even for debugging.
- Don't build the Sandbox fake from `fake.NewClientset`: it can't map the `sandboxes` resource. Use `fake.NewSimpleClientset` and `Tracker().Create` with the explicit resource, as `internal/sandbox/sandbox_test.go` does.
