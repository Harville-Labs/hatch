# Antigravity CLI

Antigravity CLI (`agy`) is Google's CLI agent. It replaced Gemini CLI for most accounts on June 18, 2026. Install it in the workspace and run it there.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the installer ran over `ssh dev`, and `agy --version` printed `1.5.30` |
| Authenticate | Not tested: no Google credentials |
| Add the hatch MCP server | Tested: `agy mcp add` wrote the configuration below |
| Leave it running | Not tested: no Google credentials |
| Remote Control | Partly tested: see [Remote Control](#remote-control) |

## Install

```sh
ssh dev 'curl -fsSL https://antigravity.google/cli/install.sh | bash'
ssh dev 'agy --version'
```

The installer puts `agy` in `~/.local/bin`.

## Authenticate

Pick one:

- **A Gemini API key.** Set `"modelProvider": "gemini"` in `~/.gemini/antigravity-cli/settings.json`, and set `GEMINI_API_KEY`. The variable alone does nothing.
- **A Google sign-in.** Run `agy`. Over SSH, it prints a URL. Open it in a browser on your machine, sign in, and paste the code back into `agy`.

To set the key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

```sh
agy mcp add hatch -- ssh -T hatch@hatch.example.com
```

That writes this to `~/.gemini/config/mcp_config.json`:

```json
{
  "mcpServers": {
    "hatch": {
      "args": ["-T", "hatch@hatch.example.com"],
      "command": "ssh",
      "disabled": false
    }
  }
}
```

A project can also have `.agents/mcp_config.json`. The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `agy` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal:

```sh
agy -p "fix the failing test" >~/task.log
agy -p -c "now update the changelog"
```

## Remote Control

Create the workspace with `"remoteControl": ["antigravity"]`, or pick Antigravity under **Add machine** in the web app. hatch installs `agy` on first start and waits for its sign-in. See [Remote Control](../remote-control.md).

- **Sign in.** On the workspace's page, **Sign in to Antigravity** runs `agy login --no-browser` and shows its Google link. Sign in, copy the code the page shows, and paste it back. Over SSH, run `ssh -t dev agy login --no-browser`. Either way the login belongs to that workspace; hatch doesn't share it.
- **Run.** hatch runs `agy --remote-control` in `~/work`, in `tmux` session `remote-control-antigravity`. It counts as connected once `agy` prints `Remote control on for this session.`
- **Find it.** Open [antigravity.google.com](https://antigravity.google.com) with the same Google account and pick the instance in the instance switcher. Each CLI session gets its own name, and a restart starts a new session under a new name. `ssh -t dev tmux attach -t remote-control-antigravity` shows the current one.

hatch doesn't run `agy remote-control start`. That headless daemon registers a systemd user service, which a workspace lacks. agy 1.5.30 falls back to a background process there, which nothing restarts after a crash.

| Step | Status |
|---|---|
| The supervisor installs agy 1.5.30 with its installer and waits while `agy login --status` exits 1 | Tested on a kind cluster, whose workspaces run under runc rather than a VM |
| **Sign in to Antigravity** on the workspace page shows the Google URL `agy login --no-browser` prints, and passes on agy's answer to a pasted code | Tested through the hatch API on a kind cluster with agy 1.5.30: a made-up code got Google's `invalid_grant` back. No real code was pasted: no Google account |
| `agy --remote-control` runs in `tmux` and, signed out, waits at its sign-in menu | Tested by hand in a workspace on a kind cluster with agy 1.5.30 |
| The supervisor reports `connected` at `Remote control on for this session.` and keeps it until the session ends | Tested by `scripts/workspace-smoke.sh` with a stand-in `agy`. The line comes from agy 1.5.30's own strings and changelog |
| The instance appears at antigravity.google.com and takes prompts | Not tested: no Google account with Remote Control |

## Limits

- `agy -p` denies tool calls you haven't approved, and still exits 0. Allow what the task needs with `permissions.allow` rules in its settings, such as `command(git)`, before you leave.
