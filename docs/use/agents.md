# Run coding agents

A workspace can run any coding-agent CLI that runs on Linux: Claude Code, Codex, Antigravity CLI, Grok Build (formerly Cursor), OpenCode, T3 Code, Pi, and others. The image has Codex and OpenCode. Install any other into your home directory with its own installer. It stays there across sleeps, and it updates itself the way it would on a laptop. [Agent harnesses](harnesses/index.md) has a setup page for each one.

## What the image has

The workspace image is Debian with these tools, so agents, their installers and most projects find what they need:

| For | Tools |
|---|---|
| Agents | `codex`, `opencode` |
| JavaScript and TypeScript | Node.js 26 LTS, `npm`, `npx`, `pnpm`, `bun` |
| Python | `python3`, `uv`, `uvx` |
| Go | `go`, `gofmt` |
| Rust | `cargo`, `rustc`, `clippy`, `rustfmt`, and `rustup` for other toolchains |
| Java | JDK 21 (headless), `mvn` |
| Ruby | `ruby`, `gem`, `bundle`, with the headers native gems need |
| PHP | `php` (CLI, with curl, mbstring, xml and zip), `composer` |
| C and C++ | `build-essential` (`gcc`, `g++`, `make`), `pkg-config`, OpenSSL headers |
| Leaving an agent running | `tmux` |
| What agents call while they work | `git`, `curl`, `rg` (ripgrep), `fd`, `jq`, `less`, `unzip`, `nano`, `xdg-open` |
| Containers | the `docker` CLI with buildx and compose (see [Docker in a workspace](docker.md)) |

There is no `sudo`, so you can't install system packages. To add them, [build your own image](build-images.md).

## Where your installs go

Each language's own install command writes to your home volume, and its command directory is on `PATH` in every session:

| Command | Puts commands in |
|---|---|
| `npm install -g`, `uv tool install`, `gem install` | `~/.local/bin` |
| `pnpm add -g` | `~/.local/share/pnpm/bin` |
| `bun install -g` | `~/.bun/bin` |
| `go install` | `~/go/bin` |
| `cargo install` | `~/.cargo/bin` |

These come before the image's own directories on `PATH`, so your copy of a tool wins over the image's. A Go module or a `rust-toolchain.toml` that asks for another toolchain downloads it into your home directory. The image's own Rust toolchain is `hatch` in `rustup toolchain list`. It can't take components or targets; run `rustup default stable` for one that can.

## The agents in the image

`codex` and `opencode` run in a new workspace with nothing to download. A new image brings newer versions. To move ahead of it, install your own copy, which then wins and updates itself:

- **Codex**: `codex update` runs `npm install -g @openai/codex`, which installs into `~/.local/bin`.
- **OpenCode**: `npm install -g @opencode/cli`, or its installer below. The image's copy can't tell how it was installed, so it skips its own updates, and `opencode upgrade` says so.

The image has no Claude Code, T3 Code or Antigravity CLI, because their licenses don't let hatch redistribute them. [Remote Control](remote-control.md) installs each the first time a workspace starts with it, or run its installer yourself. An operator can [build a workspace image that has them](../operate/install.md#build-a-workspace-image-with-more-agent-clis).

## Install an agent

Run the agent's official installer as `hatch`, never as root:

```sh
curl -fsSL https://claude.ai/install.sh | bash          # Claude Code
curl -fsSL https://chatgpt.com/codex/install.sh | sh    # Codex
curl -fsSL https://opencode.ai/v2/install | bash        # OpenCode
curl -fsSL https://t3.codes/install.sh | sh             # T3 Code
npm install -g <package>                                # an agent that ships on npm
uv tool install <package>                               # an agent that ships on PyPI
```

Most installers put commands in `~/.local/bin`; OpenCode's uses `~/.opencode/bin`.

## Commands on `PATH` in every session

`~/.local/bin`, `~/.opencode/bin` and the [language directories above](#where-your-installs-go) are on `PATH` in every SSH session: an interactive login, `ssh dev 'claude --version'`, and `ssh dev "bash -lc 'codex --version'"`. Apps that start an agent on a remote host run commands the second and third ways, so they find the image's CLIs and those you installed in your home directory:

- **The Codex app** runs `codex app-server` on the remote host, which the image's Codex CLI has.
- **T3 Code** installs its runtime in `~/.t3/runtime` and starts the provider CLIs it finds.
- **The Claude app** installs its own copy of Claude Code in `~/.claude/remote` over SFTP, about 1 GB. It doesn't read your shell profile: set environment variables for it in the `env` object of `~/.claude/settings.json` in the workspace. Your [provider credentials](#use-your-provider-credentials) come from the system's shell setup, not your profile, but whether the app's process inherits them wasn't checked.

!!! note "Not verified"
    The app behavior above is from their documentation, and the apps weren't driven while writing this page. The end-to-end test runs the image's Codex and OpenCode, then installs Claude Code, Codex, and OpenCode with the commands above, and runs each one's `--version` over a non-interactive `ssh`. `scripts/workspace-smoke.sh` builds and runs a small program in each language and installs a command with each install command except `uv tool install`.

Put other install directories on `PATH` with a symlink in `~/.local/bin`, since the session setup only adds these. `~/.bashrc` and `~/.profile` work for interactive logins too, but a non-interactive `ssh dev cmd` reads neither.

## Use your provider credentials

API keys and tokens, such as `ANTHROPIC_API_KEY` or `OPENAI_API_KEY`, can be environment variables in every SSH session in your workspaces, including a non-interactive `ssh dev cmd`. Set them yourself under **Credentials** in the [web app](web.md#your-provider-credentials), or ask your administrator. Check what you have:

```sh
ssh dev 'env | cut -d= -f1 | sort'
```

They come from a Kubernetes Secret only your workspaces can mount, not from your home directory, so they aren't in your files or in your workspace's settings, and no MCP tool shows them. A change reaches new sessions within about a minute. An agent already running keeps the values it started with, so restart it. A workspace requested from a warm pool doesn't get them. [Users and quotas](../operate/users.md#give-a-user-credentials) has the administrator's side.

An agent can read and send anything in your workspace, these variables included. Give it keys you can rotate.

## Leave an agent running

Start the agent in `tmux`, detach with `Ctrl-b d`, and disconnect. The tmux session keeps running, and so does the workspace. [Leave an agent running](harnesses/leave-running.md) covers each harness's unattended mode and what keeps a workspace awake.

To drive Claude Code or Codex from claude.ai/code, the Claude apps, or ChatGPT while you are away from the LAN, turn on [Remote Control](remote-control.md).
