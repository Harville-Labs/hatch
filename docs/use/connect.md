# Connect your tools

Every tool that speaks SSH reaches a workspace the same way: user `<workspace>`, host `<gateway>`, and the key registered in your `User` object. Put that in `~/.ssh/config` once, and every tool that reads the file uses it.

## From a new computer

An agent with the hatch MCP server connects the computer it runs on for you. Tell it: "Connect this computer to my hatch workspaces." It does three things:

1. Makes a key on this computer that never leaves it:

    ```sh
    ssh-keygen -t ed25519 -N '' -f ~/.ssh/hatch_laptop
    ```

2. Calls `connect_computer` with the computer's name, the one line of `~/.ssh/hatch_laptop.pub`, and the path of the private key:

    ```json
    {"computer": "laptop", "publicKey": "ssh-ed25519 AAAA... you@laptop", "identityFile": "~/.ssh/hatch_laptop"}
    ```

3. Writes the `sshConfig` it answers into `~/.ssh/config`, replacing any `Host` block of the same name. It holds one entry per workspace, each pointing `IdentityFile` at that key.

Then `ssh <workspace>` works. The key stops working after 30 days, or after `expiresIn` (from `1h` to `2160h`). Saying the same again renews it. Connecting the same computer name again replaces its old key, so a computer never piles up keys. The web app's **Account** page lists each computer with the client that connected it, its last login and its expiry, and **Revoke** removes it. So does `disconnect_computer`. Once a computer's key is removed or expires, its open SSH sessions end within about a minute.

A session from inside a workspace can't connect or disconnect computers, because a process in one workspace could then give itself a key to all of them. An administrator can allow it with the chart's `api.computersFromWorkspaces`.

!!! note "What was tested"
    On a kind cluster, `prove_computers` in `test/e2e/computers.sh` makes a key in an empty directory, calls `connect_computer`, writes its answer as the only `ssh` config, and logs in to a new workspace with it. It then moves the key's expiry into the past and sees the gateway refuse it, and `disconnect_computer` remove it. The client was hatch's test MCP client, not an agent harness.

## Add a `~/.ssh/config` entry

Add one entry per workspace. The MCP server's `get_workspace` tool prints this entry for you, filled in for your gateway.

```text
Host dev
  HostName hatch.example.com
  Port 22
  User dev
  IdentitiesOnly yes
  IdentityFile ~/.ssh/id_ed25519
```

- `Host` is the alias you type: `ssh dev`.
- `HostName` and `Port` are the gateway's address. Your administrator sets the values the MCP server reports with the chart's `api.sshHost` and `api.sshPort`.
- `User` is the workspace's name.
- `IdentityFile` is the private key whose public half is in your `User` object.

Check the entry, then connect:

```sh
ssh -G dev | grep -E '^(hostname|port|user|identitiesonly|identityfile) '
ssh dev
```

### Why `IdentitiesOnly yes` matters

A sleeping workspace wakes only after your client proves it holds the key, by signing with it. The gateway can't tell a signed offer from an unsigned one on the first try, so it answers the first offer of a key with a partial success and wakes the workspace only when the client offers the same key a second time in a row. Only a client that holds the private key gets that far. [How a login works](../how-it-works.md) has the details.

A client with several keys, from an agent or from `~/.ssh/id_*`, moves on to its next key after the partial success. It never offers one key twice in a row, so it can reach a running workspace but can't wake a sleeping one. `IdentitiesOnly yes` with one `IdentityFile` makes it offer only that key.

hatch doesn't relax this rule for convenience. An attacker who knows only your public key could interleave keys the same way to wake your workspace.

## Show workspaces in your desktop apps

There are two ways to make a new machine show up in an app by itself.

**Through the app's own account.** Create the workspace with [Remote Control](remote-control.md) for that app. Nothing changes on your computer, and it works on every device, phones included. Claude, Codex, T3 Code, Antigravity and Scuttle work this way once the workspace is signed in. OpenCode pairs each device with a link.

**Over SSH.** An agent on your computer can add the machine to the apps there. Tell it: "Create a hatch workspace and add it to my desktop apps." After it creates the workspace, it calls `connect_computer` with this computer's existing key, writes `sshConfig`, and adds the entries of `desktopApps` that are missing from the file each app reads, leaving yours as they are:

| App | File | Shows the workspace |
|---|---|---|
| Claude | `~/.claude/settings.json`, under `sshConfigs` | In the environment selector, after a restart |
| ChatGPT (Codex) | `~/.codex/codex-app/config.json`, under `remoteConnections` | Under **Connections**, with `/home/hatch` as a project, after a restart |
| T3 Code, Scuttle | None: they suggest the hosts in `~/.ssh/config` | When you add an SSH environment and pick it |
| OpenCode | None | [Pair it](harnesses/opencode.md) instead |

The entries name the `~/.ssh/config` host, so the address and key stay in one place. An app can't answer SSH's questions, so [pin the gateway's host key](#the-gateways-host-key) first. An agent inside a workspace or in the cloud can't change files on your computer: use Remote Control there.

!!! note "Not verified"
    The entries are tested by `TestConnectComputerGivesThisComputerAKeyAndTheSSHConfigOfEveryWorkspace`, but no desktop app was run with them. The Claude entry follows [Anthropic's documentation](https://code.claude.com/docs/en/desktop-ssh-admin). OpenAI doesn't document the Codex file. Its format comes from [Railway's CLI](https://github.com/railwayapp/cli), which writes the same one, and may change.

## The Claude app and Codex

Both apps can run their agent on a remote machine over SSH. [Claude app](harnesses/claude-app.md) and [ChatGPT app (Codex)](harnesses/codex-app.md) have the steps for each. Add a remote host in the app's SSH settings and give it the `dev` alias, or the gateway address, the workspace name as the user, and your key file. Then pick `/home/hatch` or a directory under it as the project folder, so your work survives a sleep.

!!! note "Not verified"
    These app settings weren't driven as part of writing this page, and the apps' SSH settings change between versions. If an app doesn't read `~/.ssh/config`, make sure it offers only the one key. Otherwise it can't wake a sleeping workspace.

## Plain `ssh` and `sftp`

The workspace's sshd allows SFTP and TCP port forwarding, so these work through the gateway:

```sh
ssh dev 'git -C ~/project status'
sftp dev
ssh -L 8080:localhost:8080 dev
```

X11 forwarding is off.

## The gateway's host key

Pin the gateway's host key in `~/.ssh/known_hosts` before you connect, as in the [Quick start](quick-start.md#3-trust-the-gateways-host-key). Every workspace is reached through the gateway, so you see one host key for all of them. The gateway checks each workspace's own host key for you. See [Security](../security.md#host-keys).
