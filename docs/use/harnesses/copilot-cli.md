# GitHub Copilot CLI

Copilot CLI is GitHub's CLI agent. Install it in the workspace and run it there.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the installer ran over `ssh dev`, and `copilot version` printed `GitHub Copilot CLI 1.0.125` |
| Authenticate | Not tested: no GitHub Copilot token |
| Add the hatch MCP server | Tested: `copilot mcp add` wrote the configuration below |
| Leave it running | Not tested: no GitHub Copilot token |

## Install

```sh
ssh dev 'curl -fsSL https://gh.io/copilot-install | bash'
ssh dev 'copilot version'
```

The installer puts `copilot` in `~/.local/bin`. `npm install -g @github/copilot` works too.

## Authenticate

Make a fine-grained personal access token with the **Copilot Requests** permission, owned by your personal account rather than an organization. Set it as `COPILOT_GITHUB_TOKEN`. Copilot CLI also reads `GH_TOKEN` and then `GITHUB_TOKEN`. To set the key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

```sh
copilot mcp add hatch -- ssh -T hatch@hatch.example.com
```

That writes this to `~/.copilot/mcp-config.json`:

```json
{
  "mcpServers": {
    "hatch": {
      "tools": ["*"],
      "type": "local",
      "command": "ssh",
      "args": ["-T", "hatch@hatch.example.com"]
    }
  }
}
```

The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `copilot` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal:

```sh
copilot -p "fix the failing test" --allow-all-tools --no-ask-user -s >~/task.log
copilot -p "now update the changelog" --continue --allow-all-tools --no-ask-user
```

## Limits

- `--continue` resumes the latest session. To resume another, pass its ID with `--resume=<id>`.
