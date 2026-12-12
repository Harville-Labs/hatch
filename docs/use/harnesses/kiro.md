# Kiro

Kiro is Amazon's agent, as a CLI and as an IDE. Install the CLI in the workspace and run it there, or open the workspace from the Kiro IDE over SSH.

| Step | Status |
|---|---|
| Connect | Tested for the CLI: plain `ssh` through the gateway. Not tested for the IDE |
| Install | Tested: the installer ran over `ssh dev`, and `kiro-cli --version` printed `kiro-cli 3.10.2` |
| Authenticate | Not tested: no Kiro credentials |
| Add the hatch MCP server | Not tested: `kiro-cli mcp add` refuses to run before you log in, so the file below follows Kiro's docs |
| Leave it running | Not tested: no Kiro credentials |

## Connect

For the CLI, use a `~/.ssh/config` entry for the workspace, as in [Connect your tools](../connect.md), then `ssh dev`.

For the IDE, run **Kiro: Connect to Host** from the command palette and pick the workspace's alias. Kiro installs its own remote components and needs 4 GiB free in the home directory. The remote window has its own sign-in and chat history.

## Install

```sh
ssh dev 'curl -fsSL https://cli.kiro.dev/install | bash'
ssh dev 'kiro-cli --version'
```

Kiro's install page lists this command under macOS, but it installs the Linux build too. It puts `kiro-cli` in `~/.local/bin`.

## Authenticate

Pick one:

- **A device code.** Run `kiro-cli login --use-device-flow` and enter the code it prints in a browser.
- **An API key.** On a Pro, Pro+, Pro Max, or Power plan, make a key at app.kiro.dev and set it as `KIRO_API_KEY`. A saved login takes precedence, so run `kiro-cli logout` first.

To set the key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

`kiro-cli mcp add` works only after `kiro-cli login`. Without a login, write `~/.kiro/settings/mcp.json` yourself:

```json
{
  "mcpServers": {
    "hatch": {
      "command": "ssh",
      "args": ["-T", "hatch@hatch.example.com"],
      "disabled": false
    }
  }
}
```

The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `kiro-cli chat` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal:

```sh
kiro-cli chat --no-interactive --trust-all-tools "fix the failing test" >~/task.log
kiro-cli chat --no-interactive --trust-all-tools --resume "now update the changelog"
```

## Limits

- A headless run can't take input mid-session. A tool call that needs approval is denied.
- A headless run waits at most 6 hours for background jobs.
