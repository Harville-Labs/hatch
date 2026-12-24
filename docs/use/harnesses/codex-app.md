# ChatGPT app (Codex)

The ChatGPT desktop app runs Codex on a remote machine over SSH. It starts the Codex app server in the workspace and drives it from the app, so the Codex CLI, which the workspace image has, must be signed in there.

| Step | Status |
|---|---|
| Connect | Not tested: the desktop app wasn't driven |
| Install | Tested: the Codex CLI installed in the workspace and ran over a non-interactive `ssh`, as on the [Codex CLI](codex.md) page |
| Authenticate | Not tested: no OpenAI credentials |
| Add the hatch MCP server | Tested: `codex mcp add` wrote the configuration on the [Codex CLI](codex.md#add-the-hatch-mcp-server) page |
| Leave it running | Not tested |

## Connect

1. Add the workspace to `~/.ssh/config` with `IdentitiesOnly yes`, as in [Connect your tools](../connect.md). The app reads concrete `Host` aliases from the file and skips patterns such as `Host *`.
2. Check that `ssh dev` works from your machine without a prompt.
3. In the app, open **Settings**, then **Connections**, and turn on the `dev` host.
4. Pick `/home/hatch` or a directory under it as the folder.

## Install

The workspace image has the [Codex CLI](codex.md#install). The app starts it in a login shell, which finds the image's copy, or your own in `~/.local/bin` first.

## Authenticate

Sign in to Codex in the workspace, as on the [Codex CLI](codex.md#authenticate) page. The app doesn't sign the remote Codex in for you.

## Add the hatch MCP server

The remote Codex reads the workspace's `~/.codex/config.toml`. Add the server there, as on the [Codex CLI](codex.md#add-the-hatch-mcp-server) page.

## Leave it running

Remote work stops when your machine sleeps, loses its network, or closes the app. To keep an agent working while you're away, run the Codex CLI in `tmux` instead. See [Leave an agent running](leave-running.md).

The app server keeps the workspace awake while it runs.

## Limits

- Remote connections are set up only in the ChatGPT app. The Codex CLI and IDE extension can't set one up.
