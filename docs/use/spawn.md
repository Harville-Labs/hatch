# Spawn agents on other machines

An agent that runs out of CPU or memory, or whose work splits into parts, can start more agents, each on a machine of its own. It takes three MCP tools:

1. `spawn_agent` starts an agent on a new machine and answers at once with a task id.
2. `get_task` with `wait: 60` follows it until `state` is `succeeded` or `failed`.
3. `collect_agent` merges what it changed back into the directory it came from.

In a workspace, Claude Code, Codex and OpenCode are already connected to hatch's MCP server, so you can just ask: "Run the test suite on a bigger machine", or "Split this migration across four agents."

## Spawn

```json
{"prompt": "Make the tests in ./billing pass. Run `go test ./billing/...` until they do.",
 "directory": "work/app", "size": "large", "setup": "go mod download"}
```

| Input | Meaning |
|---|---|
| `prompt` | The task. The new agent sees nothing else of the conversation and can't ask, so say what done looks like. |
| `directory` | A git repository in the workspace the call comes from. The new agent starts from a copy of it as it is now: unpushed commits and uncommitted changes included, files git ignores left out. From another computer, name the `workspace` it is in. |
| `repo`, `branch` | Start from a clone instead. |
| `size` | One of the sizes `get_quota` lists. |
| `harness` | `claude`, `codex` or `opencode`. Empty means the first one the calling workspace runs, or `claude`. |
| `setup` | A shell command to run in the repository first, such as `npm ci`. What it changes isn't brought back. |
| `template`, `docker`, `name`, `ttl` | Shape the machine as `create_workspace` does. |

`get_task` answers `queued` while the machine starts. If it can't get ready, because the clone or `setup` failed for instance, the task is `failed` and says why.

The harness must be signed in for your account, as for any [agent task](orchestrators.md).

## Collect

`collect_agent` with the task's `id` merges the agent's changes into the working tree they came from. It makes no commit, and changes you made meanwhile stay. Files that both sides changed in the same place get conflict markers and are listed in `conflicts`, as is a submodule the agent moved to another commit. Set `delete` to remove the machine once the merge is clean. To have the agent change something first, use `send_task_message`, then collect again.

To merge somewhere else, name a `directory`, and its `workspace`, that has the same history. Without any, the answer holds the changes as a patch.

## Limits

- Spawned machines count against [your quota](limits.md) while they run. They sleep 15 minutes after their agent finishes.
- A machine is deleted 24 hours after it was spawned, work included. Set `ttl` for another time, or call `update_workspace` with `ttl: "0"` to keep it.
- A spawned agent can't spawn more.
- Commits and changes that aren't on `origin` may take at most 640 KiB compressed. Above that, push a branch and spawn with `repo` and `branch`. What comes back may take at most 8 MiB.
- A git submodule with changes that aren't pushed is refused, both ways. Commit and push from inside it first.
- If `origin` isn't an `https`, `http` or SSH URL, the whole history is handed over, within the same 640 KiB.
- From a workspace with an [egress allow list](egress.md), both tools are refused.
