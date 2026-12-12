# Aider

Aider is an open-source CLI pair programmer that works with many model providers. Install it in the workspace and run it there.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the installer ran over `ssh dev`, and `aider --version` printed `aider 0.86.2` |
| Authenticate | Not tested: no provider credentials |
| Add the hatch MCP server | Not applicable: Aider's docs describe no MCP support |
| Leave it running | Not tested: no provider credentials |

## Install

```sh
ssh dev 'curl -LsSf https://aider.chat/install.sh | sh'
ssh dev 'aider --version'
```

The installer uses `uv` to put `aider` in `~/.local/bin`.

## Authenticate

Set the provider's key variable, such as `ANTHROPIC_API_KEY` or `OPENAI_API_KEY`, or pass `--api-key anthropic=<key>`. To set the key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

Aider doesn't support MCP. To manage workspaces from an agent, use another harness with the [MCP server](../mcp.md).

## Leave it running

Run `aider` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal:

```sh
aider --message "fix the failing test" --yes-always >~/task.log
```

Aider has no sessions to resume. `--restore-chat-history` loads the chat history file from the last run.

## Limits

- Aider commits each change to git by default. Pass `--no-auto-commits` to stop that.
