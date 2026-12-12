# Factory Droid

Droid is Factory's CLI agent. Install it in the workspace and run it there.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the installer ran over `ssh dev`, and `droid -v` printed `1.33.0` |
| Authenticate | Not tested: no Factory credentials |
| Add the hatch MCP server | Tested: `droid mcp add` wrote the configuration below |
| Leave it running | Not tested: no Factory credentials |

## Install

```sh
ssh dev 'curl -fsSL https://app.factory.ai/cli | sh'
ssh dev 'droid -v'
```

Droid updates itself. Set `FACTORY_DROID_AUTO_UPDATE_ENABLED=false` to stop that. Its quickstart installs `xdg-utils` with `sudo` for the browser login. The workspace image already has `xdg-open`, and an API key needs no browser.

## Authenticate

Make an API key in Factory and set it as `FACTORY_API_KEY`. It starts with `fk-`. To set the key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

`droid mcp add` takes the server's command as one quoted string:

```sh
droid mcp add hatch "ssh -T hatch@hatch.example.com"
```

That writes this to `~/.factory/mcp.json`:

```json
{
  "mcpServers": {
    "hatch": {
      "type": "stdio",
      "command": "ssh",
      "args": ["-T", "hatch@hatch.example.com"],
      "disabled": false
    }
  }
}
```

The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `droid` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal, use `droid exec`:

```sh
droid exec --auto medium -o json "fix the failing test" >~/task.json
droid exec --auto medium --session-id <id> "now update the changelog"
```

Without `--auto`, `droid exec` only reads. The session ID is in the JSON output. In `droid exec`, `-r` sets reasoning effort and doesn't resume.
