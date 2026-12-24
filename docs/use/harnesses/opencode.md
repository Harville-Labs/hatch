# OpenCode

OpenCode is an open-source CLI agent that works with many model providers, including models you serve yourself with vLLM, llama.cpp, Ollama, or another OpenAI-compatible server. Use it with hatch two ways:

- **In a workspace.** The workspace image has OpenCode. Run it there, in `tmux` while you're away. From there it can also create and manage your other workspaces.
- **On your machine.** Run OpenCode where you are and give it hatch's MCP server, so it can create workspaces and work in them over SSH.

| Step | Status |
|---|---|
| Connect | Tested: plain `ssh` through the gateway |
| Install | Tested: the end-to-end test installs it over `ssh`, and `opencode --version` printed `opencode v2.5.1`. `scripts/workspace-smoke.sh` runs the image's copy with an empty home volume |
| A self-hosted model | Tested by the end-to-end test: OpenCode in a workspace lists the model of a stand-in OpenAI-compatible server in the cluster and answers from it, with the API key from the `hatch-env-<user>` Secret. No real vLLM server was run |
| A model server from the Account page | Tested by the end-to-end test through the web API: the check says an unlisted server can't be reached, lists its models once it is in `isolation.modelEndpoints`, and OpenCode 2.6.4 in the workspace answers from the picked model with the key from the environment. A keyless server alone counts OpenCode as signed in. The card itself was driven in a browser against stand-in answers |
| Authenticate with a hosted provider | Not tested: no provider credentials |
| The hatch MCP server, from a workspace | Tested: OpenCode in a workspace `create_workspace` made started `ssh hatch-mcp`, listed hatch's tools, and called `list_workspaces` |
| The hatch MCP server, from your machine over SSH | Tested: `opencode mcp add` wrote the configuration below, and it passes OpenCode's published schema |
| The hatch MCP server over HTTPS with OAuth | Not tested: the configuration passes OpenCode's schema, but no sign-in was run |
| Leave it running | Not tested with a provider. `tmux` itself is tested; see [Leave an agent running](leave-running.md) |

## Install in a workspace

`opencode` is in the workspace image, with nothing to install:

```sh
ssh dev 'opencode --version'
```

A new image brings a newer version. The image's copy doesn't update itself. For one that does, run OpenCode's installer once; your copy wins over the image's from then on:

```sh
ssh dev 'curl -fsSL https://opencode.ai/v2/install | bash'
```

The installer puts `opencode` in `~/.opencode/bin`, which is on `PATH` in every workspace session. It lives on your home volume, survives sleeps, and updates with `opencode upgrade`.

## Use a model you serve yourself

OpenCode talks to any server that speaks the OpenAI chat completions API: vLLM, llama.cpp's `llama-server`, Ollama, LM Studio, SGLang, LiteLLM, and others. Add the server once on the **Account** page and every workspace you own gets it, Remote Control included, with no SSH. Two things must line up first.

### 1. Your administrator lets workspaces reach the server

Workspaces can't reach other pods in the cluster or private addresses on your LAN, so a model server there is blocked by default. Your administrator lists it in `isolation.modelEndpoints`, with its pod labels or address and its port. See [Reach self-hosted model servers](../../operate/isolation.md#reach-self-hosted-model-servers). A model server on the public internet needs nothing.

### 2. The model supports tool calls

OpenCode sends its tools with every request. The model must support tool calls, and the server must parse them: vLLM needs `--enable-auto-tool-choice` and a `--tool-call-parser` for the model, and `llama-server` needs `--jinja`. Without them, OpenCode can chat but can't edit files or run commands.

### Add it on the Account page

Under **Model servers**, fill in:

| Field | What to put |
|---|---|
| Name | A short name such as `vllm-lab`: lowercase letters, digits and hyphens. OpenCode lists the server's models as `<name>/<model>`. |
| Base URL | The address workspaces use, up to and including `/v1`, the prefix of `/v1/models` and `/v1/chat/completions`. Only `http://` and `https://`, with no user, password or query. |
| API key | The server's key, if it has one, such as vLLM's `--api-key`. Leave it empty for a keyless server. |

**Add and check** saves the server and asks it for its models from a pod that sits where your workspaces do, under the same network rules, with your key. The card shows the answer within about 10 seconds:

| The card says | What it means |
|---|---|
| A list of models | Workspaces reach the server. Tick the models OpenCode should offer and select **Save models**. |
| `can't reach`, naming `isolation.modelEndpoints` | Nothing answered within 10 seconds. A server in the cluster or on a private network is blocked until your administrator lists it. |
| `can't reach`, "refused the connection" | Nothing listens on that port, or the workspace NetworkPolicy refused the connection, as some policy engines do instead of dropping it. Check the port and that the server runs, then that your administrator listed it. |
| `can't reach`, "doesn't resolve" | The name doesn't resolve from a workspace. Use the name or address workspaces can resolve. |
| `key refused` | The server wants a key, or refused the one you gave. Add the server again with the right key. |
| `not a model list` | The server answered, but not with an OpenAI model list, or it redirected, often to a sign-in page. Check that the base URL ends in `/v1`. |

When the server is down for now, type the model IDs yourself under **Model IDs**. **Check again** asks the server again, and **Remove** forgets it and deletes its key. Adding a server with a name you already use replaces it; it keeps its models if the base URL stays the same.

Once a server has a model:

- Every new SSH session has `OPENCODE_CONFIG` pointing at `/etc/hatch/env/HATCH_OPENCODE_CONFIG`, an OpenCode config with one OpenAI-compatible provider per server. OpenCode merges it with your own `~/.config/opencode/opencode.json`, and a project's `opencode.json` still wins over it. If you set `OPENCODE_CONFIG` yourself, hatch leaves it alone.
- The key is the variable `HATCH_MODEL_<NAME>_KEY` in your credentials, such as `HATCH_MODEL_VLLM_LAB_KEY`. The config names that variable and never holds the key. The **Credentials** section doesn't list it.
- OpenCode counts as signed in, so [Remote Control](#remote-control) for it starts, even with a keyless server and no other provider.
- A change reaches your workspaces within a minute or two. A Remote Control workspace restarts its OpenCode service by itself to pick it up. In a workspace without Remote Control, run `opencode service restart` from a new SSH session.

hatch doesn't set `model`, so OpenCode keeps the default you chose. Pick one of the server's models in OpenCode, or set `"model": "vllm-lab/<model>"` in your own config.

An agent connected to hatch's MCP server does the same with `add_model_server`, `list_model_servers`, `check_model_server`, `set_model_server_models` and `remove_model_server`. No tool answers the key. A session from inside a workspace can check a server and pick its models, but not add or remove one, since every workspace gets them.

The same steps work from a script with the web API, signed in with a cookie or a bearer token:

| Route | Does |
|---|---|
| `GET /api/model-servers` | Lists your servers, without keys, and the latest check |
| `POST /api/model-servers` | `{"name", "baseURL", "apiKey"}`: adds or replaces a server and starts a check |
| `PUT /api/model-servers/<name>/models` | `{"models": [...]}`: picks its models |
| `POST /api/model-servers/<name>/check` | Checks it again |
| `DELETE /api/model-servers/<name>` | Removes it and its key |

### Common base URLs

| Server | Default port | `baseURL` |
|---|---|---|
| vLLM | 8000 | `http://<host>:8000/v1` |
| llama.cpp `llama-server` | 8080 | `http://<host>:8080/v1` |
| Ollama | 11434 | `http://<host>:11434/v1` |
| LM Studio | 1234 | `http://<host>:1234/v1` |

Use the host and port your administrator listed. In the cluster, that is usually the Service's name, such as `http://vllm.inference.svc.cluster.local:8000/v1`.

### Or write the config yourself

Over SSH, you can add a provider to `~/.config/opencode/opencode.json` in one workspace instead:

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

- The key under `models` is the exact ID from `/v1/models`. `model` is the provider's key, a slash, and that ID.
- `env` names the variable that holds the API key, which you set under **Credentials** on the Account page, such as `VLLM_API_KEY`. OpenCode sends it as `Authorization: Bearer <key>`. Leave `env` out for a server without a key. Don't write the key into `opencode.json`.
- `limit.context` should match the server's context length, such as vLLM's `--max-model-len`, so OpenCode compacts the conversation before the server refuses it. The Account page doesn't set it.

Then check it:

```sh
ssh dev 'opencode models | grep vllm-lab'
ssh dev 'cd ~/project && opencode run "say hello"'
```

OpenCode also has built-in `vllm`, `lmstudio`, and `ollama` providers that find models on their own. Its docs say discovered vLLM models start with their tools turned off, so list the model as above instead.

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

OpenCode pairs its mobile app and web app through a relay ([OpenCode docs](https://opencode.ai/docs/web/), [CLI](https://opencode.ai/docs/cli/)). Pass `"remoteControl": ["opencode"]` and the workspace turns on the CLI's relay and runs `opencode serve --service`, the shared background service, in `tmux`. OpenCode has no account login of its own; it uses your provider keys, `opencode auth login` logins, or a [model server from the Account page](#add-it-on-the-account-page), so there is no login file to share or wait for.

Pair each phone or browser once with **Pair a device** on the workspace's page. It shows a one-time link and its QR code, which work once and expire in 5 minutes. Over SSH, `ssh dev opencode pair --remote --yes` prints the same kind of link.

Tried by hand with v2.5.1 in the workspace image: the page's link redeemed once through the relay. See [Remote Control](../remote-control.md#opencode) for what was tested and how to sign every device out.

## Limits

- An `opencode serve` you start by hand keeps the workspace awake for as long as it runs. Run it through [Remote Control](../remote-control.md) instead and the workspace sleeps once nobody drives it. See [What keeps the workspace awake](leave-running.md#what-keeps-the-workspace-awake).
- `isolation.modelEndpoints` opens a model server to every workspace in the release, not to one user. Anyone with a workspace can send it requests, so give the server an API key.
- The Account page keeps up to 16 model servers, with up to 64 models each, and up to 64 KiB of names, URLs and model IDs in all.
