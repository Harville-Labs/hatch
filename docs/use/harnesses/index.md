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
| [VS Code with Cline or Roo Code](vscode.md) | Workspace, through VS Code's server | VS Code installs its server; `npm install -g cline` for the CLI | `cline` headless | `cline mcp add`, or the extension's settings |
| [T3 Code](t3-code.md) | Workspace | `t3.codes/install.sh` | `t3 serve` | Through each provider CLI |
| [OpenCode](opencode.md) | Workspace | `opencode.ai/v2/install` | `opencode run`, `opencode serve` | `opencode mcp add` |
| [Amp](amp.md) | Workspace | `ampcode.com/install.sh` | `amp -x`, runners | `amp mcp add` |
| [Kiro](kiro.md) | Workspace | `cli.kiro.dev/install` | `kiro-cli chat --no-interactive` | `kiro-cli mcp add` |
| [Junie](junie.md) | Workspace | `junie.jetbrains.com/install.sh` | `junie` with a task | Edit `~/.junie/mcp/mcp.json` |
| [Goose](goose.md) | Workspace | `download_cli.sh` from GitHub | `goose run` | Edit `~/.config/goose/config.yaml` |
| [Factory Droid](droid.md) | Workspace | `app.factory.ai/cli` | `droid exec` | `droid mcp add` |
| [Aider](aider.md) | Workspace | `aider.chat/install.sh` | `aider --message` | None |
| [Pi](pi.md) | Workspace | `pi.dev/install.sh` | `pi -p` | `pi mcp add` |
| [Zed](zed.md) | Your machine; tools run in the workspace | Zed copies its server | None | Zed settings, on your machine |

[Leave an agent running](leave-running.md) covers `tmux`, each harness's unattended mode, and what keeps a workspace awake.

## What "tested" means on these pages

Each page has a table that marks every step tested or not tested. A tested step was run on a kind cluster with hatch installed from `main`, in a workspace reached over the gateway:

- **Install**: the official installer ran over a non-interactive `ssh dev '<installer>'`, and the version command printed a version. The page gives the version seen.
- **MCP server**: the harness's own `mcp add` command wrote the configuration shown on the page. No harness called the hatch MCP server from inside the workspace. See [the next section](#the-hatch-mcp-server-from-inside-a-workspace) for why.

The cluster ran on arm64, so every CLI installed its `linux-arm64` build. No step that needs a model provider account was run: no login, no API key, and no agent turn. Desktop apps and editors weren't driven.

## Provider credentials

Every CLI harness needs a credential for its model provider: an API key in an environment variable, or a login that it saves in your home directory. A saved login stays on the home volume across sleeps.

Workspaces don't get environment variables from Kubernetes Secrets yet. That is [issue #45](https://github.com/Harville-Labs/hatch/issues/45). Until it lands, keep your keys in a file only you can read, and load it in the shell that starts the agent:

```sh
install -m 600 /dev/null ~/.agent-env
echo 'ANTHROPIC_API_KEY=sk-ant-...' >>~/.agent-env
set -a; . ~/.agent-env; set +a
```

A non-interactive `ssh dev cmd` doesn't read `~/.bashrc` or `~/.profile`, so load the file in the same command: `ssh dev 'set -a; . ~/.agent-env; set +a; claude -p "..."'`. Anyone who can log in to the workspace can read the file. Each harness page names its variables.

## The hatch MCP server from inside a workspace

The [MCP server](../mcp.md) is the command `ssh -T hatch@<gateway>`. The MCP client starts it wherever the harness runs. For a CLI harness, that is the workspace, and it needs two things there:

- **A route to the gateway.** Workspaces reach only DNS and the internet. The chart's network policy blocks private address ranges, so a workspace reaches the gateway only when the gateway has a public address. Ask your administrator. If it doesn't, add the MCP server to an agent on your own machine instead.
- **A key and the gateway's host key.** Put a private key whose public half is in your `User` in the workspace, and pin the gateway's host key in the workspace's `~/.ssh/known_hosts`. Any key in your `User` can open every workspace you own and call every MCP tool. An agent that holds it can delete your workspaces, so give it a key you are willing to share with that agent.

Each page shows the harness's `mcp add` command, or the file to write where it has none, with `hatch.example.com` as the gateway. Use a `~/.ssh/config` alias instead, as [The MCP server](../mcp.md#add-it-to-your-agent) shows, to pick the key and port.

## Desktop apps and editors

An app that connects over SSH needs the workspace in your `~/.ssh/config` with `IdentitiesOnly yes`, or it can't wake a sleeping workspace. See [Connect your tools](../connect.md#why-identitiesonly-yes-matters). Pick `/home/hatch` or a directory under it as the project folder: everything outside `/home/hatch` resets when the pod restarts.
