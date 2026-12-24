# hatch

**Whole computers for your AI agents, on your Kubernetes cluster.**

Each hatch workspace is a persistent Linux machine with its own home directory, an optional Docker daemon, and an optional desktop for computer use. The Claude app, Codex, T3 Code, Grok Build (formerly Cursor), and other agent apps connect to it over SSH, so it shows up as one more remote machine next to your laptop. It can also register with each provider's own remote access, such as Claude's Remote Control, T3 Connect and OpenCode pairing, so you drive its agents from the provider's desktop and phone apps with no SSH at all. An exec-style sandbox gives an agent an API that runs one command at a time; a hatch workspace is a computer the agent logs in to, installs tools on, leaves programs running on, and comes back to. It can stay up all the time, or sleep and wake when you connect. Its home directory survives either way.

<figure markdown="span">
  [![Your laptop or agent app reaches the gateway over SSH. The gateway wakes workspaces and pipes each session to a workspace pod in its own Kata VM. The hatch API serves MCP, and the idler suspends idle workspaces.](assets/diagrams/architecture.svg)](assets/diagrams/architecture.svg)
  <figcaption>How hatch fits together. Select the diagram to open it full size.</figcaption>
</figure>

hatch builds on [agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox) for the pods and [sshpiper](https://github.com/tg123/sshpiper) for the SSH proxy.

!!! warning "In development"
    The `User` API is `v1alpha1` and can change in a minor release. The [changelog](https://github.com/Harville-Labs/hatch/blob/main/CHANGELOG.md) marks each breaking change.

## What you get

- **A computer per workspace.** Each workspace is an agent-sandbox `Sandbox` with a Debian image that has sshd, tmux, the `docker` CLI, [Codex and OpenCode](use/agents.md), and the toolchains for Go, Rust, Java, Node.js, Python, Ruby, PHP and C/C++. Other coding-agent CLIs install into the home directory. Its home directory, `/home/hatch`, lives on a persistent volume.
- **One gateway.** Every workspace is reached through one SSH address. The gateway checks your key against the workspace owner's `User` object, wakes the workspace if it sleeps, and pipes the connection to the pod.
- **Sleep when idle.** Set an idle timeout and a workspace suspends itself once nothing uses it; the next `ssh` wakes it. Workspaces never sleep by default.
- **An MCP server.** Agents create, resize, sleep, wake, and delete their own workspaces, and build their own images, through 12 MCP tools. The MCP server runs over the same SSH gateway with the same key, or over HTTPS with OAuth for clients such as claude.ai.
- **Computer use.** A workspace can run a desktop for GUI apps. An agent sees the screen and clicks, types, drags, and takes screenshots. `screenshot_workspace` shows the screen to any MCP client, and you can watch or take over over VNC. See [Desktop in a workspace](use/desktop.md).
- **Isolation by default.** Workspaces run under a VM runtime such as Kata Containers, get no Kubernetes credentials, and reach only DNS and the internet.

## Pick your page

| You want to | Read |
|---|---|
| Connect to a workspace someone set up for you | [Quick start](use/quick-start.md), then [Connect your tools](use/connect.md) |
| Let an agent manage its own workspaces | [The MCP server](use/mcp.md), or [over HTTPS](use/mcp-https.md) for claude.ai |
| Install hatch on a cluster | [Prerequisites](operate/prerequisites.md), then [Install](operate/install.md) |
| Decide whether hatch is safe enough for your users | [Security](security.md) |
| Understand what happens on `ssh dev@gateway` | [How a login works](how-it-works.md) |

## Source

hatch is open source under the Apache-2.0 license. The code is at [github.com/Harville-Labs/hatch](https://github.com/Harville-Labs/hatch).
