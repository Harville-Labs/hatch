# Antigravity CLI

Antigravity CLI (`agy`) is Google's CLI agent. It replaced Gemini CLI for most accounts on June 18, 2026. Install it in the workspace and run it there.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the installer ran over `ssh dev`, and `agy --version` printed `1.5.30` |
| Authenticate | Not tested: no Google credentials |
| Add the hatch MCP server | Tested: `agy mcp add` wrote the configuration below |
| Leave it running | Not tested: no Google credentials |

## Install

```sh
ssh dev 'curl -fsSL https://antigravity.google/cli/install.sh | bash'
ssh dev 'agy --version'
```

The installer puts `agy` in `~/.local/bin`.

## Authenticate

Pick one:

- **A Gemini API key.** Set `"modelProvider": "gemini"` in `~/.gemini/antigravity-cli/settings.json`, and set `GEMINI_API_KEY`. The variable alone does nothing.
- **A Google sign-in.** Run `agy`. Over SSH, it prints a URL. Open it in a browser on your machine, sign in, and paste the code back into `agy`.

To set the key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

```sh
agy mcp add hatch -- ssh -T hatch@hatch.example.com
```

That writes this to `~/.gemini/config/mcp_config.json`:

```json
{
  "mcpServers": {
    "hatch": {
      "args": ["-T", "hatch@hatch.example.com"],
      "command": "ssh",
      "disabled": false
    }
  }
}
```

A project can also have `.agents/mcp_config.json`. The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `agy` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal:

```sh
agy -p "fix the failing test" >~/task.log
agy -p -c "now update the changelog"
```

## Remote Control

Antigravity CLI has Remote Control ([Antigravity docs](https://antigravity.google/docs/remote-control.md)), but hatch doesn't run it yet, so `antigravity` isn't a `remoteControl` name. Its headless form, `agy remote-control start`, needs a Google sign-in first and registers a systemd user service, which a workspace doesn't have. Its interactive form, `agy --remote-control`, keeps one conversation open to the Antigravity dashboard while the CLI runs. Whether that form works for long in `tmux` hasn't been tried. It authenticates with the CLI's Google sign-in, and hatch doesn't share that login across workspaces.

To try it by hand, run `agy --remote-control` in `tmux`, sign in at the printed URL, and open the printed `antigravity.google.com/r/...` link. Not tested.

## Limits

- `agy -p` denies tool calls you haven't approved, and still exits 0. Allow what the task needs with `permissions.allow` rules in its settings, such as `command(git)`, before you leave.
