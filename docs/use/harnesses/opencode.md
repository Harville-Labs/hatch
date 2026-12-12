# OpenCode

OpenCode is an open-source CLI agent that works with many model providers. Install it in the workspace and run it there.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the installer ran over `ssh dev`, and `opencode --version` printed `opencode v2.5.1` |
| Authenticate | Not tested: no provider credentials |
| Add the hatch MCP server | Tested: `opencode mcp add` wrote the configuration below |
| Leave it running | Not tested: no provider credentials |

## Install

```sh
ssh dev 'curl -fsSL https://opencode.ai/v2/install | bash'
ssh dev 'opencode --version'
```

The installer puts `opencode` in `~/.opencode/bin`, which is on `PATH` in every workspace session.

## Authenticate

Run `opencode auth login` and pick a provider, or `opencode auth login anthropic --method key` to paste a key. OpenCode also reads each provider's own variable, such as `ANTHROPIC_API_KEY` or `OPENROUTER_API_KEY`. To set the key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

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

Without `--global`, it writes to the project's `opencode.jsonc`. The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `opencode` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal:

```sh
opencode run --auto "fix the failing test" >~/task.log
opencode run --continue "now update the changelog"
```

To drive OpenCode from another machine, run `opencode serve` in `tmux` and reach it through an SSH port forward, such as `ssh -L 4096:localhost:4096 dev`. The workspace accepts connections only from the gateway. `opencode pair --remote` goes through a public relay instead. Check that your organization allows it.

## Limits

- `opencode serve` keeps the workspace awake for as long as it runs. See [What keeps the workspace awake](leave-running.md#what-keeps-the-workspace-awake).
