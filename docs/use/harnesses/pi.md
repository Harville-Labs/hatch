# Pi

Pi is a minimal open-source CLI agent that works with many model providers. Install it in the workspace and run it there.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the installer ran over `ssh dev`, and `pi --version` printed `1.10.0` |
| Authenticate | Not tested: no provider credentials |
| Add the hatch MCP server | Tested: `pi mcp add` wrote the configuration below |
| Leave it running | Not tested: no provider credentials |

## Install

```sh
ssh dev 'curl -fsSL https://pi.dev/install.sh | sh'
ssh dev 'pi --version'
```

`npm install -g --ignore-scripts @earendil-works/pi-coding-agent` works too.

## Authenticate

Set the provider's key variable, such as `ANTHROPIC_API_KEY` or `OPENAI_API_KEY`, or run `/login` inside Pi. Over SSH, `/login` asks you to paste back the redirect URL or code from your browser. Pi keeps logins in `~/.pi/agent/auth.json`. To set the key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

```sh
pi mcp add hatch -- ssh -T hatch@hatch.example.com
```

That writes this to `~/.pi/agent/mcp.json`:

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

`pi mcp list` lists servers, and `--no-mcp` turns them off for one run. The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `pi` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal:

```sh
pi -p "fix the failing test" >~/task.log
```

`pi -c` continues the latest session in the current directory, and `pi --session <id>` opens one by ID. Pi has no tool approval prompts.

## Remote Control

Not supported. Pi has no remote mode ([pi-mono](https://github.com/badlogic/pi-mono)), so `pi` isn't a `remoteControl` name.
