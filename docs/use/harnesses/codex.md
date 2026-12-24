# Codex CLI

Codex is OpenAI's CLI agent. The workspace image has it.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the installer ran over `ssh dev`, and `codex --version` printed `codex-cli 0.177.3`. `scripts/workspace-smoke.sh` runs the image's copy with an empty home volume |
| Authenticate | Not tested: no OpenAI credentials |
| Add the hatch MCP server | Tested: `codex mcp add` wrote the configuration below |
| Leave it running | Not tested: no OpenAI credentials |

## Connect

Use a `~/.ssh/config` entry for the workspace, as in [Connect your tools](../connect.md), then `ssh dev`. To drive Codex from the ChatGPT desktop app instead, see [ChatGPT app (Codex)](codex-app.md).

## Install

`codex` is in the workspace image, with nothing to install:

```sh
ssh dev 'codex --version'
```

A new image brings a newer version. For one ahead of it, run `codex update`, or OpenAI's installer. Either puts your own copy in `~/.local/bin`, which wins over the image's from then on:

```sh
ssh dev 'curl -fsSL https://chatgpt.com/codex/install.sh | sh'
```

An older image has no `codex`. There, [Remote Control](../remote-control.md) runs the installer itself.

## Authenticate

Pick one:

- **An API key.** Run `printenv OPENAI_API_KEY | codex login --with-api-key` once, with the key set. For `codex exec` alone, setting `CODEX_API_KEY` is enough.
- **A device code.** Run `codex login --device-auth` and enter the code it prints in a browser. Turn on device code login in your ChatGPT security settings first.
- **A copied login.** Sign in on your own machine, then copy `~/.codex/auth.json` into the workspace's `~/.codex/`.

`codex login status` shows whether you're signed in. To set the key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

```sh
codex mcp add hatch -- ssh -T hatch@hatch.example.com
```

That writes this to `~/.codex/config.toml`:

```toml
[mcp_servers.hatch]
command = "ssh"
args = ["-T", "hatch@hatch.example.com"]
```

The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `codex` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal, use `codex exec`:

```sh
cd ~/project
codex exec --sandbox workspace-write "fix the failing test" >~/task.log
codex exec resume --last "now update the changelog"
```

`codex exec` runs read-only unless you pass `--sandbox workspace-write`. It runs only inside a git repository, unless you pass `--skip-git-repo-check`.

To drive Codex from ChatGPT, create the workspace with `remoteControl` and it runs `codex remote-control`, which is experimental upstream. See [Remote Control](../remote-control.md).

## Remote Control

Codex has Remote Control, experimental upstream: `codex remote-control` ([Codex docs](https://learn.chatgpt.com/docs/remote-connections.md)). Pass `"remoteControl": ["codex"]` and the workspace runs `codex remote-control --no-daemon`. It authenticates with the ChatGPT login in `~/.codex/auth.json`. That login isn't shared across workspaces: OpenAI's docs say not to share the file between machines that run at once. Once, sign in as under [Authenticate](#authenticate), then pair from the ChatGPT desktop app. hatch doesn't know the line Codex prints once connected, so it stays `starting`. Not tested: no ChatGPT login. See [Remote Control](../remote-control.md).

## Limits

- Codex waits 10 seconds for an MCP server to start. Raise `startup_timeout_sec` under `[mcp_servers.hatch]` if the gateway is slow to answer.
