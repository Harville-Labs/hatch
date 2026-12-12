# Agent harnesses

Every coding-agent harness reaches a workspace one of two ways. A CLI harness is installed in the workspace and runs there, inside `tmux` while you're away. A desktop app or editor runs on your machine and connects to the workspace over SSH. Each page below covers the same five steps: connect, install, authenticate the model provider, add the hatch MCP server, and leave an agent running.

## Compare harnesses

| Harness | Where the agent runs | Install in the workspace | Unattended mode | hatch MCP server |
|---|---|---|---|---|
| [Claude Code](claude-code.md) | Workspace | `claude.ai/install.sh` | `claude -p`, `claude remote-control` | `claude mcp add` |
| [Claude app](claude-app.md) | Workspace, started by the app | The app copies its own | The app's session | App settings |
| [claude.ai](../mcp-https.md) | Anthropic's cloud | Nothing | Not applicable | HTTPS connector |
| [Codex CLI](codex.md) | Workspace | `chatgpt.com/codex/install.sh` | `codex exec` | `codex mcp add` |
| [ChatGPT app (Codex)](codex-app.md) | Workspace, started by the app | Codex CLI | The app's session | `codex mcp add` in the workspace |
| [Antigravity CLI](antigravity.md) | Workspace | `antigravity.google/cli/install.sh` | `agy -p` | `agy mcp add` |
| [Gemini CLI](gemini-cli.md) | Workspace | `npm install -g` | `gemini -p` | `gemini mcp add` |
| [Grok Build](grok-build.md) | Workspace | `x.ai/cli/unified/install.sh` | `grok -p` | `grok mcp add` |
| [GitHub Copilot CLI](copilot-cli.md) | Workspace | `gh.io/copilot-install` | `copilot -p` | `copilot mcp add` |
| [VS Code with Cline or Roo Code](vscode.md) | Workspace, through VS Code's server | VS Code installs its server. The Cline CLI: `npm install -g cline` | `cline` headless | `cline mcp add`, or the extension's settings |
| [T3 Code](t3-code.md) | Workspace | `t3.codes/install.sh` | `t3 serve` | Through each provider CLI |
| [OpenCode](opencode.md) | Workspace | `opencode.ai/v2/install` | `opencode run`, `opencode serve` | `opencode mcp add` |
| [Amp](amp.md) | Workspace | `ampcode.com/install.sh` | `amp -x`, runners | `amp mcp add` |
| [Kiro](kiro.md) | Workspace | `cli.kiro.dev/install` | `kiro-cli chat --no-interactive` | `kiro-cli mcp add` |
| [Junie](junie.md) | Workspace | `junie.jetbrains.com/install.sh` | `junie` with a task | Edit `~/.junie/mcp/mcp.json` |
| [Goose](goose.md) | Workspace | `download_cli.sh` from GitHub | `goose run` | Edit `~/.config/goose/config.yaml` |
| [Factory Droid](droid.md) | Workspace | `app.factory.ai/cli` | `droid exec` | `droid mcp add` |
| [Aider](aider.md) | Workspace | `aider.chat/install.sh` | `aider --message` | None |
| [Pi](pi.md) | Workspace | `pi.dev/install.sh` | `pi -p` | `pi mcp add` |
| [Zed](zed.md) | Your machine, with tools in the workspace | Zed copies its server | None | Zed settings |

[Leave an agent running](leave-running.md) covers `tmux`, each harness's unattended mode, and what keeps a workspace awake.

## What "tested" means on these pages

Each page has a table that marks every step tested or not tested. A tested step was run on a kind cluster with hatch installed from `main`, in a workspace reached over the gateway:

- **Install**: the official installer ran over a non-interactive `ssh dev '<installer>'`, and the version command printed a version. The page gives the version seen.
- **MCP server**: the harness's own `mcp add` command wrote the configuration shown on the page. No harness called the hatch MCP server from inside the workspace. See [the next section](#the-hatch-mcp-server-from-inside-a-workspace) for why.

The cluster ran on arm64, so every CLI installed its `linux-arm64` build. No step that needs a model provider account was run: no login, no API key, and no agent turn. Credentials from the `hatch-env-<user>` Secret were not tried on this cluster. The end-to-end test checks that they reach every kind of session. Desktop apps and editors weren't driven.

## Provider credentials

Every CLI harness needs a credential for its model provider: an API key in an environment variable, or a login that it saves in your home directory. A saved login stays on the home volume across sleeps.

Ask your administrator to put your keys in your `hatch-env-<user>` Secret. Each key in it becomes an environment variable in every SSH session in your workspaces, including a non-interactive `ssh dev cmd` and the shell inside `tmux`. See [Use your provider credentials](../agents.md#use-your-provider-credentials), and [Give a user credentials](../../operate/users.md#give-a-user-credentials) for the administrator's side. Each harness page names its variables.

An agent that is already running keeps the values it started with. After a key changes, restart the agent.

## The hatch MCP server from inside a workspace

The MCP client starts the [MCP server](../mcp.md) wherever the harness runs. For a CLI harness, that is the workspace. A workspace `create_workspace` made already holds a key and an `ssh` alias for it, so there the server is the command `ssh hatch-mcp`. Don't copy your own private key into a workspace.

Each page shows the harness's `mcp add` command, or the file to write where it has none, with `ssh -T hatch@hatch.example.com` as the command. Inside a workspace, use `ssh hatch-mcp` instead, for example `claude mcp add --scope user hatch -- ssh hatch-mcp`. See [From inside a workspace](../mcp.md#from-inside-a-workspace) for what the key may do and which workspaces have one.

## Desktop apps and editors

An app that connects over SSH needs the workspace in your `~/.ssh/config` with `IdentitiesOnly yes`, or it can't wake a sleeping workspace. See [Connect your tools](../connect.md#why-identitiesonly-yes-matters). Pick `/home/hatch` or a directory under it as the project folder: everything outside `/home/hatch` resets when the pod restarts.
