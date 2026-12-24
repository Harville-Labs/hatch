# Docker in a workspace

A Docker workspace has a Docker daemon of its own, so an agent can build and run containers without touching the node's container runtime or another workspace's daemon. Create one with `create_workspace` and `"docker": true`, or from [examples/workspace-docker.yaml](https://github.com/Harville-Labs/hatch/blob/main/examples/workspace-docker.yaml). You can't add or remove the daemon later, because a Sandbox's volumes can't change.

Your cluster must run workspaces under a VM runtime for this to work. On a cluster installed with `isolation.allowRunc`, admission refuses a Docker workspace's pod.

## Use it

The workspace image ships the `docker` CLI with the buildx and compose plugins. Every SSH session has `DOCKER_HOST=unix:///run/docker/docker.sock` set, so the CLI finds the daemon:

```sh
docker run --rm hello-world
printf 'FROM hello-world\n' | docker build -t my-image -
```

## What you get

- **A daemon in a sidecar.** The `docker` container runs hatch's `docker` image, which is `docker:dind` plus a start script, in the same pod as the workspace. It listens only on `/run/docker/docker.sock`, a socket in a volume that only this pod shares. Nothing listens on TCP.
- **A cache that survives sleep.** Images and build cache live on a volume of their own, 20Gi in the example and in the MCP server's template. They stay when the workspace sleeps. It is a raw block volume, which the VM sees as a disk of its own. The sidecar formats it as ext4 the first time it starts, so Docker uses its default overlayfs storage.
- **The same network rules.** Containers the daemon starts share the workspace pod's network, so the workspace's [network policy](../operate/isolation.md#network) applies to them too.
- **The same limits.** The sidecar's CPU and memory limits cap every container it runs. The sidecar's limits and its volume count against your quota.

## Keep the workspace awake

Containers run in the daemon's sidecar, where the workspace's activity reporter can't see them. A `docker run` in the foreground counts as activity, because the `docker` CLI is a process in the workspace. A detached container doesn't. With only detached containers running, the workspace goes to sleep after its idle timeout, and the containers stop with it.

To keep it awake, leave a process in the workspace that waits on the container:

```sh
docker run -d --name web nginx
nohup docker wait web >/dev/null 2>&1 &
```

`docker logs -f web` in a `tmux` session works too. You can also set a longer `idleTimeout` with `update_workspace`. See [Sleep and wake](sleep-and-wake.md#change-the-idle-timeout).
