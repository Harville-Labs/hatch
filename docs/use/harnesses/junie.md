# Junie

Junie is JetBrains' agent, as a CLI and inside JetBrains IDEs. Install the CLI in the workspace and run it there.

| Step | Status |
|---|---|
| Connect | Tested for the CLI: plain `ssh` through the gateway. Not tested for JetBrains IDEs |
| Install | Tested: the installer ran over `ssh dev`, and `junie --version` printed `Junie version: 26.12.1 (4289.3)` |
| Authenticate | Not tested: no JetBrains credentials |
| Add the hatch MCP server | Not tested: Junie has no `mcp add` command, so the file below is written by hand |
| Leave it running | Not tested: no JetBrains credentials |

## Connect

For the CLI, use a `~/.ssh/config` entry for the workspace, as in [Connect your tools](../connect.md), then `ssh dev`.

JetBrains IDEs open a remote project over SSH through JetBrains Gateway, which runs the IDE backend in the workspace. Junie in the IDE then runs there too. That path wasn't tried.

## Install

```sh
ssh dev 'curl -fsSL https://junie.jetbrains.com/install.sh | bash'
ssh dev 'junie --version'
```

## Authenticate

Pick one:

- **A Junie API key.** Set `JUNIE_API_KEY`.
- **A service account.** Pass `--service-account-id` and `--service-account-secret`.
- **Your own model key.** Pass `--anthropic-api-key`, or set `JUNIE_ANTHROPIC_API_KEY`. A JetBrains bug report (JUNIE-2625) says Junie still asks for a JetBrains login with only your own key.

To set the key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

Junie has no `mcp add` command. Use `/mcp` inside Junie, or write `~/.junie/mcp/mcp.json` yourself:

```json
{
  "mcpServers": {
    "hatch": {
      "command": "ssh",
      "args": ["-T", "hatch@hatch.example.com"]
    }
  }
}
```

A project can also have `.junie/mcp/mcp.json`. The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `junie` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal, pass the task and `--act-as-interactive`, which stops Junie from asking you questions:

```sh
junie --act-as-interactive "fix the failing test" >~/task.log
junie --resume "now update the changelog"
```

`--allowed-tools` limits what it may run.
