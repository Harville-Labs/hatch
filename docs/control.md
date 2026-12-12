# The MCP server

Agents manage workspaces through an MCP server: create one, change it, sleep or wake it, delete it, or ask for a fresh one from the warm pool.

## Connecting

The MCP server is reached through the gateway with the same SSH key as a workspace. It runs over the MCP stdio transport, carried by SSH:

```json
{
  "mcpServers": {
    "hatch": { "command": "ssh", "args": ["-T", "hatch@hatch.example.com"] }
  }
}
```

The username `hatch` is reserved. The gateway authenticates the key as usual, then routes the session to the hatch API instead of a workspace and passes along the name of the `User` the key belongs to. Every harness that can launch a stdio MCP server can use it, and no API token or second login exists.

## Who can do what

The caller is the `User` the SSH key belongs to. Every tool works only on that user's own workspaces, and the hatch API enforces the user's quota (workspace count, CPU, memory, storage) on every change.

| Tool | Does | Notes |
|---|---|---|
| `list_workspaces` | Lists the caller's workspaces with state, image, size and SSH host. | |
| `get_workspace` | One workspace in full, including the `~/.ssh/config` entry to reach it. | |
| `create_workspace` | Creates a persistent workspace from an image, a size and options (`docker`, `ttl`). | Checked against quota and the allowed images. |
| `request_workspace` | Claims a workspace from the warm pool and returns it in seconds. It's deleted when its TTL ends. | For short jobs and parallel agents. |
| `update_workspace` | Changes the image, size, TTL or options. | Restarts the pod. The home volume stays. |
| `sleep_workspace`, `wake_workspace` | Suspends or resumes the pod. | |
| `delete_workspace` | Deletes the workspace and its volumes. | Destructive. Requires `confirm` set to the workspace name. |
| `build_image` | Builds a workspace image from a Dockerfile. See [environments.md](environments.md). | |

Each tool carries MCP annotations (`readOnlyHint`, `destructiveHint`), so a harness that asks before destructive tools asks before `delete_workspace`. That prompt is the human's checkpoint.

## What agents can't do

- Add, remove or change SSH keys or `User` objects. Administrators manage those with `kubectl` or GitOps.
- See or change another user's workspaces.
- Raise their own quota or use an image outside the allowed list.

## Agents inside a workspace

A workspace holds no hatch credentials, so an agent running in it can't call the MCP server by default. When a user wants an agent to manage workspaces from inside one, for example to fan work out to parallel workspaces, they forward their SSH agent (`ssh -A`) for that session. A per-workspace key with its own smaller quota can come later, if forwarding proves too coarse.
