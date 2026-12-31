# Changelog

All notable changes to hatch are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and versions follow [Semantic Versioning](https://semver.org/spec/v2.0.0.html). Before 1.0, a minor version may break compatibility. Every such change is marked **Breaking**.

## [0.5.0] - 2026-12-31

### Added

- A Remote Control harness that keeps failing says why, such as `Error: connect ECONNREFUSED 127.0.0.1:9`. The workspace's page, `wait_workspace` and the supervisor's log show the last error it printed, without links, codes or keys. See [Why a harness fails](docs/use/remote-control.md#why-a-harness-fails). A workspace that already runs needs one sleep and wake first.
- `reconnect_workspace` lets an agent connected over MCP reconnect a workspace's Remote Control. It skips a harness whose agent works unless told to stop it, and refuses to restart the workspace it is called from by accident. See [`reconnect_workspace`](docs/use/mcp.md#reconnect_workspace).
- **Reconnect** in the web app brings Remote Control back when an app lost its link, for every harness. The workspace's page reconnects one harness or all of them, and **Reconnect all** on the Workspaces page wakes your sleeping Remote Control workspaces and reconnects the running ones. A harness whose agent works is skipped, or restarted once you confirm. See [Reconnect](docs/use/remote-control.md#reconnect). A workspace that already runs needs one sleep and wake first, to get this release's image.

### Changed

- A Remote Control harness that can't connect is tried again after 10 seconds, then 20, 40 and so on up to 5 minutes, instead of every 10 seconds for ever. A reconnect or a new sign-in tries at once. Its log no longer grows with every try and stays under 256 KiB. A workspace that already runs needs one sleep and wake first.

## [0.4.0] - 2026-12-29

### Added

- An agent connected only over MCP can now do in a workspace what it needed SSH for. See [Run commands over MCP](docs/use/commands.md). A workspace needs this release's image for the new tools and fields: sleep and wake one that runs an older one, which refuses them and says so.
  - `edit_file` replaces exact text in a file, all edits or none, and answers the changed lines.
  - `run_command` with `terminal` runs a REPL, a prompt or a debugger on a terminal, and `send_input` types into it, keys such as `ctrl-c` included. It says how much output came between your last answer and your typing, and takes `since` to show it.
  - `run_command` takes `stdin`, `separateStderr`, and `waitFor`, which answers as soon as the output matches a regular expression, such as when a server listens.
  - `get_command` takes `since`, to answer only new output as soon as there is some, and `waitFor`.
  - `list_commands` lists a workspace's latest commands, so an agent that lost their ids finds them.
  - `read_file` reads by `line` and `lines`.
- hatch's MCP server asks Claude Code to load `run_command`, `get_command`, `edit_file`, `read_file` and `get_setup` from the start. The other tools load when they are needed.

### Changed

- The output and exit codes of a workspace's latest 50 commands outlive a sleep or a restart. A command that was cut off reads `interrupted`. The workspace's home volume holds them, with each command's text and at most 256 MiB of output of those that are over. The five that ended last stay whatever they printed.
- `read_file` without `limit` answers about 40 KB at a time instead of 64 KiB, and a command's output is bounded as JSON, so an answer stays under the 50,000 characters Claude Code shows.
- The MCP server's instructions are half as long and start with working over MCP. Claude Code before 2.1.296 cut the end off the old ones.
- Stopping a command, or its timeout, also ends jobs its shell put in process groups of their own, and signals each process once.
- `run_command` works on a full home volume, so an agent can free space. The answer's `warning` says where the output is, or that all or some of it is lost.
- Edits and appends to one file that arrive together take turns, so none is lost.

## [0.3.0] - 2026-12-28

### Added

- `move_session` moves a running agent session from your computer to a workspace. Tell the agent "I'm about to leave, move this thread to another machine", and the conversation carries on there, with the repository's unpushed commits and uncommitted changes. It works for Claude Code, Codex, OpenCode, Antigravity, Grok Build and Pi. Scuttle and T3 Code move their own threads, and `move_session` tells the agent how. The agent gives you a link or says where to open the session, and names what stayed behind, such as stashes and ignored settings. It refuses to move in the middle of a merge or rebase. See [Move a running session](docs/use/move.md).

### Fixed

- `spawn_agent` hands over a SHA-256 repository whose `origin` the new machine can't reach. The agent's machine failed to get ready before.

## [0.2.0] - 2026-12-26

### Added

- `spawn_agent` starts another coding agent on a new machine of its own in one call, from a copy of the caller's repository with its unpushed and uncommitted work, and answers at once. `get_task` follows it, and `collect_agent` merges its changes back into the working tree. Its machine sleeps when it is done and is deleted after 24 hours. See [Spawn agents on other machines](docs/use/spawn.md).
- Claude Code, Codex and OpenCode in a workspace are connected to hatch's MCP server from the first start, and `get_quota` lists the sizes a workspace can have, so an agent that runs out of CPU or memory can move work to a bigger machine by itself.
- Codex 0.180.0 and OpenCode 2.6.7 are in the workspace image, so a new workspace runs them, and their Remote Control, without a download. The image also has Go 1.27, Rust 1.100 with clippy and rustfmt, JDK 21 with Maven, Ruby, PHP with Composer, `pnpm` and `bun`, beside Node.js, Python with uv, and C/C++. `go install`, `cargo install`, `gem install`, and global `npm`, `pnpm` and `bun` installs land in the home volume and on `PATH` in every session, and a copy of a tool you install there wins over the image's. The image is about 2.3 GB larger unpacked and 0.9 GB larger to pull. Claude Code, T3 Code and Antigravity CLI still install the first time a workspace needs them, because their licenses don't let hatch redistribute them; an operator can build an image that has them with `WITH_CLAUDE`, `WITH_T3` and `WITH_ANTIGRAVITY`. See [Run coding agents](docs/use/agents.md) and [Build a workspace image with more agent CLIs](docs/operate/install.md#build-a-workspace-image-with-more-agent-clis).
- Checkpoints: with `workspaces.checkpoints.snapshotClassName` set, `create_checkpoint` saves a workspace's home directory and `create_workspace` with `fromCheckpoint` starts any number of workspaces from it. It needs a CSI driver with snapshots, and hasn't been tried against a real one yet. See [Checkpoints and forks](docs/use/checkpoints.md).
- Previews: with `api.web.previews.domain` set, a server on any port of a workspace opens at `https://<port>-<workspace>.<domain>`, for the workspace's signed-in owner only. A visit wakes a sleeping workspace. See [Preview a web server](docs/use/previews.md).
- `workspaces.prePull.enabled=true` keeps the workspace images on every node, so the first workspace on a node, and the first after an upgrade, starts without downloading them.
- `run_command`, `get_command`, `read_file` and `write_file` let an agent work in a workspace over MCP alone, without SSH or a key. Commands can run in the background, and a sleeping workspace wakes for them. A workspace needs this release's image: sleep and wake one that runs an older one. See [Run commands over MCP](docs/use/commands.md).
- `create_workspace` and `wake_workspace` take `wait`, and answer once the workspace is ready to use, or after 45 seconds with what it still waits for, so an agent gets a working machine from one call.
- `idleTimeout` in `create_workspace`, `update_workspace` and `save_template` sets how long a workspace may stay unused before it sleeps. Only an administrator could set it before.
- `hatch_api_workspace_start_duration_seconds` measures how long a workspace takes from the request until it is ready, for new workspaces and for those claimed from a warm pool.
- Workspaces stay on the latest release. A workspace created without an image, or set back with `update_workspace` and `image: "default"`, follows hatch's default images: the workspace image and its Docker and desktop sidecars. When hatch is upgraded, the API saves the new release's images into each such workspace. A sleeping one starts on them when it wakes, and the idler restarts a running one onto them once nothing has used it for the chart's new `idler.updateAfter` (`15m`): no SSH session, no other process, no busy Remote Control harness and no running agent task. Its home volume stays; `0` or `never` leaves it for its next start. A workspace given an image, a build included, stays pinned. Which one a workspace is lives in its Sandbox's `hatch.harville.dev/image-policy` annotation, `default` or `pinned`. A workspace created before this release that runs a `ghcr.io/harville-labs/hatch/workspace:vX.Y.Z` release follows the default, since hatch gave it that image; any other image stays pinned. `get_workspace`, `list_workspaces` and the web API return `followsDefault` and `updatePending`, the web app's edit form chooses **Default (latest release)** or **A specific image**, and the workspace page shows which it is and whether an update waits. The idler counts its restarts in `hatch_idler_update_restarts_total`. See [Upgrade workspaces](docs/operate/upgrading.md#upgrade-workspaces).
- Limit a workspace to a list of domains, and let it use credentials it can't read. With the chart's new `egress.enabled`, off by default, `create_workspace`, `update_workspace` and templates take `egress`, such as `{"allow": ["github.com", "*.example.com"]}`. Such a workspace reaches only the new `hatch-egress` proxy and the gateway, by NetworkPolicy, and has no DNS. `egress.default` and `egress.ceiling` set the administrator's default and limit. The proxy adds the headers in Secret `hatch-egress-secrets`, such as an API key, to HTTPS requests to their host, for the Users each entry names. From inside a limited workspace, hatch's MCP tools only read, sleep and wake. Releases publish a new image, `egress`. Apply the new `User` CRD before upgrading. See [Limit egress](docs/operate/egress.md).
- `scripts/preflight.sh` checks a cluster before you install hatch: Kubernetes, agent-sandbox, the VM runtime, NetworkPolicy enforcement, storage and your permissions. It says how to fix each problem, probes in a temporary namespace that it deletes, and prints JSON for agents with `--json`. See [Check the cluster](docs/operate/prerequisites.md#check-the-cluster).
- Remote Control for Scuttle: `remoteControl` accepts `scuttle`, which installs Scuttle on first start, shows its pairing code on the workspace page, and runs `scuttle service run`, so the workspace shows up in Scuttle on every device of that account.
- `connect_computer` also answers `desktopApps`: the entries that show each workspace as a remote machine in the Claude and ChatGPT desktop apps, for an agent on that computer to merge into the files those apps read.
- Machine groups: `start_task` takes `group`, the name of a saved template, instead of `workspace`. hatch sends the task to a free machine of the group, wakes a sleeping one, or makes another, up to `machines` or your quota, and queues it on the least busy machine after that.
- `/api/v1`, an HTTP API with an OpenAPI document that other apps can build on: workspaces, agent tasks, templates, quota and SSH keys. Within v1, hatch never removes or renames a route or field.
- Connect an app to hatch without copying a token: the app shows a code, you approve what it may do in the web app, and it gets a token of its own for 90 days. Disconnect it on the Account page or in the app, which also removes the SSH keys it added. Apply the `User` CRD when you upgrade, or connecting an app is refused.

### Changed

- The web app's cookies are named with the `__Host-` prefix over HTTPS, so no other host can set them. Everyone signs in to the web app again after the upgrade.
- **Breaking**: an MCP session starts without the eight tools for credentials and model servers, so agents read fewer tools. `get_setup`, or calling one of them, adds them to the session; `ssh -T hatch@<gateway> tools=all` and `/mcp?tools=all` list them from the start.
- A sleeping workspace no longer counts its CPU, memory and GPUs against its owner's quota, only its volumes and itself, so a User can keep more workspaces than can run at once. Every wake checks the quota: `wake_workspace`, `start_task`, the web app and a login through the gateway refuse one that wouldn't fit, and the gateway counts that refusal as `over_quota`. The idler's restart onto a new image keeps the workspace's share.
- Kubernetes checks every second whether a starting workspace's SSH server answers. It checked every 10 seconds, so a start or a wake whose first check came too early lost up to 10 seconds. Workspaces created before this release keep their old check. `wait_workspace` and `start_task` answer as soon as the workspace's state changes instead of looking every 3 seconds.
- **Breaking**: only a release publishes images. A push to `main` no longer publishes `latest` and `sha-<commit>` images; `latest` now names the newest release that isn't a pre-release, and its signature names that release's tag. To run a commit between releases, build its images as [Run an unreleased commit](docs/operate/upgrading.md#run-an-unreleased-commit) shows. A release tag's CI now also runs the end-to-end test before it publishes.
- When a workspace's OpenCode service doesn't answer a pairing, or answers with something that isn't JSON, the error says why, such as `connection refused`.
- `start_task` with a `branch` that doesn't exist creates it from the repository's default branch, not from whatever the clone had checked out, so a pull request no longer carries an earlier task's commits.

### Fixed

- An MCP connection made just as the API restarts, as in an upgrade, no longer hangs for two minutes. The old API keeps answering for 5 seconds while the cluster stops sending it connections, so a restart takes that much longer.
- `build_image` and `build_status` no longer fail now and then with a rate limiter error when a build outlasts their wait. They answer that it still runs.

## [0.1.8] - 2026-12-19

### Added

- Agents set up their own hatch account over MCP. The new `get_setup` tool checks the account in one call, the shared Claude login, GitHub and GitLab links, model servers, credential names, templates, API tokens, computers and quota, and lists in `next` what is left: steps the agent does with a named tool, and steps only a person can do, each with the exact link to the card on the web app's Account page or the workspace's page. The new `list_model_servers`, `add_model_server`, `check_model_server`, `set_model_server_models`, `remove_model_server`, `list_credentials`, `set_credential` and `delete_credential` tools do what the Account page's **Model servers** and **Credentials** cards do. No tool answers a key or a credential's value, and a session from inside a workspace can't add or remove model servers or change credentials. The server's instructions tell a fresh agent to start with `get_setup`, and `wait_workspace` and `git_logins` now link to the page that does a sign-in. The Account page's **Agent logins** and **GitHub and GitLab** cards gain the anchors `#logins` and `#forges`. See [Set yourself up](docs/use/mcp.md#set-yourself-up).
- `crew doctor --json` prints doctor's report as JSON, with whether the machine is ready and how to fix each problem, and `crew mcp-config` prints the MCP client config that runs crew over stdio, so an agent can set crew up without a prompt. See [Hand work to agents from an orchestrator](docs/use/orchestrators.md#set-yourself-up).

## [0.1.7] - 2026-12-18

### Added

- See why a running workspace is awake. About once a minute the idler records what kept it busy, `ssh`, `process`, `remote-control` or `task`, in the Sandbox's `hatch.harville.dev/in-use` annotation; `get_workspace`, `list_workspaces` and the web API return it as `inUse`, and the web app shows it beside the workspace's state. See [Sleep and wake](docs/use/sleep-and-wake.md#see-why-a-workspace-is-awake).
- An agent task whose `~/.local/state/hatch/tasks/<id>/state` says `running` keeps its workspace awake.
- CI jobs get workspaces with no stored secret. The chart's new `api.ci.rules` maps a GitHub Actions or GitLab CI identity token's issuer and claims, such as `repository` and `ref`, to a User. hatch checks each token's signature against its issuer's keys, its audience, which must be the API's origin, and its expiry, and refuses a token no rule matches. A job's token reaches only the web API's workspace routes, never keys, credentials, operator routes or MCP, and the API logs each of its requests with the repository and run. The new GitHub Action, `Harville-Labs/hatch/action`, creates a workspace, waits for it, outputs its name, page, `ssh` command and Remote Control link, and deletes it in a post step unless `keep: true`. `gitlab/hatch.yml` does the same for GitLab CI. The web API has a new `GET /api/workspaces/<name>/wait`, which answers as `wait_workspace` does. See [CI jobs](docs/use/ci.md).
- A new size resizes a running workspace in place when it can, so its processes and SSH sessions keep running. `update_workspace` and `PATCH /api/workspaces/<name>` patch the pod's `resize` subresource for more CPU or memory, or less CPU under runc, and report `"change": "resized"`. Less memory, a resize the node can't fit, and any other change still restart the pod, reported as `"change": "restarted"` with the reason in `restartReason`. Under Kata only growth on an amd64 node resizes in place; see [Resizing a running workspace](docs/operate/isolation.md#resizing-a-running-workspace). The web app's edit form and workspace page say which happened. The API's Role can now `get` pods and `patch` `pods/resize`, and its ClusterRole can `get` nodes. Needs Kubernetes 1.33 or later; older clusters restart as before.
- Link GitHub and GitLab once for every workspace. The workspace image now has `gh` 2.107.0 and `glab` 1.139.0. With `logins.enabled`, the Account page links GitHub with `gh auth login`'s one-time code, or GitLab with a personal access token you make on a prefilled token page; github.com, GitHub Enterprise Server, gitlab.com and self-managed GitLab all work. Every workspace you own then has a signed-in `gh` or `glab`, git over HTTPS through the CLI's credential helper, and your commit identity, with your noreply email when your address is private. **Sign out** revokes the token. The token stays on your login volume, where any program in your workspaces can read it; the API, the web app and MCP see only the account and host. The new MCP tool `git_logins` tells an agent whether each forge is linked. See [GitHub and GitLab](docs/use/github-gitlab.md).
- crew, a standalone command in this repository (`crew/`), lets an MCP client such as a Grok bot hand coding work to Claude Code, Codex and OpenCode on your own subscriptions. It runs each headless as a task that outlives the connection, with five tools (`start_task`, `get_task`, `list_tasks`, `send_task_message`, `cancel_task`), over stdio (`crew mcp`) or streamable HTTP with a bearer token (`crew serve`). `crew doctor` reports which agent CLIs are installed and signed in, and `crew login <harness>` runs each CLI's own sign-in. Releases attach a static binary for Linux and macOS on amd64 and arm64, with checksums, and `crew/install/install.sh` installs it into `~/.local/bin`. See [crew](crew/README.md).
- API tokens. The Account page's **API tokens** card makes a named token that lasts 30 days, 90 days or a year, shows it once, and revokes it. hatch stores only its SHA-256 hash in the User's new `spec.apiTokens` (at most 20). `/mcp` and every `/api/` route take it as `Authorization: Bearer`, acting as its User; a token can't make or revoke tokens. The web routes are `GET /api/tokens`, `POST /api/tokens` and `DELETE /api/tokens/{name}`.
- Agent tasks over MCP. hatch's MCP server gains `start_task`, `get_task`, `list_tasks`, `send_task_message` and `cancel_task`, which run Claude Code, Codex or OpenCode headless in one of your workspaces through crew, on your shared logins and GitHub or GitLab link. `start_task` can clone a repo and check out a branch, wakes a sleeping workspace, and with `createIfMissing` creates one. A running task writes `running` to `~/.local/state/hatch/tasks/<id>/state`. The workspace page lists its tasks, from `GET /api/workspaces/{name}/tasks`. See [Hand work to agents from an orchestrator](docs/use/orchestrators.md).
- `GET /install` and `GET /grok` serve crew's install script, pinned to this hatch's version and pointed at it, without sign-in: `curl -fsSL https://hatch.example.com/grok | sh`.
- Workspace templates. Save a workspace's settings under a name, from **New workspace** in the web app or with the new MCP tool `save_template`, and make a workspace from it with **Create** under **Templates** on the Workspaces page or `create_workspace` with `template`. Any non-empty setting given beside `template` replaces the template's. `list_templates` and `delete_template` list and delete them, as do the new `/api/templates` routes. Templates are a User's own, at most 32, kept in the User's new `spec.templates`, which an administrator may also write; the API may now patch that field. Apply the new `User` CRD before upgrading the chart, as `docs/operate/upgrading.md` says: under the old one a save is refused with that advice. See [Templates and repositories](docs/use/templates.md).
- Clone a repository into a new workspace. `create_workspace`, templates and **New workspace** take `repo`, `branch` and `setup`. On each start until they succeed, the workspace image's new `hatch-setup` clones the repository into `~/work/<repository name>` and runs the setup command there as the workspace user; a private GitHub or GitLab repository clones as the linked account. A URL with a user, password or token is refused. The workspace reports `cloning`, `clone-failed`, `setting-up`, `setup-failed` or `ready`, which the idler records in the Sandbox's `hatch.harville.dev/setup-status` annotation. `get_workspace` shows it as `setupStatus`, `wait_workspace` waits for it and stops at a failure with the fix, and the workspace page shows it with the log. Running `hatch-setup` over SSH tries again. Needs the workspace image from this release.

### Changed

- **Breaking**: workspaces never sleep by default. The chart's `idler.timeout` and the idler's `--idle-timeout` now default to `never`, not `30m`. Set `idler.timeout`, or a workspace's `hatch.harville.dev/idle-timeout`, to have workspaces sleep when idle.
- **Breaking**: a Remote Control workspace now sleeps after its idle timeout once nobody drives it. A connected harness that waits for you no longer keeps the workspace awake; one counts only while it and the commands it runs use at least 1% of a CPU over a 10-second sample, as they do while an agent replies or runs a tool. Its supervisor and the `tmux` server that hosts it never count. Wake the workspace from the web app, with `wake_workspace` or with `ssh`, and each harness connects again. To keep one awake, give it a longer `hatch.harville.dev/idle-timeout`, or `never`. The idler now reads the activity report of every running workspace, including those that never sleep.
- Every workspace now gets a sign-in token and runs its sign-in server on port 8224, which also serves its task server, with or without Remote Control. The workspace image includes `crew`.
- Give OpenCode in every workspace a model you serve yourself, with no SSH. The Account page's new **Model servers** card takes a name, an OpenAI-compatible base URL and an optional API key, asks the server for its `/v1/models` from a probe pod under the workspace NetworkPolicy, and lets you tick the models OpenCode offers. A server workspaces can't reach says so within 10 seconds and names `isolation.modelEndpoints`; a refused key, a wrong path or a sign-in redirect each say what to fix. Every session then points `OPENCODE_CONFIG` at the config hatch writes, and the key is the variable `HATCH_MODEL_<NAME>_KEY` in your credentials, never in the config. The same steps are `/api/model-servers` routes. See [Use a model you serve yourself](docs/use/harnesses/opencode.md#use-a-model-you-serve-yourself), and for a server behind an in-cluster ingress controller, [Reach self-hosted model servers](docs/operate/isolation.md#reach-self-hosted-model-servers).
- OpenCode counts as signed in once its config sets a provider, as a model server from the Account page does, so Remote Control starts for a keyless vLLM, llama.cpp, Ollama or LM Studio server. hatch asks `opencode models` after `opencode auth list` finds no integration.
- Each Remote Control harness starts with the owner's credentials as they are then, not as they were when the workspace started, and OpenCode's service restarts when the model servers change.
- The Account page's Credentials list leaves out the variables hatch keeps there, whose names start with `HATCH_`.

### Fixed

- Checking whether OpenCode is signed in no longer starts OpenCode's background service, which then kept the workspace from going to sleep. hatch now runs `opencode auth list --standalone`.

## [0.1.6] - 2026-12-14

### Added

- An operator view. Users named in the chart's new `api.operators` get an **Operator** page in the web app, at `/admin`, with every workspace (owner, state, size, image, Remote Control, when its state last changed) and every User (quota and use, keys, computers, last key use), filterable by User and state. They can sleep, wake or delete any workspace, and the API logs each action with the operator's name. The same lists and actions are `/api/admin` routes, which refuse everyone else with `403`.
- The web app's workspace list finds workspaces by name, image or harness once you have four or more, and narrows them to **Running** or **Asleep**.
- Each workspace says how long it has run or slept, such as "Asleep for 3d". `list_workspaces`, `get_workspace` and the web API report it as `since`, the time the workspace became running, suspended or expired.
- Pick a workspace's CPU architecture. `create_workspace` and `POST /api/workspaces` take `arch`, `amd64` or `arm64`, which pins the workspace's pod to nodes of that architecture with a `kubernetes.io/arch` node selector; empty still means any node. `get_quota` lists the architectures with a node ready to run workspaces, a create for any other is refused at once instead of leaving a pod Pending, and an unknown value is refused with the two allowed ones. The arch can't change later. Workspaces show it as `arch`, and the web app's New workspace page offers it only when the cluster has nodes of both. The API needs a new ClusterRole, `hatch-api-nodes.<namespace>`, to `list` nodes.

### Changed

- The web app picks one Remote Control harness per workspace. **New workspace** offers SSH or exactly one harness, and the edit form one harness or **Off**. The API and MCP still take a list: a workspace an agent gave several keeps them until you pick one in the app, which replaces them.
- The web app calls a suspended workspace "asleep", to match **Sleep** and **Wake**. It stops refreshing in a hidden tab and refreshes as soon as you return. A Remote Control workspace's SSH settings are folded away, and an asleep workspace's page says why it has no logs instead of showing an error.

## [0.1.5] - 2026-12-14

### Added

- Pair OpenCode from the web app. Once OpenCode's Remote Control is connected, **Pair a device** on the workspace page asks the workspace's OpenCode service for a fresh one-time link and shows it with a QR code to scan in the OpenCode app or open in a browser. The link works once, expires in 5 minutes, and leaves the page then, on **Done**, or when you leave. Only the workspace's owner gets it, uncached, and it never reaches a log, a state file or MCP. OpenCode can't list or remove paired devices; changing its server password signs them all out.

### Changed

- Remote Control for OpenCode turns on OpenCode's relay at `opentunnel.xyz` before it first starts the server, answering the question `opencode pair --remote` asks. Before, the relay started at the first `opencode pair --remote` over SSH.

## [0.1.4] - 2026-12-13

### Added

- Remote Control for Antigravity CLI: `remoteControl` accepts `antigravity`, which installs `agy` on first start and runs `agy --remote-control` once the workspace is signed in to Google. The workspace page signs it in with `agy login --no-browser` and a pasted code, and the instance then shows at antigravity.google.com. The login belongs to one workspace. A harness now stays `connected` until its session ends, even after its screen no longer shows its ready line.

### Fixed

- Claude Remote Control reads `connected` once Claude Code is. Claude Code 2.1.346 prints "Continue coding in the Claude mobile app", which hatch didn't match, so a connected workspace stayed `starting`. hatch now looks for the `claude.ai/code?environment=` link it prints, and shows the environment's own name, such as `dev-crispy-grove`, as the one to pick in the Claude app.

## [0.1.3] - 2026-12-13

### Added

- `connect_computer` connects the computer an agent runs on. The agent makes a key there and sends only its public half and a name for the computer. hatch answers a `~/.ssh/config` entry for every workspace, pointing at that key. The key expires after 30 days, and connecting again renews it. Reconnecting a computer replaces its key. `disconnect_computer` removes it, as does **Revoke** in the web app. The gateway refuses an expired key. A session from inside a workspace can't connect or disconnect computers unless the chart's new `api.computersFromWorkspaces` is set. The `User` CRD gains `spec.computers`.
- The **Account** page shows when each computer's key last logged in. The gateway records it in the User's new `status.keysLastUsed`, at most once an hour per key, so the time can be up to an hour old. The `User` CRD gains a status subresource, and the gateway's Role may `patch` `users/status`. Apply the new CRD before upgrading the chart, as `docs/operate/upgrading.md` says; under the old one the gateway logs a warning at each login it can't record.
- `wait_workspace` waits until a workspace runs and each Remote Control harness is connected, or until one needs a sign-in or failed. It answers with the ssh command and config entry, each harness's state, Claude Code's link to its environment, Codex's machine name, and what to do next.
- The web app has an **Account** page with agent logins, computers and SSH keys, credentials and quota, a page per workspace, and **Add machine**. **Add machine** asks first whether you want Remote Control or SSH, and then shows each harness's progress until it connects, with a button that opens its app.
- `GET /api/session` answers `mcpUrl`, the MCP endpoint's URL. The web app shows it with a copy button wherever it says to add the hatch MCP server to your agent: **Add machine**'s SSH path, the workspace page and **Account**.

### Changed

- A User has at most 4 `wait_workspace` calls running at a time, and the API 32 in all. One more is refused at once with an error that says so, instead of holding a request open.
- The web app's connect panel leads with what to tell your agent, then the MCP URL, then the SSH settings and the agent app guides. The guides no longer tell you to install the Claude Code or Codex CLI first: Remote Control installs it, and over SSH each guide keeps one line with its installer for a workspace without it. The **Account** page's Claude card says **Link Claude**, as the rest of the page does.
- A Remote Control workspace installs each harness's CLI that is missing when it starts, with the vendor's own installer, into the home directory, where it stays and updates itself. A CLI you installed is used as it is. While it installs, the harness reads `installing`. After five failed tries over about five minutes it reads `install-failed`, and **Retry install** on the workspace's page, or `POST /api/workspaces/<name>/sign-ins/<harness>/install`, tries again. The workspace image ships no agent CLI and stays its earlier size.
- `create_workspace` needs no arguments. The image defaults to the release's workspace image, and a missing name becomes one such as `ws-k3v9q2`.
- Remote Control answers Claude Code's two first-run questions itself, so there is no `tmux attach` step. A harness reads `connected` once it prints its ready line, where Claude Code used to stay `starting` until an app attached. It reads `failed` after its session ends before connecting three times in a row. **Breaking**: `waiting-install` is gone. A missing CLI reads `installing`, then `install-failed` if every try fails.

### Fixed

- A device code on a workspace's page goes away within 2 seconds of its sign-in finishing. The page checked again only on its 10-second cadence after **Sign in** was pressed.
- On a phone, a workspace's size, limits and expiry wrap instead of being cut off, and **Open workspace page** sits below a long workspace name instead of beside it.
- Revoking a key, disconnecting a computer, or a computer's key expiring now ends that key's open SSH sessions within about a minute. Before, only its next login was refused. This holds for keys added by hand and for sessions to the hatch API too. The gateway ends them through sshpiperd's admin API, which the gateway image turns on at `127.0.0.1:2224`.
- A desktop workspace reads ready only once its sidecar can serve a stream. The sidecar was ready as soon as the X server's socket appeared, before websockify listened, so a **Desktop** tab opened right after the workspace started could fail with "the desktop didn't accept the stream". The sidecar now starts its server on port 8223 last, and its readiness probe is that port.

## [0.1.2] - 2026-12-13

### Added

- A workspace's row in the web app has a **Logs** tab beside **Connect**: the last 500 lines of each container of its pod (workspace, docker, desktop and the login init container), with a follow toggle. `GET /api/workspaces/<name>/logs` serves them to the owner only, bounded at 5,000 lines, 1 MiB and 10 seconds. Login pods' output, which can hold a sign-in code, is never shown.

- A desktop workspace's row in the web app has a **Desktop** tab that streams its screen live with noVNC, view-only until you turn on **Take control**. `GET /api/workspaces/<name>/desktop` carries the WebSocket for the owner only, from the web app's own origin, to the desktop sidecar's port 8223, which only the API reaches. A User has at most 2 streams open, and each ends after an hour. The tab reopens a stream that drops, as one does when a proxy closes it while idle.

- A Remote Control workspace's row in the web app has a **Sign in** tab that signs in each of its harnesses without SSH. Codex and T3 Code run `codex login --device-auth` and `t3 up --connect --yes --headless` in the workspace and show their link and code, with copy buttons; Claude Code takes a pasted code, through the shared login when logins are on. It shows whether each harness is signed in and connected, signs out, and opens by itself after you turn Remote Control on. It reads each login from the workspace, so a sign-in over SSH shows too, and says `can't verify` when it can't check. `GET`, `POST` and `DELETE /api/workspaces/<name>/sign-ins/...` carry it to a sign-in server `hatch-activity` runs on port 8224, behind a random token in the workspace's environment. A workspace whose Remote Control was turned on before this gets the server when its Remote Control is saved again, which restarts it.

### Changed

- Remote Control for OpenCode waits for a sign-in: a provider in `opencode auth list`, or a `*_API_KEY` in your credentials. Until then it reports `waiting-login`, where it used to start as soon as OpenCode was installed. The supervisor's log reads "is not signed in" where it read "is not logged in".

- The web app asks before it turns on Remote Control for any harness, T3 Code and OpenCode included. The dialog says the workspace then never sleeps for being idle, what to do next in the workspace for that harness, and whether its login is shared or stays in the workspace.

### Fixed

- A new image, size or Remote Control setting on a running workspace restarts it on the change. `update_workspace` and the web app's edit form resumed the workspace as soon as the Sandbox's Suspended condition read true, even when that condition was older than the change, so the controller could keep the old pod running. They now wait for a stop the controller observed at the saved generation. The restart also finishes when the browser or MCP client stops waiting for it. The web app's edit form says before Save that saving restarts the workspace, and its row then reads "Restarting on <image>" until the workspace runs the new image, then "Restarted: now running <image>".

## [0.1.1] - 2026-12-13

### Fixed

- Signing in from the web app works again. The login Job named its main container `login`, the same as the init container that binds the shared login, and Kubernetes refused the Job, so the API answered that it couldn't reach Kubernetes. The main container is now `hatch-login`.

## [0.1.0] - 2026-12-13

The first release. It ships everything in v0.1.0-rc.1 to v0.1.0-rc.6 below.

### Changed

- CI builds each architecture in one `build` job, stops a PR's run when the PR closes, and skips e2e on release tags, which reuse `main`'s.

## [0.1.0-rc.6] - 2026-12-13

### Changed

- Images build once per run with `docker buildx bake`, cached across jobs, with arm64 built on native runners.

## [0.1.0-rc.5] - 2026-12-13

### Fixed

- The gateway and API images build again: their in-image tests read `images/workspace/remote-control.sh`, which the Dockerfiles now copy. rc.3 and rc.4 never published because of it. Use rc.5 for everything rc.2 to rc.4 list.

## [0.1.0-rc.4] - 2026-12-13

### Fixed

- The release's e2e proof no longer exits silently when deleting its last login workspace fails, which kept v0.1.0-rc.2 and rc.3 from publishing. Use rc.4 for everything rc.2 and rc.3 list.

## [0.1.0-rc.3] - 2026-12-13

### Added

- Remote Control for T3 Code and OpenCode: `remoteControl` accepts `t3`, which runs `t3 serve --no-lan` once the workspace is signed in to T3 Connect, and `opencode`, which runs OpenCode v2's `opencode serve --service` for `opencode pair --remote` to pair devices with. Antigravity, Grok Build and Pi aren't supported yet; their pages say why.
- `GET /api/session` lists the Remote Control harnesses again in `options.remoteControlHarnesses`, each with `shareable`, which is true only for `claude`.

## [0.1.0-rc.2] - 2026-12-12

### Added

- Browser logins: with `logins.enabled`, a User signs their workspaces in to Claude Code from the web app's Logins section, or a script from `GET`, `POST` and `DELETE /api/logins` and `POST /api/logins/{harness}/code`, with no `kubectl` or `ssh`. The API runs a short-lived login Job, isolated like a workspace, whose new `hatch-login` binary runs `claude auth login` against the User's shared login file; logout empties that file in place. The code is never logged or returned. The API's Role gains `delete` on Jobs and `patch` on PersistentVolumeClaims, which admission keeps to a login claim's annotations, and the workspace NetworkPolicy admits the API on port 8224.
- `remoteControlStatus` on a workspace: each Remote Control harness's state, `waiting-install`, `waiting-login`, `starting` or `connected`, which the supervisor reports and the idler records in the Sandbox's `hatch.harville.dev/remote-control-status` annotation. The idler now reads the activity report of Remote Control workspaces too, and still never suspends them.
- Shared logins: with `logins.enabled`, each User gets a ReadWriteMany volume, `hatch-login-<user>`, and every workspace they own binds `~/.claude/.credentials.json` from it, so one Claude Code login serves them all and survives refreshes from several workspaces at once. Admission keeps the volume out of other Users' pods and warm pool templates. Codex logins stay per workspace. ([#87](https://github.com/Harville-Labs/hatch/issues/87))
- Remote Control: `create_workspace` and `update_workspace` take `remoteControl`, a list of harnesses (`claude`, `codex`). The workspace runs each one's remote-control command in a `tmux` session and starts it again when it exits, so claude.ai/code, the Claude apps, or ChatGPT can drive the workspace from anywhere. Such a workspace is never suspended for idleness. ([#86](https://github.com/Harville-Labs/hatch/issues/86))
- A web app for creating, waking, sleeping, and deleting workspaces in a browser, without an MCP client. The hatch API serves it on the HTTPS endpoint's host when `api.web.enabled` is set with `api.web.clientSecret.name`. People sign in with the endpoint's OpenID Connect provider and act as the User their identity maps to. They add and remove their own SSH keys and set their own provider credentials there, and every `/api/` route also takes a bearer token from the HTTPS endpoint's issuer, so scripts can do the same. The API's Role gains `patch` on Users and Secrets, still with no `get`, `list`, or `watch` on Secrets; admission keeps it to a User's `spec.sshKeys` and to `hatch-env-<user>` Secrets. ([#83](https://github.com/Harville-Labs/hatch/issues/83))

### Changed

- **Breaking:** a Docker workspace's `docker` volume claim has `volumeMode: Block`, so the cluster's default StorageClass must provision block volumes (Longhorn and Ceph RBD do; local-path and NFS don't). The `docker` sidecar runs the new `ghcr.io/harville-labs/hatch/docker` image, which formats the volume as ext4 on first start and mounts it at `/var/lib/docker`. Docker workspaces created before this keep their old spec and their old error; delete and recreate them to get the fix.

### Fixed

- `docker run` and `docker build` work in a Docker workspace under Kata. Docker's data was on a filesystem volume, which reaches the VM over virtiofs, and overlayfs can't use virtiofs as its upper layer, so every container failed with `failed to mount ... overlay ... invalid argument`.
- The Docker socket and the desktop's X11 socket use memory-backed `emptyDir` volumes. Under a VM runtime such as Kata, a disk-backed `emptyDir` reaches the VM over virtiofs, which refuses connections to a Unix socket another container created, so `docker` and the desktop couldn't reach their daemons.

## [0.1.0-rc.1] - 2026-12-12

The first release candidate. Breaking changes are relative to earlier builds of `main`.

### Added

- Diagrams in the docs of how hatch fits together, a login and wake, MCP over SSH and over HTTPS, the security boundaries, MCP from inside a workspace, and how credentials reach a workspace. `scripts/diagrams.sh` renders them from their Excalidraw sources, and `scripts/check.sh` fails when an SVG is out of date. ([#81](https://github.com/Harville-Labs/hatch/pull/81))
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
- The MCP server from inside a workspace: `create_workspace` mints a key for each workspace, mounted read-only at `/etc/hatch/mcp`, and `ssh hatch-mcp` reaches the gateway with it as the workspace's owner. The key opens no workspace's sshd, stops working when its workspace is deleted, and `scripts/rotate-mcp-key.sh` replaces it. The workspace NetworkPolicy now lets workspaces reach the gateway's SSH port in the cluster. A call can't delete the workspace it comes from. The API gains Secret `create`, which admission limits to these keys, and mounts the gateway's public host key. Warm pool workspaces and workspaces created earlier have no key. ([#70](https://github.com/Harville-Labs/hatch/issues/70))
- GPU sizes: a size may set `gpu`, a count of `workspaces.gpuResource` (default `nvidia.com/gpu`), and `runtimeClassName`, one of `isolation.gpuRuntimeClassNames` (VM passthrough, such as Kata's `kata-qemu-nvidia-gpu`) or `isolation.runcGPURuntimeClassNames` (such as `nvidia`, which needs `isolation.allowRuncGPU=true`). Admission allows a GPU RuntimeClass only for pods that request a GPU, and privileged containers only under the VM RuntimeClasses. The optional `spec.quota.gpu` on a User caps their GPUs, and `get_quota`, the size guide, workspace views and `hatch_quota_used` report them. `create_workspace` and `update_workspace` refuse Docker on a size that runs outside a VM. See [GPU workspaces](https://harville-labs.github.io/hatch/operate/gpu/). ([#47](https://github.com/Harville-Labs/hatch/issues/47))
- `isolation.modelEndpoints` lets workspaces reach self-hosted model servers, such as vLLM, llama.cpp or Ollama, in the cluster (by namespace and pod labels) or on the LAN (by CIDR), on the listed TCP ports only. It is empty by default, and every workspace and build can reach what it lists. See [Reach self-hosted model servers](https://harville-labs.github.io/hatch/operate/isolation/#reach-self-hosted-model-servers).
- The [OpenCode guide](https://harville-labs.github.io/hatch/use/harnesses/opencode/) covers OpenCode in a workspace with a self-hosted model through an OpenAI-compatible provider and the API key from `hatch-env-<user>`, the hatch MCP server from a workspace with `ssh hatch-mcp`, and from your machine over SSH or over HTTPS with OAuth. The end-to-end test runs OpenCode in a workspace against a stand-in model server.

### Changed

- hatch is licensed under Apache-2.0. ([#10](https://github.com/Harville-Labs/hatch/pull/10))
- **Breaking:** the `hatch.harville.dev/authorized-keys` annotation is gone. A login is authorized only by a key in the owner User's `spec.sshKeys`. Create a User for each person, and label each Sandbox with `hatch.harville.dev/owner`. ([#16](https://github.com/Harville-Labs/hatch/pull/16))
- **Breaking:** each workspace has its own host key, made on first start and kept on its home volume. The gateway pins each workspace's key in its `hatch.harville.dev/host-key` annotation on the first login. The shared workspace host key is gone from `scripts/create-keys.sh`, the example workspace, and the sshd config, and the gateway's `--workspace-host-key` flag and `HATCH_WORKSPACE_HOST_KEY` variable are removed. ([#18](https://github.com/Harville-Labs/hatch/pull/18))
- **Breaking:** builds push to `<images.buildRepository>/<owner>`, not to `images.buildRepository` itself. Images pushed to the old path no longer pass the image check. Rebuild them with `build_image`. ([#28](https://github.com/Harville-Labs/hatch/pull/28))
- The hatch API's Role can `list` Users, to find the User a token maps to. ([#48](https://github.com/Harville-Labs/hatch/pull/48))
- **Breaking:** a workspace's pod template carries the `hatch.harville.dev/owner` label too, and admission refuses a Sandbox whose two owner labels differ. To move a workspace to another User, change both labels and its `env` volume's Secret together. ([#67](https://github.com/Harville-Labs/hatch/pull/67))
- The gateway, API and idler have HTTP liveness and readiness probes on their metrics port, and default resources: memory limits of 256Mi for the gateway and API and 128Mi for the idler, and no CPU limit. NetworkPolicies, on by default through `metrics.networkPolicy.enabled`, admit their metrics port only from the `monitoring` namespace. ([#72](https://github.com/Harville-Labs/hatch/pull/72))
- **Breaking:** images built from `main` are tagged `latest` and `sha-<commit>` instead of `main`, and the chart's `appVersion` in a clone is `latest`. Release `v*` tags are unchanged. Pull `latest` or pin `sha-<commit>`.

### Removed

- The setup guides for Gemini CLI, GitHub Copilot CLI, VS Code with Cline or Roo Code, Amp, Kiro, Junie, Goose, Factory Droid, Aider and Zed. The guides for Claude Code, the Claude app, claude.ai, Codex, the ChatGPT app, Antigravity, Grok Build (formerly Cursor), T3 Code, OpenCode and Pi remain. Any MCP client can still follow [The MCP server](https://harville-labs.github.io/hatch/use/mcp/) or [MCP over HTTPS](https://harville-labs.github.io/hatch/use/mcp-https/).

### Fixed

- SSH logins through the gateway no longer print `client_global_hostkeys_prove_confirm: server gave bad signature`. sshpiperd passed the workspace sshd's `hostkeys-00@openssh.com` announcement through to the client, whose `UpdateHostKeys` then asked the workspace to prove its key over a different session. The gateway image now sets `SSHPIPERD_DROP_HOSTKEYS_MESSAGE=true`. ([#80](https://github.com/Harville-Labs/hatch/pull/80))

### Security

- A suspended workspace wakes only after the client proves it holds the key: the gateway waits for the second consecutive offer of one key, which sshpiperd makes only after it verifies the signature. ([#16](https://github.com/Harville-Labs/hatch/pull/16))
- A User can run only their own builds, pinned by digest. Before, any User could run any image under `images.buildRepository`, including another User's build. ([#28](https://github.com/Harville-Labs/hatch/pull/28))
- A `request_workspace` whose label patch fails now deletes its SandboxClaim. Before, it left a workspace that no quota counted. The new `ttl` cap stops a caller from holding a claimed workspace indefinitely. ([#27](https://github.com/Harville-Labs/hatch/pull/27))
- Dependencies are kept current by Renovate, and `scripts/check.sh` runs govulncheck. Building from source needs Go 1.27.5, which fixes standard library vulnerabilities reachable from hatch. ([#54](https://github.com/Harville-Labs/hatch/pull/54))
- Published images are signed keylessly with cosign and carry an SBOM and SLSA provenance. [Verify images](https://harville-labs.github.io/hatch/operate/verify/) gives the `cosign verify` command. ([#60](https://github.com/Harville-Labs/hatch/pull/60))

[Unreleased]: https://github.com/Harville-Labs/hatch/compare/v0.5.0...HEAD
[0.5.0]: https://github.com/Harville-Labs/hatch/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/Harville-Labs/hatch/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/Harville-Labs/hatch/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/Harville-Labs/hatch/compare/v0.1.8...v0.2.0
[0.1.8]: https://github.com/Harville-Labs/hatch/compare/v0.1.7...v0.1.8
[0.1.7]: https://github.com/Harville-Labs/hatch/compare/v0.1.6...v0.1.7
[0.1.6]: https://github.com/Harville-Labs/hatch/compare/v0.1.5...v0.1.6
[0.1.5]: https://github.com/Harville-Labs/hatch/compare/v0.1.4...v0.1.5
[0.1.4]: https://github.com/Harville-Labs/hatch/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/Harville-Labs/hatch/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/Harville-Labs/hatch/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/Harville-Labs/hatch/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/Harville-Labs/hatch/compare/v0.1.0-rc.6...v0.1.0
[0.1.0-rc.6]: https://github.com/Harville-Labs/hatch/compare/v0.1.0-rc.5...v0.1.0-rc.6
[0.1.0-rc.5]: https://github.com/Harville-Labs/hatch/compare/v0.1.0-rc.4...v0.1.0-rc.5
[0.1.0-rc.4]: https://github.com/Harville-Labs/hatch/compare/v0.1.0-rc.3...v0.1.0-rc.4
[0.1.0-rc.3]: https://github.com/Harville-Labs/hatch/compare/v0.1.0-rc.2...v0.1.0-rc.3
[0.1.0-rc.2]: https://github.com/Harville-Labs/hatch/compare/v0.1.0-rc.1...v0.1.0-rc.2
[0.1.0-rc.1]: https://github.com/Harville-Labs/hatch/releases/tag/v0.1.0-rc.1
