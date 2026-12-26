# Agent harnesses

Every coding-agent harness reaches a workspace one of two ways. A CLI harness runs in the workspace, inside `tmux` while you're away. A desktop app or editor runs on your machine and connects to the workspace over SSH. Each page below covers the same five steps: connect, install, authenticate the model provider, add the hatch MCP server, and leave an agent running.

## Compare harnesses

| Harness | Where the agent runs | Install in the workspace | Unattended mode | hatch MCP server |
|---|---|---|---|---|
| [Claude Code](claude-code.md) | Workspace | `claude.ai/install.sh` | `claude -p`, `claude remote-control` | `claude mcp add` |
| [Claude app](claude-app.md) | Workspace, started by the app | The app copies its own | The app's session | App settings |
| [claude.ai](../mcp-https.md) | Anthropic's cloud | Nothing | Not applicable | HTTPS connector |
| [Codex CLI](codex.md) | Workspace | In the image | `codex exec` | `codex mcp add` |
| [ChatGPT app (Codex)](codex-app.md) | Workspace, started by the app | Codex CLI | The app's session | `codex mcp add` in the workspace |
| [Antigravity CLI](antigravity.md) | Workspace | `antigravity.google/cli/install.sh` | `agy -p` | `agy mcp add` |
| [Grok Build (formerly Cursor)](grok-build.md) | Workspace | `x.ai/cli/unified/install.sh` | `grok -p` | `grok mcp add` |
| [T3 Code](t3-code.md) | Workspace | `t3.codes/install.sh` | `t3 serve` | Through each provider CLI |
| [Scuttle](scuttle.md) | Workspace | `api.usescuttle.com/install.sh` | `scuttle service run` | Through each provider CLI |
| [OpenCode](opencode.md) | Workspace, or your machine | In the image | `opencode run`, `opencode serve` | `opencode mcp add`, over SSH or HTTPS |
| [Pi](pi.md) | Workspace | `pi.dev/install.sh` | `pi -p` | `pi mcp add` |

[Leave an agent running](leave-running.md) covers `tmux`, each harness's unattended mode, and what keeps a workspace awake.

## What "tested" means on these pages

Each page has a table that marks every step tested or not tested. A tested step was run on a kind cluster with hatch installed from `main`, in a workspace reached over the gateway:

- **Install**: the official installer ran, before Codex and OpenCode were in the image, over a non-interactive `ssh dev '<installer>'`, and the version command printed a version. The page gives the version seen.
- **MCP server**: the harness's own `mcp add` command wrote the configuration shown on the page. Only OpenCode was run against the hatch MCP server from inside a workspace, with `ssh hatch-mcp`. See [the next section](#the-hatch-mcp-server-from-inside-a-workspace).

The cluster ran on arm64, so every CLI installed its `linux-arm64` build. No step that needs a model provider account was run: no login, no API key, and no agent turn. The one exception is OpenCode, which the end-to-end test points at a stand-in OpenAI-compatible model server in the cluster. Credentials from the `hatch-env-<user>` Secret were not tried on this cluster. The end-to-end test checks that they reach every kind of session. Desktop apps and editors weren't driven.

## Provider credentials

Every CLI harness needs a credential for its model provider: an API key in an environment variable, or a login that it saves in your home directory. A saved login stays on the home volume across sleeps.

Set your keys under **Credentials** in the [web app](../web.md#your-provider-credentials), or ask your administrator to put them in your `hatch-env-<user>` Secret. Each key in it becomes an environment variable in every SSH session in your workspaces, including a non-interactive `ssh dev cmd` and the shell inside `tmux`. See [Use your provider credentials](../agents.md#use-your-provider-credentials), and [Give a user credentials](../../operate/users.md#give-a-user-credentials) for the administrator's side. Each harness page names its variables.

An agent that is already running keeps the values it started with. After a key changes, restart the agent.

## The hatch MCP server from inside a workspace

The MCP client starts the [MCP server](../mcp.md) wherever the harness runs. For a CLI harness, that is the workspace. A workspace `create_workspace` made already holds a key and an `ssh` alias for it, so there the server is the command `ssh hatch-mcp`. Don't copy your own private key into a workspace.

Each page shows the harness's `mcp add` command, or the file to write where it has none, with `ssh -T hatch@hatch.example.com` as the command. Inside a workspace, use `ssh hatch-mcp` instead, for example `claude mcp add --scope user hatch -- ssh hatch-mcp`. See [From inside a workspace](../mcp.md#from-inside-a-workspace) for what the key may do and which workspaces have one.

## Desktop apps and editors

An app that connects over SSH needs the workspace in your `~/.ssh/config` with `IdentitiesOnly yes`, or it can't wake a sleeping workspace. See [Connect your tools](../connect.md#why-identitiesonly-yes-matters). Pick `/home/hatch` or a directory under it as the project folder: everything outside `/home/hatch` resets when the pod restarts.
