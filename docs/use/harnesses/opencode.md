# OpenCode

OpenCode is an open-source CLI agent that works with many model providers, including models you serve yourself with vLLM, llama.cpp, Ollama, or another OpenAI-compatible server. Use it with hatch two ways:

- **In a workspace.** Install OpenCode in the workspace and run it there, in `tmux` while you're away. From there it can also create and manage your other workspaces.
- **On your machine.** Run OpenCode where you are and give it hatch's MCP server, so it can create workspaces and work in them over SSH.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the end-to-end test installs it over `ssh`, and `opencode --version` printed `opencode v2.5.1` |
| A self-hosted model | Tested by the end-to-end test: OpenCode in a workspace lists the model of a stand-in OpenAI-compatible server in the cluster and answers from it, with the API key from the `hatch-env-<user>` Secret. No real vLLM server was run |
| Authenticate with a hosted provider | Not tested: no provider credentials |
| The hatch MCP server, from a workspace | Tested: OpenCode in a workspace `create_workspace` made started `ssh hatch-mcp`, listed hatch's tools, and called `list_workspaces` |
| The hatch MCP server, from your machine over SSH | Tested: `opencode mcp add` wrote the configuration below, and it passes OpenCode's published schema |
| The hatch MCP server over HTTPS with OAuth | Not tested: the configuration passes OpenCode's schema, but no sign-in was run |
| Leave it running | Not tested with a provider. `tmux` itself is tested; see [Leave an agent running](leave-running.md) |

## Install in a workspace

A workspace with [Remote Control](../remote-control.md) for it runs this installer itself when `opencode` is missing. Otherwise, install it once.

```sh
ssh dev 'curl -fsSL https://opencode.ai/v2/install | bash'
ssh dev 'opencode --version'
```

The installer puts `opencode` in `~/.opencode/bin`, which is on `PATH` in every workspace session. It lives on your home volume, survives sleeps, and updates with `opencode upgrade`.

## Use a model you serve yourself

OpenCode talks to any server that speaks the OpenAI chat completions API: vLLM, llama.cpp's `llama-server`, Ollama, LM Studio, SGLang, LiteLLM, and others. Three things must line up.

### 1. Your administrator lets workspaces reach the server

Workspaces can't reach other pods in the cluster or private addresses on your LAN, so a model server there is blocked by default. Your administrator lists it in `isolation.modelEndpoints`, with its pod labels or address and its port. See [Reach self-hosted model servers](../../operate/isolation.md#reach-self-hosted-model-servers). A model server on the public internet needs nothing.

Check the route and find the model ID:

```sh
ssh dev 'curl -s -H "Authorization: Bearer $VLLM_API_KEY" http://vllm.example.internal/v1/models | jq -r ".data[].id"'
```

```text
Qwen/Qwen3-Coder-30B-A3B-Instruct
```

A refused or timed-out connection means the server isn't listed yet. A `401` means the key is missing or wrong.

### 2. The API key reaches your sessions

If the server wants an API key, as vLLM does when started with `--api-key`, ask your administrator to add it to your `hatch-env-<user>` Secret, for example as `VLLM_API_KEY`. Every SSH session in your workspaces then has it as an environment variable, `tmux` included. See [Provider credentials](index.md#provider-credentials). Don't write the key into `opencode.json`.

### 3. OpenCode knows the server

Add a provider to `~/.config/opencode/opencode.json` in the workspace:

```json
{
  "$schema": "https://opencode.ai/config.json",
  "providers": {
    "vllm-lab": {
      "name": "vLLM (lab)",
      "env": ["VLLM_API_KEY"],
      "package": "@opencode/ai/providers/openai-compatible",
      "settings": { "baseURL": "http://vllm.example.internal/v1" },
      "models": {
        "Qwen/Qwen3-Coder-30B-A3B-Instruct": {
          "name": "Qwen3 Coder 30B",
          "limit": { "context": 32768, "output": 8192 }
        }
      }
    }
  },
  "model": "vllm-lab/Qwen/Qwen3-Coder-30B-A3B-Instruct"
}
```

- `baseURL` ends in `/v1`, the prefix of the server's `/v1/models` and `/v1/chat/completions`.
- The key under `models` is the exact ID from `/v1/models`. `model` is the provider's key, a slash, and that ID.
- `env` names the variable that holds the API key. OpenCode sends it as `Authorization: Bearer <key>`. Leave `env` out for a server without a key.
- `limit.context` should match the server's context length, such as vLLM's `--max-model-len`, so OpenCode compacts the conversation before the server refuses it.

Then check it:

```sh
ssh dev 'opencode models | grep vllm-lab'
ssh dev 'cd ~/project && opencode run "say hello"'
```

OpenCode sends its tools with every request. The model must support tool calls, and the server must parse them: vLLM needs `--enable-auto-tool-choice` and a `--tool-call-parser` for the model, and `llama-server` needs `--jinja`. Without them, OpenCode can chat but can't edit files or run commands.

OpenCode also has built-in `vllm`, `lmstudio`, and `ollama` providers that find models on their own. Its docs say discovered vLLM models start with their tools turned off, so list the model as above instead.

The same provider block works for other servers. Only `baseURL` changes:

| Server | `baseURL` |
|---|---|
| vLLM | `http://<host>:8000/v1` |
| llama.cpp `llama-server` | `http://<host>:8080/v1` |
| Ollama | `http://<host>:11434/v1` |
| LM Studio | `http://<host>:1234/v1` |

Those are each server's default port. Use the host and port your administrator listed.

## Authenticate with a hosted provider

Run `opencode auth login` and pick a provider, or set the provider's own variable, such as `ANTHROPIC_API_KEY` or `OPENROUTER_API_KEY`. To set a key for every session, see [Provider credentials](index.md#provider-credentials).

## Add the hatch MCP server

### From a workspace

A workspace `create_workspace` made holds its own key and an `ssh` alias for the MCP server. See [From inside a workspace](../mcp.md#from-inside-a-workspace).

```sh
ssh dev 'opencode mcp add hatch --global -- ssh hatch-mcp'
```

That writes this to `~/.config/opencode/opencode.json`:

```json
{
  "mcp": {
    "servers": {
      "hatch": {
        "type": "local",
        "command": ["ssh", "hatch-mcp"]
      }
    }
  }
}
```

An OpenCode running in the workspace can then create a workspace per task, work in it over SSH, and put it to sleep, within your quota. It can't delete the workspace it runs in.

### From your machine, over SSH

```sh
opencode mcp add hatch --global -- ssh -T hatch@hatch.example.com
```

That writes this to `~/.config/opencode/opencode.json`:

```json
{
  "mcp": {
    "servers": {
      "hatch": {
        "type": "local",
        "command": ["ssh", "-T", "hatch@hatch.example.com"]
      }
    }
  }
}
```

Without `--global`, it writes to the project's `opencode.json`. Pin the gateway's host key first, and if you have several keys, choose one with a `~/.ssh/config` alias. See [The MCP server](../mcp.md#add-it-to-your-agent).

### From your machine, over HTTPS

If your administrator turned on [MCP over HTTPS](../mcp-https.md), OpenCode can sign in with OAuth instead of a key. You need the endpoint URL and an OAuth client ID and secret from your administrator. Most identity providers, Authentik included, don't let OpenCode register itself, so the client must be registered with OpenCode's redirect URI. Ask for `http://127.0.0.1:19876/callback`, or agree on another port.

```json
{
  "$schema": "https://opencode.ai/config.json",
  "mcp": {
    "servers": {
      "hatch": {
        "type": "remote",
        "url": "https://hatch.example.com/mcp",
        "oauth": {
          "client_id": "{env:HATCH_OAUTH_CLIENT_ID}",
          "client_secret": "{env:HATCH_OAUTH_CLIENT_SECRET}",
          "redirect_uri": "http://127.0.0.1:19876/callback"
        }
      }
    }
  }
}
```

Then sign in:

```sh
opencode mcp auth hatch
```

OpenCode finds the sign-in page from the endpoint's metadata, opens it, and keeps and refreshes the token outside the config file. `opencode mcp logout hatch` forgets it. hatch acts as the `User` your account maps to, as it does for claude.ai.

!!! note "Not tested"
    No OpenCode sign-in against hatch was run. This configuration follows OpenCode's MCP docs and passes its published schema.

## Leave it running

Run `opencode` in `tmux`, give it a task, and detach. See [Leave an agent running](leave-running.md). For one task with no terminal:

```sh
opencode run --auto "fix the failing test" >~/task.log
opencode run --continue "now update the changelog"
```

To drive OpenCode from another machine without its relay, run `opencode serve` in `tmux` and reach it through an SSH port forward, such as `ssh -L 4096:localhost:4096 dev`. The workspace accepts connections only from the gateway. [Remote Control](#remote-control) goes through a public relay instead. Check that your organization allows it.

## Remote Control

OpenCode pairs its mobile app and web app through a relay ([OpenCode docs](https://opencode.ai/docs/web/), [CLI](https://opencode.ai/docs/cli/)). Pass `"remoteControl": ["opencode"]` and the workspace installs the v2 CLI, turns on its relay, and runs `opencode serve --service`, the shared background service, in `tmux`. OpenCode has no account login of its own; it uses your provider keys or `opencode providers` logins, so there is no login file to share or wait for.

Pair each phone or browser once with **Pair a device** on the workspace's page. It shows a one-time link and its QR code, which work once and expire in 5 minutes. Over SSH, `ssh dev opencode pair --remote --yes` prints the same kind of link.

Tried by hand with v2.5.1 in the workspace image: the page's link redeemed once through the relay. See [Remote Control](../remote-control.md#opencode) for what was tested and how to sign every device out.

## Limits

- An `opencode serve` you start by hand keeps the workspace awake for as long as it runs. Run it through [Remote Control](../remote-control.md) instead and the workspace sleeps once nobody drives it. See [What keeps the workspace awake](leave-running.md#what-keeps-the-workspace-awake).
- `isolation.modelEndpoints` opens a model server to every workspace in the release, not to one user. Anyone with a workspace can send it requests, so give the server an API key.
