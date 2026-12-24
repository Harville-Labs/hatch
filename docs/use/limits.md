# Limits

These are the limits you're most likely to hit. Each one is deliberate or comes from a dependency, and each has a workaround.

## A client with several keys can't wake a workspace

A sleeping workspace wakes only when the client offers the same key twice in a row, which happens only after it signs with that key. A client that offers several keys moves on to the next one and never wakes the workspace. It can still reach a running workspace.

**Workaround:** set `IdentitiesOnly yes` and one `IdentityFile` for the gateway in `~/.ssh/config`, or call `wake_workspace` first. See [Connect your tools](connect.md#why-identitiesonly-yes-matters).

## Detached containers don't keep a workspace awake

The activity reporter sees processes in the workspace container, not containers in the Docker sidecar. A workspace with only detached containers running goes to sleep, and its containers stop.

**Workaround:** keep a process waiting on the container, such as `docker wait` or `docker logs -f`. See [Docker in a workspace](docker.md#keep-the-workspace-awake).

## Any long-lived process keeps a workspace awake

A `tmux` server, a `nohup` job, or an editor's remote server keeps the workspace running, and using its CPU and memory quota, until the process ends.

**Workaround:** end what you started when you're done, such as with `tmux kill-server`, or call `sleep_workspace`.

## A size's limit is not a guarantee

A workspace is guaranteed only its requests: the CPU and memory the scheduler reserved on its node. It may use more, up to its limits, when the node has room. With the chart's sizes the memory request equals the limit, and the CPU request is half of it, so a busy node can slow a workspace to its requested CPU. Your quota counts limits. A workspace whose requests no node has room for stays `starting`, even within your quota.

**Workaround:** pick a smaller size, or ask your administrator for more nodes or a lower request. `get_workspace` reports a workspace's `requests` and `limits`.

## A GPU needs a GPU size and a GPU quota

Only a size with a GPU gets one, and only if your administrator gave you a `gpu` quota. `get_quota` shows it, and `create_workspace` lists each size's GPUs. A GPU size may run on the node's kernel instead of in a VM, as its description says; such a workspace can't run Docker. A desktop on a GPU workspace still draws OpenGL on the CPU ([#75](https://github.com/Harville-Labs/hatch/issues/75)).

**Workaround:** ask your administrator for a GPU size and quota. See [GPU workspaces](../operate/gpu.md).

## A sleeping workspace may not wake while others run

A sleeping workspace frees its CPU, memory and GPU share of your quota and keeps its volume's share, and it still counts as one of your workspaces. Waking it takes the share back. When your running workspaces leave too little, `wake_workspace` refuses and names what is short, and `ssh` to it answers `Permission denied`.

**Workaround:** call `get_quota` to see what you use, then put another workspace to sleep or delete one you no longer need.

## Only the home directory persists

Everything outside `/home/hatch` comes from the image and resets when the pod restarts: after a sleep, an image change, a size change that can't resize in place, or a node failure. You have no root, so you can't install system packages at run time.

**Workaround:** install into your home directory, or [build an image](build-images.md) with the packages.

## Some things can't change after creation

A workspace's home volume size and whether it runs a Docker daemon are fixed when it's created. A workspace from `request_workspace` can't be updated at all.

**Workaround:** create a new workspace and copy what you need.

## A wake can time out

The gateway waits up to 90 seconds for a sleeping workspace to become ready. A pod that takes longer, for example because its node has to pull a large image first, fails the login.

**Workaround:** connect again. The workspace keeps starting after the first login gives up.

## MCP over HTTPS needs an OpenID Connect provider

Clients that can't start a local command, such as claude.ai, reach the MCP server only over HTTPS. Your administrator must turn that on and connect an OpenID Connect provider. hatch accepts tokens from one issuer.

**Workaround:** use `ssh -T hatch@<gateway>` from a client that can run it. See [Connect claude.ai over HTTPS](mcp-https.md).

## A built image has one architecture

hatch's own images run on `linux/amd64` and `linux/arm64` nodes. An image from `build_image` is built for the architecture of the node its build ran on. In a cluster with both kinds of node, a workspace on the other kind can't start it.

**Workaround:** create the workspace with `arch` set to the architecture the build ran on, so it lands on a node of that kind. Or build the image yourself for both, with `docker buildx build --platform linux/amd64,linux/arm64 --push`, to a repository in `images.allowed`. See [arm64 nodes](../operate/prerequisites.md#arm64-nodes).

## hatch can't check an image's architectures

`arch` refuses an architecture no node can run, but hatch doesn't read registries, so it can't tell whether an image has a variant for that architecture. hatch's own workspace, Docker and desktop images have both. An image from `images.allowed` or `build_image` that lacks one fails to pull on that node, and the workspace doesn't start.

**Workaround:** pin a workspace on an image with one architecture to that architecture.
