# Goose

Goose is an open-source CLI agent that works with many model providers. Install it in the workspace and run it there.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the installer ran over `ssh dev`, and `goose --version` printed `1.63.0` |
| Authenticate | Not tested: no provider credentials |
| Add the hatch MCP server | Not tested: Goose has no `mcp add` command, so the file below is written by hand |
| Leave it running | Not tested: no provider credentials |

## Install

`CONFIGURE=false` skips the setup questions, which a non-interactive `ssh` can't answer:

```sh
ssh dev 'curl -fsSL https://github.com/aaif-goose/goose/releases/download/stable/download_cli.sh | CONFIGURE=false bash'
ssh dev 'goose --version'
```

`goose update` updates it.

## Authenticate

Set `GOOSE_PROVIDER` and `GOOSE_MODEL`, and the provider's own key variable, such as `ANTHROPIC_API_KEY`. Goose ignores keys written in `config.yaml`. The workspace has no system keyring, so set `GOOSE_DISABLE_KEYRING=1` if you save keys with `goose configure`. Goose then keeps them in plain text in `~/.config/goose/secrets.yaml`. To keep keys in a file of your own instead, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

Goose calls MCP servers extensions. Add one under `extensions` in `~/.config/goose/config.yaml`:

```yaml
extensions:
  hatch:
    enabled: true
    name: hatch
    type: stdio
    cmd: ssh
    args: ["-T", "hatch@hatch.example.com"]
    timeout: 300
```

`goose configure` also adds extensions. For one run, pass `--with-extension "ssh -T hatch@hatch.example.com"`. The workspace needs a route to the gateway and a key. See [The hatch MCP server from inside a workspace](index.md#the-hatch-mcp-server-from-inside-a-workspace).

## Leave it running

Run `goose session` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal, name the session so you can resume it:

```sh
goose run -n fix -t "fix the failing test" >~/task.log
goose run -n fix -r -t "now update the changelog"
```

`GOOSE_MODE` defaults to `auto`, which runs tools without asking. `GOOSE_MAX_TURNS` defaults to 1000.
