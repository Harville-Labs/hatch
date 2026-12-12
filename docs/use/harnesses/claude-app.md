# Claude app

The Claude desktop app can run Claude Code on a remote machine over SSH. It copies its own copy of Claude Code into the workspace and drives it from the app.

| Step | Status |
|---|---|
| Connect | Not tested: the desktop app wasn't driven |
| Install | Not tested: the app installs its own copy |
| Authenticate | Not tested |
| Add the hatch MCP server | Not tested |
| Leave it running | Not tested |

## Connect

1. Add the workspace to `~/.ssh/config` with `IdentitiesOnly yes`, as in [Connect your tools](../connect.md).
2. Load the key in `ssh-agent`, or use a key without a passphrase. The app's login can't prompt you.
3. In the app, open the environment selector, choose **New environment**, then the **SSH** tab, then **Add SSH connection**.
4. Enter the `~/.ssh/config` alias, such as `dev`, as the host.
5. Pick `/home/hatch` or a directory under it as the folder.

## Install

Nothing to install. On the first connection, the app copies Claude Code into `~/.claude/remote` in the workspace over SFTP. It takes about 1 GB of the home volume. The workspace's sshd serves SFTP, and its home volume isn't mounted `noexec`, so both of the app's requirements hold.

## Authenticate

The app signs in with your Claude account. It doesn't read `ANTHROPIC_API_KEY`.

## Environment variables

The remote Claude Code doesn't read `~/.profile` or `~/.bashrc`. Set its variables in the `env` object of `~/.claude/settings.json` in the workspace:

```json
{
  "env": {
    "GH_TOKEN": "..."
  }
}
```

Whether the app's process gets the variables from your `hatch-env-<user>` Secret wasn't checked. Set any variable the agent needs in `env` to be sure.

## Add the hatch MCP server

SSH sessions in the app support MCP servers. The remote Claude Code reads the workspace's `~/.claude.json` and `.mcp.json`, so add the server in the workspace as on the [Claude Code](claude-code.md#add-the-hatch-mcp-server) page. The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

The agent keeps working while the app is disconnected. It can stop when your sign-in expires. The workspace stays awake while the remote Claude Code runs.

## Limits

- The browser pane and **Continue in cloud** aren't available in SSH sessions.
- The app needs the workspace to reach the internet to download Claude Code. Workspaces have internet access by default.
