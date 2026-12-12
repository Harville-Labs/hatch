# Quick start

This page gets you a shell in a workspace. It assumes hatch is installed on your cluster. If it isn't, start with [Install](../operate/install.md).

## 1. Get a key registered

hatch accepts public keys only. Make an ed25519 key if you don't have one:

```sh
ssh-keygen -t ed25519 -f ~/.ssh/id_ed25519
```

Send the public key, `~/.ssh/id_ed25519.pub`, to your hatch administrator. They add it to your `User` object. See [Users and quotas](../operate/users.md).

## 2. Get a workspace

Either your administrator creates one for you, or you create one yourself with the [MCP server](mcp.md)'s `create_workspace` tool. A workspace's name is also its SSH username.

## 3. Trust the gateway's host key

Ask your administrator for the gateway's address and its host key, and add the key to `~/.ssh/known_hosts`. With `kubectl` access to the namespace, you can read the key yourself. This example reaches the gateway through a port-forward on `127.0.0.1:2222`:

```sh
kubectl -n hatch port-forward svc/hatch-gateway 2222:22 &
echo "[127.0.0.1]:2222 $(kubectl -n hatch get secret hatch-gateway-keys -o jsonpath='{.data.ssh_host_ed25519_key\.pub}' | base64 -d)" >>~/.ssh/known_hosts
```

## 4. Connect

```sh
ssh -o IdentitiesOnly=yes -i ~/.ssh/id_ed25519 -p 2222 dev@127.0.0.1
```

Replace `dev` with your workspace's name. You land in `/home/hatch` as user `hatch`. The first connection to a sleeping workspace waits until its pod is ready, up to 90 seconds.

`IdentitiesOnly=yes` makes `ssh` offer only the key you name. Without it, a client with several keys can reach a running workspace but can't wake a sleeping one. [Connect your tools](connect.md) explains why and gives a `~/.ssh/config` entry to use instead.

## Next

- [Connect your tools](connect.md): the Claude app, Codex, and VS Code.
- [Agent harnesses](harnesses/index.md): set up Claude Code, Codex, and other agents in the workspace.
- [Sleep and wake](sleep-and-wake.md): what keeps a workspace awake.
- [Limits](limits.md): what a workspace can't do.
