# Grok Build

Grok Build is xAI's coding agent. On November 30, 2026, Cursor became Grok Build: the Cursor desktop app is now the Grok Build desktop app, and the Cursor CLI's agent now runs in the `grok` CLI. Scripts that call `agent` keep working.

| Step | Status |
|---|---|
| Connect | Tested for the CLI: plain `ssh` through the gateway. Not tested for the desktop app |
| Install | Tested: the installer ran over `ssh dev`, and `grok --version` printed `grok 2.0.15` |
| Authenticate | Not tested: no xAI credentials |
| Add the hatch MCP server | Tested: `grok mcp add` wrote the configuration below |
| Leave it running | Not tested: no xAI credentials |

## Connect

For the CLI, use a `~/.ssh/config` entry for the workspace, as in [Connect your tools](../connect.md), then `ssh dev`.

The Grok Build desktop app keeps Cursor's Remote SSH. It reads `~/.ssh/config`, so add the workspace there with `IdentitiesOnly yes`. With Remote SSH, the app's AI features run on your machine and read files in the workspace. Set `ServerAliveInterval` in the entry so an idle connection isn't dropped.

## Install

```sh
ssh dev 'curl -fsSL https://x.ai/cli/unified/install.sh | bash'
ssh dev 'grok --version'
```

`grok update` updates it. A machine with the old Cursor CLI moves to Grok Build with `cursor-agent update --channel grok`.

## Authenticate

Pick one:

- **An API key.** Set `XAI_API_KEY`.
- **A device code.** Run `grok login --device-auth` and enter the code it prints in a browser.

To set the key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

```sh
grok mcp add hatch -- ssh -T hatch@hatch.example.com
```

That adds this to `~/.grok/config.toml`:

```toml
[mcp_servers.hatch]
command = "ssh"
args = [
    "-T",
    "hatch@hatch.example.com",
]
enabled = true
```

Grok Build also reads servers from `.cursor/mcp.json`, `.mcp.json`, and `~/.claude.json`. The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `grok` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal:

```sh
grok -p --always-approve --no-auto-update "fix the failing test" >~/task.log
grok -p -c "now update the changelog"
```

## Remote Control

Not supported. Grok Build's `/remote` works only inside a running full-screen TUI, and each pairing needs approval in that TUI ([Grok Build docs](https://docs.grok.com/build/features/remote-control.md)). There's no command the supervisor could keep running, so `grok` isn't a `remoteControl` name. Start `grok` in `tmux` and run `/remote` there by hand. Not tested.

## Limits

- `grok -p` denies tool calls you haven't approved. Pass `--always-approve`, or `--permission-mode dontAsk` with `--allow` rules.
