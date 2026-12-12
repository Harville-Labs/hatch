# Leave an agent running

An agent keeps working after you disconnect when it runs in `tmux` in the workspace. The workspace stays awake while `tmux` runs, and sleeps after its idle timeout once you end the session.

| Step | Status |
|---|---|
| Start a `tmux` session over `ssh` and find it still running after that `ssh` exits | Tested by the end-to-end test (`prove_agents`) |
| A running `tmux` server keeps the workspace awake, and the workspace sleeps after `tmux kill-server` | Tested: with a 1-minute idle timeout, a detached `tmux` session kept the workspace running for 3 minutes, and the workspace slept 1 minute after `tmux kill-server` |
| Each harness's unattended mode | Not tested: no provider credentials |

## Start the agent in `tmux`

Start a named session and run the agent inside it:

```sh
ssh dev
tmux new -s agent
claude
```

Give the agent its task, then detach with `Ctrl-b d` and disconnect. To start it from your machine in one command, without an interactive shell:

```sh
ssh dev 'tmux new-session -d -s agent "set -a; . ~/.agent-env; set +a; claude"'
```

`~/.agent-env` holds your provider keys. See [Provider credentials](index.md#provider-credentials).

## Come back

```sh
ssh -t dev tmux attach -t agent
```

`ssh dev tmux ls` lists the sessions. If the workspace slept, the `ssh` wakes it, but the session is gone: a sleeping workspace has no pod, so nothing in it kept running. Your files in `/home/hatch` are still there, and most harnesses can resume the last conversation from them.

## Run a task without a terminal

Each CLI harness has a mode that takes one prompt, works until it's done, and exits. Run it in `tmux` so it outlives your `ssh`, and write its output to a file:

```sh
ssh dev 'tmux new-session -d -s task "set -a; . ~/.agent-env; set +a; cd ~/project && codex exec --sandbox workspace-write \"fix the failing test\" >~/task.log 2>&1"'
```

| Harness | One task | Resume the last session | Without approval prompts |
|---|---|---|---|
| Claude Code | `claude -p "<task>"` | `claude -p --continue "<task>"` | `--permission-mode acceptEdits`, or `--allowedTools` |
| Codex CLI | `codex exec "<task>"` | `codex exec resume --last "<task>"` | `--sandbox workspace-write` |
| Antigravity CLI | `agy -p "<task>"` | `agy -p -c "<task>"` | `permissions.allow` rules in its settings |
| Gemini CLI | `gemini -p "<task>"` | `gemini -p -r latest "<task>"` | `--approval-mode=yolo` |
| Grok Build | `grok -p "<task>"` | `grok -p -c "<task>"` | `--always-approve`, or `--permission-mode dontAsk` with `--allow` |
| Copilot CLI | `copilot -p "<task>"` | `copilot -p --continue "<task>"` | `--allow-all-tools --no-ask-user` |
| Cline CLI | `cline "<task>"` with output redirected | `cline --id <session>` | On by default |
| OpenCode | `opencode run "<task>"` | `opencode run --continue "<task>"` | `--auto` |
| Amp | `amp -x "<task>"` | `amp threads continue <thread> -x "<task>"` | Exits 1 when a tool needs approval |
| Kiro CLI | `kiro-cli chat --no-interactive "<task>"` | `--resume` | `--trust-all-tools` |
| Junie | `junie "<task>"` | `junie --resume` | `--act-as-interactive` |
| Goose | `goose run -n <name> -t "<task>"` | `goose run -n <name> -r` | `GOOSE_MODE=auto`, the default |
| Factory Droid | `droid exec "<task>"` | `droid exec --session-id <id> "<task>"` | `--auto low`, `medium`, or `high` |
| Aider | `aider --message "<task>"` | `--restore-chat-history` | `--yes-always` |
| Pi | `pi -p "<task>"` | `pi -c` | No approval prompts |

A harness that hits a tool call it may not run denies the call and carries on, or exits. Grant what the task needs before you leave.

## Keep it reachable from your phone

Some harnesses run a server that a remote client drives. Run the server in `tmux` like any agent:

- `claude remote-control` lets claude.ai and the Claude mobile app drive Claude Code in the workspace. It needs a claude.ai subscription login, not an API key. See [Claude Code](claude-code.md#leave-it-running).
- `t3 serve` serves T3 Code's web UI. See [T3 Code](t3-code.md).
- `opencode serve` serves OpenCode's API for its clients. See [OpenCode](opencode.md).
- `amp --no-tui --runner-id <name>` runs an Amp runner that takes threads from ampcode.com. See [Amp](amp.md).

## What keeps the workspace awake

The workspace is busy while any process besides its own services runs. See [Sleep and wake](../sleep-and-wake.md#what-counts-as-busy). A `tmux` server keeps it awake even with nothing running in it, so a finished agent in a forgotten session holds the workspace awake until you end the session:

```sh
ssh dev tmux kill-server
```

The servers in the previous section are processes too. `t3 serve`, an Amp runner, `opencode serve`, `claude remote-control`, and Codex's app server keep a workspace awake for as long as they run, even when no agent is working. [Issue #59](https://github.com/Harville-Labs/hatch/issues/59) tracks letting a workspace sleep under an idle server. Until then, stop the server when you're done, or let a workspace `ttl` stop it.

An administrator can set a longer idle timeout, or none, on one workspace. See [Change the idle timeout](../sleep-and-wake.md#change-the-idle-timeout).
