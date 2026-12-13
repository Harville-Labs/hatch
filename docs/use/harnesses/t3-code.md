# T3 Code

T3 Code is a control plane for other agents: Claude Code, Codex, OpenCode, Grok Build, Antigravity, Kiro, Pi, and agents from the ACP Registry. It runs a server where the agents run, and you drive it from its desktop app or a browser.

| Step | Status |
|---|---|
| Connect | Not tested: the desktop app wasn't driven |
| Install | Tested: the installer ran over `ssh dev`, and `t3 --version` printed `t3 v0.1.16` |
| Authenticate | Not tested: no provider credentials |
| Add the hatch MCP server | Not applicable: T3 Code uses each provider CLI's own MCP servers |
| Leave it running | Not tested |
| Remote Control | Tried by hand in a Kata pod: the T3 Connect sign-in and `t3 serve --no-lan`. The phone wasn't tried |

## Connect

Pick one:

- **The desktop app's SSH environments.** In the app, open **Settings**, then **Environments**, then **Add environment**, and choose **SSH**. Give it the workspace's `~/.ssh/config` alias. The app installs its runtime in `~/.t3/runtime` in the workspace.
- **`t3 serve` in the workspace.** Run the server in the workspace and open it from a browser. The workspace accepts connections only from the gateway, so reach the server through an SSH port forward, such as `ssh -L 3773:localhost:3773 dev`, or through `t3 serve --tailscale-serve`.

## Install

hatch's own workspace image ships `t3`, so skip this there. A workspace from your own image needs the install. The first run copies the shipped `t3` into your home directory, where its own updater can update it, and a `t3` you install yourself comes first on `PATH`.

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

Run `t3 serve` in `tmux` so the server outlives your `ssh`, or let the workspace run it with [Remote Control](#remote-control). `t3 up` can't install its background service in a workspace, which has no systemd user manager. Agents keep working while no client is connected. See [Leave an agent running](leave-running.md).

## Remote Control

T3 Code has a Remote Control equivalent: T3 Connect, which pairs the T3 Code mobile app and web app with the server through a relay ([T3 Code remote access](https://github.com/pingdotgg/t3code/blob/main/docs/user/remote-access.md)). Pass `"remoteControl": ["t3"]` and the workspace runs `t3 serve --no-lan` once `~/.t3/userdata/secrets/cloud-relay-environment-credential.bin` exists. It authenticates with your T3 account, and each workspace holds its own credential and key pair, so the login isn't shared across workspaces. T3 Code drives Claude Code and Codex through their own CLIs, so sign them in in the same workspace too. Once:

```sh
ssh -t dev claude auth login
ssh -t dev codex login --device-auth
ssh -t dev t3 up --connect --yes --headless   # approve the printed code at accounts.t3.codes
```

`t3 up` can't install its service in a workspace and says so; the supervisor runs the server instead. The sign-in and `t3 serve --no-lan` were tried by hand in a Kata pod. Driving an agent from the phone wasn't. See [Remote Control](../remote-control.md#t3-code).

## Limits

- The server keeps the workspace awake for as long as it runs, even when no agent works. Stop it when you're done. See [What keeps the workspace awake](leave-running.md#what-keeps-the-workspace-awake).
- T3 Code's browser tool downloads about 120 MB of headless Chromium the first time it opens. On minimal systems its docs say to run `sudo t3 browser setup`, and a workspace has no `sudo`. Whether the browser tool works in a workspace wasn't tested. [Build your own image](../build-images.md) if it needs system packages.
- Never run the T3 server as root. A workspace runs as `hatch`, so this holds.
