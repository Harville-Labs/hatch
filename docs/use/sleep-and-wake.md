# Sleep and wake

A sleeping workspace has no pod. Its home directory, `/home/hatch`, stays on its volume, and the next `ssh` starts a new pod with the same home. Everything outside `/home/hatch` comes from the image and resets when the pod restarts.

## How a workspace goes to sleep

A workspace sleeps when one of these happens:

- Nothing has used it for its idle timeout. The chart's default is `never`, so a workspace sleeps only after an administrator sets `idler.timeout` (for example `30m`) or you set the workspace's own `idleTimeout`. A workspace with [Remote Control](remote-control.md) sleeps too once nobody drives it.
- You or an agent call `sleep_workspace`.
- An administrator sets the Sandbox's `spec.operatingMode` to `Suspended`.

A workspace that follows hatch's default image also restarts, without sleeping, once nothing has used it for `idler.updateAfter` (`15m`) after hatch is upgraded, so it runs the new release. Its home volume stays, and a workspace in use is never restarted. See [Upgrade workspaces](../operate/upgrading.md#upgrade-workspaces).

A workspace created with a `ttl` stops at the end of it and reports `expired`. An expired workspace refuses logins. A workspace from `request_workspace` is deleted at the end of its ttl instead, home volume included.

## How a workspace wakes

Connect with `ssh`, or call `wake_workspace`. The gateway waits up to 90 seconds for the pod to become ready before it gives up. A workspace wakes only for a client that signs with its key, and only when the client offers that one key. See [Connect your tools](connect.md#why-identitiesonly-yes-matters).

## What counts as busy

The workspace measures its own activity. Every 10 seconds, it lists the processes in its pod. It is busy while any process besides PID 1, the activity reporter, and sshd's listener shows up in two samples in a row. These keep it awake:

- A live SSH session, including an editor's remote server and an agent's session.
- An agent that keeps running after you disconnect.
- A `tmux` or `screen` server, even with nothing running inside it.
- A job started with `nohup` or `&` that is still running.
- A Remote Control harness that someone drives. It counts when it and the commands it runs use at least 1% of a CPU over one 10-second sample. A connected Claude Code that nobody drives uses about 0.2%.
- An agent task whose `~/.local/state/hatch/tasks/<id>/state` file says `running`.

These don't count:

- A Remote Control harness that is connected but idle, its supervisor, and the `tmux` server that hosts it. Your own sessions in that `tmux` server still count.
- Zombie processes.
- Processes shorter than one sample, such as the readiness probe's connection.
- Containers in a Docker workspace that run detached. See [Docker in a workspace](docker.md#keep-the-workspace-awake).
- A desktop workspace's display, window manager, and VNC server. GUI apps you start on the desktop do count. See [Desktop in a workspace](desktop.md#sleep).

A forgotten `tmux` server keeps a workspace awake until someone ends it. Run `tmux kill-server` when you're done, or set a timeout that suits you.

## See why a workspace is awake

About once a minute the idler records what kept a running workspace busy in its latest sample: `ssh`, `process`, `remote-control` or `task`. `get_workspace` and `list_workspaces` return it as `inUse`, the web app shows it beside the workspace's state, and the Sandbox carries it in the `hatch.harville.dev/in-use` annotation. An empty `inUse` means the workspace is idle and counting toward its timeout.

## Change the idle timeout

Pass `idleTimeout` to `create_workspace`, `update_workspace` or `save_template`: a Go duration of at least a minute, such as `2h`, or `never` to keep the workspace awake. `update_workspace` with `default` goes back to the chart's `idler.timeout`. Changing it doesn't restart the workspace, and `get_workspace` shows it.

An administrator can set it with the annotation behind it on the Sandbox:

```sh
kubectl -n hatch annotate --overwrite sandbox dev hatch.harville.dev/idle-timeout=2h
```

Remove the annotation to go back to the chart's `idler.timeout`:

```sh
kubectl -n hatch annotate sandbox dev hatch.harville.dev/idle-timeout-
```

## Sleep or wake from the command line

With `kubectl` access, set the operating mode directly:

```sh
kubectl -n hatch patch sandbox dev --type=merge -p '{"spec":{"operatingMode":"Suspended"}}'
kubectl -n hatch patch sandbox dev --type=merge -p '{"spec":{"operatingMode":"Running"}}'
```
