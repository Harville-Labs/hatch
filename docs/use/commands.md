# Run commands over MCP

An agent connected to hatch's [MCP server](mcp.md) can work in a workspace without SSH or a key of its own. That suits an orchestrator, a chat app or a CI job that only speaks MCP.

| Tool | Does |
|---|---|
| `run_command` | Runs a shell command and answers its output and exit code. |
| `get_command` | Shows a command that still runs, waits for it, or stops it. |
| `read_file` | Reads a file, in parts when it is long. |
| `write_file` | Writes a file, or appends to it. |

Each names its `workspace`. One that is asleep wakes first, if your [quota](limits.md#a-sleeping-workspace-may-not-wake-while-others-run) has room.

## Run a command

```json
{"workspace": "dev", "command": "npm ci && npm test", "directory": "work/app"}
```

`bash` runs it as the workspace's user, with the same `PATH` and credentials as an SSH session. It gets no terminal and no input. `directory` is absolute or under the home directory.

The answer holds `state`, `exitCode`, `output` (stdout and stderr together) and an `id`. A long output keeps its first 8 KiB and last 24 KiB; `outputFile` names the file that holds all of it, for `read_file`. Terminal colors and control characters are removed from `output`.

## Run one in the background

`run_command` waits 45 seconds, or as many as `wait` says, up to 60. A command that needs longer answers `"state": "running"` and keeps running. Then:

- `get_command` with `{"id": "dev.c…", "wait": 60}` answers when it finishes, or after 60 seconds.
- `get_command` with `{"id": "dev.c…", "stop": true}` stops it and the processes it started, those still running after it ended included.

Set `wait` to `0` to start a server and move on. hatch kills a command and the processes it started after 10 minutes unless `timeout` says otherwise, up to `24h`. A server you start with `&` counts, so give it a longer `timeout`, or start it with `setsid` to have hatch leave it alone.

A running command keeps its workspace awake. It ends when the workspace restarts or someone puts it to sleep, and hatch then forgets it and its output. A workspace remembers its latest 50 commands and runs at most 32 at once.

## Read and write files

`read_file` answers 64 KiB at a time, or up to 512 KiB with `limit`. When there is more, pass `nextOffset` back as `offset`. A file that isn't text comes as base64, and `encoding` says so.

`write_file` replaces the whole file, makes missing directories, and keeps an existing file's mode. It takes up to 512 KiB a call; send more with `append`.

## When it refuses

- **"its image is older than hatch's command tools"**: put the workspace to sleep and wake it, so it starts hatch's current image. A pinned image needs `update_workspace` with `image` set to `default`, or a rebuild from the current base image.
- **"it has no task server"**: the workspace was applied by hand or comes from a warm pool, so hatch has no way in. Use SSH.
