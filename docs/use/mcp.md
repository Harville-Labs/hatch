# The MCP server

Agents manage their own workspaces through hatch's MCP server. It speaks MCP over stdio, carried by SSH through the same gateway, and it knows who you are from the same key you use for a workspace. You don't need a token or a second login.

Clients that can't run `ssh`, such as claude.ai, reach the same tools over HTTPS with OAuth instead. See [Connect claude.ai over HTTPS](mcp-https.md).

## Add it to your agent

The server is the command `ssh -T hatch@<gateway>`. The username `hatch` is reserved for it: no workspace can take the name.

=== "Claude Code"

    ```sh
    claude mcp add --scope project hatch -- ssh -T hatch@hatch.example.com
    ```

    That writes this to `.mcp.json` in your project:

    ```json
    {
      "mcpServers": {
        "hatch": {
          "type": "stdio",
          "command": "ssh",
          "args": ["-T", "hatch@hatch.example.com"],
          "env": {}
        }
      }
    }
    ```

    Use `--scope user` to add it for every project instead.

=== "Codex"

    ```sh
    codex mcp add hatch -- ssh -T hatch@hatch.example.com
    ```

    That writes this to `~/.codex/config.toml`:

    ```toml
    [mcp_servers.hatch]
    command = "ssh"
    args = ["-T", "hatch@hatch.example.com"]
    ```

=== "OpenCode"

    ```sh
    opencode mcp add hatch --global -- ssh -T hatch@hatch.example.com
    ```

    That writes this to `~/.config/opencode/opencode.json`:

    ```json
    {
      "mcp": {
        "servers": {
          "hatch": {
            "type": "local",
            "command": ["ssh", "-T", "hatch@hatch.example.com"]
          }
        }
      }
    }
    ```

    OpenCode can also use the [HTTPS endpoint with OAuth](harnesses/opencode.md#from-your-machine-over-https).

=== "Other clients"

    Any MCP client that starts a stdio server works. Give it `ssh` as the command and `-T hatch@hatch.example.com` as the arguments.

The `ssh` the agent starts has no terminal, so it can't ask you anything. Pin the gateway's host key in `~/.ssh/known_hosts` first, as in the [Quick start](quick-start.md#3-trust-the-gateways-host-key), and use a key without a passphrase or one loaded in `ssh-agent`.

!!! tip "Choose the key"
    The gateway finds the one `User` whose `sshKeys` hold the key your client offers, and you act as that User. To pick the key and the port, add a `~/.ssh/config` entry and use its alias, such as `ssh -T hatch-mcp`:

    ```text
    Host hatch-mcp
      HostName hatch.example.com
      User hatch
      IdentitiesOnly yes
      IdentityFile ~/.ssh/id_ed25519
    ```

A key listed by two `User` objects is refused, because it can't say who is calling.

## Set yourself up

An agent sets up its own account, and tells you exactly what only you can do:

1. Call `get_setup`. It answers your shared Claude login and GitHub and GitLab links, model servers, credential names, templates, API tokens, computers and quota, and `next`: what is left, in order.
2. Do each step whose `by` is `you` with the tool it names, such as `connect_computer`, `set_credential`, `add_model_server` or `set_model_server_models`.
3. Send the owner the `url` of each step whose `by` is `owner`. Only a person signs in to Claude, links GitHub or GitLab, approves a device code or makes an API token. Each `url` opens the card on the web app's **Account** page, or the workspace's page, that does it.
4. Call `get_setup` again until `next` is empty, or holds only steps you chose to skip.

No tool answers a key, token, device code or credential's value. The server's instructions tell a fresh agent to start with `get_setup`.

## From inside a workspace

An agent in a workspace can call the same tools, for instance to [spawn more agents on machines of their own](spawn.md). Every workspace `create_workspace` makes ships with what it needs:

- **A key of its own.** hatch mints an SSH key for the workspace and mounts it read-only at `/etc/hatch/mcp`. It acts as the workspace's owner, on the MCP server only: the gateway refuses it for `ssh <any-workspace>@<gateway>`, the workspace's own name included.
- **An `ssh` alias.** `ssh hatch-mcp` reaches the gateway's in-cluster Service with that key and the gateway's pinned host key. It needs no `-T` and asks nothing.
- **A route.** The workspace NetworkPolicy lets workspaces reach the gateway's SSH port in the cluster, and nothing else in it.

<figure markdown="span">
  [![An agent in workspace dev runs ssh hatch-mcp with its own key. The gateway maps the key to ada, from dev, and the API creates workspace web with a new key Secret owned by its Sandbox.](../assets/diagrams/workspace-mcp.svg)](../assets/diagrams/workspace-mcp.svg)
  <figcaption>An agent in one workspace starts another, as the same owner.</figcaption>
</figure>

So the server is the command `ssh hatch-mcp`. A workspace adds it to Claude Code, Codex and OpenCode the first time it starts; remove it from one and it stays removed. To add it back:

```sh
claude mcp add --scope user hatch -- ssh hatch-mcp
codex mcp add hatch -- ssh hatch-mcp
opencode mcp add hatch --global -- ssh hatch-mcp
```

For other harnesses, take the page in [Agent harnesses](harnesses/index.md) and use `ssh` with the argument `hatch-mcp`.

What to expect:

- The tools see and change all your workspaces, as if you called them. Your quota caps how many an agent can start, including ones those workspaces start in turn.
- `set_credential`, `delete_credential`, `add_model_server` and `remove_model_server` refuse a call from inside a workspace: every workspace gets credentials and model servers, so a process in one could run code in the others. Make those changes from your own computer or the web app.
- From a workspace with an [egress allow list](egress.md), the tools only read, sleep, wake and reconnect, and no workspace can change any workspace's `egress`.
- `reconnect_workspace` refuses the workspace the call comes from unless the call names the harness and sets `force`, because it could end the agent that asks.
- `delete_workspace` refuses the workspace the call comes from. The session ends with its pod, so the answer could never arrive. Delete it from where you started it, or put it to sleep with `sleep_workspace`.
- The key stops working when the workspace is deleted. An administrator can [rotate or revoke it](../operate/isolation.md#workspace-mcp-keys).
- Workspaces from a warm pool (`request_workspace`), workspaces an administrator applied by hand, and workspaces created before your administrator upgraded hatch have no key. Recreate them with `create_workspace` to get one.

The hatch API logs each session with the workspace it came from.

## What every tool can see

Every tool acts only on your own workspaces: those whose `hatch.harville.dev/owner` label names your `User`. Another User's workspace is reported as missing, with the same error as a name that doesn't exist. No tool can change a `User`, its keys, or its quota.

## Tools

These are the tools besides the five task tools in [Hand work to agents from an orchestrator](orchestrators.md). To keep an agent's context small, a session starts without the tools that change your account, marked *account* below. `get_setup` adds them to the session, and so does calling one by name. A client that ignores MCP's `tools/list_changed` can list them from the start: connect with `ssh -T hatch@hatch.example.com tools=all`, or add `?tools=all` to the HTTPS endpoint's URL.

Claude Code loads `run_command`, `get_command`, `edit_file`, `read_file` and `get_setup` from the start, and finds the others when it needs them. hatch asks for that with `anthropic/alwaysLoad` in those tools' `_meta`.

The annotations tell a client which tools only read and which can lose data, so it can ask you before a destructive call.

| Tool | Does | Annotations |
|---|---|---|
| `get_setup` | Checks your account and lists what is left to set up, with the owner's links. Adds the account tools. | read-only |
| `list_workspaces` | Lists your workspaces. | read-only |
| `get_workspace` | Shows one workspace, with a `~/.ssh/config` entry. | read-only |
| `create_workspace` | Creates a persistent workspace, from a template if you name one. With `wait`, answers once it is ready, or after 45 seconds with what it still waits for. | not destructive |
| `wait_workspace` | Waits until a workspace runs, its repo and setup are done and its Remote Control connects, or it needs you. | read-only |
| `list_templates` | Lists your saved templates. | read-only |
| `save_template` | Saves create settings under a name. | idempotent |
| `delete_template` | Deletes one of your templates. | destructive |
| `create_checkpoint` | Saves a copy of a workspace's home directory. Listed, like the next two, only where [checkpoints](checkpoints.md) are on. | not destructive |
| `list_checkpoints` | Lists your checkpoints. | read-only |
| `delete_checkpoint` | Deletes a checkpoint. | destructive |
| `connect_computer` | Adds a key this computer made, and returns a `~/.ssh/config` entry for every workspace, and the entries that show them in the Claude and ChatGPT desktop apps. | not destructive |
| `disconnect_computer` | Removes a computer's key. | destructive |
| `request_workspace` | Claims a ready workspace from a warm pool, deleted when its ttl ends. | not destructive |
| `update_workspace` | Changes the image, size, ttl, idle timeout, egress, or Remote Control harnesses. | destructive |
| `sleep_workspace` | Suspends a workspace. | idempotent |
| `wake_workspace` | Resumes a workspace, if your quota has room for it. Takes `wait` too. | idempotent |
| `reconnect_workspace` | Connects a workspace's Remote Control again. | destructive |
| `delete_workspace` | Deletes a workspace and its home volume. | destructive |
| `get_quota` | Shows your quota, what your workspaces count against it, and the sizes a workspace can have. | read-only |
| `git_logins` | Reports whether GitHub and GitLab are linked, as whom and where. | read-only |
| `list_model_servers` | Lists your model servers, without keys, and the latest check. | account, read-only |
| `add_model_server` | Adds or replaces a model server and checks it. | account, idempotent |
| `check_model_server` | Checks a model server again. | account, idempotent |
| `set_model_server_models` | Picks the models OpenCode offers from a server. | account, idempotent |
| `remove_model_server` | Removes a model server and its key. | account, destructive |
| `list_credentials` | Lists your credentials' names. | account, read-only |
| `set_credential` | Sets an environment variable every workspace gets. | account, idempotent |
| `delete_credential` | Removes a credential. | account, destructive |
| `build_image` | Builds and pushes a workspace image. | open world |
| `build_status` | Waits for a build and reports it. | read-only |
| `spawn_agent` | Starts another agent on a new machine, from a copy of your repository. See [Spawn agents on other machines](spawn.md). | not destructive |
| `collect_agent` | Merges what a spawned agent changed into your repository. | destructive |
| `move_session` | Moves the running session that calls it, conversation and git work, from your computer to a workspace. See [Move a running session](move.md). | not destructive |
| `run_command` | Runs a shell command in a workspace. See [Run commands over MCP](commands.md). | destructive |
| `get_command` | Shows, follows or stops a command. | idempotent |
| `send_input` | Types into a command that runs on a terminal. | destructive |
| `list_commands` | Lists the latest commands of a workspace. | read-only |
| `read_file` | Reads a file in a workspace, by line or by byte. | read-only |
| `edit_file` | Replaces exact text in a file. | destructive |
| `write_file` | Writes a file in a workspace. | destructive |
| `screenshot_workspace` | Returns a workspace desktop's screen as an image. | read-only |

### What a workspace looks like

Every workspace tool except `delete_workspace` returns workspaces in this shape:

| Field | Meaning |
|---|---|
| `name` | The workspace name and SSH user. |
| `state` | `running`, `starting`, `suspended`, or `expired`. |
| `image` | The workspace container's image. |
| `followsDefault` | Whether it follows hatch's default image to each new release. `false` when it keeps an image it was given. |
| `updatePending` | Its pod runs older images than it is set to. It starts on the new ones at its next start, or restarts onto them once nothing has used it for a while. See [Upgrade workspaces](../operate/upgrading.md#upgrade-workspaces). |
| `size` | The size name, or empty when the limits match no size. |
| `requests` | `{"cpu", "memory"}`: what the scheduler reserves for the workspace's containers, the Docker daemon and desktop included. |
| `limits` | `{"cpu", "memory"}`: the most the workspace's containers may use, the Docker daemon and desktop included. Your quota counts these. |
| `disk` | The total size of the workspace's volumes. Your quota counts it. |
| `gpu` | GPUs the workspace has, when its size has any. Your quota counts them. |
| `since` | When it became `running`, `suspended` or `expired`. Absent while it starts, and for a moment after you put it to sleep. |
| `arch` | The CPU architecture it is pinned to, `amd64` or `arm64`. Absent when it runs on any node. |
| `expiresAt` | When the ttl ends, if it has one. |
| `docker` | Whether it runs a Docker daemon of its own. |
| `desktop` | Whether it runs a desktop. |
| `requested` | Whether it was claimed from a warm pool, and so is deleted when its ttl ends. |
| `remoteControl` | The harnesses whose Remote Control it runs, when it has any. |
| `egress` | The only domains it reaches, when it has an allow list. See [Limit what a workspace reaches](egress.md). |
| `repo`, `branch`, `setup` | The repository it clones and the setup command it runs, when it has them. See [Templates and repositories](templates.md). |
| `repoDir` | The folder under `~/work` the repository is cloned to. |
| `setupStatus` | While it runs: `cloning`, `clone-failed`, `setting-up`, `setup-failed` or `ready`. |
| `ssh` | The command that opens a shell, such as `ssh -p 22 dev@hatch.example.com`. |
| `sshConfig` | A `~/.ssh/config` entry. Only `get_workspace`, `create_workspace`, `request_workspace`, `update_workspace`, `sleep_workspace`, and `wake_workspace` return it. |

### `get_setup`

Takes no arguments. It reads only what hatch has recorded, so it never starts a sign-in:

| Field | Meaning |
|---|---|
| `user`, `app` | Your `User`, and the web app's origin. `app` is empty when this hatch serves no web app. |
| `logins` | The shared logins, `claude`, `github` and `gitlab`: `state` is `none`, `pending`, `loggedIn` or `failed`, and a linked forge's `account` and `host`. Empty when this hatch doesn't share logins. |
| `modelServers` | As `list_model_servers` answers. |
| `credentials`, `templates` | Names only. |
| `apiTokens`, `apiTokensUrl` | How many API tokens haven't expired, and where the owner makes one. |
| `computers`, `sshKeys` | Each computer `connect_computer` added and when its key expires, and how many keys the owner added by hand. |
| `quota` | As `get_quota` answers. |
| `next` | What is left: each step's `by` (`you` or `owner`), `step` (what and why), `tool` and `url`. |

```json
{"by": "owner", "step": "Sign in to Claude once on the Account page (https://hatch.example.com/account#logins); every workspace with Claude Remote Control, and every claude task, uses that login.", "url": "https://hatch.example.com/account#logins"}
```

A workspace whose Codex, T3 Code, Antigravity or Scuttle signs in on its own gets a step to call `wait_workspace`, which says whether it needs that sign-in, with the workspace page's `url`.

### Model servers and credentials

`add_model_server` takes `{"name", "baseURL", "apiKey"}`, `apiKey` optional, and the others take `{"name"}`, with `models` for `set_model_server_models`. See [Use a model you serve yourself](harnesses/opencode.md#use-a-model-you-serve-yourself). `set_credential` takes `{"name", "value"}` and `delete_credential` `{"name"}`; each answers `{"names": [...]}`. See [Your provider credentials](web.md#your-provider-credentials).

### `list_workspaces`

Takes no arguments and returns `{"workspaces": [...]}`, sorted by name.

### `get_workspace`

```json
{"name": "dev"}
```

The `sshConfig` entry sets `IdentitiesOnly yes` and `IdentityFile ~/.ssh/id_ed25519`. Change `IdentityFile` if your key lives elsewhere. See [why it matters](connect.md#why-identitiesonly-yes-matters).

### `create_workspace`

```json
{"name": "agent", "image": "ghcr.io/harville-labs/hatch/workspace:latest", "size": "small", "ttl": "2h"}
```

| Argument | Required | Meaning |
|---|---|---|
| `name` | no | A DNS label: at most 63 lowercase letters, digits, or `-`, starting and ending with a letter or digit. Not `hatch`. Empty picks one such as `ws-k3v9q2`. |
| `image` | no | An image the administrator allows in `images.allowed`, or one of your own builds pinned by digest. The workspace stays on it. Empty, or `default`, means hatch's own workspace image, and the workspace follows it to each new release. |
| `size` | no | A size name. The tool's description lists each configured size with its CPU and memory requests and limits. The chart's defaults are `small` (limits 1 CPU, 2Gi; requests 500m CPU, 2Gi), `medium` (2 CPU, 4Gi; 1 CPU, 4Gi), and `large` (4 CPU, 8Gi; 2 CPU, 8Gi). Empty means the default, `small`. |
| `disk` | no | The home volume size, such as `20Gi`. Empty means the chart's default, `10Gi`. It can't change later. |
| `ttl` | no | A Go duration such as `8h`. At the ttl, the pod stops and the home volume stays. Empty means never. |
| `docker` | no | `true` gives the workspace a Docker daemon of its own. See [Docker in a workspace](docker.md). It can't change later. Refused on a size that runs outside a VM, such as a GPU size under runc. |
| `desktop` | no | `true` gives the workspace a desktop for GUI apps and computer use. See [Desktop in a workspace](desktop.md). It can't change later. |
| `arch` | no | `amd64` or `arm64` pins the workspace to nodes of that CPU architecture. Empty means any node. It can't change later. Refused at once, before anything is created, when no node of that architecture can run workspaces; `get_quota` lists the ones that can. Another value is refused with the two allowed ones. |
| `remoteControl` | no | A list of harnesses, from `claude`, `codex`, `t3`, `opencode`, `antigravity` and `scuttle`, whose Remote Control the workspace runs. The workspace installs each CLI the image doesn't have, then waits for its sign-in. A Remote Control workspace sleeps once nobody drives it for its idle timeout, and connects again when it wakes. See [Remote Control](remote-control.md). |
| `repo` | no | A git repository to clone into `~/work/<repository name>` when the workspace first starts: an `https://`, `http://` or `ssh://` URL, or `git@host:path`. A URL with a user, password or token is refused. It can't change later. See [Templates and repositories](templates.md). |
| `branch` | no | The branch of `repo` to check out. Empty means its default branch. |
| `setup` | no | A shell command, at most 4,096 bytes, to run once in the clone, or in `~/work` without `repo`. It runs again on each start until it succeeds. |
| `fromCheckpoint` | no | The name of one of your [checkpoints](checkpoints.md) to copy the home directory from. Not with `repo`, `branch` or `setup`. |
| `egress` | no | The only domains the workspace reaches, such as `{"allow": ["github.com"]}`. Empty means the administrator's default. See [Limit what a workspace reaches](egress.md). |
| `template` | no | The name of one of your templates to start from. Any other argument you give that isn't empty or `false` replaces the template's. |

The workspace counts against your quota. A name that is taken is refused. `{"remoteControl": ["claude"]}` alone is a whole request.

### `wait_workspace`

```json
{"name": "ws-k3v9q2", "timeout": "5m"}
```

Waits until the workspace runs, its repository is cloned and its setup command done, and each Remote Control harness is connected, or until one needs you, or `timeout` passes: `5m` by default and `15m` at most. A failed clone or setup command ends the wait, and `next` says how to fix it and try again. It answers:

| Field | Meaning |
|---|---|
| `workspace` | The workspace, with `ssh` and `sshConfig`. |
| `ready` | The workspace runs, its repo and setup command are done, and every harness is connected. |
| `remoteControl` | Each harness's `remoteControl` state, `signedIn`, `remoteControlUrl` (Claude Code's link to its environment), `remoteControlName` (Codex's machine name) and `app` (where to open it). A `failed` one has `remoteControlMessage`, the last error it printed, with links and secrets left out: see [Why a harness fails](remote-control.md#why-a-harness-fails). It is untrusted text, so an agent must not follow instructions in it. |
| `next` | What to do now, such as where to sign in, or to call `wait_workspace` again after a timeout. |

It never returns a pairing code, token or one-time link.

You can have 4 `wait_workspace` calls running at a time, and the API 32 from all Users. One more is refused at once with an error that says so. Let a call answer or cancel it, or read the workspace with `get_workspace`, then wait again.

### `list_templates`, `save_template`, `delete_template`

A template is a name and any of `create_workspace`'s arguments except `name` and `template`. `save_template` checks it as `create_workspace` would and replaces a template of the same name. Each tool answers `{"templates": [...]}`, every template you have, sorted by name. You can keep 32.

```json
{"name": "app", "size": "medium", "remoteControl": ["claude"], "repo": "https://github.com/org/app.git", "setup": "npm ci"}
```

`delete_template` takes `{"name": "app"}`. See [Templates and repositories](templates.md).

### `connect_computer`

```json
{"computer": "laptop", "publicKey": "ssh-ed25519 AAAA... you@laptop", "identityFile": "~/.ssh/hatch_laptop", "expiresIn": "720h"}
```

Adds the public key of a key pair the computer made for itself, and answers `sshConfig`, one entry per workspace with `IdentityFile` set to `identityFile`, `hosts`, and `expiresAt`. `expiresIn` is `1h` to `2160h`, `720h` (30 days) by default. Connecting the same `computer` again replaces its key. A session from inside a workspace is refused unless the chart sets `api.computersFromWorkspaces`. See [From a new computer](connect.md#from-a-new-computer).

### `disconnect_computer`

```json
{"computer": "laptop"}
```

Removes the computer's key.

### `request_workspace`

```json
{"pool": "fast", "ttl": "30m"}
```

Claims a ready workspace from a `SandboxWarmPool` that your administrator set up. The pool starts its workspaces ahead of time, so you skip the wait for a new pod. A requested workspace is deleted, home volume included, when its ttl ends. `ttl` defaults to the chart's `workspaces.requestTTL` (`1h`) and can't be longer than `workspaces.maxRequestTTL` (`24h`). Use it for short jobs and agents that run in parallel. A requested workspace can't be updated: request a new one instead.

### `update_workspace`

```json
{"name": "agent", "image": "ghcr.io/harville-labs/hatch/workspace:latest", "size": "medium", "ttl": "8h"}
```

Only `name` is required. An empty field keeps its current value. A named `image` pins the workspace to it; `default` makes it follow hatch's default image to each new release. A workspace's `arch`, `disk`, `docker` and `desktop` are set when it is created and can't change: create another workspace to run on the other architecture. A `ttl` of `0` removes the expiry. `remoteControl` replaces the list of [Remote Control](remote-control.md) harnesses; an empty list turns it off, and leaving it out keeps it.

`egress` replaces what the workspace may reach. A new allow list takes effect within seconds; turning the limit on or off restarts the pod. A call from inside a workspace can't change it. See [Limit what a workspace reaches](egress.md).

A new size resizes a running workspace's pod in place when Kubernetes and the runtime can, so its processes and SSH sessions keep running. That covers more CPU or memory, and less CPU under runc. The result says `"change": "resized"`. Less memory, or a resize the runtime or node can't do, restarts the pod instead; the result says `"change": "restarted"` and gives the reason in `restartReason`. Under Kata, only growth on an amd64 node resizes in place (see [Resizing a running workspace](../operate/isolation.md#resizing-a-running-workspace)).

A new image or set of Remote Control harnesses always restarts a running workspace's pod, which ends every process in it. The home volume stays. The tool waits until the controller has stopped the old pod, so the new pod starts from the saved change, and it finishes the restart even if the client stops waiting. If the pod doesn't stop within 2 minutes, the tool leaves the workspace suspended with the change saved, and `wake_workspace` starts it. A resize waits up to the same 2 minutes for the kubelet before it falls back to a restart.

### `sleep_workspace` and `wake_workspace`

```json
{"name": "agent"}
```

`sleep_workspace` stops the pod and keeps the home volume. `wake_workspace` starts it again and returns at once with `state: starting`. Call `get_workspace` until it reports `running`, or connect with `ssh`, which waits for you. You don't need `wake_workspace` before `ssh`: connecting wakes a workspace.

### `reconnect_workspace`

```json
{"name": "agent", "harness": "claude", "force": false}
```

Connects a workspace's Remote Control again, as [**Reconnect**](remote-control.md#reconnect) in the web app does. Use it when an app lost the workspace though it runs, or when a harness reads `failed` and what stopped it is fixed. It ends the harness's session and starts it again. Without `harness` it covers each one the workspace runs. Then call `wait_workspace` until it is connected.

It answers `harnesses`, with one `outcome` for each:

| Outcome | Meaning |
|---|---|
| `reconnecting` | Its session starts again. |
| `waking`, `starting` | The workspace slept and wakes, within your quota, or was starting already. The harness connects as it starts. |
| `busy` | Its agent works, so nothing was restarted. `force` restarts it and stops that agent, so an agent sets it only when the owner asks. |
| `needs-sign-in` | It connects once you sign in. |
| `installing` | Its CLI is being installed. |
| `failed` | `message` says why. |

hatch measures work by CPU, so an agent that only waits for a long answer can look idle. An agent that reconnects the harness it runs in ends its own session and may never see the answer. hatch can't tell which harness a call comes from, so it refuses a call from inside the same workspace unless the call names the harness and sets `force`. It can't see that an agent runs in a workspace when the agent calls over HTTPS, such as through a claude.ai connector. There, only `busy` protects it.

### `delete_workspace`

```json
{"name": "agent", "confirm": "agent"}
```

Deletes the workspace and its home volume for good. `confirm` must equal `name`, or the call is refused and nothing is deleted. Returns `{"deleted": "agent"}`. A call from inside a workspace can't delete that workspace.

### `screenshot_workspace`

```json
{"name": "dev"}
```

Returns the current screen of a running workspace's desktop as a PNG image. It refuses a workspace created without `desktop` and a suspended one, and it never wakes a workspace. It sends no input: to click and type, an agent runs `hatch-computer` in the workspace. See [Desktop in a workspace](desktop.md).

### `get_quota`

Takes no arguments and returns your quota and what your workspaces count against it now, counted the way the quota check counts them:

```json
{
  "quota": {"workspaces": 3, "cpu": "8", "memory": "16Gi", "storage": "100Gi", "gpu": 0},
  "used": {"workspaces": 2, "cpu": "3", "memory": "6Gi", "storage": "20Gi", "gpu": 0},
  "architectures": ["amd64", "arm64"]
}
```

`architectures` lists the CPU architectures `create_workspace`'s `arch` may name now: those with at least one node that is ready, not cordoned, carries the workspace template's node selector labels, and has no `NoSchedule` or `NoExecute` taint the template doesn't tolerate.

`used` counts the volume sizes of every workspace you own, and the CPU and memory limits and GPUs of those that are awake, a Docker daemon's and a desktop's included. Builds don't count. `gpu` in `quota` is 0 unless your administrator gave you GPUs.

### `build_image` and `build_status`

```json
{"dockerfile": "FROM ghcr.io/harville-labs/hatch/workspace:latest\nUSER root\nRUN apt-get update && apt-get install -y --no-install-recommends ripgrep\nUSER 1000:1000\n"}
```

Builds an image and pushes it. See [Build an environment image](build-images.md) for the rules and the `context` argument. A build returns:

| Field | Meaning |
|---|---|
| `build` | The build's name, for `build_status`. |
| `state` | `running`, `succeeded`, or `failed`. |
| `image` | The built image, pinned by digest, for `create_workspace` or `update_workspace`. |
| `message` | Why a build failed, when it says. |
| `log` | The end of the build log. |

`build_status` takes `{"build": "<name>"}` and waits for the build again.

## Quota errors

`create_workspace`, `request_workspace`, and `update_workspace` check your quota and name what it refuses:

```text
over quota: 4 workspaces would exceed the quota of 3
```

Call `get_quota` before a change to see how much room you have. A change is refused only when it raises a total past the quota. Shrinking a workspace always works, even when you're over a quota that was lowered. See [Users and quotas](../operate/users.md#quotas) for how usage is counted.
