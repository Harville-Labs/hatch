# Zed

Zed is an editor with a built-in agent. Its remote development opens a workspace over SSH: the editor and the agent's model calls run on your machine, and files, language servers, tasks, and the terminal run in the workspace.

| Step | Status |
|---|---|
| Connect | Not tested: Zed wasn't driven |
| Install | Not tested: Zed installs its own server |
| Authenticate | Not tested |
| Add the hatch MCP server | Not tested |
| Leave it running | Not applicable: the agent runs on your machine |

## Connect

1. Add the workspace to `~/.ssh/config` with `IdentitiesOnly yes`, as in [Connect your tools](../connect.md).
2. In Zed, open a remote project and enter `ssh dev`.
3. Pick `/home/hatch` or a directory under it as the folder.

## Install

Nothing to install. Zed copies its headless server into `~/.zed_server` in the workspace. The server's version must match your Zed, so Zed replaces it when you update.

## Authenticate

The agent's model calls run on your machine. Sign in to the model provider in Zed's agent settings there.

## Add the hatch MCP server

Zed calls MCP servers context servers. Add one under `context_servers` in Zed's settings:

```json
{
  "context_servers": {
    "hatch": {
      "command": "ssh",
      "args": ["-T", "hatch@hatch.example.com"]
    }
  }
}
```

Zed's docs don't say whether a context server starts on your machine or in the workspace in a remote project. On your machine, it uses your own key and route to the gateway. In the workspace, it needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Zed's agent runs on your machine and stops when Zed does. To keep an agent working while you're away, run a CLI harness in `tmux`. See [Leave an agent running](leave-running.md).

## Limits

- Zed's server keeps the workspace awake while Zed is connected.
