# Amp

Amp is Amp Code's CLI agent. Install it in the workspace and run it there, by hand or as a runner that takes threads from ampcode.com.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the installer ran over `ssh dev`, and `amp version` printed `0.0.1797062441-ga02fa1` |
| Authenticate | Not tested: no Amp credentials |
| Add the hatch MCP server | Tested: `amp mcp add` wrote the configuration below |
| Leave it running | Not tested: no Amp credentials |

## Install

```sh
ssh dev 'curl -fsSL https://ampcode.com/install.sh | bash'
ssh dev 'amp version'
```

The installer puts `amp` in `~/.amp/bin` and links it from `~/.local/bin`.

## Authenticate

Make an access token in your Amp settings. It starts with `sgamp_`. Set it as `AMP_API_KEY`. The session from `amp login` expires within an hour, so don't rely on it for unattended work. To set the token for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

```sh
amp mcp add hatch -- ssh -T hatch@hatch.example.com
```

That writes this to `~/.config/amp/settings.json`:

```json
{
  "amp.mcpServers": {
    "hatch": {
      "command": "ssh",
      "args": ["-T", "hatch@hatch.example.com"]
    }
  }
}
```

Servers in a project's `.amp/settings.json` run only after you approve them. The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `amp` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal, use execute mode:

```sh
amp -x "fix the failing test" >~/task.log
amp threads continue <thread> -x "now update the changelog"
```

Execute mode exits with status 1 when a tool call needs approval.

To take threads from ampcode.com, run a runner in `tmux`:

```sh
amp --no-tui --runner-id dev --dir ~/project
```

A runner with no directory doesn't register. It updates itself and restarts at most every 12 hours. Set `amp.runner.autoUpdate.enabled` to `false` in its settings to stop that.

## Limits

- A runner keeps the workspace awake for as long as it runs, even with no thread. See [What keeps the workspace awake](leave-running.md#what-keeps-the-workspace-awake).
