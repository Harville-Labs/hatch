# T3 Code

T3 Code is a control plane for other agents: Claude Code, Codex, OpenCode, Grok Build, Antigravity, Kiro, Pi, and agents from the ACP Registry. It runs a server where the agents run, and you drive it from its desktop app or a browser.

| Step | Status |
|---|---|
| Connect | Not tested: the desktop app wasn't driven |
| Install | Tested: the installer ran over `ssh dev`, and `t3 --version` printed `t3 v0.1.16` |
| Authenticate | Not tested: no provider credentials |
| Add the hatch MCP server | Not applicable: T3 Code uses each provider CLI's own MCP servers |
| Leave it running | Not tested |

## Connect

Pick one:

- **The desktop app's SSH environments.** In the app, open **Settings**, then **Environments**, then **Add environment**, and choose **SSH**. Give it the workspace's `~/.ssh/config` alias. The app installs its runtime in `~/.t3/runtime` in the workspace.
- **`t3 serve` in the workspace.** Run the server in the workspace and open it from a browser. The workspace accepts connections only from the gateway, so reach the server through an SSH port forward, such as `ssh -L 3773:localhost:3773 dev`, or through `t3 serve --tailscale-serve`.

## Install

```sh
ssh dev 'curl -fsSL https://t3.codes/install.sh | sh'
ssh dev 't3 --version'
```

The installer puts `t3` in `~/.local/bin`. Install each provider CLI you want T3 Code to drive in the workspace too. T3 Code finds them on the `PATH` of a non-interactive login shell, which in a workspace includes `~/.local/bin` and `~/.opencode/bin`. Check with:

```sh
ssh dev 'sh -lc "command -v claude codex opencode"'
```

## Authenticate

T3 Code has no model login of its own. Sign in to each provider CLI in the workspace, as on that harness's page.

## Add the hatch MCP server

T3 Code doesn't load MCP servers itself. Add the hatch server to each provider CLI, as on that harness's page.

## Leave it running

Run `t3 serve` in `tmux`, or `t3 up`, so the server outlives your `ssh`. Agents keep working while no client is connected. See [Leave an agent running](leave-running.md).

## Limits

- The server keeps the workspace awake for as long as it runs, even when no agent works. Stop it when you're done. See [What keeps the workspace awake](leave-running.md#what-keeps-the-workspace-awake).
- T3 Code's browser tool downloads about 120 MB of headless Chromium the first time it opens. On minimal systems its docs say to run `sudo t3 browser setup`, and a workspace has no `sudo`. Whether the browser tool works in a workspace wasn't tested. [Build your own image](../build-images.md) if it needs system packages.
- Never run the T3 server as root. A workspace runs as `hatch`, so this holds.
