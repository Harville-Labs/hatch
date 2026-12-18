# Claude Code

Claude Code is Anthropic's CLI agent. Install it in the workspace and run it there.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the installer ran over `ssh dev`, and `claude --version` printed `2.1.346` |
| Authenticate | Not tested: no Anthropic credentials |
| Add the hatch MCP server | Tested: `claude mcp add` wrote the configuration below |
| Leave it running | Not tested: no Anthropic credentials |

## Connect

Use a `~/.ssh/config` entry for the workspace, as in [Connect your tools](../connect.md), then `ssh dev`. To run Claude Code from the Claude desktop app instead, see [Claude app](claude-app.md).

## Install

A workspace with [Remote Control](../remote-control.md) for it runs this installer itself when `claude` is missing. Otherwise, install it once.

```sh
ssh dev 'curl -fsSL https://claude.ai/install.sh | bash'
ssh dev 'claude --version'
```

The installer puts `claude` in `~/.local/bin`, which is on `PATH` in every session. Claude Code updates itself in the background.

## Authenticate

Pick one:

- **An API key.** Set `ANTHROPIC_API_KEY`. Claude Code uses it without asking under `claude -p`.
- **A subscription token.** On a machine with a browser, run `claude setup-token`. It prints a token that lasts a year. Set it as `CLAUDE_CODE_OAUTH_TOKEN` in the workspace. The token can't start Remote Control.
- **A browser login.** Run `claude auth login` in the workspace and follow the sign-in link it prints. It saves the login in `~/.claude/.credentials.json`, on the home volume. `claude auth status` shows when it expires. When your operator turns on [shared logins](../logins.md), that file is shared by all your workspaces, so you log in once.

To set the key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

```sh
claude mcp add --scope user hatch -- ssh -T hatch@hatch.example.com
```

That writes this to `~/.claude.json`:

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

The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `claude` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal, use print mode:

```sh
claude -p --permission-mode acceptEdits "fix the failing test" >~/task.log
claude -p --continue "now update the changelog"
```

`claude -p` starts in a mode that denies tool calls needing approval. Grant what the task needs with `--permission-mode` or `--allowedTools`.

To drive the session from claude.ai or the Claude mobile app, run `claude remote-control` in `tmux`. It needs a claude.ai subscription login: an API key or a `setup-token` token doesn't work. Run by hand, the first run asks two questions, whether to trust the directory and whether to turn on Remote Control; the workspace's supervisor answers both for `~/work`. It exits after about 10 minutes without a network connection. To have the workspace run it and start it again whenever it exits, create the workspace with `remoteControl`. See [Remote Control](../remote-control.md).

## Remote Control

Claude Code has Remote Control: `claude remote-control` ([Claude Code docs](https://code.claude.com/docs/en/remote-control)). Pass `"remoteControl": ["claude"]` and the workspace runs `claude remote-control --spawn=same-dir`. It authenticates with the claude.ai browser login in `~/.claude/.credentials.json`. That login is the one hatch can share across all your workspaces, when your operator turns on [shared logins](../logins.md). Once:

```sh
ssh -t dev claude auth login
```

The supervisor installs Claude Code if it is missing and answers its first-run questions. Once it connects, the web app and `wait_workspace` give the link to the workspace's environment on claude.ai/code.

Claude Code's Remote Control was tried by hand on a cluster. See [Remote Control](../remote-control.md).

## Limits

- A `claude remote-control` you start by hand keeps the workspace awake while it runs, even when no agent is working. Run it through [Remote Control](../remote-control.md) instead and the workspace sleeps once nobody drives it. See [What keeps the workspace awake](leave-running.md#what-keeps-the-workspace-awake).
- A browser login expires. A long unattended job is safer with `ANTHROPIC_API_KEY` or `CLAUDE_CODE_OAUTH_TOKEN`.
