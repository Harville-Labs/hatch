# Remote Control

A workspace is reachable only over SSH, through the gateway. Remote Control turns it into a device that claude.ai/code, the Claude apps, or ChatGPT can drive from anywhere. The workspace keeps an outbound connection to Anthropic or OpenAI open, so nothing new listens in the cluster.

hatch runs the remote-control command of each harness you name, in a `tmux` session, and starts it again whenever it exits.

| Step | Status |
|---|---|
| `remoteControl` on `create_workspace` and `update_workspace` sets the annotation and the environment variable, and an empty list removes both | Tested by unit tests (`TestRenderRecordsRemoteControlInTheAnnotationAndTheWorkspaceEnvironment`, `TestRemoteControlIsSetShownAndTurnedOffThroughTheTools`) |
| The idler never suspends a Remote Control workspace for idleness | Tested by unit tests (`TestLimit`, `TestIdleFleetWorkspaces`) |
| The supervisor reports each harness's state, and `get_workspace`, `list_workspaces` and the web app show it as `remoteControlStatus` | Tested by `scripts/workspace-smoke.sh` (the state files and the activity report) and unit tests (`TestRoundRecordsRemoteControlStatus`, `TestViewShowsTheRemoteControlStatusOfTheWorkspacesOwnHarnesses`). Not run on a cluster |
| The supervisor waits for the CLI and its login file, starts the command in `~/work` in `tmux` session `remote-control-<harness>`, and starts it again after it exits | Tested by `scripts/workspace-smoke.sh` with stand-in `claude` and `codex` scripts |
| `claude remote-control --spawn=same-dir` connects from a Kata workspace pod, asks its two questions once per folder, and two pods on one login connect at once | Tried by hand on a cluster with a claude.ai login, not in CI |
| `codex remote-control --no-daemon` reaches ChatGPT from a workspace | Not tested: no ChatGPT login |

## Turn it on

Pass `remoteControl` to `create_workspace` with the harnesses you want, `claude`, `codex`, or both:

```json
{"name": "dev", "image": "ghcr.io/harville-labs/hatch/workspace:latest", "remoteControl": ["claude"]}
```

To change it on an existing workspace, call `update_workspace` with the new list. An empty list turns it off:

```json
{"name": "dev", "remoteControl": []}
```

A change restarts a running workspace's pod, as a new image or size does, and takes effect when it starts again. The home volume stays. `get_workspace` and `list_workspaces` show the list as `remoteControl`.

## Install and log in once

Each workspace needs the harness installed and logged in. When your operator turns on [shared logins](logins.md), one Claude Code login serves all your workspaces, and you can sign in from the web app's Logins section or the API with no `ssh`. A Codex login always belongs to one workspace.

For Claude Code, install it and log in with your claude.ai subscription:

```sh
ssh dev
curl -fsSL https://claude.ai/install.sh | bash
claude auth login
```

`claude auth login` prints a sign-in link to open in a browser on your own machine and saves the login in `~/.claude/.credentials.json`. Remote Control needs this browser login. An API key and a `claude setup-token` token can't start it, and the supervisor unsets `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, and `CLAUDE_CODE_OAUTH_TOKEN` for it, since they would take precedence over the login. Other sessions keep them.

For Codex, install it and sign in with a device code or a copied login, so `~/.codex/auth.json` exists. See [Codex](harnesses/codex.md#authenticate).

The supervisor checks every 30 seconds for the CLI on `PATH` and its login file: `~/.claude/.credentials.json` for Claude Code and `~/.codex/auth.json` for Codex.

## Answer the first-run questions

Both CLIs ask questions on a terminal the first time: Claude Code asks `Trust /home/hatch/work? [y/N]`, then `Enable Remote Control? (y/n)`. It remembers both answers for that folder. Attach to the session and answer them:

```sh
ssh -t dev tmux attach -t remote-control-claude
```

Detach with `Ctrl-b d`. The command runs in `~/work`, because Claude Code never saves trust for the home directory. Put your projects there, or under it.

## Check on it

While the workspace runs, `get_workspace`, `list_workspaces` and the web app show each harness's state in `remoteControlStatus`, such as `{"claude": "connected"}`:

| State | Meaning |
|---|---|
| `waiting-install` | The CLI isn't on `PATH` yet. |
| `waiting-login` | Its login file is missing or empty. |
| `starting` | Its `tmux` session runs, but hasn't shown that it connected. Codex stays here: hatch doesn't know its connected marker yet. |
| `connected` | Claude Code's session shows `Connected`. |

The supervisor writes the state to `~/.local/state/hatch/remote-control-<harness>.state`, the workspace's activity report passes it on, and the idler records it on the Sandbox about once a minute. It can lag by that much, and a stopped workspace shows none.

Each start is logged with a timestamp, as is a wait for the CLI or its login:

```sh
ssh dev cat ~/.local/state/hatch/remote-control-claude.log
```

`ssh dev tmux ls` lists the running sessions. When the command exits, for example after about 10 minutes without a network connection, the supervisor starts it again within 10 seconds.

## Sleep

A Remote Control workspace is never suspended for idleness, because the point is to reach it while you are away. Its `ttl` and `sleep_workspace` still stop it. A stopped workspace is offline to claude.ai and ChatGPT until something wakes it, such as an `ssh` or `wake_workspace`. See [Sleep and wake](sleep-and-wake.md).

Turn Remote Control off when you no longer need it, so the workspace can sleep again.

## Codex

`codex remote-control` is experimental upstream. hatch runs it as `codex remote-control --no-daemon`, which keeps the app server in the foreground. OpenAI documents pairing a phone only from the ChatGPT desktop app.
